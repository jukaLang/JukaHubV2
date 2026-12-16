package main

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestJukaLinuxInputLeavesPanelToScreensaverAndDock pins the rule that the
// dock and the screensaver own the panel and its input: while either is up,
// JukaLinux must not take B, a key or a stick, so B can leave the idle screen
// with the desktop still running behind it.
func TestJukaLinuxInputLeavesPanelToScreensaverAndDock(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}

	ambient.mu.Lock()
	oldActive, oldOff, oldBlack := ambient.active, ambient.screenOff, ambient.blackFrame
	ambient.mu.Unlock()
	oldSS := ss.active
	t.Cleanup(func() {
		ambient.mu.Lock()
		ambient.active, ambient.screenOff, ambient.blackFrame = oldActive, oldOff, oldBlack
		ambient.mu.Unlock()
		ss.active = oldSS
	})

	padB := func() *sdl.ControllerButtonEvent {
		return &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_B, State: sdl.PRESSED}
	}

	// Awake dock: B is the dock's way out, not the desktop's.
	ambient.mu.Lock()
	ambient.active, ambient.screenOff, ambient.blackFrame = true, false, false
	ambient.mu.Unlock()
	ss.active = false
	if jlxPad(padB(), cfg) {
		t.Fatal("JukaLinux took B while the dock was up")
	}
	if jlx.notifyPanel {
		t.Fatal("B on the dock opened JukaLinux's notification panel")
	}
	if jlxKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_b}}, cfg) {
		t.Fatal("JukaLinux took the B key while the dock was up")
	}
	if jlxAxis(&sdl.ControllerAxisEvent{Type: sdl.CONTROLLERAXISMOTION, Axis: sdl.CONTROLLER_AXIS_LEFTX, Value: 20000}) {
		t.Fatal("JukaLinux took a stick push while the dock was up")
	}
	if jlxWheel(1, cfg) {
		t.Fatal("JukaLinux took the wheel while the dock was up")
	}

	// Starfield screensaver: the same rule.
	ambient.mu.Lock()
	ambient.active = false
	ambient.mu.Unlock()
	ss.active = true
	if jlxPad(padB(), cfg) {
		t.Fatal("JukaLinux took B while the screensaver was up")
	}
	if jlxKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_b}}, cfg) {
		t.Fatal("JukaLinux took the B key while the screensaver was up")
	}
	if jlxMouseButton(&sdl.MouseButtonEvent{Type: sdl.MOUSEBUTTONDOWN, Button: sdl.BUTTON_LEFT}, cfg) {
		t.Fatal("JukaLinux took a click while the screensaver was up")
	}
}
