package main

// ps2_video.go — which renderer the ARMSX2 core draws with on the handheld
// (ps2.go).
//
// ARMSX2 draws through the GPU context RetroArch shares with it: Vulkan by
// default, OpenGL or its software renderer when the "GS Renderer" core option
// (armsx2_renderer) says so; the option takes effect at the next start. With
// OpenGL the core asks for desktop OpenGL 3.3 (OpenGL ES 3.2 only on Android
// and builds made for it), and the software renderer presents its picture
// through the same shared context. A frontend that grants none of them leaves
// the core on its "Null GS": RetroArch keeps running, paused, on a black
// screen, and nothing ends by itself (ARMSX2 issues #693, #705).
//
// What these handhelds give it:
//
//   - The firmware's Vulkan driver: TrimUI added one to the Smart Pro's
//     firmware 1.0.4 (PowerVR blobs 1.19; the Brick and Brick Pro share the
//     platform) and the Smart Pro S ships Mali's.
//   - TrimUI's own RetroArch, built with Vulkan since the SD package of
//     2024-04-01 (RetroArch 1.18, later 1.20; 1.22 on the Smart Pro S),
//     drawing straight to the panel through its "khr_display" Vulkan context
//     (RetroArch issue #18206 shows it on a Smart Pro). For a core that asks
//     for Vulkan, RetroArch switches its video driver to Vulkan by itself —
//     when driver switching is allowed. Its OpenGL driver is OpenGL ES only:
//     it refuses desktop OpenGL.
//   - The PowerVR driver's own loader (libvulkan.so.1) is from before Vulkan
//     1.1, which ARMSX2 asks for before it requests any context: with that
//     loader alone the core finds no graphics API, whatever the renderer, and
//     ends on its Null GS. JukaHub puts Khronos's loader on the card and gives
//     every start that one (ps2_vulkan_stage.go, ps2_vulkan_env.go).
//
// So every start says the renderer (ps2LaunchPrepare): Vulkan where the
// firmware has a Vulkan driver and the RetroArch that starts the game was
// built with it — read from its binary once per build (ps2RAVulkan). ARMSX2's
// own .info requires Vulkan (ps2CoreInfoText), and on this firmware neither
// its software renderer nor OpenGL ever created a render device: a RetroArch
// with Vulkan gets Vulkan and nothing else from Automatic (Software and
// OpenGL stay as a manual choice in Settings), while a RetroArch without it
// gets OpenGL, then the software renderer. RetroArch is told for that start
// that it may switch drivers and not to thread video. A start that stops at
// once with the renderer or its GPU context failing in RetroArch's log
// (ps2VideoFailureLine), that crashes in its first half minute (a GPU driver
// that falls over takes RetroArch's last log lines with it), or that ends at
// any time after the core fell back to its Null GS, marks that renderer
// failed and the card says so first (gamediag.go).
//
// A crash in the first half minute is first retried with ARMSX2's own timing
// when JukaHub's Fastest PS2 speed level was on: that level trades the GS's
// picture (minimum blending, GS readbacks ignored, deinterlacing off, no
// mipmaps, nearest textures, no trilinear), the trades ARMSX2's documentation
// warns can break
// effects, and a game that dies on a loading screen is as likely to be them
// as the renderer's. One retry per game and core build (AccurateGame), then
// the renderer is the suspect.
//
// The renderer goes into the options file RetroArch reads for the core (the
// game's own .opt when it has one), where the file holds nothing for it, the
// core's default, or the value JukaHub wrote last: one the player set in
// RetroArch's menu stays while the setting is Automatic.

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// ps2RendererSetting is Settings → Games & emulators → "PS2 renderer":
	// "auto", or a renderer in the core's own spelling.
	ps2RendererSetting = "ps2Renderer"
	ps2RendererAuto    = "auto"
	// ps2RendererChosenWhy is ps2RendererWanted's why for that choice: what
	// it picks is written whatever the options file holds.
	ps2RendererChosenWhy = "Settings → PS2 renderer"
)

// ps2RendererChoices is that row's order: Automatic, then the core's values.
var ps2RendererChoices = []string{ps2RendererAuto, ps2RendererVulkan, ps2RendererGL, ps2RendererSoftware}

// ps2RendererFrom reads the setting: ps2RendererAuto when unset or unknown.
func ps2RendererFrom(c *Config) string {
	if c != nil {
		if v, ok := customString(c.Variables.Custom, ps2RendererSetting); ok {
			if r := ps2RendererName(v); slices.Contains(ps2RendererChoices[1:], r) {
				return r
			}
		}
	}
	return ps2RendererAuto
}

// ps2RendererName is an option value in the core's own spelling.
func ps2RendererName(v string) string {
	v = strings.TrimSpace(v)
	for _, r := range []string{ps2RendererVulkan, ps2RendererGL, ps2RendererSoftware} {
		if strings.EqualFold(v, r) {
			return r
		}
	}
	return v
}

// ps2RendererLabel names a renderer for the card.
func ps2RendererLabel(r string) string {
	switch r {
	case ps2RendererGL:
		return "OpenGL ES"
	case ps2RendererSoftware:
		return "the software renderer"
	case ps2RendererAuto:
		return "Automatic"
	}
	return r
}

// ps2RendererShort names a renderer for Settings.
func ps2RendererShort(r string) string {
	if r == ps2RendererSoftware {
		return "Software"
	}
	return ps2RendererLabel(r)
}

// ── What this handheld can draw with ─────────────────────────────────────

// ps2VulkanDriver reports whether the firmware has a Vulkan driver: a loader
// or a driver manifest where a TrimUI firmware or a desktop system keeps
// them. Read once: the firmware does not change while JukaHub runs.
var ps2VulkanDriver = sync.OnceValue(func() bool {
	if dolphinVulkanPresent() {
		return true
	}
	for _, dir := range []string{"/usr/lib", "/usr/lib64", "/lib", "/lib64", "/usr/lib/aarch64-linux-gnu", "/lib/aarch64-linux-gnu", "/usr/trimui/lib"} {
		for _, name := range []string{"libvulkan.so.1", "libvulkan.so"} {
			if regularFile(filepath.Join(dir, name)) {
				return true
			}
		}
	}
	for _, dir := range []string{"/usr/share/vulkan/icd.d", "/etc/vulkan/icd.d", "/usr/local/share/vulkan/icd.d", "/usr/trimui/share/vulkan/icd.d"} {
		if m, _ := filepath.Glob(filepath.Join(dir, "*.json")); len(m) > 0 {
			return true
		}
	}
	return false
})

// ps2RAVulkanMarkers are what a RetroArch binary holds about Vulkan: the
// error a build without it logs for a core that asks for a Vulkan context,
// the loader a build with it opens, and the name of the Vulkan context that
// draws straight to the panel (these handhelds have no X11 or Wayland).
var ps2RAVulkanMarkers = [][]byte{
	[]byte("not compiled against Vulkan"),
	[]byte("libvulkan.so"),
	[]byte("khr_display"),
}

// ps2RAVulkanRead reads the RetroArch binary at bin: "yes" when it was built
// with Vulkan and its display context, "no" when it says it was built
// without (or has Vulkan with no context that can draw here), "" when it
// cannot be read or says neither. It reads the whole file (a few dozen MB at
// most): off the main thread but for a start that finds no answer recorded.
func ps2RAVulkanRead(bin string) string {
	found, err := ps2FileHas(bin, ps2RAVulkanMarkers, 256<<20)
	if err != nil {
		return ""
	}
	switch {
	case found[0]:
		return "no"
	case found[1] && found[2]:
		return "yes"
	case found[1]:
		return "no"
	}
	return ""
}

// ps2FileHas reports which of needles the first limit bytes of the file at
// p hold, read in 1 MiB pieces (the end of one piece is kept for a needle
// that spans two).
func ps2FileHas(p string, needles [][]byte, limit int64) ([]bool, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	longest := 1
	for _, n := range needles {
		longest = max(longest, len(n))
	}
	found := make([]bool, len(needles))
	buf := make([]byte, 1<<20)
	keep := 0
	var read int64
	for read < limit {
		n, err := f.Read(buf[keep:])
		if n > 0 {
			read += int64(n)
			window := buf[:keep+n]
			for i, needle := range needles {
				if !found[i] && bytes.Contains(window, needle) {
					found[i] = true
				}
			}
			keep = min(longest-1, len(window))
			copy(buf, window[len(window)-keep:])
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return found, err
		}
	}
	return found, nil
}

// ps2RAVulkanWords is an answer of ps2RAVulkanRead in words, for the log.
func ps2RAVulkanWords(answer string) string {
	switch answer {
	case "yes":
		return "built with Vulkan and its display context"
	case "no":
		return "built without Vulkan (or without a Vulkan context that draws here)"
	}
	return "its file does not say"
}

// ps2RAVulkan is ps2RAVulkanRead's answer for the RetroArch at bin, read
// once per build of it (path, size and time) and kept in armsx2.json.
func ps2RAVulkan(bin string) string {
	stamp := dolphinCoreIdentity(bin)
	if stamp == "" {
		return ""
	}
	if rec := ps2RecordGet(); rec.RAVulkanStamp == stamp {
		return rec.RAVulkan
	}
	answer := ps2RAVulkanRead(bin)
	ps2RecordUpdate(func(r *ps2Record) { r.RAVulkan, r.RAVulkanStamp = answer, stamp })
	logInfo("emulators", "PS2: RetroArch %s is %s", bin, ps2RAVulkanWords(answer))
	return answer
}

// ps2RAVulkanWarm reads it ahead for the RetroArch beside the ARMSX2 core:
// at start-up and after a setup, off the main thread.
func ps2RAVulkanWarm() {
	if ps2SoC() == "" {
		return
	}
	if core := ps2FindCore(); core != "" {
		ps2RAVulkan(coreRetroArchBinary(filepath.Dir(core)))
	}
}

// ps2RetroArchFor is the RetroArch a start in launcher runs: the one beside a
// core started directly, the one beside JukaHub's core for a script; "" when
// there is none.
func ps2RetroArchFor(launcher string) string {
	core := launcher
	if !ps2IsCore(core) {
		core = ps2FindCore()
	}
	if core == "" {
		return ""
	}
	return coreRetroArchBinary(filepath.Dir(core))
}

// ps2VulkanUsable reports whether ARMSX2 can draw with Vulkan through the
// RetroArch at bin: the firmware has a Vulkan driver and that RetroArch was
// built with Vulkan — or its file does not say, as TrimUI's own builds since
// 2024 were.
func ps2VulkanUsable(bin string) bool {
	return ps2VulkanDriver() && ps2RAVulkan(bin) != "no"
}

// ps2RendererChain is the order the renderers are tried in through the
// RetroArch at bin (see the file comment). ARMSX2 is a Vulkan core: its own
// .info requires Vulkan >= 1.1 and it draws through the frontend's Vulkan
// context, so nothing else is tried by itself on a RetroArch that has Vulkan —
// on this firmware Software and OpenGL both failed to create a render device,
// and switching to them only spent starts. They stay a manual choice.
func ps2RendererChain(bin string) []string {
	if ps2VulkanUsable(bin) {
		return []string{ps2RendererVulkan}
	}
	return []string{ps2RendererGL, ps2RendererSoftware}
}

// ps2ChainWhy says why the chain starts where it does, for the log.
func ps2ChainWhy(bin string) string {
	switch {
	case !ps2VulkanDriver():
		return "the firmware has no Vulkan driver"
	case ps2RAVulkan(bin) == "no":
		return "this RetroArch was built without Vulkan"
	}
	return "the firmware has a Vulkan driver and this RetroArch was built with Vulkan"
}

// ps2RendererWanted is the renderer a start in core through the RetroArch at
// bin gets, and why (for the log): the one mode names, else the first of the
// chain this build of the core has not failed with (all failed: the first
// again, for a newer build or RetroArch to try).
func ps2RendererWanted(mode, bin, core string) (string, string) {
	if mode != ps2RendererAuto {
		return mode, ps2RendererChosenWhy
	}
	chain := ps2RendererChain(bin)
	rec := ps2RecordGet()
	var failed []string
	if id := dolphinCoreIdentity(core); id != "" && rec.RendererCore == id {
		failed = rec.RendererFailed
	}
	why := "automatic: " + ps2ChainWhy(bin)
	for _, r := range chain {
		if !slices.Contains(failed, r) {
			if len(failed) > 0 {
				why += "; " + strings.Join(failed, " and ") + " could not draw with this build"
			}
			return r, why
		}
	}
	return chain[0], why + "; every renderer failed with this build before"
}

// ── Every start ──────────────────────────────────────────────────────────

// ps2LaunchConfigValues are RetroArch's settings for a PS2 start: a core's
// request for another GPU context than RetroArch's video driver is granted
// (RetroArch then switches to the driver for it: Vulkan for ARMSX2), and
// video is not threaded — RetroArch threads only a picture a core draws in
// memory, and its Vulkan driver would not start threaded on the Smart Pro
// (RetroArch issue #18206).
var ps2LaunchConfigValues = []raScopeValue{
	{Key: "driver_switch_enable", Value: "true"},
	{Key: "video_threaded", Value: "false"},
}

// ps2LaunchPrepare is every PS2 start's hook (gameLaunchRegisterPrepare):
// ps2LaunchConfigValues for that start in each config of the RetroArch and,
// for a key it sets itself, in ARMSX2's override, which RetroArch reads last
// (journalled and put back when RetroArch exits, racfgscope.go); then the
// renderer. It never blocks or fails a launch. Main thread.
func ps2LaunchPrepare(launcher string, game libraryGame) {
	defer func() {
		if r := recover(); r != nil {
			logWarn("emulators", "PS2: preparing the launch failed: %v", r)
		}
	}()
	// The script the firmware runs, not the stub the card's package hands the
	// launch: only the script names RetroArch and ARMSX2, and its own config
	// is the one the game reads (raLaunchTargets).
	script := scriptForLaunch(launcher, game.Path)
	if appConfig == nil || ps2SoC() == "" || !retroArchLauncher(script) || nextuiIsPakLauncher(script) {
		return
	}
	if !ps2LauncherPlays(script, game.System) {
		return
	}
	targets := raLaunchTargets(script)
	// On TrimUI handhelds, show FPS + framecount + memory stats so the player
	// can see how fast the game is running (especially on Trimui Smart Pro).
	// This scopes the "stats" preset's display switches for this launch only;
	// the player's own OSD preset goes back when RetroArch exits.
	if IsTrimuiDevice() {
		osdValues := osdPresetScopeValues("stats")
		for _, path := range targets {
			if _, err := raScopeApply(path, osdValues); err != nil {
				logWarn("emulators", "PS2: cannot show FPS stats in %s: %v", path, err)
			}
		}
	}
	for _, path := range targets {
		if _, err := raScopeApply(path, ps2LaunchConfigValues); err != nil {
			logWarn("emulators", "PS2: cannot set RetroArch's video settings in %s: %v", path, err)
		}
	}
	if override := ps2OverridePath(script); override != "" {
		if raw, err := os.ReadFile(override); err == nil {
			var held []raScopeValue
			for _, v := range ps2LaunchConfigValues {
				if _, has := raConfigGet(string(raw), v.Key); has {
					held = append(held, v)
				}
			}
			if len(held) > 0 {
				if _, err := raScopeApply(override, held); err != nil {
					logWarn("emulators", "PS2: cannot set RetroArch's video settings in %s: %v", override, err)
				}
			}
		}
	}
	core := ps2CoreFor(script)
	// RetroArch must have the core's system id before the game starts: its
	// GET_STATUS answer copies one that is missing and takes RetroArch down,
	// and the in-game menu asks for the status as it opens (coreinfo.go). A
	// card from before JukaHub wrote this file gets it repaired here, without
	// a reinstall.
	if core != "" {
		ps2EnsureCoreInfo(core)
	}
	// What this start's speed level asks ARMSX2 for. A crash in the first half
	// minute with the EE hacks on gets one accurate-timing retry before the
	// renderer is blamed (ps2AfterGame).
	ps2HacksForLaunch.Store(emuSpeedLevelFor(appConfig, ps2SystemName) == emuSpeedFastest)
	// A renderer picked by hand while ARMSX2 had no Vulkan loader it could use
	// goes back to Automatic, once, when the loader is there
	// (ps2_vulkan_stage.go).
	ps2VulkanRendererCheck(appConfig)
	want, why := ps2RendererWanted(ps2RendererFrom(appConfig), ps2RetroArchFor(script), core)
	ps2RendererWrite(script, game.Path, want, why)
	ps2ShowFPSWrite(script, game.Path)
	// Faster game loading (loadboost.go): the BIOS intro skipped for this
	// start, unless the accurate-timing retry below asks for it back.
	fastLoadPS2Prepare(script, game.Path)
	// A game whose last start crashed with those hacks on runs this once with
	// the core's own timing.
	ps2AccuratePrepare(script, game.Path)
}

// ps2HacksForLaunch is what the last PS2 launch's speed level asked ARMSX2
// for: true when it was Fastest, whose picture trades (minimum blending, GS
// readbacks ignored, deinterlacing off, no mipmaps, nearest textures, no
// trilinear or dithering) are JukaHub's own, and whose CPU trade is the
// emulated EE at 50% (the default of the PS2 CPU underclock row,
// ps2CPUTradesPrepare in emuspeed.go). A crash retry runs the core's own
// timing and clock instead (ps2AccuratePrepare below). ps2LaunchPrepare sets
// it on the main thread and ps2AfterGame reads it on the reaper's.
var ps2HacksForLaunch atomic.Bool

// ps2CoreFor is the ARMSX2 core a start in launcher runs: the core file
// itself, or the active build a RetroArch script starts.
func ps2CoreFor(launcher string) string {
	if ps2IsCore(launcher) {
		return launcher
	}
	return ps2FindCore()
}

// ps2AccurateKey identifies one game's accurate-timing retry for the core
// build at core: a new build (or a reinstalled one) gets a new try.
func ps2AccurateKey(romPath, core string) string {
	return filepath.Clean(romPath) + "|" + dolphinCoreIdentity(core)
}

// ps2AccurateChosen reports whether the game at romPath is the one whose
// crash asked for an accurate-timing start: true until that start proves
// itself (ps2StartTrouble) or crashes too (ps2AfterGame). emuSpeedPrepare
// reads it to leave the speed hacks off whatever order the launch hooks run
// in; ps2AccuratePrepare writes the core's own timing for the same start.
func ps2AccurateChosen(romPath string) bool {
	gamePath := strings.TrimSpace(romPath)
	if gamePath == "" {
		return false
	}
	// The seam emuspeed_clock_test.go uses to prove the launch hooks' order:
	// the record itself lives in the data folder, and a test does not write
	// there. Production never sets it.
	if ps2AccurateTestGame != "" {
		return filepath.Clean(ps2AccurateTestGame) == filepath.Clean(gamePath)
	}
	rec := ps2RecordGet()
	return rec.AccurateGame != "" && filepath.Clean(rec.AccurateGame) == filepath.Clean(gamePath)
}

// ps2AccurateTestGame makes ps2AccurateChosen answer true for this ROM path,
// for the test of the accurate retry's precedence over the automatic
// underclock. Production never sets it.
var ps2AccurateTestGame string

// ps2AccuratePending reports whether the game at romPath still needs its
// accurate-timing values written: it is the retry's game and this core build
// has not had its one try yet.
func ps2AccuratePending(launcher, romPath string) bool {
	if !ps2AccurateChosen(romPath) {
		return false
	}
	return ps2RecordGet().AccurateTried != ps2AccurateKey(romPath, ps2CoreFor(launcher))
}

// ps2AccuratePrepare writes ARMSX2's own picture for a game whose last start
// crashed with JukaHub's speed trades on — accurate blending and readbacks,
// mipmaps, trilinear filtering, dithering and automatic deinterlacing back,
// the BIOS intro on — and
// records that
// the retry was given. One launch, put back afterwards (raScopeApply). Main
// thread.
func ps2AccuratePrepare(launcher, romPath string) {
	if !ps2AccuratePending(launcher, romPath) {
		return
	}
	optPath := ps2OptionsPath(launcher, romPath)
	if optPath == "" {
		logInfo("emulators", "PS2: no options file for the accurate-timing retry; ARMSX2's own timing unless RetroArch's options say otherwise")
		return
	}
	values := ps2AccurateOptionValues()
	if _, err := raScopeApply(optPath, values); err != nil {
		logWarn("emulators", "PS2: could not set ARMSX2's own timing in %s: %v", optPath, err)
		return
	}
	core := ps2CoreFor(launcher)
	ps2RecordUpdate(func(r *ps2Record) {
		// AccurateGame stays until this start either proves itself past the
		// crash window (ps2StartTrouble) or crashes too (ps2AfterGame), so a
		// launch hook that runs after this one still leaves the hacks off.
		r.AccurateTried = ps2AccurateKey(romPath, core)
	})
	logInfo("emulators", "PS2: %s runs with ARMSX2's own picture this start (accurate blending and readbacks, mipmaps, trilinear and dithering, the BIOS intro); the last start crashed with JukaHub's speed trades on", filepath.Base(romPath))
}

// ps2AccurateOptionValues is ARMSX2's own picture for the accurate-timing
// retry, and its own CPU clock (100%): a start that crashed with JukaHub's
// speed hacks on must not also keep a "PS2 CPU underclock" the player chose,
// or the retry answers two questions at once. Pure.
func ps2AccurateOptionValues() []raScopeValue {
	return []raScopeValue{
		{Key: "armsx2_blending_accuracy", Value: "Basic"},
		{Key: "armsx2_hw_download_mode", Value: "Accurate"},
		{Key: "armsx2_mipmapping", Value: "enabled"},
		{Key: "armsx2_texture_filtering", Value: "Bilinear (PS2)"},
		{Key: "armsx2_trilinear_filtering", Value: "Automatic"},
		{Key: "armsx2_dithering", Value: "Unscaled"},
		{Key: "armsx2_deinterlacing", Value: "Automatic"},
		{Key: "armsx2_fast_boot", Value: "disabled"},
		{Key: "armsx2_ee_cycle_rate", Value: "100%"},
		{Key: "armsx2_ee_cycle_skip", Value: "disabled"},
	}
}

// ps2OverridePath is ARMSX2's RetroArch override (config/ARMSX2/ARMSX2.cfg)
// beside the config the launch reads; "" when no config is readable.
func ps2OverridePath(launcher string) string {
	targets := raLaunchTargets(launcher)
	if len(targets) == 0 {
		return ""
	}
	return raCoreOverridePath(targets[0], ps2CoreName)
}

// ps2RendererWrite puts want into the options file RetroArch reads for the
// core (ps2OptionsPath) where it holds nothing for it, the core's default
// (Vulkan), or the value JukaHub wrote last; while the setting is Automatic a
// renderer the player chose in RetroArch's menu stays, and one chosen in
// Settings is written whatever the file holds. Main thread.
func ps2RendererWrite(launcher, romPath, want, why string) {
	optPath := ps2OptionsPath(launcher, romPath)
	if optPath == "" {
		logInfo("emulators", "PS2: no RetroArch options file to set the renderer in; ARMSX2's own (Vulkan) this launch")
		return
	}
	text := ""
	if data, err := os.ReadFile(optPath); err == nil {
		text = string(data)
	} else if !os.IsNotExist(err) {
		// There but unreadable (a card error): never written over blind.
		logWarn("emulators", "PS2: cannot read %s: %v", optPath, err)
		return
	}
	value, set := raConfigGet(text, ps2RendererKey)
	current := ps2RendererName(value)
	if set && current == want {
		logInfo("emulators", "PS2: ARMSX2 draws with %s (%s)", want, why)
		return
	}
	rec := ps2RecordGet()
	ours := filepath.Clean(rec.RendererPath) == filepath.Clean(optPath) && strings.EqualFold(current, rec.Renderer)
	if why != ps2RendererChosenWhy && set && current != "" && current != ps2RendererVulkan && !ours {
		logInfo("emulators", "PS2: ARMSX2 draws with %s, as set in RetroArch (%s); JukaHub's pick would be %s (%s)", current, optPath, want, why)
		return
	}
	updated, _ := raConfigSet(text, ps2RendererKey, want)
	if err := os.MkdirAll(filepath.Dir(optPath), 0o755); err != nil {
		logWarn("emulators", "PS2: could not set ARMSX2's renderer in %s: %v", optPath, err)
		return
	}
	if err := AtomicWrite(optPath, []byte(updated), 0o644); err != nil {
		logWarn("emulators", "PS2: could not set ARMSX2's renderer in %s: %v", optPath, err)
		return
	}
	ps2RecordUpdate(func(r *ps2Record) { r.Renderer, r.RendererPath = want, filepath.Clean(optPath) })
	logInfo("emulators", "PS2: ARMSX2 draws with %s this launch (%s); %s now says so", want, why, optPath)
}

// ps2ShowFPSWrite turns ARMSX2's own frame counter on for a start (Core
// Options → Show FPS). A file with no line for it, or the core's default
// (disabled), gets enabled; any other value is the player's and stays. Main
// thread.
func ps2ShowFPSWrite(launcher, romPath string) {
	optPath := ps2OptionsPath(launcher, romPath)
	if optPath == "" {
		logInfo("emulators", "PS2: no RetroArch options file for ARMSX2's Show FPS")
		return
	}
	text := ""
	if data, err := os.ReadFile(optPath); err == nil {
		text = string(data)
	} else if !os.IsNotExist(err) {
		// There but unreadable (a card error): never written over blind.
		logWarn("emulators", "PS2: cannot read %s: %v", optPath, err)
		return
	}
	if cur, set := raConfigGet(text, ps2ShowFPSKey); set {
		if raValueEqual(cur, "enabled") {
			return
		}
		if !emuSpeedIsDefault(cur, []string{"disabled"}) {
			logInfo("emulators", "PS2: ARMSX2's Show FPS stays %s, as set in RetroArch", cur)
			return
		}
	}
	updated, _ := raConfigSet(text, ps2ShowFPSKey, "enabled")
	if err := os.MkdirAll(filepath.Dir(optPath), 0o755); err != nil {
		logWarn("emulators", "PS2: could not set ARMSX2's Show FPS in %s: %v", optPath, err)
		return
	}
	if err := AtomicWrite(optPath, []byte(updated), 0o644); err != nil {
		logWarn("emulators", "PS2: could not set ARMSX2's Show FPS in %s: %v", optPath, err)
		return
	}
	logInfo("emulators", "PS2: ARMSX2's Show FPS is on this launch; %s now says so", optPath)
}

// ps2OptionsPath is the options file RetroArch reads for the ARMSX2 core when
// launcher plays romPath: the game's own, the folder's or the core's .opt, or
// the shared file when global_core_options is on (raTuneCoreOptionFile); the
// core's .opt to create when none is there yet. "" when no RetroArch config is
// readable.
func ps2OptionsPath(launcher, romPath string) string {
	targets := raLaunchTargets(launcher)
	if len(targets) == 0 {
		return ""
	}
	cfgPath := targets[0]
	path, _, err := raTuneEnsureCoreOptionFile(cfgPath, ps2CoreName, romPath)
	if err != nil {
		logWarn("emulators", "PS2: cannot make ARMSX2's options file: %v", err)
		return ""
	}
	return path
}

// ── After a start ────────────────────────────────────────────────────────

// ps2CrashWindow is how far into a PS2 start a crash counts as its
// renderer's (ps2StartTrouble): ARMSX2 sets its GPU renderer up in the
// start's first seconds, and starting the core on an A53 takes some of them.
const ps2CrashWindow = 30 * time.Second

// ps2StartTrouble is gamediag's look at a start in the ARMSX2 core that
// ended after ran: crash is the signal it crashed on within ps2CrashWindow
// (SIGABRT, SIGBUS or SIGSEGV; 0 for anything else and for a start JukaHub
// stopped), taken is the same signal when JukaHub had just taken the screen
// for itself (the core was drawing until the grab, so its renderer is not
// what failed), and quiet is ps2QuietFailure. Reaper goroutine.
func ps2StartTrouble(game libraryGame, launcher, logPath string, waitErr error, ran time.Duration, stopped bool) (crash, taken int, quiet bool) {
	if ps2SoC() == "" || !ps2LauncherPlays(launcher, game.System) {
		return 0, 0, false
	}
	sig := 0
	if _, s := gameLaunchExitStatus(waitErr); !stopped {
		switch s {
		case 6, 7, 11: // SIGABRT, SIGBUS, SIGSEGV
			sig = s
		}
	}
	// A start that got past the crash window proves the accurate-timing retry
	// it was given: the speed level applies again next time.
	if ran > ps2CrashWindow && !stopped {
		if rec := ps2RecordGet(); rec.AccurateGame != "" && filepath.Clean(rec.AccurateGame) == filepath.Clean(game.Path) {
			ps2RecordUpdate(func(r *ps2Record) { r.AccurateGame = "" })
		}
	}
	if sig != 0 && gaScreenTakenWithin(ps2ScreenTakenWindow) {
		// Select + L2 (or a Home take) grabbed the pad and JukaHub stopped
		// the game: a crash here came from that stop, or from the core
		// answering it, not from a renderer that had been drawing fine —
		// whether the game had run for 14 seconds or two minutes.
		taken = sig
	} else if sig != 0 && ran <= ps2CrashWindow {
		crash = sig
	}
	return crash, taken, ps2QuietFailure(game, launcher, logPath)
}

// ps2ScreenTakenWindow is how long after JukaHub takes a game's screen a
// crash still counts as that take's doing rather than the renderer's: the
// reaper notices a dead game within a second, and the grab, the stop and the
// overlay's first frame come right after it.
const ps2ScreenTakenWindow = 4 * time.Second

// ps2AfterGame is the reaper's hook for a start in the ARMSX2 core that did
// not get going, that crashed in its first half minute (crashSig, the
// signal; 0 for none), that crashed while JukaHub took the screen
// (takenSig: the renderer was drawing, so it is left alone), or that ended
// after the core never drew (gamediag.go): a core that looked for its
// resources folder on disk gets it at the next start (ps2_setup.go's
// ResNeeded); a crash in the first half minute with JukaHub's speed hacks on
// gets one accurate-timing retry first (ps2AccuratePrepare); a renderer that
// could not draw — read before the resources folder, which holds only fonts and
// the BIOS index — or that the start crashed with, when its log names nothing
// else, is replaced by the next one, or, chosen in Settings, named on the card. ok is false for every other start. Reaper goroutine.
func ps2AfterGame(game libraryGame, launcher, logPath string, crashSig, takenSig int) (issue launchIssue, ok bool) {
	if ps2SoC() == "" || !ps2LauncherPlays(launcher, game.System) {
		return launchIssue{}, false
	}
	core := ps2CoreFor(launcher)
	if takenSig != 0 {
		// JukaHub grabbed the pad and stopped the game for itself (the
		// in-game menu or the assistant) when the core ended: ARMSX2 had been
		// drawing until then, so no renderer change is offered, and the card
		// says what happened instead of quoting a line that was never in the
		// log.
		return launchIssue{
			Level: int(gameDiagSure),
			Title: "ARMSX2 crashed while JukaHub took the screen",
			Detail: "The core ended on signal " + strconv.Itoa(takenSig) + " (" + gameDiagSignalName(takenSig) + ") while JukaHub was grabbing the pad and stopping the game for its in-game menu (or the assistant). " +
				"ARMSX2 had been drawing until then, so JukaHub left its GS Renderer as it is. Start the game again; if it ends the same way every time that menu opens, the core is what fails on this device.",
		}, true
	}
	if strings.TrimSpace(logPath) == "" && crashSig == 0 {
		return launchIssue{}, false
	}
	// The renderer's failure comes first. A core RetroArch gave no graphics API
	// draws nothing however long it runs, and the resources folder only holds
	// the core's fonts and BIOS index: when a log names both, the renderer is
	// what stopped the start (JH-CCTGN6 read a font probe as the cause of a
	// start whose core had no GS at all, so the next start would have fetched
	// the folder instead of the renderer). The folder is the answer only when
	// the log names no renderer failure.
	line, resources := ps2AfterGameLine(logPath)
	if resources {
		if line != "" {
			if issue, ok := ps2ResourcesAfterGame(core, line); ok {
				return issue, true
			}
		}
		line = ""
	}
	// What JukaHub knows, in the card's words: RetroArch's own line about a
	// driver it could not open, or the signal this start ended on. A GPU
	// driver that falls over while the renderer starts leaves no line —
	// RetroArch's last lines die with it — and none is ever made up for the
	// card to quote as its log.
	rendererLine := line
	quoted := ""
	switch {
	case line != "":
		quoted = "its log: \"" + line + "\""
	case crashSig > 0:
		line = "it ended on signal " + strconv.Itoa(crashSig) + " (" + gameDiagSignalName(crashSig) + ") while ARMSX2 started"
		quoted = line
	default:
		return launchIssue{}, false
	}
	// A core with no graphics API at all, on a handheld whose own Vulkan
	// loader is older than ARMSX2 can use and whose start was not given
	// JukaHub's: no renderer failed, so none is marked or switched, and the
	// card says what is fetched next (ps2_vulkan_stage.go). JH-MBBAHY and
	// JH-YHRPUJ blamed the software renderer and "this RetroArch" for it.
	if issue, ok := ps2VulkanLoaderIssue(rendererLine, quoted); ok {
		return issue, true
	}
	// A crash in the start's first half minute while JukaHub's Fastest PS2
	// speed hacks were on gets one retry with the core's own picture before the
	// renderer is suspected: the cheapest blending and the readbacks that skip
	// the GPU's copy are exactly what a loading screen that reads its own frame
	// buffer breaks on, and PCSX2 itself ships them off. One retry per game and
	// core build, then the renderer logic below takes over.
	if crashSig > 0 && rendererLine == "" && ps2HacksForLaunch.Load() && strings.TrimSpace(game.Path) != "" {
		rec := ps2RecordGet()
		if rec.AccurateTried == ps2AccurateKey(game.Path, core) {
			// The accurate-timing start crashed too: the retry is done, and the
			// game's speed level is not to be held down for ever.
			if rec.AccurateGame != "" {
				ps2RecordUpdate(func(r *ps2Record) { r.AccurateGame = "" })
			}
		} else {
			ps2RecordUpdate(func(r *ps2Record) { r.AccurateGame = filepath.Clean(game.Path) })
			logWarn("emulators", "PS2: ARMSX2 crashed while it started %s with JukaHub's speed hacks on; the next start uses the core's own timing", filepath.Base(game.Path))
			return launchIssue{
				Level: int(gameDiagSure),
				Title: "ARMSX2 crashed while it started",
				Detail: "The core ended on signal " + strconv.Itoa(crashSig) + " (" + gameDiagSignalName(crashSig) + ") in its first half minute, with JukaHub's Fastest PS2 speed setting on: minimum blending, GS readbacks ignored and deinterlacing off, which can break a game that reads its own frame buffer or an interlaced one whose fields it blends. " +
					"The next start runs with ARMSX2's own picture and the BIOS intro, which is what PCSX2 is built for. If that start crashes too, the game or this ARMSX2 build is what fails, not the speed setting.",
			}, true
		}
	}
	if mode := ps2RendererModeNow(); mode != ps2RendererAuto {
		logWarn("emulators", "PS2: ARMSX2 could not draw with %s, chosen in Settings (%s)", mode, line)
		return launchIssue{
			Level:  int(gameDiagLikely),
			Title:  "ARMSX2 could not draw with " + ps2RendererLabel(mode),
			Detail: "RetroArch stopped before the game drew, or never showed a picture (" + quoted + "). " + ps2RendererLabel(mode) + " is chosen in Settings → Emulation → PS2 renderer: Automatic uses Vulkan where this RetroArch has it, and Software and OpenGL are a choice by hand there.",
		}, true
	}
	optPath := ps2OptionsPath(launcher, game.Path)
	if optPath == "" {
		return launchIssue{
			Level:  int(gameDiagLikely),
			Title:  "RetroArch could not draw for ARMSX2",
			Detail: "RetroArch stopped before the game drew (" + quoted + "). Set ARMSX2's renderer to Software or OpenGL in RetroArch (Quick Menu → Core Options → GS Renderer), then start the game again.",
		}, true
	}
	text := ""
	if data, err := os.ReadFile(optPath); err == nil {
		text = string(data)
	} else if !os.IsNotExist(err) {
		// There but unreadable (a card error): never written over blind.
		return launchIssue{}, false
	}
	current := ps2RendererVulkan // the core's default
	if v, set := raConfigGet(text, ps2RendererKey); set && strings.TrimSpace(v) != "" {
		current = ps2RendererName(v)
	}
	coreID := dolphinCoreIdentity(core)
	rec := ps2RecordGet()
	var failed []string
	if rec.RendererCore == coreID {
		failed = rec.RendererFailed // the same build: what it failed with still counts
	}
	if !slices.Contains(failed, current) {
		failed = append(failed, current)
	}
	next := ""
	for _, r := range ps2RendererChain(ps2RetroArchFor(launcher)) {
		if !slices.Contains(failed, r) {
			next = r
			break
		}
	}
	if next == "" {
		ps2RecordUpdate(func(r *ps2Record) { r.RendererFailed, r.RendererCore = failed, coreID })
		labels := make([]string, 0, len(failed))
		for _, r := range failed {
			labels = append(labels, ps2RendererLabel(r))
		}
		tried := strings.Join(labels, " and ")
		if crashSig > 0 && rendererLine == "" {
			// The core ended on a signal with no renderer failure in its log:
			// the renderer had been set up, so switching it is not the answer
			// (and with Vulkan the only one this RetroArch offers ARMSX2, there
			// is none to switch to).
			logWarn("emulators", "PS2: ARMSX2 crashed while it started this game with %s (%s)", tried, line)
			return launchIssue{
				Level: int(gameDiagSure),
				Title: "ARMSX2 crashed while it started this game",
				Detail: "The core ended on signal " + strconv.Itoa(crashSig) + " (" + gameDiagSignalName(crashSig) + ") while it started." +
					" Its log names no renderer failure, and " + tried + " is the only renderer this RetroArch gives ARMSX2, so the game or this ARMSX2 build is what failed: " +
					"Settings → Emulation → PS2 emulator installs a newer ARMSX2, and another game tells you whether it is the build or this game. Settings → Emulation → PS2 renderer can force Software for a test, but it is slow and may not draw at all here.",
			}, true
		}
		logWarn("emulators", "PS2: RetroArch could not draw for ARMSX2 with %s (%s)", tried, line)
		return launchIssue{
			Level:  int(gameDiagLikely),
			Title:  "This RetroArch could not draw for ARMSX2",
			Detail: "RetroArch stopped before the game drew with " + tried + " (" + quoted + ")." + ps2RAContextSuffix(logPath) + ps2RAVersionAdvice() + " A newer ARMSX2 (Settings → Emulation → PS2 emulator) or a newer RetroArch for this device may draw.",
		}, true
	}
	updated, _ := raConfigSet(text, ps2RendererKey, next)
	if err := os.MkdirAll(filepath.Dir(optPath), 0o755); err != nil {
		logWarn("emulators", "PS2: could not set ARMSX2's renderer in %s: %v", optPath, err)
		return launchIssue{}, false
	}
	if err := AtomicWrite(optPath, []byte(updated), 0o644); err != nil {
		logWarn("emulators", "PS2: could not set ARMSX2's renderer in %s: %v", optPath, err)
		return launchIssue{}, false
	}
	ps2RecordUpdate(func(r *ps2Record) {
		r.RendererFailed, r.RendererCore = failed, coreID
		r.Renderer, r.RendererPath = next, filepath.Clean(optPath)
	})
	logInfo("emulators", "PS2: ARMSX2 could not draw with %s (%s); %s now says %s", current, line, optPath, next)
	return launchIssue{
		Level:  int(gameDiagSure),
		Title:  "ARMSX2 will draw with " + ps2RendererLabel(next) + " next time",
		Detail: "ARMSX2 could not draw with " + ps2RendererLabel(current) + " here (" + quoted + "). JukaHub set its GS Renderer to " + next + " (" + optPath + "): start the game again.",
	}, true
}

// ps2RAVersionAdvice is the concrete newer build for an older Brick firmware:
// TrimUI's 1.1.0 SD base patch carries RetroArch 1.21.0 (the Brick's SD
// package is still 1.19.1 from 2024-11-05). "" on another model or a firmware
// that already has it. Pure; ps2RAVersionAdvice reads this device.
func ps2RAVersionAdviceFor(model DeviceModel, firmware string) string {
	if model != DeviceTrimuiBrick || firmware == "" || !fwVersionNewer("1.1.0", firmware) {
		return ""
	}
	return " TrimUI's Brick SD package is still RetroArch 1.19.1; firmware 1.1.0's SD base patch includes 1.21.0 (Settings → About → Stock firmware)."
}

// ps2RAVersionAdvice is ps2RAVersionAdviceFor for this handheld and firmware.
func ps2RAVersionAdvice() string {
	return ps2RAVersionAdviceFor(DetectDevice(), fwStockVersion())
}

// ps2RAContextSuffix is ps2RAContextNote with a leading space, for a card
// detail; "" when the log says nothing about the context.
func ps2RAContextSuffix(logPath string) string {
	if note := ps2RAContextNote(logPath); note != "" {
		return " " + note
	}
	return ""
}

// ps2RAContextNote explains, from RetroArch's own log, why a core that asked
// for Vulkan did not get it: this build was made without Vulkan, driver
// switching was off, the Vulkan driver failed and fell back to OpenGL, or the
// display driver that ran is OpenGL. "" when the log names none of these.
func ps2RAContextNote(logPath string) string {
	lines := ps2LogTailLines(logPath)
	driver := ""
	for _, line := range lines {
		lower := strings.ToLower(line)
		switch {
		case strings.Contains(lower, "not compiled against vulkan"):
			return "This RetroArch was built without Vulkan."
		case strings.Contains(lower, "driver switching disabled"):
			return "RetroArch's driver switching is off, so it did not switch to Vulkan for ARMSX2."
		case strings.Contains(lower, "vulkan driver failed to start"):
			return "RetroArch's Vulkan driver failed to start, so it fell back to OpenGL."
		}
		const marker = `Found display driver: "`
		if i := strings.Index(line, marker); i >= 0 {
			rest := line[i+len(marker):]
			if j := strings.IndexByte(rest, '"'); j > 0 {
				driver = rest[:j]
			}
		}
	}
	switch strings.ToLower(driver) {
	case "gl", "glcore", "gles":
		return `RetroArch's log names its display driver: "` + driver + `". ARMSX2 needs a Vulkan context, which this OpenGL driver cannot give it.`
	}
	return ""
}

// ps2AfterGameLine is the log line ps2AfterGame reads for a start that never
// got going: the renderer's failure, or, when the log names none, the core
// looking for its resources folder on disk (resources: for
// ps2ResourcesAfterGame). "" when the log says neither.
func ps2AfterGameLine(logPath string) (line string, resources bool) {
	if line = ps2VideoFailureIn(logPath); line != "" {
		return line, false
	}
	return ps2LogLastLine(logPath, ps2ResourcesFailureLine), true
}

// ps2ResourcesAfterGame records that JukaHub's core, a build that carries its
// resources, looked for the folder on disk all the same (line, from its log):
// the next start fetches it from the same release (ps2Inspect). ok is false
// when that folder was wanted already: the diagnosis says what is missing.
func ps2ResourcesAfterGame(core, line string) (launchIssue, bool) {
	rec := ps2RecordGet()
	if core == "" || !ps2CoreIsOurs(core, rec) || ps2RecordNeedsResources(rec) {
		return launchIssue{}, false
	}
	ps2RecordUpdate(func(r *ps2Record) { r.ResNeeded = r.Release })
	logWarn("emulators", "PS2: ARMSX2 %s looked for its resources folder on disk (%s); the next start fetches it", rec.Release, line)
	return launchIssue{
		Level:  int(gameDiagSure),
		Title:  "ARMSX2 needs its resources folder",
		Detail: "This ARMSX2 build still looked for its resources on the card (its log: \"" + line + "\"). The next start fetches the folder from the same release (once, online): start the game again.",
	}, true
}

// ps2QuietFailure reports whether a start in the ARMSX2 core ended — at any
// time, by the player's hand too — after the core never drew (its Null GS:
// RetroArch stays on a black screen until the player leaves) or looked for
// its resources folder on disk and never got the game going. The card opens
// for such a start as for one that stopped at once, and ps2AfterGame changes
// what failed (gamediag.go). Reaper goroutine.
func ps2QuietFailure(game libraryGame, launcher, logPath string) bool {
	if ps2SoC() == "" || strings.TrimSpace(logPath) == "" || !ps2LauncherPlays(launcher, game.System) {
		return false
	}
	if ps2LogLastLine(logPath, ps2NullGSLine) != "" {
		return true
	}
	// A file the core looked for and went on without is not a start that
	// failed: JH-N9PNBM read a patches.zip probe before the game booted as
	// "the core never drew", and a quit after 2m55s got the card.
	return ps2LogLastLineUnplayed(logPath, ps2ResourcesFailureLine) != ""
}

// ps2VideoFailedStart reports whether a start in the ARMSX2 core stopped with
// the renderer failing to draw, or crashed in its first half minute
// (crashSig, ps2StartTrouble), or crashed while JukaHub took the screen
// (takenSig: the core had been drawing, so its build is not what failed). The
// core build is not what failed then, as far as the card can tell, so
// gamediag.go keeps such a start out of a new build's probation and lets
// ps2AfterGame switch the renderer, or leave it alone, instead. Reaper
// goroutine.
func ps2VideoFailedStart(game libraryGame, launcher, logPath string, crashSig, takenSig int) bool {
	return ps2SoC() != "" && ps2LauncherPlays(launcher, game.System) &&
		(takenSig != 0 || crashSig > 0 || (strings.TrimSpace(logPath) != "" && ps2VideoFailureIn(logPath) != ""))
}

// ps2VideoFailureIn is the last line of the end of RetroArch's log at path
// that shows the renderer failing (the one nearest the stop), trimmed for the
// card; "" when there is none.
func ps2VideoFailureIn(path string) string {
	return ps2LogLastLine(path, ps2VideoFailureLine)
}

// ps2LogLastLine is the last line of the end of RetroArch's log at path that
// match accepts, trimmed for the card; "" when there is none.
func ps2LogLastLine(path string, match func(string) bool) string {
	lines := ps2LogTailLines(path)
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if match(line) {
			return ps2LogClip(line)
		}
	}
	return ""
}

// ps2LogLastLineUnplayed is ps2LogLastLine for a line that is only a failure
// while nothing after it shows the core had the game: no line the core printed
// once it was running (ps2CorePlayedLine) may follow it. "" when one does.
func ps2LogLastLineUnplayed(path string, match func(string) bool) string {
	lines := ps2LogTailLines(path)
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if ps2CorePlayedLine(line) {
			return ""
		}
		if match(line) {
			return ps2LogClip(line)
		}
	}
	return ""
}

// ps2LogTailLines is the end of RetroArch's log at path, line by line; nil
// when it cannot be read.
func ps2LogTailLines(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > dolphinLogTail {
		if _, err := f.Seek(-dolphinLogTail, io.SeekEnd); err != nil {
			return nil
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, dolphinLogTail))
	if err != nil {
		return nil
	}
	return strings.Split(string(data), "\n")
}

// ps2LogClip shortens a log line for the card.
func ps2LogClip(line string) string {
	if r := []rune(line); len(r) > 160 {
		return string(r[:160]) + "…"
	}
	return line
}

// ps2CorePlayedLine reports whether a log line shows the core with the game
// running: PCSX2's own frame counter, or the line naming the game it booted.
// A failure line above one of these is a probe the core went on without.
func ps2CorePlayedLine(line string) bool {
	l := strings.ToLower(line)
	return strings.Contains(l, "perflog:") || strings.Contains(l, "game changed:")
}

// ps2VideoFailureLine reports whether a RetroArch log line says the renderer,
// its GPU context or the video driver failed: RetroArch's own lines as
// dolphinVideoFailureLine reads them, PCSX2's "Failed to create render
// device" and the like from the core, and the core's fall back to its Null
// GS when it got no context at all.
func ps2VideoFailureLine(line string) bool {
	if dolphinVideoFailureLine(line) || ps2NullGSLine(line) {
		return true
	}
	l := strings.ToLower(line)
	if !strings.Contains(l, "fail") && !strings.Contains(l, "unable") && !strings.Contains(l, "could not") {
		return false
	}
	if strings.Contains(l, "shared object") || strings.Contains(l, "dlopen") || strings.Contains(l, "bios") {
		return false
	}
	for _, s := range []string{"render device", "gs device", "initialize gs", "init gs", "gs renderer", "renderer", "gs backend"} {
		if strings.Contains(l, s) {
			return true
		}
	}
	return false
}

// ps2NullGSLine reports whether a log line is the core on its Null GS: the
// fall back line ("Frontend refused Vulkan HW context; falling back to Null
// GS."), or the device its Null GS names on the next one ("Null host device
// (no graphics API)"). The core then keeps running with no picture and
// nothing ends by itself, so a start like that is one that never drew however
// long the player left it (JH-CCTGN6: a quit after 2m14s).
func ps2NullGSLine(line string) bool {
	l := strings.ToLower(line)
	if strings.Contains(l, "null gs") && (strings.Contains(l, "fall") || strings.Contains(l, "refus")) {
		return true
	}
	return strings.Contains(l, "null host device")
}

// ps2NullGSIn reports whether any of RetroArch's log lines is the core on its
// Null GS (ps2NullGSLine).
func ps2NullGSIn(lines []string) bool {
	for _, line := range lines {
		if ps2NullGSLine(line) {
			return true
		}
	}
	return false
}

// ps2ResourcesFailureLine reports whether a log line is the core failing to
// find a file of its resources folder: a line the core logged (RetroArch
// prefixes them "[libretro") or one naming the game index, with a failure.
func ps2ResourcesFailureLine(line string) bool {
	l := strings.ToLower(line)
	if !strings.Contains(l, "gameindex") && !(strings.Contains(l, "[libretro") && strings.Contains(l, "resource")) {
		return false
	}
	for _, s := range []string{"fail", "missing", "not found", "cannot", "could not", "unable", "no such file"} {
		if strings.Contains(l, s) {
			return true
		}
	}
	return false
}

// ── Settings → Games & emulators ─────────────────────────────────────────

// ps2RendererSettingsRow is "PS2 renderer", under "PS2 speed", on the
// handheld while PlayStation 2 is on.
func ps2RendererSettingsRow() setRow {
	return setRow{
		ID: ps2RendererSetting, Label: "PS2 renderer", Kind: setKindChoice,
		Visible: func(c *Config) bool { return ps2SoC() != "" && ps2Enabled(c) },
		Detail:  ps2RendererDetail,
		Options: func(*Config) []setOption {
			return []setOption{
				{Value: ps2RendererAuto, Label: "Automatic", Note: "Vulkan where this RetroArch and the firmware have it, else OpenGL ES; a renderer that cannot draw is replaced by the next"},
				{Value: ps2RendererVulkan, Label: "Vulkan", Note: "ARMSX2's own: the GPU draws the PS2's picture"},
				{Value: ps2RendererGL, Label: "OpenGL ES", Note: "The GPU through OpenGL, for a RetroArch without Vulkan"},
				{Value: ps2RendererSoftware, Label: "Software", Note: "The CPU draws: the slowest, but the GPU only shows the picture"},
			}
		},
		Current: func(c *Config) int { return slices.Index(ps2RendererChoices, ps2RendererFrom(c)) },
		Choose: func(c *Config, value string) {
			r := ps2RendererName(value)
			if !slices.Contains(ps2RendererChoices[1:], r) {
				r = ps2RendererAuto
			}
			setStoreString(c, ps2RendererSetting, r)
			ps2SyncMode(c)
			setToast("PS2 renderer: " + ps2RendererShort(r) + " · from the next game")
		},
	}
}

// ps2RendererDetail is that row's second line. Cheap: drawn every frame.
func ps2RendererDetail(c *Config) string {
	if r := ps2RendererFrom(c); r != ps2RendererAuto {
		return ps2RendererShort(r) + " · chosen here; Automatic tries each in turn"
	}
	if r := ps2RecordGet().Renderer; r != "" {
		return "Automatic · " + ps2RendererShort(r) + " at the last start"
	}
	return "Automatic · Vulkan where RetroArch and the firmware have it, else OpenGL ES"
}

func init() {
	gameLaunchRegisterPrepare(ps2LaunchPrepare)
}
