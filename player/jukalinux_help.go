package main

// jukalinux_help.go — the Help window: the desktop's controls, on the device.
//
// The desktop is driven by a pad first, and what a button does changes with
// what is in hand: a Brick has no sticks, a plugged-in keyboard adds the
// shortcuts, and the on-screen hints already name only what is there. Help
// does the same: it lists the controls this device actually has, grouped the
// way a day goes — the desktop, then windows, workspaces, typing and the
// apps — with a filter so "what does B do?" is one word away.
//
// It is a list window like the All apps window: a search field up top, rows
// the D-pad can walk under it, L2 / R2 paging. Nothing here acts; A on a row
// only moves the ring, which is what reading along with a controller needs.

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxHelp is the Help window's state: the words the filter narrows by.
// Like the library's query it is view state, not saved with the session.
type jlxHelp struct {
	query string
}

// jlxHelpRow is one line of Help: what to press, and what it does. A header
// row carries a section title; a key row carries the control. kb and stick
// mark the rows a device without a keyboard or sticks never shows.
type jlxHelpRow struct {
	keys   string
	text   string
	header bool
	kb     bool
	stick  bool
}

type jlxHelpSection struct {
	title string
	rows  []jlxHelpRow
}

// jlxHelpSections is the whole reference, before the device and the filter
// narrow it. The wording follows docs/JUKALINUX.md; each text stays short
// enough to read in a half-width window on a Brick.
func jlxHelpSections() []jlxHelpSection {
	return []jlxHelpSection{
		{title: "The desktop", rows: []jlxHelpRow{
			{keys: "Menu", text: "Open Start, everywhere — even over the JukaHub window."},
			{keys: "Start", text: "Also opens Start — except while the JukaHub window has the focus."},
			{keys: "D-pad", text: "Move the focus. Held, it repeats."},
			{keys: "A", text: "Press the focused control."},
			{keys: "B", text: "Back: close a menu, the clock card or the notification center, put the keyboard away, go up a folder in Files. It never closes a window."},
			{keys: "X", text: "The menu of what has the focus: a window's, an icon's, the shelf's."},
			{keys: "Y", text: "Maximize or restore the focused window; with none focused, open Settings."},
			{keys: "L1 / R1", text: "The window switcher. In Start they turn its pages."},
			{keys: "Left stick", text: "Bring the pointer out and move it.", stick: true},
			{keys: "Right stick", text: "Scroll the window under the pointer, or the focused one.", stick: true},
			{keys: "Pointer out", text: "While the pointer is on screen, A clicks, B right-clicks, X opens the menu of, and Y maximizes, whatever is under it.", stick: true},
			{keys: "Keyboard", text: "Type into the focused window; arrows and Tab move, Enter presses, Esc goes back.", kb: true},
		}},
		{title: "Windows", rows: []jlxHelpRow{
			{keys: "Window menu", text: "X on a window: Move, Resize, Snap left / right, Maximize, Restore size, Minimize, Close."},
			{keys: "Title bar", text: "Press it to bring the window forward; double-click it to maximize or restore.", stick: true},
			{keys: "Alt+Tab", text: "The window switcher: Tab moves, let go of Alt to open, Esc cancels.", kb: true},
			{keys: "Alt+F4", text: "Close the focused window.", kb: true},
			{keys: "Alt+F7 / F8", text: "Move / resize from the keyboard: arrows step, Tab turns the resize corner, Enter keeps, Esc puts it back.", kb: true},
			{keys: "Alt+F9 / F10", text: "Minimize / maximize or restore.", kb: true},
			{keys: "Super+arrows", text: "Left / Right snap to a half; Up / Down maximize or restore; Super+D shows the desktop.", kb: true},
			{keys: "Super+Shift+arrows", text: "Resize from the lower-right corner: Left and Up smaller, Right and Down larger.", kb: true},
			{keys: "Drag", text: "Hold A on a title bar and move the stick to move the window; an edge or corner resizes. Drop on the top edge to maximize, the left or right edge to snap.", stick: true},
		}},
		{title: "Workspaces", rows: []jlxHelpRow{
			{keys: "Tray dots", text: "The four dots at the left of the tray are the workspace switch. A on them opens the Task view; A on a card goes there."},
			{keys: "Super+Tab", text: "The Task view: every workspace and its windows.", kb: true},
			{keys: "Ctrl+Alt+Left / Right", text: "Previous or next workspace; Super+1…4 goes straight to one.", kb: true},
			{keys: "Window menu", text: "Move to next workspace sends a window over; it keeps running there."},
		}},
		{title: "Typing", rows: []jlxHelpRow{
			{keys: "A on a field", text: "Open the on-screen keyboard. In a window it docks at the bottom, so the line being typed stays in view."},
			{keys: "D-pad", text: "Move over the keys; every edge wraps round to the other side."},
			{keys: "X / Y", text: "Backspace / space."},
			{keys: "Start", text: "Enter: run the line, start a new line, go to the next field."},
			{keys: "L1 / R1", text: "Shift / letters and symbols."},
			{keys: "L2", text: "Tab, which completes a path in the terminal."},
			{keys: "B", text: "Put the keyboard away."},
		}},
		{title: "Terminal", rows: []jlxHelpRow{
			{keys: "A on the line", text: "Type a command."},
			{keys: "Run", text: "Run the line — the button beside it, Start while the keyboard is up, or Enter."},
			{keys: "Stop", text: "End the running command."},
			{keys: "Ctrl+C", text: "Stop the running command.", kb: true},
			{keys: "History", text: "The last ten commands, newest first. Picking one puts it on the line to change or run."},
			{keys: "Tab", text: "Finish the path being typed: one match completes, several complete as far as they agree."},
			{keys: "Up from the line", text: "Walk into the output; L2 / R2 page from anywhere, B comes back."},
			{keys: "Ctrl+L", text: "Clear the window.", kb: true},
		}},
		{title: "Files", rows: []jlxHelpRow{
			{keys: "B", text: "Up a folder."},
			{keys: "X", text: "The window menu; its Actions row renames, copies, cuts, pastes and deletes."},
			{keys: "Filter", text: "The toolbar button narrows the folder to names holding every word typed."},
			{keys: "Sort", text: "Cycles by name, by size, by newest; folders stay first."},
			{keys: "Space", text: "Quick Look previews the focused file or folder.", kb: true},
			{keys: "F2", text: "Rename the focused item.", kb: true},
			{keys: "Ctrl+C / X / V", text: "Copy, cut and paste; a cut then paste moves.", kb: true},
			{keys: "Delete", text: "To the Trash; Restore in its Actions puts it back.", kb: true},
		}},
		{title: "Around the desktop", rows: []jlxHelpRow{
			{keys: "All apps", text: "The chip at the right of Start's heading: every app the device knows, one searchable list."},
			{keys: "Store", text: "Installs .jlx apps from the store folder; a program is asked about before it runs."},
			{keys: "Package Manager", text: "Installs Linux and Windows programs, and opens .flatpak, .deb, .exe and .msi files."},
			{keys: "Bell in the tray", text: "The notification center. Do not disturb and the other quick settings are in Control Center."},
			{keys: "Super+N", text: "Open or close the notification center.", kb: true},
			{keys: "Super+Shift+C", text: "Open or close Control Center.", kb: true},
			{keys: "Super+Shift+3", text: "Take a screenshot.", kb: true},
			{keys: "F2", text: "Quick switch between dark and light. On a Files row it renames.", kb: true},
			{keys: "Settings → Accessibility", text: "Text size, and which button does what."},
			{keys: "Settings → About", text: "What the desktop cost the last minute it was left alone."},
		}},
	}
}

// jlxHelpRowsFor is what the window shows: every section's rows for the
// device in hand — pad rows always, keyboard rows while a keyboard is the
// vocabulary, stick rows while a stick may move the pointer — narrowed by
// the filter, every word of which has to appear in a row's keys or text. A
// section whose rows all fall away loses its heading too.
func jlxHelpRowsFor(query string) []jlxHelpRow {
	kb := hintsUseKeyboard()
	stick := jlxPadSticks()
	terms := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	var rows []jlxHelpRow
	for _, section := range jlxHelpSections() {
		var kept []jlxHelpRow
		for _, row := range section.rows {
			if row.kb && !kb {
				continue
			}
			if row.stick && !stick {
				continue
			}
			if len(terms) > 0 && !jlxHelpMatches(row, terms) {
				continue
			}
			kept = append(kept, row)
		}
		if len(kept) == 0 {
			continue
		}
		rows = append(rows, jlxHelpRow{keys: section.title, header: true})
		rows = append(rows, kept...)
	}
	return rows
}

// jlxHelpRows is jlxHelpRowsFor with the window's own filter words.
func jlxHelpRows(w *jlxWindow) []jlxHelpRow {
	query := ""
	if w != nil && w.help != nil {
		query = w.help.query
	}
	return jlxHelpRowsFor(query)
}

// jlxHelpSkipHeading moves at past heading rows in the direction of dir, so
// the ring only rests on controls. The result is out of range when no control
// lies that way.
func jlxHelpSkipHeading(rows []jlxHelpRow, at, dir int) int {
	step := 1
	if dir < 0 {
		step = -1
	}
	for at >= 0 && at < len(rows) && rows[at].header {
		at += step
	}
	return at
}

// jlxHelpMatches reports whether every word of the filter appears in the
// row's keys or text, the rule Files' filter and the library's search use.
func jlxHelpMatches(row jlxHelpRow, terms []string) bool {
	hay := strings.ToLower(row.keys + " " + row.text)
	for _, term := range terms {
		if !strings.Contains(hay, term) {
			return false
		}
	}
	return true
}

// jlxOpenHelp opens the Help window, or brings the open one forward. It is a
// desktop app: setup and sign-in have their own screens and no window stack,
// so there it does nothing rather than open one nobody can see.
func jlxOpenHelp(config *Config) {
	if jlx.screen != jlxScreenDesktop {
		return
	}
	w := jlxWinOpenSingle(jlxWinHelp, "help", "Help", "help", 760, 560, 400, 300)
	if w == nil {
		return
	}
	if w.help == nil {
		w.help = &jlxHelp{}
	}
	if w.focus == "" {
		w.focus = jlxWinID(w, "help:field")
		if jlxActiveWindow() == w {
			jlx.focusID = w.focus
			jlx.navFocus = true
		}
	}
	frameMarkDirty()
}

func jlxDrawHelp(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	m := jlxM()
	if w.help == nil {
		w.help = &jlxHelp{}
	}
	rows := jlxHelpRows(w)
	all := jlxHelpRowsFor("")

	// The filter field, with a cross to clear it while it holds words.
	field := sdl.Rect{X: body.X + m.pad, Y: body.Y + m.pad, W: body.W - 2*m.pad, H: m.btnH}
	searchID := jlxWinID(w, "help:field")
	border := L.border
	if jlx.focusID == searchID {
		border = L.accent
	}
	jlxPanel(r, field, m.radius, L.surface2, border)
	icon := m.icon
	iconDraw(r, "search", sdl.Rect{X: field.X + m.pad, Y: field.Y + (field.H-icon)/2, W: icon, H: icon}, L.muted)
	tx := field.X + m.pad + icon + m.gap
	clearRoom := int32(0)
	if w.help.query != "" {
		clearRoom = icon + m.gap
	}
	room := field.X + field.W - m.pad - clearRoom - tx
	label, ink := w.help.query, L.ink
	if label == "" {
		label, ink = uiT("Search the controls"), L.muted
	}
	jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", label, room), ink, tx, jlxMidY(field.Y, field.H, "body"))
	jlxAddHit(searchID, field, true, func(*Config) {
		jlx.focusID = searchID
		jlxKeyboardOpen("win")
	})
	if w.help.query != "" {
		clear := sdl.Rect{X: field.X + field.W - m.pad - icon, Y: field.Y + (field.H-icon)/2, W: icon, H: icon}
		iconDraw(r, "close", clear, L.muted)
		jlxAddHit(jlxWinID(w, "help:clear"), sdl.Rect{X: clear.X - m.gap/2, Y: field.Y, W: clear.W + m.gap, H: field.H}, true, func(*Config) {
			jlxHelpClearFilter(w)
			jlx.focusID = searchID
		})
	}

	countY := field.Y + field.H + m.gap
	count := pluralizeCount(len(rows), "control", "controls")
	if strings.TrimSpace(w.help.query) != "" {
		count = fmt.Sprintf(uiT("%d of %d controls"), len(rows), len(all))
	}
	jlxText(r, config, "caption", jlxTruncate(config, "caption", count, body.W-2*m.pad), L.muted, body.X+m.pad, countY)

	top := countY + m.lineH[jlxRoleCaption] + m.gap
	list := sdl.Rect{X: body.X + m.pad, Y: top, W: body.W - 2*m.pad, H: body.Y + body.H - m.pad - top}
	if len(rows) == 0 {
		w.rows = 0
		jlxCenterText(r, config, "body", uiT("Nothing matches"), L.muted, body.X+body.W/2, list.Y+m.pad)
		note := uiT("Try another word, or clear the filter.")
		jlxCenterText(r, config, "caption", jlxTruncate(config, "caption", note, body.W-2*m.pad), L.muted, body.X+body.W/2, list.Y+m.pad+m.lineH[jlxRoleBody]+m.gap)
		btnLabel := uiT("Clear the filter")
		btnW := jlxWinButtonW(config, btnLabel)
		if btnW > body.W-2*m.pad {
			btnW = body.W - 2*m.pad
		}
		by := list.Y + m.pad + m.lineH[jlxRoleBody] + m.gap + m.lineH[jlxRoleCaption] + m.gap
		if by+m.btnH <= list.Y+list.H {
			jlxWinButton(r, config, L, jlxWinID(w, "help:none"), sdl.Rect{X: body.X + (body.W-btnW)/2, Y: by, W: btnW, H: m.btnH}, btnLabel, true, func(*Config) {
				jlxHelpClearFilter(w)
			})
		}
		return
	}
	drawn := jlxFitHelp(r, config, L, w, rows, list)
	jlxScrollMark(r, L, list, int(w.scroll), drawn, len(rows))
}

// jlxFitHelp draws the rows from the window's scroll mark until the list is
// full, and says how many it drew. The rows are of their own heights — a
// heading is one line, a control's text wraps — so the list is laid out here
// rather than through the even-row jlxListWindow, and the window's rows count
// is what L2 / R2 page by.
func jlxFitHelp(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, rows []jlxHelpRow, list sdl.Rect) int {
	m := jlxM()
	if int(w.scroll) >= len(rows) {
		w.scroll = int32(len(rows) - 1)
	}
	if w.scroll < 0 {
		w.scroll = 0
	}
	lhHead := m.lineH[jlxRoleHeading]
	lhBody, lhCap := m.lineH[jlxRoleBody], m.lineH[jlxRoleCaption]
	keysW := jlxHelpKeysW(config, rows, list)
	bottom := list.Y + list.H
	y := list.Y
	// whole counts the rows that fit entirely: paging by it keeps the focused
	// row from landing on the clipped one at the bottom.
	drawn, whole := 0, 0
	for i := int(w.scroll); i < len(rows); i++ {
		// No room for another row: stop, rather than draw one that pokes out
		// under the window and takes the presses meant for what is below it.
		if y+m.pad > bottom {
			break
		}
		row := rows[i]
		if row.header {
			h := lhHead + 2*m.pad
			if drawn > 0 {
				h += jlxS(8)
			}
			rect := sdl.Rect{X: list.X, Y: y, W: list.W, H: h}
			jlxTextRaw(r, config, "heading", uiT(row.keys), L.ink, rect.X+m.pad, rect.Y+m.pad+jlxS(2))
			jlxBrandRule(r, sdl.Rect{X: rect.X + m.pad, Y: rect.Y + m.pad + lhHead + jlxS(3), W: rect.W - 2*m.pad, H: jlxS(2)}, L)
			// A heading names a group; it is read, not pressed, so it stays
			// out of the D-pad's chain but keeps its place in the row count.
			jlxAddHit(jlxWinID(w, "row:"+strconv.Itoa(i)), jlxHelpHitRect(rect, bottom), false, nil)
			y += h
			if y <= bottom {
				whole++
			}
		} else {
			textX := list.X + 2*m.pad + keysW + m.gap
			textRoom := list.X + list.W - m.pad - textX
			textH := lhCap
			// Measured the way it is drawn: the translated text, wrapped by
			// the same rule jlxWrappedText wraps by.
			if font := jlxFont(config, "caption"); font != nil && textRoom > jlxS(40) {
				if lines := len(wrapTextLinesRaw(font, uiT(row.text), textRoom, 3)); lines > 1 {
					textH = int32(lines)*lhCap + int32(lines-1)*jlxS(4)
				}
			}
			h := 2*m.pad + lhBody
			if textH > lhBody {
				h = 2*m.pad + textH
			}
			rect := sdl.Rect{X: list.X, Y: y, W: list.W - m.pad, H: h}
			id := jlxWinID(w, "row:"+strconv.Itoa(i))
			fill, border := L.raised, sdl.Color{}
			if jlx.focusID == id {
				fill, border = jlxMix(L.raised, L.accent, 0.08), L.accent
			}
			jlxPanel(r, rect, m.radius, fill, border)
			inner := lhBody
			if textH > inner {
				inner = textH
			}
			ty := rect.Y + (rect.H-inner)/2
			jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", uiT(row.keys), keysW), L.ink, rect.X+m.pad, ty)
			jlxWrappedText(r, config, "caption", row.text, L.muted, textX, ty, textRoom, 3)
			// A row is a line to read, not a button: the ring walks it so a
			// pad can keep its place, and A on it does nothing.
			jlxAddHit(id, jlxHelpHitRect(rect, bottom), true, nil)
			if y+h <= bottom {
				whole++
			}
			y += h + m.gap
		}
		drawn++
	}
	w.rows = max(whole, 1)
	return drawn
}

// jlxHelpHitRect is a row's hit rect, kept inside the list: a row that hangs
// past the bottom of the window must not take the presses meant for what is
// under it.
func jlxHelpHitRect(rect sdl.Rect, bottom int32) sdl.Rect {
	if rect.Y+rect.H > bottom {
		rect.H = bottom - rect.Y
	}
	if rect.H < 1 {
		rect.H = 1
	}
	return rect
}

// jlxHelpKeysW is the keys column's width: as wide as the widest key text of
// the list, within two fifths of the list, so the descriptions keep their
// room on a half-width Brick window.
func jlxHelpKeysW(config *Config, rows []jlxHelpRow, list sdl.Rect) int32 {
	m := jlxM()
	widest := int32(0)
	for _, row := range rows {
		if row.header {
			continue
		}
		if n := jlxTextWidthRaw(config, "body", uiT(row.keys)); n > widest {
			widest = n
		}
	}
	if max := list.W * 2 / 5; widest > max {
		widest = max
	}
	if min := jlxS(72); widest < min {
		widest = min
	}
	return widest + m.pad
}

func jlxHelpText(w *jlxWindow, text string) {
	if w == nil || w.help == nil || text == "" {
		return
	}
	if len([]rune(w.help.query))+len([]rune(text)) > 64 {
		return
	}
	w.help.query += text
	w.scroll = 0
	jlx.focusID = jlxWinID(w, "help:field")
	frameMarkDirty()
}

func jlxHelpBackspace(w *jlxWindow) {
	if w == nil || w.help == nil {
		return
	}
	w.help.query = jlxDropLastRune(w.help.query)
	w.scroll = 0
	jlx.focusID = jlxWinID(w, "help:field")
	frameMarkDirty()
}

// jlxHelpClearFilter empties the filter and rewinds the list.
func jlxHelpClearFilter(w *jlxWindow) {
	if w == nil || w.help == nil {
		return
	}
	w.help.query = ""
	w.scroll = 0
	frameMarkDirty()
}
