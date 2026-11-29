package main

// dolphin_crash_test.go pins the GameCube crash fallback: the three trades
// Dolphin's own documentation warns can crash a game go back to Dolphin's
// values for the game that crashed, the rest of the level stays, and a
// RetroArch with one options file for every game is told instead of silently
// changed.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func dolphinCrashValuesMap(t *testing.T, table []dolphinSpeedOpt) map[string]string {
	t.Helper()
	values, _ := dolphinSpeedValues("", table)
	out := make(map[string]string, len(values))
	for _, v := range values {
		out[v.Key] = v.Value
	}
	return out
}

func TestDolphinCrashTableRestoresAccuracyAndKeepsTheSpeed(t *testing.T) {
	got := dolphinCrashValuesMap(t, dolphinCrashTable(dolphinSpeedFastest))
	want := map[string]string{
		// The three trades back at Dolphin's own values.
		"dolphin_efb_access_enable": "enabled",
		"dolphin_defer_efb_copies":  "disabled",
		"dolphin_cpu_clock_rate":    "1.00",
		// The settings that cost no game its picture stay, dual core first:
		// a game's own file never pins one thread.
		"dolphin_main_cpu_thread":         "enabled",
		"dolphin_shader_compilation_mode": "3",
		"dolphin_skip_dupe_frames":        "enabled",
		"dolphin_efb_scale":               "1",
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("%s = %q, want %q (table %v)", key, got[key], value, got)
		}
	}
}

func TestDolphinCrashTableLeavesAFastLevelFast(t *testing.T) {
	// Fast never wrote the EFB read skip or the CPU clock, so the table gains
	// them at Dolphin's values and nothing else changes.
	got := dolphinCrashValuesMap(t, dolphinCrashTable(dolphinSpeedFast))
	for _, key := range []string{"dolphin_efb_access_enable", "dolphin_defer_efb_copies", "dolphin_cpu_clock_rate"} {
		if _, ok := got[key]; !ok {
			t.Errorf("%s was not written for a Fast game that crashed", key)
		}
	}
	if got["dolphin_cpu_clock_rate"] != "1.00" {
		t.Errorf("the CPU clock was %q, want Dolphin's own 1.00", got["dolphin_cpu_clock_rate"])
	}
}

func TestDolphinCrashHeldReadsTheFile(t *testing.T) {
	held := "dolphin_efb_access_enable = \"enabled\"\n" +
		"dolphin_defer_efb_copies = \"disabled\"\n" +
		"dolphin_cpu_clock_rate = \"1.00\"\n"
	if !dolphinCrashHeld(held) {
		t.Fatal("the restored accuracy was not recognised")
	}
	if !dolphinCrashHeld(strings.Replace(held, `"1.00"`, `"100%"`, 1)) {
		t.Fatal("an older build's 100% clock spelling was not recognised")
	}
	if dolphinCrashHeld(strings.Replace(held, `"enabled"`, `"disabled"`, 1)) {
		t.Fatal("a file without the EFB read still counted as restored")
	}
	if dolphinCrashHeld("") {
		t.Fatal("an empty file counted as restored")
	}
}

func TestDolphinCrashGameFileIsTheGamesOwn(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "retroarch.cfg")
	if err := os.WriteFile(cfg, []byte("global_core_options = \"false\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rom := filepath.Join(dir, "ROMS", "GameCube", "Zelda - The Wind Waker.iso")
	path, err := dolphinCrashGameFile(cfg, rom)
	if err != nil {
		t.Fatalf("a per-core RetroArch was refused: %v", err)
	}
	want := filepath.Join(dir, "config", "dolphin-emu", "Zelda - The Wind Waker.opt")
	if path != want {
		t.Fatalf("options file = %q, want %q", path, want)
	}

	// One file for every game: per-game files are not read, so the crash
	// fallback must not pretend to have fixed this game.
	for _, text := range []string{"global_core_options = \"true\"\n", "video_vsync = \"false\"\n"} {
		if err := os.WriteFile(cfg, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := dolphinCrashGameFile(cfg, rom); !errors.Is(err, errDolphinGlobalOptions) {
			t.Fatalf("config %q: err = %v, want errDolphinGlobalOptions", strings.TrimSpace(text), err)
		}
	}
}

func TestDolphinCrashWriteIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dolphin-emu", "game.opt")
	table := dolphinCrashTable(dolphinSpeedFastest)
	already, err := dolphinCrashWrite(path, table)
	if err != nil || already {
		t.Fatalf("first write: already=%v err=%v", already, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !dolphinCrashHeld(string(raw)) {
		t.Fatalf("the written file does not hold the restored accuracy:\n%s", raw)
	}
	already, err = dolphinCrashWrite(path, table)
	if err != nil || !already {
		t.Fatalf("second write: already=%v err=%v, want already=true", already, err)
	}
}
