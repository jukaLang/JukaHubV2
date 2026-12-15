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
