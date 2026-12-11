package main

// jukalinux_input.go — who gets the pad, the keyboard and the pointer while
// the JukaLinux desktop is up.
//
// The order is always the same: a menu that is open, then the window with
// the focus, then the desktop and the shelf. The pointer (left stick, or a
// mouse) and its buttons (L2 and R2) are the desktop's own everywhere: they
// are how a window is picked, moved and resized. Every handler here reports
// whether it took the event. The one case where it does not is the JukaHub
// window having the focus: JukaHub then handles the event exactly as it
// would full screen (jukalinux_view.go).

import (
	"math"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxModalOpen reports whether one of the shell's own menus or cards is in
// front of the windows.
func jlxModalOpen() bool {
	return jlx.startOpen || jlx.taskbarMenu || jlx.menu.open || jlx.pendingApp != nil
}

// jlxInputWindow is the window that takes keys and pad buttons right now:
// the focused one, unless a menu is in front of it.
func jlxInputWindow() *jlxWindow {
	if jlx.screen != jlxScreenDesktop || jlxModalOpen() {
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
	if jlx.screen == jlxScreenDesktop {
		// Window shortcuts work whatever has the focus, the JukaHub window
		// included.
		w := jlxInputWindow()
		switch {
		case alt && sym == sdl.K_TAB:
			if shift {
				jlxWinCycle(-1)
			} else {
				jlxWinCycle(1)
			}
			return true
		case alt && sym == sdl.K_F4:
			if w != nil {
				jlxWinClose(w, config)
			}
			return true
		case gui && sym == sdl.K_d:
			jlxShowDesktop()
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
	if sym == sdl.K_F2 {
		jlxToggleTheme(config)
		return true
	}
	switch jlx.screen {
	case jlxScreenSetup:
		return jlxSetupKey(e, config)
	case jlxScreenLogin:
		return jlxLoginKey(e, config)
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

// jlxKeyUp sees key releases for one thing: a Super key let go without
// another key in between opens (or closes) Start, as on a desktop.
func jlxKeyUp(e *sdl.KeyboardEvent, config *Config) {
	if !jlx.active || e == nil {
		return
	}
	if e.Keysym.Sym != sdl.K_LGUI && e.Keysym.Sym != sdl.K_RGUI {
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
		if w := jlxInputWindow(); w != nil && !jlx.guiDown {
			jlxWinText(w, text)
		}
	}
	return true
}

// ── Pad ──────────────────────────────────────────────────────────────────

// jlxPad takes a pad button unless the JukaHub window has the focus. A
// release follows its press: one whose press went through goes through too,
// so JukaHub never sees half a press.
func jlxPad(e *sdl.ControllerButtonEvent, config *Config) bool {
	if !jlx.active {
		return false
	}
	if e == nil {
		return true
	}
	b := int(e.Button)
	if e.Type != sdl.CONTROLLERBUTTONDOWN {
		if b < len(jlx.padPassed) && jlx.padPassed[b] {
			jlx.padPassed[b] = false
			return false
		}
		return true
	}
	taken := jlxPadDown(e, config)
	// A held direction's repeats (navrepeat.go) are presses without a
	// release of their own: they must not change what the real release does.
	if b < len(jlx.padPassed) && e.Which != padRepeatWhich {
		jlx.padPassed[b] = !taken
	}
	return taken
}

func jlxPadDown(e *sdl.ControllerButtonEvent, config *Config) bool {
	if jlx.pendingApp != nil {
		allowed := jlxNavScope()
		switch e.Button {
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
		return true
	}
	// The handheld's Menu tap arrives as BACK with menuBackWhich; a real
	// Back button is different and must keep behaving like Back. A press the
	// app queued itself (a repeat, a control profile) is never Menu.
	synthetic := e.Which == padRepeatWhich || e.Which == inmapSynthWhich || e.Which == menuBackWhich
	menu := e.Button == sdl.CONTROLLER_BUTTON_GUIDE ||
		(e.Button == sdl.CONTROLLER_BUTTON_BACK && (e.Which == menuBackWhich || (!synthetic && padEventRaw == sdl.CONTROLLER_BUTTON_GUIDE)))
	if menu {
		// Menu is the desktop's own key everywhere, the JukaHub window
		// included: it is the way out of that window on a pad.
		jlxToggleStart(config)
		return true
	}
	if jlxViewHasInput() {
		return false
	}
	desktop := jlx.screen == jlxScreenDesktop
	if e.Button == sdl.CONTROLLER_BUTTON_LEFTSHOULDER || e.Button == sdl.CONTROLLER_BUTTON_RIGHTSHOULDER {
		step := -1
		if e.Button == sdl.CONTROLLER_BUTTON_RIGHTSHOULDER {
			step = 1
		}
		switch {
		case jlx.startOpen:
			jlxStartPage(step > 0)
			return true
		case desktop && !jlxModalOpen() && !jlx.kb.active && len(jlx.wins) > 0:
			jlxWinCycle(step)
			return true
		case desktop && !jlxModalOpen() && !jlx.kb.active:
			jlxRotateBelt(config, step)
			return true
		}
	}
	if jlx.screen == jlxScreenSetup && jlxSetupPad(e, config) {
		return true
	}
	if jlx.screen == jlxScreenLogin && jlxLoginPad(e, config) {
		return true
	}
	var w *jlxWindow
	if !jlx.kb.active {
		w = jlxInputWindow()
	}
	if w != nil && jlxWinPad(w, uint8(e.Button), config) {
		return true
	}
	allowed := jlxNavScope()
	onBelt := desktop && jlx.beltOn && !jlxModalOpen() && strings.HasPrefix(jlx.focusID, "tb:")
	switch e.Button {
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
		if jlx.kb.active && !strings.HasPrefix(jlx.focusID, "kbk:") {
			return true
		}
		jlxActivateFocused(config)
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		jlxBack(config)
	case sdl.CONTROLLER_BUTTON_START:
		jlxToggleStart(config)
	case sdl.CONTROLLER_BUTTON_X:
		// X is the menu button: the focused window's, the focused icon's,
		// or the shelf's.
		if !desktop || jlxModalOpen() || jlx.kb.active {
			break
		}
		x, y := jlxPointer()
		if h, ok := jlxNavByID(jlx.focusID); ok {
			x, y = h.rect.X+h.rect.W/2, h.rect.Y+h.rect.H/2
		}
		switch {
		case w != nil:
			frame := jlxWinFrame(w)
			jlxWinMenu(w, frame.X+24, frame.Y+jlxTitleH)
		case strings.HasPrefix(jlx.focusID, "dapp:"):
			if app, ok := jlxDesktopAppAt(config, jlx.focusID); ok {
				jlxAppMenu(config, app, x, y)
			}
		default:
			if it, ok := jlxShelfItemAt(config, jlx.focusID); ok {
				jlxAppMenu(config, it.app, x, y)
			} else {
				jlxOpenTaskbarMenu(x, y)
			}
		}
	case sdl.CONTROLLER_BUTTON_Y:
		if !desktop || jlxModalOpen() || jlx.kb.active {
			break
		}
		if w != nil {
			jlxWinToggleMax(w)
		} else {
			jlxOpenSettings(config)
		}
	}
	return true
}

// ── Pointer ──────────────────────────────────────────────────────────────

// jlxAxis is L2 and R2: the pointer's left and right buttons. L2 is a real
// button, down while the trigger is held, so a window can be dragged with it.
func jlxAxis(e *sdl.ControllerAxisEvent) bool {
	if !jlx.active || e == nil {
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
	if held != jlx.triggerHeld[idx] {
		// A click is input: it keeps the screen awake and the frame rate up.
		vcursorWake()
	}
	x, y := jlxPointer()
	if held && !jlx.triggerHeld[idx] {
		jlx.triggerHeld[idx] = true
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
	}
	if !held && jlx.triggerHeld[idx] {
		jlx.triggerHeld[idx] = false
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
	}
	return true
}

func jlxMouseMotion(x, y int32) bool {
	if !jlx.active {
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
// and the pointer would stall.
func jlxFollowMouse(x, y int32) {
	px, py := jlxPointer()
	if dx, dy := px-x, py-y; dx >= -2 && dx <= 2 && dy >= -2 && dy <= 2 {
		return
	}
	jlxSetCursor(float64(x), float64(y))
}

func jlxMouseButton(e *sdl.MouseButtonEvent, config *Config) bool {
	if !jlx.active {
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

// jlxPointerDown is a press of the pointer's button at (x, y), from a mouse
// or from L2/R2. The topmost thing there gets it: its window comes forward,
// a title bar starts a move (twice quickly: maximize), a corner a resize,
// anything else is pressed.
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
			jlxWinBeginDrag(w, x, y, true)
			return
		case "frame":
			return
		}
	}
	if h.focus && jlxNavScope()(h.id) {
		jlx.focusID = h.id
		jlx.navFocus = false
	}
	jlxActivateHit(h, config)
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
			jlxWinBack(w, config)
		}
		return
	}
	if it, ok := jlxShelfItemAt(config, id); ok {
		jlxAppMenu(config, it.app, x, y)
		return
	}
	if app, ok := jlxDesktopAppAt(config, id); ok {
		jlxAppMenu(config, app, x, y)
		return
	}
	jlxOpenTaskbarMenu(x, y)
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
	// window's frame and the dim behind a menu.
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
	}
}

func jlxWheel(dy int32, config *Config) bool {
	if !jlx.active {
		return false
	}
	if dy == 0 {
		return true
	}
	x, y := jlxPointer()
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

func jlxTick(config *Config) {
	if !jlx.active {
		return
	}
	now := time.Now()
	if jlx.lastTick.IsZero() {
		jlx.lastTick = now
	}
	dt := now.Sub(jlx.lastTick).Seconds()
	jlx.lastTick = now
	if dt < 0 {
		dt = 0
	}
	if dt > 0.05 {
		dt = 0.05
	}
	vcursor.active = true
	vcursor.dozing = false

	// Left stick: the pointer. It drags the window it holds, and over the
	// JukaHub window it is that window's mouse.
	if lx, ly := stickShaped(config, stickLeft); math.Abs(lx) > 0.02 || math.Abs(ly) > 0.02 {
		speed := 1050.0
		px := vcursor.x + lx*speed*dt
		py := vcursor.y + ly*speed*dt
		if math.Abs(px-vcursor.x) > 0.01 || math.Abs(py-vcursor.y) > 0.01 {
			// Moving the pointer is input: the screensaver stays away and
			// the loop keeps its active frame rate. Only a deliberate push
			// counts, or a stick that drifts would keep the screen on.
			if math.Hypot(lx, ly) > 0.3 {
				vcursorWake()
			} else if frameRateCtrl != nil {
				frameRateCtrl.NotifyInput()
			}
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

	// Right stick: Start's pages, else the window under the pointer (or the
	// focused one) scrolls a row at a time, faster the further it is pushed.
	if _, ry := stickShaped(config, stickRight); math.Abs(ry) > 0.25 && jlx.screen == jlxScreenDesktop && now.After(jlx.scrollNext) {
		down := ry > 0
		switch {
		case jlx.startOpen:
			if math.Abs(ry) > 0.65 && now.After(jlx.startPageUntil) {
				jlx.startPageUntil = now.Add(420 * time.Millisecond)
				jlxStartPage(down)
			}
		case jlxModalOpen():
		default:
			jlx.scrollNext = now.Add(time.Duration(170-110*math.Min(1, math.Abs(ry))) * time.Millisecond)
			vcursorWake()
			x, y := jlxPointer()
			rows := int32(1)
			if !down {
				rows = -1
			}
			if jlxPointInView(x, y) {
				vcursorPushWheel(0, -rows)
			} else {
				w := jlxHitWindow(jlxHitAt(x, y))
				if w == nil {
					w = jlxActiveWindow()
				}
				if w != nil {
					jlxWinScroll(w, rows)
				}
			}
		}
	}

	x, y := jlxPointer()
	// A drag whose release never arrived (an alarm took it, the window lost
	// the mouse) ends as soon as nothing is holding it.
	if jlx.drag.win != 0 && !jlx.triggerHeld[0] {
		if _, _, buttons := sdl.GetMouseState(); buttons&sdl.ButtonLMask() == 0 {
			vcursor.pressed = false
			jlxPointerUp(x, y)
		}
	}
	if jlx.drag.win == 0 && !jlxPointInView(x, y) {
		jlxHoverAt(x, y)
	}
}

func jlxBack(config *Config) {
	switch {
	case jlx.pendingApp != nil:
		jlx.pendingApp = nil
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
}
