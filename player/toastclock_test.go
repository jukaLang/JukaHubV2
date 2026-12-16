package main

import "testing"

// A toast raised through showToastFeedbackMode must be stamped with the same
// clock renderToast and the queue read (toastNow, SDL ticks). When StartedAt
// was stamped with the wall clock, elapsed underflowed, toastAdvanceLocked
// cleared the toast on the next frame and no toast ever showed.
func TestToastRunsOnTheRenderClock(t *testing.T) {
	clearToastAfterTest(t)
	clearQueue := func() {
		currentToastMu.Lock()
		toastQueue = nil
		currentToastMu.Unlock()
	}
	clearQueue()
	t.Cleanup(clearQueue)

	const msg = "Saved to Downloads"
	showToastFeedbackMode(msg, ToastKindInfo, false, false)

	currentToastMu.Lock()
	got := currentToast
	currentToastMu.Unlock()
	if got.Message != msg {
		t.Fatalf("toast message = %q, want %q", got.Message, msg)
	}
	if got.Duration == 0 {
		t.Skip("toasts are off (screenshot mode)")
	}
	now := toastNow()
	if got.StartedAt > now || now-got.StartedAt > 1000 {
		t.Fatalf("StartedAt %d is not on the render clock (now %d): the toast would look expired at once", got.StartedAt, now)
	}
	if !toastOnScreen(now) {
		t.Fatalf("toast stamped %d is not on screen at %d", got.StartedAt, now)
	}

	// The next frame's queue step keeps the fresh toast instead of clearing it.
	currentToastMu.Lock()
	toastAdvanceLocked(now + 16)
	still := currentToast
	currentToastMu.Unlock()
	if still.Message != msg {
		t.Fatalf("a fresh toast was cleared on the next frame: now %q", still.Message)
	}

	// Once its time is up, the same clock takes it away.
	currentToastMu.Lock()
	toastAdvanceLocked(got.StartedAt + got.Duration + 100)
	gone := currentToast
	currentToastMu.Unlock()
	if gone.Message != "" {
		t.Fatalf("an expired toast stayed on screen: %q", gone.Message)
	}
}

// The toast card's entrance/exit follows the same motion rule as every other
// surface: Reduced Motion and Low Power draw it still, at full opacity, and
// with motion allowed the way out mirrors the way in.
func TestToastAnimHonoursMotionSetting(t *testing.T) {
	const dur = 2500
	for _, elapsed := range []uint64{0, 75, 149, 150, 1000, dur - 180, dur - 90, dur - 1} {
		if a, s := toastAnim(elapsed, dur, false); a != 255 || s != 0 {
			t.Fatalf("motion off, elapsed %d: alpha %d slide %d, want 255/0", elapsed, a, s)
		}
	}
	if a, s := toastAnim(0, dur, true); a != 0 || s != toastSlide {
		t.Fatalf("entrance start: alpha %d slide %d, want 0/%d", a, s, toastSlide)
	}
	if a, s := toastAnim(toastInMS, dur, true); a != 255 || s != 0 {
		t.Fatalf("entrance end: alpha %d slide %d, want 255/0", a, s)
	}
	if a, s := toastAnim(1000, dur, true); a != 255 || s != 0 {
		t.Fatalf("steady state: alpha %d slide %d, want 255/0", a, s)
	}
	// Half-way out: half faded, and already easing back toward the edge.
	if a, s := toastAnim(dur-90, dur, true); a < 120 || a > 135 || s <= 0 || s >= toastSlide {
		t.Fatalf("exit half-way: alpha %d slide %d, want ~127 and 0 < slide < %d", a, s, toastSlide)
	}
	if a, s := toastAnim(dur, dur, true); a != 0 || s != toastSlide {
		t.Fatalf("exit end: alpha %d slide %d, want 0/%d", a, s, toastSlide)
	}
	// A duration shorter than the exit window never underflows or goes negative.
	if a, s := toastAnim(50, 100, true); s < 0 || a > 255 {
		t.Fatalf("short toast: alpha %d slide %d", a, s)
	}
	// Past the end the card is gone entirely, never a wrapped distance.
	if a, s := toastAnim(dur+1000, dur, true); a != 0 || s != toastSlide {
		t.Fatalf("past the end: alpha %d slide %d, want 0/%d", a, s, toastSlide)
	}
}
