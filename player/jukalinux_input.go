package main

// jukalinux_input.go — who gets the pad, the keyboard and the pointer while
// the JukaLinux desktop is up.
//
// The order is always the same: a card or menu that is open, then the window
// with the focus, then the desktop and the shelf. The desktop is driven by
// its focus: the D-pad moves it, A presses, B goes back, X is the menu of
// what has the focus, Y maximizes, L1/R1 switch windows and Menu opens Start.
// Nothing needs a stick. Where there is one (or a mouse) it moves a pointer,
// L2 and R2 are that pointer's buttons, and the right stick scrolls; with no
// pointer on screen L2 and R2 page instead (jukalinux_pad.go).
//
// Pad buttons are the logical ones: the accessibility remap is applied here,
// before the desktop acts on a press, as it is for every other screen
// (ADR 0001), so a hint and the button it names agree.
//
// Every handler here reports whether it took the event. The one case where it
// does not is the JukaHub window having the focus: JukaHub then handles the
// event exactly as it would full screen (jukalinux_view.go).

import (
	"math"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxModalOpen reports whether one of the shell's own menus or cards is in
// front of the windows.
func jlxModalOpen() bool {
	return jlx.startOpen || jlx.taskbarMenu || jlx.menu.open || jlx.clockOpen || jlx.taskView || jlx.notifyPanel || jlx.controlCenter || jlx.pendingApp != nil || jlx.switcher.open || jlx.adjust.win != 0 || jlx.quickLook.open
}

// jlxInputWindow is the window that takes keys and pad buttons right now:
// the focused one, unless a menu is in front of it.
func jlxInputWindow() *jlxWindow {
	if jlx.screen != jlxScreenDesktop {
		return nil
	}
	// The notification center is a sheet over the desktop, not a field: the
	// front window keeps the keyboard, so typing and its shortcuts still
	// reach it while the center is open. Its own pad block runs first.
	if jlx.notifyPanel {
		return jlxActiveWindow()
	}
	if jlxModalOpen() {
		return nil
	}
	return jlxActiveWindow()
}

// jlxHitWindow is the window under a hit, or nil.
func jlxHitWindow(h *jlxHit) *jlxWindow {
	if h == nil {
		return nil
	}
	return jlxWinByID(jlxHitWinID(h.id))
}

// ── Keyboard ─────────────────────────────────────────────────────────────

func jlxKey(e *sdl.KeyboardEvent, config *Config) bool {
	if !jlx.active {
		return false
	}
	// An alarm, the startup lock, the screensaver or the dock owns the panel
	// and its input: the key is not the desktop's (jukalinux.go).
	if jlxStoodDown() {
		return false
	}
	if e == nil || e.Type != sdl.KEYDOWN {
		return true
	}
	sym := e.Keysym.Sym
	alt := e.Keysym.Mod&sdl.KMOD_ALT != 0
	gui := e.Keysym.Mod&sdl.KMOD_GUI != 0
	shift := e.Keysym.Mod&sdl.KMOD_SHIFT != 0
	ctrl := e.Keysym.Mod&sdl.KMOD_CTRL != 0

	// The Super key alone opens Start when it is let go (jlxKeyUp); held
	// with another key it is a window shortcut and Start stays shut.
	if sym == sdl.K_LGUI || sym == sdl.K_RGUI {
		if e.Repeat == 0 {
			jlx.guiDown = true
			jlx.guiChord = false
		}
		return true
	}
	if gui {
		jlx.guiChord = true
	}
	// An embedded native program owns the keyboard while its JukaLinux window
	// has the focus. SDL's own window keeps global chords (Super+Tab, workspace
	// switching) and Menu, but ordinary keys go to the child window instead of
	// JukaHub's shortcuts.
	if jlx.screen == jlxScreenDesktop && !jlxModalOpen() {
		if w := jlxActiveWindow(); w != nil && w.kind == jlxWinForeign && w.foreign != nil {
			if gui || (ctrl && alt) || sym == sdl.K_MENU {
				// Desktop chord: let the shell handle it.
			} else {
				if _, _, ok := jlxEmbed.parent(); ok && w.foreign.handle != 0 {
					jlxEmbed.focus(w.foreign.handle, 0)
				}
				return true
			}
		}
	}
	if jlx.screen == jlxScreenDesktop {
		// A window being moved or sized takes the arrows, Enter and Esc.
		if jlx.adjust.win != 0 {
			switch sym {
			case sdl.K_UP:
				jlxAdjustStep(0, -1)
			case sdl.K_DOWN:
				jlxAdjustStep(0, 1)
			case sdl.K_LEFT:
				jlxAdjustStep(-1, 0)
			case sdl.K_RIGHT:
				jlxAdjustStep(1, 0)
			case sdl.K_TAB:
				if shift {
					jlxAdjustCornerStep(-1)
				} else {
					jlxAdjustCornerStep(1)
				}
			case sdl.K_RETURN, sdl.K_KP_ENTER:
				jlxAdjustEnd(true)
				PlayActivateSound()
			case sdl.K_ESCAPE:
				jlxAdjustEnd(false)
				PlayBackSound()
			}
			return true
		}
		// The notification center closes on Super+N or Esc. Every other key
		// falls through to the front window: the panel never takes typing or
		// a shortcut from the window behind it.
		if jlx.notifyPanel {
			switch {
			case gui && sym == sdl.K_n:
				jlxNotifyPanelClose()
				return true
			case sym == sdl.K_ESCAPE:
				jlxNotifyPanelClose()
				return true
			}
		}
		// Control Center closes on Esc or its own shortcut; its controls take
		// the arrows and Enter through the normal menu navigation below.
		if jlx.controlCenter {
			switch {
			case gui && shift && !ctrl && !alt && sym == sdl.K_c:
				jlxControlCenterClose()
				return true
			case sym == sdl.K_ESCAPE:
				jlxControlCenterClose()
				return true
			}
		}
		// Quick Look is modal too: Space or Esc closes it, the arrows and
		// Enter work its two buttons, and nothing else gets through.
		if jlx.quickLook.open {
			switch sym {
			case sdl.K_ESCAPE, sdl.K_SPACE:
				if e.Repeat == 0 {
					jlxQuickLookClose()
				}
			case sdl.K_LEFT, sdl.K_UP:
				jlxMoveFocusIn(-1, 0, jlxNavScope())
			case sdl.K_RIGHT, sdl.K_DOWN, sdl.K_TAB:
				jlxMoveFocusIn(1, 0, jlxNavScope())
			case sdl.K_RETURN, sdl.K_KP_ENTER:
				jlxActivateFocused(config)
			}
			return true
		}
		// The Task view is modal: its cards take the D-pad, Enter and Delete,
		// and the window shortcuts wait until it closes.
		if jlx.taskView {
			switch sym {
			case sdl.K_ESCAPE:
				jlxTaskViewClose()
			case sdl.K_UP:
				jlxMoveFocusIn(0, -1, jlxNavScope())
			case sdl.K_DOWN:
				jlxMoveFocusIn(0, 1, jlxNavScope())
			case sdl.K_LEFT:
				jlxMoveFocusIn(-1, 0, jlxNavScope())
			case sdl.K_RIGHT:
				jlxMoveFocusIn(1, 0, jlxNavScope())
			case sdl.K_TAB:
				if shift {
					jlxMoveFocusIn(0, -1, jlxNavScope())
				} else {
					jlxMoveFocusIn(0, 1, jlxNavScope())
				}
			case sdl.K_RETURN, sdl.K_KP_ENTER:
				jlxActivateFocused(config)
			case sdl.K_DELETE:
				jlxTaskViewMenu(config)
			}
			return true
		}
		// Window shortcuts work whatever has the focus, the JukaHub window
		// included.
		w := jlxInputWindow()
		switch {
		case alt && sym == sdl.K_TAB:
			// Alt+Tab opens the switcher over the windows and moves its
			// highlight; letting go of Alt picks the highlighted card (jlxKeyUp).
			if jlx.switcher.open {
				if shift {
					jlxSwitcherStep(-1)
				} else {
					jlxSwitcherStep(1)
				}
				jlx.switcher.keyboard = true
			} else {
				jlxSwitcherOpenKeyboard(shift)
			}
			return true
		case alt && sym == sdl.K_F4:
			if w != nil {
				jlxWinClose(w, config)
			}
			return true
		case alt && sym == sdl.K_F7:
			if w != nil {
				jlxAdjustBegin(w, false)
			}
			return true
		case alt && sym == sdl.K_F8:
			if w != nil {
				jlxAdjustBegin(w, true)
			}
			return true
		case alt && sym == sdl.K_F9:
			if w != nil {
				jlxWinMinimize(w)
			}
			return true
		case alt && sym == sdl.K_F10:
			if w != nil {
				jlxWinToggleMax(w)
			}
			return true
		case gui && sym == sdl.K_d:
			jlxShowDesktop()
			return true
		// Super+Shift+arrow is the quick resize: the lower-right corner
		// follows the arrow, so Left and Up make the window smaller and
		// Right and Down make it larger. A placed window returns to its
		// normal rect first. Alt+arrows stay the focused app's own keys.
		case gui && shift && !ctrl && !alt && (sym == sdl.K_LEFT || sym == sdl.K_RIGHT || sym == sdl.K_UP || sym == sdl.K_DOWN):
			if w != nil {
				dx, dy := int32(0), int32(0)
				switch sym {
				case sdl.K_LEFT:
					dx = -1
				case sdl.K_RIGHT:
					dx = 1
				case sdl.K_UP:
					dy = -1
				case sdl.K_DOWN:
					dy = 1
				}
				jlxWinNudgeResize(w, dx, dy)
			}
			return true
		case gui && sym == sdl.K_UP:
			if w != nil {
				jlxWinSetPlace(w, jlxPlaceMax)
			}
			return true
		case gui && sym == sdl.K_DOWN:
			if w != nil && w.place != jlxPlaceNormal {
				jlxWinSetPlace(w, jlxPlaceNormal)
			} else if w != nil {
				jlxWinMinimize(w)
			}
			return true
		// A number after Super goes straight to that workspace; the chords
		// come before the snap shortcuts so a Super+Ctrl arrow switches
		// workspace, not the window.
		// Super+Shift+3, as on a Mac: a screenshot, not workspace 3.
		case gui && shift && sym == sdl.K_3:
			if e.Repeat == 0 {
				screenshotRequested = true
				frameMarkDirty()
			}
			return true
		case gui && sym >= sdl.K_1 && sym <= sdl.K_4:
			jlxWorkspaceGo(int(sym - sdl.K_1))
			return true
		case gui && sym >= sdl.K_KP_1 && sym <= sdl.K_KP_4:
			jlxWorkspaceGo(int(sym - sdl.K_KP_1))
			return true
		case gui && ctrl && sym == sdl.K_LEFT:
			jlxWorkspaceStep(-1)
			return true
		case gui && ctrl && sym == sdl.K_RIGHT:
			jlxWorkspaceStep(1)
			return true
		case gui && sym == sdl.K_LEFT:
			if w != nil {
				jlxWinSetPlace(w, jlxPlaceLeft)
			}
			return true
		case gui && sym == sdl.K_RIGHT:
			if w != nil {
				jlxWinSetPlace(w, jlxPlaceRight)
			}
			return true
		case ctrl && alt && sym == sdl.K_t:
			jlxOpenTerminal(config, "")
			return true
		case ctrl && alt && sym == sdl.K_LEFT:
			jlxWorkspaceStep(-1)
			return true
		case ctrl && alt && sym == sdl.K_RIGHT:
			jlxWorkspaceStep(1)
			return true
		case gui && sym == sdl.K_TAB:
			jlxTaskViewOpen()
			return true
		case gui && sym == sdl.K_n:
			if jlx.notifyPanel {
				jlxNotifyPanelClose()
			} else {
				jlxNotifyPanelOpen()
			}
			return true
		case gui && shift && !ctrl && !alt && sym == sdl.K_c:
			jlxControlCenterToggle()
			return true
		// Common desktop shortcuts: Files (Windows), Run/Search (Windows),
		// Lock (Windows/MATE), and Spotlight-like search (macOS).
		case gui && !ctrl && !alt && sym == sdl.K_e:
			jlxOpenFiles(config, "")
			return true
		case gui && !ctrl && !alt && sym == sdl.K_r:
			jlxOpenSearch(config, "")
			return true
		case gui && !ctrl && !alt && sym == sdl.K_l:
			jlxLock(config)
			return true
		case gui && !ctrl && !alt && sym == sdl.K_SPACE:
			jlxOpenSearch(config, "")
			return true
		}
		// The window switcher's keys: the arrows, Enter, Del and Esc.
		if jlx.switcher.open {
			cols := jlxSwitcherCols(len(jlxSwitcherWindows())+1, screenWidth-4*jlxM().pad)
			switch sym {
			case sdl.K_LEFT:
				jlxSwitcherStep(-1)
			case sdl.K_RIGHT:
				jlxSwitcherStep(1)
			case sdl.K_TAB:
				if shift {
					jlxSwitcherStep(-1)
				} else {
					jlxSwitcherStep(1)
				}
			case sdl.K_UP:
				jlxSwitcherStep(-cols)
			case sdl.K_DOWN:
				jlxSwitcherStep(cols)
			case sdl.K_RETURN, sdl.K_KP_ENTER:
				jlxSwitcherPick(config, jlx.switcher.sel)
			case sdl.K_DELETE:
				jlxSwitcherCloseWindow(config)
			case sdl.K_ESCAPE:
				jlxSwitcherClose()
				PlayBackSound()
			}
			return true
		}
	}
	if sym == sdl.K_APPLICATION {
		jlxToggleStart(config)
		return true
	}
	if jlxViewHasInput() {
		return false
	}
	if sym == sdl.K_ESCAPE {
		jlxBack(config)
		return true
	}
	// Typing belongs to the on-screen keyboard (or the focused field) first.
	if jlx.kb.active {
		return jlxKeyboardKey(e, config)
	}
	if sym == sdl.K_F1 {
		// Help is the desktop's own reference: it lists the controls the
		// device in hand has. Setup and sign-in have no window stack, and
		// jlxOpenHelp does nothing there.
		jlxOpenHelp(config)
		return true
	}
	if sym == sdl.K_F2 {
		// In Files, F2 renames the focused item, the desktop's usual rename
		// key; everywhere else it keeps the quick dark/light theme switch.
		if w := jlxInputWindow(); w != nil && w.kind == jlxWinFiles && jlxWinKey(w, e, config) {
			return true
		}
		jlxToggleTheme(config)
		return true
	}
	switch jlx.screen {
	case jlxScreenSetup:
		return jlxSetupKey(e, config)
	case jlxScreenLogin:
		return jlxLoginKey(e, config)
	}
	if jlx.startOpen && (sym == sdl.K_PAGEUP || sym == sdl.K_PAGEDOWN) {
		jlxStartPage(sym == sdl.K_PAGEDOWN)
		return true
	}
	if w := jlxInputWindow(); w != nil && jlxWinKey(w, e, config) {
		return true
	}
	allowed := jlxNavScope()
	switch sym {
	case sdl.K_UP:
		jlxMoveFocusIn(0, -1, allowed)
	case sdl.K_DOWN:
		jlxMoveFocusIn(0, 1, allowed)
	case sdl.K_LEFT:
		jlxMoveFocusIn(-1, 0, allowed)
	case sdl.K_RIGHT:
		jlxMoveFocusIn(1, 0, allowed)
	case sdl.K_TAB:
		if shift {
			jlxMoveFocusIn(0, -1, allowed)
		} else {
			jlxMoveFocusIn(0, 1, allowed)
		}
	case sdl.K_RETURN, sdl.K_KP_ENTER:
		jlxActivateFocused(config)
	default:
		// A letter with no field in front of it is not a shortcut. It is
		// taken all the same, so it cannot fall through to the JukaHub
		// screen behind the desktop.
	}
	return true
}

// jlxKeyUp sees key releases for two things: letting go of Alt while the
// switcher was opened from the keyboard picks its highlighted card, as
// Alt+Tab does on a desktop; and a Super key let go without another key in
// between opens (or closes) Start.
func jlxKeyUp(e *sdl.KeyboardEvent, config *Config) {
	if !jlx.active || e == nil {
		return
	}
	if jlxStoodDown() {
		return
	}
	sym := e.Keysym.Sym
	if sym == sdl.K_LALT || sym == sdl.K_RALT {
		if jlx.switcher.open && jlx.switcher.keyboard {
			jlxSwitcherPick(config, jlx.switcher.sel)
		}
		return
	}
	if sym != sdl.K_LGUI && sym != sdl.K_RGUI {
		return
	}
	if jlx.guiDown && !jlx.guiChord {
		jlxToggleStart(config)
	}
	jlx.guiDown = false
	jlx.guiChord = false
}

func jlxTextInput(e *sdl.TextInputEvent, config *Config) bool {
	if !jlx.active {
		return false
	}
	if jlxStoodDown() {
		return false
	}
	if e == nil {
		return true
	}
	if jlxViewHasInput() {
		return false
	}
	text := strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, e.GetText())
	if text == "" {
		return true
	}
	if jlx.kb.active {
		jlxKbInsert(text, config)
		return true
	}
	switch jlx.screen {
	case jlxScreenSetup:
		jlxSetupText(text, config)
	case jlxScreenLogin:
		jlxLoginText(text, config)
	default:
		if jlx.startOpen {
			// Typing in Start searches: the All apps window opens with the
			// letters already in its field, so a keyboard user never has to
			// find the field first. A lone space is not a search.
			if strings.TrimSpace(text) != "" {
				jlxOpenSearch(config, text)
			}
		} else if w := jlxInputWindow(); w != nil && !jlx.guiDown {
			jlxWinText(w, text)
		}
	}
	return true
}

// ── Pad ──────────────────────────────────────────────────────────────────

// jlxRemapPad is the accessibility remap (a11y.go): it rewrites the button of
// the event it is given and reports true for a press that must do nothing (a
// button switched off, the one-handed chord's modifier). A variable, so a
// test can remap without the Accessibility settings.
var jlxRemapPad = func(e *sdl.ControllerButtonEvent) bool { return a11yRemapEvent(e) }

// jlxPadIsMenu reports the handheld's Menu button. Its tap arrives as BACK
// with menuBackWhich; a real Back button is different and must keep behaving
// like Back. A press the app queued itself (a repeat, a control profile) is
// never Menu. It is read from the physical button, before any remap: Menu is
// the one way out of the JukaHub window on a pad.
func jlxPadIsMenu(e *sdl.ControllerButtonEvent) bool {
	synthetic := e.Which == padRepeatWhich || e.Which == inmapSynthWhich || e.Which == menuBackWhich
	return e.Button == sdl.CONTROLLER_BUTTON_GUIDE ||
		(e.Button == sdl.CONTROLLER_BUTTON_BACK && (e.Which == menuBackWhich || (!synthetic && padEventRaw == sdl.CONTROLLER_BUTTON_GUIDE)))
}

// jlxPad takes a pad button unless the JukaHub window has the focus. A
// release follows its press: one whose press went through goes through too,
// so JukaHub never sees half a press.
func jlxPad(e *sdl.ControllerButtonEvent, config *Config) bool {
	if !jlx.active {
		return false
	}
	// The dock and the screensaver answer the pad themselves: when JukaLinux
	// consumed B before them, B could not leave the idle screen while the
	// desktop was running (jukalinux.go).
	if jlxStoodDown() {
		return false
	}
	if e == nil {
		return true
	}
	b := int(e.Button)
	// A held direction's repeats (navrepeat.go) and a control profile's
	// presses are already the logical button, and have no release of their
	// own: they neither go through the remap nor change what the real
	// release does.
	queued := e.Which == padRepeatWhich || e.Which == inmapSynthWhich
	if e.Type != sdl.CONTROLLERBUTTONDOWN {
		if b < len(jlx.padPassed) && jlx.padPassed[b] {
			jlx.padPassed[b] = false
			return false
		}
		// The desktop's own release. The remap sees it as it saw the press
		// (a one-handed chord's modifier let go), and a held key stops.
		ev := *e
		if !queued && e.Which != menuBackWhich {
			jlxRemapPad(&ev)
		}
		// A pointer click the pad made with A or B ends with its release.
		if jlxPadPointerRelease(int(ev.Button)) {
			return true
		}
		jlxHoldStop(ev.Button)
		return true
	}
	menu := jlxPadIsMenu(e)
	if !menu && jlxViewHasInput() {
		// With the pointer on screen the pointer is in charge. Over the
		// JukaHub window the press belongs to JukaHub, as before; out on
		// the desktop, the shelf or another window it is the pointer's
		// click or menu, not a button in the window behind the pointer.
		if jlx.pointer.shown && !jlxPointInView(jlxPointer()) {
			switch uint8(e.Button) {
			case sdl.CONTROLLER_BUTTON_A:
				jlxPadPointerDown(0, config)
				return true
			case sdl.CONTROLLER_BUTTON_B:
				jlxPadPointerDown(1, config)
				return true
			case sdl.CONTROLLER_BUTTON_X:
				if !jlxModalOpen() {
					jlxPadPointerMenu(config)
					return true
				}
			case sdl.CONTROLLER_BUTTON_Y:
				if !jlxModalOpen() {
					jlxPadPointerMax(config)
					return true
				}
			default:
				// The D-pad takes the pointer away and goes on driving
				// JukaHub, as it did before the pointer came up.
				if _, _, ok := jlxPadDir(uint8(e.Button)); ok {
					jlxPointerHide()
				}
			}
		}
		if b < len(jlx.padPassed) && e.Which != padRepeatWhich {
			jlx.padPassed[b] = true
		}
		return false
	}
	if b < len(jlx.padPassed) && e.Which != padRepeatWhich {
		jlx.padPassed[b] = false
	}
	if menu {
		jlxPadMenu(config)
		return true
	}
	ev := *e
	if !queued && jlxRemapPad(&ev) {
		// A button Accessibility switched off, or the one-handed chord's
		// modifier: taken, and nothing happens.
		return true
	}
	jlxPadDown(&ev, config)
	return true
}

// jlxPadMenu is the Menu button: Start, everywhere on the desktop. With a
// question on screen it is "no", and it ends a move or the switcher first.
func jlxPadMenu(config *Config) {
	if jlx.notifyPanel {
		jlxNotifyPanelClose()
		PlayBackSound()
		return
	}
	if jlx.controlCenter {
		jlxControlCenterClose()
		PlayBackSound()
		return
	}
	switch {
	case jlx.pendingApp != nil:
		jlx.pendingApp = nil
		PlayBackSound()
	case jlx.adjust.win != 0:
		jlxAdjustEnd(true)
		jlxToggleStart(config)
	default:
		jlx.switcher.open = false
		jlxToggleStart(config)
	}
	frameMarkDirty()
}

// jlxPadDir is a D-pad button as a direction, or false.
func jlxPadDir(button uint8) (int32, int32, bool) {
	switch button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		return 0, -1, true
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		return 0, 1, true
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		return -1, 0, true
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		return 1, 0, true
	}
	return 0, 0, false
}

// jlxPadDown acts on one logical pad press that is the desktop's.
func jlxPadDown(e *sdl.ControllerButtonEvent, config *Config) {
	button := uint8(e.Button)
	dx, dy, isDir := jlxPadDir(button)
	if isDir && jlx.pointer.shown {
		// The D-pad takes over from the pointer: the focus is what is
		// pressed now, so the arrow steps aside.
		jlxPointerHide()
	}
	if jlx.pendingApp != nil {
		allowed := jlxNavScope()
		switch button {
		case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
			jlxMoveFocusIn(-1, 0, allowed)
		case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
			jlxMoveFocusIn(1, 0, allowed)
		case sdl.CONTROLLER_BUTTON_A:
			// A presses the highlighted button: Run, unless the highlight
			// was moved to Cancel.
			if jlx.focusID == "confirm:cancel2" {
				jlx.pendingApp = nil
				PlayBackSound()
			} else {
				jlxRunPendingApp(config)
			}
		case sdl.CONTROLLER_BUTTON_START:
			jlxRunPendingApp(config)
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_GUIDE:
			jlx.pendingApp = nil
			PlayBackSound()
		}
		frameMarkDirty()
		return
	}
	desktop := jlx.screen == jlxScreenDesktop
	// Move and Resize: the D-pad is the window's until A or B.
	if desktop && jlx.adjust.win != 0 {
		switch {
		case isDir:
			jlxAdjustStep(dx, dy)
		case button == sdl.CONTROLLER_BUTTON_Y && jlx.adjust.resize:
			jlxAdjustCornerStep(1)
		case button == sdl.CONTROLLER_BUTTON_A || button == sdl.CONTROLLER_BUTTON_START:
			jlxAdjustEnd(true)
			PlayActivateSound()
		case button == sdl.CONTROLLER_BUTTON_B || button == sdl.CONTROLLER_BUTTON_BACK:
			jlxAdjustEnd(false)
			PlayBackSound()
		}
		return
	}
	// The notification center takes the pad while it is up, before the
	// on-screen keyboard, so its rows stay reachable when a field's keyboard
	// was open when the panel was opened.
	if jlx.notifyPanel {
		switch button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			jlxMoveFocusIn(0, -1, jlxNavScope())
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			jlxMoveFocusIn(0, 1, jlxNavScope())
		case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
			jlxMoveFocusIn(-1, 0, jlxNavScope())
		case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
			jlxMoveFocusIn(1, 0, jlxNavScope())
		case sdl.CONTROLLER_BUTTON_A:
			jlxActivateFocused(config)
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			jlxNotifyPanelClose()
		case sdl.CONTROLLER_BUTTON_X:
			jlxNotifyDismissFocused(config)
		case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
			jlxNotifyScrollPage(-1)
		case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
			jlxNotifyScrollPage(1)
		}
		frameMarkDirty()
		return
	}
	// Control Center takes the pad while it is up: the D-pad walks its
	// tiles and rows, A presses, B or Select closes.
	if jlx.controlCenter {
		switch button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			jlxMoveFocusIn(0, -1, jlxNavScope())
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			jlxMoveFocusIn(0, 1, jlxNavScope())
		case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
			jlxMoveFocusIn(-1, 0, jlxNavScope())
		case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
			jlxMoveFocusIn(1, 0, jlxNavScope())
		case sdl.CONTROLLER_BUTTON_A:
			jlxActivateFocused(config)
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			jlxControlCenterClose()
		}
		frameMarkDirty()
		return
	}
	// The window switcher.
	if desktop && jlx.switcher.open {
		cols := jlxSwitcherCols(len(jlxSwitcherWindows())+1, screenWidth-4*jlxM().pad)
		switch button {
		case sdl.CONTROLLER_BUTTON_LEFTSHOULDER, sdl.CONTROLLER_BUTTON_DPAD_LEFT:
			jlxSwitcherStep(-1)
		case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER, sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
			jlxSwitcherStep(1)
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			jlxSwitcherStep(-cols)
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			jlxSwitcherStep(cols)
		case sdl.CONTROLLER_BUTTON_A, sdl.CONTROLLER_BUTTON_START:
			jlxSwitcherPick(config, jlx.switcher.sel)
		case sdl.CONTROLLER_BUTTON_X:
			jlxSwitcherCloseWindow(config)
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			jlxSwitcherClose()
			PlayBackSound()
		}
		return
	}
	// The on-screen keyboard: the D-pad walks its keys, and the buttons are
	// the keys a thumb wants most (jukalinux_keys.go). The keyboard comes
	// before the pointer's A and B, so typing never clicks the desktop.
	if jlx.kb.active && jlxKbPad(button, config) {
		return
	}
	// With the pointer on screen A and B are its left and right buttons: they
	// click, drag and open the menu of what the cursor is over, not of the
	// focused window's control. A held on a title bar or an edge drags it.
	if desktop && jlx.pointer.shown && !jlxModalOpen() {
		if button == sdl.CONTROLLER_BUTTON_A {
			jlxPadPointerDown(0, config)
			return
		}
		if button == sdl.CONTROLLER_BUTTON_B {
			jlxPadPointerDown(1, config)
			return
		}
	}
	if button == sdl.CONTROLLER_BUTTON_LEFTSHOULDER || button == sdl.CONTROLLER_BUTTON_RIGHTSHOULDER {
		step := -1
		if button == sdl.CONTROLLER_BUTTON_RIGHTSHOULDER {
			step = 1
		}
		switch {
		case jlx.startOpen:
			jlxStartPage(step > 0)
			return
		case desktop && !jlxModalOpen() && len(jlx.wins) > 0:
			jlxSwitcherOpen(step)
			return
		case desktop && !jlxModalOpen():
			jlxRotateBelt(config, step)
			return
		}
	}
	if jlx.screen == jlxScreenSetup && jlxSetupPad(e, config) {
		return
	}
	if jlx.screen == jlxScreenLogin && jlxLoginPad(e, config) {
		return
	}
	w := jlxInputWindow()
	if w != nil && jlxWinPad(w, button, config) {
		return
	}
	allowed := jlxNavScope()
	onBelt := desktop && jlx.beltOn && !jlxModalOpen() && strings.HasPrefix(jlx.focusID, "tb:")
	switch button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		jlxMoveFocusIn(0, -1, allowed)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		jlxMoveFocusIn(0, 1, allowed)
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		if onBelt {
			jlxRotateBelt(config, -1)
		} else {
			jlxMoveFocusIn(-1, 0, allowed)
		}
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		if onBelt {
			jlxRotateBelt(config, 1)
		} else {
			jlxMoveFocusIn(1, 0, allowed)
		}
	case sdl.CONTROLLER_BUTTON_A:
		jlxActivateFocused(config)
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		// Select opens the quick settings panel on the desktop; Start keeps
		// opening the start menu.
		if desktop && !jlxModalOpen() && jlxActiveWindow() == nil {
			jlxNotifyPanelToggle()
			frameMarkDirty()
		} else {
			jlxBack(config)
		}
	case sdl.CONTROLLER_BUTTON_START:
		jlxToggleStart(config)
	case sdl.CONTROLLER_BUTTON_X:
		if desktop && jlx.pointer.shown && !jlxModalOpen() && !jlx.kb.active {
			jlxPadPointerMenu(config)
		} else {
			jlxPadMenuButton(config, w)
		}
	case sdl.CONTROLLER_BUTTON_Y:
		if !desktop || jlxModalOpen() {
			break
		}
		if jlx.pointer.shown && !jlx.kb.active {
			jlxPadPointerMax(config)
		} else if w != nil {
			jlxWinToggleMax(w)
		} else {
			jlxOpenSettings(config)
		}
	}
	frameMarkDirty()
}

// jlxPadMenuButton is X, the menu button: the focused window's, the focused
// icon's or the shelf's; in Start, the menu of the app or the window the
// highlight is on, which is how a pad closes, moves or pins something without
// leaving Start.
func jlxPadMenuButton(config *Config, w *jlxWindow) {
	if jlx.screen != jlxScreenDesktop || jlx.clockOpen || jlx.quickLook.open {
		// The clock and Quick Look cards have no menu of their own.
		return
	}
	if jlx.notifyPanel {
		// X dismisses the notification the center's focus is on.
		jlxNotifyDismissFocused(config)
		return
	}
	if jlx.taskView {
		// X closes the window the overview's focus is on, as in the switcher.
		jlxTaskViewMenu(config)
		return
	}
	x, y := jlxPointer()
	if h, ok := jlxNavByID(jlx.focusID); ok {
		x, y = h.rect.X+h.rect.W/2, h.rect.Y+h.rect.H/2
	}
	if jlx.startOpen {
		if win := jlxStartWindowAt(jlx.focusID); win != nil {
			jlx.startOpen = false
			jlxWinActivate(win.id)
			jlxWinMenu(win, x, y)
			return
		}
		var n int
		if strings.HasPrefix(jlx.focusID, "start:app:") {
			n = jlxAtoi(strings.TrimPrefix(jlx.focusID, "start:app:"))
			if apps := jlxDesktopApps(config); n >= 0 && n < len(apps) {
				jlx.startOpen = false
				jlxAppMenu(config, apps[n], x, y)
			}
		}
		return
	}
	if jlxModalOpen() {
		return
	}
	switch {
	case w != nil:
		if w.kind == jlxWinLibrary && jlxHitWinID(jlx.focusID) == w.id {
			if app, ok := jlxLibraryAppAt(w, config, jlxHitName(jlx.focusID)); ok {
				jlxAppMenu(config, app, x, y)
				return
			}
		}
		frame := jlxWinFrame(w)
		jlxWinMenu(w, frame.X+2*jlxM().pad, frame.Y+jlxM().titleH)
	case strings.HasPrefix(jlx.focusID, "dapp:"):
		if app, ok := jlxDesktopAppAt(config, jlx.focusID); ok {
			jlxAppMenu(config, app, x, y)
		}
	default:
		// A top-bar control's X opens what that control opens: its menu,
		// the Control Center, the notification center or the clock card.
		if strings.HasPrefix(jlx.focusID, "gmb:") {
			switch jlx.focusID {
			case "gmb:menu":
				jlxOpenGlobalMenu(x, jlxTopBarH()+jlxS(4))
			case "gmb:title":
				if w := jlxActiveWindow(); w != nil {
					jlxWinMenu(w, x, jlxTopBarH()+jlxS(4))
				} else {
					jlxOpenGlobalMenu(x, jlxTopBarH()+jlxS(4))
				}
			case "gmb:control":
				jlxControlCenterOpen()
			case "gmb:notify":
				jlxNotifyPanelOpen()
			case "gmb:clock":
				jlxClockOpenFrom("gmb:clock")
			}
			return
		}
		if jlx.focusID == "tb:taskview" {
			jlxTaskViewOpen()
			return
		}
		if jlx.focusID == "tb:clock" {
			jlxClockOpen()
			return
		}
		if jlx.focusID == "tb:notify" {
			jlxNotifyPanelOpen()
			return
		}
		// The desktop's own menu is the pointer's: a repaired focus is always
		// on an icon or the shelf, so anything else is the shelf's menu.
		if it, ok := jlxShelfItemAt(config, jlx.focusID); ok {
			jlxShelfMenu(config, it, x, y)
		} else {
			jlxOpenTaskbarMenu(x, y)
		}
	}
}

// jlxAtoi is a small number in an id; -1 when it is not one.
func jlxAtoi(s string) int {
	if s == "" || len(s) > 6 {
		return -1
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return -1
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// ── Pointer ──────────────────────────────────────────────────────────────

// jlxAxis is L2 and R2. With the pointer on screen they are its left and
// right buttons: L2 is a real button, down while the trigger is held, so a
// window can be dragged with it. With no pointer on screen they page what the
// pad is looking at.
func jlxAxis(e *sdl.ControllerAxisEvent) bool {
	if !jlx.active || e == nil {
		return false
	}
	if jlxStoodDown() {
		return false
	}
	if e.Axis != sdl.CONTROLLER_AXIS_TRIGGERLEFT && e.Axis != sdl.CONTROLLER_AXIS_TRIGGERRIGHT {
		return true
	}
	idx := 0
	if e.Axis == sdl.CONTROLLER_AXIS_TRIGGERRIGHT {
		idx = 1
	}
	held := e.Value > 12000
	if held == jlx.triggerHeld[idx] {
		return true
	}
	// A press is input: it keeps the screen awake and the frame rate up.
	vcursorWake()
	jlx.triggerHeld[idx] = held
	if !jlx.pointer.shown {
		if held {
			dir := -1
			if idx == 1 {
				dir = 1
			}
			jlxPage(appConfig, dir)
			jlx.pageNext = time.Now().Add(350 * time.Millisecond)
		}
		frameMarkDirty()
		return true
	}
	jlx.pointer.used = time.Now()
	x, y := jlxPointer()
	if held {
		if jlxPointInView(x, y) {
			// Over the JukaHub window the trigger is that window's mouse
			// button: the press goes round through SDL like a real one.
			jlx.view.trig[idx] = true
			jlxViewPushButton(idx == 1, true)
			return true
		}
		if idx == 0 {
			vcursor.pressed = true
		}
		jlxPointerDown(x, y, idx == 1, appConfig)
		frameMarkDirty()
		return true
	}
	if jlx.view.trig[idx] {
		jlx.view.trig[idx] = false
		jlxViewPushButton(idx == 1, false)
		return true
	}
	if idx == 0 {
		vcursor.pressed = false
		jlxPointerUp(x, y)
	}
	frameMarkDirty()
	return true
}

func jlxMouseMotion(x, y int32) bool {
	if !jlx.active || jlxStoodDown() {
		return false
	}
	jlxFollowMouse(x, y)
	if jlx.drag.win != 0 {
		jlxWinDragTo(x, y)
		return true
	}
	if jlx.view.pressed[0] || jlx.view.pressed[1] || jlxPointInView(x, y) {
		return false
	}
	jlxHoverAt(x, y)
	return true
}

// jlxFollowMouse puts the pointer where a mouse event says it is. An event
// the stick's own pointer sent on to the JukaHub window comes back through
// here a pixel or two off its true place; taking that as the new place would
// throw away the fraction of a pixel a slowly pushed stick moves per frame,
// and the pointer would stall. A mouse that really moved shows the pointer.
func jlxFollowMouse(x, y int32) {
	if jlx.pointer.shown {
		px, py := jlxPointer()
		if dx, dy := px-x, py-y; dx >= -2 && dx <= 2 && dy >= -2 && dy <= 2 {
			return
		}
	}
	jlxSetCursor(float64(x), float64(y))
	jlxPointerShow()
}

func jlxMouseButton(e *sdl.MouseButtonEvent, config *Config) bool {
	if !jlx.active || jlxStoodDown() {
		return false
	}
	if e == nil {
		return true
	}
	if e.Button != sdl.BUTTON_LEFT && e.Button != sdl.BUTTON_RIGHT {
		return true
	}
	idx := 0
	if e.Button == sdl.BUTTON_RIGHT {
		idx = 1
	}
	x, y := physicalToScreen(int32(e.X), int32(e.Y))
	if e.Type == sdl.MOUSEBUTTONUP {
		if jlx.view.pressed[idx] {
			// Its press went to the JukaHub window; so does the release.
			jlx.view.pressed[idx] = false
			return false
		}
		if idx == 0 {
			vcursor.pressed = false
			jlxPointerUp(x, y)
		}
		return true
	}
	if e.Type != sdl.MOUSEBUTTONDOWN {
		return true
	}
	jlxFollowMouse(x, y)
	if jlxPointInView(x, y) {
		if v := jlxViewWindow(); v != nil && jlx.activeWin != v.id {
			jlxWinActivate(v.id)
		}
		jlx.view.pressed[idx] = true
		return false
	}
	if idx == 0 {
		vcursor.pressed = true
	}
	jlxPointerDown(x, y, idx == 1, config)
	return true
}

// jlxPadPointerDown presses the pointer's left (idx 0, pad A) or right
// (idx 1, pad B) button where the pointer is: the cursor-relative half of
// the pad, so what is under the pointer is pressed, not the focused window's
// control. Holding A and moving the stick drags a title bar or an edge.
func jlxPadPointerDown(idx int, config *Config) {
	x, y := jlxPointer()
	right := idx == 1
	jlx.pointer.clicking[idx] = true
	jlx.pointer.clickView[idx] = false
	jlx.pointer.used = time.Now()
	if jlxPointInView(x, y) {
		if v := jlxViewWindow(); v != nil && jlx.activeWin != v.id {
			jlxWinActivate(v.id)
		}
		jlx.pointer.clickView[idx] = true
		jlxViewPushButton(right, true)
		frameMarkDirty()
		return
	}
	if idx == 0 {
		vcursor.pressed = true
	}
	jlxPointerDown(x, y, right, config)
	frameMarkDirty()
}

// jlxPadPointerRelease lets go of the pointer button A (0) or B (1) was
// holding, if it was the pad that pressed it. It reports whether it did.
func jlxPadPointerRelease(button int) bool {
	idx := -1
	switch uint8(button) {
	case sdl.CONTROLLER_BUTTON_A:
		idx = 0
	case sdl.CONTROLLER_BUTTON_B:
		idx = 1
	}
	if idx < 0 || !jlx.pointer.clicking[idx] {
		return false
	}
	right := idx == 1
	jlx.pointer.clicking[idx] = false
	jlx.pointer.used = time.Now()
	if jlx.pointer.clickView[idx] {
		jlx.pointer.clickView[idx] = false
		jlxViewPushButton(right, false)
	} else {
		x, y := jlxPointer()
		if idx == 0 {
			vcursor.pressed = false
			jlxPointerUp(x, y)
		}
	}
	frameMarkDirty()
	return true
}

// jlxPadPointerMenu is X while the pointer is on screen: the menu of the
// window, icon or shelf item under the pointer, or the desktop's own menu
// over the bare desktop.
func jlxPadPointerMenu(config *Config) {
	if jlx.screen != jlxScreenDesktop || jlxModalOpen() {
		return
	}
	x, y := jlxPointer()
	h := jlxHitAt(x, y)
	if h == nil {
		jlxOpenDesktopMenu(x, y)
		return
	}
	id := h.id
	if w := jlxHitWindow(h); w != nil {
		jlxWinActivate(w.id)
		jlxWinMenu(w, x, y)
		return
	}
	if it, ok := jlxShelfItemAt(config, id); ok {
		jlxShelfMenu(config, it, x, y)
		return
	}
	if app, ok := jlxDesktopAppAt(config, id); ok {
		jlxAppMenu(config, app, x, y)
		return
	}
	switch id {
	case "gmb:menu":
		jlxOpenGlobalMenu(x, jlxTopBarH()+jlxS(4))
	case "gmb:title":
		if w := jlxActiveWindow(); w != nil {
			jlxWinMenu(w, x, jlxTopBarH()+jlxS(4))
		} else {
			jlxOpenGlobalMenu(x, jlxTopBarH()+jlxS(4))
		}
	case "gmb:control":
		jlxControlCenterOpen()
	case "gmb:notify":
		jlxNotifyPanelOpen()
	case "gmb:clock":
		jlxClockOpenFrom("gmb:clock")
	case "tb:taskview":
		jlxTaskViewOpen()
	case "tb:clock":
		jlxClockOpen()
	case "tb:notify":
		jlxNotifyPanelOpen()
	default:
		if strings.HasPrefix(id, "tb:") {
			jlxOpenTaskbarMenu(x, y)
		} else {
			jlxOpenDesktopMenu(x, y)
		}
	}
}

// jlxPadPointerMax is Y while the pointer is on screen: maximize or restore
// the window under the pointer. Over nothing (the desktop or the shelf) it
// leaves the focused window alone: the pointer is not on it.
func jlxPadPointerMax(config *Config) {
	if jlx.screen != jlxScreenDesktop || jlxModalOpen() {
		return
	}
	x, y := jlxPointer()
	w := jlxHitWindow(jlxHitAt(x, y))
	if w == nil {
		return
	}
	jlxWinActivate(w.id)
	jlxWinToggleMax(w)
}

// jlxPointerDown is a press of the pointer's button at (x, y), from a mouse
// or from L2/R2. The topmost thing there gets it: its window comes forward,
// a title bar starts a move (twice quickly: maximize), an edge or corner a
// resize, anything else is pressed.
func jlxPointerDown(x, y int32, right bool, config *Config) {
	h := jlxHitAt(x, y)
	w := jlxHitWindow(h)
	if !jlxModalOpen() && w != nil {
		jlxWinActivate(w.id)
	}
	if right {
		jlxRightClick(x, y, h, config)
		return
	}
	if h == nil {
		return
	}
	if w != nil && !jlxModalOpen() {
		switch jlxHitName(h.id) {
		case "title":
			now := time.Now()
			if jlx.titleWin == w.id && now.Sub(jlx.titleAt) < 450*time.Millisecond {
				jlx.titleWin = 0
				jlxWinToggleMax(w)
				return
			}
			jlx.titleWin, jlx.titleAt = w.id, now
			jlxWinBeginDrag(w, x, y, false)
			return
		case "grip":
			jlxWinBeginResize(w, x, y, 1, 1)
			return
		case "frame":
			return
		}
		if ex, ey, ok := jlxResizeEdge(jlxHitName(h.id)); ok {
			jlxWinBeginResize(w, x, y, ex, ey)
			return
		}
	}
	if h.focus && jlxNavScope()(h.id) {
		jlx.focusID = h.id
		jlx.navFocus = false
	}
	jlxActivateHit(h, config)
	frameMarkDirty()
}

func jlxPointerUp(x, y int32) {
	if jlx.drag.win != 0 {
		jlxWinEndDrag(x, y)
	}
}

// jlxRightClick opens the menu of what is under the pointer; inside a
// window's body it is Back, and with a menu open it closes the menu.
func jlxRightClick(x, y int32, h *jlxHit, config *Config) {
	if jlxModalOpen() || jlx.kb.active || jlx.screen != jlxScreenDesktop {
		jlxBack(config)
		return
	}
	id := ""
	if h != nil {
		id = h.id
	}
	if w := jlxHitWindow(h); w != nil {
		switch jlxHitName(id) {
		case "title", "frame", "grip", "min", "max", "close", "full":
			jlxWinMenu(w, x, y)
		default:
			if _, _, ok := jlxResizeEdge(jlxHitName(id)); ok {
				jlxWinMenu(w, x, y)
				return
			}
			// A row of All apps has the app's own menu, as its shelf icon
			// does: Open or New window, pin it, close it.
			if w.kind == jlxWinLibrary {
				if app, ok := jlxLibraryAppAt(w, config, jlxHitName(id)); ok {
					jlxAppMenu(config, app, x, y)
					return
				}
			}
			// A row of Files has the entry's own actions: Rename, Copy,
			// Cut, Paste and Delete, rather than going up a folder.
			if w.kind == jlxWinFiles {
				if entry, ok := jlxFilesEntryAtRowID(w, id); ok {
					jlx.focusID = id
					jlx.navFocus = false
					jlxFilesMenu(w, entry, x, y)
					return
				}
			}
			jlxWinBack(w, config)
		}
		return
	}
	if it, ok := jlxShelfItemAt(config, id); ok {
		jlxShelfMenu(config, it, x, y)
		return
	}
	if app, ok := jlxDesktopAppAt(config, id); ok {
		jlxAppMenu(config, app, x, y)
		return
	}
	if id == "tb:taskview" {
		jlxTaskViewOpen()
		return
	}
	if id == "tb:clock" {
		jlxClockOpen()
		return
	}
	if id == "tb:notify" {
		jlxNotifyPanelOpen()
		return
	}
	if strings.HasPrefix(id, "tb:") {
		jlxOpenTaskbarMenu(x, y)
		return
	}
	// The bare desktop has its own menu; only the shelf's own strip has the
	// shelf's.
	jlxOpenDesktopMenu(x, y)
}

// jlxHoverAt moves the focus to the control under the pointer, once per
// place: a pointer that rests on a control must not pull the focus back
// there every frame while the D-pad is moving it.
func jlxHoverAt(x, y int32) {
	h := jlxHitAt(x, y)
	if h == nil {
		return
	}
	// A hand over what a click would press; the arrow over bare desktop, a
	// window's frame and the dim behind a menu. The resize rim's arrow is set
	// once after the frame is drawn (jlxNoteResizeHover), so the topmost hit
	// decides it.
	if h.act != nil && !strings.HasSuffix(h.id, ":bg") {
		cursorNoteHover(cursorHand, h.rect)
	}
	if x == jlx.hoverX && y == jlx.hoverY {
		return
	}
	jlx.hoverX, jlx.hoverY = x, y
	if h.focus && h.id != jlx.focusID && jlxNavScope()(h.id) {
		jlx.focusID = h.id
		jlx.navFocus = false
		frameMarkDirty()
	}
}

// jlxNoteResizeHover gives the pointer its resize shape from the topmost hit
// after the frame is drawn. This is the one owner of the rim's pointer shape:
// a title button or a menu over it must keep its own pointer, and a window
// that moves under a still pointer must still show the edge it offers.
func jlxNoteResizeHover() {
	if !jlx.pointer.shown {
		return
	}
	x, y := jlxPointer()
	h := jlxHitAt(x, y)
	if h == nil {
		return
	}
	name := jlxHitName(h.id)
	if name == "grip" {
		cursorNoteHover(cursorSizeNWSE, h.rect)
		return
	}
	if ex, ey, ok := jlxResizeEdge(name); ok {
		cursorNoteHover(jlxResizeCursorShape(ex, ey), h.rect)
	}
}

func jlxWheel(dy int32, config *Config) bool {
	if !jlx.active || jlxStoodDown() {
		return false
	}
	if dy == 0 {
		return true
	}
	x, y := jlxPointer()
	if jlx.notifyPanel {
		step := 1
		if dy < 0 {
			step = -1
		}
		jlxNotifyScrollBy(step * 3)
		return true
	}
	if jlxPointInView(x, y) {
		return false
	}
	switch {
	case jlx.startOpen:
		jlxStartPage(dy < 0)
	case jlxModalOpen() || jlx.screen != jlxScreenDesktop:
	default:
		if w := jlxHitWindow(jlxHitAt(x, y)); w != nil {
			jlxWinScroll(w, -dy*3)
		}
	}
	return true
}

// ── Frame ────────────────────────────────────────────────────────────────

// jlxStickNow reads a stick as the rest of JukaHub does: calibrated, its dead
// zone taken out (stickcal.go). A variable, so a test can push one.
var jlxStickNow = func(config *Config, stick int) (float64, float64) { return stickShaped(config, stick) }

func jlxTick(config *Config) {
	if !jlx.active {
		return
	}
	now := time.Now()
	if jlx.lastTick.IsZero() {
		jlx.lastTick = now
	}
	gap := now.Sub(jlx.lastTick)
	dt := gap.Seconds()
	jlx.lastTick = now
	if dt < 0 {
		dt = 0
	}
	if dt > 0.05 {
		dt = 0.05
	}
	// A sleep, or a game that had the screen: nothing is still held.
	jlxWakeTick(gap)
	jlxPointerTick(now)
	jlxCameraTick()
	jlxBrowserTick()

	// A held D-pad repeats (navrepeat.go). The main loop only runs that from
	// a frame it draws, and a still desktop draws one frame a second, so the
	// held direction is followed here, on every turn of the loop.
	if padTickRepeatDPad() && frameRateCtrl != nil {
		frameRateCtrl.NotifyInput()
	}
	jlxHoldTick(now)

	// Left stick: the pointer. It drags the window it holds, and over the
	// JukaHub window it is that window's mouse.
	if lx, ly := jlxStickNow(config, stickLeft); math.Abs(lx) > 0.02 || math.Abs(ly) > 0.02 {
		push := math.Hypot(lx, ly)
		// Only a deliberate push brings the pointer out: a stick that drifts
		// would otherwise keep an arrow on screen, and the screen awake.
		if push > 0.3 {
			vcursorWake()
			jlxPointerShow()
		} else if jlx.pointer.shown && frameRateCtrl != nil {
			frameRateCtrl.NotifyInput()
		}
		if jlx.pointer.shown {
			speed := 1050.0 * jlxM().density
			px := vcursor.x + lx*speed*dt
			py := vcursor.y + ly*speed*dt
			if math.Abs(px-vcursor.x) > 0.01 || math.Abs(py-vcursor.y) > 0.01 {
				jlxSetCursor(px, py)
				x, y := jlxPointer()
				switch {
				case jlx.drag.win != 0:
					jlxWinDragTo(x, y)
				case jlx.view.trig[0] || jlx.view.trig[1] || jlxPointInView(x, y):
					vcursorPushMotion(false)
				}
				frameMarkDirty()
			}
		}
	}

	// Right stick: Start's pages, else the window under the pointer (or the
	// focused one) scrolls a row at a time, faster the further it is pushed.
	if _, ry := jlxStickNow(config, stickRight); math.Abs(ry) > 0.25 && jlx.screen == jlxScreenDesktop && now.After(jlx.scrollNext) {
		down := ry > 0
		switch {
		case jlx.startOpen:
			if math.Abs(ry) > 0.65 && now.After(jlx.startPageUntil) {
				jlx.startPageUntil = now.Add(420 * time.Millisecond)
				// A held stick is input: the loop must go on turning for the
				// next page.
				vcursorWake()
				jlxStartPage(down)
			}
		case jlxModalOpen():
		default:
			jlx.scrollNext = now.Add(time.Duration(170-110*math.Min(1, math.Abs(ry))) * time.Millisecond)
			vcursorWake()
			rows := int32(1)
			if !down {
				rows = -1
			}
			x, y := jlxPointer()
			if jlx.pointer.shown && jlxPointInView(x, y) {
				vcursorPushWheel(0, -rows)
			} else {
				var w *jlxWindow
				if jlx.pointer.shown {
					w = jlxHitWindow(jlxHitAt(x, y))
				}
				if w == nil {
					w = jlxActiveWindow()
				}
				if w != nil {
					jlxWinScroll(w, rows)
				}
			}
		}
	}

	// A held L2 or R2 goes on paging while no pointer is up.
	if !jlx.pointer.shown && jlx.triggerHeld[0] != jlx.triggerHeld[1] && now.After(jlx.pageNext) {
		jlx.pageNext = now.Add(250 * time.Millisecond)
		dir := -1
		if jlx.triggerHeld[1] {
			dir = 1
		}
		jlxPage(config, dir)
	}

	if jlx.pointer.shown {
		x, y := jlxPointer()
		// A drag whose release never arrived (an alarm took it, the window
		// lost the mouse) ends as soon as nothing is holding it. A drag the
		// pad's A is holding (jukalinux_input.go) is still held: no mouse
		// button is down for it.
		if jlx.drag.win != 0 && !jlx.triggerHeld[0] && !jlx.pointer.clicking[0] {
			if _, _, buttons := sdl.GetMouseState(); buttons&sdl.ButtonLMask() == 0 {
				vcursor.pressed = false
				jlxPointerUp(x, y)
			}
		}
		if jlx.drag.win == 0 && !jlxPointInView(x, y) {
			jlxHoverAt(x, y)
		}
	}

	// A notice that has run out leaves with a frame of its own.
	if jlx.notice != "" && now.After(jlx.noticeUntil) {
		jlx.notice = ""
		frameMarkDirty()
	}
	jlxOutputTick(now)
	jlxBatteryTick(now)
	jlxSessionTick(now)
	jlxIdleTick(now, frameRateCtrl.LastInput())
}

func jlxBack(config *Config) {
	switch {
	case jlx.pendingApp != nil:
		jlx.pendingApp = nil
		PlayBackSound()
	case jlx.adjust.win != 0:
		jlxAdjustEnd(false)
		PlayBackSound()
	case jlx.notifyPanel:
		jlxNotifyPanelClose()
	case jlx.controlCenter:
		jlxControlCenterClose()
	case jlx.clockOpen:
		jlxClockClose()
	case jlx.quickLook.open:
		jlxQuickLookClose()
	case jlx.taskView:
		jlxTaskViewClose()
	case jlx.switcher.open:
		jlxSwitcherClose()
		PlayBackSound()
	case jlx.menu.open:
		jlx.menu.open = false
		PlayBackSound()
	case jlx.taskbarMenu:
		jlx.taskbarMenu = false
		PlayBackSound()
	case jlx.startOpen:
		jlx.startOpen = false
		PlayBackSound()
	case jlx.kb.active:
		jlxKeyboardClose()
		PlayBackSound()
	case jlx.screen == jlxScreenSetup:
		jlxSetupBack(config)
	case jlx.screen == jlxScreenLogin:
		jlxNotice("Use “Use JukaHub” to leave, or choose a user.", false)
	default:
		// On the desktop B goes back inside the focused window (Files: up a
		// folder). It never closes a window and never falls through to Home.
		if w := jlxActiveWindow(); w != nil && jlxWinBack(w, config) {
			PlayBackSound()
		}
	}
	frameMarkDirty()
}
