package main

// qs_settings_jump.go — holding A on a Quick Settings row jumps to its
// Settings row (ROADMAP_LOG.md, Chaos).
//
// A short press of A still toggles, cycles or adjusts a row. Holding A (or
// Enter / Space on a keyboard) on a row that sets more than on and off — the
// Volume and Brightness sliders and the mode rows — for qsHoldMs closes the
// panel and opens the matching Settings page with that row focused, where
// every choice is visible. Rows whose setting is only on and off and link
// rows that already open their own page keep their normal press.
//
// The press is held back while A is down so the row does not change under the
// jump: a release before qsHoldMs does the normal qsSelect action, and the
// per-frame tick in renderQuickSettings (qs_draw.go) fires the jump while A is
// still held. Main/render thread only.

import (
	"github.com/veandco/go-sdl2/sdl"
)

// qsHoldMs is how long A must be held to jump instead of pressing the row. It
// matches the hold used for the recent-screens sheet and long presses.
const qsHoldMs = 450

// qsSettingsTarget maps a Quick Settings row to the Settings section and row
// ids of the matching row. Only rows with more than on and off have one. Pure.
func qsSettingsTarget(s qsSlot) (section, row string, ok bool) {
	if s.Idx < 0 {
		return "", "", false
	}
	switch s.Kind {
	case qsKindSlider:
		if s.Idx >= len(qs.sliders) {
			return "", "", false
		}
		switch qs.sliders[s.Idx].Action {
		case "volume":
			return "sound", "volume", true
		case "brightness":
			return displaySettingsSection, "brightness", true
		}
	case qsKindCycle:
		switch s.Idx {
		case qsCycleScreensaverRow:
			return displaySettingsSection, "screensaver", true
		case qsCycleRowPowerMode:
			return "power", "powerMode", true
		case qsCycleRowSpatialMode:
			return "sound", "spatialAudio", true
		case qsCycleRowLED:
			return ledSettingsSection, "ledMode", true
		case qsCycleRowXPack:
			return "display", "themes", true
		case qsCycleRowAutoOff:
			return "power", sleepPowerOffKey, true
		}
	}
	return "", "", false
}

// qsHoldState is the A/Enter press waiting for its release or its hold. It
// names the focused row the press began on and its Settings target, so a move
// of focus cancels the hold. Main/render thread only.
type qsHoldState struct {
	armed        bool
	fired        bool
	pad          bool
	which        sdl.JoystickID
	at           uint64
	slot         string
	section, row string
}

var qsHold qsHoldState

// qsHoldElapsed reports whether a press begun at start has been held at least
// qsHoldMs by now. Pure.
func qsHoldElapsed(start, now uint64) bool {
	return now >= start && now-start >= qsHoldMs
}

// qsHoldBegin arms the hold when the focused row has a Settings target. It
// reports whether the press was held back for the hold; when it was not, the
// caller does the normal qsSelect at once. Main thread.
func qsHoldBegin(fromPad bool, which sdl.JoystickID, now uint64) bool {
	if !qs.open || qsEd.open || qsLay.adjusting {
		return false
	}
	f, ok := qsFocused()
	if !ok {
		return false
	}
	section, row, ok := qsSettingsTarget(f)
	if !ok {
		return false
	}
	qsHold = qsHoldState{
		armed: true, pad: fromPad, which: which, at: now,
		slot: f.ID, section: section, row: row,
	}
	return true
}

// qsHoldFire is the jump: close the panel and open Settings on the target row.
func qsHoldFire(config *Config) {
	h := qsHold
	qsHold.fired = true
	qs.open = false
	qsEditClose(appConfig)
	qsLay.adjusting = false
	PlayNavSound()
	setOpenSettingRow(config, h.section, h.row, "")
}

// qsHoldTick runs once a frame while the panel is open: a press held past
// qsHoldMs jumps; a press whose row lost focus or whose panel closed is
// dropped. It reports whether the jump closed the panel this frame.
func qsHoldTick(config *Config, now uint64) bool {
	if !qsHold.armed || qsHold.fired {
		return false
	}
	if !qs.open || qsEd.open {
		qsHold = qsHoldState{}
		return false
	}
	f, ok := qsFocused()
	if !ok || f.ID != qsHold.slot {
		qsHold = qsHoldState{}
		return false
	}
	if qsHoldElapsed(qsHold.at, now) {
		qsHoldFire(config)
		return true
	}
	return false
}

// qsHoldPadRelease settles a pad A release after qsHoldBegin held the press
// back. It reports whether the release was consumed: a release before qsHoldMs
// does the normal action, and the release after a jump only clears the hold.
func qsHoldPadRelease(e *sdl.ControllerButtonEvent) bool {
	if !qsHold.armed || !qsHold.pad {
		return false
	}
	if e == nil || e.Type != sdl.CONTROLLERBUTTONUP || e.Button != sdl.CONTROLLER_BUTTON_A {
		return false
	}
	if e.Which != qsHold.which {
		return false
	}
	h := qsHold
	qsHold = qsHoldState{}
	if h.fired || !qs.open {
		return true
	}
	qsSelect()
	PlayActivateSound()
	return true
}

// qsHoldKeyUp settles a keyboard Enter / Space release for qsHoldBegin's held
// press (qsHoldPadRelease's keyboard twin). It reports whether the key was
// consumed.
func qsHoldKeyUp(e *sdl.KeyboardEvent) bool {
	if !qsHold.armed || qsHold.pad || e == nil || e.Type != sdl.KEYUP {
		return false
	}
	switch e.Keysym.Sym {
	case sdl.K_RETURN, sdl.K_KP_ENTER, sdl.K_SPACE:
	default:
		return false
	}
	h := qsHold
	qsHold = qsHoldState{}
	if h.fired || !qs.open {
		return true
	}
	qsSelect()
	PlayActivateSound()
	return true
}
