package main

// dolphin_speed_test.go pins the one accuracy trade JukaHub takes back for a
// Dolphin build from before its aarch64 dual-core fix: the setting every level
// forces is also the one that froze these handhelds about ten seconds into a
// game (libretro/dolphin#462), and such a build is what plays when its update
// could not be fetched. Also that every level JukaHub writes runs Dolphin on
// both cores it can use (dual core), that "Dolphin's own" writes nothing, and
// that a card with no options file yet still gets the one thread an old build
// needs.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// dolphinSpeedOptValue is the value a table writes for key, "" when it writes
// none.
func dolphinSpeedOptValue(values []raScopeValue, key string) string {
	for _, v := range values {
		if v.Key == key {
			return v.Value
		}
	}
	return ""
}

// Every level that changes anything runs the JIT. Dolphin's option table's
// other two CPU cores are interpreters (Options.cpp at the pinned commit), and
// the core's own aarch64 default is "4" (CPU_CORE_DEFAULT under
// #if defined(_M_ARM_64)); a file left at "5" by an older build, a 32-bit core
// or a hand edit must not pin the cached interpreter on this chip.
func TestDolphinLevelsForceTheJIT(t *testing.T) {
	for _, level := range []string{dolphinSpeedFast, dolphinSpeedFastest, dolphinSpeedExtreme, dolphinSpeedAggressive} {
		table := dolphinSpeedTable(level)
		if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "", table), "dolphin_cpu_core"); got != "4" {
			t.Errorf("%s wrote the CPU core = %q, want 4 (JITARM64)", dolphinSpeedLabel(level), got)
		}
		if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_cpu_core = \"5\"\n", table), "dolphin_cpu_core"); got != "4" {
			t.Errorf("%s left a cached-interpreter file alone: %q", dolphinSpeedLabel(level), got)
		}
		if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_renderer = \"Software\"\n", table), "dolphin_renderer"); got != "Hardware" {
			t.Errorf("%s left the software renderer alone: %q", dolphinSpeedLabel(level), got)
		}
	}
	for _, o := range dolphinSpeedTable(dolphinSpeedOwn) {
		if o.Key == "dolphin_cpu_core" {
			t.Fatal("Dolphin's own writes the CPU core, but that level changes nothing")
		}
	}
}

func TestDolphinSpeedSingleCoreOverridesTheFile(t *testing.T) {
	table := dolphinSpeedSingleCore(dolphinSpeedTable(dolphinSpeedFast))
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "", table), "dolphin_main_cpu_thread"); got != "disabled" {
		t.Fatalf("a one-thread build wrote dual core = %q, want disabled", got)
	}
	// An options file from an earlier launch already says "enabled", and that
	// is exactly the value that freezes this build.
	values, kept := dolphinSpeedValues("dolphin_main_cpu_thread = \"enabled\"\n", table)
	if got := dolphinSpeedOptValue(values, "dolphin_main_cpu_thread"); got != "disabled" {
		t.Fatalf("the file's dual core survived the one-thread table: %q (kept %v)", got, kept)
	}
}

func TestDolphinSpeedRunsOnAllCores(t *testing.T) {
	// Dual core is Dolphin's name for running its CPU on a thread of its own
	// beside the GPU's — both cores a 4-core handheld can give it — and every
	// level JukaHub writes turns it on, whatever the file held.
	for _, level := range []string{dolphinSpeedFast, dolphinSpeedFastest} {
		table := dolphinSpeedTable(level)
		if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_main_cpu_thread = \"disabled\"\n", table), "dolphin_main_cpu_thread"); got != "enabled" {
			t.Errorf("%s wrote dual core = %q, want enabled", dolphinSpeedLabel(level), got)
		}
	}
	// "Dolphin's own" writes nothing at all: Dolphin's own default is dual
	// core, and the level promises to change nothing.
	if table := dolphinSpeedTable(dolphinSpeedOwn); len(table) != 0 {
		t.Fatalf("Dolphin's own writes %v, want nothing", table)
	}
}

func TestDolphinSpeedSingleCoreAloneIsOneThread(t *testing.T) {
	// A table with no dual-core entry of its own (a level that writes no
	// options) still gets the one thread: that is the freeze, not a trade.
	table := dolphinSpeedSingleCore(dolphinSpeedTable(dolphinSpeedOwn))
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "", table), "dolphin_main_cpu_thread"); got != "disabled" {
		t.Fatalf("a table with no dual-core entry wrote dual core = %q, want disabled", got)
	}
	// The core's file already says enabled — the value that freezes it.
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_main_cpu_thread = \"enabled\"\n", table), "dolphin_main_cpu_thread"); got != "disabled" {
		t.Fatalf("the file's dual core survived the one-thread table: %q", got)
	}
}

func TestDolphinSpeedMakesTheCoreOptionsFileWhenThereIsNone(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "retroarch.cfg")
	if err := os.WriteFile(cfg, []byte("global_core_options = \"false\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// No config/dolphin-emu folder yet — the first game after install. The
	// file is made with its folder, so that first game gets the level (and an
	// old build gets the one thread that keeps it from freezing).
	p, err := dolphinSpeedNewOptionsFile(cfg, dolphinCoreName)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "config", "dolphin-emu", "dolphin-emu.opt")
	if p != want {
		t.Fatalf("options file = %q, want %q", p, want)
	}
	if !regularFile(p) {
		t.Fatalf("%s was not made", p)
	}
	// The core's own file, not a game's: later launches give it the level.
	if dolphinSpeedGameFile(p) {
		t.Fatalf("%s reads as a game's own options", p)
	}
	// A second call finds the file instead of writing it again.
	if again, err := dolphinSpeedNewOptionsFile(cfg, dolphinCoreName); err != nil || again != p {
		t.Fatalf("second call = %q, %v; want the same file", again, err)
	}
}

func TestDolphinSpeedKeepsDualCoreOnAFixedBuild(t *testing.T) {
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "", dolphinSpeedTable(dolphinSpeedFast)), "dolphin_main_cpu_thread"); got != "enabled" {
		t.Fatalf("a fixed build got dual core = %q, want enabled", got)
	}
}

// Fastest trades accuracy for frames: GPU texture decoding, Immediate XFB and
// no EFB-to-VRAM copies are what it adds on top of Fast, and a value someone
// set in the options file (one that is not one of Dolphin's own) still wins.
// VI Skip is not a trade: Fast, Fastest and Extreme write it off, clearing the
// old levels' enabled value that stopped games at their intro.
func TestDolphinSpeedFastestTakesEveryTrade(t *testing.T) {
	fastest := dolphinSpeedTable(dolphinSpeedFastest)
	values := mustDolphinSpeedValues(t, "", fastest)
	if got := dolphinSpeedOptValue(values, "dolphin_vi_skip"); got != "disabled" {
		t.Errorf("Fastest wrote VI Skip = %q, want disabled", got)
	}
	// An old level's enabled value is one of the values this level clears, not
	// a player's choice: omitting the key would leave the intro freeze in the
	// core's options file.
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_vi_skip = \"enabled\"\n", fastest), "dolphin_vi_skip"); got != "disabled" {
		t.Errorf("an old enabled VI Skip survived Fastest: %q", got)
	}
	// The Hardware renderer is forced like the JIT: Dolphin's software
	// renderer on this chip never reaches a playable frame, and a stale
	// Software value would undo every GPU trade below.
	if got := dolphinSpeedOptValue(values, "dolphin_renderer"); got != "Hardware" {
		t.Errorf("Fastest wrote the renderer = %q, want Hardware", got)
	}
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_renderer = \"Software\"\n", fastest), "dolphin_renderer"); got != "Hardware" {
		t.Errorf("a stale software renderer survived Fastest: %q", got)
	}
	if got := dolphinSpeedOptValue(values, "dolphin_gpu_texture_decoding"); got != "enabled" {
		t.Errorf("Fastest wrote GPU texture decoding = %q, want enabled", got)
	}
	// RetroArch writes Dolphin's own defaults into the core's options file
	// the first time the core runs, so a key sitting at its default is
	// nobody's choice: the level turns it on anyway. That is what makes VI
	// Skip (and the rest) the default on a card that has already played a
	// game.
	for _, key := range []string{"dolphin_fast_disc_speed", "dolphin_rush_presentation", "dolphin_immediate_xfb"} {
		if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, key+" = \"disabled\"\n", fastest), key); got != "enabled" {
			t.Errorf("a file at Dolphin's own default lost %s: %q", key, got)
		}
	}
	// A value that is neither Dolphin's nor the level's is the player's and
	// is left alone, for this launch and for the file.
	kept, names := dolphinSpeedValues("dolphin_efb_scale = \"2\"\n", fastest)
	if got := dolphinSpeedOptValue(kept, "dolphin_efb_scale"); got != "" {
		t.Errorf("Fastest overrode the player's resolution with %q (kept %v)", got, names)
	}
	if len(names) != 1 {
		t.Errorf("the player's resolution was not reported as kept: %v", names)
	}
	// The two copies a frame no longer makes (XFB presented at once, EFB
	// kept out of VRAM), and the two waits it no longer takes: on the drive
	// for a disc read, and on the presentation thread's slot for a frame.
	for key, want := range map[string]string{
		"dolphin_immediate_xfb":        "enabled",
		"dolphin_efb_to_vram":          "enabled",
		"dolphin_gpu_texture_decoding": "enabled",
		"dolphin_fast_disc_speed":      "enabled",
		"dolphin_rush_presentation":    "enabled",
	} {
		if got := dolphinSpeedOptValue(values, key); got != want {
			t.Errorf("Fastest wrote %s = %q, want %q", key, got, want)
		}
	}
	// Fog is the picture Fast does not take, and so are the frame buffer's
	// format changes.
	if got := dolphinSpeedOptValue(values, "dolphin_disable_fog"); got != "enabled" {
		t.Errorf("Fastest wrote fog = %q, want enabled", got)
	}
	if got := dolphinSpeedOptValue(values, "dolphin_efb_emulate_format_changes"); got != "disabled" {
		t.Errorf("Fastest wrote EFB format changes = %q, want disabled", got)
	}
	// Dolphin's own default is off, so an "enabled" in the file is a player's
	// choice (a game whose effect needs format-change emulation) and stays:
	// the level writes nothing for it and reports it as kept.
	playerChoice, keptNames := dolphinSpeedValues("dolphin_efb_emulate_format_changes = \"enabled\"\n", fastest)
	if got := dolphinSpeedOptValue(playerChoice, "dolphin_efb_emulate_format_changes"); got != "" {
		t.Errorf("Fastest wrote a player's format-change setting as %q", got)
	}
	if len(keptNames) != 1 {
		t.Errorf("the player's format-change setting was not reported as kept: %v", keptNames)
	}
	// Fast promises to change no game's picture, so it sets none of those
	// trades. VI Skip off is not a picture change and is written by every
	// level as the safety switch above.
	fast := mustDolphinSpeedValues(t, "", dolphinSpeedTable(dolphinSpeedFast))
	if got := dolphinSpeedOptValue(fast, "dolphin_vi_skip"); got != "disabled" {
		t.Errorf("Fast wrote VI Skip = %q, want disabled", got)
	}
	for _, key := range []string{"dolphin_gpu_texture_decoding", "dolphin_immediate_xfb", "dolphin_efb_to_vram", "dolphin_fast_disc_speed", "dolphin_rush_presentation", "dolphin_disable_fog", "dolphin_efb_emulate_format_changes"} {
		if got := dolphinSpeedOptValue(fast, key); got != "" {
			t.Errorf("Fast wrote %s = %q, want nothing", key, got)
		}
	}
}

// Fast takes the waits no game's picture depends on: the fullscreen upscale of
// every EFB copy at native resolution, a texture cache below Dolphin's fastest
// level, and frame timing spun on the core instead of slept on the timer.
// The JIT is only fast when its slow correctness modes are off. A card that
// never touched these already has Dolphin's own fast values, but a hand edit or
// an old compatibility experiment can leave one on; every shipped level and a
// game's own safety cleanup must put the fast value back.
func TestDolphinLevelsClearSlowJITModes(t *testing.T) {
	bad := map[string]string{
		"dolphin_main_accurate_cpu_cache": "enabled",
		"dolphin_fastmem":                 "disabled",
		"dolphin_main_mmu":                "enabled",
		"dolphin_dsp_jit":                 "disabled",
		"dolphin_wait_for_shaders":        "enabled",
	}
	want := map[string]string{
		"dolphin_main_accurate_cpu_cache": "disabled",
		"dolphin_fastmem":                 "enabled",
		"dolphin_main_mmu":                "disabled",
		"dolphin_dsp_jit":                 "enabled",
		"dolphin_wait_for_shaders":        "disabled",
	}
	for _, level := range []string{dolphinSpeedFast, dolphinSpeedFastest, dolphinSpeedExtreme, dolphinSpeedAggressive} {
		var text strings.Builder
		for key, value := range bad {
			text.WriteString(key + " = \"" + value + "\"\n")
		}
		values := mustDolphinSpeedValues(t, text.String(), dolphinSpeedTable(level))
		for key, value := range want {
			if got := dolphinSpeedOptValue(values, key); got != value {
				t.Errorf("%s left %s = %q, want the JIT's fast %q", dolphinSpeedLabel(level), key, got, value)
			}
		}
	}
	// The same settings reach a game's own options file through the safety
	// table, over whatever the file held.
	safety := mustDolphinSpeedValues(t, "dolphin_main_accurate_cpu_cache = \"enabled\"\n"+
		"dolphin_fastmem = \"disabled\"\n"+
		"dolphin_main_mmu = \"enabled\"\n"+
		"dolphin_dsp_jit = \"disabled\"\n"+
		"dolphin_wait_for_shaders = \"enabled\"\n", dolphinSpeedSafetyTable(dolphinSpeedFastest))
	for key, value := range want {
		if got := dolphinSpeedOptValue(safety, key); got != value {
			t.Errorf("the game-options safety table left %s = %q, want %q", key, got, value)
		}
	}
}

func TestDolphinSpeedFastTakesTheFreeWaits(t *testing.T) {
	fast := dolphinSpeedTable(dolphinSpeedFast)
	values := mustDolphinSpeedValues(t, "", fast)
	for key, want := range map[string]string{
		"dolphin_efb_scaled_copy":        "disabled",
		"dolphin_texture_cache_accuracy": "128",
		"dolphin_precision_frame_timing": "disabled",
	} {
		if got := dolphinSpeedOptValue(values, key); got != want {
			t.Errorf("Fast wrote %s = %q, want %q", key, got, want)
		}
	}
	// RetroArch writes Dolphin's own defaults into the file the first time the
	// core runs, so those are written over: a scaled copy (its default is on)
	// and a busy-wait frame timing (on for Android, and a spin here).
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_efb_scaled_copy = \"enabled\"\n", fast), "dolphin_efb_scaled_copy"); got != "disabled" {
		t.Errorf("a file at Dolphin's default lost the copy trade: %q", got)
	}
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_precision_frame_timing = \"enabled\"\n", fast), "dolphin_precision_frame_timing"); got != "disabled" {
		t.Errorf("a spinning frame timing survived Fast: %q", got)
	}
	// A texture cache left at Middle comes back to Fast, in the spelling the
	// file already uses ("Fast" before the 2025 rebase); one the player set to
	// Safe over a glitching texture stays.
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_texture_cache_accuracy = \"Middle\"\n", fast), "dolphin_texture_cache_accuracy"); got != "Fast" {
		t.Errorf("a Middle texture cache became %q, want Fast", got)
	}
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_texture_cache_accuracy = \"128\"\n", fast), "dolphin_texture_cache_accuracy"); got != "128" {
		t.Errorf("a cache already at Fast was written as %q, want 128", got)
	}
	// A file written by a build before the 2025 rebase keeps its own spelling.
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_texture_cache_accuracy = \"Fast\"\n", fast), "dolphin_texture_cache_accuracy"); got != "Fast" {
		t.Errorf("an older build's Fast cache became %q", got)
	}
	kept, names := dolphinSpeedValues("dolphin_texture_cache_accuracy = \"Safe\"\n", fast)
	if got := dolphinSpeedOptValue(kept, "dolphin_texture_cache_accuracy"); got != "" {
		t.Errorf("Fast overrode a Safe texture cache with %q (kept %v)", got, names)
	}
}

func mustDolphinSpeedValues(t *testing.T, opt string, table []dolphinSpeedOpt) []raScopeValue {
	t.Helper()
	values, _ := dolphinSpeedValues(opt, table)
	return values
}

// Extreme is the last CPU trade that still lets a game boot: Fastest's table
// with the emulated GameCube CPU at 80% of its clock, early presentation and
// the core's own OSD off. It is what Automatic is on the A133P (the chip that
// cannot play a GameCube game at any setting), and the player's own CPU clock
// row still wins over it for that launch.
func TestDolphinSpeedExtremeTakesTheLastCPUTrade(t *testing.T) {
	extreme := dolphinSpeedTable(dolphinSpeedExtreme)
	values := mustDolphinSpeedValues(t, "", extreme)
	if got := dolphinSpeedOptValue(values, "dolphin_cpu_clock_rate"); got != "0.80" {
		t.Errorf("Extreme wrote the CPU clock = %q, want 0.80", got)
	}
	if got := dolphinSpeedOptValue(values, "dolphin_osd_enabled"); got != "disabled" {
		t.Errorf("Extreme wrote the core OSD = %q, want disabled", got)
	}
	// Everything Fastest does is Extreme's too.
	for _, key := range []string{"dolphin_main_cpu_thread", "dolphin_efb_access_enable", "dolphin_fast_disc_speed"} {
		if got := dolphinSpeedOptValue(values, key); got == "" {
			t.Errorf("Extreme did not write %s", key)
		}
	}
	// The core writes its own default 1.00 into the options file the first
	// time it runs: that is nobody's choice and the level writes over it.
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_cpu_clock_rate = \"1.00\"\n", extreme), "dolphin_cpu_clock_rate"); got != "0.80" {
		t.Errorf("a file at Dolphin's own clock kept %q, want 0.80", got)
	}
	// 0.50 is the old levels' half clock. A file still holding it must not be
	// read as a player's choice: that value is the intro-screen stall this
	// level exists to avoid. A player who wants the half clock chooses it in
	// the CPU clock row, which is merged after the level and still wins.
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_cpu_clock_rate = \"0.50\"\n", extreme), "dolphin_cpu_clock_rate"); got != "0.80" {
		t.Errorf("an old half clock survived Extreme: %q, want 0.80", got)
	}
	merged := dolphinSpeedMerge(extreme, dolphinClockOpt(clockConfig(dolphinClockKey, "0.50")))
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "", merged), "dolphin_cpu_clock_rate"); got != "0.50" {
		t.Errorf("the player's half-clock row wrote %q, want 0.50", got)
	}
	// Fastest and Fast do not take the clock: only Extreme does. They still
	// clear the old levels' half clock when a file holds it, and write nothing
	// when it does not.
	for _, level := range []string{dolphinSpeedFastest, dolphinSpeedFast} {
		if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "", dolphinSpeedTable(level)), "dolphin_cpu_clock_rate"); got != "" {
			t.Errorf("%s wrote the CPU clock = %q, want nothing", dolphinSpeedLabel(level), got)
		}
		if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_cpu_clock_rate = \"0.50\"\n", dolphinSpeedTable(level)), "dolphin_cpu_clock_rate"); got != "1.00" {
			t.Errorf("%s kept the old half clock as %q, want 1.00", dolphinSpeedLabel(level), got)
		}
		if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_cpu_clock_rate = \"0.80\"\n", dolphinSpeedTable(level)), "dolphin_cpu_clock_rate"); got != "1.00" {
			t.Errorf("%s kept Extreme's clock as %q, want 1.00", dolphinSpeedLabel(level), got)
		}
		if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_cpu_clock_rate = \"80%\"\n", dolphinSpeedTable(level)), "dolphin_cpu_clock_rate"); got != "100%" {
			t.Errorf("%s kept the old 80%% spelling as %q, want 100%%", dolphinSpeedLabel(level), got)
		}
	}
}

// Automatic follows the chip: Extreme on the A133P, whose four A53 cores cannot
// play a GameCube game at any setting, and Fastest on the A523, where Dolphin's
// full clock is affordable.
func TestDolphinSpeedAutomaticFollowsTheChip(t *testing.T) {
	if got := dolphinSpeedAutoLevel(socA133P); got != dolphinSpeedAggressive {
		t.Errorf("Automatic on the A133P = %q, want aggressive", got)
	}
	for _, soc := range []string{socA523, ""} {
		if got := dolphinSpeedAutoLevel(soc); got != dolphinSpeedFastest {
			t.Errorf("Automatic on %q = %q, want fastest", soc, got)
		}
	}
}

// Extreme unpaces RetroArch's audio clock and leaves vsync off, and keeps the
// run-ahead/rewind settings off like every level; a crash hands the CPU clock
// back to Dolphin's own with the rest of the accuracy trades.
func TestDolphinSpeedExtremeRetroArchValues(t *testing.T) {
	values := dolphinSpeedConfigValues(dolphinSpeedExtreme)
	get := func(key string) string {
		for _, v := range values {
			if v.Key == key {
				return v.Value
			}
		}
		return ""
	}
	for key, want := range map[string]string{
		"run_ahead_enabled":        "false",
		"preemptive_frames_enable": "false",
		"rewind_enable":            "false",
		"video_vsync":              "false",
		"audio_sync":               "false",
	} {
		if got := get(key); got != want {
			t.Errorf("Extreme wrote %s = %q, want %q", key, got, want)
		}
	}
	// Fastest keeps the audio clock: only Extreme drops it.
	if got := mustDolphinSpeedConfigValue(dolphinSpeedFastest, "audio_sync"); got != "" {
		t.Errorf("Fastest wrote audio_sync = %q, want nothing", got)
	}
	crash := dolphinCrashValuesMap(t, dolphinCrashTable(dolphinSpeedExtreme))
	if got := crash["dolphin_cpu_clock_rate"]; got != "1.00" {
		t.Errorf("the crash fallback left the CPU clock at %q, want 1.00", got)
	}
}

// mustDolphinSpeedConfigValue is a level's RetroArch value for key, "" when it
// writes none.
func mustDolphinSpeedConfigValue(level, key string) string {
	for _, v := range dolphinSpeedConfigValues(level) {
		if v.Key == key {
			return v.Value
		}
	}
	return ""
}

// The freeze guard: no shipped GameCube speed level — Fast, Fastest or Extreme,
// and therefore Automatic on any chip — may enable Dolphin's VI Skip.
//
// CoreTiming.cpp at the commit testdata/coreoptions.json pins (libretro/dolphin
// ef51acdf): UpdateVISkip sets m_throttle_disable_vi_int when the target time is
// more than half of min(m_max_variance, m_max_fallback) (20 ms of a 40 ms
// variance) behind the current time, and GetVISkip returns that AND bVISkip. A
// game at 1.9 FPS has a 535 ms frame, so every frame is behind and VI Skip is on
// for the whole session, dropping the VI update a boot sequence can wait on.
// That is the intro-screen stop this profile must not ship; if someone puts the
// option back, this test fails.
func TestDolphinShippedLevelsNeverSkipVI(t *testing.T) {
	// Fast, Fastest and Extreme never ship VI Skip on: it can freeze a game at
	// its intro. Aggressive is the one level that does turn it on, by request.
	shipped := map[string][]dolphinSpeedOpt{
		"Fast":    dolphinSpeedTable(dolphinSpeedFast),
		"Fastest": dolphinSpeedTable(dolphinSpeedFastest),
		"Extreme": dolphinSpeedTable(dolphinSpeedExtreme),
	}
	// Automatic on the A523 resolves to Fastest, which is in the list above.
	level := dolphinSpeedAutoLevel(socA523)
	shipped["Automatic on "+socA523] = dolphinSpeedTable(level)
	for name, table := range shipped {
		if len(table) == 0 {
			t.Fatalf("%s writes no options; the table was not resolved", name)
		}
		for _, o := range table {
			if o.Key == "dolphin_vi_skip" && !strings.EqualFold(strings.TrimSpace(o.Value), "disabled") {
				t.Errorf("%s writes %s = %q: VI Skip drops a VI update the game can be waiting on, which is the intro-screen freeze", name, o.Key, o.Value)
			}
		}
	}
	// Aggressive turns VI Skip on, runs the CPU at 10%, removes Dolphin's throttle and forces the fast-path switches.
	agg := dolphinSpeedTable(dolphinSpeedAggressive)
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "", agg), "dolphin_vi_skip"); got != "enabled" {
		t.Errorf("Aggressive wrote VI Skip = %q, want enabled", got)
	}
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "", agg), "dolphin_cpu_clock_rate"); got != "0.10" {
		t.Errorf("Aggressive wrote the CPU clock = %q, want 0.10", got)
	}
	for key, want := range map[string]string{
		"dolphin_fast_depth_calculation": "enabled",
		"dolphin_disable_copy_filter":    "enabled",
		"dolphin_fast_texture_sampling":  "enabled",
		"dolphin_fastmem_arena":          "enabled",
		"dolphin_skip_gc_bios":           "enabled",
		"dolphin_force_progressive":      "enabled",
		"dolphin_pal60":                  "enabled",
		"dolphin_early_xfb_output":       "enabled",
		"dolphin_efb_to_texture":         "enabled",
		"dolphin_xfb_to_texture_enable":  "enabled",
		"dolphin_mipmap_detection":       "disabled",
		"dolphin_bbox_enabled":           "disabled",
		"dolphin_pixel_lighting":         "disabled",
		"dolphin_vertex_rounding":        "disabled",
		"dolphin_per_queries_enable":     "disabled",
	} {
		if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "", agg), key); got != want {
			t.Errorf("Aggressive wrote %s = %q, want %q", key, got, want)
		}
		bad := "enabled"
		if want == "enabled" {
			bad = "disabled"
		}
		if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, key+" = \""+bad+"\"\n", agg), key); got != want {
			t.Errorf("Aggressive let a stale %s = %s stay as %q, want %q", key, bad, got, want)
		}
	}
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "", agg), "dolphin_emulation_speed"); got != "0.0" {
		t.Errorf("Aggressive wrote the emulation speed = %q, want 0.0 (unlimited)", got)
	}
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_emulation_speed = \"1.0\"\n", agg), "dolphin_emulation_speed"); got != "0.0" {
		t.Errorf("Aggressive left a real-time throttle in place: %q", got)
	}
	if got := dolphinSpeedOptValue(mustDolphinSpeedValues(t, "dolphin_cpu_clock_rate = \"0.20\"\n", agg), "dolphin_cpu_clock_rate"); got != "0.10" {
		t.Errorf("Aggressive left the old 20%% clock as %q, want 0.10", got)
	}
	// Automatic on the A133P is now Aggressive, not Extreme.
	if got := dolphinSpeedAutoLevel(socA133P); got != dolphinSpeedAggressive {
		t.Errorf("Automatic on the A133P = %q, want aggressive", got)
	}
}

// The boot path itself: the production launch hook, on a card laid out the way
// RetroArch leaves it, with Automatic on the A133P. The options file the core
// reads must have the CPU trade and VI Skip written off.
func TestDolphinAutomaticOnA133PLeavesVISkipAloneAtLaunch(t *testing.T) {
	raScopeTestSetup(t)
	launcher, _, opt := clockTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{}
	game := libraryGame{Title: "A GameCube game", System: "GameCube", Path: filepath.Join(filepath.Dir(opt), "game.iso")}

	dolphinSpeedPrepare(launcher, game)

	applied := raScopeRead(t, opt)
	if !strings.Contains(applied, `dolphin_vi_skip = "enabled"`) {
		t.Fatalf("the automatic GameCube launch did not turn VI Skip on:\n%s", applied)
	}
	if !strings.Contains(applied, `dolphin_cpu_clock_rate = "0.10"`) {
		t.Fatalf("the automatic GameCube launch lost Aggressive's CPU trade:\n%s", applied)
	}
	if !strings.Contains(applied, `dolphin_main_cpu_thread = "enabled"`) {
		t.Fatalf("the automatic GameCube launch lost dual core:\n%s", applied)
	}
	// The old launch forced RetroArch's stats OSD over the player's preset on
	// every TrimUI. The overlay is drawn over every frame; the launch must
	// leave that choice to the OSD row now.
	for _, key := range []string{"fps_show", "framecount_show", "memory_show"} {
		if got, _ := raConfigGet(applied, key); got == "true" {
			t.Errorf("the GameCube launch forced %s on over the player's OSD preset", key)
		}
	}
	raScopeRestoreNow(t)
}

// The reported old card: a previous level left VI Skip on and the half clock
// at 50%, and a hand edit once left the software renderer behind. The next
// Automatic launch must replace all three, not treat them as the player's
// choices, or the intro freeze and the slow renderer survive the fix.
func TestDolphinSpeedClearsOldIntroSettingsAtLaunch(t *testing.T) {
	raScopeTestSetup(t)
	launcher, _, opt := clockTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{}
	raScopeWrite(t, opt, "dolphin_vi_skip = \"enabled\"\n"+
		"dolphin_cpu_clock_rate = \"0.50\"\n"+
		"dolphin_renderer = \"Software\"\n")
	game := libraryGame{Title: "A GameCube game", System: "GameCube", Path: filepath.Join(filepath.Dir(opt), "game.iso")}

	dolphinSpeedPrepare(launcher, game)

	applied := raScopeRead(t, opt)
	for key, want := range map[string]string{
		"dolphin_vi_skip":        "enabled",
		"dolphin_cpu_clock_rate": "0.10",
		"dolphin_renderer":       "Hardware",
	} {
		if got, _ := raConfigGet(applied, key); !raValueEqual(got, want) {
			t.Errorf("an old launch value survived: %s = %q, want %q\n%s", key, got, want, applied)
		}
	}
	raScopeRestoreNow(t)
}

// A game's own options file is the player's, but an old level's safety values
// in it are not: VI Skip, the Software renderer and the half clock are cleared
// there too, while the player's resolution stays.
func TestDolphinSpeedClearsOldSafetyValuesInAGameOptionsFile(t *testing.T) {
	raScopeTestSetup(t)
	launcher, _, opt := clockTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{dolphinSpeedSetting: dolphinSpeedFast}}}
	gameOpt := filepath.Join(filepath.Dir(opt), "game.opt")
	raScopeWrite(t, gameOpt, "dolphin_vi_skip = \"enabled\"\n"+
		"dolphin_renderer = \"Software\"\n"+
		"dolphin_cpu_clock_rate = \"0.80\"\n"+
		"dolphin_cpu_core = \"5\"\n"+
		"dolphin_main_cpu_thread = \"disabled\"\n"+
		"dolphin_main_accurate_cpu_cache = \"enabled\"\n"+
		"dolphin_fastmem = \"disabled\"\n"+
		"dolphin_main_mmu = \"enabled\"\n"+
		"dolphin_dsp_jit = \"disabled\"\n"+
		"dolphin_wait_for_shaders = \"enabled\"\n"+
		"dolphin_efb_scale = \"2\"\n")
	game := libraryGame{Title: "A GameCube game", System: "GameCube", Path: filepath.Join(filepath.Dir(opt), "game.iso")}

	dolphinSpeedPrepare(launcher, game)

	applied := raScopeRead(t, gameOpt)
	for key, want := range map[string]string{
		"dolphin_vi_skip":                 "disabled",
		"dolphin_renderer":                "Hardware",
		"dolphin_cpu_clock_rate":          "1.00",
		"dolphin_cpu_core":                "4",
		"dolphin_main_cpu_thread":         "enabled",
		"dolphin_main_accurate_cpu_cache": "disabled",
		"dolphin_fastmem":                 "enabled",
		"dolphin_main_mmu":                "disabled",
		"dolphin_dsp_jit":                 "enabled",
		"dolphin_wait_for_shaders":        "disabled",
		"dolphin_efb_scale":               "2",
	} {
		if got, _ := raConfigGet(applied, key); !raValueEqual(got, want) {
			t.Errorf("game options hold %s = %q, want %q\n%s", key, got, want, applied)
		}
	}
	raScopeRestoreNow(t)
}

// Extreme's own 0.80 is the level's current trade, so a game's options file
// keeps it; only Fast and Fastest clear it back to 1.00.
func TestDolphinSpeedExtremeGameOptionsKeepItsClock(t *testing.T) {
	raScopeTestSetup(t)
	launcher, _, opt := clockTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{dolphinSpeedSetting: dolphinSpeedExtreme}}}
	gameOpt := filepath.Join(filepath.Dir(opt), "game.opt")
	raScopeWrite(t, gameOpt, "dolphin_cpu_clock_rate = \"0.80\"\n")
	game := libraryGame{Title: "A GameCube game", System: "GameCube", Path: filepath.Join(filepath.Dir(opt), "game.iso")}

	dolphinSpeedPrepare(launcher, game)

	if got, _ := raConfigGet(raScopeRead(t, gameOpt), "dolphin_cpu_clock_rate"); !raValueEqual(got, "0.80") {
		t.Fatalf("Extreme cleared its own clock in a game's options file: got %q, want 0.80", got)
	}
	raScopeRestoreNow(t)
}

// Fast clears the clock trade a previous level left, but the player's own
// clock row is still written after it: choosing 0.80 under Fast is a choice,
// not a stale Extreme value.
func TestDolphinSpeedFastKeepsThePlayersClock(t *testing.T) {
	raScopeTestSetup(t)
	launcher, _, opt := clockTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{
		dolphinSpeedSetting: dolphinSpeedFast,
		dolphinClockKey:     "0.80",
	}}}
	game := libraryGame{Title: "A GameCube game", System: "GameCube", Path: filepath.Join(filepath.Dir(opt), "game.iso")}

	dolphinSpeedPrepare(launcher, game)

	if got, _ := raConfigGet(raScopeRead(t, opt), "dolphin_cpu_clock_rate"); got != "0.80" {
		t.Errorf("the player's 0.80 clock under Fast reached the core as %q, want 0.80", got)
	}
	raScopeRestoreNow(t)
}

// A player who turns frame skipping On still gets it: the guard above removes
// the level's default, not the row.
func TestDolphinFrameskipOnStillReachesTheCore(t *testing.T) {
	raScopeTestSetup(t)
	launcher, _, opt := clockTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{dolphinFrameskipKey: dolphinFrameskipOn}}}
	game := libraryGame{Title: "A GameCube game", System: "GameCube", Path: filepath.Join(filepath.Dir(opt), "game.iso")}

	dolphinSpeedPrepare(launcher, game)

	if applied := raScopeRead(t, opt); !strings.Contains(applied, `dolphin_vi_skip = "enabled"`) {
		t.Fatalf("the player's On choice did not reach the core:\n%s", applied)
	}
	raScopeRestoreNow(t)
}
