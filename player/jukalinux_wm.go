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
// On a handheld's own panel a new window opens on half of the work area, so
// two apps can sit side by side; Y maximizes it. Windows float at their own
// size on a PC and a TV, centered on the work area with a quiet margin around
// them so the screen reads like a real desktop. Any window can be given its
// own size from its menu: Restore size, then Move and Resize with the D-pad,
// or the title bar and any edge or corner with a pointer. Dropping a window on
// the top edge maximizes it, on the left or right edge snaps it to that half.
// An external Linux program installed from the Package Manager can be embedded
// in a JukaLinux window (jlxWinForeign, jukalinux_embed.go). The shelf shows
// what is open (jukalinux_shelf.go).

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
	// jlxWinLibrary is the All apps window (jukalinux_library.go): every app
	// the desktop knows, in one searchable list.
	jlxWinLibrary
	// jlxWinThemes is the Themes window (jukalinux_themes.go): every look the
	// shell knows, each with a miniature of its palette.
	jlxWinThemes
	// jlxWinInstaller is the App Installer window: common software that can be
	// installed and run on this desktop.
	jlxWinInstaller
	// jlxWinBrowser is the native JukaLinux Browser window
	// (jukalinux_browser.go): tabs, address bar, history, bookmarks and the
	// JukaHub page engine.
	jlxWinBrowser
	// jlxWinWallpapers is the Wallpapers gallery window (jukalinux_wallpaper.go):
	// the shipped backgrounds shown as previews.
	jlxWinWallpapers
	// jlxWinClockApp is the Clock window (jukalinux_clockapp.go): a live
	// analog face with the digital time and date, plus a focus timer.
	jlxWinClockApp
	// jlxWinForeign is a window hosting a native Linux application (LibreOffice,
	// Notepad++ under Wine, ...) reparented into the desktop window frame
	// (jukalinux_embed.go).
	jlxWinForeign
	// jlxWinHelp is the Help window (jukalinux_help.go): the controls this
	// device has, in one filterable list.
	jlxWinHelp
)

// Where a window sits: where the user put it, over the whole work area, or
// on one half of it.
const (
	jlxPlaceNormal = iota
	jlxPlaceMax
	jlxPlaceLeft
	jlxPlaceRight
)

// jlxMaxWindows keeps the stack, and the shelf, readable on a 5" panel.
const jlxMaxWindows = 12

type jlxWindow struct {
	id    int
	kind  jlxWinKind
	app   string
	title string
	icon  string
	// workspace is where the window lives (jukalinux_workspaces.go). It
	// keeps running there while another workspace is on screen.
	workspace int
	// rect is the frame while the window is placed normally; a maximized or
	// snapped window keeps it for the way back.
	rect      sdl.Rect
	place     int
	minimized bool
	// minW is the app's own smallest width; the width the desktop enforces
	// also stops at half the work area on a handheld (jlxWinMinW).
	minW int32
	minH int32
	// scroll is the first row of the window's list and rows how many of them
	// the last frame showed; focus is the control that had the focus when the
	// window last gave it up.
	scroll int32
	rows   int
	focus  string
	// closeAsk: a window with unsaved work asked once; a second close before
	// this time discards the work.
	closeAsk time.Time
	// note is a few words its app puts in the title bar for this frame (a
	// terminal: what the D-pad does in the scrollback). It is drawn as
	// written: the app has it in the interface language already.
	note string

	files *jlxFiles
	term  *jlxTerm
	edit  *jlxEdit
	calc  *jlxCalc
	// camera is the Camera window's device and newest picture
	// (jukalinux_camera.go); nil on every other kind.
	camera *jlxCamera
	// library is the All apps window's list and its search
	// (jukalinux_library.go); nil on every other kind.
	library *jlxLibrary
	// browser is the Browser window's tabs and page state
	// (jukalinux_browser.go); nil on every other kind.
	browser *jlxBrowser
	// clockApp is the Clock window's timer state (jukalinux_clockapp.go);
	// nil on every other kind.
	clockApp *jlxClockApp
	// foreign is the embedded native program (jukalinux_embed.go);
	// nil on every other kind.
	foreign *jlxForeign
	// pkg is the Package Manager's filter and search (jukalinux_pkg_ui.go).
	pkg *jlxPkgUI
	// help is the Help window's filter (jukalinux_help.go); nil on every
	// other kind.
	help *jlxHelp
}

// jlxDrag is a title bar, an edge or a corner being pulled.
type jlxDrag struct {
	win    int
	resize bool
	moved  bool
	// restore is the window's rect before this drag. A drag that ends on a
	// snap edge puts it back, so restoring the window later returns it to
	// where it was before the drag, not to the edge it was dropped on.
	restore sdl.Rect
	// edgeX/edgeY are the edges a resize pulls: -1 the left or top, +1 the
	// right or bottom, 0 neither. The opposite edge stays where it is.
	edgeX int32
	edgeY int32
	offX  int32
	offY  int32
	fromX int32
	fromY int32
}

type jlxMenuItem struct {
	label string
	icon  string
	// key is the keyboard shortcut shown at the right of the row, as written
	// ("Ctrl+S", "Alt+F4"); empty on a row that has none. It is not translated.
	key string
	// raw: the label is content (a command from the history), not interface
	// text, and is drawn as written.
	raw bool
	act func(*Config)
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

// jlxWorkArea is the screen without the shelf and the global top bar: where
// windows live.
func jlxWorkArea() sdl.Rect {
	top := jlxTopBarH()
	area := sdl.Rect{X: 0, Y: top, W: screenWidth, H: screenHeight - top}
	if jlx.state.Collapsed {
		return area
	}
	bar := jlxM().bar
	switch jlx.state.Taskbar {
	case "top":
		area.Y += bar
		area.H -= bar
	case "left":
		area.X += bar
		area.W -= bar
	case "right":
		area.W -= bar
	default:
		area.H -= bar
	}
	return area
}

// jlxWinClamp keeps a normally placed window usable: no larger than the work
// area, no smaller than its app allows (jlxWinMinW), its title bar never under
// the shelf and never so far off a side that it cannot be grabbed again.
func jlxWinClamp(r sdl.Rect, w *jlxWindow, area sdl.Rect) sdl.Rect {
	if minW := jlxWinMinW(w, area); r.W < minW {
		r.W = minW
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
	keep := jlxS(96)
	r.X = jlxClamp(r.X, area.X-r.W+keep, area.X+area.W-keep)
	r.Y = jlxClamp(r.Y, area.Y, area.Y+area.H-jlxM().titleH)
	return r
}

// jlxWinMinW is the narrowest a normal window may be. On a handheld it is no
// more than half the work area: a window must be able to take a true half so
// that two of them sit side by side, and an app whose layout is wider draws at
// half and reflows there instead of covering its neighbour. Elsewhere, and on
// a handheld whose half is wider than the app asks for, it is the app's own
// smallest width.
func jlxWinMinW(w *jlxWindow, area sdl.Rect) int32 {
	if w == nil {
		return 0
	}
	if half := area.W / 2; jlxM().compact && half > 0 && w.minW > half {
		return half
	}
	return w.minW
}

// jlxWinFrame is where the window is drawn this frame.
func jlxWinFrame(w *jlxWindow) sdl.Rect {
	if w.place == jlxPlaceNormal {
		return jlxWinClamp(w.rect, w, jlxWorkArea())
	}
	// A window that fills an edge ends where the docked keyboard begins, so
	// what is typed stays in view (jukalinux_keys.go).
	area := jlxWinArea()
	switch w.place {
	case jlxPlaceLeft:
		return sdl.Rect{X: area.X, Y: area.Y, W: area.W / 2, H: area.H}
	case jlxPlaceRight:
		return sdl.Rect{X: area.X + area.W/2, Y: area.Y, W: area.W - area.W/2, H: area.H}
	}
	return area
}

// jlxHalfSlot is the side a new half window takes: the left when it is free,
// else the right, else the side with fewer windows. It makes the desktop's
// first window open on the left half and the next one on the right.
func jlxHalfSlot(area sdl.Rect) int32 {
	left, right := 0, 0
	for _, w := range jlx.wins {
		if w.minimized || w.workspace != jlx.workspace {
			continue
		}
		f := jlxWinFrame(w)
		if f.X+f.W/2 <= area.X+area.W/2 {
			left++
		} else {
			right++
		}
	}
	if left <= right {
		return area.X
	}
	return area.X + area.W/2
}

// jlxHalfRect is the half a new window takes: the left one when it is free,
// else the right one, and exactly half the work area either way, so the next
// window sits beside it with no overlap. An app whose own smallest width is
// wider draws at half (jlxWinMinW) and lays its controls out there.
func jlxHalfRect(area sdl.Rect) sdl.Rect {
	width := area.W / 2
	x := jlxHalfSlot(area)
	if x > area.X {
		width = area.W - width
	}
	return sdl.Rect{X: x, Y: area.Y, W: width, H: area.H}
}

// jlxWinBody is the part of a frame its app draws into.
func jlxWinBody(frame sdl.Rect) sdl.Rect {
	m := jlxM()
	return sdl.Rect{X: frame.X + m.border, Y: frame.Y + m.titleH, W: frame.W - 2*m.border, H: frame.H - m.titleH - m.border}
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
	if w == nil || w.minimized || w.workspace != jlx.workspace {
		return nil
	}
	return w
}

// jlxWinTop is the topmost window on this workspace that is not minimized.
func jlxWinTop() *jlxWindow {
	for i := len(jlx.wins) - 1; i >= 0; i-- {
		if !jlx.wins[i].minimized && jlx.wins[i].workspace == jlx.workspace {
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
		jlx.hold = jlxHold{}
	}
}

// jlxWinActivate raises a window to the top of the stack and gives it the
// focus, restoring it first if it was minimized.
func jlxWinActivate(id int) {
	for i, w := range jlx.wins {
		if w.id != id {
			continue
		}
		// A window on another workspace comes with its workspace: picking it
		// from Start, Tasks or the Task view goes there.
		if w.workspace != jlx.workspace {
			jlxWorkspaceGo(w.workspace)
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

// jlxWinOpen makes a window. Its size is given for the reference panel and
// scaled to this one; a floating window opens centered on the work area with a
// natural margin around it, so the screen looks balanced rather than crowded
// against an edge. On a handheld Auto opens it on exactly half of the work
// area, where its layout reflows if the app's own smallest width is wider, and
// keeps that half for Restore.
func jlxWinOpen(kind jlxWinKind, app, title, icon string, width, height, minW, minH int32) *jlxWindow {
	if len(jlx.wins) >= jlxMaxWindows {
		jlxNotice("Too many windows are open. Close one first.", true)
		return nil
	}
	area := jlxWorkArea()
	width, height, minW, minH = jlxS(width), jlxS(height), jlxS(minW), jlxS(minH)
	jlx.nextWinID++
	w := &jlxWindow{id: jlx.nextWinID, kind: kind, app: app, title: title, icon: icon, minW: minW, minH: minH, workspace: jlx.workspace}
	// A floating window keeps a little air between itself and the shelf or
	// screen edge. The margin never takes more than an eighth of the work area,
	// so a small panel still has room for a usable window.
	margin := jlxS(24)
	if max := area.W / 8; margin > max {
		margin = max
	}
	if max := area.H / 8; margin > max {
		margin = max
	}
	if margin < 0 {
		margin = 0
	}
	maxW, maxH := area.W-2*margin, area.H-2*margin
	if maxW < area.W/2 {
		maxW = area.W
	}
	if maxH < area.H/2 {
		maxH = area.H
	}
	if width > maxW {
		width = maxW
	}
	if height > maxH {
		height = maxH
	}
	x := area.X + (area.W-width)/2
	y := area.Y + (area.H-height)/2
	x = jlxClamp(x, area.X, area.X+area.W-width)
	y = jlxClamp(y, area.Y, area.Y+area.H-height)
	w.rect = jlxWinClamp(sdl.Rect{X: x, Y: y, W: width, H: height}, w, area)
	if jlxHalfDefault() {
		w.rect = jlxWinClamp(jlxHalfRect(area), w, area)
	} else if jlxMaxDefault() {
		w.place = jlxPlaceMax
	}
	jlx.wins = append(jlx.wins, w)
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	jlx.taskView = false
	jlx.switcher.open = false
	jlxAdjustEnd(true)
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
		jlx.switcher.open = false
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
	if jlx.adjust.win == w.id {
		jlx.adjust = jlxAdjust{}
	}
	if w.kind == jlxWinCamera && w.camera != nil {
		w.camera.close()
	}
	if w.kind == jlxWinBrowser {
		jlxBrowserStop(w)
	}
	if w.foreign != nil {
		jlxForeignStop(w.foreign)
		w.foreign = nil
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
// unsaved text asks once; a terminal with a command running asks once too,
// because closing the window stops the command; the JukaHub window gives its
// picture back.
func jlxWinClose(w *jlxWindow, config *Config) {
	if w == nil {
		return
	}
	if w.kind == jlxWinEdit && w.edit != nil && w.edit.dirty && time.Now().After(w.closeAsk) {
		w.closeAsk = time.Now().Add(5 * time.Second)
		jlxNotice("Unsaved changes in "+w.title+". Close again to discard them.", true)
		return
	}
	if w.kind == jlxWinTerm && w.term != nil && w.term.running() && time.Now().After(w.closeAsk) {
		w.closeAsk = time.Now().Add(5 * time.Second)
		jlxNotice("A command is running in "+w.title+". Close again to stop it.", true)
		return
	}
	if w.kind == jlxWinEdit && w.edit != nil {
		// Closed for good, by the user's own choice: its draft goes too.
		jlxDraftDrop(w.edit)
	}
	if w.kind == jlxWinTerm && w.term != nil {
		jlxTermStop(w.term)
	}
	if w.kind == jlxWinView {
		jlxViewRelease()
	}
	if w.kind == jlxWinForeign {
		jlxForeignClose(w)
		PlayBackSound()
		return
	}
	if jlx.quickLook.win == w.id {
		jlxQuickLookReset()
	}
	jlxWinRemove(w)
	PlayBackSound()
}

// jlxWinCloseAll empties the desktop: another user signed in. Nobody is
// there to answer "discard?". Unsaved text is normally kept as a draft with
// the session it belongs to (jlxSessionPark, before this); text that is still
// unsaved here — the draft could not be written — goes to a file of its own
// in its owner's Documents instead of being lost.
func jlxWinCloseAll() {
	for _, w := range jlx.wins {
		if w.kind == jlxWinTerm && w.term != nil {
			jlxTermStop(w.term)
		}
		if w.kind == jlxWinEdit && w.edit != nil && w.edit.dirty {
			jlxEditRescue(w, jlx.winUser)
		}
		if w.kind == jlxWinBrowser {
			jlxBrowserStop(w)
		}
	}
	jlxCameraReleaseAll()
	jlxViewRelease()
	jlxWinDropKeyboard()
	jlx.wins = nil
	jlx.activeWin = 0
	jlx.drag = jlxDrag{}
	jlx.adjust = jlxAdjust{}
	jlx.switcher.open = false
	jlx.menu.open = false
	jlx.taskView = false
	jlx.focusID = ""
	frameMarkDirty()
}

func jlxWinMinimize(w *jlxWindow) {
	if w == nil {
		return
	}
	w.minimized = true
	if jlx.adjust.win == w.id {
		jlx.adjust = jlxAdjust{}
	}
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

// jlxWinSetPlace places a window without touching its normal rect: that rect
// is what a later restore gives back.
func jlxWinSetPlace(w *jlxWindow, place int) {
	if w == nil {
		return
	}
	w.place = place
	PlayToggleSound()
	frameMarkDirty()
}

// jlxWindowPlaceWord names where a window sits for the shelf mark and the
// window lists. It is empty for a normal window.
func jlxWindowPlaceWord(w *jlxWindow) string {
	if w == nil {
		return ""
	}
	switch w.place {
	case jlxPlaceMax:
		return "Maximized"
	case jlxPlaceLeft:
		return "Left half"
	case jlxPlaceRight:
		return "Right half"
	}
	return ""
}

// jlxWinCycle gives the focus to the next window, the way Alt+Tab does:
// forward sends the top window to the bottom of the stack, back brings the
// bottom one up. Minimized windows take their turn and are restored.
func jlxWinCycle(delta int) {
	wins := jlxWinsHere()
	n := len(wins)
	if n == 0 {
		return
	}
	if jlxActiveWindow() == nil {
		jlxWinActivate(wins[n-1].id)
		PlayNavSound()
		return
	}
	if n == 1 {
		return
	}
	if delta > 0 {
		jlxWinKeepFocus()
		// The window in front goes to the bottom of the whole stack; the next
		// window here is then the one in front, and the order of the rest is
		// unchanged.
		top := jlxWinTop()
		for i, w := range jlx.wins {
			if w == top {
				jlx.wins = append(jlx.wins[:i], jlx.wins[i+1:]...)
				jlx.wins = append([]*jlxWindow{top}, jlx.wins...)
				break
			}
		}
		if next := jlxWinTop(); next != nil {
			jlxWinActivate(next.id)
		}
	} else {
		jlxWinActivate(wins[0].id)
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
	jlxShowDesktopOnly()
}

// ── Moving and resizing ──────────────────────────────────────────────────

func jlxWinBeginDrag(w *jlxWindow, x, y int32, resize bool) {
	if resize {
		jlxWinBeginResize(w, x, y, 1, 1)
		return
	}
	frame := jlxWinFrame(w)
	jlx.drag = jlxDrag{win: w.id, restore: w.rect, fromX: x, fromY: y, offX: x - frame.X, offY: y - frame.Y}
}

// jlxWinBeginResize starts pulling one edge or corner of a window. A
// maximized or snapped window becomes normal on the first real movement.
func jlxWinBeginResize(w *jlxWindow, x, y int32, ex, ey int32) {
	if w == nil {
		return
	}
	// Keep the pointer where it took the edge: a grab 2px inside the right
	// edge must not jump the edge 2px when the drag starts.
	frame := jlxWinFrame(w)
	var offX, offY int32
	switch {
	case ex > 0:
		offX = frame.X + frame.W - x
	case ex < 0:
		offX = frame.X - x
	}
	switch {
	case ey > 0:
		offY = frame.Y + frame.H - y
	case ey < 0:
		offY = frame.Y - y
	}
	// A resize press is not half of a title-bar double click; a fast title
	// click, edge drag, title click must not maximize by accident.
	jlx.titleWin = 0
	jlx.drag = jlxDrag{win: w.id, resize: true, edgeX: ex, edgeY: ey, fromX: x, fromY: y, offX: offX, offY: offY}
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
		ex, ey := jlx.drag.edgeX, jlx.drag.edgeY
		tx, ty := x+jlx.drag.offX, y+jlx.drag.offY
		base := w.rect
		placed := w.place != jlxPlaceNormal
		outward := false
		if placed {
			// A maximized or snapped window is resized from its saved
			// floating rect, not from the whole frame it fills: the grabbed
			// edge stays under the pointer and the other side keeps its
			// floating size. A click without movement never reaches here.
			frame := jlxWinFrame(w)
			base = jlxWinClamp(w.rect, w, area)
			if ex > 0 {
				base.X = frame.X + frame.W - base.W
			} else if ex < 0 {
				base.X = frame.X
			}
			if ey > 0 {
				base.Y = frame.Y + frame.H - base.H
			} else if ey < 0 {
				base.Y = frame.Y
			}
			base = jlxWinClamp(base, w, area)
			// Pulling a placed edge outward into the work area's edge
			// changes nothing, so the window stays maximized or snapped.
			outward = true
			if ex > 0 && tx <= frame.X+frame.W {
				outward = false
			}
			if ex < 0 && tx >= frame.X {
				outward = false
			}
			if ey > 0 && ty <= frame.Y+frame.H {
				outward = false
			}
			if ey < 0 && ty >= frame.Y {
				outward = false
			}
		}
		next := jlxResizeRect(base, tx, ty, ex, ey, jlxWinMinW(w, area), w.minH, area)
		if placed {
			// The saved rect can be wider than the snapped frame; keep the
			// restored window inside the work area even when the drag pulls
			// its edge past the frame.
			next = jlxWinClamp(next, w, area)
			if next == base && outward {
				frameMarkDirty()
				return
			}
			w.place = jlxPlaceNormal
		}
		w.rect = next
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
		if titleH := jlxM().titleH; jlx.drag.offY > titleH {
			jlx.drag.offY = titleH / 2
		}
	}
	w.rect.X, w.rect.Y = x-jlx.drag.offX, y-jlx.drag.offY
	w.rect = jlxWinClamp(w.rect, w, area)
	frameMarkDirty()
}

// jlxResizeRect is a normal window's rect with one edge or corner pulled to
// (x, y). The opposite edge stays put; the moving edge stops at the app's
// smallest size and at the work area. A corner pulls both of its edges. An
// edge let go near the middle of the work area takes that middle exactly, so
// two windows can meet there instead of leaving a thin gap.
func jlxResizeRect(rect sdl.Rect, x, y, ex, ey, minW, minH int32, area sdl.Rect) sdl.Rect {
	const snap = 6
	r := rect
	midX := area.X + area.W/2
	midY := area.Y + area.H/2
	if ex < 0 {
		right := rect.X + rect.W
		r.X = jlxClamp(x, area.X, right-minW)
		if right-minW >= midX && jlxAbsInt(int(r.X-midX)) <= snap {
			r.X = midX
		}
		r.W = right - r.X
	} else if ex > 0 {
		right := jlxClamp(x, rect.X+minW, area.X+area.W)
		if rect.X+minW <= midX && jlxAbsInt(int(right-midX)) <= snap {
			right = midX
		}
		r.W = right - rect.X
	}
	if ey < 0 {
		bottom := rect.Y + rect.H
		r.Y = jlxClamp(y, area.Y, bottom-minH)
		if bottom-minH >= midY && jlxAbsInt(int(r.Y-midY)) <= snap {
			r.Y = midY
		}
		r.H = bottom - r.Y
	} else if ey > 0 {
		bottom := jlxClamp(y, rect.Y+minH, area.Y+area.H)
		if rect.Y+minH <= midY && jlxAbsInt(int(bottom-midY)) <= snap {
			bottom = midY
		}
		r.H = bottom - rect.Y
	}
	return r
}

// jlxResizeEdgeSpec is one edge or corner of a window's resize rim. The
// table is the single source for its hit name, direction, pointer shape and
// corner label; the rim and hint geometry helpers read the direction here.
type jlxResizeEdgeSpec struct {
	name   string
	ex, ey int32
	cursor cursorShape
	corner string
}

// jlxResizeEdgeSpecs lists the four corners first, clockwise from the lower
// right, then the four edges. The corner order is the order Y and Tab cycle.
var jlxResizeEdgeSpecs = []jlxResizeEdgeSpec{
	{name: "resize-se", ex: 1, ey: 1, cursor: cursorSizeNWSE, corner: "SE"},
	{name: "resize-sw", ex: -1, ey: 1, cursor: cursorSizeNESW, corner: "SW"},
	{name: "resize-nw", ex: -1, ey: -1, cursor: cursorSizeNWSE, corner: "NW"},
	{name: "resize-ne", ex: 1, ey: -1, cursor: cursorSizeNESW, corner: "NE"},
	{name: "resize-n", ex: 0, ey: -1, cursor: cursorSizeV},
	{name: "resize-s", ex: 0, ey: 1, cursor: cursorSizeV},
	{name: "resize-e", ex: 1, ey: 0, cursor: cursorSizeH},
	{name: "resize-w", ex: -1, ey: 0, cursor: cursorSizeH},
}

func jlxResizeEdgeSpecForName(name string) (jlxResizeEdgeSpec, bool) {
	for _, spec := range jlxResizeEdgeSpecs {
		if spec.name == name {
			return spec, true
		}
	}
	return jlxResizeEdgeSpec{}, false
}

func jlxResizeEdgeSpecForDirection(ex, ey int32) (jlxResizeEdgeSpec, bool) {
	for _, spec := range jlxResizeEdgeSpecs {
		if spec.ex == ex && spec.ey == ey {
			return spec, true
		}
	}
	return jlxResizeEdgeSpec{}, false
}

// jlxResizeEdge reads a resize control's name: the edges the pointer pulls.
// ok is false for every other name.
func jlxResizeEdge(name string) (ex, ey int32, ok bool) {
	if spec, ok := jlxResizeEdgeSpecForName(name); ok {
		return spec.ex, spec.ey, true
	}
	return 0, 0, false
}

// jlxResizeCursorShape is the pointer's shape over an edge or corner.
func jlxResizeCursorShape(ex, ey int32) cursorShape {
	if spec, ok := jlxResizeEdgeSpecForDirection(ex, ey); ok {
		return spec.cursor
	}
	return cursorArrow
}

// jlxResizeRimRect is the hit band for one edge or corner.
func jlxResizeRimRect(frame sdl.Rect, ex, ey, edge, corner int32) sdl.Rect {
	switch {
	case ex == 0 && ey < 0:
		return sdl.Rect{X: frame.X + corner, Y: frame.Y, W: frame.W - 2*corner, H: edge}
	case ex == 0 && ey > 0:
		return sdl.Rect{X: frame.X + corner, Y: frame.Y + frame.H - edge, W: frame.W - 2*corner, H: edge}
	case ey == 0 && ex < 0:
		return sdl.Rect{X: frame.X, Y: frame.Y + corner, W: edge, H: frame.H - 2*corner}
	case ey == 0 && ex > 0:
		return sdl.Rect{X: frame.X + frame.W - edge, Y: frame.Y + corner, W: edge, H: frame.H - 2*corner}
	case ex < 0 && ey < 0:
		return sdl.Rect{X: frame.X, Y: frame.Y, W: corner, H: corner}
	case ex > 0 && ey < 0:
		return sdl.Rect{X: frame.X + frame.W - corner, Y: frame.Y, W: corner, H: corner}
	case ex < 0 && ey > 0:
		return sdl.Rect{X: frame.X, Y: frame.Y + frame.H - corner, W: corner, H: corner}
	case ex > 0 && ey > 0:
		return sdl.Rect{X: frame.X + frame.W - corner, Y: frame.Y + frame.H - corner, W: corner, H: corner}
	}
	return sdl.Rect{}
}

// jlxGripDragActive reports a drag that pulls the lower-right corner, the
// only drag that lights the grip.
func jlxGripDragActive(w *jlxWindow) bool {
	return w != nil && jlx.drag.win == w.id && jlx.drag.resize && jlx.drag.edgeX > 0 && jlx.drag.edgeY > 0
}

// jlxWinRestoreForAdjust gives a maximized or snapped window a normal rect to
// move or resize in. A window that only ever was maximized has a size made for
// a larger screen, so it starts from one that leaves room to work in.
func jlxWinRestoreForAdjust(w *jlxWindow, area sdl.Rect) {
	if w == nil || w.place == jlxPlaceNormal {
		return
	}
	w.place = jlxPlaceNormal
	if w.rect.W > area.W*4/5 {
		w.rect.W = area.W * 4 / 5
	}
	if w.rect.H > area.H*4/5 {
		w.rect.H = area.H * 4 / 5
	}
	w.rect.X = area.X + (area.W-w.rect.W)/2
	w.rect.Y = area.Y + (area.H-w.rect.H)/2
	w.rect = jlxWinClamp(w.rect, w, area)
}

// jlxWinResizeStep pulls the chosen edge or corner one step. dx and dy are the
// D-pad's direction; with the lower-right corner, Right and Down grow the
// window and Left and Up shrink it. The opposite edge stays put, and the
// window stops at its app's smallest size and at the work area.
func jlxWinResizeStep(w *jlxWindow, dx, dy, ex, ey int32) bool {
	if w == nil || (dx == 0 && dy == 0) {
		return false
	}
	area := jlxWorkArea()
	step := jlxS(24)
	rect := w.rect
	x, y := rect.X, rect.Y
	if ex > 0 {
		x = rect.X + rect.W + dx*step
	} else if ex < 0 {
		x = rect.X + dx*step
	}
	if ey > 0 {
		y = rect.Y + rect.H + dy*step
	} else if ey < 0 {
		y = rect.Y + dy*step
	}
	// A step on one axis must not snap the other edge to the middle.
	mx, my := ex, ey
	if dx == 0 {
		mx = 0
	}
	if dy == 0 {
		my = 0
	}
	rect = jlxResizeRect(rect, x, y, mx, my, jlxWinMinW(w, area), w.minH, area)
	rect = jlxWinClamp(rect, w, area)
	if rect == w.rect {
		return false
	}
	w.rect = rect
	return true
}

// jlxWinNudgeResize is the keyboard's direct resize: Super+Shift+arrow pulls
// the lower-right corner one step. A placed window first takes a normal
// rect, as the Resize menu row does.
func jlxWinNudgeResize(w *jlxWindow, dx, dy int32) {
	if w == nil {
		return
	}
	area := jlxWorkArea()
	restored := w.place != jlxPlaceNormal
	jlxWinRestoreForAdjust(w, area)
	if jlxWinResizeStep(w, dx, dy, 1, 1) {
		PlayNavSound()
	}
	if restored || dx != 0 || dy != 0 {
		frameMarkDirty()
	}
}

// jlxDrawResizeHint lights the edge or corner under the pointer, so a
// window's resize rim is visible before it is grabbed.
func jlxDrawResizeHint(r *sdl.Renderer, L jlxPalette, frame sdl.Rect, ex, ey, corner int32) {
	line := func(x, y, w, h int32) {
		if w <= 0 || h <= 0 {
			return
		}
		jlxSetColor(r, L.accent)
		_ = r.FillRect(&sdl.Rect{X: x, Y: y, W: w, H: h})
	}
	thick := jlxS(2)
	if ex < 0 {
		y, h := frame.Y+corner, frame.H-2*corner
		if ey != 0 {
			y, h = frame.Y, corner
			if ey > 0 {
				y = frame.Y + frame.H - corner
			}
		}
		line(frame.X, y, thick, h)
	} else if ex > 0 {
		y, h := frame.Y+corner, frame.H-2*corner
		if ey != 0 {
			y, h = frame.Y, corner
			if ey > 0 {
				y = frame.Y + frame.H - corner
			}
		}
		line(frame.X+frame.W-thick, y, thick, h)
	}
	if ey < 0 {
		x, w := frame.X+corner, frame.W-2*corner
		if ex != 0 {
			x, w = frame.X, corner
			if ex > 0 {
				x = frame.X + frame.W - corner
			}
		}
		line(x, frame.Y, w, thick)
	} else if ey > 0 {
		x, w := frame.X+corner, frame.W-2*corner
		if ex != 0 {
			x, w = frame.X, corner
			if ex > 0 {
				x = frame.X + frame.W - corner
			}
		}
		line(x, frame.Y+frame.H-thick, w, thick)
	}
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
	if d.resize {
		// A resize press or release is not part of a title double click.
		jlx.titleWin = 0
	}
	w := jlxWinByID(d.win)
	if w == nil || d.resize || !d.moved {
		return
	}
	// A drag that really moved is not half of a double click on the title.
	jlx.titleWin = 0
	area := jlxWorkArea()
	if y >= area.Y+area.H-7 {
		w.minimized = true
		PlayToggleSound()
		frameMarkDirty()
		return
	}
	if place := jlxSnapZone(x, y); place != jlxPlaceNormal {
		// The pointer put the window on an edge; its pre-drag rect is what
		// Restore size and Super+Down give back later.
		w.rect = d.restore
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
	jlxQuickLookReset()
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.controlCenter = false
	jlx.switcher.open = false
	jlxWinKeepFocus()
	jlxWinDropKeyboard()
	jlx.focusID = "menu:0"
	jlx.navFocus = true
	PlayToggleSound()
	frameMarkDirty()
}

// jlxWinMenu is a window's own menu: X on the pad, a right click on its
// title bar. What its app can do comes first (a terminal's Stop and history,
// an editor's Save), then where the window sits, then Close.
func jlxWinMenu(w *jlxWindow, x, y int32) {
	if w == nil {
		return
	}
	var items []jlxMenuItem
	switch {
	case w.kind == jlxWinTerm && w.term != nil:
		if w.term.running() {
			items = append(items, jlxMenuItem{label: "Stop the command", icon: "close", act: func(*Config) { jlxTermStop(w.term) }})
		}
		if len(w.term.history) > 0 {
			items = append(items, jlxMenuItem{label: "Command history", icon: "list", act: func(*Config) { jlxTermHistoryMenu(w) }})
		}
		// Clear is on the bar unless the bar was too narrow to hold it; then
		// this is where it stays reachable.
		if w.term.clearHidden {
			items = append(items, jlxMenuItem{label: "Clear the output", icon: "close", act: func(*Config) {
				jlxTermClear(w.term)
				jlx.focusID = jlxWinID(w, "in")
			}})
		}
	case w.kind == jlxWinCalc && w.calc != nil:
		if len(w.calc.history) > 0 {
			items = append(items, jlxMenuItem{label: "History", icon: "list", act: func(*Config) { jlxCalcHistoryMenu(w) }})
		}
	case w.kind == jlxWinEdit && w.edit != nil:
		items = append(items, jlxMenuItem{label: "Save", icon: "check", key: "Ctrl+S", act: func(*Config) { jlxEditSave(w) }})
	case w.kind == jlxWinFiles && w.files != nil:
		// The file manager's own actions: making things, acting on the
		// selected row, and listing the folder again.
		dir := w.files.dir
		items = append(items,
			jlxMenuItem{label: "New folder", icon: "folder", act: func(*Config) { jlxFilesNewFolder(w) }},
			jlxMenuItem{label: "New file", icon: "edit", act: func(c *Config) { jlxOpenEditorIn(c, dir) }},
		)
		if entry, ok := jlxFilesFocusedEntry(w); ok {
			items = append(items, jlxMenuItem{label: "Quick Look", icon: "search", key: "Space", act: func(*Config) { jlxQuickLookOpen(w, entry) }})
			items = append(items, jlxMenuItem{label: "Actions", icon: "files", act: func(*Config) {
				jlxFilesMenu(w, entry, x, y)
			}})
		}
		items = append(items, jlxMenuItem{label: "Refresh the list", icon: "refresh", act: func(*Config) { jlxFilesGo(w, dir) }})
		w.files.mu.Lock()
		filtering := w.files.filter != ""
		w.files.mu.Unlock()
		if filtering {
			items = append(items, jlxMenuItem{label: "Clear the filter", icon: "close", act: func(*Config) {
				jlxFilesClearFilter(w, false)
			}})
		}
	case w.kind == jlxWinLibrary && w.library != nil:
		items = append(items, jlxMenuItem{label: "Refresh the list", icon: "refresh", act: func(c *Config) {
			jlxRefreshApps(c)
			frameMarkDirty()
		}})
		if w.library.query != "" {
			items = append(items, jlxMenuItem{label: "Clear the search", icon: "close", act: func(*Config) {
				jlxClearSearch(w)
			}})
		}
	case w.kind == jlxWinBrowser && w.browser != nil:
		items = append(items, jlxBrowserMenuItems(w)...)
	case w.kind == jlxWinThemes:
		items = append(items,
			jlxMenuItem{label: "Next theme", icon: "palette", act: func(c *Config) {
				jlxThemeCycle(c)
			}},
			jlxMenuItem{label: "Next accent", icon: "colours", act: func(c *Config) {
				jlxAccentCycle(c)
			}})
		if jlxAccentName() != "theme" {
			items = append(items, jlxMenuItem{label: "Default accent", icon: "check", act: func(c *Config) {
				jlxAccentApply(c, "theme")
			}})
		}
		if jlxThemeName() != "dark" {
			items = append(items, jlxMenuItem{label: "Back to Dark", icon: "check", act: func(c *Config) {
				jlxThemeApply(c, "dark")
			}})
		}
	}
	if w.place == jlxPlaceNormal {
		items = append(items, jlxMenuItem{label: "Maximize", icon: "fullscreen", key: "Super+↑", act: func(*Config) { jlxWinSetPlace(w, jlxPlaceMax) }})
	} else {
		items = append(items, jlxMenuItem{label: "Restore size", icon: "fullscreen-exit", key: "Super+↓", act: func(*Config) { jlxWinSetPlace(w, jlxPlaceNormal) }})
	}
	items = append(items,
		jlxMenuItem{label: "Move", icon: "grid", key: "Alt+F7", act: func(*Config) { jlxAdjustBegin(w, false) }},
		jlxMenuItem{label: "Resize", icon: "fullscreen", key: "Alt+F8", act: func(*Config) { jlxAdjustBegin(w, true) }},
		jlxMenuItem{label: "Minimize", icon: "minus", key: "Alt+F9", act: func(*Config) { jlxWinMinimize(w) }},
		jlxMenuItem{label: "Snap left", icon: "back", key: "Super+←", act: func(*Config) { jlxWinSetPlace(w, jlxPlaceLeft) }},
		jlxMenuItem{label: "Snap right", icon: "forward", key: "Super+→", act: func(*Config) { jlxWinSetPlace(w, jlxPlaceRight) }},
		jlxMenuItem{label: "Move to next workspace", icon: "monitor", act: func(*Config) { jlxWinMoveWorkspace(w) }},
	)
	if w.kind == jlxWinView {
		items = append(items, jlxMenuItem{label: "Full screen", icon: "tv", act: func(c *Config) { jlxViewFullScreen(c) }})
	}
	items = append(items, jlxMenuItem{label: "Close", icon: "close", key: "Alt+F4", act: func(c *Config) { jlxWinClose(w, c) }})
	jlxMenuOpen(w.title, x, y, items)
}

func jlxDrawMenu(r *sdl.Renderer, config *Config, L jlxPalette) {
	m := jlxM()
	jlxAddHit("menu:bg", sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}, false, func(*Config) {
		jlx.menu.open = false
	})
	rowH := m.menuRowH
	headH := m.lineH[jlxRoleLabel] + 2*m.pad
	// As wide as its longest row needs, as tall as the screen allows: a row
	// that does not fit is left out rather than drawn off the panel.
	width := jlxS(264)
	for _, item := range jlx.menu.items {
		var tw int32
		if item.raw {
			tw = jlxTextWidthRaw(config, "body", item.label)
		} else {
			tw = jlxTextWidth(config, "body", item.label)
		}
		need := tw + m.icon + m.gap + 4*m.pad
		if item.key != "" {
			need += jlxTextWidthRaw(config, "caption", item.key) + 2*m.gap
		}
		if need > width {
			width = need
		}
	}
	if width > screenWidth-2*m.pad {
		width = screenWidth - 2*m.pad
	}
	count := len(jlx.menu.items)
	if fit := int((screenHeight - 2*m.pad - headH - m.pad) / rowH); count > fit {
		count = fit
	}
	height := headH + int32(count)*rowH + m.pad
	// Inside the work area where it fits there, so a menu opened at the
	// bottom of a window does not lie over the shelf.
	bounds := sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}
	if area := jlxWorkArea(); width+2*m.pad <= area.W && height+2*m.pad <= area.H {
		bounds = area
	}
	x := jlxClamp(jlx.menu.x, bounds.X+m.pad, bounds.X+bounds.W-width-m.pad)
	y := jlxClamp(jlx.menu.y, bounds.Y+m.pad, bounds.Y+bounds.H-height-m.pad)
	card := sdl.Rect{X: x, Y: y, W: width, H: height}
	jlxPanel(r, sdl.Rect{X: x + jlxS(4), Y: y + jlxS(6), W: width, H: height}, jlxS(14), sdl.Color{R: 0, G: 0, B: 0, A: 110}, sdl.Color{})
	jlxPanel(r, card, jlxS(14), L.surface, L.border)
	jlxAddHit("menu:card", card, false, nil)
	jlxTextRaw(r, config, "label", jlxTruncateRaw(config, "label", jlx.menu.title, width-4*m.pad), L.muted, x+2*m.pad, y+m.pad)
	for i := 0; i < count; i++ {
		item := jlx.menu.items[i]
		id := fmt.Sprintf("menu:%d", i)
		rect := sdl.Rect{X: x + m.pad, Y: y + headH + int32(i)*rowH, W: width - 2*m.pad, H: rowH - jlxS(4)}
		if jlx.focusID == id {
			jlxPanel(r, rect, jlxS(8), L.raised, L.accent)
		}
		iconDraw(r, item.icon, sdl.Rect{X: rect.X + m.pad, Y: rect.Y + (rect.H-m.icon)/2, W: m.icon, H: m.icon}, L.muted)
		textX := rect.X + m.pad + m.icon + m.gap
		room := rect.X + rect.W - m.pad - textX
		if item.key != "" {
			kw := jlxTextWidthRaw(config, "caption", item.key)
			kx := rect.X + rect.W - m.pad - kw
			jlxTextRaw(r, config, "caption", item.key, L.muted, kx, jlxMidY(rect.Y, rect.H, "caption"))
			room -= kw + 2*m.gap
		}
		if item.raw {
			jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", item.label, room), L.ink, textX, jlxMidY(rect.Y, rect.H, "body"))
		} else {
			jlxText(r, config, "body", jlxTruncate(config, "body", item.label, room), L.ink, textX, jlxMidY(rect.Y, rect.H, "body"))
		}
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
// one on top, and then the outline of where a moved window would snap. A
// window wholly under a maximized one is not painted at all.
func jlxDrawWindows(r *sdl.Renderer, config *Config, L jlxPalette) {
	first := 0
	for i := len(jlx.wins) - 1; i >= 0; i-- {
		if w := jlx.wins[i]; !w.minimized && w.workspace == jlx.workspace && w.place == jlxPlaceMax {
			first = i
			break
		}
	}
	for i := first; i < len(jlx.wins); i++ {
		if w := jlx.wins[i]; !w.minimized && w.workspace == jlx.workspace {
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

// jlxWinCovered reports whether a window is wholly behind a maximized one:
// nothing it draws can be seen.
func jlxWinCovered(w *jlxWindow) bool {
	seen := false
	for _, other := range jlx.wins {
		if other == w {
			seen = true
			continue
		}
		if other.workspace != w.workspace {
			continue
		}
		if seen && !other.minimized && other.place == jlxPlaceMax {
			return true
		}
	}
	return false
}

func jlxDrawWindow(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow) {
	m := jlxM()
	frame := jlxWinFrame(w)
	active := jlx.activeWin == w.id
	radius := m.radius + jlxS(4)
	if w.place != jlxPlaceNormal {
		radius = 0
	} else {
		// A soft, diffuse shadow under a floating window: more thin layers at
		// lower alpha read like natural light and falloff without a blur pass
		// the handheld cannot afford.
		for i := int32(6); i >= 1; i-- {
			spread := i * jlxS(2)
			shadow := sdl.Rect{X: frame.X - spread/2, Y: frame.Y + jlxS(3) + spread/2, W: frame.W + spread, H: frame.H + spread}
			jlxPanel(r, shadow, radius+spread, sdl.Color{R: 0, G: 0, B: 0, A: uint8(6 + (7-i)*4)}, sdl.Color{})
		}
	}
	fill := L.surface
	fill.A = 255
	border := L.border
	if active {
		border = jlxMix(L.border, L.accent2, 0.55)
	}
	jlxPanel(r, frame, radius, fill, border)
	jlxAddHit(jlxWinID(w, "frame"), frame, false, nil)

	bar := sdl.Rect{X: frame.X + m.border, Y: frame.Y + m.border, W: frame.W - 2*m.border, H: m.titleH - m.border}
	barFill := L.surface2
	if active {
		barFill = jlxMix(L.surface2, L.raised, 0.55)
	}
	if radius > 0 {
		fillRoundedRect(r, bar.X, bar.Y, bar.W, bar.H, radius-m.border, barFill)
		jlxSetColor(r, barFill)
		_ = r.FillRect(&sdl.Rect{X: bar.X, Y: bar.Y + bar.H/2, W: bar.W, H: bar.H - bar.H/2})
	} else {
		jlxSetColor(r, barFill)
		_ = r.FillRect(&bar)
	}
	// A hairline under the title bar separates the chrome from the page,
	// the way a macOS toolbar does, instead of a coloured slab across it.
	hair := jlxMix(barFill, L.border, 0.45)
	hair.A = 170
	jlxSetColor(r, hair)
	_ = r.FillRect(&sdl.Rect{X: bar.X, Y: bar.Y + bar.H - 1, W: bar.W, H: 1})
	jlxAddHit(jlxWinID(w, "title"), bar, false, nil)

	body := jlxWinBody(frame)
	w.note = ""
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
	// The title buttons are added after the resize rim, so their whole hit
	// stays a button. macOS layout: traffic lights on the left (close, min,
	// max) and the title centred in the bar.
	type titleButton struct {
		id   string
		rect sdl.Rect
		act  func(*Config)
	}
	var titleButtons []titleButton
	d := bar.H - 2*jlxS(6)
	if d > jlxS(15) {
		d = jlxS(15)
	}
	if d < jlxS(9) {
		d = jlxS(9)
	}
	gap := jlxS(6)
	if gap > d/2 {
		gap = d / 2
	}
	if gap < jlxS(3) {
		gap = jlxS(3)
	}
	lightX := bar.X + jlxS(10)
	addLight := func(name, icon string, fill sdl.Color, act func(*Config)) {
		cy := bar.Y + (bar.H-d)/2
		circle := sdl.Rect{X: lightX, Y: cy, W: d, H: d}
		id := jlxWinID(w, name)
		base := fill
		if !active {
			base = jlxMix(L.border, L.muted, 0.35)
		}
		if jlx.focusID == id {
			ring := sdl.Rect{X: circle.X - jlxS(3), Y: circle.Y - jlxS(3), W: d + 2*jlxS(3), H: d + 2*jlxS(3)}
			fillRoundedRect(r, ring.X, ring.Y, ring.W, ring.H, ring.W/2, L.accent)
		}
		fillRoundedRect(r, circle.X, circle.Y, circle.W, circle.H, d/2, base)
		glyph := d * 7 / 10
		glyphInk := sdl.Color{R: 22, G: 22, B: 26, A: 170}
		if !active {
			glyphInk = sdl.Color{R: 40, G: 44, B: 52, A: 80}
		}
		if jlx.focusID == id {
			glyphInk.A = 235
		}
		iconDraw(r, icon, sdl.Rect{X: circle.X + (d-glyph)/2, Y: circle.Y + (d-glyph)/2, W: glyph, H: glyph}, glyphInk)
		hit := sdl.Rect{X: lightX - jlxS(2), Y: bar.Y + jlxS(2), W: d + jlxS(4), H: bar.H - jlxS(4)}
		titleButtons = append(titleButtons, titleButton{id: id, rect: hit, act: act})
		lightX += d + gap
	}
	addLight("close", "close", sdl.Color{R: 255, G: 95, B: 87, A: 255}, func(c *Config) { jlxWinClose(w, c) })
	addLight("min", "minus", sdl.Color{R: 254, G: 188, B: 46, A: 255}, func(*Config) { jlxWinMinimize(w) })
	maxIcon := "fullscreen"
	if w.place != jlxPlaceNormal {
		maxIcon = "fullscreen-exit"
	}
	addLight("max", maxIcon, sdl.Color{R: 40, G: 200, B: 64, A: 255}, func(*Config) { jlxWinToggleMax(w) })
	lightsEnd := lightX
	right := bar.X + bar.W - m.pad
	if w.kind == jlxWinView {
		fw := m.titleBtn * 3 / 4
		if fw < jlxS(24) {
			fw = jlxS(24)
		}
		fullRect := sdl.Rect{X: right - fw, Y: bar.Y + (bar.H-fw)/2, W: fw, H: fw}
		id := jlxWinID(w, "full")
		border := L.border
		if jlx.focusID == id {
			border = L.accent
		}
		jlxPanel(r, fullRect, jlxS(7), L.raised, border)
		iconDraw(r, "tv", sdl.Rect{X: fullRect.X + fw/4, Y: fullRect.Y + fw/4, W: fw / 2, H: fw / 2}, ink)
		titleButtons = append(titleButtons, titleButton{id: id, rect: fullRect, act: func(c *Config) { jlxViewFullScreen(c) }})
		right = fullRect.X - m.gap
	}
	titleLeft := lightsEnd + m.gap
	titleRight := right
	if note := w.note; note != "" {
		if noteRoom := (titleRight - titleLeft) * 2 / 5; noteRoom > jlxS(120) {
			note = jlxTruncateRaw(config, "caption", note, noteRoom)
			nw := jlxTextWidthRaw(config, "caption", note)
			jlxTextRaw(r, config, "caption", note, L.muted, titleRight-nw, jlxMidY(bar.Y, bar.H, "caption"))
			titleRight -= nw + 2*m.gap
		}
	}
	if room := titleRight - titleLeft; room > jlxS(40) {
		title := jlxTruncateRaw(config, "label", w.title, room)
		tw := jlxTextWidthRaw(config, "label", title)
		jlxTextRaw(r, config, "label", title, ink, titleLeft+(room-tw)/2, jlxMidY(bar.Y, bar.H, "label"))
	}

	edge, corner := jlxS(12), jlxS(26)
	px, py := jlxPointer()
	pointerOn := jlx.pointer.shown && !jlxModalOpen()
	overTitleButton := false
	for _, b := range titleButtons {
		if pointInRect(px, py, b.rect) {
			overTitleButton = true
			break
		}
	}
	if w.place == jlxPlaceNormal {
		grip := sdl.Rect{X: frame.X + frame.W - m.grip, Y: frame.Y + frame.H - m.grip, W: m.grip, H: m.grip}
		gripColor := L.muted
		if (pointerOn && !overTitleButton && pointInRect(px, py, grip)) || jlxGripDragActive(w) {
			gripColor = L.accent
		}
		jlxSetColor(r, gripColor)
		for i := int32(0); i < 3; i++ {
			off := (m.grip - 8) * (i + 1) / 4
			_ = r.DrawLine(grip.X+off, grip.Y+grip.H-5, grip.X+grip.W-5, grip.Y+off)
		}
	}
	// Every edge and corner pulls its side, on a normal window and on a
	// maximized or snapped one. They come after the title bar and the body,
	// so the rim resizes over them; the title buttons and the grip are added
	// after the rim and keep their own area. The rim is wide enough to take
	// with a pointer a stick moves, which no 9 pixels were.
	for _, spec := range jlxResizeEdgeSpecs {
		rect := jlxResizeRimRect(frame, spec.ex, spec.ey, edge, corner)
		jlxAddHit(jlxWinID(w, spec.name), rect, false, nil)
		if pointerOn && !overTitleButton && pointInRect(px, py, rect) {
			jlxDrawResizeHint(r, L, frame, spec.ex, spec.ey, corner)
		}
	}
	if w.place == jlxPlaceNormal {
		grip := sdl.Rect{X: frame.X + frame.W - m.grip, Y: frame.Y + frame.H - m.grip, W: m.grip, H: m.grip}
		jlxAddHit(jlxWinID(w, "grip"), grip, false, nil)
	}
	for _, b := range titleButtons {
		jlxAddHit(b.id, b.rect, true, b.act)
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
	case jlxWinLibrary:
		jlxDrawLibrary(r, config, L, w, body)
	case jlxWinThemes:
		jlxDrawThemes(r, config, L, w, body)
	case jlxWinInstaller:
		jlxDrawInstaller(r, config, L, w, body)
	case jlxWinBrowser:
		jlxDrawBrowser(r, config, L, w, body)
	case jlxWinWallpapers:
		jlxDrawWallpapers(r, config, L, w, body)
	case jlxWinClockApp:
		jlxDrawClockApp(r, config, L, w, body)
	case jlxWinForeign:
		jlxDrawForeign(r, config, L, w, body)
	case jlxWinHelp:
		jlxDrawHelp(r, config, L, w, body)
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
	case jlxWinLibrary:
		return jlxLibraryKey(w, e, config)
	case jlxWinBrowser:
		return jlxBrowserKey(w, e, config)
	case jlxWinSettings, jlxWinStore, jlxWinTasks, jlxWinThemes, jlxWinInstaller, jlxWinHelp:
		switch e.Keysym.Sym {
		case sdl.K_UP:
			return jlxListStep(w, -1)
		case sdl.K_DOWN:
			return jlxListStep(w, 1)
		case sdl.K_PAGEUP:
			return jlxListPage(w, -1)
		case sdl.K_PAGEDOWN:
			return jlxListPage(w, 1)
		}
	}
	return false
}

// jlxWinPad gives a pad button to the focused window, for the few that mean
// something inside one: the D-pad on a list scrolls it, on text moves the
// caret, in a terminal's output scrolls back.
func jlxWinPad(w *jlxWindow, button uint8, config *Config) bool {
	switch w.kind {
	case jlxWinEdit:
		return jlxEditPad(w, button)
	case jlxWinTerm:
		return jlxTermPad(w, button)
	case jlxWinBrowser:
		return jlxBrowserPad(w, button, config)
	case jlxWinFiles, jlxWinSettings, jlxWinStore, jlxWinTasks, jlxWinLibrary, jlxWinThemes, jlxWinInstaller, jlxWinHelp:
		switch button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			return jlxListStep(w, -1)
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			return jlxListStep(w, 1)
		}
	}
	return false
}

// jlxWinPage scrolls a window by a page: L2 and R2 with no pointer on screen,
// the job a right stick does where there is one. dir is -1 for up.
func jlxWinPage(w *jlxWindow, dir int) {
	switch w.kind {
	case jlxWinTerm:
		jlxTermScroll(w.term, -dir*jlxTermPageRows(w.term))
	case jlxWinEdit:
		page := w.edit.shown - 1
		if page < 1 {
			page = 1
		}
		jlxEditMove(w, 0, dir*page)
	case jlxWinFiles, jlxWinSettings, jlxWinStore, jlxWinTasks, jlxWinLibrary, jlxWinThemes, jlxWinInstaller, jlxWinHelp:
		jlxListPage(w, dir)
	case jlxWinForeign:
		// The embedded program owns its own scrolling.
	case jlxWinBrowser:
		jlxBrowserPage(w, dir)
	}
	frameMarkDirty()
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
	case jlxWinLibrary:
		jlxLibraryText(w, text)
	case jlxWinFiles:
		jlxFilesText(w, text)
	case jlxWinBrowser:
		jlxBrowserText(w, text)
	case jlxWinInstaller:
		jlxPkgText(w, text)
	case jlxWinHelp:
		jlxHelpText(w, text)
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
	case jlxWinLibrary:
		jlxLibraryBackspace(w)
	case jlxWinFiles:
		jlxFilesBackspace(w)
	case jlxWinBrowser:
		jlxBrowserBackspace(w)
	case jlxWinInstaller:
		jlxPkgBackspace(w)
	case jlxWinHelp:
		jlxHelpBackspace(w)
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
	case jlxWinLibrary:
		jlxLibraryEnter(w, config)
	case jlxWinFiles:
		// A rename commits; the filter otherwise opens its first match.
		jlxFilesEnter(w, config)
	case jlxWinBrowser:
		jlxBrowserEnter(w, config)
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
	case jlxWinLibrary:
		if w.library != nil {
			return w.library.query
		}
	case jlxWinHelp:
		if w.help != nil {
			return w.help.query
		}
	case jlxWinFiles:
		if w.files != nil {
			w.files.mu.Lock()
			defer w.files.mu.Unlock()
			if w.files.renameActive {
				return w.files.renameName
			}
			if w.files.filterOn {
				return w.files.filter
			}
		}
	case jlxWinBrowser:
		return jlxBrowserTyping(w)
	}
	return ""
}

// jlxWinScroll scrolls a window's content by rows (positive is down).
func jlxWinScroll(w *jlxWindow, rows int32) {
	switch w.kind {
	case jlxWinTerm:
		jlxTermScroll(w.term, -int(rows))
	case jlxWinEdit:
		w.edit.top += int(rows)
	case jlxWinBrowser:
		jlxBrowserScroll(w, rows)
	default:
		w.scroll += rows
	}
	frameMarkDirty()
}

// jlxWinBack is B (or a right click) inside a window. It reports whether the
// window had somewhere to go back to; B never closes a window by itself.
func jlxWinBack(w *jlxWindow, config *Config) bool {
	switch w.kind {
	case jlxWinFiles:
		if w.files != nil {
			w.files.mu.Lock()
			renaming := w.files.renameActive
			filtering := w.files.filterOn
			w.files.mu.Unlock()
			if renaming {
				jlxFilesCancelRename(w)
				return true
			}
			if filtering && jlx.focusID == jlxWinID(w, "filter") {
				// Back on the filter field clears the filter, as it cancels
				// a rename; the next press goes up a folder.
				jlxFilesClearFilter(w, false)
				return true
			}
		}
		return jlxFilesUp(w)
	case jlxWinTerm:
		// From the scrollback, back to the line being typed.
		if jlxHitName(jlx.focusID) == "out" {
			w.term.scroll = 0
			jlx.focusID = jlxWinID(w, "in")
			frameMarkDirty()
			return true
		}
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
	if w.kind == jlxWinHelp {
		next = jlxHelpSkipHeading(jlxHelpRows(w), next, delta)
	}
	if next < 0 || next >= jlxListCount(w) {
		return false
	}
	jlxListFocus(w, next)
	return true
}

// jlxListFocus puts the focus on a row and scrolls it into view.
func jlxListFocus(w *jlxWindow, row int) {
	if row < int(w.scroll) {
		w.scroll = int32(row)
	}
	if w.rows > 0 && row >= int(w.scroll)+w.rows {
		w.scroll = int32(row - w.rows + 1)
	}
	// A section's first row brings its heading into view with it: the ring
	// never rests on a heading, so nothing else would scroll back to one.
	if w.kind == jlxWinHelp && row > 0 && int(w.scroll) == row {
		if rows := jlxHelpRows(w); row < len(rows) && rows[row-1].header {
			w.scroll--
		}
	}
	jlx.focusID = jlxWinID(w, "row:"+strconv.Itoa(row))
	jlx.navFocus = true
	PlayNavSound()
	frameMarkDirty()
}

// jlxListPage moves the focus a page of rows, stopping at the list's ends.
// With the focus elsewhere in the window (a toolbar) it lands on the list.
func jlxListPage(w *jlxWindow, dir int) bool {
	count := jlxListCount(w)
	if count == 0 {
		return false
	}
	page := w.rows - 1
	if page < 1 {
		page = 1
	}
	row := int(w.scroll)
	prefix := jlxWinID(w, "row:")
	if strings.HasPrefix(jlx.focusID, prefix) {
		if idx, err := strconv.Atoi(strings.TrimPrefix(jlx.focusID, prefix)); err == nil {
			row = idx + dir*page
		}
	}
	if row < 0 {
		row = 0
	}
	if row >= count {
		row = count - 1
	}
	if w.kind == jlxWinHelp {
		rows := jlxHelpRows(w)
		if at := jlxHelpSkipHeading(rows, row, dir); at >= 0 && at < len(rows) {
			row = at
		} else {
			row = jlxHelpSkipHeading(rows, row, -dir)
		}
	}
	jlxListFocus(w, row)
	return true
}

// jlxListCount is how many rows the window's list has.
func jlxListCount(w *jlxWindow) int {
	switch w.kind {
	case jlxWinFiles:
		if w.files != nil {
			// The rows the D-pad can walk are the ones drawn: the filtered view.
			return len(jlxFilesView(w.files))
		}
	case jlxWinSettings:
		return jlxSettingsCount
	case jlxWinStore:
		return len(jlx.store)
	case jlxWinTasks:
		return len(jlxTaskRows())
	case jlxWinLibrary:
		if w.library != nil {
			return len(jlxLibraryRows(w, appConfig))
		}
	case jlxWinThemes:
		return len(jlxThemeOrder)
	case jlxWinWallpapers:
		return len(jlxWallpaperChoices())
	case jlxWinInstaller:
		if w.pkg == nil {
			return len(jlxPkgRows(jlxPkgCatAll, ""))
		}
		return len(jlxPkgRows(w.pkg.category, w.pkg.query))
	case jlxWinHelp:
		return len(jlxHelpRows(w))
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

// jlxWinCascade arranges every window on this workspace in a staggered stack,
// restoring any that were minimized, so they can be reached one at a time.
func jlxWinCascade() {
	wins := jlxWinsHere()
	if len(wins) == 0 {
		return
	}
	area := jlxWorkArea()
	for _, w := range wins {
		if w.minimized {
			w.minimized = false
		}
		w.place = jlxPlaceNormal
	}
	step := jlxS(28)
	cw := area.W * 2 / 3
	ch := area.H * 2 / 3
	if cw < 320 {
		cw = 320
	}
	if ch < 240 {
		ch = 240
	}
	for i, w := range wins {
		x := area.X + int32(i)*step
		y := area.Y + int32(i)*step
		if x+cw > area.X+area.W {
			x = area.X
		}
		if y+ch > area.Y+area.H {
			y = area.Y
		}
		w.rect = sdl.Rect{X: x, Y: y, W: cw, H: ch}
	}
	frameMarkDirty()
	PlayActivateSound()
}

// jlxWinTile splits this workspace between every window in a grid, restoring
// any that were minimized.
func jlxWinTile() {
	wins := jlxWinsHere()
	if len(wins) == 0 {
		return
	}
	area := jlxWorkArea()
	for _, w := range wins {
		if w.minimized {
			w.minimized = false
		}
		w.place = jlxPlaceNormal
	}
	n := len(wins)
	cols := 1
	for cols*cols < n {
		cols++
	}
	rows := (n + cols - 1) / cols
	cw := area.W / int32(cols)
	ch := area.H / int32(rows)
	if cw < 160 {
		cw = 160
	}
	if ch < 120 {
		ch = 120
	}
	for i, w := range wins {
		c := i % cols
		r := i / cols
		w.rect = sdl.Rect{X: area.X + int32(c)*cw, Y: area.Y + int32(r)*ch, W: cw, H: ch}
	}
	frameMarkDirty()
	PlayActivateSound()
}
