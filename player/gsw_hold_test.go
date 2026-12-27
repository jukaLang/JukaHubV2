package main

// gsw_hold_test.go — the Game switcher's hold-A state machine.

import "testing"

func TestGswHoldShortReleaseResumes(t *testing.T) {
	var h gswHoldState
	h.press(1000, 2)
	if h.takeFire(1100) {
		t.Fatal("a 100 ms press must not fire the hold")
	}
	if !h.release(1200) {
		t.Fatal("a short release should resume the card")
	}
	if h.active {
		t.Fatal("release must clear the press")
	}
	if h.release(1300) {
		t.Fatal("a second release must do nothing")
	}
}

func TestGswHoldLongPressFiresOnce(t *testing.T) {
	var h gswHoldState
	h.press(1000, 1)
	if h.takeFire(1000 + gswHoldMS - 1) {
		t.Fatal("the hold fired one millisecond early")
	}
	if !h.takeFire(1000 + gswHoldMS) {
		t.Fatal("the hold should fire at its threshold")
	}
	if h.takeFire(2000) {
		t.Fatal("the hold must fire only once")
	}
	if h.release(2000) {
		t.Fatal("releasing after the hold fired must not resume the game")
	}
	if h.active || h.fired {
		t.Fatal("release must clear the state")
	}
}

func TestGswHoldRepeatedPressKeepsStart(t *testing.T) {
	var h gswHoldState
	h.press(1000, 0)
	h.press(1100, 3) // key repeat while held
	if h.card != 0 || h.start != 1000 {
		t.Fatalf("repeat changed the press: %+v", h)
	}
	if !h.takeFire(1000 + gswHoldMS) {
		t.Fatal("the original press time should still fire")
	}
}
