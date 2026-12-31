package main

// recentswitch.go — a recent-screens switcher: the last five screens you left,
// newest first, as a sheet of buttons. Ctrl+Tab opens it on a keyboard (the
// desktop window manager owns plain Alt+Tab); on a pad, holding Start and
// letting go opens it, and Start → Tools → Recent screens reaches the same
// sheet. Nothing here changes which screen is current until a button is
// pressed.

import (
	"fmt"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

const recentScreensLimit = 5

// recentHoldMs is how long Start must be held before letting go opens the
// switcher instead of the Start menu. It is the accessibility long press's
// length: longer than a tap, short enough that a hold does not feel stuck.
const recentHoldMs = 450

// recentStartHold is the Start press waiting for its release, so that a tap
// and a hold can be told apart without the menu flashing up under a hold.
// Main thread only.
type recentStartHoldState struct {
	armed bool
	which sdl.JoystickID
	at    uint64
}

var recentStartHold recentStartHoldState

// recentStartArm takes a Start press where the menu would open. Nothing opens
// until the press is let go (recentStartRelease): a tap then opens the menu, a
// hold the recent-screens sheet. A press from another pad replaces the armed
// one, and its own release settles it.
func recentStartArm(e *sdl.ControllerButtonEvent) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN || e.Button != sdl.CONTROLLER_BUTTON_START {
		return false
	}
	recentStartHold = recentStartHoldState{armed: true, which: e.Which, at: sdl.GetTicks64()}
	return true
}

// recentStartHeld reports whether a Start press held for heldMS is a hold
// rather than a tap.
func recentStartHeld(heldMS uint64) bool { return heldMS >= recentHoldMs }

// recentStartRelease settles the press recentStartArm took. It reports whether
// it consumed the release: a tap opens the Start menu, a hold the recent
// screens sheet. A release from another pad, or with nothing armed, is left
// alone.
func recentStartRelease(e *sdl.ControllerButtonEvent, config *Config) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONUP || e.Button != sdl.CONTROLLER_BUTTON_START || !recentStartHold.armed {
		return false
	}
	held, which := recentStartHold.at, recentStartHold.which
	recentStartHold = recentStartHoldState{}
	if e.Which != which {
		return false
	}
	// A menu or a panel opened during the hold (a click on the Apps pill, a
	// keyboard for a field) keeps the release: dropping the sheet over it would
	// hide what the user just opened.
	if tb.startOpen || modalPanelBlocksShoulders() {
		return false
	}
	now := sdl.GetTicks64()
	if now >= held && recentStartHeld(now-held) {
		openRecentScreensSheet(config)
		return true
	}
	startMenuToggle()
	return true
}

// recentSceneIndices returns up to limit distinct scenes from the history,
// newest first. A->B->A keeps both A and B but does not list A twice, and a
// stale index from a config that lost a scene is skipped.
func recentSceneIndices(config *Config, limit int) []int {
	if config == nil || limit <= 0 {
		return nil
	}
	seen := map[int]bool{}
	var out []int
	for i := len(sceneHistory) - 1; i >= 0 && len(out) < limit; i-- {
		idx := sceneHistory[i]
		if idx < 0 || idx >= len(config.Scenes) || seen[idx] || idx == currentSceneIndex {
			continue
		}
		seen[idx] = true
		out = append(out, idx)
	}
	return out
}

// openRecentScreensSheet shows the recent screens as a sheet. Its buttons
// close the Start menu first and then make a normal scene change, so the
// sheet's binding to the scene that opened it never has to survive a switch.
func openRecentScreensSheet(config *Config) {
	if config == nil {
		return
	}
	indices := recentSceneIndices(config, recentScreensLimit)
	if len(indices) == 0 {
		showToast("No recent screens yet", ToastInfo())
		return
	}
	var body strings.Builder
	body.WriteString("Jump back to a screen you were just on.\n")
	buttons := make([]tbxSheetButton, 0, len(indices))
	for i, idx := range indices {
		name := config.Scenes[idx].Name
		fmt.Fprintf(&body, "%d. %s\n", i+1, name)
		target := idx
		buttons = append(buttons, tbxSheetButton{
			label:   name,
			primary: i == 0,
			run: func() {
				startMenuDismiss()
				changeSceneTo(config, target)
			},
		})
	}
	startMenuDismiss()
	tbxOpenSheet(config, tbxSheetSpec{
		title: "Recent screens", subtitle: "The last screens you left",
		icon: "grid", body: body.String(), buttons: buttons, focus: 0,
	})
}

// recentChordKey accepts Ctrl+Tab, plus Alt+Tab when the platform actually
// delivers it (some window managers keep the chord instead of switching
// windows). AltGr never counts: on Windows it arrives as Ctrl+right-Alt.
func recentChordKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN || e.Repeat != 0 || e.Keysym.Sym != sdl.K_TAB {
		return false
	}
	mod := e.Keysym.Mod
	ctrl := mod&sdl.KMOD_CTRL != 0 && mod&sdl.KMOD_ALT == 0
	alt := mod&sdl.KMOD_LALT != 0 && mod&sdl.KMOD_RALT == 0 && mod&sdl.KMOD_CTRL == 0
	if !ctrl && !alt {
		return false
	}
	openRecentScreensSheet(config)
	return true
}
