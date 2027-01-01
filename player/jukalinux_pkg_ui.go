package main

// jukalinux_pkg_ui.go — the Package Manager window.
//
// One window for finding and managing Linux software: a search field, a
// category filter, a live list of catalog entries with their installed state,
// and a detail strip that shows the active job's progress and log. The same
// layout reflows to a half-panel handheld window: the toolbar buttons take a
// second row when they no longer fit on one.
//
// Every row's primary button installs, updates or launches the program; a
// Remove button in the detail strip uninstalls it. GUI programs launched from
// here open in a JukaLinux window (jukalinux_embed.go).

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

type jlxPkgUI struct {
	category string
	query    string
}

func jlxPkgCategoryNext(cur string) string {
	for i, c := range jlxPkgCategories {
		if c == cur {
			return jlxPkgCategories[(i+1)%len(jlxPkgCategories)]
		}
	}
	return jlxPkgCatAll
}

func jlxPkgButtonLabel(item jlxPkgItem, st jlxPkgStatus, busy bool) string {
	if busy {
		return "…"
	}
	switch st.state {
	case jlxPkgOutdated:
		return "Update"
	case jlxPkgPresent:
		return "Launch"
	default:
		return "Install"
	}
}

func jlxPkgStatusWord(st jlxPkgStatus) string {
	switch st.state {
	case jlxPkgOutdated:
		return "Update: " + st.version + " (" + st.backend + ")"
	case jlxPkgPresent:
		return "Installed" + versionSuffix(st.version) + " (" + st.backend + ")"
	default:
		return "Not installed"
	}
}

func versionSuffix(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.EqualFold(v, "Installed") {
		return ""
	}
	return " " + v
}

func jlxPkgSelected(w *jlxWindow, rows []jlxPkgItem) *jlxPkgItem {
	if len(rows) == 0 {
		return nil
	}
	if strings.HasPrefix(jlx.focusID, jlxWinID(w, "row:")) {
		if idx, err := strconv.Atoi(strings.TrimPrefix(jlx.focusID, jlxWinID(w, "row:"))); err == nil && idx >= 0 && idx < len(rows) {
			return &rows[idx]
		}
	}
	idx := int(w.scroll)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(rows) {
		idx = len(rows) - 1
	}
	return &rows[idx]
}

// jlxPkgDrawButton draws a button that can be disabled without taking focus.
func jlxPkgDrawButton(r *sdl.Renderer, config *Config, L jlxPalette, id string, rect sdl.Rect, label string, primary, enabled bool, act func(*Config)) {
	if !enabled {
		fill := L.surface2
		jlxPanel(r, rect, jlxS(8), fill, L.border)
		jlxCenterText(r, config, "label", jlxTruncate(config, "label", label, rect.W-jlxM().pad), L.muted, rect.X+rect.W/2, jlxMidY(rect.Y, rect.H, "label"))
		jlxAddHit(id, rect, false, nil)
		return
	}
	jlxWinButton(r, config, L, id, rect, label, primary, act)
}

func jlxDrawInstaller(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	m := jlxM()
	if w.pkg == nil {
		w.pkg = &jlxPkgUI{category: jlxPkgCatAll}
	}
	ui := w.pkg
	busy, _, _, jobErr, lines := jlxPkgJobState.snapshot()
	rows := jlxPkgRows(ui.category, ui.query)

	// ── Toolbar ────────────────────────────────────────────────────────────
	btnH := m.btnH
	gap := m.gap
	y := body.Y + m.pad
	wide := body.W >= jlxS(680)
	searchLabel := "Search…"
	if ui.query != "" {
		searchLabel = "Search: " + ui.query
	}
	filterLabel := "Filter: " + ui.category

	type toolBtn struct {
		id    string
		label string
		act   func(*Config)
	}
	tool := []toolBtn{
		{"search", searchLabel, func(*Config) {
			jlx.focusID = jlxWinID(w, "search")
			jlxKeyboardOpen("win")
		}},
		{"category", filterLabel, func(*Config) {
			ui.category = jlxPkgCategoryNext(ui.category)
			w.scroll = 0
			PlayToggleSound()
		}},
		{"refresh", "Refresh", func(*Config) { jlxPkgStartRefresh() }},
		{"updates", "Check updates", func(*Config) {
			jlxNotice("Checking for updates…", false)
			jlxPkgRefreshStatusesForce()
		}},
		{"updateall", "Update all", func(*Config) { jlxPkgStartUpdateAll() }},
		{"installfile", "Install file", func(*Config) {
			dir := filepath.Join(jlxDefaultPaths().Dir, "jukalinux-downloads")
			_ = os.MkdirAll(dir, 0o755)
			jlxNotice("Pick a .flatpak, .deb, .exe or .msi to install.", false)
			jlxOpenFiles(config, dir)
		}},
		{"log", "Log", func(*Config) { jlxOpenEditor(config, jlxPkgLogPath()) }},
	}
	if busy {
		tool = append(tool, toolBtn{"cancel", "Cancel", func(*Config) { jlxPkgCancel() }})
	}
	maxPerRow := 4
	if !wide {
		maxPerRow = 3
	}
	x := body.X + m.pad
	availW := body.W - 2*m.pad
	for i, b := range tool {
		if i > 0 && i%maxPerRow == 0 {
			x = body.X + m.pad
			y += btnH + gap
		}
		slot := availW / int32(maxPerRow)
		if i%maxPerRow == maxPerRow-1 {
			slot = body.X + body.W - m.pad - x
		}
		rect := sdl.Rect{X: x, Y: y, W: slot - gap, H: btnH}
		enabled := !busy || b.id == "cancel"
		jlxPkgDrawButton(r, config, L, jlxWinID(w, b.id), rect, b.label, b.id == "search" || b.id == "cancel", enabled, b.act)
		x += slot
	}
	y += btnH + m.gap

	// Sources and counts line.
	sources := strings.Join(jlxPkgSources(), " · ")
	if dxvk := jlxPkgDXVKLabel(); dxvk != "" {
		sources += " · " + dxvk
	}
	installed, updates := 0, 0
	for i := range jlxPkgCatalog {
		st := jlxPkgStatusOf(jlxPkgCatalog[i].ID)
		if st.state == jlxPkgPresent || st.state == jlxPkgOutdated {
			installed++
		}
		if st.state == jlxPkgOutdated {
			updates++
		}
	}
	summary := sources + " · " + strconv.Itoa(installed) + " installed"
	if updates > 0 {
		summary += " · " + strconv.Itoa(updates) + " updates"
	}
	jlxText(r, config, "caption", jlxTruncate(config, "caption", summary, body.W-2*m.pad), L.muted, body.X+m.pad, y)
	y += m.lineH[jlxRoleCaption] + m.pad

	// ── Detail strip at the bottom ────────────────────────────────────────
	detailH := m.row2H + m.pad + m.lineH[jlxRoleCaption] + m.pad
	if busy {
		detailH += m.lineH[jlxRoleCaption] + jlxS(8)
	}
	if detailH > body.H/2 {
		detailH = body.H / 2
	}
	detail := sdl.Rect{X: body.X + m.pad, Y: body.Y + body.H - m.pad - detailH, W: body.W - 2*m.pad, H: detailH}
	list := sdl.Rect{X: body.X + m.pad, Y: y, W: body.W - 2*m.pad, H: detail.Y - m.gap - y}

	// ── Catalog list ──────────────────────────────────────────────────────
	if len(rows) == 0 {
		msg := "No packages match this filter."
		if busy {
			act, itemName := jlxPkgJobState.currentAction()
			msg = "Working: " + act + " " + itemName
		}
		jlxCenterText(r, config, "label", msg, L.muted, body.X+body.W/2, list.Y+list.H/2)
	} else {
		rowH := m.row2H + m.gap
		first, last := jlxListWindow(w, len(rows), int(list.H/rowH))
		for i := first; i < last; i++ {
			item := rows[i]
			st := jlxPkgStatusOf(item.ID)
			rect := sdl.Rect{X: list.X, Y: list.Y + int32(i-first)*rowH, W: list.W - m.pad, H: m.row2H}
			focused := jlx.focusID == jlxWinID(w, "row:"+strconv.Itoa(i))
			fill := L.raised
			if focused {
				fill = jlxMix(L.raised, L.accent, 0.22)
			}
			jlxPanel(r, rect, m.radius, fill, L.border)
			jlxAddHit(jlxWinID(w, "row:"+strconv.Itoa(i)), rect, true, func(*Config) {
				jlxPkgRowAction(item, st)
			})

			btnW := jlxWinButtonW(config, jlxPkgButtonLabel(item, st, busy))
			tx := rect.X + 2*m.pad
			room := rect.X + rect.W - 2*m.pad - btnW - m.gap - tx
			if room < jlxS(80) {
				room = rect.W / 2
			}
			ty := rect.Y + (rect.H-m.lineH[jlxRoleBody]-m.lineH[jlxRoleCaption])/2
			title := item.Name
			if st.state == jlxPkgOutdated {
				title += " •"
			}
			jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", title, room), L.ink, tx, ty)
			detailLine := item.Description
			if st.state != jlxPkgMissing {
				detailLine = jlxPkgStatusWord(st) + " · " + item.Description
			}
			jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", detailLine, room), L.muted, tx, ty+m.lineH[jlxRoleBody])

			btn := sdl.Rect{X: rect.X + rect.W - m.pad - btnW, Y: rect.Y + (rect.H-m.btnH)/2, W: btnW, H: m.btnH}
			label := jlxPkgButtonLabel(item, st, busy)
			jlxPkgDrawButton(r, config, L, jlxWinID(w, "act:"+strconv.Itoa(i)), btn, label, st.state != jlxPkgMissing, !busy, func(*Config) {
				jlxPkgRowAction(item, st)
			})
		}
		jlxScrollMark(r, L, list, first, last-first, len(rows))
	}

	// ── Detail strip ───────────────────────────────────────────────────────
	jlxPanel(r, detail, m.radius, L.surface2, L.border)
	sel := jlxPkgSelected(w, rows)
	dy := detail.Y + m.pad
	if busy {
		act, itemName := jlxPkgJobState.currentAction()
		head := "Working: " + act + " " + itemName
		jlxText(r, config, "label", jlxTruncate(config, "label", head, detail.W-2*m.pad), L.accent, detail.X+m.pad, dy)
		dy += m.lineH[jlxRoleLabel] + jlxS(4)
		if len(lines) > 0 {
			last := lines[len(lines)-1]
			if jobErr != "" {
				last = jobErr
			}
			jlxText(r, config, "caption", jlxTruncate(config, "caption", last, detail.W-2*m.pad), L.muted, detail.X+m.pad, dy)
		}
		// A modest progress bar: installs stream lines, not byte counts.
		barY := detail.Y + detail.H - m.pad - jlxS(5)
		jlxPanel(r, sdl.Rect{X: detail.X + m.pad, Y: barY, W: detail.W - 2*m.pad, H: jlxS(4)}, jlxS(2), L.raised, sdl.Color{})
		jlxSetColor(r, L.accent)
		_ = r.FillRect(&sdl.Rect{X: detail.X + m.pad, Y: barY, W: (detail.W - 2*m.pad) / 3, H: jlxS(4)})
	} else if sel != nil {
		st := jlxPkgStatusOf(sel.ID)
		head := sel.Name + " · " + sel.Size + " · " + jlxPkgStatusWord(st)
		jlxText(r, config, "label", jlxTruncate(config, "label", head, detail.W-2*m.pad), L.ink, detail.X+m.pad, dy)
		dy += m.lineH[jlxRoleLabel] + jlxS(4)
		jlxText(r, config, "caption", jlxTruncate(config, "caption", sel.Description, detail.W-2*m.pad), L.muted, detail.X+m.pad, dy)
		dy += m.lineH[jlxRoleCaption] + m.gap
		removeLabel := "Remove"
		btnW := jlxWinButtonW(config, removeLabel)
		removeRect := sdl.Rect{X: detail.X + detail.W - m.pad - btnW, Y: detail.Y + detail.H - m.pad - m.btnH, W: btnW, H: m.btnH}
		if st.state != jlxPkgMissing {
			jlxPkgDrawButton(r, config, L, jlxWinID(w, "remove"), removeRect, removeLabel, false, true, func(*Config) {
				jlxPkgStart(sel, "Remove")
			})
		} else {
			jlxPkgDrawButton(r, config, L, jlxWinID(w, "remove"), removeRect, removeLabel, false, false, nil)
		}
		// The source note stays clear of the Remove button.
		backend := jlxPkgBackend(*sel)
		if backend == "" {
			backend = "none"
		}
		src := "Source: " + backend
		if sel.Wine != nil {
			src = "Runs with Wine in a JukaLinux window"
		} else if sel.FlatpakID != "" {
			src = "Flatpak: " + sel.FlatpakID
		}
		jlxText(r, config, "caption", jlxTruncate(config, "caption", src, removeRect.X-detail.X-3*m.pad), L.muted, detail.X+m.pad, dy)
	} else {
		jlxText(r, config, "caption", "Choose a program to see its details.", L.muted, detail.X+m.pad, dy)
	}
}

func (j *jlxPkgJob) currentAction() (string, string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	name := j.itemID
	if item := jlxPkgByID(j.itemID); item != nil {
		name = item.Name
	}
	return j.action, name
}

// jlxPkgRowAction is what Enter or the row's button does.
func jlxPkgRowAction(item jlxPkgItem, st jlxPkgStatus) {
	if jlxPkgJobState.busy.Load() {
		return
	}
	switch st.state {
	case jlxPkgPresent:
		jlxPkgRunInWindow(appConfig, item.ID)
	case jlxPkgOutdated:
		jlxPkgStart(&item, "Update")
	default:
		jlxPkgStart(&item, "Install")
	}
}

// jlxPkgText and jlxPkgBackspace handle the Package Manager search field.
func jlxPkgText(w *jlxWindow, text string) {
	if w.pkg == nil {
		return
	}
	if r := []rune(w.pkg.query + text); len(r) > 64 {
		w.pkg.query = string(r[:64])
	} else {
		w.pkg.query += text
	}
	w.scroll = 0
	frameMarkDirty()
}

func jlxPkgBackspace(w *jlxWindow) {
	if w.pkg == nil {
		return
	}
	w.pkg.query = jlxDropLastRune(w.pkg.query)
	w.scroll = 0
	frameMarkDirty()
}
