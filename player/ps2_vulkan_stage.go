package main

// ps2_vulkan_stage.go — the Vulkan loader ARMSX2 needs on the PowerVR
// handhelds, put on the card by JukaHub itself.
//
// Juka, 2026-12-10: "ARMSX2 not rendering (see logs)", with two reports: Auto
// Modellista on a Brick (JH-MBBAHY) and Gran Turismo 3 on a Smart Pro
// (JH-YHRPUJ). Both ran — the game booted, its sound played, the frame counter
// said 50 and 60 FPS — on a black screen: "None Graphics Driver Info: Null host
// device (no graphics API)", the core's Null GS (ps2_video.go). So had every
// PS2 report before them, and JukaHub's own log named the difference each
// time. The starts that never drew say "PS2: private Vulkan loader is not
// staged; using the firmware's library"; the one start on record that did draw
// (JH-N9PNBM, Bust-A-Bloc on a Smart Pro, ARMSX2's own counter at "GS 75% …
// GPU 93%") says "PS2: app-local Vulkan loader, IMG ICD, and RetroArch launch
// settings prepared". That folder (ps2_vulkan_env.go) had only ever been put
// on a card by hand: nothing in JukaHub made it, so no card but the one it was
// tried on had it.
//
// Why the firmware's own library is not enough. The A133P handhelds' Vulkan
// comes from Imagination's driver package (the firmware's GLES reports "build
// 1.19@6345021"): the driver itself is libVK_IMG.so, and the libvulkan.so.1
// beside it is that package's own small loader, not Khronos's — it has no
// vkEnumerateInstanceVersion, the call a program asks "is this Vulkan 1.1?"
// with. RetroArch's own Vulkan driver does without the call and draws
// (RetroArch issue #18206 shows it on a Smart Pro). ARMSX2 does not: it is
// PCSX2's Vulkan renderer, which needs Vulkan 1.1, and since ARMSX2 PR #696 the
// core opens the Vulkan library itself before it asks RetroArch for a Vulkan
// context. With the firmware's library that fails, the core asks for desktop
// OpenGL instead, a RetroArch built for OpenGL ES refuses, and the core says
// "No hardware context this core can use; falling back to Null GS. Nothing
// will be drawn." — whatever renderer is chosen, the software one included,
// which shows its picture through the same context.
//
// So where the firmware has the PowerVR driver and a loader without that call
// (or none), a PS2 start first fetches Khronos's loader as Ubuntu builds it
// for arm64 — noble's libvulkan1, about half a megabyte, through the same
// signed chain the private C runtime comes through (glibc_runtime.go: Ubuntu's
// Release signature, the Packages index's SHA-256, the package's SHA-256) —
// and writes the driver manifest that loader reads, naming the firmware's
// libVK_IMG.so. Both go into <data>/ps2-vulkan-probe, the folder
// ps2_vulkan_env.go puts first on RetroArch's library path. The loader is
// built for Ubuntu's glibc, so it is used only by a start that runs RetroArch
// on JukaHub's C library, which ARMSX2 needs anyway (its core asks for glibc
// 2.35; the firmware's is 2.33). A folder someone staged by hand is used as it
// is and never replaced while it is complete.
//
// Not measured here: this was written without a handheld. That the folder is
// what makes ARMSX2 draw is the reports' evidence above; that Ubuntu's build of
// the loader does what the hand-staged one did is the assumption, and a start
// says in JukaHub's log, on the launch card and in the report which loader it
// was given.

import (
	"archive/tar"
	"bytes"
	"context"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// ps2VulkanPackage is Ubuntu noble's package of Khronos's loader.
	ps2VulkanPackage = "libvulkan1"
	// ps2VulkanManifestName is the driver manifest the loader is pointed at.
	ps2VulkanManifestName = "img_icd.json"
	// ps2VulkanMarkerName is written last into a folder JukaHub staged; a
	// folder without it was put there by hand.
	ps2VulkanMarkerName = ".jukahub-vulkan.json"
	// ps2VulkanStagePrefix names the folder a fetch is unpacked into, beside
	// the one it becomes.
	ps2VulkanStagePrefix = ".ps2-vulkan-stage-"
	// ps2VulkanAPI is the API version the manifest declares for a driver
	// that answers for Vulkan 1.1 itself. The loader only reads it as "1.1 or
	// newer": it then asks the driver (vkEnumerateInstanceVersion) and uses
	// that answer. ps2VulkanAPIOld is declared for a driver that has no such
	// call: the loader then treats it as a 1.0 driver, which is all such a
	// driver can be asked for (ps2VulkanDriverAPI).
	ps2VulkanAPI    = "1.1.0"
	ps2VulkanAPIOld = "1.0.0"
	// ps2VulkanLoaderMax bounds the loader's file (Ubuntu's is about 0.5 MB).
	ps2VulkanLoaderMax = int64(8 << 20)
	// ps2VulkanRetry spaces the fetches after one failed: until then a PS2
	// game starts without waiting for another try.
	ps2VulkanRetry = 10 * time.Minute
	// ps2VulkanWarmDelay is how long after JukaHub starts the loader is
	// fetched ahead of a game, where ARMSX2 is already set up.
	ps2VulkanWarmDelay = 90 * time.Second
)

// ps2VulkanLibDirs are where a TrimUI firmware keeps its GPU libraries.
var ps2VulkanLibDirs = []string{"/usr/lib", "/usr/lib64", "/lib", "/lib64", "/usr/trimui/lib", "/usr/lib/aarch64-linux-gnu", "/lib/aarch64-linux-gnu"}

// ps2VulkanLoaderNames are the names a program opens the loader by
// (RetroArch and PCSX2 both try them in this order). The card is FAT, so the
// second is a copy, not a link.
var ps2VulkanLoaderNames = []string{"libvulkan.so.1", "libvulkan.so"}

// ps2VulkanFirmware is what the firmware has for Vulkan.
type ps2VulkanFirmware struct {
	// Loader is the firmware's libvulkan.so.1 ("" for none); Read reports
	// that its symbols could be read, and Old that vkEnumerateInstanceVersion
	// is not among them: a loader from before Vulkan 1.1.
	Loader string
	Read   bool
	Old    bool
	// ICD is the PowerVR driver a loader hands the calls to ("" for none).
	ICD string
}

// ps2VulkanFirmwareLook reads it once: the firmware does not change while
// JukaHub runs. A few stats and one library's symbol table.
var ps2VulkanFirmwareLook = sync.OnceValue(func() ps2VulkanFirmware {
	return ps2VulkanFirmwareIn(ps2VulkanLibDirs)
})

// ps2VulkanFirmwareIn is ps2VulkanFirmwareLook for the library folders dirs.
func ps2VulkanFirmwareIn(dirs []string) ps2VulkanFirmware {
	var fw ps2VulkanFirmware
	for _, dir := range dirs {
		for _, name := range ps2VulkanLoaderNames {
			if p := filepath.Join(dir, name); fw.Loader == "" && regularFile(p) {
				fw.Loader = p
			}
		}
		// The driver by its own name, then by its versioned one
		// (libVK_IMG.so.1.19.6345021) where the links are missing.
		for _, name := range []string{"libVK_IMG.so", "libVK_IMG.so.1"} {
			if p := filepath.Join(dir, name); fw.ICD == "" && regularFile(p) {
				fw.ICD = p
			}
		}
	}
	if fw.ICD == "" {
		for _, dir := range dirs {
			matches, _ := filepath.Glob(filepath.Join(dir, "libVK_IMG.so.*"))
			sort.Strings(matches)
			for _, m := range matches {
				if fw.ICD == "" && regularFile(m) {
					fw.ICD = m
				}
			}
		}
	}
	if fw.ICD == "" {
		fw.ICD = ps2VulkanICDFromManifests(ps2VulkanManifestDirs, dirs)
	}
	if fw.Loader != "" {
		if f, err := elf.Open(fw.Loader); err == nil {
			has, ok := ps2VulkanDefines(f, "vkEnumerateInstanceVersion")
			_ = f.Close()
			fw.Read, fw.Old = ok, ok && !has
		}
		if !fw.Read {
			// A library stripped of its section table still holds the name of
			// every symbol it defines: a Vulkan loader names vkCreateInstance,
			// and one for Vulkan 1.1 names the version call too.
			names := [][]byte{[]byte("vkCreateInstance\x00"), []byte("vkEnumerateInstanceVersion\x00")}
			if found, err := ps2FileHas(fw.Loader, names, 64<<20); err == nil && found[0] {
				fw.Read, fw.Old = true, !found[1]
			}
		}
	}
	return fw
}

// ps2VulkanManifestDirs are where a firmware that registers its Vulkan driver
// keeps the manifest (the PowerVR handhelds register none: their own loader
// has the driver's name built in).
var ps2VulkanManifestDirs = []string{"/usr/share/vulkan/icd.d", "/etc/vulkan/icd.d", "/usr/local/share/vulkan/icd.d", "/usr/trimui/share/vulkan/icd.d"}

// ps2VulkanICDFromManifests is the driver the first readable manifest in
// manifestDirs names, where that file is there: by its full path, beside the
// manifest, or in one of libDirs. "" when no manifest names one.
func ps2VulkanICDFromManifests(manifestDirs, libDirs []string) string {
	for _, dir := range manifestDirs {
		matches, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		sort.Strings(matches)
		for _, m := range matches {
			raw, err := os.ReadFile(m)
			if err != nil || len(raw) > 64<<10 {
				continue
			}
			var doc struct {
				ICD struct {
					Library string `json:"library_path"`
				} `json:"ICD"`
			}
			lib := ""
			if json.Unmarshal(raw, &doc) == nil {
				lib = strings.TrimSpace(doc.ICD.Library)
			}
			switch {
			case lib == "":
			case filepath.IsAbs(lib):
				if regularFile(lib) {
					return lib
				}
			case strings.ContainsRune(lib, '/'):
				if p := filepath.Join(filepath.Dir(m), lib); regularFile(p) {
					return p
				}
			default:
				for _, d := range libDirs {
					if p := filepath.Join(d, lib); regularFile(p) {
						return p
					}
				}
			}
		}
	}
	return ""
}

// ps2VulkanDefines reports whether the library f defines every one of names
// among its dynamic symbols; ok is false when it has no table to read.
func ps2VulkanDefines(f *elf.File, names ...string) (all, ok bool) {
	syms, err := f.DynamicSymbols()
	if err != nil || len(syms) == 0 {
		return false, false
	}
	defined := map[string]bool{}
	for _, s := range syms {
		if s.Section != elf.SHN_UNDEF {
			defined[s.Name] = true
		}
	}
	for _, name := range names {
		if !defined[name] {
			return false, true
		}
	}
	return true, true
}

// ps2VulkanWanted reports whether ARMSX2 needs JukaHub's loader on this
// handheld, and why or why not, for the log and the card: the firmware has
// the PowerVR driver, and its own loader is one from before Vulkan 1.1 or is
// not there at all. Never on a PC, and never on a firmware whose loader
// already answers for 1.1 (the Smart Pro S's Mali has its own).
func ps2VulkanWanted() (bool, string) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "arm64" || ps2SoC() == "" {
		return false, ""
	}
	fw := ps2VulkanFirmwareLook()
	switch {
	case fw.ICD == "":
		return false, "the firmware has no Vulkan driver JukaHub can name (no libVK_IMG.so, and no manifest that names one)"
	case fw.Loader == "":
		return true, "the firmware has the Vulkan driver " + fw.ICD + " and no loader for it"
	case !fw.Read:
		return false, "the firmware's Vulkan loader " + fw.Loader + " could not be read"
	case fw.Old:
		return true, "the firmware's Vulkan loader " + fw.Loader + " is from before Vulkan 1.1 (no vkEnumerateInstanceVersion), which ARMSX2 asks for"
	}
	return false, "the firmware's own Vulkan loader answers for Vulkan 1.1"
}

// ── The folder ───────────────────────────────────────────────────────────

// ps2VulkanMarker is .jukahub-vulkan.json: what JukaHub staged, and for
// which driver.
type ps2VulkanMarker struct {
	Package string `json:"package"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	// Loader is the file the package carried (libvulkan.so.1.3.275), ICD the
	// firmware's driver the manifest names and API the version it declares.
	Loader string `json:"loader,omitempty"`
	ICD    string `json:"icd"`
	API    string `json:"api,omitempty"`
	Staged string `json:"staged,omitempty"`
	// RendererChecked is set once a renderer picked by hand before the loader
	// was there has been looked at (ps2VulkanRendererCheck).
	RendererChecked bool `json:"rendererChecked,omitempty"`
}

// ps2VulkanDir is the folder the loader lives in, "" without a data folder.
func ps2VulkanDir() string {
	dataDir, err := P().DataDir()
	if err != nil || !filepath.IsAbs(dataDir) {
		return ""
	}
	return filepath.Join(dataDir, ps2VulkanProbeFolder)
}

// ps2VulkanComplete reports whether dir holds a loader under both names and
// the driver manifest: what a start needs to use it.
func ps2VulkanComplete(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	for _, name := range ps2VulkanLoaderNames {
		if !regularFile(filepath.Join(dir, name)) {
			return false
		}
	}
	return regularFile(filepath.Join(dir, ps2VulkanManifestName))
}

// ps2VulkanReadMarker is dir's marker; ours is false for a folder JukaHub did
// not stage.
func ps2VulkanReadMarker(dir string) (m ps2VulkanMarker, ours bool) {
	raw, err := os.ReadFile(filepath.Join(dir, ps2VulkanMarkerName))
	if err != nil || len(raw) > 16<<10 || json.Unmarshal(raw, &m) != nil {
		return ps2VulkanMarker{}, false
	}
	return m, m.Package != ""
}

// ps2VulkanWriteMarker writes dir's marker.
func ps2VulkanWriteMarker(dir string, m ps2VulkanMarker) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWrite(filepath.Join(dir, ps2VulkanMarkerName), append(data, '\n'), 0o644)
}

// ps2VulkanDriverAPI is the API version to declare for the driver at icd:
// ps2VulkanAPI for one whose file names vkEnumerateInstanceVersion (a driver
// for Vulkan 1.1 or newer answers that call, and the name is in its file for
// the loader to ask by), ps2VulkanAPIOld for one that does not, and
// ps2VulkanAPI when the file cannot be read (the PowerVR driver these
// handhelds ship is one for 1.1 and newer).
func ps2VulkanDriverAPI(icd string) string {
	found, err := ps2FileHas(icd, [][]byte{[]byte("vkEnumerateInstanceVersion\x00")}, 256<<20)
	if err == nil && !found[0] {
		return ps2VulkanAPIOld
	}
	return ps2VulkanAPI
}

// ps2VulkanManifestText is the driver manifest Khronos's loader reads: the
// firmware's driver by its full path, so nothing depends on where the loader
// looks for libraries, and the API version to take it for.
func ps2VulkanManifestText(icd, api string) []byte {
	var doc struct {
		Format string `json:"file_format_version"`
		ICD    struct {
			Library string `json:"library_path"`
			API     string `json:"api_version"`
		} `json:"ICD"`
	}
	doc.Format = "1.0.0"
	doc.ICD.Library, doc.ICD.API = icd, api
	data, err := json.MarshalIndent(doc, "", "    ")
	if err != nil {
		return nil
	}
	return append(data, '\n')
}

// ps2VulkanFail is the last fetch that failed: a PS2 game does not wait for
// another one until ps2VulkanRetry has passed (by the monotonic clock: the
// handheld's own may jump when the network sets it).
var ps2VulkanFail struct {
	mu  sync.Mutex
	at  time.Time
	why string
}

// ps2VulkanFailNote records a failed fetch (why) or, with "", a good one.
func ps2VulkanFailNote(why string) {
	ps2VulkanFail.mu.Lock()
	defer ps2VulkanFail.mu.Unlock()
	ps2VulkanFail.why = why
	if why == "" {
		ps2VulkanFail.at = time.Time{}
		return
	}
	ps2VulkanFail.at = time.Now()
}

// ps2VulkanFailed is the last failed fetch's reason, and whether it is recent
// enough to hold the next one off.
func ps2VulkanFailed() (why string, heldOff bool) {
	ps2VulkanFail.mu.Lock()
	defer ps2VulkanFail.mu.Unlock()
	if ps2VulkanFail.at.IsZero() {
		return "", false
	}
	since := time.Since(ps2VulkanFail.at)
	return ps2VulkanFail.why, since >= 0 && since < ps2VulkanRetry
}

// ps2VulkanMissing reports whether a PS2 start has the loader to fetch first:
// this handheld needs it (ps2VulkanWanted), RetroArch may start on JukaHub's C
// library (the loader is built for it), the folder is not complete, and no
// fetch failed in the last minutes. A few stats: cheap enough for the main
// thread (ps2Inspect).
func ps2VulkanMissing() bool {
	if !raGlibcWanted() {
		return false
	}
	if want, _ := ps2VulkanWanted(); !want {
		return false
	}
	dir := ps2VulkanDir()
	if dir == "" || ps2VulkanComplete(dir) {
		return false
	}
	_, heldOff := ps2VulkanFailed()
	return !heldOff
}

// ── The fetch ────────────────────────────────────────────────────────────

// ps2VulkanLoaderMember reports whether a package member is the loader's own
// file: a regular file named libvulkan.so.1 or libvulkan.so.1.<version> in one
// of the arm64 library folders (the soname beside it is a link to it).
func ps2VulkanLoaderMember(name string, typeflag byte) bool {
	if typeflag != tar.TypeReg {
		return false
	}
	name = strings.TrimPrefix(name, "./")
	base := path.Base(name)
	if base != ps2VulkanLoaderNames[0] && !strings.HasPrefix(base, ps2VulkanLoaderNames[0]+".") {
		return false
	}
	for _, tree := range privateRuntimeLibTrees {
		if path.Dir(name)+"/" == tree {
			return true
		}
	}
	return false
}

// ps2VulkanLoaderFromDeb reads the loader out of Ubuntu's package at deb: its
// bytes and the name the package gives it.
func ps2VulkanLoaderFromDeb(deb string) ([]byte, string, error) {
	f, err := os.Open(deb)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	r, done, err := privateGlibcDebData(f)
	if err != nil {
		return nil, "", err
	}
	defer done()
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, "", errors.New("the package holds no " + ps2VulkanLoaderNames[0])
		}
		if err != nil {
			return nil, "", err
		}
		if !ps2VulkanLoaderMember(h.Name, h.Typeflag) {
			continue
		}
		if h.Size <= 0 || h.Size > ps2VulkanLoaderMax {
			return nil, "", fmt.Errorf("%s in the package has an odd size (%d bytes)", path.Base(h.Name), h.Size)
		}
		data, err := io.ReadAll(io.LimitReader(tr, h.Size+1))
		if err != nil {
			return nil, "", err
		}
		if int64(len(data)) != h.Size {
			return nil, "", fmt.Errorf("%s in the package is cut short", path.Base(h.Name))
		}
		return data, path.Base(h.Name), nil
	}
}

// ps2VulkanCheckLoader says why data is not a loader ARMSX2 can use here: a
// 64-bit ARM shared library that defines the loader's entry points, the one
// the firmware's lacks among them.
func ps2VulkanCheckLoader(data []byte) error {
	f, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("it is not an ELF library: %w", err)
	}
	defer f.Close()
	if f.Class != elf.ELFCLASS64 || f.Machine != elf.EM_AARCH64 || f.Type != elf.ET_DYN {
		return errors.New("it is not a 64-bit ARM shared library")
	}
	if all, ok := ps2VulkanDefines(f, "vkCreateInstance", "vkGetInstanceProcAddr", "vkEnumerateInstanceVersion"); !ok || !all {
		return errors.New("it does not define the Vulkan 1.1 loader's entry points")
	}
	return nil
}

// ps2VulkanSweepStages removes what a fetch that was cut short left in
// parent. Under privateRuntimeInstallMu.
func ps2VulkanSweepStages(parent string) {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), ps2VulkanStagePrefix) {
			_ = os.RemoveAll(filepath.Join(parent, e.Name()))
		}
	}
}

// ps2VulkanInstall fetches the loader and stages the folder, where this
// handheld needs it and the folder is not complete yet; nil when there is
// nothing to do. Off the main thread: it downloads Ubuntu's signed indexes
// (a few MB, kept for the private C runtime's next look) and the package.
// phase names each step; progress gets download bytes.
func ps2VulkanInstall(ctx context.Context, phase func(phase, detail string), progress func(done, total int64)) error {
	want, why := ps2VulkanWanted()
	dir := ps2VulkanDir()
	if !want || dir == "" {
		return nil
	}
	fw := ps2VulkanFirmwareLook()
	base, err := privateGlibcBase()
	if err != nil {
		return err
	}
	// One install at a time over the lists folder and the accepted Release
	// dates the private C runtime's install reads and writes.
	privateRuntimeInstallMu.Lock()
	defer privateRuntimeInstallMu.Unlock()
	if ps2VulkanComplete(dir) {
		return nil // another start put it there meanwhile
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return err
	}
	phase(installPhaseResolving, "A Vulkan loader for ARMSX2 (Ubuntu's "+ps2VulkanPackage+")")
	entries, err := privateRuntimeResolveNames(ctx, base, []string{ps2VulkanPackage})
	if err != nil {
		return fmt.Errorf("Ubuntu's package index: %w", err)
	}
	e := entries[ps2VulkanPackage]
	if !linuxPkgEntryUsable(e) {
		return errors.New("Ubuntu's index lists no usable " + ps2VulkanPackage + " for " + linuxPkgArch)
	}
	deb := filepath.Join(base, "debs", ps2VulkanPackage+".deb")
	phase(installPhaseDownload, "Ubuntu's "+ps2VulkanPackage+" "+e.Version)
	if err := linuxPkgFetch(ctx, e.Filename, deb, 0, &linuxPkgSum{SHA256: e.SHA256, Size: e.Size}, progress); err != nil {
		return fmt.Errorf("%s: %w", ps2VulkanPackage, err)
	}
	defer os.Remove(deb)
	phase(installPhaseExtract, "The Vulkan loader")
	lib, name, err := ps2VulkanLoaderFromDeb(deb)
	if err != nil {
		return fmt.Errorf("Ubuntu's %s %s: %w", ps2VulkanPackage, e.Version, err)
	}
	if err := ps2VulkanCheckLoader(lib); err != nil {
		return fmt.Errorf("%s from Ubuntu's %s %s: %w", name, ps2VulkanPackage, e.Version, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	ps2VulkanSweepStages(parent)
	stage, err := os.MkdirTemp(parent, ps2VulkanStagePrefix)
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, n := range ps2VulkanLoaderNames {
		if err := os.WriteFile(filepath.Join(stage, n), lib, 0o755); err != nil {
			return err
		}
	}
	api := ps2VulkanDriverAPI(fw.ICD)
	if err := os.WriteFile(filepath.Join(stage, ps2VulkanManifestName), ps2VulkanManifestText(fw.ICD, api), 0o644); err != nil {
		return err
	}
	// The files reach the card before the marker that says they are whole.
	if err := syncDisks(); err != nil {
		logWarn("library", "PS2: %v", err)
	}
	marker := ps2VulkanMarker{Package: ps2VulkanPackage, Version: e.Version, SHA256: e.SHA256, Loader: name, ICD: fw.ICD, API: api}
	marker.Staged = time.Now().UTC().Format(time.RFC3339)
	if err := ps2VulkanWriteMarker(stage, marker); err != nil {
		return err
	}
	// A folder that is there and incomplete (a copy by hand that stopped
	// halfway, a file the card lost) makes room: a complete one never gets
	// here.
	if _, err := os.Lstat(dir); err == nil {
		old := dir + ".old"
		_ = os.RemoveAll(old)
		if err := os.Rename(dir, old); err != nil {
			return fmt.Errorf("could not move the incomplete %s aside: %w", dir, err)
		}
		defer os.RemoveAll(old)
	}
	if err := os.Rename(stage, dir); err != nil {
		return err
	}
	// What the renderers failed with before was the missing loader's doing,
	// not theirs: the next start begins the list again (ps2RendererWanted).
	ps2RecordUpdate(func(r *ps2Record) { r.RendererFailed, r.RendererCore = nil, "" })
	logInfo("library", "PS2: Vulkan loader for ARMSX2 staged in %s: %s from Ubuntu's %s %s, with the firmware's driver %s declared as Vulkan %s (%s)",
		dir, name, ps2VulkanPackage, e.Version, fw.ICD, api, why)
	return nil
}

// ps2VulkanStageStep is ps2Setup's step for the loader. It never fails a
// setup: a card that cannot reach Ubuntu still gets its core and its BIOS, the
// reason is said once and kept for the launch card, and the games start
// without another try for ps2VulkanRetry. Off the main thread.
func ps2VulkanStageStep(ctx context.Context, phase func(phase, detail string), progress func(done, total int64)) {
	err := ps2VulkanInstall(ctx, phase, progress)
	if err == nil {
		ps2VulkanFailNote("")
		return
	}
	if ctx.Err() != nil {
		return // stopped from the card: the next start asks again
	}
	why := firstLine(emuFriendlyError(err))
	ps2VulkanFailNote(why)
	logWarn("library", "PS2: the Vulkan loader ARMSX2 needs was not fetched: %v", err)
	ShowToast("ARMSX2's Vulkan loader could not be fetched ("+why+") — PS2 games may show no picture until it is", ToastKindWarning)
}

// ps2VulkanWarm fetches the loader ahead of a game: a while after JukaHub
// starts, on a card where ARMSX2 is already set up, online, with no game on
// the screen and no other PS2 setup running — so the first PS2 game after
// this update does not wait for it, and a handheld that is offline when its
// player wants to play was served while it was online. Quiet: nothing on the
// screen, the result in the log. Its own goroutine (ps2_folders.go).
func ps2VulkanWarm() {
	if want, why := ps2VulkanWanted(); !want {
		if why != "" {
			logInfo("library", "PS2: ARMSX2 uses the firmware's Vulkan loader as it is: %s", why)
		}
		return
	}
	time.Sleep(ps2VulkanWarmDelay)
	if !ps2FetchSupported() || emuCoreUpdateModeNow() == coreUpdateOff || !ps2VulkanMissing() ||
		ps2FindCore() == "" || !IsOnline() || gameScreenSuspended() || exitRequested.Load() {
		return
	}
	if !ps2Busy.CompareAndSwap(false, true) {
		return
	}
	defer tbxPost(func() {
		ps2Busy.Store(false)
		// A game pressed while the loader was coming in goes through the
		// whole check again.
		if w := ps2Waiter; w != nil {
			ps2WaitDrop()
			ps2LauncherForGame(w.game, w.launch)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	err := ps2VulkanInstall(ctx, func(string, string) {}, nil)
	if err != nil {
		// Said in the log only: the start of a PS2 game tries again, with
		// the card up, and says what failed then.
		logWarn("library", "PS2: the Vulkan loader ARMSX2 needs was not fetched ahead of a game: %v", err)
		return
	}
	ps2VulkanFailNote("")
}

// ── A start ──────────────────────────────────────────────────────────────

// ps2VulkanApplied is set while the last PS2 start was given the folder's
// loader (ps2VulkanPrepareLaunch, main thread); the reaper reads it for the
// card (ps2VulkanLoaderIssue).
var ps2VulkanApplied atomic.Bool

// ps2VulkanRefreshManifest makes sure the driver a JukaHub-staged folder's
// manifest names is still the firmware's: after a firmware update that moved
// it, the manifest and the marker are written again for the one that is
// there. It returns that driver. Main thread: two small writes at most, once
// per firmware change.
func ps2VulkanRefreshManifest(dir string, m ps2VulkanMarker) (string, error) {
	fw := ps2VulkanFirmwareLook()
	switch {
	case fw.ICD == "":
		return "", errors.New("the firmware's Vulkan driver is not there any more")
	case fw.ICD == m.ICD:
		return fw.ICD, nil
	}
	api := ps2VulkanDriverAPI(fw.ICD)
	if err := AtomicWrite(filepath.Join(dir, ps2VulkanManifestName), ps2VulkanManifestText(fw.ICD, api), 0o644); err != nil {
		return "", fmt.Errorf("its driver manifest could not be written again for %s: %w", fw.ICD, err)
	}
	was := m.ICD
	m.ICD, m.API = fw.ICD, api
	if err := ps2VulkanWriteMarker(dir, m); err != nil {
		logWarn("library", "PS2: could not record the Vulkan driver in %s: %v", dir, err)
	}
	logInfo("library", "PS2: the firmware's Vulkan driver is %s now (was %s); the loader's manifest names it", fw.ICD, was)
	return fw.ICD, nil
}

// ps2VulkanRendererCheck runs once after JukaHub staged the loader, at the
// next PS2 start: a renderer picked by hand while ARMSX2 could get no graphics
// API at all — Software or OpenGL, which the card suggested for a test, and
// which then drew nothing either — goes back to Automatic, with a note, since
// the reason it was picked is gone and the software renderer is far slower
// than this chip can afford. A hand-picked Vulkan stays, and so does any
// choice made after this. Main thread (ps2LaunchPrepare).
func ps2VulkanRendererCheck(c *Config) {
	dir := ps2VulkanDir()
	if c == nil || dir == "" || !ps2VulkanComplete(dir) {
		return
	}
	m, ours := ps2VulkanReadMarker(dir)
	if !ours || m.RendererChecked {
		return
	}
	m.RendererChecked = true
	if err := ps2VulkanWriteMarker(dir, m); err != nil {
		return // asked again at the next start, never twice
	}
	r := ps2RendererFrom(c)
	if r != ps2RendererSoftware && r != ps2RendererGL {
		return
	}
	setStoreString(c, ps2RendererSetting, ps2RendererAuto)
	ps2SyncMode(c)
	logInfo("emulators", "PS2: renderer back to Automatic (was %s, picked while ARMSX2 had no Vulkan loader it could use); Settings → PS2 renderer picks another", r)
	ShowToast("PS2 renderer is Automatic again: ARMSX2 can use Vulkan now", ToastKindInfo)
}

// ps2VulkanLoaderIssue is the card's finding for a start whose core ended on
// its Null GS (line, from RetroArch's log; quoted, the card's way of citing
// it) on a handheld that needs JukaHub's loader and whose start was not given
// one: no renderer failed, so none is switched or blamed. ok is false for
// every other start. Reaper goroutine.
func ps2VulkanLoaderIssue(line, quoted string) (launchIssue, bool) {
	if strings.TrimSpace(line) == "" || !ps2NullGSLine(line) || ps2VulkanApplied.Load() {
		return launchIssue{}, false
	}
	want, why := ps2VulkanWanted()
	if !want {
		return launchIssue{}, false
	}
	detail := "ARMSX2 found no graphics API it can use (" + quoted + "): " + why + ". The game ran with no picture. "
	failed, _ := ps2VulkanFailed()
	switch {
	case ps2VulkanComplete(ps2VulkanDir()):
		detail += "JukaHub's newer Vulkan loader is on the card, but this start's RetroArch ran on the firmware's C library, which cannot load it: Settings → Games & emulators → RetroArch's C library must not be \"Firmware's only\", and the game then starts with it."
	case failed != "":
		detail += "JukaHub tried to fetch a newer Vulkan loader for it and could not (" + failed + "). Connect to the internet and start the game again: it is fetched first (Ubuntu's " + ps2VulkanPackage + ", about half a megabyte, once)."
	default:
		detail += "JukaHub fetches a newer Vulkan loader for it before the next PS2 game starts (Ubuntu's " + ps2VulkanPackage + ", about half a megabyte, once): connect to the internet and start the game again."
	}
	logWarn("emulators", "PS2: ARMSX2 had no graphics API (%s): %s", line, why)
	return launchIssue{
		Level:  int(gameDiagSure),
		Title:  "ARMSX2 needs a newer Vulkan loader than this firmware's",
		Detail: detail,
	}, true
}
