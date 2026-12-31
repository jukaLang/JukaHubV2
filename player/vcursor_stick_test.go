package main

// vcursor_stick_test.go — the right stick's pointer, and the wake filter that
// must not swallow its first push.

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestAxisDrivesPointerClassifiesSticks pins what the wake filter asks: the
// right stick always drives the pointer while the virtual cursor is on (the
// markup work lets the mouse mode use it too), the left stick only in the live
// pointer mode, and nothing does with the cursor off and no mouse mode.
func TestAxisDrivesPointerClassifiesSticks(t *testing.T) {
	prevApp, prevMode := appConfig, vcursor.mode
	t.Cleanup(func() {
		appConfig, vcursor.mode = prevApp, prevMode
	})

	appConfig = cursorTestConfig(nil) // the cursor is on unless turned off
	vcursor.mode = false
	for _, axis := range []uint8{sdl.CONTROLLER_AXIS_RIGHTX, sdl.CONTROLLER_AXIS_RIGHTY} {
		if !axisDrivesPointer(axis) {
			t.Errorf("axis %d: the right stick must drive the pointer", axis)
		}
	}
	for _, axis := range []uint8{sdl.CONTROLLER_AXIS_LEFTX, sdl.CONTROLLER_AXIS_LEFTY} {
		if axisDrivesPointer(axis) {
			t.Errorf("axis %d: the left stick is not a pointer axis unless live mode is on", axis)
		}
	}
	if axisDrivesPointer(sdl.CONTROLLER_AXIS_TRIGGERLEFT) {
		t.Error("a trigger is not a pointer axis")
	}

	appConfig = cursorTestConfig(map[string]interface{}{vcursorKey: false})
	if axisDrivesPointer(sdl.CONTROLLER_AXIS_RIGHTX) {
		t.Error("with the virtual cursor off the right stick is the game's, not the pointer's")
	}
	vcursor.mode = true // mouse mode still needs the marker
	if !axisDrivesPointer(sdl.CONTROLLER_AXIS_RIGHTY) {
		t.Error("the mouse mode drives the pointer with the cursor setting off")
	}
}

// TestAxisSpendsOnWakeKeepsPointerAxes is the cursor bug: a deflected axis that
// woke the screensaver was latched and swallowed, and a held stick sends no
// second event, so the pointer never appeared. A pointer axis must never spend
// its push on the wake; the others still do.
func TestAxisSpendsOnWakeKeepsPointerAxes(t *testing.T) {
	prevApp, prevMode := appConfig, vcursor.mode
	t.Cleanup(func() {
		appConfig, vcursor.mode = prevApp, prevMode
	})
	appConfig = cursorTestConfig(nil)
	vcursor.mode = false

	if axisSpendsOnWake(sdl.CONTROLLER_AXIS_RIGHTX, true, true) {
		t.Error("the right stick's waking push must still reach the pointer")
	}
	if !axisSpendsOnWake(sdl.CONTROLLER_AXIS_LEFTX, true, true) {
		t.Error("outside mouse mode the left stick's waking push is the screen's, not the pointer's")
	}
	vcursor.mode = true
	if axisSpendsOnWake(sdl.CONTROLLER_AXIS_LEFTX, true, true) {
		t.Error("in mouse mode the left stick drives the pointer too and must not be latched")
	}
	vcursor.mode = false
	if !axisSpendsOnWake(sdl.CONTROLLER_AXIS_TRIGGERLEFT, true, true) {
		t.Error("a trigger's waking push is spent on the wake")
	}
	if axisSpendsOnWake(sdl.CONTROLLER_AXIS_TRIGGERLEFT, true, false) {
		t.Error("an awake screen spends nothing on the wake")
	}
	if axisSpendsOnWake(sdl.CONTROLLER_AXIS_TRIGGERLEFT, false, true) {
		t.Error("an axis at rest is not a push")
	}
}
