package main

// jukalinux_apps.go — the small JukaLinux apps: Settings, Store, Camera,
// Calculator and Tasks. Each is a function that draws into its window's body
// and adds its controls to the hit map under the window's prefix; a list's
// rows are named "row:<n>" so the window manager can scroll them with the
// D-pad (jlxListStep).

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxDarkInk is the text colour on an accent-filled control, in both themes.
var jlxDarkInk = sdl.Color{R: 4, G: 29, B: 18, A: 255}

// jlxWinButton is a button sized for a window: the label font, centred.
func jlxWinButton(r *sdl.Renderer, config *Config, L jlxPalette, id string, rect sdl.Rect, label string, primary bool, act func(*Config)) {
	fill, ink, border := L.raised, L.ink, L.border
	if primary {
		fill, ink, border = L.accent, jlxDarkInk, L.accent
	}
	if jlx.focusID == id {
		border = L.accent
		if primary {
			border = L.ink
		}
	}
	jlxPanel(r, rect, 8, fill, border)
	label = jlxTruncate(config, "label", label, rect.W-12)
	jlxCenterText(r, config, "label", label, ink, rect.X+rect.W/2, rect.Y+(rect.H-jlxLineH(config, "label"))/2)
	jlxAddHit(id, rect, true, act)
}

// jlxScrollMark draws a thin scroll thumb at a list's right edge when the
// list has more rows than it shows.
func jlxScrollMark(r *sdl.Renderer, L jlxPalette, area sdl.Rect, first, shown, count int) {
	if count <= shown || shown <= 0 || area.H < 24 {
		return
	}
	h := area.H * int32(shown) / int32(count)
	if h < 18 {
		h = 18
	}
	y := area.Y + (area.H-h)*int32(first)/int32(count-shown)
	jlxSetColor(r, L.border)
	_ = r.FillRect(&sdl.Rect{X: area.X + area.W - 5, Y: y, W: 3, H: h})
}

// ── Settings ─────────────────────────────────────────────────────────────

// jlxSettingsCount is how many rows the Settings window drew last.
var jlxSettingsCount int

func jlxOpenSettings(config *Config) {
	jlxWinOpenSingle(jlxWinSettings, "settings", "Settings", "settings", 600, 520, 420, 240)
}

type jlxSettingsRow struct {
	label string
	value string
	act   func(*Config)
}

func jlxSettingsRows(config *Config) []jlxSettingsRow {
	rows := []jlxSettingsRow{
		{label: "Theme", value: strings.Title(jlxThemeName()), act: func(c *Config) { jlxToggleTheme(c) }},
		{label: "Shelf edge", value: strings.Title(jlx.state.Taskbar), act: func(*Config) {
			jlx.state.Taskbar = jlxNextTaskbar(jlx.state.Taskbar)
			jlxSaveState()
			PlayToggleSound()
		}},
		{label: "Hide the shelf", value: jlxBoolWord(jlx.state.Collapsed), act: func(*Config) {
			jlx.state.Collapsed = !jlx.state.Collapsed
			jlxSaveState()
			PlayToggleSound()
		}},
		{label: "Start JukaLinux at boot", value: jlxBoolWord(jlx.state.Boot), act: func(*Config) {
			jlx.state.Boot = !jlx.state.Boot
			jlxSaveState()
			PlayToggleSound()
		}},
		{label: "Pinned apps", value: fmt.Sprintf("%d on the shelf", len(jlxPins())), act: func(*Config) {
			jlxNotice("R2 (right click) or X on an app's icon pins or unpins it.", false)
		}},
	}
	if u := jlxCurrentUser(config); u != nil {
		rows = append(rows,
			jlxSettingsRow{label: "Account", value: u.Email, act: func(*Config) {
				jlxNotice("The account password is separate from the sign-in secret.", false)
			}},
			jlxSettingsRow{label: "Sign-in method", value: jlxLoginKindLabel(u.LoginKind), act: func(*Config) {
				jlxNotice("Add another user to choose a different method in this build.", false)
			}},
		)
	}
	return append(rows,
		jlxSettingsRow{label: "Add another user", value: "Open setup", act: func(c *Config) { jlxSetupStart(c, true) }},
		jlxSettingsRow{label: "Cursor pack", value: "Blossom", act: func(c *Config) {
			jlxSetBlossomCursor(c)
			jlxNotice("Blossom is the JukaLinux cursor.", false)
		}},
		jlxSettingsRow{label: "Startup sound", value: "JukaHub chime", act: func(*Config) {
			jlxNotice("Put your own sound in data/jukalinux/sounds; playback comes next.", false)
		}},
		jlxSettingsRow{label: "Lock", value: "Sign-in screen", act: func(c *Config) { jlxLock(c) }},
		jlxSettingsRow{label: "Switch to JukaHub", value: "Hide the desktop", act: func(c *Config) { jlxSwitchToJukaHub(c) }},
		jlxSettingsRow{label: "About", value: "JukaLinux " + jlxVersion, act: func(*Config) {
			jlxNotice("JukaLinux "+jlxVersion+", the desktop of JukaHub. Its files are in data/jukalinux.", false)
		}},
	)
}

func jlxDrawSettings(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	rows := jlxSettingsRows(config)
	jlxSettingsCount = len(rows)
	const rowH = 38
	list := sdl.Rect{X: body.X + 12, Y: body.Y + 12, W: body.W - 24, H: body.H - 24}
	first, last := jlxListWindow(w, len(rows), int(list.H/rowH))
	lineBody := jlxLineH(config, "body")
	lineLabel := jlxLineH(config, "label")
	for i := first; i < last; i++ {
		rect := sdl.Rect{X: list.X, Y: list.Y + int32(i-first)*rowH, W: list.W - 8, H: rowH - 4}
		id := jlxWinID(w, "row:"+strconv.Itoa(i))
		border := sdl.Color{}
		if jlx.focusID == id {
			border = L.accent
		}
		jlxPanel(r, rect, 8, L.raised, border)
		jlxText(r, config, "body", jlxTruncate(config, "body", rows[i].label, rect.W/2), L.ink, rect.X+12, rect.Y+(rect.H-lineBody)/2)
		value := jlxTruncate(config, "label", rows[i].value, rect.W/2-24)
		jlxRightText(r, config, "label", value, L.muted, rect.X+rect.W-12, rect.Y+(rect.H-lineLabel)/2)
		jlxAddHit(id, rect, true, rows[i].act)
	}
	jlxScrollMark(r, L, list, first, last-first, len(rows))
}

// ── Store ────────────────────────────────────────────────────────────────

func jlxOpenStore(config *Config) {
	jlxRefreshApps()
	jlxWinOpenSingle(jlxWinStore, "store", "Store", "store", 720, 460, 460, 240)
}

func jlxInstalledByName(name string) jlxApp {
	for _, app := range jlx.installed {
		if strings.EqualFold(app.Name, name) {
			return app
		}
	}
	return jlxApp{}
}

func jlxDrawStore(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	// Toolbar: Rescan, then where the apps come from.
	jlxWinButton(r, config, L, jlxWinID(w, "rescan"), sdl.Rect{X: body.X + 12, Y: body.Y + 10, W: 96, H: 30}, "Rescan", false, func(*Config) {
		jlxRefreshApps()
		jlxNotice(fmt.Sprintf("%d app file(s) in the store folder", len(jlx.store)), false)
	})
	note := fmt.Sprintf("Local apps from data/jukalinux/store  ·  %d installed", len(jlx.installed))
	jlxText(r, config, "caption", jlxTruncate(config, "caption", note, body.W-136), L.muted, body.X+120, body.Y+10+(30-jlxLineH(config, "caption"))/2)

	list := sdl.Rect{X: body.X + 12, Y: body.Y + 50, W: body.W - 24, H: body.H - 60}
	if len(jlx.store) == 0 {
		w.rows = 0
		iconDraw(r, "store", sdl.Rect{X: list.X + 8, Y: list.Y + 14, W: 40, H: 40}, L.muted)
		jlxText(r, config, "body", "No app files in the store yet", L.ink, list.X+62, list.Y+12)
		jlxWrappedText(r, config, "label", "Put a .jlx file in data/jukalinux/store and press Rescan. README.txt in that folder has the format.", L.muted, list.X+62, list.Y+40, list.W-74, 3)
		return
	}
	const rowH = 64
	first, last := jlxListWindow(w, len(jlx.store), int(list.H/rowH))
	for i := first; i < last; i++ {
		app := jlx.store[i]
		rect := sdl.Rect{X: list.X, Y: list.Y + int32(i-first)*rowH, W: list.W - 8, H: rowH - 6}
		jlxPanel(r, rect, 10, L.raised, L.border)
		iconDraw(r, jlxAppIcon(app), sdl.Rect{X: rect.X + 12, Y: rect.Y + (rect.H-32)/2, W: 32, H: 32}, L.ink)
		jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", app.Name, rect.W-180), L.ink, rect.X+56, rect.Y+8)
		sub := app.Description
		if sub == "" {
			sub = "JukaLinux app"
		}
		if app.Version != "" {
			sub = "v" + app.Version + " · " + sub
		}
		jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", sub, rect.W-180), L.muted, rect.X+56, rect.Y+33)

		installed := jlxInstalledByName(app.Name)
		label := "Install"
		if installed.Path != "" {
			label = "Open"
		}
		btn := sdl.Rect{X: rect.X + rect.W - 100, Y: rect.Y + (rect.H-32)/2, W: 88, H: 32}
		jlxWinButton(r, config, L, jlxWinID(w, "row:"+strconv.Itoa(i)), btn, label, installed.Path == "", func(c *Config) {
			if installed.Path != "" {
				jlxLaunchApp(c, installed)
				return
			}
			got, err := jlxInstallApp(jlx.paths, app.Path)
			if err != nil {
				jlxNotice("Install failed: "+err.Error(), true)
				return
			}
			jlxRefreshApps()
			jlxNotice(got.Name+" installed. It is on the desktop and in Start.", false)
			PlaySuccessSound()
		})
	}
	jlxScrollMark(r, L, list, first, last-first, len(jlx.store))
}

// ── Camera ───────────────────────────────────────────────────────────────

func jlxOpenCamera(config *Config) {
	jlxWinOpenSingle(jlxWinCamera, "camera", "Camera", "camera", 600, 400, 380, 240)
}

func jlxCameraDevices() []string {
	matches, _ := filepath.Glob("/dev/video*")
	sort.Strings(matches)
	return matches
}

func jlxDrawCamera(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	devices := jlxCameraDevices()
	preview := sdl.Rect{X: body.X + 12, Y: body.Y + 12, W: body.W - 24, H: body.H - 66}
	jlxPanel(r, preview, 12, sdl.Color{R: 0, G: 0, B: 0, A: 255}, L.border)
	cx := preview.X + preview.W/2
	cy := preview.Y + preview.H/2
	pale := sdl.Color{R: 200, G: 222, B: 210, A: 255}
	iconDraw(r, "camera", sdl.Rect{X: cx - 28, Y: cy - 66, W: 56, H: 56}, pale)
	if len(devices) == 0 {
		jlxCenterText(r, config, "body", "No camera found", pale, cx, cy+2)
		jlxCenterText(r, config, "caption", "Connect a USB camera or pair a Bluetooth one, then Rescan.", pale, cx, cy+30)
	} else {
		jlxCenterText(r, config, "body", fmt.Sprintf("%d camera device(s) found", len(devices)), pale, cx, cy+2)
		jlxCenterText(r, config, "caption", jlxTruncate(config, "caption", strings.Join(devices, "  ·  "), preview.W-32), pale, cx, cy+30)
	}
	jlxWinButton(r, config, L, jlxWinID(w, "rescan"), sdl.Rect{X: body.X + 12, Y: body.Y + body.H - 42, W: 96, H: 30}, "Rescan", true, func(*Config) {
		jlxNotice(fmt.Sprintf("%d camera device(s) found", len(jlxCameraDevices())), false)
	})
	jlxText(r, config, "caption", jlxTruncate(config, "caption", "Live preview is not connected yet; the device list is live.", body.W-136), L.muted, body.X+120, body.Y+body.H-42+(30-jlxLineH(config, "caption"))/2)
}

// ── Calculator ───────────────────────────────────────────────────────────

type jlxCalc struct {
	display string
	acc     float64
	op      string
	// fresh: the next digit starts a new number instead of adding to the
	// one on the display.
	fresh bool
}

func jlxOpenCalc(config *Config) {
	if w := jlxWinOpen(jlxWinCalc, "calc", "Calculator", "calculator", 300, 420, 240, 320); w != nil {
		w.calc = &jlxCalc{display: "0", fresh: true}
	}
}

var jlxCalcKeys = [5][4]string{
	{"C", "Del", "%", "/"},
	{"7", "8", "9", "x"},
	{"4", "5", "6", "-"},
	{"1", "2", "3", "+"},
	{"+/-", "0", ".", "="},
}

func jlxCalcFormat(v float64) string {
	return strconv.FormatFloat(v, 'g', 12, 64)
}

func jlxCalcFail(c *jlxCalc) {
	*c = jlxCalc{display: "Error", fresh: true}
}

// jlxCalcApply folds the number on the display into the running total with
// the operator that was waiting for it.
func jlxCalcApply(c *jlxCalc) {
	v, err := strconv.ParseFloat(c.display, 64)
	if err != nil {
		jlxCalcFail(c)
		return
	}
	switch {
	case c.op == "":
		c.acc = v
	case c.fresh:
		// An operator straight after an operator only replaces it.
		return
	case c.op == "+":
		c.acc += v
	case c.op == "-":
		c.acc -= v
	case c.op == "x":
		c.acc *= v
	case c.op == "/":
		if v == 0 {
			jlxCalcFail(c)
			return
		}
		c.acc /= v
	}
	c.display = jlxCalcFormat(c.acc)
}

func jlxCalcPress(c *jlxCalc, key string) {
	if c == nil {
		return
	}
	failed := c.display == "Error"
	switch {
	case key == "C":
		*c = jlxCalc{display: "0", fresh: true}
	case key == "Del":
		if c.fresh || failed || len(c.display) <= 1 {
			c.display = "0"
		} else {
			c.display = c.display[:len(c.display)-1]
			if c.display == "-" {
				c.display = "0"
			}
		}
	case len(key) == 1 && key[0] >= '0' && key[0] <= '9':
		if c.fresh || c.display == "0" {
			c.display = key
		} else if len(c.display) < 16 {
			c.display += key
		}
		c.fresh = false
	case key == ".":
		if c.fresh {
			c.display = "0."
			c.fresh = false
		} else if !strings.Contains(c.display, ".") {
			c.display += "."
		}
	case failed:
		// Only a digit or C gets out of an error.
	case key == "+/-":
		// Changing the number on the display makes it the number to use,
		// also when it is a result or the left side shown after an operator.
		if strings.HasPrefix(c.display, "-") {
			c.display = c.display[1:]
			c.fresh = false
		} else if c.display != "0" {
			c.display = "-" + c.display
			c.fresh = false
		}
	case key == "%":
		if v, err := strconv.ParseFloat(c.display, 64); err == nil {
			c.display = jlxCalcFormat(v / 100)
			c.fresh = false
		}
	case key == "+" || key == "-" || key == "x" || key == "/":
		jlxCalcApply(c)
		if c.display != "Error" {
			c.op = key
			c.fresh = true
		}
	case key == "=":
		jlxCalcApply(c)
		if c.display != "Error" {
			c.op = ""
			c.fresh = true
		}
	}
	frameMarkDirty()
}

func jlxCalcText(w *jlxWindow, text string) {
	for _, r := range text {
		switch {
		case r >= '0' && r <= '9', r == '.', r == '+', r == '-', r == '/', r == '%', r == '=', r == 'x':
			jlxCalcPress(w.calc, string(r))
		case r == '*':
			jlxCalcPress(w.calc, "x")
		case r == ',':
			jlxCalcPress(w.calc, ".")
		case r == 'c' || r == 'C':
			jlxCalcPress(w.calc, "C")
		}
	}
}

func jlxCalcKey(w *jlxWindow, e *sdl.KeyboardEvent) bool {
	switch e.Keysym.Sym {
	case sdl.K_BACKSPACE:
		jlxCalcPress(w.calc, "Del")
		return true
	case sdl.K_DELETE:
		jlxCalcPress(w.calc, "C")
		return true
	case sdl.K_RETURN, sdl.K_KP_ENTER:
		// Enter is "=" for someone typing a sum. Only after walking to a key
		// with the arrows does it press that key.
		if jlx.navFocus {
			return false
		}
		jlxCalcPress(w.calc, "=")
		return true
	}
	return false
}

func jlxDrawCalc(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	c := w.calc
	screen := sdl.Rect{X: body.X + 12, Y: body.Y + 12, W: body.W - 24, H: 64}
	jlxPanel(r, screen, 10, L.surface2, L.border)
	if c.op != "" {
		jlxText(r, config, "caption", jlxCalcFormat(c.acc)+" "+c.op, L.muted, screen.X+12, screen.Y+6)
	}
	shown := jlxTruncate(config, "title", c.display, screen.W-24)
	jlxRightText(r, config, "title", shown, L.ink, screen.X+screen.W-12, screen.Y+screen.H-jlxLineH(config, "title")-6)

	const gap = 6
	gridY := screen.Y + screen.H + 10
	keyW := (body.W - 24 - 3*gap) / 4
	keyH := (body.Y + body.H - 12 - gridY - 4*gap) / 5
	if keyW < 20 || keyH < 20 {
		return
	}
	for row := 0; row < 5; row++ {
		for col := 0; col < 4; col++ {
			key := jlxCalcKeys[row][col]
			rect := sdl.Rect{X: body.X + 12 + int32(col)*(keyW+gap), Y: gridY + int32(row)*(keyH+gap), W: keyW, H: keyH}
			id := jlxWinID(w, fmt.Sprintf("k:%d:%d", row, col))
			fill, ink, border := L.raised, L.ink, L.border
			switch {
			case key == "=":
				fill, ink, border = L.accent, jlxDarkInk, L.accent
			case col == 3 || row == 0:
				fill = L.surface2
			}
			if jlx.focusID == id {
				border = L.accent
				if key == "=" {
					border = L.ink
				}
			}
			jlxPanel(r, rect, 9, fill, border)
			jlxCenterText(r, config, "heading", key, ink, rect.X+rect.W/2, rect.Y+(rect.H-jlxLineH(config, "heading"))/2)
			jlxAddHit(id, rect, true, func(*Config) { jlxCalcPress(c, key) })
		}
	}
}

// ── Tasks ────────────────────────────────────────────────────────────────

// jlxTaskRow is one thing Tasks can act on: an open window, a command
// running in a terminal, or a program started from the desktop.
type jlxTaskRow struct {
	label  string
	detail string
	icon   string
	button string
	open   func(*Config)
	act    func(*Config)
}

func jlxOpenTasks(config *Config) {
	jlxWinOpenSingle(jlxWinTasks, "tasks", "Tasks", "cpu", 620, 440, 420, 240)
}

func jlxElapsed(since time.Time) string {
	d := time.Since(since).Round(time.Second)
	if d < 0 {
		d = 0
	}
	return d.String()
}

func jlxTaskRows() []jlxTaskRow {
	var rows []jlxTaskRow
	for i := len(jlx.wins) - 1; i >= 0; i-- {
		w := jlx.wins[i]
		detail := "Window"
		if w.minimized {
			detail = "Window, minimized"
		}
		rows = append(rows, jlxTaskRow{label: w.title, detail: detail, icon: w.icon, button: "Close",
			open: func(*Config) { jlxWinActivate(w.id) },
			act:  func(c *Config) { jlxWinClose(w, c) },
		})
		if w.kind == jlxWinTerm && w.term != nil {
			if job := w.term.job; job != nil && !job.done.Load() {
				rows = append(rows, jlxTaskRow{label: job.label, detail: "Command in " + w.title + " · " + jlxElapsed(job.started), icon: "play", button: "Stop",
					open: func(*Config) { jlxWinActivate(w.id) },
					act:  func(*Config) { jlxTermStop(w.term) },
				})
			}
		}
	}
	for _, proc := range jlx.procs {
		p := proc
		if p.done.Load() {
			continue
		}
		rows = append(rows, jlxTaskRow{label: p.name, detail: "Program on its own · " + jlxElapsed(p.started), icon: "play", button: "End",
			act: func(*Config) { jlxProcStop(p) },
		})
	}
	return rows
}

// jlxSysLine caches the memory and uptime text: both ask the system, which
// is not worth doing every frame.
var jlxSysLine struct {
	at   time.Time
	text string
}

func jlxSystemLine() string {
	if time.Since(jlxSysLine.at) < 2*time.Second && jlxSysLine.text != "" {
		return jlxSysLine.text
	}
	parts := []string{}
	if mem := termMemoryText(); mem != "" {
		parts = append(parts, "Memory "+mem)
	}
	if up := termUptimeText(); up != "" {
		parts = append(parts, up)
	}
	if len(parts) == 0 {
		parts = append(parts, "JukaLinux "+jlxVersion)
	}
	jlxSysLine.at = time.Now()
	jlxSysLine.text = strings.Join(parts, "  ·  ")
	return jlxSysLine.text
}

func jlxDrawTasks(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	rows := jlxTaskRows()
	head := fmt.Sprintf("%d open  ·  %s", len(rows), jlxSystemLine())
	jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", head, body.W-24), L.muted, body.X+14, body.Y+10)

	const rowH = 52
	list := sdl.Rect{X: body.X + 12, Y: body.Y + 36, W: body.W - 24, H: body.H - 46}
	first, last := jlxListWindow(w, len(rows), int(list.H/rowH))
	for i := first; i < last; i++ {
		row := rows[i]
		rect := sdl.Rect{X: list.X, Y: list.Y + int32(i-first)*rowH, W: list.W - 8, H: rowH - 6}
		jlxPanel(r, rect, 10, L.raised, L.border)
		if row.open != nil {
			jlxAddHit(jlxWinID(w, "open:"+strconv.Itoa(i)), rect, false, row.open)
		}
		iconDraw(r, row.icon, sdl.Rect{X: rect.X + 12, Y: rect.Y + (rect.H-24)/2, W: 24, H: 24}, L.ink)
		jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", row.label, rect.W-160), L.ink, rect.X+48, rect.Y+5)
		jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", row.detail, rect.W-160), L.muted, rect.X+48, rect.Y+27)
		btn := sdl.Rect{X: rect.X + rect.W - 92, Y: rect.Y + (rect.H-30)/2, W: 80, H: 30}
		jlxWinButton(r, config, L, jlxWinID(w, "row:"+strconv.Itoa(i)), btn, row.button, false, row.act)
	}
	jlxScrollMark(r, L, list, first, last-first, len(rows))
}
