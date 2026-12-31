package main

// jukalinux_workspaces.go — the desktop's four workspaces and the Task view.
//
// Every desktop has workspaces the way a PC has them: four places for windows
// to live, one on screen at a time. A window keeps running on its workspace
// while another is shown; a terminal goes on printing, the JukaHub window goes
// on playing. The shelf and Start show what is on the workspace on screen, and
// the window switcher and Alt+Tab stay inside it.
//
// The Task view is the overview: four cards, one per workspace, each listing
// the windows there. Press one to go there (and to that window), or use the
// tray's four dots, Super+Tab, Ctrl+Alt+Left/Right, or the window menu's Move
// to next workspace to put a window somewhere else. The choice is saved with
// the session, so a restart comes back to the same workspace with every window
// where its owner left it.
//
// The names are the interface's: jlxWorkspaceName reads "Workspace 1" through
// the catalogue, and the Task view's few words are translated too.

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxWorkspaces is fixed: four is what a 5" panel's overview and a pad can
// show at once without a paging rule of its own.
const jlxWorkspaces = 4

func jlxWorkspaceClamp(n int) int {
	if n < 0 {
		return 0
	}
	if n >= jlxWorkspaces {
		return jlxWorkspaces - 1
	}
	return n
}

// jlxWorkspaceName is "Workspace 1" … in the interface language.
func jlxWorkspaceName(n int) string {
	return fmt.Sprintf(uiT("Workspace %d"), jlxWorkspaceClamp(n)+1)
}

// jlxWinsHere is the windows on the workspace on screen, bottom of the stack
// first, as jlx.wins keeps them.
func jlxWinsHere() []*jlxWindow {
	out := make([]*jlxWindow, 0, len(jlx.wins))
	for _, w := range jlx.wins {
		if w.workspace == jlx.workspace {
			out = append(out, w)
		}
	}
	return out
}

// jlxWinsHereTopFirst is the same list with the window used last first: what
// the shelf, Start and the switcher read.
func jlxWinsHereTopFirst() []*jlxWindow {
	out := jlxWinsHere()
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// jlxWinsInWorkspace is the windows of one workspace, used last first. The
// Task view draws each card from it, including the workspaces that are not on
// screen.
func jlxWinsInWorkspace(n int) []*jlxWindow {
	out := make([]*jlxWindow, 0, len(jlx.wins))
	for i := len(jlx.wins) - 1; i >= 0; i-- {
		if jlx.wins[i].workspace == n {
			out = append(out, jlx.wins[i])
		}
	}
	return out
}

// jlxWorkspaceGo shows another workspace. The windows that were on screen step
// aside with their workspace; nothing is minimized or closed. The focus goes
// to the tray's dots, from where the pad can walk the desktop or open the Task
// view again.
func jlxWorkspaceGo(n int) {
	if jlx.screen != jlxScreenDesktop {
		return
	}
	n = jlxWorkspaceClamp(n)
	if n == jlx.workspace {
		if jlx.taskView {
			jlxTaskViewClose()
		}
		return
	}
	jlxWinKeepFocus()
	jlxWinDropKeyboard()
	jlx.workspace = n
	jlx.activeWin = 0
	jlx.focusID = "tb:taskview"
	jlx.navFocus = true
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	jlx.clockOpen = false
	jlxQuickLookReset()
	jlx.switcher.open = false
	jlx.taskView = false
	jlx.adjust = jlxAdjust{}
	jlx.drag = jlxDrag{}
	// A workspace with windows comes back with its front window ready for
	// the keyboard, not with the focus stranded on the tray. It is already
	// the top visible window, so it is given the focus without a raise:
	// jlxWinActivate may be the caller, and re-entering it would reorder
	// the stack under its loop.
	if top := jlxWinTop(); top != nil {
		jlx.activeWin = top.id
		jlx.focusID = top.focus
		jlx.navFocus = false
	}
	PlayNavSound()
	frameMarkDirty()
}

// jlxWorkspaceStep moves one workspace forward (1) or back (-1), wrapping.
func jlxWorkspaceStep(delta int) {
	jlxWorkspaceGo((jlx.workspace + delta + jlxWorkspaces) % jlxWorkspaces)
}

// jlxWinMoveWorkspace sends a window to the next workspace. It stays open;
// only its place changes, and the focus moves to the next window here when
// the one moved was in front.
func jlxWinMoveWorkspace(w *jlxWindow) {
	if w == nil {
		return
	}
	w.workspace = (w.workspace + 1) % jlxWorkspaces
	if w.workspace != jlx.workspace && jlx.activeWin == w.id {
		jlxWinKeepFocus()
		jlxWinDropKeyboard()
		jlx.activeWin = 0
		jlx.focusID = ""
		if top := jlxWinTop(); top != nil {
			jlxWinActivate(top.id)
		}
	}
	jlxNotice(fmt.Sprintf(uiT("Moved to %s"), jlxWorkspaceName(w.workspace)), false)
	PlayActivateSound()
	frameMarkDirty()
}

// ── Task view ────────────────────────────────────────────────────────────

// jlxTaskViewOpen shows the overview: four cards, one per workspace, with the
// windows each holds. The window that had the focus keeps it behind the cards,
// and gets it back when the view closes.
func jlxTaskViewOpen() {
	if jlx.screen != jlxScreenDesktop || jlxPrivacyCurtainActive() {
		return
	}
	jlxWinKeepFocus()
	jlxWinDropKeyboard()
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	jlx.clockOpen = false
	jlxQuickLookReset()
	jlx.notifyPanel = false
	jlx.controlCenter = false
	jlx.switcher.open = false
	jlx.adjust = jlxAdjust{}
	jlx.taskView = true
	jlx.focusID = fmt.Sprintf("tv:ws:%d", jlxWorkspaceClamp(jlx.workspace))
	jlx.navFocus = true
	PlayToggleSound()
	frameMarkDirty()
}

func jlxTaskViewClose() {
	if !jlx.taskView {
		return
	}
	jlx.taskView = false
	if w := jlxActiveWindow(); w != nil && w.focus != "" {
		jlx.focusID = w.focus
	} else {
		jlx.focusID = "tb:taskview"
	}
	jlx.navFocus = true
	PlayBackSound()
	frameMarkDirty()
}

// jlxTaskViewPick goes to a workspace, and to a window on it when one is
// given. Picking a window is the same road as picking its shelf icon: the
// workspace changes first, then the window comes forward.
func jlxTaskViewPick(workspace, winID int) {
	w := jlxWinByID(winID)
	if winID != 0 && w == nil {
		return
	}
	jlx.taskView = false
	if workspace != jlx.workspace {
		jlxWorkspaceGo(workspace)
	}
	if w != nil {
		jlxWinActivate(w.id)
	} else {
		jlx.focusID = "tb:taskview"
		jlx.navFocus = true
	}
	PlayActivateSound()
	frameMarkDirty()
}

// jlxTaskViewMenu is X in the Task view: it closes the window the focus is on
// and stays in the overview, as the window switcher does.
func jlxTaskViewMenu(config *Config) {
	if !strings.HasPrefix(jlx.focusID, "tv:win:") {
		return
	}
	id, err := strconv.Atoi(strings.TrimPrefix(jlx.focusID, "tv:win:"))
	if err != nil {
		return
	}
	if w := jlxWinByID(id); w != nil {
		jlxWinClose(w, config)
		frameMarkDirty()
	}
}

// jlxTaskViewCard is one card's geometry, in the 2×2 grid the overview uses.
func jlxTaskViewCard(i int) sdl.Rect {
	m := jlxM()
	area := jlxWorkArea()
	inset := 2 * m.pad
	headH := m.lineH[jlxRoleHeading] + m.gap
	hintH := jlxHintPillH() + m.pad
	gridTop := area.Y + inset + headH
	gridH := area.Y + area.H - inset - hintH - gridTop
	cardW := (area.W - 2*inset - m.gap) / 2
	cardH := (gridH - m.gap) / 2
	col, row := int32(i%2), int32(i/2)
	return sdl.Rect{
		X: area.X + inset + col*(cardW+m.gap),
		Y: gridTop + row*(cardH+m.gap),
		W: cardW, H: cardH,
	}
}

// jlxDrawWorkspaceDots paints the tray's four dots: the workspace on screen
// is the filled one. The whole group is one control that opens the Task view.
func jlxDrawWorkspaceDots(r *sdl.Renderer, L jlxPalette, rect sdl.Rect) {
	dot, gap := jlxS(7), jlxS(4)
	w := jlxWorkspaceDotsW()
	x := rect.X + (rect.W-w)/2
	y := rect.Y + (rect.H-dot)/2
	for i := 0; i < jlxWorkspaces; i++ {
		ink := L.muted
		if i == jlx.workspace {
			ink = L.accent
		}
		jlxPanel(r, sdl.Rect{X: x + int32(i)*(dot+gap), Y: y, W: dot, H: dot}, dot/2, ink, sdl.Color{})
	}
}

// jlxMoreLabel says how many windows a Task view card leaves out, in the
// user's language. The plus is a sign, not a word.
func jlxMoreLabel(n int) string {
	return "+" + fmt.Sprintf(uiT("%d more"), n)
}

// jlxWorkspaceDotsW is the four dots' width, with their gaps.
func jlxWorkspaceDotsW() int32 {
	dot, gap := jlxS(7), jlxS(4)
	return int32(jlxWorkspaces)*dot + int32(jlxWorkspaces-1)*gap
}

// jlxTaskViewCardRows is how many window rows one card has room for.
func jlxTaskViewCardRows(card sdl.Rect) int {
	m := jlxM()
	top := card.Y + m.pad + (m.rowH - jlxS(4)) + m.gap
	room := card.Y + card.H - m.pad - top
	n := int(room / m.rowH)
	if n < 0 {
		n = 0
	}
	if n > 3 {
		n = 3
	}
	return n
}

func jlxDrawTaskView(r *sdl.Renderer, config *Config, L jlxPalette) {
	if r == nil || !jlx.taskView {
		return
	}
	m := jlxM()
	area := jlxWorkArea()
	inset := 2 * m.pad
	jlxAddHit("tv:bg", sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}, false, func(*Config) {
		jlxTaskViewClose()
	})
	jlxSetColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 225})
	_ = r.FillRect(&sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight})

	// A solid band under the heading: a window's title bar behind the view
	// must not read through its title.
	headH := m.lineH[jlxRoleHeading] + m.gap
	band := L.surface
	band.A = 255
	jlxPanel(r, sdl.Rect{X: area.X, Y: area.Y, W: area.W, H: inset + headH}, 0, band, sdl.Color{})
	jlxText(r, config, "heading", "Task view", L.ink, area.X+inset, area.Y+inset)
	hintH := jlxHintPillH()
	for i := 0; i < jlxWorkspaces; i++ {
		card := jlxTaskViewCard(i)
		here := i == jlx.workspace
		fill := L.surface
		fill.A = 255
		border := L.border
		if here {
			border = L.accent
		}
		jlxPanel(r, sdl.Rect{X: card.X + jlxS(4), Y: card.Y + jlxS(6), W: card.W, H: card.H}, jlxS(16), sdl.Color{R: 0, G: 0, B: 0, A: 100}, sdl.Color{})
		jlxPanel(r, card, jlxS(16), fill, border)
		if here {
			// A second ring, as on the focused card of the window switcher.
			jlxPanel(r, sdl.Rect{X: card.X + 2, Y: card.Y + 2, W: card.W - 4, H: card.H - 4}, jlxS(14), L.raised, L.accent)
		}

		wins := jlxWinsInWorkspace(i)
		head := sdl.Rect{X: card.X + m.pad, Y: card.Y + m.pad, W: card.W - 2*m.pad, H: m.rowH - jlxS(4)}
		id := fmt.Sprintf("tv:ws:%d", i)
		headBorder := sdl.Color{}
		if jlx.focusID == id {
			headBorder = L.accent
		}
		jlxPanel(r, head, jlxS(8), L.raised, headBorder)
		iconDraw(r, "monitor", sdl.Rect{X: head.X + m.pad, Y: head.Y + (head.H-m.icon)/2, W: m.icon, H: m.icon}, L.accent)
		textX := head.X + m.pad + m.icon + m.gap
		label := jlxWorkspaceName(i)
		room := head.X + head.W - m.pad - textX
		jlxText(r, config, "body", jlxTruncate(config, "body", label, room), L.ink, textX, jlxMidY(head.Y, head.H, "body"))
		count := strconv.Itoa(len(wins))
		jlxTextRaw(r, config, "caption", count, L.muted, head.X+head.W-m.pad-jlxTextWidthRaw(config, "caption", count), jlxMidY(head.Y, head.H, "caption"))
		n := i
		jlxAddHit(id, head, true, func(*Config) { jlxTaskViewPick(n, 0) })

		rowsY := head.Y + head.H + m.gap
		if len(wins) == 0 {
			jlxText(r, config, "caption", jlxTruncate(config, "caption", "No windows here.", card.W-2*m.pad), L.muted, card.X+m.pad, jlxMidY(rowsY, m.rowH, "caption"))
			continue
		}
		shown := jlxTaskViewCardRows(card)
		for j, w := range wins {
			if j >= shown {
				break
			}
			row := sdl.Rect{X: card.X + m.pad, Y: rowsY + int32(j)*m.rowH, W: card.W - 2*m.pad, H: m.rowH - jlxS(2)}
			rid := fmt.Sprintf("tv:win:%d", w.id)
			rowBorder := sdl.Color{}
			if jlx.focusID == rid {
				rowBorder = L.accent
				jlxPanel(r, row, jlxS(7), L.raised, rowBorder)
			}
			iconDraw(r, w.icon, sdl.Rect{X: row.X + m.pad, Y: row.Y + (row.H-m.icon)/2, W: m.icon, H: m.icon}, L.muted)
			tx := row.X + m.pad + m.icon + m.gap
			jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", w.title, row.X+row.W-m.pad-tx), L.ink, tx, jlxMidY(row.Y, row.H, "body"))
			win := w
			jlxAddHit(rid, row, true, func(*Config) { jlxTaskViewPick(win.workspace, win.id) })
		}
		if len(wins) > shown {
			more := jlxMoreLabel(len(wins) - shown)
			mr := sdl.Rect{X: card.X + m.pad, Y: rowsY + int32(shown)*m.rowH, W: card.W - 2*m.pad, H: m.rowH}
			if mr.Y+mr.H <= card.Y+card.H-m.pad {
				jlxText(r, config, "caption", jlxTruncate(config, "caption", more, mr.W), L.muted, mr.X+m.pad, jlxMidY(mr.Y, mr.H, "caption"))
			}
		}
	}
	jlxDrawHintPill(r, config, L, area.X+area.W/2, area.Y+area.H-inset-hintH, area.W-2*inset,
		FooterHint{"A", "Open"}, FooterHint{"X", "Close window"}, FooterHint{"B", "Back"})
}
