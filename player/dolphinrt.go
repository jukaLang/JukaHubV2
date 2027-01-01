package main

// dolphinrt.go — GameCube on the TrimUI handhelds in Dolphin Rt:Core, the
// standalone NoGUI Dolphin of SilverCrow2323/dolphin-rt-core, in its Knulli
// Scarab port (the "k" port package, dolphin-rtcore-k).
//
// Juka, 2026-12-29: "Make Gamecube run on https://github.com/SilverCrow2323/dolphin-rt-core
// for Trimui handhelds... it probably runs better than the dolphin that we use....use that
// please. Use Knulli Scarab build".
//
// Upstream publishes no binaries (its CI builds only artifacts that expire), so
// JukaHub builds the Knulli target itself in .github/workflows/dolphin-rtcore.yml
// (a native ARM64 runner, the same commands upstream's build-ports job runs)
// and publishes it as the release "dolphin-rtcore-k-aarch64": upstream's
// dolphin-rtcore-k/ archive (binary, Sys, Config, GameSettings, the launcher,
// its device and option files) plus runtime/lib, the shared libraries the build
// host's ldd lists minus the C and C++ runtime and the GPU drivers, which
// player/native/dolphin-rtcore-pack.sh copies in. The same staging follows how
// a TrimUI runs it:
//
//   - the kit lives under <data>/emulators/dolphin-rtcore/dolphin-rtcore-k;
//   - the build is glibc 2.39, newer than every TrimUI firmware, so core/dolphin
//     becomes a small script that starts the real binary (core/rtbin/dolphin.bin)
//     through JukaHub's private glibc runtime (glibc_runtime.go), with the kit's
//     runtime/lib and the firmware's own library folders on its library path.
//     The loader is a copy at core/rtbin/dolphin, so the process is named
//     "dolphin" for the kit's own exit watcher and Dolphin's /proc/self/exe
//     lookup finds Sys in core/rtbin/Sys, where the kit's Sys folder is staged.
//     runtime/lib/libEGL.so.1 is JukaHub's EGL shim (native/dolphin-egl-shim.c)
//     that lets Dolphin draw through the stock firmware's SDL2 "mali" video
//     driver and fills in its missing GLES proc lookups, passing through to the
//     real EGL where SDL2 is unavailable;
//   - the kit's launcher (bin/rtcore-k.sh, which uses bash arrays) runs in
//     Ubuntu's bash from that runtime (privateGlibcBashWrapperDir), whatever
//     bash the firmware has;
//   - config/devices/trimui.conf describes the handheld's own pad ("TRIMUI
//     Player1", the Xbox 360 id main.go maps) and rtcore.conf names it;
//   - <data>/emulators/dolphin-rtcore/jukahub-dolphin-rtcore.sh starts the kit
//     with the game's ROM, and data/game-launchers.json pins GameCube to it.
//
// A GameCube start on a TrimUI with no per-game pin set up the kit first (once,
// online) and then starts the game in it (dolphinRTLauncherForGame); a per-game
// pin to another emulator is the player's choice and is kept, while an older
// console pin (RetroArch's Dolphin core from the old flow) is overridden. An
// offline first start leaves the game to the Dolphin core it went to before.
// GameCube & Wii Off turns all of this off.
// The emulator picker and the game options list Dolphin Rt:Core beside the
// firmware's Dolphin launcher (emuchoices.go emuWithExtras), and a start in it
// whose kit is missing sets it up again (dolphinRTPrepareLibraryLaunch).
// An installed kit is kept current by the Emulator updates pass
// (emuautoupdate_handheld.go): it compares the release asset's digest with the
// installed marker's digest (dolphinRTReleaseDiffers), so a rebuilt asset
// reaches an existing install, and keeps the kit's memory cards and userdata.
// A GameCube start online checks the release first (dolphinRTUpdateForStart)
// and updates the kit before the game starts when the asset changed.
// On an A133P handheld Dolphin Rt:Core is the only GameCube and Wii emulator
// JukaHub uses: the official RetroArch Dolphin core and other Dolphin
// launchers are not offered or started for those consoles there (dolphinRTOnly).

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

const (
	// dolphinRTRepo, dolphinRTTag and dolphinRTAsset are JukaHub's own release
	// (.github/workflows/dolphin-rtcore.yml): the Knulli Scarab build for the
	// TrimUI handhelds.
	dolphinRTRepo   = "jukaLang/JukaHubV2"
	dolphinRTTag    = "dolphin-rtcore-k-aarch64"
	dolphinRTAsset  = "Dolphin-RtCore-K_trimui-aarch64.tar.gz"
	dolphinRTKit    = "dolphin-rtcore-k"
	dolphinRTName   = "Dolphin Rt:Core"
	dolphinRTSeed   = " for TrimUI (Knulli Scarab build)"
	dolphinRTVerPfx = "Dolphin Rt:Core K "

	// Names JukaHub stages inside the kit: the private loader copy (named
	// "dolphin" so /proc/self/exe sits in core/rtbin and the process name is
	// dolphin), the real binary beside it, and the EGL shim Dolphin's
	// DT_NEEDED libEGL.so.1 loads.
	dolphinRTLoaderName = "dolphin"
	dolphinRTRealName   = "dolphin.bin"
	dolphinRTShimName   = "libEGL.so.1"

	// dolphinRTSetupTimeout bounds one install, download included.
	dolphinRTSetupTimeout = 20 * time.Minute
	// dolphinRTMaxBytes is the largest archive accepted, and
	// dolphinRTMaxUnpacked the most it may unpack to: the binary, its Sys folder
	// and the runtime libraries together stay far below both.
	dolphinRTMaxBytes    int64 = 400 << 20
	dolphinRTMaxUnpacked int64 = 1200 << 20
	dolphinRTMaxEntries        = 20000
)

// dolphinRTBusy is set while one install runs: a second press waits for it.
var dolphinRTBusy atomic.Bool

// dolphinRTFailed is set when a setup failed this session: the next starts go
// to the Dolphin they went to before rather than wait on the same failure again.
var dolphinRTFailed atomic.Bool

// dolphinRTResume is the game whose launch waited for a setup and runs again:
// that run does not wait a second time. Main thread.
var dolphinRTResume string

// dolphinRTLayout is the install's folders under the card's data folder.
type dolphinRTLayout struct {
	Base string // <data>/emulators/dolphin-rtcore
}

func (l dolphinRTLayout) kit() string      { return filepath.Join(l.Base, dolphinRTKit) }
func (l dolphinRTLayout) core() string     { return filepath.Join(l.kit(), "core") }
func (l dolphinRTLayout) libs() string     { return filepath.Join(l.kit(), "runtime", "lib") }
func (l dolphinRTLayout) launcher() string { return filepath.Join(l.Base, "jukahub-dolphin-rtcore.sh") }
func (l dolphinRTLayout) marker() string   { return filepath.Join(l.Base, "dolphin-rtcore.json") }

// dolphinRTLayoutFor is the install layout of a given data folder.
func dolphinRTLayoutFor(dataDir string) dolphinRTLayout {
	return dolphinRTLayout{Base: filepath.Join(dataDir, "emulators", "dolphin-rtcore")}
}

// dolphinRTBase is the layout in JukaHub's data folder.
func dolphinRTBase() (dolphinRTLayout, error) {
	data, err := P().DataDir()
	if err != nil || strings.TrimSpace(data) == "" {
		return dolphinRTLayout{}, errors.New("JukaHub has no data folder for Dolphin Rt:Core")
	}
	return dolphinRTLayoutFor(data), nil
}

// dolphinRTSoC is this handheld's chip (socA133P on the Smart Pro, Brick,
// Hammer and Brick Pro), or "" on a PC, on a board nobody named, and on
// anything but an A133P (the Smart Pro S, socA523, stays on RetroArch's
// Dolphin core: the kit draws on /dev/fb0 through the PowerVR fbdev EGL the
// A133P firmware has) or a 64-bit ARM Linux (the build is arm64).
func dolphinRTSoC() string {
	// dolphinSoC honors emuSpeedTestSoC, the test seam the other chip checks
	// use (tests run on a PC, where DetectDevice answers "dev-build").
	if emuSpeedTestSoC == "" && (runtime.GOOS != "linux" || runtime.GOARCH != "arm64" || IsWindows()) {
		return ""
	}
	if dolphinSoC() == socA133P {
		return socA133P
	}
	return ""
}

// dolphinRTIsSystem reports whether system is one of the consoles Dolphin
// Rt:Core plays on an A133P handheld: GameCube and Wii.
func dolphinRTIsSystem(system string) bool {
	switch canonicalCompatSystem(system) {
	case "GameCube", "Wii":
		return true
	}
	return false
}

// dolphinRTOnly reports whether system plays only in Dolphin Rt:Core on this
// handheld: an A133P with GameCube & Wii on. The official Dolphin core and
// other Dolphin launchers are then neither offered nor started for it.
func dolphinRTOnly(system string) bool {
	return dolphinRTIsSystem(system) && dolphinRTSoC() != "" && dolphinPlaysHere()
}

// dolphinRTIsManagedLauncher reports whether launcher is JukaHub's own
// Dolphin Rt:Core launcher script.
func dolphinRTIsManagedLauncher(launcher string) bool {
	launcher = strings.TrimSpace(launcher)
	if launcher == "" || !strings.EqualFold(filepath.Base(launcher), "jukahub-dolphin-rtcore.sh") {
		return false
	}
	layout, err := dolphinRTBase()
	return err == nil && filepath.Clean(launcher) == filepath.Clean(layout.launcher())
}

// dolphinRTKitReady reports whether layout holds a complete, staged kit.
func dolphinRTKitReady(l dolphinRTLayout) bool {
	for _, f := range []string{
		l.marker(), l.launcher(),
		filepath.Join(l.core(), "dolphin"),
		filepath.Join(l.core(), "rtbin", dolphinRTLoaderName),
		filepath.Join(l.core(), "rtbin", dolphinRTRealName),
		filepath.Join(l.core(), "rtbin", "Sys", "GC", "dsp_rom.bin"),
		filepath.Join(l.libs(), dolphinRTShimName),
		filepath.Join(l.kit(), "bin", "rtcore-k.sh"),
		filepath.Join(l.kit(), "config", "devices", "trimui.conf"),
	} {
		if !regularFile(f) {
			return false
		}
	}
	st, err := os.Stat(l.libs())
	return err == nil && st.IsDir()
}

// dolphinRTReady reports an installed kit in JukaHub's data folder.
func dolphinRTReady() bool {
	layout, err := dolphinRTBase()
	return err == nil && dolphinRTKitReady(layout)
}

// ── The release ──────────────────────────────────────────────────────────

// dolphinRTRelease is the one asset the install takes.
type dolphinRTRelease struct {
	Version string
	URL     string
	Digest  string // "sha256:<64 hex>" as GitHub states it
	Size    int64
}

// dolphinRTReleaseURL is the release's API address.
func dolphinRTReleaseURL(apiBase string) string {
	return fmt.Sprintf("%s/repos/%s/releases/tags/%s", strings.TrimRight(apiBase, "/"), dolphinRTRepo, dolphinRTTag)
}

// dolphinRTReleaseFrom reads the release JSON: an ordinary (not draft, not
// pre-release) release of the tag, whose title names the kit version
// ("Dolphin Rt:Core K <version> for TrimUI (Knulli Scarab build)") and whose
// archive asset carries GitHub's SHA-256.
func dolphinRTReleaseFrom(data []byte) (dolphinRTRelease, error) {
	var rel struct {
		TagName    string           `json:"tag_name"`
		Name       string           `json:"name"`
		Draft      bool             `json:"draft"`
		Prerelease bool             `json:"prerelease"`
		Assets     []emuGitHubAsset `json:"assets"`
	}
	if err := json.Unmarshal(data, &rel); err != nil {
		return dolphinRTRelease{}, errors.New("unreadable Dolphin Rt:Core release metadata")
	}
	if rel.TagName != dolphinRTTag {
		return dolphinRTRelease{}, fmt.Errorf("release tag %q is not %s", rel.TagName, dolphinRTTag)
	}
	if rel.Draft || rel.Prerelease {
		return dolphinRTRelease{}, errors.New("the Dolphin Rt:Core release is a draft or a pre-release")
	}
	version := strings.TrimSpace(rel.Name)
	if !strings.HasPrefix(version, dolphinRTVerPfx) || !strings.HasSuffix(version, dolphinRTSeed) {
		return dolphinRTRelease{}, fmt.Errorf("the Dolphin Rt:Core release title %q does not name its version", rel.Name)
	}
	version = strings.TrimSuffix(strings.TrimPrefix(version, dolphinRTVerPfx), dolphinRTSeed)
	if strings.TrimSpace(version) == "" {
		return dolphinRTRelease{}, fmt.Errorf("the Dolphin Rt:Core release title %q names no version", rel.Name)
	}
	for _, a := range rel.Assets {
		if !strings.EqualFold(a.Name, dolphinRTAsset) {
			continue
		}
		url := strings.TrimSpace(a.BrowserDownloadURL)
		if url == "" {
			return dolphinRTRelease{}, fmt.Errorf("the %s asset has no download URL", dolphinRTAsset)
		}
		digest := strings.ToLower(strings.TrimSpace(a.Digest))
		if !strings.HasPrefix(digest, "sha256:") || len(digest) != len("sha256:")+64 {
			return dolphinRTRelease{}, fmt.Errorf("GitHub states no SHA-256 for %s, so it is not installed", dolphinRTAsset)
		}
		if a.Size <= 0 || a.Size > dolphinRTMaxBytes {
			return dolphinRTRelease{}, fmt.Errorf("%s is %s, more than the %s limit", dolphinRTAsset, formatInstallBytes(a.Size), formatInstallBytes(dolphinRTMaxBytes))
		}
		return dolphinRTRelease{Version: version, URL: url, Digest: digest, Size: a.Size}, nil
	}
	return dolphinRTRelease{}, fmt.Errorf("the %s release of %s has no %s", dolphinRTTag, dolphinRTRepo, dolphinRTAsset)
}

// dolphinRTFetchRelease asks GitHub for JukaHub's Dolphin Rt:Core release.
func dolphinRTFetchRelease(ctx context.Context, client *http.Client, apiBase string) (dolphinRTRelease, error) {
	data, err := fetchUpdateBytes(ctx, client, dolphinRTReleaseURL(apiBase), patchMaxMetadata)
	if err != nil {
		return dolphinRTRelease{}, err
	}
	return dolphinRTReleaseFrom(data)
}

// ── The archive ──────────────────────────────────────────────────────────

// dolphinRTCleanEntry checks one archive name: a clean, relative path inside
// the kit folder (dolphin-rtcore-k/...).
func dolphinRTCleanEntry(name string) (string, error) {
	name = strings.TrimPrefix(name, "./")
	if name == "" || name == "." {
		return "", nil
	}
	clean := path.Clean(name)
	if strings.HasPrefix(clean, "/") || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%s holds an entry outside its folder (%q)", dolphinRTAsset, name)
	}
	if clean != dolphinRTKit && !strings.HasPrefix(clean, dolphinRTKit+"/") {
		return "", fmt.Errorf("%s holds %q outside %s/", dolphinRTAsset, name, dolphinRTKit)
	}
	return clean, nil
}

// dolphinRTArchiveCounter reports how far the gzip reader has read through the
// compressed archive, so the install card moves while the kit is unpacked.
type dolphinRTArchiveCounter struct {
	r      io.Reader
	n      int64
	total  int64
	lastAt time.Time
	fn     func(done, total int64)
}

func (c *dolphinRTArchiveCounter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.n += int64(n)
		if c.fn != nil && (c.lastAt.IsZero() || time.Since(c.lastAt) >= 200*time.Millisecond) {
			c.lastAt = time.Now()
			c.fn(c.n, c.total)
		}
	}
	return n, err
}

// dolphinRTExtract unpacks the release into dest: every entry inside the kit
// folder, regular files and folders only (links and devices are not part of
// the package and are skipped), no two names one file on a case-insensitive
// FAT card, and the whole within dolphinRTMaxUnpacked. It checks ctx between
// entries and during each file, reports the compressed bytes read through
// progress (so the install card shows it is moving), and yields now and then
// so the desktop's drawing thread keeps its time.
func dolphinRTExtract(ctx context.Context, archive, dest string, progress func(done, total int64)) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	size := int64(0)
	if st, err := f.Stat(); err == nil {
		size = st.Size()
	}
	counted := &dolphinRTArchiveCounter{r: f, total: size, fn: progress}
	gz, err := gzip.NewReader(counted)
	if err != nil {
		return fmt.Errorf("%s is not a gzip archive: %w", filepath.Base(archive), err)
	}
	defer gz.Close()
	if err := os.MkdirAll(filepath.Join(dest, dolphinRTKit), 0o755); err != nil {
		return err
	}
	seen := map[string]bool{}
	entries := 0
	var total int64
	tr := tar.NewReader(gz)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("%s is not a readable gzip archive: %w", filepath.Base(archive), err)
		}
		entries++
		if entries > dolphinRTMaxEntries {
			return fmt.Errorf("%s has more than %d files", dolphinRTAsset, dolphinRTMaxEntries)
		}
		if entries%32 == 0 {
			runtime.Gosched()
		}
		clean, err := dolphinRTCleanEntry(h.Name)
		if err != nil {
			return err
		}
		if clean == "" {
			continue
		}
		key := strings.ToLower(clean)
		if seen[key] {
			return fmt.Errorf("%s names %q twice, which the card cannot hold", dolphinRTAsset, clean)
		}
		seen[key] = true
		target := filepath.Join(dest, filepath.FromSlash(clean))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if h.Size < 0 || h.Size > dolphinRTMaxUnpacked {
				return fmt.Errorf("%s: %s has an unlikely size (%d bytes)", dolphinRTAsset, clean, h.Size)
			}
			total += h.Size
			if total > dolphinRTMaxUnpacked {
				return fmt.Errorf("%s unpacks to more than %s", dolphinRTAsset, formatInstallBytes(dolphinRTMaxUnpacked))
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(0o644)
			if h.Mode&0o111 != 0 {
				mode = 0o755
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, &archiveReader{ctx: ctx, r: io.LimitReader(tr, h.Size)})
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
			if err := os.Chmod(target, mode); err != nil {
				return err
			}
		}
	}
	if progress != nil && size > 0 {
		progress(size, size)
	}
	for _, need := range []string{
		filepath.Join(dolphinRTKit, "bin", "rtcore-k.sh"),
		filepath.Join(dolphinRTKit, "core", "dolphin"),
		filepath.Join(dolphinRTKit, "runtime", "lib"),
	} {
		if _, err := os.Stat(filepath.Join(dest, filepath.FromSlash(need))); err != nil {
			return fmt.Errorf("%s carries no %s", dolphinRTAsset, need)
		}
	}
	return nil
}

// ── The scripts and configs JukaHub writes ───────────────────────────────

// dolphinRTRuntime is the private glibc runtime the kit runs on, as resolved
// when the kit is staged.
type dolphinRTRuntime struct {
	Loader  string // private ld-linux-aarch64.so.1
	LibDir  string // its libraries (libc, libstdc++, libgcc_s)
	Bash    string // a bash for the kit's launcher (rtcore-k.sh uses arrays)
	LibTail string // the firmware's own library folders, for --inhibit-cache
}

func (rt dolphinRTRuntime) ready() bool {
	return regularFile(rt.Loader) && regularFile(rt.Bash) && strings.TrimSpace(rt.LibDir) != ""
}

// dolphinRTRuntimeFor resolves the runtime the kit needs: JukaHub's private
// glibc with its C++ runtime (the build's libstdc++ is newer than any TrimUI
// firmware has) and a bash to run the kit's launcher script.
func dolphinRTRuntimeFor() (dolphinRTRuntime, error) {
	loader, libDir, ok := privateGlibcPaths()
	if !ok {
		return dolphinRTRuntime{}, errors.New("JukaHub's private glibc runtime is not installed")
	}
	if !privateRuntimeHasCxx(libDir) {
		return dolphinRTRuntime{}, errors.New("JukaHub's private glibc runtime has no C++ runtime (libstdc++)")
	}
	bash := ""
	if dir := privateGlibcBashWrapperDir(); dir != "" {
		bash = filepath.Join(dir, "bash")
	}
	if bash == "" {
		bash = raGlibcTool("bash")
	}
	if bash == "" {
		return dolphinRTRuntime{}, errors.New("no bash is available for Dolphin Rt:Core's launcher")
	}
	return dolphinRTRuntime{Loader: loader, LibDir: libDir, Bash: bash, LibTail: raGlibcLibTail()}, nil
}

// dolphinRTDolphinWrapperText is core/dolphin after staging: the private loader
// copy (core/rtbin/dolphin) running the real binary (core/rtbin/dolphin.bin)
// with the private runtime, the kit's runtime/lib and the firmware's own library
// folders on its path. The loader copy also makes /proc/self/exe sit in
// core/rtbin, so Dolphin finds its Sys folder in core/rtbin/Sys, and names the
// process "dolphin" for the kit's exit watcher.
func dolphinRTDolphinWrapperText(rt dolphinRTRuntime, l dolphinRTLayout) string {
	libs := shellQuote(rt.LibDir) + ":" + shellQuote(l.libs()) + "${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
	if tail := strings.TrimSpace(rt.LibTail); tail != "" {
		libs += ":" + shellQuote(tail)
	}
	loader := filepath.Join(l.core(), "rtbin", dolphinRTLoaderName)
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("# Written by JukaHub (dolphinrt.go): Dolphin Rt:Core's Dolphin on JukaHub's\n")
	b.WriteString("# private glibc " + privateGlibcVersion + ", which the firmware's own glibc is older than.\n")
	if st, err := os.Stat(filepath.Join(rt.LibDir, "gconv")); err == nil && st.IsDir() {
		b.WriteString("export GCONV_PATH=" + shellQuote(filepath.Join(rt.LibDir, "gconv")) + "\n")
	}
	b.WriteString("exec " + shellQuote(loader) + " --inhibit-cache --library-path " + libs +
		" --argv0 dolphin " + shellQuote(filepath.Join(l.core(), "rtbin", dolphinRTRealName)) + " \"$@\"\n")
	return b.String()
}

// dolphinRTLauncherText is JukaHub's launcher for one GameCube game: the kit's
// own launcher (bin/rtcore-k.sh) runs with the ROM, in Ubuntu's bash and with
// the userdata folder the kit reads its options from.
func dolphinRTLauncherText(rt dolphinRTRuntime, l dolphinRTLayout) string {
	kit := l.kit()
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("# Written by JukaHub (dolphinrt.go): a GameCube game in Dolphin Rt:Core (Knulli Scarab build).\n")
	b.WriteString("# usage: jukahub-dolphin-rtcore.sh <rom> [profile]\n")
	b.WriteString("KIT=" + shellQuote(kit) + "\n")
	b.WriteString("ROM=\"$1\"\n")
	b.WriteString("PROFILE=\"${2:-default}\"\n")
	b.WriteString("[ -f \"$ROM\" ] || { echo \"dolphin-rtcore: ROM not found: $ROM\" >&2; exit 1; }\n")
	b.WriteString("export USERDATA=\"$KIT/userdata\"\n")
	b.WriteString("export RTCORE_DEVICE=trimui\n")
	// SDL2's environment for the EGL shim: defaults are set before any
	// Dolphin thread exists, on the stock firmware whose real EGL is the
	// unversioned /usr/lib/libEGL.so. Other firmware lets the shim choose.
	b.WriteString("if [ -r /usr/lib/libSDL2-2.0.so.0 ]; then\n")
	b.WriteString("  if [ -r /usr/lib/libEGL.so ] && [ ! -r /usr/lib/libEGL.so.1 ]; then\n")
	b.WriteString("    export SDL_VIDEO_EGL_DRIVER=\"${SDL_VIDEO_EGL_DRIVER:-/usr/lib/libEGL.so}\"\n")
	b.WriteString("    if [ -r /usr/lib/libGLESv2.so ] && [ ! -r /usr/lib/libGLESv2.so.2 ]; then\n")
	b.WriteString("      export SDL_VIDEO_GL_DRIVER=\"${SDL_VIDEO_GL_DRIVER:-/usr/lib/libGLESv2.so}\"\n")
	b.WriteString("    fi\n")
	b.WriteString("  fi\n")
	b.WriteString("  export SDL_NO_SIGNAL_HANDLERS=\"${SDL_NO_SIGNAL_HANDLERS:-1}\"\n")
	b.WriteString("  export SDL_INPUT_LINUX_KEEP_KBD=\"${SDL_INPUT_LINUX_KEEP_KBD:-1}\"\n")
	b.WriteString("fi\n")
	b.WriteString("exec " + shellQuote(rt.Bash) + " \"$KIT/bin/rtcore-k.sh\" \"$ROM\" \"$PROFILE\"\n")
	return b.String()
}

// dolphinRTPadMap is the TrimUI pad's SDL gamepad mapping: the one main.go
// adds for JukaHub and ppsspp_trimui_setup.go hands to PPSSPP. Left stick on
// a0/a1, right stick on a3/a4, triggers on a2/a5, d-pad on hat 0, buttons b0
// to b10 (A, B, Y, X, L, R, Select, Start, Menu, L3, R3 in SDL's order).
const dolphinRTPadMap = "a:b0,b:b1,back:b6,dpdown:h0.4,dpleft:h0.8,dpright:h0.2,dpup:h0.1,guide:b8," +
	"leftshoulder:b4,leftstick:b9,lefttrigger:a2,leftx:a0,lefty:a1,rightshoulder:b5,rightstick:b10," +
	"righttrigger:a5,rightx:a3,righty:a4,start:b7,x:b2,y:b3,"

// dolphinRTDeviceConfText is the kit's TrimUI device file: the handheld's own
// pad ("TRIMUI Player1", the Xbox 360 id main.go maps for JukaHub), its two
// sticks, d-pad hat and the buttons of the kit's exit combo. SDL3's own
// gamepad database names this pad "X360 Controller", as the mapping does.
func dolphinRTDeviceConfText() string {
	return "# TrimUI A133P handhelds (Smart Pro, Brick, Brick Pro, Hammer) - JukaHub\n" +
		"PAD_NAME=\"X360 Controller\"\n" +
		"JS_DEV=/dev/input/js0\n" +
		"SDL_GUID=030000005e0400008e02000014010000\n" +
		"SDL_MAP=\"" + dolphinRTPadMap + "\"\n" +
		"NUMSTICKS=2\n" +
		"BTN_SELECT=6\n" +
		"BTN_START=7\n" +
		"BTN_MENU=8\n"
}

// dolphinRTPadIniText returns the kit's GCPadNew.ini.2joy (the kit copies it
// to GCPadNew.ini at every launch) fitted to the TrimUI pad. The kit's profile
// is an Anbernic's: its X and Y are crossed on the TrimUI's printed layout (X
// top, Y left), its Z (Button 11) and rumble (Motor 0, Motor 1) name inputs
// this SDL gamepad does not have, and its triggers only use the shoulder
// buttons (Button 4/5) or the analog triggers (Button 9/12, stick clicks the
// Smart Pro sticks do not have). X becomes Button 3 (printed X), Y Button 2
// (printed Y), Z Button 8 (Menu, which the kit's exit combo does not use), the
// trigger and trigger-analog inputs accept either trigger axis or shoulder
// button (`Trigger L` | `Button 4`, `Trigger R` | `Button 5`) and the rumble
// outputs are Motor L and Motor R. Every other line is kept.
func dolphinRTPadIniText(existing string) string {
	repl := map[string]string{
		"Buttons/X":         "Buttons/X = `Button 3`",
		"Buttons/Y":         "Buttons/Y = `Button 2`",
		"Buttons/Z":         "Buttons/Z = `Button 8`",
		"Triggers/L":        "Triggers/L = `Trigger L` | `Button 4`",
		"Triggers/R":        "Triggers/R = `Trigger R` | `Button 5`",
		"Triggers/L-Analog": "Triggers/L-Analog = `Trigger L` | `Button 4`",
		"Triggers/R-Analog": "Triggers/R-Analog = `Trigger R` | `Button 5`",
		"Rumble/Motor":      "Rumble/Motor = `Motor L` `Motor R`",
	}
	lines := strings.Split(strings.ReplaceAll(existing, "\r\n", "\n"), "\n")
	for i, line := range lines {
		key, _, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		if val, ok := repl[strings.TrimSpace(key)]; ok {
			lines[i] = val
		}
	}
	return strings.Join(lines, "\n")
}

// dolphinRTConfText is the kit's rtcore.conf with DEVICE=trimui (the file the
// kit's launcher sources for its device); everything else is kept.
func dolphinRTConfText(existing []byte) []byte {
	const deviceLine = "DEVICE=trimui          # JukaHub device file (dolphinrt.go)"
	text := strings.ReplaceAll(string(existing), "\r\n", "\n")
	if strings.TrimSpace(text) == "" {
		return []byte(deviceLine + "\nDEFAULT_PROFILE=default\nEXIT_GRACE=8\n")
	}
	lines := strings.Split(text, "\n")
	replaced := false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "DEVICE=") {
			lines[i] = deviceLine
			replaced = true
		}
	}
	if !replaced {
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines[len(lines)-1] = deviceLine
			lines = append(lines, "")
		} else {
			lines = append(lines, deviceLine)
		}
	}
	out := strings.Join(lines, "\n")
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return []byte(out)
}

// dolphinRTLoggerIniText returns the kit's default Logger.ini with its log
// verbosity at warnings and errors (3) instead of every message (1), so
// normal play does not write so much log data to the SD card. Console output
// is on: the kit's launcher sends Dolphin's stderr into logs/launch.log, so a
// warning or error (a video backend that cannot start, for example) reaches
// that log and not nowhere. Logger.ini.verbose stays at its diagnostic level
// (the kit copies it for *rtverbose* profiles). Other lines of the file are
// kept.
func dolphinRTLoggerIniText(existing []byte) []byte {
	const verbosityLine = "Verbosity = 3"
	const consoleLine = "WriteToConsole = True"
	text := strings.ReplaceAll(strings.TrimPrefix(string(existing), "\ufeff"), "\r\n", "\n")
	if strings.TrimSpace(text) == "" {
		return []byte("[Options]\n" + verbosityLine + "\n" + consoleLine + "\nWriteToFile = False\nWriteToWindow = False\n")
	}
	lines := strings.Split(text, "\n")
	inOptions := false
	replaced := false
	replacedConsole := false
	optionsAt := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			inOptions = strings.EqualFold(trimmed, "[Options]")
			if inOptions && optionsAt < 0 {
				optionsAt = i
			}
			continue
		}
		if !inOptions {
			continue
		}
		if key, _, ok := strings.Cut(trimmed, "="); ok {
			switch {
			case strings.EqualFold(strings.TrimSpace(key), "Verbosity"):
				lines[i] = verbosityLine
				replaced = true
			case strings.EqualFold(strings.TrimSpace(key), "WriteToConsole"):
				lines[i] = consoleLine
				replacedConsole = true
			}
		}
	}
	if !replaced {
		if optionsAt < 0 {
			return []byte(strings.TrimRight(text, "\n") + "\n[Options]\n" + verbosityLine + "\n" + consoleLine + "\n")
		}
		lines = slices.Insert(lines, optionsAt+1, verbosityLine)
		optionsAt++
	}
	if !replacedConsole {
		if optionsAt < 0 {
			lines = append(lines, "[Options]")
			optionsAt = len(lines) - 1
		}
		lines = slices.Insert(lines, optionsAt+1, consoleLine)
	}
	out := strings.Join(lines, "\n")
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return []byte(out)
}

// dolphinRTWriteFile writes path with data and perm, creating its folder.
func dolphinRTWriteFile(path, data string, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(data), perm); err != nil {
		return err
	}
	return os.Chmod(path, perm)
}

// dolphinRTStageKit turns the extracted kit in stageKit into the one JukaHub
// runs: the binary, a copy of the private loader and Sys move to core/rtbin
// behind the runtime wrapper at core/dolphin, the TrimUI device file and
// rtcore.conf are written, and the userdata folder the kit's launcher reads
// options from is made. final names the folders the scripts point at (the kit
// is renamed into them afterwards).
func dolphinRTStageKit(stageKit string, final dolphinRTLayout, rt dolphinRTRuntime) error {
	if !rt.ready() {
		return errors.New("JukaHub's private glibc runtime is not ready for Dolphin Rt:Core")
	}
	core := filepath.Join(stageKit, "core")
	rtbin := filepath.Join(core, "rtbin")
	if err := os.MkdirAll(rtbin, 0o755); err != nil {
		return err
	}
	// The real binary gets its own name beside the loader copy.
	realBin := filepath.Join(rtbin, dolphinRTRealName)
	if err := os.Rename(filepath.Join(core, "dolphin"), realBin); err != nil {
		return fmt.Errorf("the package carries no core/dolphin (%v)", err)
	}
	if err := os.Chmod(realBin, 0o755); err != nil {
		return err
	}
	// The wrapper runs this loader copy as the program, so /proc/self/exe is
	// core/rtbin/dolphin (comm "dolphin" for the kit's exit watcher) and
	// Dolphin, built with LINUX_LOCAL_DEV, finds Sys at core/rtbin/Sys.
	loader, err := os.ReadFile(rt.Loader)
	if err != nil {
		return fmt.Errorf("JukaHub's private glibc loader is unreadable (%v)", err)
	}
	if err := dolphinRTWriteFile(filepath.Join(rtbin, dolphinRTLoaderName), string(loader), 0o755); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(core, "Sys"), filepath.Join(rtbin, "Sys")); err != nil {
		return fmt.Errorf("the package carries no core/Sys (%v)", err)
	}
	if err := dolphinRTWriteFile(filepath.Join(core, "dolphin"), dolphinRTDolphinWrapperText(rt, final), 0o755); err != nil {
		return err
	}
	if err := dolphinRTWriteFile(filepath.Join(stageKit, "config", "devices", "trimui.conf"), dolphinRTDeviceConfText(), 0o644); err != nil {
		return err
	}
	confPath := filepath.Join(stageKit, "config", "rtcore.conf")
	conf, _ := os.ReadFile(confPath)
	if err := dolphinRTWriteFile(confPath, string(dolphinRTConfText(conf)), 0o644); err != nil {
		return err
	}
	padIni := filepath.Join(core, "Config", "GCPadNew.ini.2joy")
	if pad, err := os.ReadFile(padIni); err == nil && len(pad) > 0 {
		if err := dolphinRTWriteFile(padIni, dolphinRTPadIniText(string(pad)), 0o644); err != nil {
			return err
		}
	}
	// Normal play keeps Dolphin's default logging at warnings and errors;
	// Logger.ini.verbose is left as the release ships it for diagnosis.
	loggerIni := filepath.Join(core, "Config", "Logger.ini.default")
	logger, err := os.ReadFile(loggerIni)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := dolphinRTWriteFile(loggerIni, string(dolphinRTLoggerIniText(logger)), 0o644); err != nil {
		return err
	}
	for _, dir := range []string{filepath.Join(stageKit, "userdata", "system"), filepath.Join(stageKit, "logs")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// ── Installing ───────────────────────────────────────────────────────────

// dolphinRTMarkerFile is <base>/dolphin-rtcore.json: what is installed.
type dolphinRTMarkerFile struct {
	Version   string `json:"version"`
	Digest    string `json:"digest"`
	Asset     string `json:"asset"`
	Installed string `json:"installed"`
}

// dolphinRTMarkerRead reads the marker of an installed kit. A missing or
// unreadable marker is not a usable record; the caller then treats the kit as
// needing the release asset again.
func dolphinRTMarkerRead(l dolphinRTLayout) (dolphinRTMarkerFile, bool) {
	data, err := os.ReadFile(l.marker())
	if err != nil || len(data) > 64<<10 {
		return dolphinRTMarkerFile{}, false
	}
	var m dolphinRTMarkerFile
	if json.Unmarshal(data, &m) != nil {
		return dolphinRTMarkerFile{}, false
	}
	m.Version = strings.TrimSpace(m.Version)
	m.Digest = strings.ToLower(strings.TrimSpace(m.Digest))
	return m, true
}

// dolphinRTReleaseDiffers reports whether rel is a different build than the
// one the marker records. The release tag and its version title can stay the
// same when the asset is rebuilt (a new EGL shim, for example), so the asset
// digest, not the version, says whether the installed kit is current.
func dolphinRTReleaseDiffers(have dolphinRTMarkerFile, rel dolphinRTRelease) bool {
	return !strings.EqualFold(strings.TrimSpace(have.Digest), strings.TrimSpace(rel.Digest))
}

// dolphinRTDigestShort is the first 12 hex digits of an asset digest, for logs.
func dolphinRTDigestShort(digest string) string {
	d := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(digest)), "sha256:")
	if len(d) > 12 {
		d = d[:12]
	}
	return d
}

// dolphinRTUserDirs are the folders of an installed kit that hold the
// player's own data: memory cards, save states and the kit's userdata options.
// An update copies them from the old kit into the new one before the swap, so
// replacing the kit for a new asset never drops a game save.
var dolphinRTUserDirs = []string{
	filepath.Join("core", "GC"),
	filepath.Join("core", "Gamecube"),
	filepath.Join("core", "GameCube"),
	filepath.Join("core", "Wii"),
	filepath.Join("core", "StateSaves"),
	"userdata",
}

// dolphinRTPreserveUserData copies the user folders that exist in oldKit into
// newKit, overwriting a same-named file there. Missing folders are skipped.
func dolphinRTPreserveUserData(oldKit, newKit string) error {
	for _, rel := range dolphinRTUserDirs {
		src := filepath.Join(oldKit, rel)
		st, err := os.Stat(src)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if !st.IsDir() {
			continue
		}
		dst := filepath.Join(newKit, rel)
		err = filepath.WalkDir(src, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			part, err := filepath.Rel(src, path)
			if err != nil {
				return err
			}
			target := filepath.Join(dst, part)
			if d.IsDir() {
				return os.MkdirAll(target, 0o755)
			}
			if !d.Type().IsRegular() {
				return nil
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			in, err := os.Open(path)
			if err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
			if err != nil {
				in.Close()
				return err
			}
			_, err = io.Copy(out, in)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if cerr := in.Close(); err == nil {
				err = cerr
			}
			return err
		})
		if err != nil {
			return fmt.Errorf("could not keep %s from the old Dolphin Rt:Core kit: %w", rel, err)
		}
	}
	return nil
}

// dolphinRTInstall fetches the release, checks its SHA-256, unpacks and stages
// the kit under layout.Base, pins GameCube to its launcher and makes the
// catalog see it. progress gets the download's bytes and then the compressed
// archive bytes read while it unpacks; phase says what is going on for the
// install card. Any goroutine.
func dolphinRTInstall(ctx context.Context, layout dolphinRTLayout, progress func(done, total int64), phase func(phase, detail string)) (err error) {
	if layout.Base == "" {
		return errors.New("JukaHub has no folder for Dolphin Rt:Core")
	}
	if progress == nil {
		progress = func(int64, int64) {}
	}
	if phase == nil {
		phase = func(string, string) {}
	}
	phase(installPhaseResolving, "JukaHub's private glibc runtime")
	if err := privateGlibcInstallFor(ctx, true); err != nil {
		return fmt.Errorf("JukaHub's private glibc runtime could not be installed: %w", err)
	}
	phase(installPhaseResolving, "the bash for Dolphin Rt:Core's launcher")
	if err := privateGlibcEnsureBash(ctx, progress); err != nil {
		return fmt.Errorf("the bash for Dolphin Rt:Core's launcher could not be installed: %w", err)
	}
	rt, err := dolphinRTRuntimeFor()
	if err != nil {
		return err
	}
	client := newEmulatorUpdateClient()
	phase(installPhaseResolving, "the Dolphin Rt:Core release")
	rel, err := dolphinRTFetchRelease(ctx, client, standaloneAPIBase)
	if err != nil {
		return fmt.Errorf("the Dolphin Rt:Core release could not be read: %w", err)
	}
	parent := filepath.Dir(layout.Base)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	// Stage beside the install on the same card, so the last step is a rename.
	work, err := os.MkdirTemp(parent, ".dolphin-rtcore-stage-")
	if err != nil {
		return err
	}
	// A failed or cancelled install cleans its half-unpacked folder in the
	// background: deleting hundreds of small files on a slow card must not keep
	// the install card up, nor delay the failure message. A successful one has
	// moved "kit" out of work already, so this only removes empty folders.
	defer func() {
		if err != nil {
			go os.RemoveAll(work)
			return
		}
		_ = os.RemoveAll(work)
	}()
	archive := filepath.Join(work, dolphinRTAsset)
	phase(installPhaseDownload, dolphinRTName+" "+rel.Version)
	logInfo("library", "Dolphin Rt:Core: downloading %s", rel.Version)
	sum, err := emuDownload(ctx, client, rel.URL, archive, dolphinRTMaxBytes, progress)
	if err != nil {
		return fmt.Errorf("Dolphin Rt:Core could not be downloaded: %w", err)
	}
	if err := emuDigestMatches(sum, rel.Digest); err != nil {
		return err
	}
	phase(installPhaseExtract, dolphinRTName+" "+rel.Version)
	logInfo("library", "Dolphin Rt:Core: unpacking %s", rel.Version)
	stage := filepath.Join(work, "kit")
	if err := dolphinRTExtract(ctx, archive, stage, progress); err != nil {
		return err
	}
	_ = os.Remove(archive)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := dolphinRTStageKit(filepath.Join(stage, dolphinRTKit), layout, rt); err != nil {
		return err
	}
	if _, statErr := os.Stat(layout.kit()); statErr == nil {
		if err := dolphinRTPreserveUserData(layout.kit(), filepath.Join(stage, dolphinRTKit)); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := dolphinRTWriteFile(filepath.Join(stage, "jukahub-dolphin-rtcore.sh"), dolphinRTLauncherText(rt, layout), 0o755); err != nil {
		return err
	}
	marker, _ := marshalStoreJSON(dolphinRTMarkerFile{
		Version:   rel.Version,
		Digest:    rel.Digest,
		Asset:     dolphinRTAsset,
		Installed: time.Now().UTC().Format(time.RFC3339),
	})
	if err := dolphinRTWriteFile(filepath.Join(stage, "dolphin-rtcore.json"), string(marker)+"\n", 0o644); err != nil {
		return err
	}
	// Replace the folder in one rename. An installed kit goes aside first and
	// is deleted in the background after the new one is in place: the install
	// is complete at the swap, not when thousands of old files are gone.
	oldPath := ""
	if _, statErr := os.Lstat(layout.Base); statErr == nil {
		oldPath = fmt.Sprintf("%s.old-%d", layout.Base, time.Now().UnixNano())
		if err := os.Rename(layout.Base, oldPath); err != nil {
			return err
		}
	}
	if err := os.Rename(stage, layout.Base); err != nil {
		if oldPath != "" {
			_ = os.Rename(oldPath, layout.Base)
		}
		return err
	}
	if oldPath != "" {
		go os.RemoveAll(oldPath)
	}
	invalidateEmulatorCache()
	if err := emuConsoleLauncherSet("GameCube", layout.launcher()); err != nil {
		logWarn("library", "Dolphin Rt:Core: GameCube was not pinned to it: %v", err)
	}
	dolphinRTFailed.Store(false)
	logInfo("library", "GameCube: Dolphin Rt:Core %s installed (Knulli Scarab build) in %s", rel.Version, layout.Base)
	return nil
}

// dolphinRTBeginSetup runs dolphinRTInstall with the install card up, then
// calls then. label is the game's name ("" when not a game's start), setting
// is the toast that says what happens. It returns why it did not start, ""
// when it did. Main thread.
func dolphinRTBeginSetup(label, setting string, then func()) string {
	again := "try again when that is done"
	if label != "" {
		again = "start " + label + " again when that is done"
	}
	if !dolphinRTBusy.CompareAndSwap(false, true) {
		return "Dolphin Rt:Core is already being set up — " + again
	}
	layout, err := dolphinRTBase()
	if err != nil {
		dolphinRTBusy.Store(false)
		return err.Error()
	}
	// A run never takes the install card from another one.
	if installBarActive() || !tryBeginPatchOp() {
		dolphinRTBusy.Store(false)
		return "Another download or update is running — " + again
	}
	gen, barCtx := installBarBeginRun(dolphinRTName)
	ShowToast(setting, ToastKindInfo)
	tbxPost(func() { ShowToast(setting, ToastKindInfo) })
	PlayActivateSound()
	go func() {
		ctx, cancel := context.WithTimeout(barCtx, dolphinRTSetupTimeout)
		curPhase := installPhaseDownload
		err := dolphinRTInstall(ctx, layout,
			func(done, total int64) { installBarUpdateRun(gen, curPhase, done, total) },
			func(phase, detail string) {
				if phase != "" {
					curPhase = phase
				}
				installBarUpdateRun(gen, curPhase, 0, 0)
				if detail != "" && installBarGeneration() == gen {
					installBarDetail(detail)
				}
			})
		cancelled := barCtx.Err() != nil
		cancel()
		endPatchOp()
		if err != nil {
			logWarn("library", "Dolphin Rt:Core setup: %v", err)
			installBarFailRun(gen, firstLine(emuFriendlyError(err)))
		} else {
			installBarDoneRun(gen)
		}
		tbxPost(func() {
			dolphinRTBusy.Store(false)
			switch {
			case err != nil && cancelled:
				// Stopped from the card: the player chose not to wait.
			case err != nil:
				dolphinRTFailed.Store(true)
				ShowToast("Dolphin Rt:Core could not be set up: "+emuFriendlyError(err), ToastKindError)
			case then != nil:
				then()
			}
		})
	}()
	return ""
}

// dolphinRTStartInstall sets up or updates Dolphin Rt:Core with its install
// card: a press on the GameCube or Wii tile, or on the Dolphin row, on an
// A133P handheld. The official RetroArch Dolphin core is never downloaded
// there. Main thread.
func dolphinRTStartInstall() {
	if !IsOnline() {
		ShowToast("No internet connection — connect to set up Dolphin Rt:Core", ToastKindWarning)
		return
	}
	setting := "Setting up Dolphin Rt:Core for GameCube and Wii games"
	if layout, err := dolphinRTBase(); err == nil && dolphinRTKitReady(layout) {
		setting = "Looking for a newer Dolphin Rt:Core release"
	}
	why := dolphinRTBeginSetup("", setting, func() {
		PlaySuccessSound()
		ShowToast("Dolphin Rt:Core is ready · games go in "+dolphinFoldersLabel(), ToastKindSuccess)
	})
	if why != "" {
		ShowToast(why, ToastKindInfo)
	}
}

// dolphinRTStartAllowed reports whether the game can start now: nothing else
// took the screen since the start was pressed, and the game file is there.
func dolphinRTStartAllowed(game libraryGame) bool {
	return !gameScreenSuspended() && !videoHoldsScreenAwake() && !emuPickOpen() && regularFile(game.Path)
}

// dolphinRTStart starts the game in JukaHub's Dolphin Rt:Core launcher after a
// setup, when nothing else took the screen since; otherwise a toast says it is
// ready. Main thread.
func dolphinRTStart(game libraryGame) {
	layout, err := dolphinRTBase()
	ready := err == nil && dolphinRTKitReady(layout)
	if !ready || !dolphinRTStartAllowed(game) {
		ShowToast("Dolphin Rt:Core is ready — start "+game.Label()+" again to play", ToastKindSuccess)
		return
	}
	launcher := layout.launcher()
	emuPickNoteRan(game, gameOptionsFor(game.Path), launcher)
	dolphinRTResume = game.Path
	if err := launchLibraryGame(game, launcher); err != nil {
		gameLaunchErrorToast(game.Title, err)
	}
	dolphinRTResume = ""
}

// dolphinRTLauncherPath is JukaHub's Dolphin Rt:Core launcher script in the
// data folder, or "" when there is no data folder.
func dolphinRTLauncherPath() string {
	layout, err := dolphinRTBase()
	if err != nil {
		return ""
	}
	return layout.launcher()
}

// dolphinRTOverridesPin reports whether a GameCube or Wii start on an A133P
// handheld must use Dolphin Rt:Core whatever a pin names (RetroArch's Dolphin
// core, the firmware's Dolphin, or an older console pin): the official Dolphin
// core is too slow there to run its games. A pin already on Dolphin Rt:Core is
// kept, and GameCube & Wii Off turns the override off.
func dolphinRTOverridesPin(game libraryGame) bool {
	if !dolphinRTIsSystem(game.System) || dolphinRTSoC() == "" || !dolphinPlaysHere() {
		return false
	}
	if p := gameLauncherPinned(gameOptionsFor(game.Path)); p != "" {
		return !dolphinRTIsManagedLauncher(p)
	}
	return !dolphinRTIsManagedLauncher(configuredGameLauncher(game.System, gameLauncherOverrides()))
}

// dolphinRTStartsInRT reports whether a GameCube start on an A133P handheld
// goes to Dolphin Rt:Core: the A133P override applies, or the pin (the game's
// own first, else the console's) names JukaHub's Dolphin Rt:Core launcher.
func dolphinRTStartsInRT(game libraryGame) bool {
	if !dolphinRTIsSystem(game.System) || dolphinRTSoC() == "" || !dolphinPlaysHere() {
		return false
	}
	if dolphinRTOverridesPin(game) {
		return true
	}
	if p := gameLauncherPinned(gameOptionsFor(game.Path)); p != "" {
		return dolphinRTIsManagedLauncher(p)
	}
	return dolphinRTIsManagedLauncher(configuredGameLauncher(game.System, gameLauncherOverrides()))
}

// dolphinRTFastLoadPrepare writes Faster game loading's options into the kit's
// Dolphin.ini for this launch: fast disc speed and no GameCube BIOS animation.
// raScopeApplyFormat records the old values and puts them back when the game
// exits. Off, or with a kit that has no Dolphin.ini yet, it does nothing.
// Main thread.
func dolphinRTFastLoadPrepare(game libraryGame) {
	if !fastLoadEnabled(appConfig) || !dolphinRTIsSystem(game.System) || !dolphinPlaysHere() {
		return
	}
	layout, err := dolphinRTBase()
	if err != nil {
		return
	}
	ini := filepath.Join(layout.core(), "Config", "Dolphin.ini")
	if !regularFile(ini) {
		logDebug("emulation", "Dolphin Rt:Core: no Dolphin.ini for faster loading; the kit's own load settings this launch")
		return
	}
	values := []raScopeValue{
		{Key: "FastDiscSpeed", Value: "True"},
		{Key: "SkipIPL", Value: "True"},
	}
	if _, err := raScopeApplyFormat(ini, values, raFormatEquals); err != nil {
		logWarn("emulation", "Dolphin Rt:Core: cannot set faster loading in %s: %v", ini, err)
	}
}

// dolphinRTUpdateForStart checks online for a rebuilt Dolphin Rt:Core asset
// when a GameCube game starts in an installed kit. The metadata check runs off
// the main thread: when the release asset's digest matches the installed
// marker, the game launches at once; when it differs, the setup card updates
// the kit and launch runs when it is in. A failed check or a busy update
// leaves the game to start in the kit that is there. It returns true when it
// owns the launch. Main thread.
func dolphinRTUpdateForStart(game libraryGame, layout dolphinRTLayout, launch func(launcher string)) bool {
	if hakuxUnasked || dolphinRTFailed.Load() || dolphinRTBusy.Load() || installBarActive() || !dolphinPlaysHere() || !IsOnline() {
		return false
	}
	have, _ := dolphinRTMarkerRead(layout)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		rel, err := dolphinRTFetchRelease(ctx, newEmulatorUpdateClient(), standaloneAPIBase)
		if err != nil {
			logDebug("library", "Dolphin Rt:Core: update check failed: %v", err)
			tbxPost(func() { launch(layout.launcher()) })
			return
		}
		if !dolphinRTReleaseDiffers(have, rel) {
			tbxPost(func() { launch(layout.launcher()) })
			return
		}
		tbxPost(func() {
			setting := "Updating Dolphin Rt:Core — " + game.Label() + " starts when it is in"
			why := dolphinRTBeginSetup(game.Label(), setting, func() {
				cur, err := dolphinRTBase()
				if err != nil || !dolphinRTKitReady(cur) || !dolphinRTStartAllowed(game) {
					ShowToast("Dolphin Rt:Core is ready — start "+game.Label()+" again to play", ToastKindSuccess)
					return
				}
				launch(cur.launcher())
			})
			if why != "" {
				logDebug("library", "Dolphin Rt:Core: update did not start: %s", why)
				launch(layout.launcher())
			}
		})
	}()
	return true
}

// dolphinRTNotReadyHint says why a GameCube or Wii game cannot start now: its
// only emulator on this handheld is Dolphin Rt:Core, which is not set up yet.
func dolphinRTNotReadyHint(game libraryGame) string {
	return canonicalCompatSystem(game.System) + " games run in Dolphin Rt:Core on this handheld — start " +
		game.Label() + " from the library to set it up (once)"
}

// dolphinRTLauncherForGame is chooseGameLauncher's first answer for a GameCube
// or Wii game on a TrimUI A133P handheld that goes to Dolphin Rt:Core: with the kit
// installed it checks for a rebuilt asset (dolphinRTUpdateForStart) and starts
// the game in Dolphin Rt:Core, and with no kit yet it sets Dolphin Rt:Core up
// (once, online) and starts the game in it. A per-game pin to another emulator
// is kept, and a pin already on Dolphin Rt:Core keeps the normal pinned launch
// unless the update check owns the start. False lets the usual launchers
// answer: offline, busy, GameCube & Wii Off, or a start nobody pressed for the
// game keeps the Dolphin it went to before. Main thread.
func dolphinRTLauncherForGame(game libraryGame, launch func(launcher string)) bool {
	if launch == nil || !dolphinRTStartsInRT(game) {
		return false
	}
	if layout, err := dolphinRTBase(); err == nil && dolphinRTKitReady(layout) {
		if dolphinRTUpdateForStart(game, layout, launch) {
			return true
		}
		if dolphinRTOverridesPin(game) {
			launch(layout.launcher())
			return true
		}
		return false
	}
	if !dolphinRTOverridesPin(game) {
		return false
	}
	if hakuxUnasked || dolphinRTFailed.Load() {
		// The official Dolphin core is not started instead: it is too slow on
		// this handheld, so the start says what Dolphin Rt:Core needs.
		ShowToast(dolphinRTNotReadyHint(game), ToastKindInfo)
		return true
	}
	if dolphinRTBusy.Load() {
		ShowToast("Dolphin Rt:Core is still being set up — start "+game.Label()+" again when that is done", ToastKindInfo)
		return true
	}
	if !IsOnline() {
		ShowToast("Dolphin Rt:Core needs to be downloaded first (once) — connect to the internet and start "+game.Label()+" again", ToastKindWarning)
		return true
	}
	setting := "Setting up Dolphin Rt:Core for GameCube and Wii games (once) — " + game.Label() + " starts when it is in"
	why := dolphinRTBeginSetup(game.Label(), setting, func() { dolphinRTStart(game) })
	if why != "" {
		ShowToast(why, ToastKindInfo)
		return true
	}
	return true
}

// dolphinRTPrepareLibraryLaunch is launchLibraryGame's hook for a start in
// JukaHub's Dolphin Rt:Core launcher whose kit is missing or incomplete: it
// sets the kit up again first and runs the launch again from the main loop
// (deferred). Main thread.
func dolphinRTPrepareLibraryLaunch(game libraryGame, launcher string) (deferred bool, err error) {
	resumed := dolphinRTResume == game.Path
	dolphinRTResume = ""
	if resumed || !dolphinRTIsManagedLauncher(launcher) || !dolphinRTIsSystem(game.System) || dolphinRTSoC() == "" || !dolphinPlaysHere() {
		return false, nil
	}
	if dolphinRTReady() {
		return false, nil
	}
	if dolphinRTBusy.Load() {
		return false, errors.New("Dolphin Rt:Core is still being set up — start it again when that is done")
	}
	if hakuxUnasked || !IsOnline() {
		return false, errors.New("Dolphin Rt:Core needs to be downloaded first (once) — connect to the internet and start it again")
	}
	setting := "Setting up Dolphin Rt:Core — " + game.Label() + " starts when it is in"
	why := dolphinRTBeginSetup(game.Label(), setting, func() { dolphinRTStart(game) })
	if why != "" {
		return false, errors.New(why)
	}
	return true, nil
}

// dolphinRTExtraChoice is Dolphin Rt:Core as an emulator choice for system
// when its kit is installed: a standalone emulator outside the firmware's Emus
// folders that JukaHub manages (emuchoices.go emuWithExtras).
func dolphinRTExtraChoice(system string) (emuEntry, bool) {
	if !dolphinRTIsSystem(system) || dolphinRTSoC() == "" || !dolphinPlaysHere() || !dolphinRTReady() {
		return emuEntry{}, false
	}
	launcher := dolphinRTLauncherPath()
	if launcher == "" {
		return emuEntry{}, false
	}
	return emuEntry{
		Name:   dolphinRTName,
		Detail: "Standalone",
		Status: emuAvailable,
		Launch: launcher,
		Extra:  emuChoiceStandalone,
		Glyph:  "emulator",
	}, true
}
