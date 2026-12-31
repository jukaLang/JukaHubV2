package main

// wakebattery_test.go — the low-battery wake summary: under 20% off the
// charger on a suspend wake only, once per wake, with the measured time left
// when there is one and a short fallback when there is not.

import (
	"strings"
	"testing"
	"time"
)

func TestWakeBatteryUnder(t *testing.T) {
	cases := []struct {
		percent int
		cableIn bool
		want    bool
	}{
		{19, false, true},
		{0, false, true},
		{20, false, false},
		{50, false, false},
		{19, true, false},
		{15, true, false},
		{-1, false, false},
		{-1, true, false},
	}
	for _, c := range cases {
		if got := wakeBatteryUnder(c.percent, c.cableIn); got != c.want {
			t.Errorf("wakeBatteryUnder(%d, %v) = %v, want %v", c.percent, c.cableIn, got, c.want)
		}
	}
}

func TestWakeBatteryWanted(t *testing.T) {
	suspend := wakeEvent{Slept: time.Hour, Suspend: true}
	frozen := wakeEvent{Slept: time.Minute, Suspend: false}
	if !wakeBatteryWanted(suspend, true, 15, false) {
		t.Fatal("a suspend wake at 15% off the charger must show the summary")
	}
	for _, c := range []struct {
		name    string
		ev      wakeEvent
		have    bool
		percent int
		cableIn bool
	}{
		{"no event", wakeEvent{}, false, 15, false},
		{"frozen process", frozen, true, 15, false},
		{"at 20%", suspend, true, 20, false},
		{"on the charger", suspend, true, 15, true},
		{"unknown level", suspend, true, -1, false},
	} {
		if wakeBatteryWanted(c.ev, c.have, c.percent, c.cableIn) {
			t.Errorf("%s: summary shown, want quiet", c.name)
		}
	}
}

func TestWakeBatteryMessage(t *testing.T) {
	measured := batteryEstimate{OK: true, Left: 40 * time.Minute}
	msg := wakeBatteryMessage(15, measured)
	if !strings.Contains(msg, "15%") || !strings.Contains(msg, "40 min left") {
		t.Fatalf("measured message = %q, want the level and the time left", msg)
	}
	if msg := wakeBatteryMessage(15, batteryEstimate{}); !strings.Contains(msg, "15%") || !strings.Contains(msg, "plug in soon") {
		t.Fatalf("fallback message = %q, want the level and the plug-in advice", msg)
	}
	if msg := wakeBatteryMessage(15, batteryEstimate{OK: true, Charging: true, Left: 30 * time.Minute}); strings.Contains(msg, "full") {
		t.Fatalf("charging estimate leaked into the summary: %q", msg)
	}
	if msg := wakeBatteryMessage(20, measured); msg != "" {
		t.Fatalf("message at 20%% = %q, want none", msg)
	}
	if msg := wakeBatteryMessage(-1, measured); msg != "" {
		t.Fatalf("message at unknown level = %q, want none", msg)
	}
}

func TestWakeBatteryStepOncePerWake(t *testing.T) {
	suspend := wakeEvent{Slept: time.Hour, Suspend: true}
	st := wakeBatteryState{}

	// The first tick records the count: a boot is not a wake.
	show, st := wakeBatteryStep(st, 0, suspend, true, 15, false)
	if show || !st.init || st.seen != 0 {
		t.Fatalf("first tick: show=%v state=%+v", show, st)
	}
	// Same count: quiet.
	if show, st = wakeBatteryStep(st, 0, suspend, true, 15, false); show {
		t.Fatal("summary repeated without a new wake")
	}
	// A new suspend wake under 20% shows once.
	if show, st = wakeBatteryStep(st, 1, suspend, true, 15, false); !show || st.seen != 1 {
		t.Fatalf("new wake: show=%v state=%+v", show, st)
	}
	// Its next ticking second stays quiet.
	if show, st = wakeBatteryStep(st, 1, suspend, true, 15, false); show {
		t.Fatal("summary repeated on the tick after the wake")
	}
	// A wake at 20% or on the charger moves the count and stays quiet.
	if show, st = wakeBatteryStep(st, 2, suspend, true, 20, false); show || st.seen != 2 {
		t.Fatalf("wake at 20%%: show=%v state=%+v", show, st)
	}
	if show, st = wakeBatteryStep(st, 3, suspend, true, 15, true); show || st.seen != 3 {
		t.Fatalf("wake on charger: show=%v state=%+v", show, st)
	}
	// A frozen process is not a suspend wake.
	if show, st = wakeBatteryStep(st, 4, wakeEvent{Slept: time.Second}, true, 15, false); show || st.seen != 4 {
		t.Fatalf("frozen-process wake: show=%v state=%+v", show, st)
	}
	// The next suspend wake below the line shows again.
	if show, st = wakeBatteryStep(st, 5, suspend, true, 8, false); !show {
		t.Fatal("later low-battery suspend wake did not show the summary")
	}
}
