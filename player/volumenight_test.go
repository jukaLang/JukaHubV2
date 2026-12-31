package main

import (
	"testing"
	"time"
)

func testNightConfig(cap, start, end int) *Config {
	c := &Config{}
	c.Variables.Custom = map[string]interface{}{
		volumeNightCapKey:   cap,
		volumeNightStartKey: start,
		volumeNightEndKey:   end,
	}
	return c
}

func TestVolumeNightWindow(t *testing.T) {
	c := testNightConfig(30, 22, 7) // default overnight window
	for _, h := range []int{22, 23, 0, 3, 6} {
		if !volumeNightActive(c, h) {
			t.Errorf("hour %d: inactive, want active in 22→7", h)
		}
		if got := volumeNightLimit(c, h); got != 30 {
			t.Errorf("hour %d: limit = %d, want 30", h, got)
		}
	}
	for _, h := range []int{7, 12, 18, 21} {
		if volumeNightActive(c, h) {
			t.Errorf("hour %d: active, want inactive in 22→7", h)
		}
		if got := volumeNightLimit(c, h); got != 100 {
			t.Errorf("hour %d: limit = %d, want 100", h, got)
		}
	}

	// A same-day window.
	day := testNightConfig(40, 13, 15)
	if !volumeNightActive(day, 13) || !volumeNightActive(day, 14) || volumeNightActive(day, 15) || volumeNightActive(day, 12) {
		t.Fatal("13→15 window is wrong")
	}
}

func TestVolumeNightCapOffAndEmptyWindow(t *testing.T) {
	off := testNightConfig(0, 22, 7)
	if volumeNightActive(off, 23) || volumeNightLimit(off, 23) != 100 {
		t.Fatal("cap 0 must mean off")
	}
	if volumeNightCapPercent(off) != 0 {
		t.Fatalf("cap percent = %d, want 0", volumeNightCapPercent(off))
	}

	// start == end turns the window off.
	empty := testNightConfig(30, 5, 5)
	if volumeNightActive(empty, 5) || volumeNightLimit(empty, 5) != 100 {
		t.Fatal("start == end must turn the window off")
	}

	// Out-of-range stored hours fall back to the defaults (22, 7).
	bad := testNightConfig(25, 99, -3)
	s, e := volumeNightWindow(bad)
	if s != 22 || e != 7 {
		t.Fatalf("bad window = %d→%d, want 22→7", s, e)
	}
	// A cap above 100 is clamped.
	if got := volumeNightCapPercent(testNightConfig(250, 22, 7)); got != 100 {
		t.Fatalf("cap 250 clamped to %d, want 100", got)
	}
}

func TestVolumeNightApply(t *testing.T) {
	old := volumeNightNow
	defer func() { volumeNightNow = old }()

	c := testNightConfig(30, 22, 7)
	volumeNightNow = func() time.Time { return time.Date(2026, 12, 25, 23, 30, 0, 0, time.Local) }
	if got := volumeNightApply(c, 80); got != 30 {
		t.Fatalf("night apply 80 = %d, want 30", got)
	}
	if got := volumeNightApply(c, 20); got != 20 {
		t.Fatalf("night apply 20 = %d, want 20", got)
	}
	if got := volumeNightApply(c, 0); got != 0 {
		t.Fatalf("night apply 0 = %d, want 0", got)
	}

	volumeNightNow = func() time.Time { return time.Date(2026, 12, 25, 12, 0, 0, 0, time.Local) }
	if got := volumeNightApply(c, 80); got != 80 {
		t.Fatalf("day apply 80 = %d, want 80", got)
	}

	// The Settings row's stops: Off, then 10% steps up to 80%.
	opts := volumeNightCapOptions()
	if len(opts) != 9 || opts[0].Label != "Off" || opts[len(opts)-1].Value != "80" {
		t.Fatalf("night cap stops = %v", opts)
	}
}

func TestVolumeNightDetail(t *testing.T) {
	if got := volumeNightCapDetail(testNightConfig(30, 22, 7)); got != "Caps the volume at 30% from 22:00 to 07:00" {
		t.Fatalf("detail = %q", got)
	}
	if got := volumeNightCapDetail(testNightConfig(0, 22, 7)); got == "" || got == "Caps the volume at 0% from 22:00 to 07:00" {
		t.Fatalf("off detail = %q", got)
	}
}
