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

// Fastest trades accuracy for frames: VI Skip (Dolphin's own frame-skipping
// hack), GPU texture decoding, Immediate XFB and no EFB-to-VRAM copies are
// what it adds on top of Fast, and a value someone set in the options file
// (one that is not one of Dolphin's own) still wins.
func TestDolphinSpeedFastestTakesEveryTrade(t *testing.T) {
	fastest := dolphinSpeedTable(dolphinSpeedFastest)
	values := mustDolphinSpeedValues(t, "", fastest)
	if got := dolphinSpeedOptValue(values, "dolphin_vi_skip"); got != "enabled" {
		t.Errorf("Fastest wrote VI Skip = %q, want enabled", got)
	}
	if got := dolphinSpeedOptValue(values, "dolphin_gpu_texture_decoding"); got != "enabled" {
		t.Errorf("Fastest wrote GPU texture decoding = %q, want enabled", got)
	}
	// RetroArch writes Dolphin's own defaults into the core's options file
	// the first time the core runs, so a key sitting at its default is
	// nobody's choice: the level turns it on anyway. That is what makes VI
	// Skip (and the rest) the default on a card that has already played a
	// game.
	for _, key := range []string{"dolphin_vi_skip", "dolphin_fast_disc_speed", "dolphin_rush_presentation"} {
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
	// Fast promises to change no game's picture, so it sets none of them.
	fast := mustDolphinSpeedValues(t, "", dolphinSpeedTable(dolphinSpeedFast))
	for _, key := range []string{"dolphin_vi_skip", "dolphin_gpu_texture_decoding", "dolphin_immediate_xfb", "dolphin_efb_to_vram", "dolphin_fast_disc_speed", "dolphin_rush_presentation", "dolphin_disable_fog", "dolphin_efb_emulate_format_changes"} {
		if got := dolphinSpeedOptValue(fast, key); got != "" {
			t.Errorf("Fast wrote %s = %q, want nothing", key, got)
		}
	}
}

// Fast takes the waits no game's picture depends on: the fullscreen upscale of
// every EFB copy at native resolution, a texture cache below Dolphin's fastest
// level, and frame timing spun on the core instead of slept on the timer.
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
