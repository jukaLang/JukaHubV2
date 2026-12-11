package main

// jukalinux_wm.go — the JukaLinux window manager.
//
// Every app on the desktop is a window: a frame with a title bar, a body the
// app draws into, and three buttons. Several are open at once. They stack in
// the order they were last used (jlx.wins, bottom first), the one on top of
// the stack with the focus takes the pad and the keyboard, and the rest keep
// running behind it: a terminal's command goes on printing, the JukaHub
// window goes on playing.
//
// A window is moved by its title bar and resized by its lower right corner,
// with the mouse or with L2 held on the pad's pointer. Dropping it on the top
// edge maximizes it, on the left or right edge snaps it to that half. The
// shelf shows what is open (jukalinux_shelf.go); L1/R1 and Alt+Tab walk the
// stack.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

type jlxWinKind int

const (
	jlxWinSettings jlxWinKind = iota
	jlxWinStore
	jlxWinCamera
	jlxWinFiles
	jlxWinTerm
	jlxWinEdit
	jlxWinCalc
	jlxWinTasks
	jlxWinView
)

// Where a window sits: where the user put it, over the whole work area, or
// on one half of it.
const (
	jlxPlaceNormal = iota
	jlxPlaceMax
	jlxPlaceLeft
	jlxPlaceRight
)

const (
	jlxTitleH    = 36
	jlxWinBorder = 2
	jlxGripSize  = 20
	// jlxMaxWindows keeps the stack, and the shelf, readable on a 5" panel.
	jlxMaxWindows = 12
)

type jlxWindow struct {
	id    int
	kind  jlxWinKind
	app   string
	title string
	icon  string
	// rect is the frame while the window is placed normally; a maximized or
	// snapped window keeps it for the way back.
	rect      sdl.Rect
	place     int
	minimized bool
	minW      int32
	minH      int32
	// scroll is the first row of the window's list and rows how many of them
	// the last frame showed; focus is the control that had the focus when the
	// window last gave it up.
	scroll int32
	rows   int
	focus  string
	// closeAsk: a window with unsaved work asked once; a second close before
	// this time discards the work.
	closeAsk time.Time

	files *jlxFiles
	term  *jlxTerm
	edit  *jlxEdit
	calc  *jlxCalc
}

// jlxDrag is a title bar or a corner being pulled.
type jlxDrag struct {
	win    int
	resize bool
	moved  bool
	offX   int32
	offY   int32
	fromX  int32
	fromY  int32
}

type jlxMenuItem struct {
	label string
	icon  string
	act   func(*Config)
}

// jlxMenu is the one pop-up menu: a window's, a shelf app's, a desktop
// icon's. It closes when a row is chosen or anything else is clicked.
type jlxMenu struct {
	open  bool
	title string
	x     int32
	y     int32
	items []jlxMenuItem
}

// ── Geometry ─────────────────────────────────────────────────────────────

// jlxWorkArea is the screen without the shelf: where windows live.
func jlxWorkArea() sdl.Rect {
	area := sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}
	if jlx.state.Collapsed {
		return area
	}
	switch jlx.state.Taskbar {
	case "top":
		area.Y += jlxBarSize
		area.H -= jlxBarSize
	case "left":
		area.X += jlxBarSize
		area.W -= jlxBarSize
	case "right":
		area.W -= jlxBarSize
	default:
		area.H -= jlxBarSize
	}
	return area
}

// jlxWinClamp keeps a normally placed window usable: no larger than the work
// area, no smaller than its app allows, its title bar never under the shelf
// and never so far off a side that it cannot be grabbed again.
func jlxWinClamp(r sdl.Rect, w *jlxWindow, area sdl.Rect) sdl.Rect {
	if r.W < w.minW {
		r.W = w.minW
	}
	if r.H < w.minH {
		r.H = w.minH
	}
	if r.W > area.W {
		r.W = area.W
	}
	if r.H > area.H {
		r.H = area.H
	}
	r.X = jlxClamp(r.X, area.X-r.W+96, area.X+area.W-96)
	r.Y = jlxClamp(r.Y, area.Y, area.Y+area.H-jlxTitleH)
	return r
}

// jlxWinFrame is where the window is drawn this frame.
func jlxWinFrame(w *jlxWindow) sdl.Rect {
	area := jlxWorkArea()
	switch w.place {
	case jlxPlaceMax:
		return area
	case jlxPlaceLeft:
		return sdl.Rect{X: area.X, Y: area.Y, W: area.W / 2, H: area.H}
	case jlxPlaceRight:
		return sdl.Rect{X: area.X + area.W/2, Y: area.Y, W: area.W - area.W/2, H: area.H}
	}
	return jlxWinClamp(w.rect, w, area)
}

// jlxWinBody is the part of a frame its app draws into.
func jlxWinBody(frame sdl.Rect) sdl.Rect {
	return sdl.Rect{X: frame.X + jlxWinBorder, Y: frame.Y + jlxTitleH, W: frame.W - 2*jlxWinBorder, H: frame.H - jlxTitleH - jlxWinBorder}
}

// ── The stack ────────────────────────────────────────────────────────────

func jlxWinPrefix(w *jlxWindow) string {
	return "w" + strconv.Itoa(w.id) + ":"
}

// jlxWinID names one control of a window. Every hit a window adds carries
// its prefix, so a click, the D-pad and the wheel know whose it is.
func jlxWinID(w *jlxWindow, name string) string {
	return jlxWinPrefix(w) + name
}

// jlxHitWinID is the window a hit id belongs to, or 0 for the desktop, the
// shelf and the menus.
func jlxHitWinID(id string) int {
	if len(id) < 3 || id[0] != 'w' {
		return 0
	}
	colon := strings.IndexByte(id, ':')
	if colon < 2 {
		return 0
	}
	n, err := strconv.Atoi(id[1:colon])
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// jlxHitName is the part of a window hit id after its prefix.
func jlxHitName(id string) string {
	if jlxHitWinID(id) == 0 {
		return ""
	}
	return id[strings.IndexByte(id, ':')+1:]
}

func jlxWinByID(id int) *jlxWindow {
	if id <= 0 {
		return nil
	}
	for _, w := range jlx.wins {
		if w.id == id {
			return w
		}
	}
	return nil
}

// jlxActiveWindow is the window with the focus, or nil while the desktop and
// the shelf have it.
func jlxActiveWindow() *jlxWindow {
	w := jlxWinByID(jlx.activeWin)
	if w == nil || w.minimized {
		return nil
	}
	return w
}

// jlxWinTop is the topmost window that is not minimized.
func jlxWinTop() *jlxWindow {
	for i := len(jlx.wins) - 1; i >= 0; i-- {
		if !jlx.wins[i].minimized {
			return jlx.wins[i]
		}
	}
	return nil
}

func jlxWinsOfApp(app string) []*jlxWindow {
	var out []*jlxWindow
	for _, w := range jlx.wins {
		if w.app == app {
			out = append(out, w)
		}
	}
	return out
}

// jlxWinKeepFocus remembers which control of the active window had the
// focus, for when the window gets it back.
func jlxWinKeepFocus() {
	if w := jlxWinByID(jlx.activeWin); w != nil && strings.HasPrefix(jlx.focusID, jlxWinPrefix(w)) {
		w.focus = jlx.focusID
	}
}

// jlxWinDropKeyboard puts the on-screen keyboard away when the window it was
// typing into loses the focus.
func jlxWinDropKeyboard() {
	if jlx.kb.active && jlx.kb.target == "win" {
		jlx.kb.active = false
		jlx.kb.target = ""
	}
}

// jlxWinActivate raises a window to the top of the stack and gives it the
// focus, restoring it first if it was minimized.
func jlxWinActivate(id int) {
	for i, w := range jlx.wins {
		if w.id != id {
			continue
		}
		copy(jlx.wins[i:], jlx.wins[i+1:])
		jlx.wins[len(jlx.wins)-1] = w
		w.minimized = false
		if jlx.activeWin != id {
			jlxWinKeepFocus()
			jlxWinDropKeyboard()
			jlx.activeWin = id
			jlx.focusID = w.focus
			jlx.navFocus = false
		}
		frameMarkDirty()
		return
	}
}

// jlxDesktopFocus gives the focus back to the desktop icons and the shelf.
func jlxDesktopFocus() {
	if jlx.activeWin == 0 {
		return
	}
	jlxWinKeepFocus()
	jlxWinDropKeyboard()
	jlx.activeWin = 0
	jlx.focusID = ""
	frameMarkDirty()
}

// jlxWinOpen makes a window of the given size, a step down and right of the
// last one so a second window never hides the first exactly.
func jlxWinOpen(kind jlxWinKind, app, title, icon string, width, height, minW, minH int32) *jlxWindow {
	if len(jlx.wins) >= jlxMaxWindows {
		jlxNotice("Too many windows are open. Close one first.", true)
		return nil
	}
	area := jlxWorkArea()
	jlx.nextWinID++
	w := &jlxWindow{id: jlx.nextWinID, kind: kind, app: app, title: title, icon: icon, minW: minW, minH: minH}
	if width > area.W {
		width = area.W
	}
	if height > area.H {
		height = area.H
	}
	step := int32(len(jlx.wins)%5) - 2
	x := area.X + (area.W-width)/2 + step*30
	y := area.Y + (area.H-height)/2 + step*22
	x = jlxClamp(x, area.X, area.X+area.W-width)
	y = jlxClamp(y, area.Y, area.Y+area.H-height)
	w.rect = jlxWinClamp(sdl.Rect{X: x, Y: y, W: width, H: height}, w, area)
	jlx.wins = append(jlx.wins, w)
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	jlxWinActivate(w.id)
	return w
}

// jlxWinOpenSingle is jlxWinOpen for an app that only ever has one window:
// a second launch brings the first one forward.
func jlxWinOpenSingle(kind jlxWinKind, app, title, icon string, width, height, minW, minH int32) *jlxWindow {
	if wins := jlxWinsOfApp(app); len(wins) > 0 {
		jlx.startOpen = false
		jlx.taskbarMenu = false
		jlx.menu.open = false
		jlxWinActivate(wins[0].id)
		return wins[0]
	}
	return jlxWinOpen(kind, app, title, icon, width, height, minW, minH)
}

// jlxWinRemove takes a window off the stack and hands the focus to the one
// under it.
func jlxWinRemove(w *jlxWindow) {
	if w == nil {
		return
	}
	for i, other := range jlx.wins {
		if other == w {
			jlx.wins = append(jlx.wins[:i], jlx.wins[i+1:]...)
			break
		}
	}
	if jlx.drag.win == w.id {
		jlx.drag = jlxDrag{}
	}
	if jlx.activeWin == w.id {
		jlxWinDropKeyboard()
		jlx.activeWin = 0
		jlx.focusID = ""
		if top := jlxWinTop(); top != nil {
			jlxWinActivate(top.id)
		}
	}
	frameMarkDirty()
}

// jlxWinClose closes a window the way its close button does. An editor with
// unsaved text asks once; a terminal stops its command; the JukaHub window
// gives its picture back.
func jlxWinClose(w *jlxWindow, config *Config) {
	if w == nil {
		return
	}
	if w.kind == jlxWinEdit && w.edit != nil && w.edit.dirty && time.Now().After(w.closeAsk) {
		w.closeAsk = time.Now().Add(5 * time.Second)
		jlxNotice("Unsaved changes in "+w.title+". Close again to discard them.", true)
		return
	}
	if w.kind == jlxWinTerm && w.term != nil {
		jlxTermStop(w.term)
	}
	if w.kind == jlxWinView {
		jlxViewRelease()
	}
	jlxWinRemove(w)
	PlayBackSound()
}

// jlxWinCloseAll empties the desktop: another user signed in. Nobody is
// there to answer "discard?", so text an editor had not saved is written to
// a file of its own in its owner's Documents instead of being lost.
func jlxWinCloseAll() {
	for _, w := range jlx.wins {
		if w.kind == jlxWinTerm && w.term != nil {
			jlxTermStop(w.term)
		}
		if w.kind == jlxWinEdit && w.edit != nil && w.edit.dirty {
			jlxEditRescue(w, jlx.winUser)
		}
	}
	jlxViewRelease()
	jlxWinDropKeyboard()
	jlx.wins = nil
	jlx.activeWin = 0
	jlx.drag = jlxDrag{}
	jlx.menu.open = false
	jlx.focusID = ""
	frameMarkDirty()
}

func jlxWinMinimize(w *jlxWindow) {
	if w == nil {
		return
	}
	w.minimized = true
	if jlx.activeWin == w.id {
		jlxWinKeepFocus()
		jlxWinDropKeyboard()
		jlx.activeWin = 0
		jlx.focusID = ""
		if top := jlxWinTop(); top != nil {
			jlxWinActivate(top.id)
		}
	}
	frameMarkDirty()
}

func jlxWinToggleMax(w *jlxWindow) {
	if w == nil {
		return
	}
	if w.place == jlxPlaceNormal {
		w.place = jlxPlaceMax
	} else {
		w.place = jlxPlaceNormal
	}
	PlayToggleSound()
	frameMarkDirty()
}

func jlxWinSetPlace(w *jlxWindow, place int) {
	if w == nil {
		return
	}
	w.place = place
	PlayToggleSound()
	frameMarkDirty()
}

// jlxWinCycle gives the focus to the next window, the way Alt+Tab does:
// forward sends the top window to the bottom of the stack, back brings the
// bottom one up. Minimized windows take their turn and are restored.
func jlxWinCycle(delta int) {
	n := len(jlx.wins)
	if n == 0 {
		return
	}
	if jlxActiveWindow() == nil {
		jlxWinActivate(jlx.wins[n-1].id)
		PlayNavSound()
		return
	}
	if n == 1 {
		return
	}
	if delta > 0 {
		jlxWinKeepFocus()
		top := jlx.wins[n-1]
		copy(jlx.wins[1:], jlx.wins[:n-1])
		jlx.wins[0] = top
		jlxWinActivate(jlx.wins[n-1].id)
	} else {
		jlxWinActivate(jlx.wins[0].id)
	}
	PlayNavSound()
}

// jlxShowDesktop minimizes everything, or brings it all back when nothing is
// left to minimize.
func jlxShowDesktop() {
	if jlxWinTop() == nil {
		for _, w := range jlx.wins {
			w.minimized = false
		}
		if top := jlxWinTop(); top != nil {
			jlxWinActivate(top.id)
		}
		return
	}
	jlxWinKeepFocus()
	jlxWinDropKeyboard()
	for _, w := range jlx.wins {
		w.minimized = true
	}
	jlx.activeWin = 0
	jlx.focusID = ""
	frameMarkDirty()
}

// ── Moving and resizing ──────────────────────────────────────────────────

func jlxWinBeginDrag(w *jlxWindow, x, y int32, resize bool) {
	frame := jlxWinFrame(w)
	d := jlxDrag{win: w.id, resize: resize, fromX: x, fromY: y}
	if resize {
		d.offX, d.offY = frame.X+frame.W-x, frame.Y+frame.H-y
	} else {
		d.offX, d.offY = x-frame.X, y-frame.Y
	}
	jlx.drag = d
}

// jlxWinDragTo follows the pointer with the window being moved or resized.
// A press that does not travel is a click, not a drag: a maximized window is
// only pulled off its edge once the pointer has really moved.
func jlxWinDragTo(x, y int32) {
	w := jlxWinByID(jlx.drag.win)
	if w == nil {
		jlx.drag = jlxDrag{}
		return
	}
	if !jlx.drag.moved {
		dx, dy := x-jlx.drag.fromX, y-jlx.drag.fromY
		if dx > -6 && dx < 6 && dy > -6 && dy < 6 {
			return
		}
		jlx.drag.moved = true
	}
	area := jlxWorkArea()
	if jlx.drag.resize {
		if w.place != jlxPlaceNormal {
			return
		}
		w.rect = jlxWinClamp(w.rect, w, area)
		w.rect.W = x + jlx.drag.offX - w.rect.X
		w.rect.H = y + jlx.drag.offY - w.rect.Y
		w.rect = jlxWinClamp(w.rect, w, area)
		frameMarkDirty()
		return
	}
	if w.place != jlxPlaceNormal {
		// Restore it under the pointer, the grab point at the same share of
		// the title bar.
		frame := jlxWinFrame(w)
		share := 0.5
		if frame.W > 0 {
			share = float64(jlx.drag.offX) / float64(frame.W)
		}
		w.place = jlxPlaceNormal
		jlx.drag.offX = int32(share * float64(w.rect.W))
		if jlx.drag.offY > jlxTitleH {
			jlx.drag.offY = jlxTitleH / 2
		}
	}
	w.rect.X, w.rect.Y = x-jlx.drag.offX, y-jlx.drag.offY
	w.rect = jlxWinClamp(w.rect, w, area)
	frameMarkDirty()
}

// jlxSnapZone is the placement a moved window takes when it is let go with
// the pointer at (x, y): the top edge maximizes, a side edge takes that half.
func jlxSnapZone(x, y int32) int {
	area := jlxWorkArea()
	switch {
	case y <= area.Y+6:
		return jlxPlaceMax
	case x <= area.X+6:
		return jlxPlaceLeft
	case x >= area.X+area.W-7:
		return jlxPlaceRight
	}
	return jlxPlaceNormal
}

func jlxWinEndDrag(x, y int32) {
	d := jlx.drag
	jlx.drag = jlxDrag{}
	w := jlxWinByID(d.win)
	if w == nil || d.resize || !d.moved {
		return
	}
	if place := jlxSnapZone(x, y); place != jlxPlaceNormal {
		w.place = place
		PlayToggleSound()
	}
	frameMarkDirty()
}

// ── Pop-up menu ──────────────────────────────────────────────────────────

func jlxMenuOpen(title string, x, y int32, items []jlxMenuItem) {
	if len(items) == 0 {
		return
	}
	jlx.menu = jlxMenu{open: true, title: title, x: x, y: y, items: items}
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlxWinKeepFocus()
	jlxWinDropKeyboard()
	jlx.focusID = "menu:0"
	PlayToggleSound()
	frameMarkDirty()
}

// jlxWinMenu is a window's own menu: X on the pad, a right click on its
// title bar.
func jlxWinMenu(w *jlxWindow, x, y int32) {
	if w == nil {
		return
	}
	var items []jlxMenuItem
	if w.place == jlxPlaceNormal {
		items = append(items, jlxMenuItem{label: "Maximize", icon: "fullscreen", act: func(*Config) { jlxWinSetPlace(w, jlxPlaceMax) }})
	} else {
		items = append(items, jlxMenuItem{label: "Restore size", icon: "fullscreen-exit", act: func(*Config) { jlxWinSetPlace(w, jlxPlaceNormal) }})
	}
	items = append(items,
		jlxMenuItem{label: "Minimize", icon: "minus", act: func(*Config) { jlxWinMinimize(w) }},
		jlxMenuItem{label: "Snap left", icon: "back", act: func(*Config) { jlxWinSetPlace(w, jlxPlaceLeft) }},
		jlxMenuItem{label: "Snap right", icon: "forward", act: func(*Config) { jlxWinSetPlace(w, jlxPlaceRight) }},
	)
	if w.kind == jlxWinView {
		items = append(items, jlxMenuItem{label: "Full screen", icon: "tv", act: func(c *Config) { jlxViewFullScreen(c) }})
	}
	items = append(items, jlxMenuItem{label: "Close", icon: "close", act: func(c *Config) { jlxWinClose(w, c) }})
	jlxMenuOpen(w.title, x, y, items)
}

func jlxDrawMenu(r *sdl.Renderer, config *Config, L jlxPalette) {
	jlxAddHit("menu:bg", sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}, false, func(*Config) {
		jlx.menu.open = false
	})
	const rowH, width = 36, 264
	height := int32(46 + len(jlx.menu.items)*rowH + 8)
	x := jlxClamp(jlx.menu.x, 8, screenWidth-width-8)
	y := jlxClamp(jlx.menu.y, 8, screenHeight-height-8)
	card := sdl.Rect{X: x, Y: y, W: width, H: height}
	jlxPanel(r, sdl.Rect{X: x + 4, Y: y + 6, W: width, H: height}, 14, sdl.Color{R: 0, G: 0, B: 0, A: 110}, sdl.Color{})
	jlxPanel(r, card, 14, L.surface, L.border)
	jlxAddHit("menu:card", card, false, nil)
	jlxTextRaw(r, config, "label", jlxTruncateRaw(config, "label", jlx.menu.title, width-32), L.muted, x+16, y+12)
	for i, item := range jlx.menu.items {
		id := fmt.Sprintf("menu:%d", i)
		rect := sdl.Rect{X: x + 8, Y: y + 42 + int32(i)*rowH, W: width - 16, H: rowH - 4}
		if jlx.focusID == id {
			jlxPanel(r, rect, 8, L.raised, L.accent)
		}
		iconDraw(r, item.icon, sdl.Rect{X: rect.X + 8, Y: rect.Y + (rect.H-18)/2, W: 18, H: 18}, L.muted)
		jlxText(r, config, "body", jlxTruncate(config, "body", item.label, rect.W-48), L.ink, rect.X+36, rect.Y+(rect.H-jlxLineH(config, "body"))/2)
		act := item.act
		jlxAddHit(id, rect, true, func(c *Config) {
			jlx.menu.open = false
			if act != nil {
				act(c)
			}
		})
	}
}

// ── Drawing ──────────────────────────────────────────────────────────────

// jlxDrawWindows paints the stack bottom first, so a hit added later is the
// one on top, and then the outline of where a moved window would snap.
func jlxDrawWindows(r *sdl.Renderer, config *Config, L jlxPalette) {
	for _, w := range jlx.wins {
		if !w.minimized {
			jlxDrawWindow(r, config, L, w)
		}
	}
	if jlx.drag.win == 0 || jlx.drag.resize || !jlx.drag.moved {
		return
	}
	px, py := jlxPointer()
	place := jlxSnapZone(px, py)
	if place == jlxPlaceNormal {
		return
	}
	ghost := jlxWindow{place: place}
	zone := jlxWinFrame(&ghost)
	jlxPanel(r, sdl.Rect{X: zone.X + 6, Y: zone.Y + 6, W: zone.W - 12, H: zone.H - 12}, 12,
		sdl.Color{R: L.accent.R, G: L.accent.G, B: L.accent.B, A: 46}, L.accent)
}

func jlxDrawWindow(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow) {
	frame := jlxWinFrame(w)
	active := jlx.activeWin == w.id
	radius := int32(10)
	if w.place != jlxPlaceNormal {
		radius = 0
	} else {
		jlxPanel(r, sdl.Rect{X: frame.X + 4, Y: frame.Y + 6, W: frame.W, H: frame.H}, radius, sdl.Color{R: 0, G: 0, B: 0, A: 90}, sdl.Color{})
	}
	fill := L.surface
	fill.A = 255
	border := L.border
	if active {
		border = L.accent2
	}
	jlxPanel(r, frame, radius, fill, border)
	jlxAddHit(jlxWinID(w, "frame"), frame, false, nil)

	bar := sdl.Rect{X: frame.X + jlxWinBorder, Y: frame.Y + jlxWinBorder, W: frame.W - 2*jlxWinBorder, H: jlxTitleH - jlxWinBorder}
	barFill := L.surface2
	if active {
		barFill = L.raised
	}
	if radius > 0 {
		fillRoundedRect(r, bar.X, bar.Y, bar.W, bar.H, radius-jlxWinBorder, barFill)
		jlxSetColor(r, barFill)
		_ = r.FillRect(&sdl.Rect{X: bar.X, Y: bar.Y + bar.H/2, W: bar.W, H: bar.H - bar.H/2})
	} else {
		jlxSetColor(r, barFill)
		_ = r.FillRect(&bar)
	}
	jlxAddHit(jlxWinID(w, "title"), bar, false, nil)

	body := jlxWinBody(frame)
	if body.W > 0 && body.H > 0 {
		_ = r.SetClipRect(&body)
		jlx.clip, jlx.clipOn = body, true
		jlxDrawWinContent(r, config, L, w, body)
		jlx.clipOn = false
		_ = r.SetClipRect(nil)
	}

	// The title bar's buttons come after the body, so the first control the
	// D-pad lands on in a window is the app's own and never "close".
	ink := L.muted
	if active {
		ink = L.ink
	}
	bx := bar.X + bar.W - 2
	button := func(name, icon string, act func(*Config)) {
		bx -= 36
		rect := sdl.Rect{X: bx, Y: bar.Y + 3, W: 34, H: bar.H - 6}
		id := jlxWinID(w, name)
		if jlx.focusID == id {
			jlxPanel(r, rect, 7, fill, L.accent)
		}
		iconDraw(r, icon, sdl.Rect{X: rect.X + 9, Y: rect.Y + (rect.H-16)/2, W: 16, H: 16}, ink)
		jlxAddHit(id, rect, true, act)
	}
	button("close", "close", func(c *Config) { jlxWinClose(w, c) })
	if w.place == jlxPlaceNormal {
		button("max", "fullscreen", func(*Config) { jlxWinToggleMax(w) })
	} else {
		button("max", "fullscreen-exit", func(*Config) { jlxWinToggleMax(w) })
	}
	button("min", "minus", func(*Config) { jlxWinMinimize(w) })
	if w.kind == jlxWinView {
		button("full", "tv", func(c *Config) { jlxViewFullScreen(c) })
	}
	iconDraw(r, w.icon, sdl.Rect{X: bar.X + 10, Y: bar.Y + (bar.H-18)/2, W: 18, H: 18}, ink)
	title := jlxTruncateRaw(config, "label", w.title, bx-bar.X-48)
	jlxTextRaw(r, config, "label", title, ink, bar.X+36, bar.Y+(bar.H-jlxLineH(config, "label"))/2)

	if w.place == jlxPlaceNormal {
		grip := sdl.Rect{X: frame.X + frame.W - jlxGripSize, Y: frame.Y + frame.H - jlxGripSize, W: jlxGripSize, H: jlxGripSize}
		jlxSetColor(r, L.muted)
		for i := int32(0); i < 3; i++ {
			_ = r.DrawLine(grip.X+6+i*4, grip.Y+grip.H-5, grip.X+grip.W-5, grip.Y+6+i*4)
		}
		jlxAddHit(jlxWinID(w, "grip"), grip, false, nil)
	}
}

func jlxDrawWinContent(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	switch w.kind {
	case jlxWinSettings:
		jlxDrawSettings(r, config, L, w, body)
	case jlxWinStore:
		jlxDrawStore(r, config, L, w, body)
	case jlxWinCamera:
		jlxDrawCamera(r, config, L, w, body)
	case jlxWinFiles:
		jlxDrawFiles(r, config, L, w, body)
	case jlxWinTerm:
		jlxDrawTerm(r, config, L, w, body)
	case jlxWinEdit:
		jlxDrawEdit(r, config, L, w, body)
	case jlxWinCalc:
		jlxDrawCalc(r, config, L, w, body)
	case jlxWinTasks:
		jlxDrawTasks(r, config, L, w, body)
	case jlxWinView:
		jlxDrawView(r, config, L, w, body)
	}
}

// ── What a window does with input ────────────────────────────────────────

// jlxWinKey gives a key to the focused window. It reports whether the window
// used it; the rest (arrows between controls, Enter on a button) is the
// shell's.
func jlxWinKey(w *jlxWindow, e *sdl.KeyboardEvent, config *Config) bool {
	switch w.kind {
	case jlxWinTerm:
		return jlxTermKey(w, e, config)
	case jlxWinEdit:
		return jlxEditKey(w, e, config)
	case jlxWinFiles:
		return jlxFilesKey(w, e, config)
	case jlxWinCalc:
		return jlxCalcKey(w, e)
	case jlxWinSettings, jlxWinStore, jlxWinTasks:
		switch e.Keysym.Sym {
		case sdl.K_UP:
			return jlxListStep(w, -1)
		case sdl.K_DOWN:
			return jlxListStep(w, 1)
		}
	}
	return false
}

// jlxWinPad gives a pad button to the focused window, for the few that mean
// something inside one: the D-pad on a list scrolls it, on text moves the
// caret.
func jlxWinPad(w *jlxWindow, button uint8, config *Config) bool {
	switch w.kind {
	case jlxWinEdit:
		return jlxEditPad(w, button)
	case jlxWinFiles, jlxWinSettings, jlxWinStore, jlxWinTasks:
		switch button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			return jlxListStep(w, -1)
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			return jlxListStep(w, 1)
		}
	}
	return false
}

// jlxWinText types into the focused window.
func jlxWinText(w *jlxWindow, text string) {
	switch w.kind {
	case jlxWinTerm:
		jlxTermText(w, text)
	case jlxWinEdit:
		jlxEditInsert(w, text)
	case jlxWinCalc:
		jlxCalcText(w, text)
	}
	frameMarkDirty()
}

func jlxWinBackspace(w *jlxWindow) {
	switch w.kind {
	case jlxWinTerm:
		w.term.input = jlxDropLastRune(w.term.input)
	case jlxWinEdit:
		jlxEditBackspace(w)
	case jlxWinCalc:
		jlxCalcPress(w.calc, "Del")
	}
	frameMarkDirty()
}

// jlxWinEnter is Enter from the on-screen keyboard.
func jlxWinEnter(w *jlxWindow, config *Config) {
	switch w.kind {
	case jlxWinTerm:
		jlxTermSubmit(w, config)
	case jlxWinEdit:
		jlxEditNewline(w)
	case jlxWinCalc:
		jlxCalcPress(w.calc, "=")
	}
	frameMarkDirty()
}

// jlxWinTyping is what the on-screen keyboard shows of the text it is
// typing, because it may be covering the window's own field.
func jlxWinTyping(w *jlxWindow) string {
	switch w.kind {
	case jlxWinTerm:
		return w.term.input
	case jlxWinEdit:
		return jlxEditLineText(w)
	case jlxWinCalc:
		return w.calc.display
	}
	return ""
}

// jlxWinTakesText reports whether the window has somewhere for typed text.
func jlxWinTakesText(w *jlxWindow) bool {
	return w.kind == jlxWinTerm || w.kind == jlxWinEdit || w.kind == jlxWinCalc
}

// jlxWinScroll scrolls a window's content by rows (positive is down).
func jlxWinScroll(w *jlxWindow, rows int32) {
	switch w.kind {
	case jlxWinTerm:
		w.term.scroll -= int(rows)
	case jlxWinEdit:
		w.edit.top += int(rows)
	default:
		w.scroll += rows
	}
	frameMarkDirty()
}

// jlxWinBack is B (or a right click) inside a window. It reports whether the
// window had somewhere to go back to; B never closes a window by itself.
func jlxWinBack(w *jlxWindow, config *Config) bool {
	if w.kind == jlxWinFiles {
		return jlxFilesUp(w)
	}
	return false
}

// jlxListStep moves the focus one row in the focused window's list and
// scrolls the row into view. It reports false when the focus is not on a row
// or the step would leave the list, so the shell's own navigation can take
// the press (out of the list, onto the toolbar).
func jlxListStep(w *jlxWindow, delta int) bool {
	prefix := jlxWinID(w, "row:")
	if !strings.HasPrefix(jlx.focusID, prefix) {
		return false
	}
	idx, err := strconv.Atoi(strings.TrimPrefix(jlx.focusID, prefix))
	if err != nil {
		return false
	}
	next := idx + delta
	if next < 0 || next >= jlxListCount(w) {
		return false
	}
	if next < int(w.scroll) {
		w.scroll = int32(next)
	}
	if w.rows > 0 && next >= int(w.scroll)+w.rows {
		w.scroll = int32(next - w.rows + 1)
	}
	jlx.focusID = prefix + strconv.Itoa(next)
	jlx.navFocus = true
	PlayNavSound()
	frameMarkDirty()
	return true
}

// jlxListCount is how many rows the window's list has.
func jlxListCount(w *jlxWindow) int {
	switch w.kind {
	case jlxWinFiles:
		if w.files != nil {
			return len(w.files.entries)
		}
	case jlxWinSettings:
		return jlxSettingsCount
	case jlxWinStore:
		return len(jlx.store)
	case jlxWinTasks:
		return len(jlxTaskRows())
	}
	return 0
}

// jlxListWindow clamps a list's scroll for the rows it has room for and
// returns the first and one-past-last row to draw.
func jlxListWindow(w *jlxWindow, count, visible int) (int, int) {
	if visible < 1 {
		visible = 1
	}
	w.rows = visible
	maxTop := count - visible
	if maxTop < 0 {
		maxTop = 0
	}
	if int(w.scroll) > maxTop {
		w.scroll = int32(maxTop)
	}
	if w.scroll < 0 {
		w.scroll = 0
	}
	end := int(w.scroll) + visible
	if end > count {
		end = count
	}
	return int(w.scroll), end
}
