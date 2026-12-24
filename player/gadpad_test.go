package main

import "testing"

// A D-pad held on the in-game menu's pad is one press, then repeats after the
// accessibility repeat delay at its rate, like the D-pad in every other menu
// (navrepeat.go). A new direction starts the delay again; a release stops it.
func TestGameMenuDpadHoldRepeats(t *testing.T) {
	delay, rate := uint64(a11yRepeatDelayMs()), uint64(a11yRepeatRateMs())
	var h gaDpadHold
	now := uint64(5000)
	h.set(now, 0, 1) // Down pressed: the press itself already moved the highlight
	if b, ok := h.tick(now + delay - 1); ok {
		t.Fatalf("a repeat came before the delay: %v", b)
	}
	if b, ok := h.tick(now + delay); !ok || b != gaBtnDown {
		t.Fatalf("first repeat = %v (%v), want Down", b, ok)
	}
	if b, ok := h.tick(now + delay + rate - 1); ok {
		t.Fatalf("a second repeat came before the rate: %v", b)
	}
	if b, ok := h.tick(now + delay + rate); !ok || b != gaBtnDown {
		t.Fatalf("second repeat = %v (%v), want Down", b, ok)
	}
	// A new direction is a fresh press: the delay starts again.
	now += delay + rate
	h.set(now, 0, -1)
	if b, ok := h.tick(now + delay - 1); ok {
		t.Fatalf("a direction change repeated at once: %v", b)
	}
	if b, ok := h.tick(now + delay); !ok || b != gaBtnUp {
		t.Fatalf("repeat after the direction change = %v (%v), want Up", b, ok)
	}
	// Letting go stops it.
	h.set(now+delay+rate, 0, 0)
	if b, ok := h.tick(now + delay + rate*10); ok {
		t.Fatalf("a released D-pad repeated: %v", b)
	}
	// The same direction again after a release starts with a fresh delay.
	now += delay + rate*10
	h.set(now, -1, 0)
	if b, ok := h.tick(now + delay - 1); ok {
		t.Fatalf("a second hold repeated before the delay: %v", b)
	}
	if b, ok := h.tick(now + delay); !ok || b != gaBtnLeft {
		t.Fatalf("repeat of the second hold = %v (%v), want Left", b, ok)
	}
}

// A held direction sent as one of the menu's buttons: sideways wins when both
// axes are held, as padDirectionButton does for the other screens.
func TestGameMenuDpadStep(t *testing.T) {
	cases := []struct {
		dx, dy int
		want   gaButton
		ok     bool
	}{
		{-1, 0, gaBtnLeft, true},
		{1, 0, gaBtnRight, true},
		{0, -1, gaBtnUp, true},
		{0, 1, gaBtnDown, true},
		{1, 1, gaBtnRight, true},
		{-1, -1, gaBtnLeft, true},
		{0, 0, 0, false},
	}
	for _, c := range cases {
		got, ok := gaDpadStep(c.dx, c.dy)
		if ok != c.ok || got != c.want {
			t.Errorf("gaDpadStep(%d, %d) = %v, %v; want %v, %v", c.dx, c.dy, got, ok, c.want, c.ok)
		}
	}
}
