package main

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxTestPanel lays the desktop out for one device until the test ends.
func jlxTestPanel(t *testing.T, w, h int32, inch float64, handheld, sticks bool) {
	t.Helper()
	oldW, oldH := screenWidth, screenHeight
	oldPanel, oldSticks, oldBattery, oldWiFi := jlxPanelHW, jlxSticksHW, jlxBatteryNow, jlxTrayHasWiFi
	oldRemap, oldStick, oldHeld := jlxRemapPad, jlxStickNow, padRepeatHeldDirection
	oldKeyboard := hintKeyboardNow.Load()
	screenWidth, screenHeight = w, h
	jlxPanelHW = func() (int32, int32, float64, bool) { return w, h, inch, handheld }
	jlxSticksHW = func() bool { return sticks }
	jlxBatteryNow = func() (int, bool) { return 80, false }
	jlxTrayHasWiFi = func() bool { return handheld }
	jlxRemapPad = func(*sdl.ControllerButtonEvent) bool { return false }
	jlxStickNow = func(*Config, int) (float64, float64) { return 0, 0 }
	padRepeatHeldDirection = func() (int, int) { return 0, 0 }
	hintKeyboardNow.Store(false)
	jlxMetricsReset()
	t.Cleanup(func() {
		screenWidth, screenHeight = oldW, oldH
		jlxPanelHW, jlxSticksHW, jlxBatteryNow, jlxTrayHasWiFi = oldPanel, oldSticks, oldBattery, oldWiFi
		jlxRemapPad, jlxStickNow, padRepeatHeldDirection = oldRemap, oldStick, oldHeld
		hintKeyboardNow.Store(oldKeyboard)
		jlxMetricsReset()
	})
}

// jlxTestDesktop gives a test an empty 1280x720 desktop in a PC window, where
// windows float, and puts the shell back afterwards.
func jlxTestDesktop(t *testing.T) {
	t.Helper()
	jlxTestPanel(t, 1280, 720, 0, false, true)
	oldUI, oldCursor := jlx, vcursor
	jlx = jlxUI{active: true, screen: jlxScreenDesktop, state: jlxState{Taskbar: "bottom"}, paths: jlxPathsFor(t.TempDir())}
	jlxNc.reset()
	jlxNotifyLive.Store(true)
	t.Cleanup(func() {
		jlxWinCloseAll()
		jlxNotifyLive.Store(false)
		jlxNc.reset()
		jlx, vcursor = oldUI, oldCursor
	})
}
