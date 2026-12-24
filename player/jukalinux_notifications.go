package main

// jukalinux_notifications.go — the desktop's one notification store and every
// surface that shows it: the bell in the tray, the popup banners, the
// notification center and its quick settings. The store is the only place
// that filters, counts or dismisses; the surfaces only draw what it returns.
//
// Real events feed it: the shell's own errors, the hub's single notification
// writer (notifications.go), a restored session, and finished installs. The
// bell and the center keep working on every workspace because the store
// belongs to the shell, not to a window.

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

type jlxUrgency int

const (
	jlxUrgencyInfo jlxUrgency = iota
	jlxUrgencySuccess
	jlxUrgencyWarning
	jlxUrgencyError
)

// jlxNotification is one event. Source, Title, Body and Icon describe it;
// Read and Dismissed are the reader's own state; At is when it came in.
type jlxNotification struct {
	id        int
	source    string
	title     string
	body      string
	icon      string
	urgency   jlxUrgency
	at        time.Time
	read      bool
	dismissed bool
	// bannerUntil is the window in which this event may pop up. It is set
	// only when a banner is wanted and Do Not Disturb is off.
	bannerUntil time.Time
}

const (
	// jlxNotifyCap bounds the history in memory. Dismissed rows count too,
	// so a long session cannot grow without limit.
	jlxNotifyCap = 50
	// jlxNotifyBannerFor is how long a popup stays: long enough to read two
	// short lines, short enough not to sit in front of a game.
	jlxNotifyBannerFor = 6 * time.Second
	// jlxNotifyBannersMax is how many popups stack at once.
	jlxNotifyBannersMax = 3
)

type jlxNotifyStore struct {
	mu    sync.Mutex
	items []jlxNotification
	next  int
	dnd   bool
}

var jlxNc jlxNotifyStore

// jlxNotifyLive is true while the desktop owns the panel. The hub's
// notification writer runs from goroutines, so this is atomic: a download
// that finishes behind the hub must not file into a closed shell.
var jlxNotifyLive atomic.Bool

func (s *jlxNotifyStore) reset() {
	s.mu.Lock()
	s.items = nil
	s.next = 0
	s.dnd = false
	s.mu.Unlock()
}

func (s *jlxNotifyStore) add(source, title, body, icon string, u jlxUrgency, read, banner bool, at time.Time) int {
	title = strings.TrimSpace(title)
	if title == "" {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	n := jlxNotification{
		id: s.next, source: source, title: title, body: strings.TrimSpace(body),
		icon: icon, urgency: u, at: at, read: read,
	}
	if banner && !read && !s.dnd {
		n.bannerUntil = at.Add(jlxNotifyBannerFor)
	}
	s.items = append([]jlxNotification{n}, s.items...)
	if len(s.items) > jlxNotifyCap {
		s.items = s.items[:jlxNotifyCap]
	}
	return n.id
}

func (s *jlxNotifyStore) visible() []jlxNotification {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]jlxNotification, 0, len(s.items))
	for _, n := range s.items {
		if !n.dismissed {
			out = append(out, n)
		}
	}
	return out
}

func (s *jlxNotifyStore) banners(now time.Time) []jlxNotification {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dnd {
		return nil
	}
	out := make([]jlxNotification, 0, jlxNotifyBannersMax)
	for _, n := range s.items {
		if n.dismissed || n.read || !n.bannerUntil.After(now) {
			continue
		}
		out = append(out, n)
		if len(out) == jlxNotifyBannersMax {
			break
		}
	}
	return out
}

func (s *jlxNotifyStore) unread() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, it := range s.items {
		if !it.read && !it.dismissed {
			n++
		}
	}
	return n
}

func (s *jlxNotifyStore) markRead(id int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].id == id {
			s.items[i].read = true
			s.items[i].bannerUntil = time.Time{}
			return
		}
	}
}

func (s *jlxNotifyStore) dismiss(id int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].id == id {
			s.items[i].dismissed = true
			s.items[i].read = true
			s.items[i].bannerUntil = time.Time{}
			return
		}
	}
}

func (s *jlxNotifyStore) clear() {
	s.mu.Lock()
	s.items = nil
	s.mu.Unlock()
}

func (s *jlxNotifyStore) setDND(on bool) {
	s.mu.Lock()
	s.dnd = on
	s.mu.Unlock()
}

func (s *jlxNotifyStore) dndOn() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dnd
}

// jlxNotifyReset puts the store back to a fresh sign-in. The desktop calls it
// when a user comes in, so one user's history cannot show on another's.
func jlxNotifyReset() {
	jlxNc.reset()
	jlx.notifyPanel = false
	jlx.notifyScroll = 0
}

// jlxNotify files an unread event and lets it pop up, unless Do Not Disturb is
// on (the store then records it without a banner).
func jlxNotify(source, title, body, icon string, u jlxUrgency) int {
	id := jlxNc.add(source, title, body, icon, u, false, true, time.Now())
	if id != 0 {
		frameMarkDirty()
	}
	return id
}

// jlxNotifyRead files an event already seen: it is in the history and the
// panel, but it neither pops up nor raises the unread count.
func jlxNotifyRead(source, title, body, icon string, u jlxUrgency) int {
	id := jlxNc.add(source, title, body, icon, u, true, false, time.Now())
	if id != 0 {
		frameMarkDirty()
	}
	return id
}

// jlxNotifyHub carries one row the hub filed in its own notification log into
// the shell's one store. Called from the hub's single writer, which can run on
// a goroutine; only the locked store and the atomic live flag are touched. The
// source and time are the hub's, so the shell shows the same event, not a copy
// with made-up metadata.
func jlxNotifyHub(msg, source string, p notifPriority, read bool, at time.Time) {
	if !jlxNotifyLive.Load() {
		return
	}
	if source == "" {
		source = "JukaHub"
	}
	if at.IsZero() {
		at = time.Now()
	}
	u := jlxUrgencyInfo
	switch p {
	case notifSuccess:
		u = jlxUrgencySuccess
	case notifWarning:
		u = jlxUrgencyWarning
	case notifError:
		u = jlxUrgencyError
	}
	jlxNc.add(source, msg, "", "juka", u, read, !read, at)
	frameMarkDirty()
}

// jlxNotifyFromHub is the bridge the hub's writer calls with its whole row.
func jlxNotifyFromHub(n notification) {
	jlxNotifyHub(n.Message, n.Source, n.Priority, n.Read, n.Timestamp)
}

// ── The panel ────────────────────────────────────────────────────────────

// jlxNotifyReveal keeps the row the user clicked in view after the center
// opens; opening normally starts at the newest row.
func jlxNotifyReveal(id int) {
	if !jlx.notifyPanel {
		return
	}
	items := jlxNc.visible()
	g := jlxNotifyGeomNow()
	for i, n := range items {
		if n.id != id {
			continue
		}
		scroll := jlx.notifyScroll
		if i < scroll {
			scroll = i
		}
		if i >= scroll+g.rows {
			scroll = i - g.rows + 1
		}
		max := len(items) - g.rows
		if max < 0 {
			max = 0
		}
		if scroll > max {
			scroll = max
		}
		if scroll < 0 {
			scroll = 0
		}
		jlx.notifyScroll = scroll
		jlx.focusID = fmt.Sprintf("nc:n:%d", id)
		jlx.navFocus = true
		frameMarkDirty()
		return
	}
}

func jlxNotifyPanelOpen() {
	if jlx.screen != jlxScreenDesktop || jlxPrivacyCurtainActive() || jlx.pendingApp != nil {
		return
	}
	jlxWinKeepFocus()
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	jlx.clockOpen = false
	jlxQuickLookReset()
	jlx.controlCenter = false
	jlx.taskView = false
	jlx.switcher.open = false
	jlx.adjust = jlxAdjust{}
	jlx.notifyPanel = true
	jlx.notifyScroll = 0
	jlx.focusID = jlxNotifyDefaultFocus()
	jlx.navFocus = true
	PlayToggleSound()
	frameMarkDirty()
}

func jlxNotifyPanelClose() {
	if !jlx.notifyPanel {
		return
	}
	jlx.notifyPanel = false
	jlx.notifyScroll = 0
	if w := jlxActiveWindow(); w != nil && w.focus != "" {
		jlx.focusID = w.focus
		jlx.navFocus = false
	} else {
		jlx.focusID = "tb:notify"
		jlx.navFocus = true
	}
	PlayBackSound()
	frameMarkDirty()
}

func jlxNotifyPanelToggle() {
	if jlx.notifyPanel {
		jlxNotifyPanelClose()
		return
	}
	jlxNotifyPanelOpen()
}

// jlxNotifyDefaultFocus is the first row, or the first quick setting when the
// center is empty, so A always lands on something useful.
func jlxNotifyDefaultFocus() string {
	if items := jlxNc.visible(); len(items) > 0 {
		return fmt.Sprintf("nc:n:%d", items[0].id)
	}
	return "nc:q:dnd"
}

func jlxNotifyFocusID(id string) (int, bool) {
	if !strings.HasPrefix(id, "nc:n:") {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(id, "nc:n:"))
	return n, err == nil && n > 0
}

func jlxNotifyDismissFocused(config *Config) {
	if id, ok := jlxNotifyFocusID(jlx.focusID); ok {
		jlxNc.dismiss(id)
		PlayBackSound()
		frameMarkDirty()
	}
}

func jlxNotifyToggleDND() {
	jlxNc.setDND(!jlxNc.dndOn())
	if jlx.winUser != "" {
		jlxSessionSave(true)
	}
	PlayToggleSound()
	frameMarkDirty()
}

func jlxNotifyToggleTheme(config *Config) {
	next := "light"
	if jlxThemeName() == "light" {
		next = "dark"
	}
	jlxThemeApply(config, next)
	frameMarkDirty()
}

func jlxNotifyToggleShelf() {
	jlx.state.Collapsed = !jlx.state.Collapsed
	jlxSaveState()
	PlayToggleSound()
	frameMarkDirty()
}

// jlxNotifyQuickCount is how many quick settings this shell really has:
// Evergreen owns its palette, so it has no theme toggle to show.
func jlxNotifyQuickCount() int {
	if jlxFixedSkin() {
		return 2
	}
	return 3
}

// jlxNotifyGeom is the center's whole layout. One function so the drawing,
// the row count and paging all agree.
type jlxNotifyGeom struct {
	panel, header, close, quickHead, list, clear, hint sdl.Rect
	quick                                              [3]sdl.Rect
	rowH                                               int32
	rows                                               int
}

func jlxNotifyGeomNow() jlxNotifyGeom {
	m := jlxM()
	area := jlxWorkArea()
	var g jlxNotifyGeom
	w := jlxS(430)
	if max := area.W - 4*m.pad; w > max {
		w = max
	}
	if w < jlxS(260) {
		w = jlxS(260)
	}
	if max := area.W - 4*m.pad; w > max {
		w = max
	}
	g.panel = sdl.Rect{X: area.X + area.W - m.pad - w, Y: area.Y + m.pad, W: w, H: area.H - 2*m.pad}
	closeSize := m.lineH[jlxRoleHeading]
	if closeSize < jlxS(24) {
		closeSize = jlxS(24)
	}
	headH := m.lineH[jlxRoleHeading]
	if closeSize > headH {
		headH = closeSize
	}
	g.header = sdl.Rect{X: g.panel.X + m.pad, Y: g.panel.Y + m.pad, W: g.panel.W - 2*m.pad, H: headH}
	g.close = sdl.Rect{X: g.panel.X + g.panel.W - m.pad - closeSize, Y: g.panel.Y + m.pad + (headH-closeSize)/2, W: closeSize, H: closeSize}
	g.quickHead = sdl.Rect{X: g.panel.X + m.pad, Y: g.header.Y + g.header.H + m.gap, W: g.panel.W - 2*m.pad, H: m.lineH[jlxRoleCaption]}
	rowY := g.quickHead.Y + g.quickHead.H + m.gap
	for i := range g.quick {
		g.quick[i] = sdl.Rect{X: g.panel.X + m.pad, Y: rowY + int32(i)*(m.rowH+m.gap), W: g.panel.W - 2*m.pad, H: m.rowH}
	}
	clearH := m.btnH
	hintH := m.lineH[jlxRoleCaption]
	g.hint = sdl.Rect{X: g.panel.X + m.pad, Y: g.panel.Y + g.panel.H - m.pad - hintH, W: g.panel.W - 2*m.pad, H: hintH}
	g.clear = sdl.Rect{X: g.panel.X + m.pad, Y: g.hint.Y - m.gap - clearH, W: g.panel.W - 2*m.pad, H: clearH}
	listTop := g.quick[jlxNotifyQuickCount()-1].Y + g.quick[jlxNotifyQuickCount()-1].H + m.gap
	g.list = sdl.Rect{X: g.panel.X + m.pad, Y: listTop, W: g.panel.W - 2*m.pad, H: g.clear.Y - m.gap - listTop}
	if g.list.H < 0 {
		g.list.H = 0
	}
	g.rowH = 2*m.lineH[jlxRoleCaption] + m.lineH[jlxRoleBody] + 2*m.gap
	if g.rowH < jlxS(16) {
		g.rowH = jlxS(16)
	}
	g.rows = int((g.list.H + m.gap) / (g.rowH + m.gap))
	if g.rows < 1 {
		g.rows = 1
	}
	if g.rows > jlxNotifyCap {
		g.rows = jlxNotifyCap
	}
	return g
}

func jlxNotifyScrollBy(delta int) {
	if !jlx.notifyPanel || delta == 0 {
		return
	}
	items := jlxNc.visible()
	rows := jlxNotifyGeomNow().rows
	max := len(items) - rows
	if max < 0 {
		max = 0
	}
	jlx.notifyScroll += delta
	if jlx.notifyScroll > max {
		jlx.notifyScroll = max
	}
	if jlx.notifyScroll < 0 {
		jlx.notifyScroll = 0
	}
	if len(items) > 0 {
		at := jlx.notifyScroll
		if at >= len(items) {
			at = len(items) - 1
		}
		jlx.focusID = fmt.Sprintf("nc:n:%d", items[at].id)
		jlx.navFocus = true
	}
	frameMarkDirty()
}

func jlxNotifyScrollPage(delta int) {
	rows := jlxNotifyGeomNow().rows
	if rows < 1 {
		rows = 1
	}
	jlxNotifyScrollBy(delta * rows)
}

func jlxNotifyDrawPanel(r *sdl.Renderer, config *Config, L jlxPalette) {
	if r == nil || !jlx.notifyPanel {
		return
	}
	m := jlxM()
	g := jlxNotifyGeomNow()
	jlxAddHit("nc:bg", sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}, false, func(*Config) {
		jlxNotifyPanelClose()
	})
	jlxSetColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 150})
	_ = r.FillRect(&sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight})
	fill := L.surface
	fill.A = 255
	jlxPanel(r, sdl.Rect{X: g.panel.X + jlxS(6), Y: g.panel.Y + jlxS(8), W: g.panel.W, H: g.panel.H}, jlxS(18), sdl.Color{R: 0, G: 0, B: 0, A: 110}, sdl.Color{})
	jlxPanel(r, g.panel, jlxS(18), fill, L.border)
	// A click on the sheet itself is not a click on the desktop behind it.
	jlxAddHit("nc:card", g.panel, false, nil)

	titleRoom := g.close.X - m.gap - g.header.X
	unread := jlxNc.unread()
	pill := sdl.Rect{}
	label := notifBadgeLabel(unread)
	if label != "" {
		pw := jlxTextWidthRaw(config, "label", label) + 3*m.pad
		ph := m.lineH[jlxRoleLabel] + m.pad/2
		if ph > g.header.H {
			ph = g.header.H
		}
		pill = sdl.Rect{X: g.close.X - m.gap - pw, Y: g.close.Y + (g.close.H-ph)/2, W: pw, H: ph}
		if pill.X > g.header.X {
			titleRoom = pill.X - m.gap - g.header.X
		}
	}
	title := jlxTruncate(config, "heading", "Notifications", titleRoom)
	jlxText(r, config, "heading", title, L.ink, g.header.X, g.header.Y)
	if label != "" && pill.X > g.header.X {
		jlxPanel(r, pill, pill.H/2, L.accent, L.accent)
		if ph := jlxTextWidthRaw(config, "label", label); pill.H >= m.lineH[jlxRoleLabel] {
			jlxTextRaw(r, config, "label", label, jlxDarkInk, pill.X+(pill.W-ph)/2, jlxMidY(pill.Y, pill.H, "label"))
		} else {
			jlxTextRaw(r, config, "caption", label, jlxDarkInk, pill.X+(pill.W-jlxTextWidthRaw(config, "caption", label))/2, jlxMidY(pill.Y, pill.H, "caption"))
		}
	}

	closeFill := L.surface2
	if jlx.focusID == "nc:close" {
		closeFill = L.raised
	}
	jlxPanel(r, g.close, jlxS(8), closeFill, func() sdl.Color {
		if jlx.focusID == "nc:close" {
			return L.accent
		}
		return L.border
	}())
	jlxCenterText(r, config, "label", "×", L.ink, g.close.X+g.close.W/2, jlxMidY(g.close.Y, g.close.H, "label"))
	jlxAddHit("nc:close", g.close, true, func(*Config) { jlxNotifyPanelClose() })

	jlxText(r, config, "caption", "Quick Settings", L.muted, g.quickHead.X, g.quickHead.Y)
	jlxNotifyQuickRow(r, config, L, "nc:q:dnd", "Do not disturb", jlxNc.dndOn(), g.quick[0], func(*Config) { jlxNotifyToggleDND() })
	if jlxFixedSkin() {
		// Evergreen has no theme chosen by the user; leave the control out
		// rather than showing a toggle its palette ignores.
		jlxNotifyQuickRow(r, config, L, "nc:q:shelf", "Show shelf", !jlx.state.Collapsed, g.quick[1], func(*Config) { jlxNotifyToggleShelf() })
	} else {
		jlxNotifyQuickRow(r, config, L, "nc:q:theme", "Dark theme", jlxThemeName() != "light", g.quick[1], jlxNotifyToggleTheme)
		jlxNotifyQuickRow(r, config, L, "nc:q:shelf", "Show shelf", !jlx.state.Collapsed, g.quick[2], func(*Config) { jlxNotifyToggleShelf() })
	}

	items := jlxNc.visible()
	max := len(items) - g.rows
	if max < 0 {
		max = 0
	}
	if jlx.notifyScroll > max {
		jlx.notifyScroll = max
	}
	if jlx.notifyScroll < 0 {
		jlx.notifyScroll = 0
	}
	if len(items) == 0 {
		jlxCenterText(r, config, "body", "No notifications", L.muted, g.list.X+g.list.W/2, jlxMidY(g.list.Y, g.list.H, "body"))
	} else {
		shown := 0
		for i := jlx.notifyScroll; i < len(items) && shown < g.rows; i++ {
			row := sdl.Rect{X: g.list.X, Y: g.list.Y + int32(shown)*(g.rowH+m.gap), W: g.list.W, H: g.rowH}
			jlxNotifyDrawRow(r, config, L, items[i], row)
			shown++
		}
	}

	jlxButton(r, config, L, "nc:clear", g.clear, "Clear all", false, func(*Config) {
		jlxNc.clear()
		jlx.notifyScroll = 0
		jlx.focusID = "nc:q:dnd"
		PlayBackSound()
		frameMarkDirty()
	})
	hints := jlxHintLine(FooterHint{"A", uiT("Read")}, FooterHint{"X", uiT("Dismiss")}, FooterHint{"B", uiT("Close")})
	line := jlxTruncateRaw(config, "caption", hints, g.hint.W)
	jlxTextRaw(r, config, "caption", line, L.muted, g.hint.X+(g.hint.W-jlxTextWidthRaw(config, "caption", line))/2, g.hint.Y)
}

func jlxNotifyQuickRow(r *sdl.Renderer, config *Config, L jlxPalette, id, label string, on bool, rect sdl.Rect, act func(*Config)) {
	m := jlxM()
	border := L.border
	if jlx.focusID == id {
		border = L.accent
	}
	jlxPanel(r, rect, jlxS(9), L.surface2, border)
	state := "Off"
	if on {
		state = "On"
	}
	pillW := jlxTextWidthRaw(config, "caption", uiT(state)) + 2*m.pad
	if pillW < m.btnH {
		pillW = m.btnH
	}
	pillH := m.lineH[jlxRoleCaption] + m.pad/2
	pill := sdl.Rect{X: rect.X + rect.W - m.pad - pillW, Y: rect.Y + (rect.H-pillH)/2, W: pillW, H: pillH}
	if pill.Y < rect.Y+jlxS(2) {
		pill.Y = rect.Y + jlxS(2)
	}
	fill, ink, border := L.raised, L.ink, L.border
	if on {
		fill, ink, border = L.accent, jlxDarkInk, L.accent
	}
	jlxPanel(r, pill, pill.H/2, fill, border)
	label = jlxTruncate(config, "body", label, pill.X-m.gap-(rect.X+2*m.pad))
	jlxText(r, config, "body", label, L.ink, rect.X+2*m.pad, jlxMidY(rect.Y, rect.H, "body"))
	sw := jlxTextWidthRaw(config, "caption", uiT(state))
	jlxTextRaw(r, config, "caption", uiT(state), ink, pill.X+(pill.W-sw)/2, jlxMidY(pill.Y, pill.H, "caption"))
	jlxAddHit(id, rect, true, act)
}

func jlxNotifyDrawRow(r *sdl.Renderer, config *Config, L jlxPalette, n jlxNotification, row sdl.Rect) {
	m := jlxM()
	focused := jlx.focusID == fmt.Sprintf("nc:n:%d", n.id)
	accent := L.accent
	switch n.urgency {
	case jlxUrgencyError:
		accent = L.bad
	case jlxUrgencyWarning:
		accent = L.accent2
	case jlxUrgencySuccess:
		accent = L.good
	}
	border := sdl.Color{}
	if focused {
		border = L.accent
	}
	fill := L.surface2
	if !n.read {
		fill = L.raised
	}
	jlxPanel(r, row, jlxS(9), fill, border)
	jlxSetColor(r, accent)
	_ = r.FillRect(&sdl.Rect{X: row.X, Y: row.Y + jlxS(6), W: jlxS(3), H: row.H - jlxS(12)})
	icon := n.icon
	if icon == "" {
		icon = "info"
	}
	iconDraw(r, icon, sdl.Rect{X: row.X + m.pad, Y: row.Y + m.pad, W: m.icon, H: m.icon}, accent)
	tx := row.X + m.pad + m.icon + m.gap
	dismiss := jlxS(18)
	if small := m.lineH[jlxRoleCaption] + jlxS(4); dismiss < small {
		dismiss = small
	}
	right := row.X + row.W - m.pad - dismiss - m.gap
	timeText := n.at.Format("15:04")
	if time.Since(n.at) < time.Minute {
		timeText = uiT("Now")
	}
	tw := jlxTextWidthRaw(config, "caption", timeText)
	jlxTextRaw(r, config, "caption", timeText, L.muted, right-tw, row.Y+m.pad)
	srcRoom := right - tw - m.gap - tx
	sourceInk := L.muted
	if !n.read {
		sourceInk = L.accent
	}
	if srcRoom > 0 {
		jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", n.source, srcRoom), sourceInk, tx, row.Y+m.pad)
	}
	titleY := row.Y + m.pad + m.lineH[jlxRoleCaption]
	jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", n.title, right-tx), L.ink, tx, titleY)
	if n.body != "" {
		bodyY := titleY + m.lineH[jlxRoleBody]
		jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", n.body, right-tx), L.muted, tx, bodyY)
	}
	xr := sdl.Rect{X: row.X + row.W - m.pad - dismiss, Y: row.Y + (row.H-dismiss)/2, W: dismiss, H: dismiss}
	jlxPanel(r, xr, jlxS(7), sdl.Color{}, func() sdl.Color {
		if jlx.focusID == fmt.Sprintf("nc:x:%d", n.id) {
			return L.accent
		}
		return sdl.Color{}
	}())
	jlxCenterText(r, config, "caption", "×", L.muted, xr.X+xr.W/2, jlxMidY(xr.Y, xr.H, "caption"))
	id := n.id
	jlxAddHit(fmt.Sprintf("nc:n:%d", n.id), row, true, func(*Config) {
		jlxNc.markRead(id)
		PlayToggleSound()
		frameMarkDirty()
	})
	jlxAddHit(fmt.Sprintf("nc:x:%d", n.id), xr, false, func(*Config) {
		jlxNc.dismiss(id)
		PlayBackSound()
		frameMarkDirty()
	})
}

// ── Banners ──────────────────────────────────────────────────────────────

func jlxNotifyDrawBanners(r *sdl.Renderer, config *Config, L jlxPalette) {
	if r == nil || jlx.notifyPanel || jlx.controlCenter || jlx.startOpen || jlx.taskbarMenu || jlx.menu.open ||
		jlx.clockOpen || jlx.quickLook.open || jlx.switcher.open || jlx.adjust.win != 0 || jlx.pendingApp != nil {
		return
	}
	items := jlxNc.banners(time.Now())
	if len(items) == 0 {
		return
	}
	m := jlxM()
	area := jlxWorkArea()
	w := jlxS(420)
	if max := area.W - 2*m.pad; w > max {
		w = max
	}
	h := 2*m.pad + 2*m.lineH[jlxRoleCaption] + m.lineH[jlxRoleBody]
	// Above the shelf at the right edge, newest first from the bottom. That
	// keeps the top-right corner free for JukaHub's own toasts: the weather
	// and battery reports sit there, and a notification must not sit on one.
	bottom := area.Y + area.H - m.pad
	for i, n := range items {
		rect := sdl.Rect{X: area.X + area.W - m.pad - w, Y: bottom - h - int32(i)*(h+m.gap), W: w, H: h}
		if rect.Y < area.Y+m.pad {
			break
		}
		fill := L.surface
		fill.A = 255
		jlxPanel(r, sdl.Rect{X: rect.X + jlxS(5), Y: rect.Y + jlxS(7), W: rect.W, H: rect.H}, jlxS(14), sdl.Color{R: 0, G: 0, B: 0, A: 100}, sdl.Color{})
		accent := L.accent
		switch n.urgency {
		case jlxUrgencyError:
			accent = L.bad
		case jlxUrgencyWarning:
			accent = L.accent2
		case jlxUrgencySuccess:
			accent = L.good
		}
		jlxPanel(r, rect, jlxS(12), fill, accent)
		icon := n.icon
		if icon == "" {
			icon = "info"
		}
		iconDraw(r, icon, sdl.Rect{X: rect.X + m.pad, Y: rect.Y + m.pad, W: m.icon, H: m.icon}, accent)
		tx := rect.X + m.pad + m.icon + m.gap
		timeText := uiT("Now")
		tw := jlxTextWidthRaw(config, "caption", timeText)
		jlxTextRaw(r, config, "caption", timeText, L.muted, rect.X+rect.W-m.pad-tw, rect.Y+m.pad)
		srcRoom := rect.X + rect.W - m.pad - tw - m.gap - tx
		if srcRoom > 0 {
			jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", n.source, srcRoom), L.muted, tx, rect.Y+m.pad)
		}
		titleY := rect.Y + m.pad + m.lineH[jlxRoleCaption]
		jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", n.title, rect.W-2*m.pad-m.icon-m.gap), L.ink, tx, titleY)
		if n.body != "" {
			jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", n.body, rect.W-2*m.pad-m.icon-m.gap), L.muted, tx, titleY+m.lineH[jlxRoleBody])
		}
		id := n.id
		jlxAddHit(fmt.Sprintf("nbn:%d", n.id), rect, false, func(*Config) {
			jlxNc.markRead(id)
			jlxNotifyPanelOpen()
			jlxNotifyReveal(id)
			PlayActivateSound()
		})
	}
}

// ── The bell ─────────────────────────────────────────────────────────────

// jlxNotifyBellSize is the square the bell and its badge occupy in the tray.
func jlxNotifyBellSize() int32 {
	m := jlxM()
	size := m.icon + m.pad
	if min := jlxS(24); size < min {
		size = min
	}
	return size
}

// jlxDrawNotifyBell paints the tray bell and the unread badge. The focus is
// drawn before the bell, as a halo, so the glyph stays readable.
func jlxDrawNotifyBell(r *sdl.Renderer, config *Config, L jlxPalette, rect sdl.Rect) {
	m := jlxM()
	unread := jlxNc.unread()
	focused := jlx.focusID == "tb:notify" || jlx.focusID == "gmb:notify"
	if focused {
		jlxPanel(r, sdl.Rect{X: rect.X - jlxS(3), Y: rect.Y - jlxS(3), W: rect.W + jlxS(6), H: rect.H + jlxS(6)}, jlxS(9), L.raised, L.accent)
	}
	ink := L.muted
	if unread > 0 {
		ink = L.ink
	}
	if focused {
		ink = L.accent
	}
	// A bell at any tray size: a handle, a rounded shoulder, a flared skirt,
	// a rim and a clapper. A triangle of rows read as a warning, not a bell.
	jlxSetColor(r, ink)
	w, h := rect.W, rect.H
	cx := rect.X + w/2
	handleW := w / 8
	if handleW < 2 {
		handleW = 2
	}
	_ = r.FillRect(&sdl.Rect{X: cx - handleW/2, Y: rect.Y + h/10, W: handleW, H: h / 10})
	fillRoundedRect(r, cx-w*3/10, rect.Y+h/5, w*3/5, h/2, w/6, ink)
	top := rect.Y + h/2
	rimY := rect.Y + h*3/4
	rows := rimY - top
	if rows < 3 {
		rows = 3
	}
	for i := int32(0); i < rows; i++ {
		t := float64(i) / float64(rows)
		ww := int32(float64(w) * (0.62 + 0.28*t))
		_ = r.FillRect(&sdl.Rect{X: cx - ww/2, Y: top + i, W: ww, H: 1})
	}
	rimH := h / 12
	if rimH < 2 {
		rimH = 2
	}
	_ = r.FillRect(&sdl.Rect{X: cx - w*9/20, Y: rimY, W: w * 9 / 10, H: rimH})
	clap := w / 7
	if clap < 2 {
		clap = 2
	}
	_ = r.FillRect(&sdl.Rect{X: cx - clap/2, Y: rimY + rimH + h/14, W: clap, H: clap})

	if label := notifBadgeLabel(unread); label != "" {
		bh := m.lineH[jlxRoleCaption] + jlxS(2)
		bw := jlxTextWidthRaw(config, "caption", label) + jlxS(6)
		if bw < bh {
			bw = bh
		}
		badge := sdl.Rect{X: rect.X + rect.W - bw/2, Y: rect.Y - jlxS(2), W: bw, H: bh}
		jlxPanel(r, badge, bh/2, L.bad, sdl.Color{})
		jlxTextRaw(r, config, "caption", label, sdl.Color{R: 255, G: 255, B: 255, A: 255},
			badge.X+(bw-jlxTextWidthRaw(config, "caption", label))/2, jlxMidY(badge.Y, badge.H, "caption"))
	}
}
