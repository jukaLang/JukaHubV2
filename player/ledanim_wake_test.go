package main

// ledanim_wake_test.go covers the wake after a sleep: the firmware's own LED
// service rewrites the rings on resume, so JukaHub must take them back instead
// of counting that write against the repaints it spent before the sleep.

import "testing"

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
