package main

// jukalinux_pad.go — what a pad needs that a mouse never did.
//
// The desktop was written for a pointer: a window was moved and resized by
// dragging it, the next window was found by clicking it, and the pointer was
// the left stick. A Brick and a Hammer have no sticks, and on the handhelds
// that do have them a stick is a slow way to press a button. So:
//
//   - the pointer is drawn only while something moves it (a stick, a mouse).
//     It is never drawn on a handheld without sticks, and it goes away when
//     the D-pad takes over or after pointerIdleHide;
//   - L1 and R1 open the window switcher: one large card per window and one
//     for the desktop. L1/R1 or the D-pad move, A opens, X closes a window;
//   - the window menu (X) has Move and Resize: the D-pad moves or sizes the
//     window a step at a time, A keeps the result, B puts it back;
//   - with no pointer on screen, L2 and R2 page what the focused window shows
//     (a terminal's scrollback, a list, the editor): the job the right stick
//     does where there is one.
//
// A held key that repeats (X is Backspace on the keyboard) and the state a
// sleep can leave stuck are here too.

import (
	"fmt"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxPointerState is whether the pointer is on screen.
type jlxPointerState struct {
	shown bool
	used  time.Time // the last time a stick or a mouse moved or pressed it
	// woke: the device was inside its just-woke window on the last tick.
	woke bool
	// clicking: A or B is holding the pointer's left or right button down
	// (0 left, 1 right); clickView: that click went to the JukaHub window.
	clicking  [2]bool
	clickView [2]bool
}

// jlxSwitcher is the window switcher: sel counts the windows from the one
// used last, and one past them is the desktop. keyboard is true while Alt+Tab
// drives it: letting go of Alt then picks the highlighted card.
type jlxSwitcher struct {
	open     bool
	sel      int
	keyboard bool
}

// jlxAdjust is a window being moved or sized with the D-pad; from is where
// it was, for B.
type jlxAdjust struct {
	win    int
	resize bool
	from   sdl.Rect
	// edgeX/edgeY are the edges a resize pulls: -1 left/top, +1 right/bottom.
	// They start at the lower-right corner; Y or Tab turns them round.
	edgeX int32
	edgeY int32
}

// jlxHold is a pad button held on the keyboard that repeats.
type jlxHold struct {
	on     bool
	button uint8
	next   time.Time
}

// ── The pointer ──────────────────────────────────────────────────────────

// jlxPointerShow puts the pointer on screen: a stick or a mouse just moved it.
func jlxPointerShow() {
	if !jlx.pointer.shown {
		frameMarkDirty()
	}
	jlx.pointer.shown = true
	jlx.pointer.used = time.Now()
	vcursor.active = true
	vcursor.dozing = false
}

// jlxPointerHide takes the pointer off screen. What it was pressing is let
// go: nothing can be dragged by a pointer nobody sees.
func jlxPointerHide() {
	if jlx.pointer.shown {
		frameMarkDirty()
	}
	jlxPointerReleasePadClicks()
	jlx.pointer.shown = false
	vcursor.active = false
	vcursor.pressed = false
	cursorHoverShape = cursorArrow
	if jlx.drag.win != 0 {
		jlx.drag = jlxDrag{}
	}
}

// jlxPointerReleasePadClicks lets go of the pointer buttons the pad was
// holding (A or B): a JukaHub window click gets its release, and a desktop
// drag is forgotten (jukalinux_pad.go).
func jlxPointerReleasePadClicks() {
	for idx := range jlx.pointer.clicking {
		if !jlx.pointer.clicking[idx] {
			continue
		}
		jlx.pointer.clicking[idx] = false
		if jlx.pointer.clickView[idx] {
			jlx.pointer.clickView[idx] = false
			jlxViewPushButton(idx == 1, false)
		}
		if idx == 0 {
			vcursor.pressed = false
		}
	}
}

// jlxPointerTick hides a pointer nobody has touched for pointerIdleHide, the
// time JukaHub's own pointer and a real mouse's cursor are given.
func jlxPointerTick(now time.Time) {
	vcursor.active = jlx.pointer.shown
	vcursor.dozing = false
	if !jlx.pointer.shown || jlx.drag.win != 0 || jlx.triggerHeld[0] || jlx.triggerHeld[1] ||
		jlx.pointer.clicking[0] || jlx.pointer.clicking[1] {
		return
	}
	if now.Sub(jlx.pointer.used) > pointerIdleHide {
		jlxPointerHide()
	}
}

// jlxInputReset forgets everything that is "held": a trigger, a drag, a
// repeating key, a Super key, a button whose release belongs to JukaHub. It
// runs when the desktop opens and closes, and when the main loop was away —
// a sleep drops the events of the buttons let go during it, and without this
// a trigger pressed at the moment of sleeping stayed pressed after the wake,
// dragging the window under it.
func jlxInputReset() {
	jlx.drag = jlxDrag{}
	jlx.triggerHeld = [2]bool{}
	jlx.hold = jlxHold{}
	jlx.guiDown, jlx.guiChord = false, false
	jlx.padPassed = [32]bool{}
	jlx.titleWin = 0
	jlxPointerReleasePadClicks()
	vcursor.pressed = false
	for i := range jlx.view.trig {
		if jlx.view.trig[i] {
			// The JukaHub window was holding this trigger as a mouse button.
			jlx.view.trig[i] = false
			jlxViewPushButton(i == 1, false)
		}
	}
}

// jlxWakeTick resets the held state when the device has just woken or the
// loop stood still for longer than a frame ever takes (a sleep, a game that
// had the screen). gap is the time since the previous tick.
func jlxWakeTick(gap time.Duration) {
	woke := powerSleepJustWoke(3 * time.Second)
	if (woke && !jlx.pointer.woke) || gap > 2*time.Second {
		jlxInputReset()
		// The pointer comes back where it was, when a stick asks for it.
		jlxPointerHide()
		frameMarkDirty()
	}
	jlx.pointer.woke = woke
}

// ── A key that repeats ───────────────────────────────────────────────────

func jlxHoldStart(button uint8) {
	jlx.hold = jlxHold{on: true, button: button, next: time.Now().Add(time.Duration(a11yRepeatDelayMs()) * time.Millisecond)}
}

func jlxHoldStop(button uint8) {
	if jlx.hold.on && jlx.hold.button == button {
		jlx.hold = jlxHold{}
	}
}

// jlxHoldTick repeats the held key: X, the keyboard's Backspace.
func jlxHoldTick(now time.Time) {
	if !jlx.hold.on {
		return
	}
	if !jlx.kb.active {
		jlx.hold = jlxHold{}
		return
	}
	if now.Before(jlx.hold.next) {
		return
	}
	jlx.hold.next = now.Add(time.Duration(a11yRepeatRateMs()) * time.Millisecond)
	jlxKbBackspace()
}

// ── Paging without a stick ───────────────────────────────────────────────

// jlxPage scrolls what the pad is looking at by a page: Start's pages, else
// the focused window. dir is -1 for back and up, 1 for on and down.
func jlxPage(config *Config, dir int) {
	switch {
	case jlx.screen != jlxScreenDesktop || jlx.switcher.open || jlx.menu.open || jlx.taskbarMenu || jlx.pendingApp != nil:
	case jlx.startOpen:
		jlxStartPage(dir > 0)
	case jlx.kb.active:
		// On the keyboard L2 is Tab, as in JukaHub's own Terminal.
		if w := jlxActiveWindow(); dir < 0 && w != nil && w.kind == jlxWinTerm && jlx.kb.target == "win" {
			jlxTermComplete(w.term)
		}
	default:
		if w := jlxActiveWindow(); w != nil {
			jlxWinPage(w, dir)
		}
	}
}

// ── The window switcher ──────────────────────────────────────────────────

// jlxSwitcherWindows is the windows as the switcher shows them: the one used
// last first.
func jlxSwitcherWindows() []*jlxWindow {
	out := make([]*jlxWindow, 0, len(jlx.wins))
	for i := len(jlx.wins) - 1; i >= 0; i-- {
		if jlx.wins[i].workspace == jlx.workspace {
			out = append(out, jlx.wins[i])
		}
	}
	return out
}

// jlxSwitcherOpen shows the switcher with the next window (step 1) or the
// last card (step -1) highlighted; step 0 highlights the window in front. It
// reports false when there is nothing to switch between.
func jlxSwitcherOpen(step int) bool {
	n := len(jlxSwitcherWindows())
	sel := 0
	if jlxActiveWindow() != nil {
		// The window in front is card 0: the first step goes past it.
		sel = jlxWrapIndex(step, n+1)
	}
	return jlxSwitcherOpenAt(sel, false)
}

// jlxSwitcherOpenKeyboard starts the switcher from Alt+Tab: forward highlights
// the window used before this one (or the first window with the desktop in
// front), backwards the oldest window. It stays open until Alt is let go or a
// card is picked; Esc or B cancels it without moving the focus.
func jlxSwitcherOpenKeyboard(back bool) bool {
	n := len(jlxSwitcherWindows())
	sel := 0
	switch {
	case n == 0:
		return false
	case back:
		// Skip the desktop card: Shift+Alt+Tab goes to the other window, not
		// to the desktop, unless there is only the one window in front.
		if jlxActiveWindow() != nil && n <= 1 {
			sel = 0
		} else {
			sel = n - 1
		}
	case jlxActiveWindow() != nil:
		sel = 1
	}
	return jlxSwitcherOpenAt(sel, true)
}

// jlxSwitcherOpenAt opens the switcher on card sel and closes the other
// cards and menus. keyboard marks it as driven by Alt+Tab.
func jlxSwitcherOpenAt(sel int, keyboard bool) bool {
	n := len(jlxSwitcherWindows())
	if n == 0 || jlx.screen != jlxScreenDesktop || jlx.taskView {
		return false
	}
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	jlx.notifyPanel = false
	jlx.controlCenter = false
	jlxAdjustEnd(false)
	jlxWinKeepFocus()
	jlxWinDropKeyboard()
	sel = jlxWrapIndex(sel, n+1)
	jlx.switcher = jlxSwitcher{open: true, sel: sel, keyboard: keyboard}
	jlx.focusID = fmt.Sprintf("sw:%d", sel)
	jlx.navFocus = true
	PlayToggleSound()
	frameMarkDirty()
	return true
}

func jlxSwitcherClose() {
	if !jlx.switcher.open {
		return
	}
	jlx.switcher.open = false
	jlx.focusID = ""
	if w := jlxActiveWindow(); w != nil {
		jlx.focusID = w.focus
	}
	frameMarkDirty()
}

// jlxSwitcherStep moves the highlight; it wraps round both ends.
func jlxSwitcherStep(delta int) {
	n := len(jlxSwitcherWindows()) + 1
	jlx.switcher.sel = jlxWrapIndex(jlx.switcher.sel+delta, n)
	jlx.focusID = fmt.Sprintf("sw:%d", jlx.switcher.sel)
	jlx.navFocus = true
	PlayNavSound()
	frameMarkDirty()
}

// jlxSwitcherPick opens the highlighted card: its window comes forward, or,
// for the desktop's card, every window steps aside.
func jlxSwitcherPick(config *Config, sel int) {
	wins := jlxSwitcherWindows()
	jlx.switcher.open = false
	if sel >= 0 && sel < len(wins) {
		jlxWinActivate(wins[sel].id)
		jlx.focusID = wins[sel].focus
	} else {
		jlxShowDesktopOnly()
	}
	PlayActivateSound()
	frameMarkDirty()
}

// jlxSwitcherCloseWindow closes the highlighted window. The switcher stays
// open on what is left, and goes when nothing is.
func jlxSwitcherCloseWindow(config *Config) {
	wins := jlxSwitcherWindows()
	sel := jlx.switcher.sel
	if sel < 0 || sel >= len(wins) {
		return
	}
	jlxWinClose(wins[sel], config)
	n := len(jlxSwitcherWindows())
	if n == 0 {
		jlx.switcher.open = false
		jlx.focusID = ""
		return
	}
	if jlx.switcher.sel > n {
		jlx.switcher.sel = n
	}
	jlx.focusID = fmt.Sprintf("sw:%d", jlx.switcher.sel)
}

// jlxSwitcherCols is how many cards one row of the switcher holds.
func jlxSwitcherCols(count int, width int32) int {
	m := jlxM()
	cols := int((width + m.gap) / (jlxS(220) + m.gap))
	if cols < 1 {
		cols = 1
	}
	if cols > 4 {
		cols = 4
	}
	if cols > count {
		cols = count
	}
	return cols
}

// jlxWindowState is one line about a window, for its switcher card. Where
// the window sits comes after its running or focus state.
func jlxWindowState(w *jlxWindow) string {
	state := ""
	switch {
	case w.kind == jlxWinTerm && w.term != nil && w.term.running():
		state = "Running a command"
	case w.kind == jlxWinEdit && w.edit != nil && w.edit.dirty:
		state = "Unsaved changes"
	case w.minimized:
		state = "Minimized"
	case jlx.activeWin == w.id:
		state = "In front"
	}
	if w.minimized {
		return state
	}
	if place := jlxWindowPlaceWord(w); place != "" {
		if state != "" {
			return state + " · " + place
		}
		return place
	}
	return state
}

func jlxDrawSwitcher(r *sdl.Renderer, config *Config, L jlxPalette) {
	m := jlxM()
	// Dark enough that what is behind does not read through the cards.
	jlxSetColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 215})
	_ = r.FillRect(&sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight})
	jlxAddHit("sw:bg", sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}, false, func(*Config) { jlxSwitcherClose() })

	wins := jlxSwitcherWindows()
	count := len(wins) + 1
	if jlx.switcher.sel >= count {
		jlx.switcher.sel = count - 1
	}
	inset := 2 * m.pad
	hintH := jlxHintPillH() + m.pad
	headH := m.lineH[jlxRoleHeading] + m.gap
	availW := screenWidth - 2*inset
	availH := screenHeight - 2*inset - headH - hintH
	cols := jlxSwitcherCols(count, availW)
	iconSize := jlxS(40)
	cardH := 2*m.pad + iconSize + m.gap + m.lineH[jlxRoleBody] + m.lineH[jlxRoleCaption]
	cardW := (availW - int32(cols-1)*m.gap) / int32(cols)
	if max := jlxS(340); cardW > max {
		cardW = max
	}
	rows := (count + cols - 1) / cols
	visible := int((availH + m.gap) / (cardH + m.gap))
	if visible < 1 {
		visible = 1
	}
	if visible > rows {
		visible = rows
	}
	// The row of the highlighted card stays in view.
	firstRow := jlx.switcher.sel/cols - visible/2
	if firstRow > rows-visible {
		firstRow = rows - visible
	}
	if firstRow < 0 {
		firstRow = 0
	}
	gridW := int32(cols)*cardW + int32(cols-1)*m.gap
	gridH := int32(visible)*cardH + int32(visible-1)*m.gap
	x0 := (screenWidth - gridW) / 2
	y0 := inset + headH + (availH-gridH)/2
	jlxText(r, config, "heading", "Windows", L.ink, x0, y0-headH)
	if rows > visible {
		more := fmt.Sprintf("%d / %d", jlx.switcher.sel+1, count)
		jlxTextRaw(r, config, "caption", more, L.muted, x0+gridW-jlxTextWidthRaw(config, "caption", more), jlxMidY(y0-headH, m.lineH[jlxRoleHeading], "caption"))
	}
	fill := L.surface
	fill.A = 255
	for i := firstRow * cols; i < count && i < (firstRow+visible)*cols; i++ {
		col, row := int32(i%cols), int32(i/cols-firstRow)
		rect := sdl.Rect{X: x0 + col*(cardW+m.gap), Y: y0 + row*(cardH+m.gap), W: cardW, H: cardH}
		id := fmt.Sprintf("sw:%d", i)
		border := L.border
		if jlx.switcher.sel == i {
			border = L.accent
		}
		jlxPanel(r, rect, jlxS(14), fill, border)
		if jlx.switcher.sel == i {
			// A second ring: on a small panel the border alone is easy to miss.
			jlxPanel(r, sdl.Rect{X: rect.X + 2, Y: rect.Y + 2, W: rect.W - 4, H: rect.H - 4}, jlxS(12), L.raised, L.accent)
		}
		icon, title, state, raw := "grid", "Desktop", "Every window steps aside", false
		if i < len(wins) {
			w := wins[i]
			icon, title, state, raw = w.icon, w.title, jlxWindowState(w), true
		}
		iconDraw(r, icon, sdl.Rect{X: rect.X + m.pad, Y: rect.Y + m.pad, W: iconSize, H: iconSize}, L.ink)
		ty := rect.Y + m.pad + iconSize + m.gap
		room := rect.W - 2*m.pad
		if raw {
			jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", title, room), L.ink, rect.X+m.pad, ty)
		} else {
			jlxText(r, config, "body", jlxTruncate(config, "body", title, room), L.ink, rect.X+m.pad, ty)
		}
		if state != "" {
			jlxText(r, config, "caption", jlxTruncate(config, "caption", state, room), L.muted, rect.X+m.pad, ty+m.lineH[jlxRoleBody])
		}
		n := i
		jlxAddHit(id, rect, true, func(c *Config) { jlxSwitcherPick(c, n) })
	}
	var hints []FooterHint
	if jlx.switcher.keyboard {
		hints = []FooterHint{{"Tab / Shift+Tab", "Next / back"}, {"Alt release", "Open"}, {"Esc", "Cancel"}}
		if jlx.switcher.sel < len(wins) {
			hints = append(hints, FooterHint{"Del", "Close window"})
		}
	} else {
		hints = []FooterHint{{"L1/R1 / Tab", "Next"}, {"A", "Open"}}
		if jlx.switcher.sel < len(wins) {
			hints = append(hints, FooterHint{"X / Del", "Close window"})
		}
		hints = append(hints, FooterHint{"B", "Back"})
	}
	jlxDrawHintPill(r, config, L, screenWidth/2, screenHeight-inset-jlxHintPillH(), screenWidth-2*inset, hints...)
}

// jlxShowDesktopOnly minimizes every window and gives the focus to the
// desktop's icons and the shelf. Unlike jlxShowDesktop it never brings the
// windows back: that is what picking one of them is for.
func jlxShowDesktopOnly() {
	jlxWinKeepFocus()
	jlxWinDropKeyboard()
	for _, w := range jlx.wins {
		w.minimized = true
	}
	jlx.activeWin = 0
	jlx.focusID = ""
	frameMarkDirty()
}

// ── Move and Resize ──────────────────────────────────────────────────────

// jlxAdjustBegin starts moving (or sizing) a window with the D-pad. A
// maximized or snapped window first takes its own size back: there is
// nothing to move while it fills its edge.
func jlxAdjustBegin(w *jlxWindow, resize bool) {
	if w == nil {
		return
	}
	jlx.menu.open = false
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.switcher.open = false
	jlxWinDropKeyboard()
	jlxWinActivate(w.id)
	area := jlxWorkArea()
	jlxWinRestoreForAdjust(w, area)
	w.rect = jlxWinClamp(w.rect, w, area)
	a := jlxAdjust{win: w.id, resize: resize, from: w.rect}
	if resize {
		a.edgeX, a.edgeY = 1, 1
	}
	jlx.adjust = a
	PlayToggleSound()
	frameMarkDirty()
}

// jlxAdjustStep moves the window, or its lower right corner, one step.
func jlxAdjustStep(dx, dy int32) {
	w := jlxWinByID(jlx.adjust.win)
	if w == nil {
		jlx.adjust = jlxAdjust{}
		return
	}
	step := jlxS(24)
	area := jlxWorkArea()
	if jlx.adjust.resize {
		ex, ey := jlxAdjustEdges(jlx.adjust)
		if jlxWinResizeStep(w, dx, dy, ex, ey) {
			PlayNavSound()
		}
		frameMarkDirty()
		return
	}
	rect := w.rect
	rect.X += dx * step
	rect.Y += dy * step
	rect.X = jlxClamp(rect.X, area.X, area.X+area.W-rect.W)
	rect.Y = jlxClamp(rect.Y, area.Y, area.Y+area.H-rect.H)
	rect = jlxWinClamp(rect, w, area)
	if rect != w.rect {
		w.rect = rect
		PlayNavSound()
	}
	frameMarkDirty()
}

// jlxAdjustEdges is the corner a Resize mode pulls. A zero pair is the
// lower-right corner, so an old jlxAdjust value still resizes as it did.
func jlxAdjustEdges(a jlxAdjust) (int32, int32) {
	if a.edgeX == 0 && a.edgeY == 0 {
		return 1, 1
	}
	return a.edgeX, a.edgeY
}

// jlxAdjustCornerStep turns the pulled corner clockwise (dir 1) or
// anticlockwise (dir -1): lower right, lower left, upper left, upper right.
func jlxAdjustCornerStep(dir int32) {
	if jlx.adjust.win == 0 || !jlx.adjust.resize {
		return
	}
	ex, ey := jlxAdjustEdges(jlx.adjust)
	var corners [][2]int32
	for _, spec := range jlxResizeEdgeSpecs {
		if spec.corner != "" {
			corners = append(corners, [2]int32{spec.ex, spec.ey})
		}
	}
	if len(corners) == 0 {
		return
	}
	idx := 0
	for i, c := range corners {
		if c[0] == ex && c[1] == ey {
			idx = i
			break
		}
	}
	idx = (idx + int(dir)) % len(corners)
	if idx < 0 {
		idx += len(corners)
	}
	jlx.adjust.edgeX, jlx.adjust.edgeY = corners[idx][0], corners[idx][1]
	PlayNavSound()
	frameMarkDirty()
}

// jlxAdjustCornerName is the corner's two letters for the hint strip.
func jlxAdjustCornerName(ex, ey int32) string {
	if spec, ok := jlxResizeEdgeSpecForDirection(ex, ey); ok && spec.corner != "" {
		return spec.corner
	}
	return "SE"
}

// jlxAdjustEnd leaves the mode: keep says whether the window stays where the
// D-pad put it.
func jlxAdjustEnd(keep bool) {
	if jlx.adjust.win == 0 {
		return
	}
	if w := jlxWinByID(jlx.adjust.win); w != nil && !keep {
		w.rect = jlx.adjust.from
	}
	jlx.adjust = jlxAdjust{}
	frameMarkDirty()
}

// jlxAdjustHints is the Move/Resize strip in the keys the player is using:
// mouse and keyboard players get arrows, Tab, Enter and Esc, and a pad gets
// the D-pad, Y (Resize corner only), A and B.
func jlxAdjustHints(resize bool, ex, ey int32) []FooterHint {
	if hintsUseKeyboard() {
		if resize {
			return []FooterHint{{"Arrows", "Resize " + jlxAdjustCornerName(ex, ey)}, {"Tab", "Corner"}, {"Enter", "Done"}, {"Esc", "Cancel"}}
		}
		return []FooterHint{{"Arrows", "Move"}, {"Enter", "Done"}, {"Esc", "Cancel"}}
	}
	if resize {
		return []FooterHint{{"D-pad", "Resize " + jlxAdjustCornerName(ex, ey)}, {"Y", "Corner"}, {"A", "Done"}, {"B", "Cancel"}}
	}
	return []FooterHint{{"D-pad", "Move"}, {"A", "Done"}, {"B", "Cancel"}}
}

// jlxDrawAdjust outlines the window being moved and says which buttons do
// what, in a strip that stays clear of the window where it can.
func jlxDrawAdjust(r *sdl.Renderer, config *Config, L jlxPalette) {
	w := jlxWinByID(jlx.adjust.win)
	if w == nil || w.minimized {
		jlx.adjust = jlxAdjust{}
		return
	}
	m := jlxM()
	frame := jlxWinFrame(w)
	edge := m.border + 1
	jlxSetColor(r, L.accent)
	for _, side := range []sdl.Rect{
		{X: frame.X - edge, Y: frame.Y - edge, W: frame.W + 2*edge, H: edge},
		{X: frame.X - edge, Y: frame.Y + frame.H, W: frame.W + 2*edge, H: edge},
		{X: frame.X - edge, Y: frame.Y, W: edge, H: frame.H},
		{X: frame.X + frame.W, Y: frame.Y, W: edge, H: frame.H},
	} {
		_ = r.FillRect(&side)
	}
	area := jlxWorkArea()
	ex, ey := jlxAdjustEdges(jlx.adjust)
	hints := jlxAdjustHints(jlx.adjust.resize, ex, ey)
	// Along the bottom of the work area, or along its top while the window
	// is over the bottom and clear of the top.
	h := jlxHintPillH()
	y := area.Y + area.H - h - m.pad
	if frame.Y+frame.H > y && frame.Y > area.Y+h+2*m.pad {
		y = area.Y + m.pad
	}
	jlxDrawHintPill(r, config, L, area.X+area.W/2, y, area.W-2*m.pad, hints...)
	// A click anywhere keeps the window where it is.
	jlxAddHit("adjust:bg", sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}, false, func(*Config) { jlxAdjustEnd(true) })
}
