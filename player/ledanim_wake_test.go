package main

// ledanim_wake_test.go covers the wake after a sleep: the firmware's own LED
// service rewrites the rings on resume, so JukaHub must take them back instead
// of counting that write against the repaints it spent before the sleep.

import (
	"runtime"
	"testing"
	"time"
)

// ledWakeState is the part of the ring state these tests set and put back.
type ledWakeState struct {
	taken, hueSet, yielded, land bool
	repaints                     int
	why                          string
	baseline                     []string
	scaleBack                    int8
}

func readWakeState() ledWakeState {
	st := &ledAnimState
	st.Lock()
	defer st.Unlock()
	return ledWakeState{st.taken, st.hueSet, st.yielded, st.land, st.repaints, st.why, st.baseline, st.scaleBack}
}

func writeWakeState(s ledWakeState) {
	st := &ledAnimState
	st.Lock()
	defer st.Unlock()
	st.taken, st.hueSet, st.yielded, st.land = s.taken, s.hueSet, s.yielded, s.land
	st.repaints, st.why, st.baseline, st.scaleBack = s.repaints, s.why, s.baseline, s.scaleBack
	// A retake's keep-the-look flag never outlives a test: the next test's
	// take would put another test's saved look back.
	st.retakeKeep = false
	// Nor does a wake's watch window, which keeps the rings "busy".
	st.darkUntil = time.Time{}
}

// TestWakeRetakesTheRingsForJukaHub is the reported bug: after sleeping, the
// rings blink in the firmware's stock colour because the post-resume write
// used up the repaint allowance and the check yielded. A wake must forget the
// take (so the next frame paints the colour again) and clear the yield.
func TestWakeRetakesTheRingsForJukaHub(t *testing.T) {
	saved := readWakeState()
	defer writeWakeState(saved)

	writeWakeState(ledWakeState{
		taken: true, hueSet: true, yielded: true, land: true,
		repaints: ledAnimRepaintLimit + 1, why: "external enable",
		baseline: []string{"1", "4"}, scaleBack: 1,
	})

	ledAnimWakeRetake()

	got := readWakeState()
	if got.taken || got.hueSet {
		t.Fatalf("the rings were not forgotten: taken=%v hueSet=%v", got.taken, got.hueSet)
	}
	if got.yielded || got.repaints != 0 {
		t.Fatalf("the repaint allowance was kept: yielded=%v repaints=%d", got.yielded, got.repaints)
	}
	if got.land || got.why != "" || got.baseline != nil || got.scaleBack != 0 {
		t.Fatalf("the old take was kept: land=%v why=%q baseline=%v scaleBack=%d", got.land, got.why, got.baseline, got.scaleBack)
	}
}

// TestSleepMarkerTakesOnlyTheRingsBrightness: the marker a sleep leaves in the
// temp directory (ledsleep.go) is read back by a root process, launch.sh's
// --sleep-restore, so a line may only name a brightness node of the rings' own
// driver, with a value such a node holds.
func TestSleepMarkerTakesOnlyTheRingsBrightness(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the rings' driver is a Linux sysfs path")
	}
	for _, tc := range []struct {
		line string
		ok   bool
	}{
		{"/sys/class/led_anim/max_scale 40", true},
		{"/sys/class/led_anim/max_scale_lr 60", true},
		{"/sys/class/led_anim/../../../etc/passwd 1", false},
		{"/sys/class/led_anim/effect_lr 4", false},
		{"/etc/shadow 1", false},
		{"/sys/class/led_anim/max_scale 0", false},
		{"/sys/class/led_anim/max_scale 999", false},
		{"/sys/class/led_anim/max_scale", false},
	} {
		if _, _, ok := ledSleepMarkerLine(tc.line); ok != tc.ok {
			t.Errorf("ledSleepMarkerLine(%q) ok = %v, want %v", tc.line, ok, tc.ok)
		}
	}
}

// TestWakeLeavesTheRingsAloneWhenTheyWereNotOurs: with the lights off (or the
// driver never taken) a wake must not start painting over the firmware.
func TestWakeLeavesTheRingsAloneWhenTheyWereNotOurs(t *testing.T) {
	saved := readWakeState()
	defer writeWakeState(saved)

	writeWakeState(ledWakeState{})

	ledAnimWakeRetake()

	got := readWakeState()
	if got.taken || got.hueSet {
		t.Fatalf("a wake took rings JukaHub never had: taken=%v hueSet=%v", got.taken, got.hueSet)
	}
}

// The LED loop slows down only while no ring device is mid-animation.
func TestLedAnimBusyFollowsTheRingsState(t *testing.T) {
	ring := []ledDevice{{Mode: ledModeAnim}}
	if ledAnimBusy([]ledDevice{{Mode: ledModeColor}}) {
		t.Error("a plain LED has no animation to wait for")
	}
	st := &ledAnimState
	st.Lock()
	old := *(&struct{ dipping, rising, land bool }{st.dipping, st.rising, st.land})
	st.dipping, st.rising, st.land = false, false, false
	st.Unlock()
	defer func() {
		st.Lock()
		st.dipping, st.rising, st.land = old.dipping, old.rising, old.land
		st.Unlock()
	}()
	if ledAnimBusy(ring) {
		t.Error("steady rings reported busy")
	}
	st.Lock()
	st.dipping = true
	st.Unlock()
	if !ledAnimBusy(ring) {
		t.Error("rings mid-dip reported steady: the dip would run at the slow clock")
	}
}
