package main

// portmaster_codecs.go — libraries PortMaster and its ports load from the
// firmware, installed beside JukaHub's private C runtime when the firmware
// does not have them.
//
// PortMaster's LÖVE 11.5 runtime (runtimes/love_11.5/) carries liblove-11.5.so,
// LuaJIT, libogg, libmodplug and libtheoradec in libs.aarch64, and libs.aarch64
// in PortMaster's own folder adds libtheoradec. liblove-11.5.so also links
// libmpg123.so.0, libvorbis.so.0 and libvorbisfile.so.3, which PortMaster
// expects the firmware to provide (funcs.txt: "libraries ports often need that
// some CFWs don't have"). Stock TrimUI 1.0.4 has none of the three, so every
// LÖVE port stops at once: Minecraft's launcher menu — the port's own LÖVE UI,
// run before Java — died with "love.aarch64: error while loading shared
// libraries: libmpg123.so.0" (report JH-TKWGE5).
//
// So JukaHub installs Ubuntu's ARM64 builds of those libraries into
// <data>/private-glibc/portmaster-codecs/ and normally puts that folder at the
// END of a port's LD_LIBRARY_PATH — where PortMaster itself puts its own libs.aarch64
// (funcs.txt appends PM_LIBRARY_PATH after the system's own), so a firmware
// that has a usable library keeps using its copy. Each package is pinned by
// size and SHA-256 and only its one expected ELF member is extracted, never a
// symbolic link; the download is about 450 KB and only what is missing is
// fetched. No firmware file is touched, and a card whose firmware has the
// libraries downloads nothing.
//
// The bundle also carries libjpeg.so.8 for ports that link the libjpeg 8 ABI
// the stock TrimUI firmware does not have (Minetest's Luanti stopped at
// "./bin/luanti: error while loading shared libraries: libjpeg.so.8",
// JH-6X4Q8S). That library is needed by any PortMaster port that asks for it,
// not only the LÖVE runtime; the LÖVE audio libraries stay gated on that
// runtime being on the card.
//
// A copy that is there but built for a newer C library than the firmware's
// counts as missing, and the bundle then goes FIRST on the port's library path
// instead: a library the loader would refuse is worse than no library, and the
// card's own copy cannot be used at all. Doom Engines was that case — its LÖVE
// runtime loads libmodplug.so.1, and the copy on a CrossMix Smart Pro needs
// GLIBC_2.38 while the firmware defines up to GLIBC_2.33 (JH-8XVDH2): the
// launcher opened its window and the loader then stopped it. A copy that loads
// keeps its place, and a library no folder on the card has stays at the end, as
// before.

import (
	"archive/tar"
	"context"
	"debug/elf"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const (
	// pmCodecFolder sits beside the private C runtime, like dolphin-x11.
	pmCodecFolder = "portmaster-codecs"
	// pmCodecMarker records what the folder was built from (support only).
	pmCodecMarker = "ready.txt"
	// pmCodecVersion is written into the marker after every library landed.
	pmCodecVersion = "ubuntu-port-libs-2026-12-21-v1"
	// pmLoveRuntimeFolder is PortMaster's LÖVE runtime.
	pmLoveRuntimeFolder = "love_11.5"
	// pmLoveRuntimeLib is the library that needs these three.
	pmLoveRuntimeLib = "liblove-11.5.so"
	// pmCodecDebTree is where Ubuntu's arm64 packages keep their libraries.
	pmCodecDebTree = "usr/lib/aarch64-linux-gnu/"
)

// pmCodecPackage is one library: the SONAME the loader looks for, the pinned
// Ubuntu package it comes from, the one member taken out of it, and both sizes.
// loveOnly marks a library needed only when PortMaster's LÖVE runtime is on
// the card; the others are for every PortMaster port.
type pmCodecPackage struct {
	name, archive, member, sha string
	size, expanded             int64
	loveOnly                   bool
}

// The packages are Ubuntu's arm64 builds whose glibc symbols are older than
// the TrimUI firmware's (bionic's libmpg123 needs 2.27, focal's libvorbis
// 2.29; the firmware has 2.33). Sizes and SHA-256 are those of the files the
// archive publishes; a .deb that does not match is deleted and the library is
// not installed.
var pmCodecPackages = []pmCodecPackage{
	{
		name: "libmpg123.so.0", archive: "pool/universe/m/mpg123/libmpg123-0_1.22.4-1_arm64.deb",
		member: "libmpg123.so.0.41.2", sha: "c2a42cb0c631e90fd44f85e4671e95295d55ab6fd81350f1b030ca68415acbed",
		size: 111140, expanded: 241360, loveOnly: true,
	},
	{
		name: "libvorbis.so.0", archive: "pool/main/libv/libvorbis/libvorbis0a_1.3.6-2ubuntu1_arm64.deb",
		member: "libvorbis.so.0.4.8", sha: "196da1a94c8499b149d33eb3be6b89eb7ed9cc9b0ac5c98c980dde0860657c84",
		size: 79536, expanded: 165736, loveOnly: true,
	},
	{
		name: "libvorbisfile.so.3", archive: "pool/main/libv/libvorbis/libvorbisfile3_1.3.6-2ubuntu1_arm64.deb",
		member: "libvorbisfile.so.3.3.7", sha: "b55509f1b24bbb6bbbf3c69b4b41504d1b1c5a629a22b3f54b2ab7b7e51009d9",
		size: 15300, expanded: 34616, loveOnly: true,
	},
	// liblove-11.5.so needs libmodplug.so.1 for tracker music, and a card
	// may hold a copy built for a newer glibc (CrossMix's needs GLIBC_2.38,
	// JH-8XVDH2). Focal's needs GLIBC_2.29 at most on the firmware's 2.33.
	{
		name: "libmodplug.so.1", archive: "pool/universe/libm/libmodplug/libmodplug1_0.8.9.0-2build1_arm64.deb",
		member: "libmodplug.so.1.0.0", sha: "5a8ae9e17512f569ea1853d8e9e6fc98f4440aa8f36467b3ca8c10e722cc5bc5",
		size: 140408, expanded: 277064, loveOnly: true,
	},
	// Luanti (Minetest) links the libjpeg 8 ABI, which the stock TrimUI
	// firmware does not have (JH-6X4Q8S). Focal's libjpeg-turbo8 needs
	// GLIBC_2.17 at most on the firmware's 2.33.
	{
		name: "libjpeg.so.8", archive: "pool/main/libj/libjpeg-turbo/libjpeg-turbo8_2.0.3-0ubuntu1.20.04.3_arm64.deb",
		member: "libjpeg.so.8.2.2", sha: "9cd60a19f70399f4a828c7849bc7f18e53c059112100264e568486774eefcc17",
		size: 100920, expanded: 260824,
	},
}

var pmCodecInstallMu sync.Mutex

// pmCodecDir is the installed bundle, "" when JukaHub has no data folder.
func pmCodecDir() string {
	base, err := privateGlibcBase()
	if err != nil || base == "" {
		return ""
	}
	return filepath.Join(base, pmCodecFolder)
}

// pmCodecInstalled reports the bundle holds this library whole: a regular file
// of the size the package's member has. A half-written file never counts.
func pmCodecInstalled(p pmCodecPackage) bool {
	dir := pmCodecDir()
	if dir == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, p.name))
	return err == nil && info.Mode().IsRegular() && info.Size() == p.expanded
}

// pmCodecDirReady reports at least one library is installed, so the folder is
// worth putting on a port's library path.
func pmCodecDirReady() bool {
	for _, p := range pmCodecPackages {
		if pmCodecInstalled(p) {
			return true
		}
	}
	return false
}

// pmCodecInstalledNames are the libraries the bundle holds, for the log.
func pmCodecInstalledNames() []string {
	var out []string
	for _, p := range pmCodecPackages {
		if pmCodecInstalled(p) {
			out = append(out, p.name)
		}
	}
	return out
}

// pmLoveRuntimeDir is PortMaster's LÖVE 11.5 folder, "" when it is not there.
func pmLoveRuntimeDir(control string) string {
	if control == "" {
		return ""
	}
	dir := filepath.Join(control, "runtimes", pmLoveRuntimeFolder)
	if regularFile(filepath.Join(dir, pmLoveRuntimeLib)) || regularFile(filepath.Join(dir, "love.aarch64")) {
		return dir
	}
	return ""
}

// pmCodecSearchDirs is where the loader would find these libraries on a port
// launch: the LÖVE runtime's own folder, PortMaster's shared libs folders
// (funcs.txt puts them on LD_LIBRARY_PATH too) and the firmware's — including a
// custom firmware's own library folders on the card, which the launch's
// LD_LIBRARY_PATH carries (a CrossMix Smart Pro's /mnt/SDCARD/trimui/lib and
// /mnt/SDCARD/System/lib, JH-8XVDH2).
func pmCodecSearchDirs(control string) []string {
	var dirs []string
	if love := pmLoveRuntimeDir(control); love != "" {
		dirs = append(dirs, love, filepath.Join(love, "libs.aarch64"))
	}
	if control != "" {
		dirs = append(dirs, filepath.Join(control, "libs.aarch64"), filepath.Join(control, "libs.armhf"),
			filepath.Join(control, "libs"))
	}
	return append(dirs, pmTrimuiLibDir,
		filepath.Join(portMasterSDRoot, "trimui", "lib"),
		filepath.Join(portMasterSDRoot, "System", "lib"),
		"/usr/lib", "/lib")
}

// pmCodecMissing is the libraries neither the card's PortMaster nor the
// firmware has in a build this firmware can load, and the bundle does not hold
// yet. Pure apart from existence and ELF checks.
func pmCodecMissing(control string) []pmCodecPackage {
	return pmCodecMissingIn(pmCodecSearchDirs(control), pmCodecInstalled, nativeLoadProblem)
}

// pmCodecMissingIn is pmCodecMissing for a set of folders and checks, so the
// tests can give an answer on a host that is not the handheld (the ELF check
// stands aside off Linux).
func pmCodecMissingIn(dirs []string, installed func(pmCodecPackage) bool, loadProblem func(string) string) []pmCodecPackage {
	var out []pmCodecPackage
	for _, p := range pmCodecPackages {
		if installed(p) || pmCodecCopyLoads(dirs, p.name, loadProblem) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// pmCodecCopies are the distinct files in dirs that hold name, in dir order.
func pmCodecCopies(dirs []string, name string) []string {
	var out []string
	seen := map[string]bool{}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		path := filepath.Join(dir, name)
		if seen[path] || !regularFile(path) {
			continue
		}
		seen[path] = true
		out = append(out, path)
	}
	return out
}

// pmCodecCopyLoads reports at least one copy of name is in dirs and every copy
// there loads on this firmware (or the check cannot tell). No copy at all is
// false: the bundle is what supplies it.
func pmCodecCopyLoads(dirs []string, name string, loadProblem func(string) string) bool {
	copies := pmCodecCopies(dirs, name)
	for _, path := range copies {
		if loadProblem(path) != "" {
			return false
		}
	}
	return len(copies) > 0
}

// pmCodecsNeeded is what a port launch still has to fetch: nothing unless this
// is an ARM64 TrimUI with PortMaster and one of the libraries a port may load
// from the card is missing or unusable here. The LÖVE-only audio libraries
// count only when PortMaster's LÖVE runtime is on the card; the common ones,
// such as libjpeg.so.8, count for every port.
func pmCodecsNeeded() []pmCodecPackage {
	if !pmRuntimeApplies() {
		return nil
	}
	control := portRealControlFolder()
	if control == "" {
		return nil
	}
	love := pmLoveRuntimeDir(control) != ""
	var out []pmCodecPackage
	for _, p := range pmCodecMissing(control) {
		if p.loveOnly && !love {
			continue
		}
		out = append(out, p)
	}
	return out
}

// pmCodecEnv puts the installed bundle on a port's library path, when it has
// one.
func pmCodecEnv(env []string) []string {
	dir := pmCodecDir()
	if dir == "" || !pmCodecDirReady() {
		return env
	}
	return pmCodecPathEnv(env, dir)
}

// pmCodecRepairPath is pmCodecRepairEnv's decision without the environment: the
// bundle goes first when one of its installed libraries has a copy in scanDirs
// that cannot load here. cur is the port's current LD_LIBRARY_PATH. broken
// names the libraries that made the move (nil when nothing moves), for the log.
func pmCodecRepairPath(cur, bundle string, scanDirs []string, installed func(pmCodecPackage) bool, loadProblem func(string) string) (string, []string) {
	broken := pmCodecBrokenCopies(scanDirs, installed, loadProblem)
	if len(broken) == 0 {
		return cur, nil
	}
	return pmCodecPathFirst(cur, bundle), broken
}

// pmCodecRepairEnv moves the bundle to the front of a port's LD_LIBRARY_PATH
// when a copy of one of its libraries the loader could pick cannot load on this
// firmware (a build for a newer C library). portDirs are the port's own library
// folders, added after the launch's existing path. A library with no other copy
// on the card keeps the bundle at the end, where PortMaster puts libraries a
// firmware may lack. The second return is a note for the launch log ("" when
// nothing was moved).
func pmCodecRepairEnv(env []string, portDirs []string) ([]string, string) {
	dir := pmCodecDir()
	if dir == "" || !pmCodecDirReady() {
		return env, ""
	}
	cur, _ := childEnvLookup(env, "LD_LIBRARY_PATH")
	var dirs []string
	for _, part := range strings.Split(cur, ":") {
		if part = strings.TrimSpace(part); part != "" && filepath.Clean(part) != filepath.Clean(dir) {
			dirs = append(dirs, part)
		}
	}
	for _, d := range portDirs {
		if d != "" && filepath.Clean(d) != filepath.Clean(dir) {
			dirs = append(dirs, d)
		}
	}
	dirs = append(dirs, pmCodecSearchDirs(portRealControlFolder())...)
	value, broken := pmCodecRepairPath(cur, dir, dirs, pmCodecInstalled, nativeLoadProblem)
	if len(broken) == 0 {
		return env, ""
	}
	note := "port libraries: JukaHub's " + strings.Join(broken, ", ") +
		" first on LD_LIBRARY_PATH — the copy this card has cannot load here"
	if value == cur {
		return env, note
	}
	return mergeGameProfileEnv(env, map[string]string{"LD_LIBRARY_PATH": value}), note
}

// pmCodecBrokenCopies names the bundle's installed libraries that a folder in
// dirs holds in a build this firmware cannot load. A library no folder holds is
// not named: there is no copy to replace.
func pmCodecBrokenCopies(dirs []string, installed func(pmCodecPackage) bool, loadProblem func(string) string) []string {
	var out []string
	for _, p := range pmCodecPackages {
		if !installed(p) {
			continue
		}
		for _, path := range pmCodecCopies(dirs, p.name) {
			if loadProblem(path) != "" {
				out = append(out, p.name)
				break
			}
		}
	}
	return out
}

// pmCodecPathFirst is an LD_LIBRARY_PATH with dir first and every other folder
// in its own order, with dir not repeated.
func pmCodecPathFirst(cur, dir string) string {
	out := []string{dir}
	for _, part := range strings.Split(cur, ":") {
		if part = strings.TrimSpace(part); part == "" || filepath.Clean(part) == filepath.Clean(dir) {
			continue
		}
		out = append(out, part)
	}
	return strings.Join(out, ":")
}

// pmCodecReplaces reports a library the bundle can stand in for, by its SONAME.
func pmCodecReplaces(name string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(name)))
	for _, p := range pmCodecPackages {
		if strings.ToLower(p.name) == base {
			return true
		}
	}
	return false
}

// pmCodecFixText is the launch card's advice for a program stopped by a copy of
// a library the bundle can replace with one built for this firmware's C library.
// "" for a library it does not hold.
func pmCodecFixText(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	for _, p := range pmCodecPackages {
		if !strings.EqualFold(p.name, base) {
			continue
		}
		if pmCodecInstalled(p) {
			return "JukaHub has a copy of " + base + " that loads here: start the port again."
		}
		return "JukaHub can add a copy of " + base + " built for this firmware's C library (about 140 KB): connect to Wi-Fi and start the port again."
	}
	return ""
}

// pmCodecPathEnv adds dir last on env's LD_LIBRARY_PATH — PortMaster's own
// place for libraries the firmware may lack (funcs.txt appends its libs after
// the system's) — so a copy the firmware has still wins.
func pmCodecPathEnv(env []string, dir string) []string {
	if dir == "" {
		return env
	}
	cur, _ := childEnvLookup(env, "LD_LIBRARY_PATH")
	if pmPathListHas(cur, dir) {
		return env
	}
	if cur == "" {
		return mergeGameProfileEnv(env, map[string]string{"LD_LIBRARY_PATH": dir})
	}
	return mergeGameProfileEnv(env, map[string]string{"LD_LIBRARY_PATH": cur + ":" + dir})
}

// pmCodecCoversLibs reports that every library a launch could not load is one
// the bundle supplies, so the diagnosis can point at JukaHub's download
// instead of telling the player to reinstall the port.
func pmCodecCoversLibs(names []string) bool {
	if len(names) == 0 {
		return false
	}
	for _, name := range names {
		found := false
		for _, p := range pmCodecPackages {
			if strings.EqualFold(p.name, name) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// pmCodecEnsure downloads and installs what pmCodecsNeeded still lists. Off the
// main thread; installBarUpdateRun is safe from it.
func pmCodecEnsure(ctx context.Context, gen uint64) error {
	missing := pmCodecsNeeded()
	if len(missing) == 0 {
		return nil
	}
	dir := pmCodecDir()
	if dir == "" {
		return errors.New("JukaHub has no data folder for them")
	}
	pmCodecInstallMu.Lock()
	defer pmCodecInstallMu.Unlock()
	// The card may have changed while this waited.
	missing = pmCodecsNeeded()
	if len(missing) == 0 {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, p := range missing {
		if err := ctx.Err(); err != nil {
			return err
		}
		installBarUpdateRun(gen, installPhaseDownload, 0, 0)
		deb := filepath.Join(dir, "."+filepath.Base(p.archive))
		if err := linuxPkgFetch(ctx, p.archive, deb, 0, &linuxPkgSum{SHA256: p.sha, Size: p.size}, nil); err != nil {
			return fmt.Errorf("%s from Ubuntu: %w", p.name, err)
		}
		installBarUpdateRun(gen, installPhaseExtract, 0, 0)
		err := pmCodecExtract(ctx, deb, dir, p)
		_ = os.Remove(deb)
		if err != nil {
			return fmt.Errorf("%s from Ubuntu: %w", p.name, err)
		}
	}
	if err := linuxPkgWriteFile(filepath.Join(dir, pmCodecMarker), []byte(pmCodecVersion+"\n")); err != nil {
		return err
	}
	if len(pmCodecsNeeded()) > 0 {
		return errors.New("the libraries did not finish installing")
	}
	logInfo("portmaster", "port libraries ready in %s: %s", dir, strings.Join(pmCodecInstalledNames(), " "))
	return nil
}

// pmCodecExtract takes only the one named library out of a verified Debian
// archive. Package paths are never used as output paths, and an ELF of another
// architecture, or with another SONAME, is refused before it replaces anything.
func pmCodecExtract(ctx context.Context, deb, dir string, p pmCodecPackage) error {
	f, err := os.Open(deb)
	if err != nil {
		return err
	}
	defer f.Close()
	r, done, err := privateGlibcDebData(f)
	if err != nil {
		return err
	}
	defer done()
	want := pmCodecDebTree + p.member
	tr := tar.NewReader(r)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("package has no %s", want)
		}
		if err != nil {
			return err
		}
		if strings.TrimPrefix(h.Name, "./") != want {
			continue
		}
		if (h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA) || h.Size != p.expanded {
			return fmt.Errorf("%s has an unexpected type or size", want)
		}
		out, err := os.CreateTemp(dir, "."+p.name+"-")
		if err != nil {
			return err
		}
		tmp := out.Name()
		defer os.Remove(tmp)
		_, copyErr := io.CopyN(out, tr, h.Size)
		syncErr := out.Sync()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if syncErr != nil {
			return syncErr
		}
		if closeErr != nil {
			return closeErr
		}
		lib, err := elf.Open(tmp)
		if err != nil {
			return err
		}
		sonames, sonameErr := lib.DynString(elf.DT_SONAME)
		valid := lib.Class == elf.ELFCLASS64 && lib.Machine == elf.EM_AARCH64 &&
			lib.Type == elf.ET_DYN && sonameErr == nil && slices.Contains(sonames, p.name)
		_ = lib.Close()
		if !valid {
			return fmt.Errorf("%s is not the expected ARM64 %s", want, p.name)
		}
		if err := os.Chmod(tmp, 0o644); err != nil {
			return err
		}
		return os.Rename(tmp, filepath.Join(dir, p.name))
	}
}
