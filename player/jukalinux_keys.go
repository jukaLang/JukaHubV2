package main

// jukalinux_keys.go — the JukaLinux on-screen keyboard.
//
// JukaHub has a keyboard of its own (vkeyboard.go), with suggestions, voice
// and a caret, and it is the better one for a single field. The desktop keeps
// this one all the same, for what its windows need and that one does not do:
// it types live into the editor and the terminal instead of into a field of
// its own that is submitted, it docks under the window so the line being
// typed stays in view, and a terminal's row of keys (Tab, the history, the
// characters a path is made of, Stop) is part of it. What it shares with
// JukaHub's is what a thumb learns: the same buttons do the same jobs
// (vkHandleControllerButton):
//
//	D-pad   move over the keys; every edge wraps round to the other side
//	A       press the key            X   Backspace (hold: repeats)
//	Y       Space                    Start  Enter: run, new line, next field
//	L1      Shift                    R1  letters / symbols
//	B       put the keyboard away    L2  Tab in a terminal
//
// A held D-pad repeats (navrepeat.go, followed from jlxTick). Key sizes come
// from the panel and the text size (jukalinux_metrics.go): a key is never
// smaller than its label.

import (
	"fmt"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

type jlxKeyboard struct {
	active bool
	target string
	shift  bool
	// sym is the symbols page, and back the control that had the focus when
	// the keyboard opened for a window (target "win").
	sym  bool
	back string
}

// jlxKbKey is one key. w is its width in tenths of a letter key, so a row of
// ten letters is 100 wide and every row is laid out on that scale.
type jlxKbKey struct {
	label  string
	insert string
	kind   string // text, shift, sym, back, enter, done, space, tab, up, down, stop
	w      int32
}

// jlxKbTerminal reports whether the keyboard is typing into a terminal: it
// then has the terminal's row of keys.
func jlxKbTerminal() *jlxTerm {
	if jlx.kb.target != "win" {
		return nil
	}
	if w := jlxActiveWindow(); w != nil && w.kind == jlxWinTerm {
		return w.term
	}
	return nil
}

// jlxKbEnterLabel is what Enter does for the field being typed.
func jlxKbEnterLabel(target string) string {
	switch target {
	case "win":
		return "Enter"
	case "email":
		return "Next"
	case "loginEntry":
		return "Sign in"
	}
	return "Done"
}

// jlxKbRows is the keyboard's layout for a target: a row of quick keys where
// the target has one (a terminal's Tab, history and path characters; an
// email's domain), the digits, three rows of letters or symbols, and the row
// with Space and Enter.
func jlxKbRows(shift, sym bool, target string, term, running bool) [][]jlxKbKey {
	key := func(s string) jlxKbKey {
		return jlxKbKey{label: s, insert: s, kind: "text", w: 10}
	}
	wide := func(s string, w int32) jlxKbKey {
		return jlxKbKey{label: s, insert: s, kind: "text", w: w}
	}
	letter := func(s string) jlxKbKey {
		if shift {
			s = strings.ToUpper(s)
		}
		return key(s)
	}
	row := func(keys string, one func(string) jlxKbKey) []jlxKbKey {
		var out []jlxKbKey
		for _, r := range keys {
			out = append(out, one(string(r)))
		}
		return out
	}
	var rows [][]jlxKbKey
	switch {
	case term:
		// What a command line is typed with, one press each. The last key is
		// Stop while a command runs.
		quick := []jlxKbKey{{label: "Tab", kind: "tab", w: 15}, {label: "↑", kind: "up", w: 10}, {label: "↓", kind: "down", w: 10},
			key("~"), key("/"), key("-"), key("."), key("|")}
		if running {
			quick = append(quick, jlxKbKey{label: "Stop", kind: "stop", w: 15})
		} else {
			quick = append(quick, wide("_", 15))
		}
		rows = append(rows, quick)
	case target == "email":
		// The whole domain in one press: every new account's address ends in it.
		rows = append(rows, []jlxKbKey{wide("@"+jlxEmailDomainForMode(), 40), wide("@", 15), wide(".", 15), wide("_", 15), wide("-", 15)})
	}
	rows = append(rows, row("1234567890", key))
	symLabel := "#+="
	if sym {
		symLabel = "abc"
		rows = append(rows, row("!@#$%^&*()", key), row("-_=+[]{}\\|", key), row(";:'\",<>?~`", key))
	} else {
		third := []jlxKbKey{{label: "Shift", kind: "shift", w: 15}}
		third = append(third, row("zxcvbnm", letter)...)
		third = append(third, wide(".", 15))
		rows = append(rows, row("qwertyuiop", letter), row("asdfghjkl", letter), third)
	}
	return append(rows, []jlxKbKey{
		{label: symLabel, kind: "sym", w: 15},
		{label: "Space", insert: " ", kind: "space", w: 35},
		{label: "Back", kind: "back", w: 15},
		{label: jlxKbEnterLabel(target), kind: "enter", w: 20},
		{label: "Hide", kind: "done", w: 15},
	})
}

// jlxKbRowsNow is the layout for what the keyboard is typing into right now.
func jlxKbRowsNow() [][]jlxKbKey {
	t := jlxKbTerminal()
	return jlxKbRows(jlx.kb.shift, jlx.kb.sym, jlx.kb.target, t != nil, t != nil && t.running())
}

// jlxKbRowWidth is a row's width on the scale where a letter key is 10.
func jlxKbRowWidth(row []jlxKbKey) int32 {
	total := int32(0)
	for _, k := range row {
		total += k.w
	}
	return total
}

// jlxKbKeySpan is where key col of a row sits on the 0..100 scale: a row
// narrower than 100 is centred.
func jlxKbKeySpan(row []jlxKbKey, col int) (from, to int32) {
	from = (100 - jlxKbRowWidth(row)) / 2
	for i := 0; i < col && i < len(row); i++ {
		from += row[i].w
	}
	if col >= 0 && col < len(row) {
		to = from + row[col].w
	}
	return from, to
}

// jlxKbFocus reads the focused key's row and column out of the focus id.
func jlxKbFocus() (row, col int, ok bool) {
	if !strings.HasPrefix(jlx.focusID, "kbk:") {
		return 0, 0, false
	}
	if _, err := fmt.Sscanf(strings.TrimPrefix(jlx.focusID, "kbk:"), "%d:%d", &row, &col); err != nil {
		return 0, 0, false
	}
	return row, col, true
}

// jlxKbMove moves the highlight one key. Left and right wrap round the row;
// up and down wrap round the keyboard and land on the key that sits over (or
// under) the middle of the one left behind, so crossing the wide Space key
// comes back out where it went in.
func jlxKbMove(dx, dy int) {
	rows := jlxKbRowsNow()
	r, c, ok := jlxKbFocus()
	if !ok || r < 0 || r >= len(rows) || c < 0 || c >= len(rows[r]) {
		jlx.focusID = "kbk:1:0"
		if len(rows) < 2 {
			jlx.focusID = "kbk:0:0"
		}
		jlx.navFocus = true
		return
	}
	if dx != 0 {
		c = jlxWrapIndex(c+dx, len(rows[r]))
	}
	if dy != 0 {
		from, to := jlxKbKeySpan(rows[r], c)
		mid := from + to
		r = jlxWrapIndex(r+dy, len(rows))
		best, bestGap := 0, int32(1<<30)
		for i := range rows[r] {
			f, t := jlxKbKeySpan(rows[r], i)
			gap := f + t - mid
			if gap < 0 {
				gap = -gap
			}
			if gap < bestGap {
				best, bestGap = i, gap
			}
		}
		c = best
	}
	jlx.focusID = fmt.Sprintf("kbk:%d:%d", r, c)
	jlx.navFocus = true
	PlayNavSound()
	frameMarkDirty()
}

func jlxKeyboardOpen(target string) {
	if target == "" {
		return
	}
	if target == "win" && !(jlx.kb.active && jlx.kb.target == "win") {
		jlx.kb.back = jlx.focusID
	}
	jlx.kb.active = true
	jlx.kb.target = target
	jlx.kb.shift = false
	jlx.kb.sym = false
	jlx.hold = jlxHold{}
	// The first letter row, not the quick keys or the digits: that is where
	// typing starts.
	rows := jlxKbRowsNow()
	first := 0
	for i, row := range rows {
		if len(row) == 10 && row[0].label == "q" {
			first = i
			break
		}
	}
	jlx.focusID = fmt.Sprintf("kbk:%d:0", first)
	jlx.navFocus = true
	frameMarkDirty()
}

func jlxKeyboardClose() {
	if !jlx.kb.active {
		return
	}
	jlx.kb.active = false
	jlx.hold = jlxHold{}
	target := jlx.kb.target
	jlx.kb.target = ""
	switch target {
	case "email":
		jlx.focusID = "setup:field:email"
	case "accountPass":
		jlx.focusID = "setup:field:pass"
	case "name":
		jlx.focusID = "setup:field:name"
	case "loginPass":
		jlx.focusID = "setup:field:loginpass"
	case "loginEntry":
		jlx.focusID = "login:field"
	case "win":
		jlx.focusID = jlx.kb.back
	default:
		jlxSetFocusDefault()
	}
	frameMarkDirty()
}

// jlxKeyboardKey is a real keyboard's key while the on-screen one is open.
func jlxKeyboardKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil {
		return true
	}
	// A real keyboard beside the on-screen one types into the window as if
	// the on-screen one were not there: Enter runs the line, arrows move the
	// caret. Only the pad walks the on-screen keys.
	if jlx.kb.target == "win" {
		if w := jlxActiveWindow(); w != nil && jlxWinKey(w, e, config) {
			return true
		}
	}
	switch e.Keysym.Sym {
	case sdl.K_BACKSPACE:
		jlxKbBackspace()
	case sdl.K_UP:
		jlxKbMove(0, -1)
	case sdl.K_DOWN:
		jlxKbMove(0, 1)
	case sdl.K_LEFT:
		jlxKbMove(-1, 0)
	case sdl.K_RIGHT:
		jlxKbMove(1, 0)
	case sdl.K_TAB:
		jlxKbMove(0, 1)
	case sdl.K_RETURN, sdl.K_KP_ENTER:
		// Enter on a real keyboard is the field's Enter, whatever on-screen
		// key the highlight happens to be on.
		jlxKbSubmit(config)
	default:
		return true
	}
	return true
}

// jlxKbPad is one pad button on the open keyboard. It takes every button:
// nothing behind the keyboard reacts while it is up.
func jlxKbPad(button uint8, config *Config) bool {
	switch button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		jlxKbMove(0, -1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		jlxKbMove(0, 1)
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		jlxKbMove(-1, 0)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		jlxKbMove(1, 0)
	case sdl.CONTROLLER_BUTTON_A:
		if strings.HasPrefix(jlx.focusID, "kbk:") {
			jlxActivateFocused(config)
		}
	case sdl.CONTROLLER_BUTTON_X:
		jlxKbBackspace()
		PlayBackSound()
		jlxHoldStart(button)
	case sdl.CONTROLLER_BUTTON_Y:
		jlxKbInsert(" ", config)
		PlayActivateSound()
	case sdl.CONTROLLER_BUTTON_START:
		jlxKbSubmit(config)
		PlayActivateSound()
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		jlx.kb.shift = !jlx.kb.shift
		PlayToggleSound()
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		jlx.kb.sym = !jlx.kb.sym
		jlxKbKeepFocus()
		PlayToggleSound()
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		jlxKeyboardClose()
		PlayBackSound()
	}
	frameMarkDirty()
	return true
}

// jlxKbKeepFocus keeps the highlight on a key that exists after the page of
// keys changed under it.
func jlxKbKeepFocus() {
	rows := jlxKbRowsNow()
	r, c, ok := jlxKbFocus()
	if !ok || r >= len(rows) {
		jlx.focusID = "kbk:0:0"
		return
	}
	if c >= len(rows[r]) {
		c = len(rows[r]) - 1
	}
	jlx.focusID = fmt.Sprintf("kbk:%d:%d", r, c)
}

// jlxKbSubmit is Enter for the field being typed: a window gets its Enter (a
// terminal runs the line, the editor starts a new one), an email moves on to
// the password, any other field is finished.
func jlxKbSubmit(config *Config) {
	switch jlx.kb.target {
	case "win":
		if w := jlxActiveWindow(); w != nil {
			jlxWinEnter(w, config)
		}
	case "email":
		jlxKeyboardClose()
		jlx.focusID = "setup:field:pass"
		jlxKeyboardOpen("accountPass")
	case "accountPass", "name", "loginPass":
		jlxKeyboardClose()
		jlxSetupNext(config)
	case "loginEntry":
		jlxKeyboardClose()
		jlxLoginSubmit(config)
	default:
		jlxKeyboardClose()
	}
	frameMarkDirty()
}

func jlxKbInsert(text string, config *Config) {
	jlxKbTargetInsert(jlx.kb.target, text)
}

func jlxKbTargetInsert(target, text string) {
	if target == "" || text == "" {
		return
	}
	if target == "win" {
		if w := jlxActiveWindow(); w != nil {
			jlxWinText(w, text)
		}
		return
	}
	p := (*string)(nil)
	limit := 80
	switch target {
	case "email":
		p = &jlx.setup.email
		limit = 120
	case "accountPass":
		p = &jlx.setup.accountPass
		limit = 80
	case "name":
		p = &jlx.setup.name
		limit = 32
	case "loginPass":
		p = &jlx.setup.loginPass
		limit = 80
	case "loginEntry":
		p = &jlx.login.entry
		limit = 80
	}
	if p == nil {
		return
	}
	if len([]rune(*p))+len([]rune(text)) > limit {
		return
	}
	*p += text
	jlx.setup.err = ""
	jlx.login.err = ""
	frameMarkDirty()
}

func jlxKbBackspace() {
	switch jlx.kb.target {
	case "win":
		if w := jlxActiveWindow(); w != nil {
			jlxWinBackspace(w)
		}
	case "email":
		jlx.setup.email = jlxDropLastRune(jlx.setup.email)
	case "accountPass":
		jlx.setup.accountPass = jlxDropLastRune(jlx.setup.accountPass)
	case "name":
		jlx.setup.name = jlxDropLastRune(jlx.setup.name)
	case "loginPass":
		jlx.setup.loginPass = jlxDropLastRune(jlx.setup.loginPass)
	case "loginEntry":
		jlx.login.entry = jlxDropLastRune(jlx.login.entry)
	}
	jlx.setup.err = ""
	jlx.login.err = ""
	frameMarkDirty()
}

func jlxKeyboardActivate(key jlxKbKey) {
	switch key.kind {
	case "shift":
		jlx.kb.shift = !jlx.kb.shift
		PlayToggleSound()
	case "sym":
		jlx.kb.sym = !jlx.kb.sym
		jlxKbKeepFocus()
		PlayToggleSound()
	case "enter":
		jlxKbSubmit(appConfig)
		PlayActivateSound()
	case "back":
		jlxKbBackspace()
	case "done":
		jlxKeyboardClose()
		PlayActivateSound()
	case "space":
		jlxKbInsert(" ", appConfig)
		PlayActivateSound()
	case "tab":
		if t := jlxKbTerminal(); t != nil {
			jlxTermComplete(t)
		}
	case "up", "down":
		if t := jlxKbTerminal(); t != nil {
			step := -1
			if key.kind == "down" {
				step = 1
			}
			jlxTermHistoryStep(t, step)
			PlayNavSound()
		}
	case "stop":
		if t := jlxKbTerminal(); t != nil {
			jlxTermStop(t)
			jlxKbKeepFocus()
		}
	case "text":
		jlxKbInsert(key.insert, appConfig)
		PlayActivateSound()
	}
	frameMarkDirty()
}

// ── Layout and drawing ───────────────────────────────────────────────────

// jlxKbHints is the keyboard's legend: the pad's buttons that are keys. With
// a real keyboard in use there is nothing to learn but the way out.
func jlxKbHints() []FooterHint {
	if hintsUseKeyboard() {
		return []FooterHint{{"Enter", jlxKbEnterLabel(jlx.kb.target)}, {"Esc", "Hide"}}
	}
	return []FooterHint{{"X", "Delete"}, {"Y", "Space"}, {"Start", jlxKbEnterLabel(jlx.kb.target)}, {"L1", "Shift"}, {"R1", "Symbols"}, {"B", "Hide"}}
}

// jlxKbHeight is the height the keyboard needs for its rows, a legend and,
// with preview, a line showing the text being typed.
func jlxKbHeight(rows int, preview bool) int32 {
	m := jlxM()
	h := m.pad + m.lineH[jlxRoleCaption] + m.gap + int32(rows)*(m.keyH+m.gap) + m.pad - m.gap
	if preview {
		h += m.lineH[jlxRoleLabel] + m.gap
	}
	return h
}

// jlxKbDockRect is where the window keyboard sits: along the bottom of the
// work area, as wide as its keys need. ok is false while it is not up.
func jlxKbDockRect() (sdl.Rect, bool) {
	if !jlx.kb.active || jlx.kb.target != "win" || jlx.screen != jlxScreenDesktop {
		return sdl.Rect{}, false
	}
	m := jlxM()
	area := jlxWorkArea()
	rows := len(jlxKbRowsNow())
	w := jlxS(760)
	if w > area.W-2*m.pad {
		w = area.W - 2*m.pad
	}
	h := jlxKbHeight(rows, jlxKbPreview())
	if h > area.H-2*m.pad {
		h = area.H - 2*m.pad
	}
	return sdl.Rect{X: area.X + (area.W-w)/2, Y: area.Y + area.H - h - m.pad, W: w, H: h}, true
}

// jlxKbPreview reports whether the keyboard shows the text being typed: only
// when it may be covering the field, which a window that fills the work area
// is moved clear of (jlxWinArea).
func jlxKbPreview() bool {
	w := jlxActiveWindow()
	return w == nil || w.place == jlxPlaceNormal
}

// jlxWinArea is the room a maximized or snapped window fills: the work area,
// less the docked keyboard while it is up, so the line being typed is over
// the keys and not under them.
func jlxWinArea() sdl.Rect {
	area := jlxWorkArea()
	if dock, ok := jlxKbDockRect(); ok {
		if h := dock.Y - jlxM().gap - area.Y; h >= jlxM().titleH*3 {
			area.H = h
		}
	}
	return area
}

// jlxDrawKeyboard draws the keys into rect: a legend, the text being typed
// when preview asks for it, then the rows, each key as wide as its share of
// the row and as tall as the room allows.
func jlxDrawKeyboard(r *sdl.Renderer, config *Config, L jlxPalette, rect sdl.Rect, preview bool) {
	if !jlx.kb.active {
		return
	}
	m := jlxM()
	jlxPanel(r, rect, jlxS(12), sdl.Color{R: L.bg.R, G: L.bg.G, B: L.bg.B, A: 90}, L.border)
	inner := sdl.Rect{X: rect.X + m.pad, Y: rect.Y + m.pad, W: rect.W - 2*m.pad, H: rect.H - 2*m.pad}
	y := inner.Y
	jlxDrawHint(r, config, L, sdl.Rect{X: inner.X, Y: y, W: inner.W, H: m.lineH[jlxRoleCaption]}, jlxKbHints()...)
	y += m.lineH[jlxRoleCaption] + m.gap
	if preview {
		// The keyboard may be covering the field it types into, so it shows
		// the end of the text itself.
		typed := ""
		if w := jlxActiveWindow(); w != nil {
			typed = jlxWinTyping(w)
		}
		runes := []rune(typed)
		if len(runes) > 60 {
			typed = "…" + string(runes[len(runes)-60:])
		}
		jlxTextRaw(r, config, "label", jlxTailRaw(config, "label", typed+"|", inner.W), L.ink, inner.X, y)
		y += m.lineH[jlxRoleLabel] + m.gap
	}
	rows := jlxKbRowsNow()
	keyH := m.keyH
	if room := (inner.Y + inner.H - y + m.gap) / int32(len(rows)); room-m.gap < keyH {
		keyH = room - m.gap
	}
	if keyH < 8 {
		return
	}
	// A key's label in the largest role that fits the key's height.
	font := "heading"
	if m.lineH[jlxRoleHeading] > keyH {
		font = "label"
	}
	if jlxLineH(config, font) > keyH {
		font = "caption"
	}
	for ri, row := range rows {
		for ci, k := range row {
			from, to := jlxKbKeySpan(row, ci)
			x0 := inner.X + inner.W*from/100
			x1 := inner.X + inner.W*to/100
			id := fmt.Sprintf("kbk:%d:%d", ri, ci)
			keyRect := sdl.Rect{X: x0 + m.gap/2, Y: y, W: x1 - x0 - m.gap, H: keyH}
			focused := jlx.focusID == id
			fill, border, ink := L.surface2, L.border, L.ink
			if k.kind != "text" {
				fill = L.raised
			}
			if (k.kind == "shift" && jlx.kb.shift) || k.kind == "stop" {
				border = L.accent
			}
			if focused {
				fill, border, ink = L.accent, L.accent, jlxDarkInk
			}
			jlxPanel(r, keyRect, jlxS(7), fill, border)
			// A key's own character is content; a named key is interface text.
			if k.kind == "text" || k.kind == "up" || k.kind == "down" {
				label := jlxTruncateRaw(config, font, k.label, keyRect.W-2)
				jlxTextRaw(r, config, font, label, ink, keyRect.X+(keyRect.W-jlxTextWidthRaw(config, font, label))/2, jlxMidY(keyRect.Y, keyRect.H, font))
			} else {
				f := font
				if jlxTextWidth(config, f, k.label) > keyRect.W-4 {
					f = "caption"
				}
				label := jlxTruncate(config, f, k.label, keyRect.W-2)
				jlxCenterText(r, config, f, label, ink, keyRect.X+keyRect.W/2, jlxMidY(keyRect.Y, keyRect.H, f))
			}
			key := k
			jlxAddHit(id, keyRect, true, func(*Config) { jlxKeyboardActivate(key) })
		}
		y += keyH + m.gap
	}
}

// jlxDrawWinKeyboard is the on-screen keyboard for a window: a panel docked
// at the bottom of the work area, above every window.
func jlxDrawWinKeyboard(r *sdl.Renderer, config *Config, L jlxPalette) {
	rect, ok := jlxKbDockRect()
	if !ok {
		return
	}
	fill := L.surface
	fill.A = 255
	jlxPanel(r, sdl.Rect{X: rect.X + jlxS(4), Y: rect.Y + jlxS(6), W: rect.W, H: rect.H}, jlxS(12), sdl.Color{R: 0, G: 0, B: 0, A: 110}, sdl.Color{})
	jlxPanel(r, rect, jlxS(12), fill, L.border)
	// The panel swallows clicks between its keys, so one that misses a key
	// does not land on the window underneath.
	jlxAddHit("kbk:panel", rect, false, nil)
	jlxDrawKeyboard(r, config, L, rect, jlxKbPreview())
}
