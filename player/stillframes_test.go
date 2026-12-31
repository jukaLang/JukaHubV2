package main

import "testing"

func TestStillPollBacksOffAfterALongIdle(t *testing.T) {
	if got := stillPoll(1000); got != stillPollMS {
		t.Errorf("poll after 1 s = %d, want %d", got, stillPollMS)
	}
	if got := stillPoll(stillDeepAfterMS); got != stillDeepPollMS || stillDeepPollMS <= stillPollMS {
		t.Errorf("poll in deep idle = %d, want the slower %d", got, stillDeepPollMS)
	}
}

// TestGaPushWakesTheStillGate checks that a press queued for the in-game menu
// (which never arrives through SDL) wakes a parked main loop at once and asks
// for the next frame, instead of waiting for the safety redraw.
func TestGaPushWakesTheStillGate(t *testing.T) {
	gaTakePresses()
	stillDirty.Store(false)
	frameDirtyFlag.Store(false)
	t.Cleanup(func() {
		gaTakePresses()
		stillDirty.Store(false)
		frameDirtyFlag.Store(false)
	})
	gaPush(gaBtnDown)
	if !stillDirty.Load() {
		t.Fatal("gaPush did not wake the still-frame gate")
	}
	if !frameDirtyFlag.Load() {
		t.Fatal("gaPush did not mark the frame dirty")
	}
	if got := gaTakePresses(); len(got) != 1 || got[0] != gaBtnDown {
		t.Fatalf("queued presses = %v, want [gaBtnDown]", got)
	}
}

func TestFramePressPollSlowsOnlyForTheDeepIdleFrame(t *testing.T) {
	p := frameProfileFor(true)
	for _, ms := range []uint32{p.Burst, p.Active, p.Idle} {
		if got := framePressPoll(ms); got != uint64(framePressPollMS) {
			t.Errorf("poll for a %d ms frame = %d, want %d", ms, got, framePressPollMS)
		}
	}
	if got := framePressPoll(p.Deep); got != uint64(saverWakePollMS) {
		t.Errorf("poll for the deep-idle frame = %d, want %d", got, saverWakePollMS)
	}
}
