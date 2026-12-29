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
//
// Moonlight New (JH-HF3M53) is a LÖVE front end with Moonlight Embedded 2.6.1
// behind it. Its own ports need libcairo.so.2, FFmpeg 4 (libavcodec.so.58,
// libavutil.so.56) and PulseAudio. Stock TrimUI 1.1.1 has FFmpeg 6
// (libavcodec.so.60) and none of those, so both programs stopped at the
// loader. CrossMix keeps the TrimUI-built libraries PortMaster expects in its
// System/lib folder; those copies need nothing newer than GLIBC_2.29. Each
// file is pinned by commit, size and SHA-256. This set is fetched only when a
// port that imports one of its libraries is installed, or when the port being
// launched imports one, so a LÖVE card without such a port does not download
// the 15 MB set.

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
	pmCodecVersion = "port-libs-2026-12-29-v2"
	// pmCodecCrossMixBase is the pinned CrossMix-OS System/lib folder, where the
	// stock TrimUI library set for PortMaster lives. The commit keeps the files
	// immutable; paths are never built from the archive (the file name is the
	// SONAME), and each download is checked against its own size and SHA-256.
	pmCodecCrossMixBase = "https://raw.githubusercontent.com/cizia64/CrossMix-OS/206d612fdef83972ed54a17de955125d0c0b3528/System/lib/"
	// pmLoveRuntimeFolder is PortMaster's LÖVE runtime.
	pmLoveRuntimeFolder = "love_11.5"
	// pmLoveRuntimeLib is the library that needs these three.
	pmLoveRuntimeLib = "liblove-11.5.so"
	// pmCodecDebTree is where Ubuntu's arm64 packages keep their libraries.
	pmCodecDebTree = "usr/lib/aarch64-linux-gnu/"
)

// pmCodecPackage is one library: the SONAME the loader looks for, the pinned
// Ubuntu package it comes from (or, when url is set, the pinned CrossMix
// System/lib file), the member taken out of a package, and both sizes. For a
// direct file url it is the ELF itself, so expanded equals size.
// loveOnly marks a library LÖVE's own runtime needs. portNeed marks one that
// is fetched only for ports that actually import it (Moonlight New's FFmpeg 4,
// PulseAudio and cairo libraries, and cairo for LÖVE). A package can be both
// when either condition supplies it. A card fetches the LÖVE audio set when it
// has a LÖVE runtime, and a port-needs library only when an installed port or
// the port being launched imports it.
type pmCodecPackage struct {
	name, archive, member, sha, url string
	size, expanded                  int64
	loveOnly                        bool
	portNeed                        bool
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
	// Moonlight New's LÖVE front end loads its bundled libtheoradec.so.1,
	// which needs libcairo.so.2; it belongs to the LÖVE fix as well as the
	// Moonlight set, so either trigger fetches it.
	{
		name: "libcairo.so.2", url: pmCodecCrossMixBase + "libcairo.so.2",
		sha:  "dd94a4b0b3c9cb464a17f9020dff2a3e20de61eef997ae1002c84184d2f7ef38",
		size: 718088, expanded: 718088, loveOnly: true, portNeed: true,
	},
	{
		name: "libavcodec.so.58", url: pmCodecCrossMixBase + "libavcodec.so.58",
		sha:  "7ce7f5691a2365c56bf52d48f7c14e0cc384d97e549a3f3f3c513488c0f40b9e",
		size: 9893392, expanded: 9893392, portNeed: true,
	},
	{
		name: "libavutil.so.56", url: pmCodecCrossMixBase + "libavutil.so.56",
		sha:  "12f93bcb933beecd2d259153c2da51bf23a85189b68d3b26aae460e784bffe36",
		size: 457496, expanded: 457496, portNeed: true,
	},
	{
		name: "libswresample.so.3", url: pmCodecCrossMixBase + "libswresample.so.3",
		sha:  "94260681b2cebf260f1b63d5a70c18abeb5746258a50dfb5831bb0c7dd11baeb",
		size: 84096, expanded: 84096, portNeed: true,
	},
	{
		name: "libdav1d.so.5", url: pmCodecCrossMixBase + "libdav1d.so.5",
		sha:  "48c7565ec8c46a326e66cbf763cf0fc93204bba0ea5e0f6ba9aadda3554b2276",
		size: 987592, expanded: 987592, portNeed: true,
	},
	{
		name: "libspeex.so.1", url: pmCodecCrossMixBase + "libspeex.so.1",
		sha:  "4b4f327f4dcb840ca3fed6cc614605fdc60a62b0ed4251cf5e7ce678afdb596a",
		size: 129080, expanded: 129080, portNeed: true,
	},
	{
		name: "libpulse-simple.so.0", url: pmCodecCrossMixBase + "libpulse-simple.so.0",
		sha:  "9d8b6f94760ce58f12b547756d3bf35a3abeee620d31e712d1d4adf1b4efd1d2",
		size: 18720, expanded: 18720, portNeed: true,
	},
	{
		name: "libpulse.so.0", url: pmCodecCrossMixBase + "libpulse.so.0",
		sha:  "09261052270d6427d7a6ae9f4f126f8643a05548bacfa5ea1cd092dc1404c04b",
		size: 321368, expanded: 321368, portNeed: true,
	},
	{
		name: "libpulsecommon-14.2.so", url: pmCodecCrossMixBase + "libpulsecommon-14.2.so",
		sha:  "438f800e6cae9ac3f5424c182799bcc6408e868dc201e1d94bf83d538232abbe",
		size: 511864, expanded: 511864, portNeed: true,
	},
	{
		name: "libasyncns.so.0", url: pmCodecCrossMixBase + "libasyncns.so.0",
		sha:  "4bcd911471207f56805cd66c222b0009b064aaca75559a355c0e4607120b3e3f",
		size: 22776, expanded: 22776, portNeed: true,
	},
	{
		name: "libsystemd.so.0", url: pmCodecCrossMixBase + "libsystemd.so.0",
		sha:  "42103fc7a43f434d10fefeb28390aac15afe810881597bbe11620709ba07016b",
		size: 714112, expanded: 714112, portNeed: true,
	},
	{
		name: "liblzma.so.5", url: pmCodecCrossMixBase + "liblzma.so.5",
		sha:  "8cd9f1ee1383c5a04614f61cd81db012c0245b87cc6f7b12c19a072ccc792775",
		size: 154232, expanded: 154232, portNeed: true,
	},
	{
		name: "libzstd.so.1", url: pmCodecCrossMixBase + "libzstd.so.1",
		sha:  "2b6c1b1fedc02c64d03feb8d0df13c5b60e648d511641ae0471750d74f2e8843",
		size: 591728, expanded: 591728, portNeed: true,
	},
	{
		name: "liblz4.so.1", url: pmCodecCrossMixBase + "liblz4.so.1",
		sha:  "14028574890a11b96019169dbe234b5f1f539f7c1a76cdbc9bfee8eab267b6a1",
		size: 120976, expanded: 120976, portNeed: true,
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

// pmLoveOnCard reports a LÖVE runtime a port can start from the card:
// PortMaster's own LÖVE runtime folder, or a port that brings its own
// liblove-11.5.so (Moonlight New does).
func pmLoveOnCard(control string) bool {
	if pmLoveRuntimeDir(control) != "" {
		return true
	}
	root := strings.TrimSpace(portMasterSDRoot)
	if root == "" {
		return false
	}
	for _, rel := range []string{"Data/ports", "Roms/PORTS", "Roms/Ports", "Ports"} {
		dir := filepath.Join(root, filepath.FromSlash(rel))
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() && regularFile(filepath.Join(dir, e.Name(), "libs", pmLoveRuntimeLib)) {
				return true
			}
		}
	}
	return false
}

// pmMoonlightNeed reports whether a library name belongs to the Moonlight set
// that folds out of the LÖVE audio set.
func pmMoonlightNeed(name string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(name)))
	for _, p := range pmCodecPackages {
		if p.portNeed && strings.ToLower(p.name) == base {
			return true
		}
	}
	return false
}

// pmMoonlightName reports a script or port folder that names Moonlight New.
func pmMoonlightName(name string) bool {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return strings.Contains(b.String(), "moonlight")
}

// pmPortDirNeedsMoonlight reports a port folder whose programs or libraries
// import one of the Moonlight libraries. The walk is shallow and bounded so
// looking across the card's ports stays quick.
func pmPortDirNeedsMoonlight(dir string) bool {
	if dir == "" || !dirExists(dir) {
		return false
	}
	if pmMoonlightName(filepath.Base(dir)) {
		return true
	}
	files := 0
	var walk func(d string, depth int) bool
	walk = func(d string, depth int) bool {
		entries, err := os.ReadDir(d)
		if err != nil {
			return false
		}
		for _, e := range entries {
			if files >= 200 {
				return false
			}
			name := e.Name()
			p := filepath.Join(d, name)
			if e.IsDir() {
				if depth >= 2 || strings.HasPrefix(name, ".") {
					continue
				}
				if walk(p, depth+1) {
					return true
				}
				continue
			}
			if !e.Type().IsRegular() {
				continue
			}
			files++
			if pmMoonlightNeed(name) {
				return true
			}
			f, err := os.Open(p)
			if err != nil {
				continue
			}
			var magic [4]byte
			_, readErr := io.ReadFull(f, magic[:])
			_ = f.Close()
			if readErr != nil || string(magic[:]) != "\x7fELF" {
				continue
			}
			info, err := os.Stat(p)
			if err != nil || info.Size() > 64<<20 {
				continue
			}
			lib, err := elf.Open(p)
			if err != nil {
				continue
			}
			needed, err := lib.ImportedLibraries()
			_ = lib.Close()
			if err != nil {
				continue
			}
			for _, n := range needed {
				if pmMoonlightNeed(n) {
					return true
				}
			}
		}
		return false
	}
	return walk(dir, 0)
}

// pmScriptPortDir finds the folder of an installed port from its script: its
// metadata folder, or the sibling folder named like the script.
func pmScriptPortDir(script string) string {
	if dir := strings.TrimSpace(portMetaFor(script).Dir); dir != "" {
		return dir
	}
	base := strings.TrimSuffix(filepath.Base(script), filepath.Ext(script))
	parent := filepath.Dir(script)
	entries, err := os.ReadDir(parent)
	if err != nil {
		return ""
	}
	want := strings.ToLower(strings.NewReplacer(" ", "", "-", "", "_", "").Replace(base))
	for _, e := range entries {
		if e.IsDir() && strings.ToLower(strings.NewReplacer(" ", "", "-", "", "_", "").Replace(e.Name())) == want {
			return filepath.Join(parent, e.Name())
		}
	}
	return ""
}

// pmPortNeedsMoonlight reports the port in script, when it exists.
func pmPortNeedsMoonlight(script string) bool {
	if script == "" {
		return false
	}
	if pmMoonlightName(strings.TrimSuffix(filepath.Base(script), filepath.Ext(script))) {
		return true
	}
	return pmPortDirNeedsMoonlight(pmScriptPortDir(script))
}

// pmMoonlightPortOnCard reports an installed port that needs the Moonlight
// library set: a port folder or script named Moonlight, or one whose ELF files
// import one of the set's libraries.
func pmMoonlightPortOnCard() bool {
	root := strings.TrimSpace(portMasterSDRoot)
	if root == "" {
		return false
	}
	for _, rel := range []string{"Data/ports", "Roms/PORTS", "Roms/Ports", "Ports"} {
		dir := filepath.Join(root, filepath.FromSlash(rel))
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			if e.IsDir() {
				if pmPortDirNeedsMoonlight(p) {
					return true
				}
				continue
			}
			if e.Type().IsRegular() && strings.EqualFold(filepath.Ext(e.Name()), ".sh") && pmMoonlightName(e.Name()) {
				return true
			}
		}
	}
	return false
}

// pmCodecForSets keeps the missing packages this card or launch needs: the
// LÖVE audio libraries with any LÖVE runtime, and port-needs libraries only
// when an installed port or the port being launched actually imports them.
func pmCodecForSets(missing []pmCodecPackage, love, portNeed bool) []pmCodecPackage {
	var out []pmCodecPackage
	for _, p := range missing {
		// A package marked for both conditions is needed when either holds.
		if p.loveOnly && p.portNeed {
			if !love && !portNeed {
				continue
			}
		} else if p.loveOnly && !love || p.portNeed && !portNeed {
			continue
		}
		out = append(out, p)
	}
	return out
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
// from the card is missing or unusable here. The LÖVE audio libraries count
// when a LÖVE runtime is on the card; the Moonlight set counts only when a
// port that imports one of its libraries is installed or is being launched;
// the common ones, such as libjpeg.so.8, count for every port.
func pmCodecsNeeded() []pmCodecPackage {
	return pmCodecsNeededFor("")
}

// pmCodecsNeededFor is pmCodecsNeeded with the port script being launched
// ("" when none is known).
func pmCodecsNeededFor(script string) []pmCodecPackage {
	if !pmRuntimeApplies() {
		return nil
	}
	control := portRealControlFolder()
	if control == "" {
		return nil
	}
	return pmCodecsNeededWith(control, script)
}

// pmCodecsNeededWith is the gate for a known PortMaster folder, separated from
// the device check so the tests can drive it.
func pmCodecsNeededWith(control, script string) []pmCodecPackage {
	love := pmLoveOnCard(control)
	moonlight := pmPortNeedsMoonlight(script) || pmMoonlightPortOnCard()
	return pmCodecForSets(pmCodecMissing(control), love, moonlight)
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
		return "JukaHub can add a copy of " + base + " built for this firmware's C library: connect to Wi-Fi and start the port again."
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
	return pmCodecEnsureFor(ctx, gen, "")
}

// pmCodecEnsureFor is pmCodecEnsure for the port script being launched, so a
// launch-triggered download keeps the Moonlight set for that port.
func pmCodecEnsureFor(ctx context.Context, gen uint64, script string) error {
	missing := pmCodecsNeededFor(script)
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
	missing = pmCodecsNeededFor(script)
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
		if p.url != "" {
			if err := pmCodecFetchRaw(ctx, p, dir); err != nil {
				return fmt.Errorf("%s from %s: %w", p.name, pmCodecSource(p), err)
			}
			continue
		}
		deb := filepath.Join(dir, "."+filepath.Base(p.archive))
		if err := linuxPkgFetch(ctx, p.archive, deb, 0, &linuxPkgSum{SHA256: p.sha, Size: p.size}, nil); err != nil {
			return fmt.Errorf("%s from %s: %w", p.name, pmCodecSource(p), err)
		}
		installBarUpdateRun(gen, installPhaseExtract, 0, 0)
		err := pmCodecExtract(ctx, deb, dir, p)
		_ = os.Remove(deb)
		if err != nil {
			return fmt.Errorf("%s from %s: %w", p.name, pmCodecSource(p), err)
		}
	}
	if err := linuxPkgWriteFile(filepath.Join(dir, pmCodecMarker), []byte(pmCodecVersion+"\n")); err != nil {
		return err
	}
	if len(pmCodecsNeededFor(script)) > 0 {
		return errors.New("the libraries did not finish installing")
	}
	logInfo("portmaster", "port libraries ready in %s: %s", dir, strings.Join(pmCodecInstalledNames(), " "))
	return nil
}

// pmCodecSource names where a package's library comes from, for errors.
func pmCodecSource(p pmCodecPackage) string {
	if p.url != "" {
		return "CrossMix"
	}
	return "Ubuntu"
}

// pmCodecCheckELF refuses a file that is not an ARM64 shared library with the
// SONAME the loader will ask for.
func pmCodecCheckELF(path, name string) error {
	lib, err := elf.Open(path)
	if err != nil {
		return err
	}
	defer lib.Close()
	sonames, sonameErr := lib.DynString(elf.DT_SONAME)
	valid := lib.Class == elf.ELFCLASS64 && lib.Machine == elf.EM_AARCH64 &&
		lib.Type == elf.ET_DYN && sonameErr == nil && slices.Contains(sonames, name)
	if !valid {
		return fmt.Errorf("%s is not the expected ARM64 %s", path, name)
	}
	return nil
}

// pmCodecFetchRaw downloads one pinned CrossMix System/lib file and installs
// it under its SONAME after checking its size, SHA-256 and ELF header.
func pmCodecFetchRaw(ctx context.Context, p pmCodecPackage, dir string) error {
	if p.url == "" || !strings.HasPrefix(p.url, pmCodecCrossMixBase) || !strings.HasSuffix(p.url, "/"+p.name) {
		return fmt.Errorf("refusing library URL %q", p.url)
	}
	tmp := filepath.Join(dir, "."+p.name+".download")
	defer os.Remove(tmp)
	if err := downloadFileWithProgressCtx(ctx, p.url, tmp, nil); err != nil {
		return err
	}
	info, err := os.Stat(tmp)
	if err != nil {
		return err
	}
	if info.Size() != p.size {
		return fmt.Errorf("downloaded size %d does not match the pinned %d", info.Size(), p.size)
	}
	sum, err := privateGlibcFileSHA(tmp)
	if err != nil {
		return err
	}
	if sum != p.sha {
		return errors.New("the download did not match its pinned SHA-256")
	}
	if err := pmCodecCheckELF(tmp, p.name); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, p.name))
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
		if err := pmCodecCheckELF(tmp, p.name); err != nil {
			return err
		}
		if err := os.Chmod(tmp, 0o644); err != nil {
			return err
		}
		return os.Rename(tmp, filepath.Join(dir, p.name))
	}
}
