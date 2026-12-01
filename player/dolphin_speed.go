package main

// dolphin_speed.go — Settings → Games & emulators → "GameCube speed": how much
// of Dolphin's accuracy JukaHub trades for frames on the handheld.
//
// Juka, 2026-11-21: "are there any optimizations we can do for Trimui Smart Pro
// to get Gamecube sort of running at least a few fps?". The A133P (four
// Cortex-A53 at 1.8 GHz, a PowerVR GE8300, 1 GB) is far below what Dolphin is
// written for, and the machine is already the game's while it plays
// (xboxboost.go: every core at its top clock, the GPU at full speed, JukaHub's
// memory handed back, the game's process ahead of everything else). What is
// left is Dolphin's own settings and RetroArch's around it. Two levels, written
// for one launch at a time through raScopeApply (racfgscope.go: journalled,
// put back when RetroArch exits) into the options file RetroArch reads for the
// game (raTuneCoreOptionFile) and into its config:
//
//	Fast     nothing a game's picture depends on. Dolphin's CPU on a thread
//	         of its own beside its GPU's ("dual core": with four slow cores the
//	         one setting that matters most, so it is set on every launch; its
//	         aarch64 freeze was fixed on 2026-10-23, and an older core is
//	         replaced before it starts, dolphin_setup.go), shaders compiled in
//	         the background with the object skipped for the frame or two that
//	         takes, native resolution (640x528), duplicate frames not presented
//	         again, EFB copies written back to RAM only when they are read, no
//	         fullscreen upscale of every EFB copy (at x1 native the copy is
//	         already the size asked for, so the scale changes no pixel), the
//	         texture cache at its fastest level (Dolphin's own default) and its
//	         frame timing on the timer instead of a busy-wait on one of four
//	         slow cores; in RetroArch no run-ahead, preemptive frames or
//	         rewind, each of which would run Dolphin twice or save its whole
//	         state every frame.
//	Fastest  Fast, and every trade Dolphin's hacks offer that still lets a
//	         game boot: the CPU's reads of the GPU's frame buffer skipped
//	         ("Skip EFB Access from CPU": a read-back on a mobile GPU waits
//	         for every draw before it; some effects that read the screen go —
//	         Sunshine's goop, a lens flare, a targeting reticle), VI Skip on
//	         (Dolphin skips vertical-blank interrupts when it falls behind,
//	         so a slow game skips frames instead of slowing its audio;
//	         Dolphin warns it can freeze or glitch some games), textures
//	         decoded on the GPU, XFB copies presented immediately and EFB
//	         copies kept out of VRAM (two copies per frame fewer; a game that
//	         reads its own output later shows it late or not at all), disc
//	         reads fast-forwarded ("Speed Up Disc Transfer": a load or a
//	         streamed texture no longer waits on the drive's real speed), the
//	         finished frame handed over the moment it is drawn ("Rush Frame
//	         Presentation": no wait for the presentation thread's slot), EFB
//	         format changes no longer emulated (one format check per draw
//	         fewer; an effect that switches format mid-frame draws with the
//	         last one), fog
//	         off (every fogged fragment loses its blend and its distance term
//	         on a GPU with no room for either; distant scenery loses its haze),
//	         and RetroArch's vsync off (no wait for the panel between frames;
//	         the picture may tear). The half-clock trade was dropped: it breaks
//	         timing-sensitive games (Luigi's Mansion stalls at the Nintendo
//	         logo, boot sequences that count emulated CPU cycles never
//	         advance). A game with cycles to spare can still set it, and VI
//	         Skip, by hand in Dolphin's own menu.
//
// "Dolphin's own" writes nothing but the first start's shader settings
// (dolphin_video.go). Automatic is Fastest on every model — Juka, 2026-12-01:
// "we want it to run at maximum speed" — and a game whose effects matter can
// be switched to Fast or "Dolphin's own" in Settings. The audio resampler is
// the Emulation page's, whose Automatic picks the fast one for GameCube, Wii
// and PS2 (ratuning.go).
//
// Fast and Fastest put Dolphin's CPU on a thread of its own beside its GPU's —
// "dual core", the name Dolphin gives running on two of the chip's cores, and
// the one setting every level forces: a four-core chip is all this emulator
// gets, so both cores it can use are worth more than any picture trade. A
// build from before the dual-core fix is the exception:
// dolphinPrepareLibraryLaunch replaces such a core before it starts, but a core
// that could not be fetched (offline, the buildbot down, a full card) still
// plays, and dual core in it is the freeze libretro/dolphin#462 fixed about ten
// seconds into a game, so that one build runs the emulated CPU on one thread
// (dolphinSpeedSingleCore) — one thread that runs beats two that lock the
// handheld up. On a card RetroArch has not written an options file on yet the
// core's own file is made for that launch to hold it
// (dolphinSpeedNewOptionsFile): a fresh install is exactly where such a core
// used to freeze.
//
// A choice someone made wins, as with N64 graphics (n64light.go): an option is
// written while the file holds nothing for it, a value Dolphin ships with, or
// the value written here — except dual core, background shaders, duplicate
// frames and deferred EFB copies, which Fast sets whatever the file holds.
// "Dolphin's own" leaves all of them to the player and to Dolphin, dual core
// included (Dolphin's own default is on), so the level that promises to change
// nothing really changes nothing; an old build under it can freeze, and the log
// says which build it is instead of quietly taking a core away. A game's own
// options file
// (RetroArch's "Save Game Options") is not touched at all. An older core build
// spelled some values differently (the CPU clock as "100%", the resolution as
// "x1 (640 x 528)"); the spelling of the value in the file is followed. A
// value a build does not offer is dropped by RetroArch, which then uses the
// core's default.

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	// dolphinSpeedSetting stores the choice.
	dolphinSpeedSetting = "gamecubeSpeed"
	dolphinSpeedAuto    = "auto"
	dolphinSpeedFastest = "fastest"
	dolphinSpeedFast    = "fast"
	dolphinSpeedOwn     = "own"
)

// dolphinSpeedModes is the Settings row's order.
var dolphinSpeedModes = []string{dolphinSpeedAuto, dolphinSpeedFastest, dolphinSpeedFast, dolphinSpeedOwn}

// dolphinSpeedFrom reads the setting: Automatic when unset or unknown.
func dolphinSpeedFrom(c *Config) string {
	if c != nil {
		if v, ok := customString(c.Variables.Custom, dolphinSpeedSetting); ok {
			v = strings.ToLower(strings.TrimSpace(v))
			if slices.Contains(dolphinSpeedModes, v) {
				return v
			}
		}
	}
	return dolphinSpeedAuto
}

// dolphinSpeedAutoLevel is what Automatic means here: Fastest everywhere, so
// the handheld gets the most frames it can; a game that needs accuracy can be
// switched to Fast or "Dolphin's own" in Settings.
func dolphinSpeedAutoLevel() string {
	return dolphinSpeedFastest
}

// dolphinSpeedLevel is the level launches use: fastest, fast or own.
func dolphinSpeedLevel(c *Config) string {
	if mode := dolphinSpeedFrom(c); mode != dolphinSpeedAuto {
		return mode
	}
	return dolphinSpeedAutoLevel()
}

func dolphinSpeedLabel(level string) string {
	switch level {
	case dolphinSpeedFastest:
		return "Fastest"
	case dolphinSpeedFast:
		return "Fast"
	case dolphinSpeedOwn:
		return "Dolphin's own"
	}
	return "Automatic"
}

// ── What a level writes ──────────────────────────────────────────────────

// dolphinSpeedOpt is one core option a level sets.
type dolphinSpeedOpt struct {
	Key   string
	Value string // the spelling of the builds since the 2025 rebase
	// Old is the value in an older build's spelling ("" when it is the same),
	// used when the file holds a value that is not a number.
	Old string
	// Defaults are the values nobody chose (Dolphin's, in either spelling);
	// any other value in the file is someone's and stays. Always sets the
	// value whatever the file holds.
	Defaults []string
	Always   bool
}

// dolphinSpeedFastOpts are Fast's options (see the file comment).
var dolphinSpeedFastOpts = []dolphinSpeedOpt{
	{Key: "dolphin_main_cpu_thread", Value: "enabled", Always: true},
	// Ubershaders (1, 2) cost these GPUs more than the stutter they save
	// (dolphin_video.go), so every other mode counts as nobody's choice too.
	{Key: "dolphin_shader_compilation_mode", Value: "3", Old: "a-sync Skip Rendering", Always: true},
	{Key: "dolphin_efb_scale", Value: "1", Old: "x1 (640 x 528)", Defaults: []string{"0"}},
	{Key: "dolphin_skip_dupe_frames", Value: "enabled", Always: true},
	{Key: "dolphin_defer_efb_copies", Value: "enabled", Always: true},
	// EFB Scaled Copy off: Dolphin upscales every frame-buffer copy to the
	// internal resolution before a game can use it. At x1 native the copy is
	// already that size, so the scale is a fullscreen blit per copy that
	// changes no pixel — the one picture setting Fast can take for free.
	{Key: "dolphin_efb_scaled_copy", Value: "disabled", Defaults: []string{"enabled"}},
	// Texture cache at Dolphin's fastest level (128, "Fast" in builds before
	// the 2025 rebase), which is its default too. Written so a file left at
	// Middle comes back to the level that costs least; a player who chose Safe
	// over a glitching texture keeps it.
	{Key: "dolphin_texture_cache_accuracy", Value: "128", Old: "Fast", Defaults: []string{"512", "Middle"}},
	// Frame timing on the timer instead of a busy-wait on the core: Dolphin's
	// own default everywhere but Android, and a spin on one of four slow cores
	// is what a handheld has least to spare.
	{Key: "dolphin_precision_frame_timing", Value: "disabled", Defaults: []string{"enabled"}},
}

// dolphinSpeedFastestOpts are what Fastest adds.
var dolphinSpeedFastestOpts = []dolphinSpeedOpt{
	{Key: "dolphin_efb_access_enable", Value: "disabled", Defaults: []string{"enabled"}},
	// VI Skip (VBI Skip): Dolphin skips vertical-blank interrupts when it
	// falls behind, so a slow game can skip frames instead of slowing its
	// audio. Dolphin's own warning: "can cause freezes and compatibility
	// issues". It is one of Dolphin's defaults off, so "Disabled" in the
	// core's own file reads as nobody's choice and is written over: a game
	// that freezes gets VI Skip off in its own options file (RetroArch's
	// Save Game Options), which a level never touches, and a crash hands it
	// back too (dolphin_crash.go).
	{Key: "dolphin_vi_skip", Value: "enabled", Defaults: []string{"disabled"}},
	// Decode textures on the GPU instead of the CPU: a clear win on these
	// PowerVR GPUs, and it does not change a game's picture.
	{Key: "dolphin_gpu_texture_decoding", Value: "enabled", Defaults: []string{"disabled"}},
	// Immediate XFB: present the console's picture as soon as it is finished
	// instead of copying it to RAM and presenting it a frame later. One copy
	// per frame fewer; a game that reads back its own output shows it a frame
	// later than it expects, which is a glitch and not a crash.
	{Key: "dolphin_immediate_xfb", Value: "enabled", Defaults: []string{"disabled"}},
	// Disable EFB to VRAM: keep the GPU's frame buffer copies in memory it
	// already has instead of copying them into emulated VRAM. One copy per
	// frame fewer and no texture-upload traffic on the PowerVR; the copy a
	// game makes to read itself back is gone — the same effects EFB Access
	// from CPU already took away above.
	{Key: "dolphin_efb_to_vram", Value: "enabled", Defaults: []string{"disabled"}},
	// Speed Up Disc Transfer: a game's disc reads are no longer held to the
	// drive's real speed, so loading screens stop waiting on the card and a
	// game streaming from its disc reads it as fast as the code asks. The
	// few games that time their own loads can misbehave; nothing on screen
	// changes.
	{Key: "dolphin_fast_disc_speed", Value: "enabled", Defaults: []string{"disabled"}},
	// Rush Frame Presentation: the finished frame goes to the presentation
	// thread at once instead of waiting for its slot, so a frame the GPU took
	// long over does not hold the next one back. The picture can tear or
	// jitter; it cannot crash a game.
	{Key: "dolphin_rush_presentation", Value: "enabled", Defaults: []string{"disabled"}},
	// Textures sampled nearest instead of filtered: the PowerVR filters every
	// texel fetch, so this is the single cheapest thing to take away from the
	// picture. A blurrier look is the price; the effects trades above already
	// change the picture more.
	{Key: "dolphin_force_texture_filtering_mode", Value: "1", Defaults: []string{"0"}},
	// EFB access invalidations deferred: Dolphin stops flushing the whole EFB
	// cache on every access the CPU makes of it, and settles them when it must.
	{Key: "dolphin_efb_access_defer_invalidation", Value: "enabled", Defaults: []string{"disabled"}},
	// Audio pushed asynchronously (2) instead of once per frame (1): the audio
	// thread no longer holds a frame up when it falls behind, which is what a
	// GameCube game on this chip spends its hiccups on. A crackle is possible
	// where the old mode simply ran slow.
	{Key: "dolphin_call_back_audio_method", Value: "2", Defaults: []string{"1"}},
	// Fog off: every fogged fragment loses its blend and its per-pixel
	// distance term, which a PowerVR GE8300 has no room for. Distant scenery
	// loses its haze; nothing else changes.
	{Key: "dolphin_disable_fog", Value: "enabled", Defaults: []string{"disabled"}},
	// EFB format changes not emulated: Dolphin watches the frame buffer's
	// format and re-checks its copies when a game switches it, which costs a
	// comparison on every draw and a copy whenever the guess was wrong. Off,
	// an effect that changes format mid-frame keeps drawing with the last one
	// it had (the documented cost of the hack); a game that boots wrong gets
	// it back in its own options file, which a level never touches.
	{Key: "dolphin_efb_emulate_format_changes", Value: "disabled", Defaults: []string{"enabled"}},
	// Half-clock (0.50) was removed from Fastest: it breaks timing-sensitive
	// games (Luigi's Mansion stalls at the Nintendo logo, boot sequences that
	// count emulated CPU cycles never advance). A game with cycles to spare can
	// still set it by hand in Dolphin's own menu; JukaHub no longer writes it.
}

// dolphinSpeedTable is a level's core options. Pure.
func dolphinSpeedTable(level string) []dolphinSpeedOpt {
	switch level {
	case dolphinSpeedFastest:
		return append(slices.Clone(dolphinSpeedFastOpts), dolphinSpeedFastestOpts...)
	case dolphinSpeedFast:
		return slices.Clone(dolphinSpeedFastOpts)
	}
	return nil
}

// dolphinSpeedSingleCore is table with Dolphin's CPU on one thread, whatever
// the options file holds. A build from before dolphinRaceFixed (dolphin_setup.go)
// freezes about ten seconds into a game with the dual-core option: the libretro
// core's aarch64 JIT raced its own CPU thread (libretro/dolphin#462). Such a
// build is exactly what plays when it could not be replaced, so its one safe
// setting is the one that keeps the handheld from locking up. Pure.
func dolphinSpeedSingleCore(table []dolphinSpeedOpt) []dolphinSpeedOpt {
	out := slices.Clone(table)
	for i := range out {
		if out[i].Key != "dolphin_main_cpu_thread" {
			continue
		}
		out[i].Value, out[i].Old = "disabled", ""
		out[i].Defaults = nil
		out[i].Always = true
		return out
	}
	// A level with no options of its own still gets this one: the freeze is
	// the build's, not a trade the player chose.
	return append(out, dolphinSpeedOpt{Key: "dolphin_main_cpu_thread", Value: "disabled", Always: true})
}

// dolphinSpeedNewOptionsFile is the core's own options file, made for a launch
// that has none: <menu config dir>/<core>/<core>.opt, the file RetroArch reads
// for the core's options. It is only made where RetroArch already keeps that
// folder, and an empty file is what RetroArch would have written on its first
// run. "" when there is nowhere to put it: a config whose folder RetroArch has
// not made yet (nothing RetroArch would read).
func dolphinSpeedNewOptionsFile(cfgPath, core string) (string, error) {
	folders := raTuneCoreFolders[core]
	if len(folders) == 0 {
		return "", nil
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(raTuneMenuConfigDir(string(raw), cfgPath), folders[0])
	if !dirExists(dir) {
		return "", nil
	}
	path := filepath.Join(dir, folders[0]+".opt")
	if regularFile(path) {
		return path, nil
	}
	if err := AtomicWrite(path, nil, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// dolphinSpeedStaleCore reports whether the Dolphin this launch runs is a build
// from before its dual-core fix (dolphinCoreStale, dolphin_setup.go). Main
// thread, at a launch: two stats and the record.
func dolphinSpeedStaleCore(launcher string) bool {
	core := launcher
	if !dolphinIsCore(core) {
		core = dolphinFindCore()
	}
	return core != "" && dolphinCoreStale(core)
}

// dolphinSpeedConfigValues are a level's RetroArch settings. Pure.
func dolphinSpeedConfigValues(level string) []raScopeValue {
	if level != dolphinSpeedFast && level != dolphinSpeedFastest {
		return nil
	}
	values := []raScopeValue{
		{Key: "run_ahead_enabled", Value: "false"},
		{Key: "preemptive_frames_enable", Value: "false"},
		{Key: "rewind_enable", Value: "false"},
	}
	if level == dolphinSpeedFastest {
		values = append(values, raScopeValue{Key: "video_vsync", Value: "false"})
	}
	return values
}

// dolphinSpeedNumeric reports a value written as a number ("3", "1.00").
func dolphinSpeedNumeric(v string) bool {
	_, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	return err == nil
}

// dolphinSpeedValues are the values an options file takes from table: every
// option it has no value for, holds at one of Dolphin's defaults or at the
// value already, and every Always option. kept names the options left at
// someone's own value, for the log. Pure.
func dolphinSpeedValues(opt string, table []dolphinSpeedOpt) (values []raScopeValue, kept []string) {
	for _, o := range table {
		cur, had := raConfigGet(opt, o.Key)
		value := o.Value
		if had && o.Old != "" && strings.TrimSpace(cur) != "" && !dolphinSpeedNumeric(cur) {
			value = o.Old
		}
		if had && !o.Always && !raValueEqual(cur, value) && !dolphinSpeedIsDefault(cur, o.Defaults) {
			// The file holds a value of its own for this launch: a player's
			// choice (VI Skip off for a game that froze, a resolution they
			// picked) stays and the level writes nothing for it. The level
			// writes when the file holds nothing for the key, the value it
			// writes itself, or one of Dolphin's own defaults (Defaults) — a
			// default is nobody's choice, and RetroArch writes them into the
			// options file the first time the core runs.
			kept = append(kept, o.Key+" = "+strings.TrimSpace(cur))
			continue
		}
		values = append(values, raScopeValue{Key: o.Key, Value: value})
	}
	return values, kept
}

// dolphinSpeedIsDefault reports a value that is empty or one of the core's
// own (either spelling).
func dolphinSpeedIsDefault(v string, defaults []string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return true
	}
	for _, d := range defaults {
		if strings.EqualFold(v, strings.TrimSpace(d)) {
			return true
		}
	}
	return false
}

// dolphinSpeedGameFile reports an options file of one game or one folder's
// games (config/dolphin-emu/<name>.opt other than the core's own): a choice
// made for those games, which a level leaves alone.
func dolphinSpeedGameFile(opt string) bool {
	return strings.EqualFold(filepath.Base(filepath.Dir(opt)), dolphinCoreConfigName) &&
		!strings.EqualFold(filepath.Base(opt), dolphinCoreConfigName+".opt")
}

// ── Launch ───────────────────────────────────────────────────────────────

// dolphinSpeedPrepare is the launch hook (gamelaunch_hooks.go): a start in
// Dolphin on the handheld gets its level's settings for this launch. It never
// blocks or fails a launch: what cannot be set is logged and the game starts
// with Dolphin's own. Main thread.
func dolphinSpeedPrepare(launcher string, game libraryGame) {
	defer func() {
		if r := recover(); r != nil {
			logWarn("emulation", "GameCube speed: preparing the launch failed: %v", r)
		}
	}()
	if appConfig == nil || dolphinSoC() == "" || !retroArchLauncher(launcher) || nextuiIsPakLauncher(launcher) {
		return
	}
	if !dolphinLauncherPlays(launcher, game.System) {
		return
	}
	level := dolphinSpeedLevel(appConfig)
	// A core from before the dual-core fix gets one thread whatever its own
	// options file says, and on a card RetroArch has not written one on yet
	// the branch below makes the file for it: it is the setting that froze
	// these handhelds ten seconds into a game, and the player is looking at
	// the game, not at why the core is old. "Dolphin's own" is the level that
	// changes nothing, dual core included, so it is left exactly as it is —
	// the warning below is all JukaHub says about that build there.
	stale := dolphinSpeedStaleCore(launcher)
	if level == dolphinSpeedOwn {
		if stale {
			logWarn("emulation", "GameCube speed: Dolphin's own settings, in a core older than its dual-core fix; it can freeze about ten seconds into a game (update it in Emulators → Dolphin)")
		}
		return
	}
	targets := raScopeTargets(raLaunchCandidates(launcher, raTuneCandidates()))
	// On TrimUI handhelds, show FPS + framecount + memory stats so the player
	// can see how fast the game is running (especially on Trimui Smart Pro).
	// This scopes the "stats" preset's display switches for this launch only;
	// the player's own OSD preset goes back when RetroArch exits.
	if IsTrimuiDevice() {
		osdValues := osdPresetScopeValues("stats")
		for _, path := range targets {
			if _, err := raScopeApply(path, osdValues); err != nil {
				logWarn("emulation", "GameCube speed: cannot show FPS stats in %s: %v", path, err)
			}
		}
	}
	// On TrimUI handhelds with no Vulkan driver (Smart Pro, Brick, Brick Pro,
	// Hammer: PowerVR GE8300), Dolphin's Automatic tries Vulkan first and falls
	// back to OpenGL ES when it fails — a failed start, a "could not draw" card
	// and a retry. Pre-seed Dolphin's own override (config/dolphin-emu/
	// dolphin-emu.cfg) to OpenGL ES where it does not already name a driver, so
	// the first start uses the driver that works here. A driver the player set
	// themselves (or a RetroArch that has Vulkan) is left alone.
	if IsTrimuiDevice() && dolphinVulkanPresent() {
		// This chip has Vulkan: leave the driver to Dolphin's own choice.
	} else if IsTrimuiDevice() {
		if _, override := dolphinOverridePaths(launcher); override != "" {
			if raw, err := os.ReadFile(override); err == nil {
				if cur, has := raConfigGet(string(raw), "video_driver"); !has || strings.TrimSpace(cur) == "" {
					if err := dolphinOverrideWrite(override, string(raw), dolphinVideoGL); err != nil {
						logWarn("emulation", "GameCube speed: cannot pre-seed the video driver in %s: %v", override, err)
					} else {
						logInfo("emulation", "GameCube speed: video driver pre-seeded to OpenGL ES for this TrimUI (%s)", override)
					}
				}
			} else if !os.IsNotExist(err) {
				logWarn("emulation", "GameCube speed: cannot read %s: %v", override, err)
			}
		}
	}
	if len(targets) == 0 {
		return
	}
	// The options this launch writes: every level's table, dual core on top.
	table := dolphinSpeedTable(level)
	if stale {
		table = dolphinSpeedSingleCore(table)
		logWarn("emulation", "GameCube speed: this Dolphin is older than its dual-core fix; its CPU runs on one thread so the game does not freeze")
	}
	var set []string
	// RetroArch's own settings, in each config of its install and, for a key
	// it sets itself, in Dolphin's override, which RetroArch reads last.
	cfgValues := dolphinSpeedConfigValues(level)
	for _, path := range targets {
		if _, err := raScopeApply(path, cfgValues); err != nil {
			logWarn("emulation", "GameCube speed: cannot set RetroArch's settings in %s: %v", path, err)
		}
	}
	if _, override := dolphinOverridePaths(launcher); override != "" {
		if raw, err := os.ReadFile(override); err == nil {
			var held []raScopeValue
			for _, v := range cfgValues {
				if _, has := raConfigGet(string(raw), v.Key); has {
					held = append(held, v)
				}
			}
			if len(held) > 0 {
				if _, err := raScopeApply(override, held); err != nil {
					logWarn("emulation", "GameCube speed: cannot set RetroArch's settings in %s: %v", override, err)
				}
			}
		}
	}
	for _, v := range cfgValues {
		set = append(set, v.Key+" = "+v.Value)
	}
	// Dolphin's options.
	core := gameCoreFromLauncher(launcher, game.System)
	opt := raTuneCoreOptionFile(targets[0], core, game.Path)
	switch {
	case opt == "":
		// The card RetroArch has written no options file on yet (the first
		// game after install). A level's table has nowhere to go unless the
		// core's own file is made for this launch: raScopeApply takes the
		// values out again when RetroArch exits (racfgscope.go), leaving the
		// empty file RetroArch would have written itself. Without it the
		// first game of a card runs with Dolphin's own options — VI Skip,
		// the GPU trades and the disc speed hack all off — which is exactly
		// what Automatic is meant to avoid.
		path, err := dolphinSpeedNewOptionsFile(targets[0], core)
		switch {
		case err != nil:
			logWarn("emulation", "GameCube speed: cannot make %s's options file: %v", core, err)
		case path == "":
			logInfo("emulation", "GameCube speed: %s has no options file yet and none can be made; Dolphin's own options this launch", core)
		default:
			values, _ := dolphinSpeedValues("", table)
			if _, err := raScopeApply(path, values); err != nil {
				logWarn("emulation", "GameCube speed: cannot set Dolphin's options in %s: %v", path, err)
				break
			}
			for _, v := range values {
				set = append(set, v.Key+" = "+v.Value)
			}
		}
	case dolphinSpeedGameFile(opt):
		// Its own options are the player's, and they stay — except the one
		// thread a build from before its dual-core fix needs, for this launch
		// only: raScopeApply puts the file back when RetroArch exits, and a
		// game that crashed into a file of its own (dolphin_crash.go) reads
		// it on every start from then on.
		if stale {
			if _, err := raScopeApply(opt, []raScopeValue{{Key: "dolphin_main_cpu_thread", Value: "disabled"}}); err != nil {
				logWarn("emulation", "GameCube speed: cannot give this launch one thread in %s: %v", opt, err)
			} else {
				set = append(set, "dolphin_main_cpu_thread = disabled")
			}
		}
		logInfo("emulation", "GameCube speed: %s has options of its own (%s); they stay", game.Title, filepath.Base(opt))
	default:
		raw, err := os.ReadFile(opt)
		if err != nil {
			logWarn("emulation", "GameCube speed: cannot read %s: %v", opt, err)
			break
		}
		values, kept := dolphinSpeedValues(string(raw), table)
		if len(kept) > 0 {
			logInfo("emulation", "GameCube speed: kept your own %s", strings.Join(kept, ", "))
		}
		if len(values) == 0 {
			break
		}
		if _, err := raScopeApply(opt, values); err != nil {
			logWarn("emulation", "GameCube speed: cannot set Dolphin's options in %s: %v", opt, err)
			break
		}
		for _, v := range values {
			set = append(set, v.Key+" = "+v.Value)
		}
	}
	Log().Info("GameCube speed for this launch", "game", game.Title, "level", dolphinSpeedLabel(level), "settings", strings.Join(set, ", "))
}

// ── Settings → Games & emulators ─────────────────────────────────────────

// dolphinSpeedSettingsRow is "GameCube speed", under "GameCube & Wii", on the
// handheld while GameCube and Wii play there (Automatic or On).
func dolphinSpeedSettingsRow() setRow {
	return setRow{
		ID: dolphinSpeedSetting, Label: "GameCube speed", Kind: setKindChoice,
		Visible: func(c *Config) bool {
			switch dolphinModeFrom(c) {
			case dolphinModeOn:
				return dolphinSoC() != ""
			case dolphinModeAuto:
				return dolphinSoC() != ""
			}
			return false
		},
		Detail: dolphinSpeedDetail,
		Options: func(*Config) []setOption {
			auto := "Automatic · " + dolphinSpeedLabel(dolphinSpeedAutoLevel())
			notes := map[string]string{
				dolphinSpeedAuto:    "Fastest here: the most frames this handheld can give a game",
				dolphinSpeedFastest: "Fast, plus: Dolphin skips the CPU's reads of the picture (some effects vanish), VI Skip is on (frames may be skipped to keep audio moving), textures are decoded on the GPU and sampled nearest, disc reads run at full speed, pictures are presented the moment they are drawn and EFB copies stay off VRAM, EFB format changes are not emulated (an effect that switches format mid-frame shows the last one), fog is off (distant scenery loses its haze), and vsync is off (the picture may tear)",
				dolphinSpeedFast:    "Dual core, shaders in the background, native resolution, no duplicate frames, no EFB copy upscale at native resolution, no run-ahead or rewind: every game still looks as it should",
				dolphinSpeedOwn:     "Only what you set in RetroArch's Core Options",
			}
			out := make([]setOption, 0, len(dolphinSpeedModes))
			for _, m := range dolphinSpeedModes {
				label := dolphinSpeedLabel(m)
				if m == dolphinSpeedAuto {
					label = auto
				}
				out = append(out, setOption{Value: m, Label: label, Note: notes[m]})
			}
			return out
		},
		Current: func(c *Config) int { return slices.Index(dolphinSpeedModes, dolphinSpeedFrom(c)) },
		Choose: func(c *Config, value string) {
			if !slices.Contains(dolphinSpeedModes, value) {
				value = dolphinSpeedAuto
			}
			setStoreString(c, dolphinSpeedSetting, value)
			setToast("GameCube speed: " + dolphinSpeedLabel(dolphinSpeedLevel(c)) + " · from the next game")
		},
	}
}

// dolphinSpeedDetail is the row's second line. Cheap: drawn every frame.
func dolphinSpeedDetail(c *Config) string {
	switch dolphinSpeedLevel(c) {
	case dolphinSpeedFastest:
		return "Fastest · speed before effects; options you saved for a game in RetroArch stay"
	case dolphinSpeedFast:
		return "Fast · speed settings that change no game's picture"
	}
	return "Dolphin's own settings · JukaHub changes none"
}

func init() {
	if len(raTuneCoreFolders[dolphinCoreName]) == 0 {
		raTuneCoreFolders[dolphinCoreName] = []string{dolphinCoreConfigName}
	}
	gameLaunchRegisterPrepare(dolphinSpeedPrepare)
}
