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
//	         Sunshine's goop, a lens flare, a targeting reticle), textures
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
//	         the picture may tear). VI Skip is deliberately NOT part of any
//	         level (2026-12-06, below), and neither is the half-clock trade: it breaks
//         timing-sensitive games (Luigi's Mansion stalls at the Nintendo
//         logo, boot sequences that count emulated CPU cycles never
//         advance). A game with cycles to spare can still set it, and VI
//         Skip, by hand in Dolphin's own menu.
//	Extreme  Fastest, and the last CPU lever the core's table has that still
//	         lets a game boot: the emulated GameCube CPU at 80% of its clock
//	         (a fifth fewer PowerPC cycles to interpret on four A53 cores,
//	         which is where a GameCube game's time goes), the core's own
//	         on-screen messages off, and RetroArch no longer pacing itself on
//	         the audio clock (the game's own timing is Dolphin's). 80% rather
//	         than the 50% the levels used to take: half-clock stalls boot
//	         sequences that count cycles (Luigi's Mansion at the Nintendo
//	         logo), and a game stuck at a logo is worse than a slow one. The
//	         clock stays the player's row, and a rate chosen there wins over
//	         this level for that launch.
//
// ── Why no level turns VI Skip on ───────────────────────────────────────
//
// Juka, 2026-12-06: "we get stuck at the intro screen". Every level up to that
// point turned Dolphin's VI Skip on (dolphin_vi_skip), Dolphin's own frame
// skipping, and its option text is "Skip VI updates to improve performance".
// The core only skips when it is behind — CoreTiming.cpp at the commit
// testdata/coreoptions.json pins (libretro/dolphin ef51acdf):
//
//	UpdateVISkip(): vi_fallback = min(m_max_variance, m_max_fallback);
//	                m_throttle_disable_vi_int = target_time < current_time - vi_fallback / 2;
//	GetVISkip():    m_throttle_disable_vi_int && bVISkip && !WantsDeterminism()
//
// with m_max_fallback from MAIN_MAX_FALLBACK (100 ms) and m_max_variance from
// MAIN_TIMING_VARIANCE (40 ms), so the threshold is 20 ms of lag. A GameCube
// game on this chip runs at about 1.9 FPS — a 535 ms frame — which is more than
// twenty times that threshold on every single frame: VI Skip is on for the
// whole session, and what it drops is the video interface's per-frame work and
// its interrupt (VideoInterface.cpp's VI update, the retrace a game's video
// player and many boot sequences wait on). A game that waits for that update
// stops where it is: the intro screen. Dolphin's own warning on the setting is
// that it "can cause freezes and compatibility issues", and Dolphin's code
// has no fallback for a game that never gets its VI. So no shipped level
// writes it, and GameCube frame skipping's Automatic (the player's row, below)
// leaves it at Dolphin's own off. The lever is still there for a game that
// needs frames and does not wait on VI: Settings → Games & GameCube frame
// skipping → On. The CPU trade that actually matters (the emulated clock in
// Extreme) stays, because it changes how much work a frame takes rather than
// removing a frame the game can be waiting on.
//
// The core runs its JIT, and every level that changes anything says so. The
// core's own option table has three CPU cores and licenses one: "0"
// Interpreter (slowest), "4" JITARM64 (Recommended), "5" Cached Interpreter
// (slower) (Options.cpp's option_defs at the commit testdata/coreoptions.json
// pins), and under #if defined(_M_ARM_64) its default is "4". A game at 1.9
// FPS through either interpreter has no frames to tune, and a card whose
// options file was written by an older build, a 32-bit core or a hand edit can
// pin one. So Fast writes dolphin_cpu_core = "4" over whatever the file holds:
// it changes no pixel and no timing, and it is the difference between
// emulating the GameCube and interpreting it. On the A133P this is still the
// honest ceiling: with the JIT, both cores, the clock at 80% and every picture
// trade above, four A53s at 2 GHz remain an order of magnitude below what
// Dolphin's JIT needs for a full-speed GameCube — which is why Automatic is
// Extreme here at all, and why the Emulators page calls the chip's GameCube
// support "runs poorly" rather than playable.
//
// "Dolphin's own" writes nothing but the first start's shader settings
// (dolphin_video.go). Automatic is Extreme on the A133P — Juka, 2026-12-06:
// "for gamecube core is way too slow....we need to do advanced hacks that can
// run on Trimui Smart pro device...running at 1.87 fps" — and Fastest on the
// A523, whose extra cores buy the full clock; a game whose effects matter can
// be switched to Fastest, Fast or "Dolphin's own" in Settings. The audio resampler is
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
	dolphinSpeedExtreme = "extreme"
	dolphinSpeedFastest = "fastest"
	dolphinSpeedFast    = "fast"
	dolphinSpeedOwn     = "own"
)

// dolphinSpeedModes is the Settings row's order.
var dolphinSpeedModes = []string{dolphinSpeedAuto, dolphinSpeedExtreme, dolphinSpeedFastest, dolphinSpeedFast, dolphinSpeedOwn}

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

// dolphinSpeedAutoLevel is what Automatic means here: Extreme on the A133P
// (Smart Pro, Brick, Brick Pro, Hammer), whose four A53 cores cannot play a
// GameCube game at any setting, so there is no accuracy left to protect; every
// other chip Fastest, where the extra cores pay for the full clock. Pure.
func dolphinSpeedAutoLevel(soc string) string {
	if soc == socA133P {
		return dolphinSpeedExtreme
	}
	return dolphinSpeedFastest
}

// dolphinSpeedLevel is the level launches use: extreme, fastest, fast or own.
func dolphinSpeedLevel(c *Config) string {
	if mode := dolphinSpeedFrom(c); mode != dolphinSpeedAuto {
		return mode
	}
	return dolphinSpeedAutoLevel(dolphinSoC())
}

func dolphinSpeedLabel(level string) string {
	switch level {
	case dolphinSpeedExtreme:
		return "Extreme"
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
	// The JIT, whatever the file holds. Dolphin's table offers "0"
	// Interpreter, "4" JITARM64 and "5" Cached Interpreter, and on aarch64
	// ships "4" as its default (CPU_CORE_DEFAULT under #if defined(_M_ARM_64),
	// labelled "JITARM64 (Recommended)"). The other two are interpreters, and
	// a game this chip runs at 1.9 FPS through one of them is not a game whose
	// frames can be tuned. Nothing else changes: same pixels, same timing.
	{Key: "dolphin_cpu_core", Value: "4", Always: true},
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
	// EFB Access from CPU: Dolphin's own default is already off ("Allow CPU
	// EFB access. Required for some games but slow"). The level writes that
	// fast value; an "enabled" in the file is a player's choice for a game
	// that reads the screen and stays. It used to be listed as a default,
	// which turned that choice off although the trade was already the core's.
	{Key: "dolphin_efb_access_enable", Value: "disabled", Defaults: []string{"disabled"}},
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
	// Disable Mipmapping is not here: the libretro core declares it only under
	// #ifdef __APPLE__ ("workaround for macOS drivers"), so this Linux build
	// has no such option and a write for it is a line no core reads.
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
	// Dolphin's own default is already off, so an "enabled" in the file is a
	// player's choice (format-change emulation for an effect that needs it)
	// and stays; listing "enabled" as a default used to turn that off.
	{Key: "dolphin_efb_emulate_format_changes", Value: "disabled", Defaults: []string{"disabled"}},
	// Half-clock (0.50) was removed from Fastest: it breaks timing-sensitive
	// games (Luigi's Mansion stalls at the Nintendo logo, boot sequences that
	// count emulated CPU cycles never advance). A game with cycles to spare can
	// still set it by hand in Dolphin's own menu; JukaHub no longer writes it.
}

// dolphinSpeedExtremeOpts are what Extreme adds to Fastest: the last CPU
// lever of the core's own table that still lets a game boot.
var dolphinSpeedExtremeOpts = []dolphinSpeedOpt{
	// The emulated GameCube CPU at 80% of its clock (Dolphin's own
	// dolphin_cpu_clock_rate, 1.00 by default): the game's PowerPC instructions
	// are what the four A53 cores spend their time on, so a fifth fewer of
	// them is the largest gain any option here gives that does not stop a game
	// at its logo. 50% (the trade the levels used to take) is not written: it
	// stalls boot sequences that count emulated cycles (Luigi's Mansion at the
	// Nintendo logo), and a game that never gets past its logo is not a faster
	// game. The CPU clock row still writes a rate the player chose, which
	// replaces this one for that launch (dolphinClockOpt).
	{Key: "dolphin_cpu_clock_rate", Value: "0.80", Defaults: []string{"1.00", "100%"}},
	// The core's own on-screen messages off: no layout and no text drawn over
	// the game by the core itself. JukaHub's FPS counter is RetroArch's own OSD
	// and stays.
	{Key: "dolphin_osd_enabled", Value: "disabled", Defaults: []string{"enabled"}},
}

// dolphinSpeedTable is a level's core options. Pure.
func dolphinSpeedTable(level string) []dolphinSpeedOpt {
	switch level {
	case dolphinSpeedExtreme:
		out := append(slices.Clone(dolphinSpeedFastOpts), dolphinSpeedFastestOpts...)
		return append(out, dolphinSpeedExtremeOpts...)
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
// for the core's options. An empty file is what RetroArch would have written on
// its first run, and the folder is made with it (raTuneEnsureCoreOptionFile):
// the first game after install has no folder either, and that is exactly the
// launch this file exists for. "" when the config names no file it can know.
func dolphinSpeedNewOptionsFile(cfgPath, core string) (string, error) {
	path, _, err := raTuneEnsureCoreOptionFile(cfgPath, core, "")
	return path, err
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
	if level != dolphinSpeedFast && level != dolphinSpeedFastest && level != dolphinSpeedExtreme {
		return nil
	}
	values := []raScopeValue{
		{Key: "run_ahead_enabled", Value: "false"},
		{Key: "preemptive_frames_enable", Value: "false"},
		{Key: "rewind_enable", Value: "false"},
	}
	if level == dolphinSpeedFastest || level == dolphinSpeedExtreme {
		values = append(values, raScopeValue{Key: "video_vsync", Value: "false"})
	}
	if level == dolphinSpeedExtreme {
		// RetroArch no longer throttles the core to the audio clock: at 2 fps a
		// game is nowhere near the rate audio would hold it to, but a burst
		// (a menu, a logo) is no longer slowed to real time either. Dolphin
		// keeps the game's own timing (emulation speed is the core's), so this
		// changes pacing, not accuracy.
		values = append(values, raScopeValue{Key: "audio_sync", Value: "false"})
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
	// The CPU clock and the frame skipping are the player's own settings, not
	// a level's trade: they are written at every level, "Dolphin's own"
	// included, because choosing one is choosing an edit.
	clock := dolphinClockOpt(appConfig)
	frameskip := dolphinFrameskipOpt(appConfig)
	if level == dolphinSpeedOwn && clock == nil && frameskip == nil {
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
	// The options this launch writes: every level's table, the player's CPU
	// clock and frame skipping when they chose them (over the level's own VI
	// Skip), dual core on top.
	table := dolphinSpeedMerge(dolphinSpeedTable(level), clock, frameskip)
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
		// thread a build from before its dual-core fix needs, and the CPU
		// clock the player chose in Settings, for this launch only:
		// raScopeApply puts the file back when RetroArch exits, and a game
		// that crashed into a file of its own (dolphin_crash.go) reads it on
		// every start from then on.
		for _, own := range []*dolphinSpeedOpt{clock, frameskip} {
			if own == nil {
				continue
			}
			if _, err := raScopeApply(opt, []raScopeValue{{Key: own.Key, Value: own.Value}}); err != nil {
				logWarn("emulation", "GameCube speed: cannot set %s in %s: %v", own.Key, opt, err)
			} else {
				set = append(set, own.Key+" = "+own.Value)
			}
		}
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
			auto := "Automatic · " + dolphinSpeedLabel(dolphinSpeedAutoLevel(dolphinSoC()))
			notes := map[string]string{
				dolphinSpeedAuto:    "Extreme on the Smart Pro, Brick and Brick Pro (Fastest on the Smart Pro S): the most frames this chip can give a game",
				dolphinSpeedExtreme: "Fastest, plus the last CPU trade that still lets a game boot: the emulated GameCube CPU at 80% of its clock (a fifth fewer emulated cycles), frames handed over as early as Dolphin can time them, and the core's own on-screen messages off. A game that counts its CPU cycles can misbehave; the CPU clock row still overrides it",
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
	case dolphinSpeedExtreme:
		return "Extreme · Fastest plus the emulated CPU at 80% of its clock (the most speed this chip can give); a cycle-counting game can misbehave"
	case dolphinSpeedFastest:
		return "Fastest · speed before effects; options you saved for a game in RetroArch stay"
	case dolphinSpeedFast:
		return "Fast · speed settings that change no game's picture"
	}
	return "Dolphin's own settings · JukaHub changes none"
}

// ── The CPU clock ────────────────────────────────────────────────────────
//
// Dolphin's own CPU Clock Rate (dolphin_cpu_clock_rate in Options.cpp:
// 0.05–3.00, 1.00 the default) is the largest speed lever its option table has
// that the levels do not take, and for a reason: underclocking the emulated
// GameCube CPU breaks games that count its cycles (Luigi's Mansion stalls at
// the Nintendo logo), which is why Fastest stopped writing the half clock. It
// stays a real win on an A133P for the games that do not count cycles, so it is
// a row of its own, at 100% unless the player picks otherwise, written for each
// launch and put back when RetroArch exits.
const (
	dolphinClockKey   = "gamecubeCpuClock"
	dolphinClockStock = "1.00"
)

// dolphinClockRates is the row's order: Dolphin's own clock, then two of the
// underclocks that table offers. They have to be stops of the core's own enum
// (dolphin_cpu_clock_rate: 0.05, 0.10, 0.20, 0.30, 0.40, 0.50, 0.60, 0.70,
// 0.80, 0.90, 1.00, 1.50, 2.00, 2.50, 3.00) — a decimal the core does not
// list, such as 0.75, is a value RetroArch stores and Dolphin never applies,
// which is what coreoptions_test.go caught. 0.80 is the smallest step below
// the stock clock; 0.50 is the one the levels used to take.
var dolphinClockRates = []string{dolphinClockStock, "0.80", "0.50"}

// dolphinClockFrom reads the setting: Dolphin's own clock when unset or
// unknown.
func dolphinClockFrom(c *Config) string {
	if c != nil {
		if v, ok := customString(c.Variables.Custom, dolphinClockKey); ok {
			v = strings.TrimSpace(v)
			if slices.Contains(dolphinClockRates, v) {
				return v
			}
		}
	}
	return dolphinClockStock
}

// dolphinClockLabel is a stored rate as the row shows it: the core stores
// multipliers, the row speaks percentages.
func dolphinClockLabel(rate string) string {
	switch rate {
	case "0.80":
		return "80%"
	case "0.50":
		return "50%"
	}
	return "100%"
}

// dolphinClockOpt is the option a launch writes, nil at Dolphin's own clock.
// Always: the player chose it here, so it wins over a value the file holds.
func dolphinClockOpt(c *Config) *dolphinSpeedOpt {
	rate := dolphinClockFrom(c)
	if rate == dolphinClockStock {
		return nil
	}
	old := "" // a build before the 2025 rebase spelled the half clock "50%"
	if rate == "0.50" {
		old = "50%"
	}
	return &dolphinSpeedOpt{Key: "dolphin_cpu_clock_rate", Value: rate, Old: old, Always: true}
}

// ── Frame skipping ───────────────────────────────────────────────────────
//
// Dolphin's own frame skipping is VI Skip (dolphin_vi_skip in Options.cpp,
// "Skip VI updates to improve performance", default disabled): when the
// emulator cannot keep up, it stops running the vertical-blank interrupt, and
// the core decides per frame (CoreTiming.cpp's GetVISkip; the file comment at
// the top says why nothing ships with it on). No level writes it, so this row
// is the only writer: Automatic is Dolphin's own off, and On is the opt-in for
// a game that needs frames more than it needs its VI (Dolphin's own warning is
// that it "can cause freezes and compatibility issues"). The row writes it for
// one launch, and the file goes back when RetroArch exits.
const (
	dolphinFrameskipKey  = "gamecubeFrameskip"
	dolphinFrameskipAuto = "auto"
	dolphinFrameskipOn   = "on"
	dolphinFrameskipOff  = "off"
)

// dolphinFrameskipModes is the row's order.
var dolphinFrameskipModes = []string{dolphinFrameskipAuto, dolphinFrameskipOn, dolphinFrameskipOff}

// dolphinFrameskipFrom reads the setting: Automatic when unset or unknown.
func dolphinFrameskipFrom(c *Config) string {
	if c != nil {
		if v, ok := customString(c.Variables.Custom, dolphinFrameskipKey); ok {
			v = strings.ToLower(strings.TrimSpace(v))
			if slices.Contains(dolphinFrameskipModes, v) {
				return v
			}
		}
	}
	return dolphinFrameskipAuto
}

// dolphinFrameskipOpt is the option a launch writes, nil under Automatic (the
// level's own answer). Always: the player chose it here.
func dolphinFrameskipOpt(c *Config) *dolphinSpeedOpt {
	switch dolphinFrameskipFrom(c) {
	case dolphinFrameskipOn:
		return &dolphinSpeedOpt{Key: "dolphin_vi_skip", Value: "enabled", Always: true}
	case dolphinFrameskipOff:
		return &dolphinSpeedOpt{Key: "dolphin_vi_skip", Value: "disabled", Always: true}
	}
	return nil
}

// dolphinSpeedMerge adds the player's own options to a level's table. An
// option for a key the table already carries replaces it, so the file is
// written once per key and a chosen Off really is off under Fastest.
func dolphinSpeedMerge(table []dolphinSpeedOpt, extras ...*dolphinSpeedOpt) []dolphinSpeedOpt {
	out := slices.Clone(table)
	for _, extra := range extras {
		if extra == nil {
			continue
		}
		placed := false
		for i := range out {
			if out[i].Key == extra.Key {
				out[i] = *extra
				placed = true
				break
			}
		}
		if !placed {
			out = append(out, *extra)
		}
	}
	return out
}

// dolphinFrameskipSettingsRow is "GameCube frame skipping", beside GameCube
// speed: Dolphin's own VI Skip as a choice of its own.
func dolphinFrameskipSettingsRow() setRow {
	return setRow{
		ID: dolphinFrameskipKey, Label: "GameCube frame skipping", Kind: setKindChoice,
		Visible: func(c *Config) bool {
			switch dolphinModeFrom(c) {
			case dolphinModeOn, dolphinModeAuto:
				return dolphinSoC() != ""
			}
			return false
		},
		Detail: func(c *Config) string {
			switch dolphinFrameskipFrom(c) {
			case dolphinFrameskipOn:
				return "On · Dolphin skips VI updates when it falls behind: frames are dropped instead of the game slowing down, and a boot sequence can freeze"
			case dolphinFrameskipOff:
				return "Off · every VI update is drawn; Dolphin's own value, and no shipped speed level changes it"
			}
			return "Automatic · Dolphin's own VI Skip (off): a level never removes a VI update, so no game is stuck on one"
		},
		Options: func(*Config) []setOption {
			return []setOption{
				{Value: dolphinFrameskipAuto, Label: "Automatic", Note: "Dolphin's own VI Skip: off, for every speed level. Skipping is what stops a game at its intro on this chip, so nothing here turns it on for you"},
				{Value: dolphinFrameskipOn, Label: "On", Note: "Dolphin skips VI updates when the handheld falls behind, so a slow scene drops frames instead of slowing the game's audio; Dolphin warns it can freeze or glitch some games, and a boot sequence that waits on VI will stop"},
				{Value: dolphinFrameskipOff, Label: "Off", Note: "Every VI update is drawn, even when the game falls behind: Dolphin's own value, and the setting for a game that froze with skipping on"},
			}
		},
		Current: func(c *Config) int { return slices.Index(dolphinFrameskipModes, dolphinFrameskipFrom(c)) },
		Choose: func(c *Config, value string) {
			if !slices.Contains(dolphinFrameskipModes, value) {
				value = dolphinFrameskipAuto
			}
			setStoreString(c, dolphinFrameskipKey, value)
			setToast("GameCube frame skipping: " + setOnOff(value == dolphinFrameskipOn) + " · from the next game")
		},
	}
}

// dolphinClockSettingsRow is "GameCube & Wii CPU clock", beside GameCube
// speed: the one trade the speed levels leave alone.
func dolphinClockSettingsRow() setRow {
	return setRow{
		ID: dolphinClockKey, Label: "GameCube & Wii CPU clock", Kind: setKindChoice,
		Visible: func(c *Config) bool {
			switch dolphinModeFrom(c) {
			case dolphinModeOn, dolphinModeAuto:
				return dolphinSoC() != ""
			}
			return false
		},
		Detail: func(c *Config) string {
			if rate := dolphinClockFrom(c); rate != dolphinClockStock {
				return dolphinClockLabel(rate) + " × the GameCube's clock · faster, and a game that counts CPU cycles can stall"
			}
			return "100% · Dolphin's own clock · lower rates run the emulated CPU below it for frames"
		},
		Options: func(*Config) []setOption {
			return []setOption{
				{Value: dolphinClockStock, Label: "100%", Note: "Dolphin's own clock: nothing changes, and no game is affected"},
				{Value: "0.80", Label: "80%", Note: "A fifth fewer emulated CPU cycles: a real gain in CPU-bound scenes; a game that counts cycles can stall"},
				{Value: "0.50", Label: "50%", Note: "Half the emulated CPU cycles: the biggest gain, and the games that count cycles stall at once (Luigi's Mansion stops at the logo)"},
			}
		},
		Current: func(c *Config) int { return slices.Index(dolphinClockRates, dolphinClockFrom(c)) },
		Choose: func(c *Config, value string) {
			if !slices.Contains(dolphinClockRates, value) {
				value = dolphinClockStock
			}
			setStoreString(c, dolphinClockKey, value)
			setToast("GameCube & Wii CPU clock: " + dolphinClockLabel(value) + " · from the next game")
		},
	}
}

func init() {
	if len(raTuneCoreFolders[dolphinCoreName]) == 0 {
		raTuneCoreFolders[dolphinCoreName] = []string{dolphinCoreConfigName}
	}
	gameLaunchRegisterPrepare(dolphinSpeedPrepare)
}
