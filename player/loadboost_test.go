package main

import (
	"strings"
	"testing"
)

func TestFastLoadHeadForMemory(t *testing.T) {
	on := &Config{Variables: Variables{Custom: map[string]interface{}{fastLoadKey: true}}}
	off := &Config{Variables: Variables{Custom: map[string]interface{}{fastLoadKey: false}}}
	if got := fastLoadHeadForMemory(off, 2048); got != 0 {
		t.Errorf("head with setting off = %d, want 0", got)
	}
	if got := fastLoadHeadForMemory(on, fastLoadLargeMemoryMB-1); got != fastLoadDiscHead {
		t.Errorf("head with little free memory = %d, want %d", got, fastLoadDiscHead)
	}
	if got := fastLoadHeadForMemory(on, fastLoadLargeMemoryMB); got != fastLoadDiscHeadLarge {
		t.Errorf("head with plenty of free memory = %d, want %d", got, fastLoadDiscHeadLarge)
	}
	if fastLoadDiscHeadLarge != int64(128<<20) || fastLoadDiscHead != int64(48<<20) {
		t.Errorf("unexpected head sizes: base %d, large %d", fastLoadDiscHead, fastLoadDiscHeadLarge)
	}
	if gameWarmMaxBytes < fastLoadDiscHeadLarge+int64(64<<20) {
		t.Errorf("gameWarmMaxBytes %d leaves no room for a large head plus the emulator", gameWarmMaxBytes)
	}
}

func TestFastLoadDolphinOptsWrittenAtAnySpeedLevel(t *testing.T) {
	// The fast loading options are folded into a level's table, and a level
	// with no table (Dolphin's own speed level) gets them alone.
	own := fastLoadDolphinTable(nil)
	want := map[string]string{
		"dolphin_fast_disc_speed":                   "enabled",
		"dolphin_skip_gc_bios":                      "enabled",
		"dolphin_disc_based_games_boot_to_wii_menu": "disabled",
	}
	for _, o := range own {
		if v, ok := want[o.Key]; ok {
			if o.Value != v {
				t.Errorf("%s = %q, want %q", o.Key, o.Value, v)
			}
			delete(want, o.Key)
		}
	}
	if len(want) != 0 {
		t.Errorf("fast loading table is missing options: %v", want)
	}

	// A level's own row for the same key is replaced, not written twice.
	table := fastLoadDolphinTable([]dolphinSpeedOpt{{Key: "dolphin_fast_disc_speed", Value: "disabled"}})
	n := 0
	for _, o := range table {
		if o.Key == "dolphin_fast_disc_speed" {
			n++
			if o.Value != "enabled" {
				t.Errorf("folded fast_disc_speed = %q, want enabled", o.Value)
			}
		}
	}
	if n != 1 {
		t.Errorf("fast_disc_speed written %d times, want 1", n)
	}
}

func TestFastLoadReasonAndSettingsTextNameExtendedBehaviour(t *testing.T) {
	if got := fastLoadReason("GameCube"); !strings.Contains(got, "fast disc speed") {
		t.Errorf("GameCube load reason = %q", got)
	}
	if got := fastLoadReason("PlayStation 2"); !strings.Contains(got, "fast boot") {
		t.Errorf("PS2 load reason = %q", got)
	}
	if got := fastLoadReason("Xbox"); got != "" {
		t.Errorf("Xbox load reason = %q, want empty", got)
	}
	on := &Config{Variables: Variables{Custom: map[string]interface{}{fastLoadKey: true}}}
	row := fastLoadSettingsRow()
	if detail := row.Detail(on); !strings.Contains(detail, "128 MB") || !strings.Contains(detail, "own speed level") {
		t.Errorf("settings detail = %q, want the larger head and Dolphin's own level named", detail)
	}
}
