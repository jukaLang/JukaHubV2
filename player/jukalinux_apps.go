package main

// jukalinux_apps.go — the small JukaLinux apps: Settings, Store, Camera,
// Calculator and Tasks. Each is a function that draws into its window's body
// and adds its controls to the hit map under the window's prefix; a list's
// rows are named "row:<n>" so the window manager can scroll them with the
// D-pad (jlxListStep). Every size comes from jukalinux_metrics.go.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxDarkInk is the text colour on an accent-filled control, in both themes:
// the navy of the logo's tile, so a cyan button carries the brand's dark side.
var jlxDarkInk = sdl.Color{R: 6, G: 16, B: 31, A: 255}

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
	jlxPanel(r, rect, jlxS(8), fill, border)
	label = jlxTruncate(config, "label", label, rect.W-jlxM().pad)
	jlxCenterText(r, config, "label", label, ink, rect.X+rect.W/2, jlxMidY(rect.Y, rect.H, "label"))
	jlxAddHit(id, rect, true, act)
}

// jlxWinButtonW is the width a window button needs for its label.
func jlxWinButtonW(config *Config, label string) int32 {
	w := jlxTextWidth(config, "label", label) + 3*jlxM().pad
	if min := jlxS(56); w < min {
		w = min
	}
	return w
}

// jlxScrollMark draws a thin scroll thumb at a list's right edge when the
// list has more rows than it shows.
func jlxScrollMark(r *sdl.Renderer, L jlxPalette, area sdl.Rect, first, shown, count int) {
	if count <= shown || shown <= 0 || area.H < 24 {
		return
	}
	h := area.H * int32(shown) / int32(count)
	if min := jlxS(18); h < min {
		h = min
	}
	y := area.Y + (area.H-h)*int32(first)/int32(count-shown)
	jlxSetColor(r, L.border)
	_ = r.FillRect(&sdl.Rect{X: area.X + area.W - jlxS(5), Y: y, W: jlxS(3), H: h})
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

// jlxMaximizeWord says how new windows open, for the Settings row.
func jlxMaximizeWord() string {
	switch jlx.state.Maximize {
	case "half":
		return "Half screen"
	case "on":
		return "Maximized"
	case "off":
		return "Floating"
	}
	if jlxM().compact {
		return "Auto (half screen)"
	}
	return "Auto (floating)"
}

func jlxSettingsRows(config *Config) []jlxSettingsRow {
	rows := []jlxSettingsRow{}
	if !jlxFixedSkin() {
		rows = append(rows,
			jlxSettingsRow{label: "Theme", value: jlxThemeLabel(jlxThemeName()), act: func(c *Config) { jlxOpenThemes(c) }},
			jlxSettingsRow{label: "Accent", value: jlxAccentLabel(jlxAccentName()), act: func(c *Config) { jlxOpenThemesAccent(c) }},
		)
	}
	rows = append(rows,
		jlxSettingsRow{label: "New windows", value: jlxMaximizeWord(), act: func(*Config) {
			switch jlx.state.Maximize {
			case "":
				jlx.state.Maximize = "half"
			case "half":
				jlx.state.Maximize = "on"
			case "on":
				jlx.state.Maximize = "off"
			default:
				jlx.state.Maximize = ""
			}
			jlxSaveState()
			PlayToggleSound()
		}},
		jlxSettingsRow{label: "Shelf edge", value: strings.Title(jlx.state.Taskbar), act: func(*Config) {
			jlx.state.Taskbar = jlxNextTaskbar(jlx.state.Taskbar)
			jlxSaveState()
			PlayToggleSound()
		}},
		jlxSettingsRow{label: "Hide the shelf", value: jlxBoolWord(jlx.state.Collapsed), act: func(*Config) {
			jlx.state.Collapsed = !jlx.state.Collapsed
			jlxSaveState()
			PlayToggleSound()
		}},
		jlxSettingsRow{label: "Start " + jlxName() + " at boot", value: jlxBoolWord(jlx.state.Boot), act: func(*Config) {
			jlx.state.Boot = !jlx.state.Boot
			jlxSaveState()
			PlayToggleSound()
		}},
		jlxSettingsRow{label: "Pinned apps", value: fmt.Sprintf("%d on the shelf", len(jlxPins())), act: func(*Config) {
			// The button that opens an icon's menu, in the words of what is
			// in hand: X on a pad, a right click with a mouse.
			jlxNotice(hintSentence("%s on an app's icon pins or unpins it.", "X / Right-click", "Menu"), false)
		}},
	)
	if u := jlxCurrentUser(config); u != nil {
		rows = append(rows,
			jlxSettingsRow{label: "Account", value: u.Email, act: func(*Config) {
				jlxNotice("The account password is separate from the sign-in secret.", false)
			}},
			jlxSettingsRow{label: "Sign-in method", value: jlxLoginKindLabel(u.LoginKind), act: func(*Config) {
				jlxNotice("Add another user to choose a different method in this build.", false)
			}},
			jlxSettingsRow{label: "Reset sign-in", value: "Clear the secret", act: func(c *Config) {
				jlxResetLogin(c)
			}},
		)
	}
	return append(rows,
		jlxSettingsRow{label: "Add another user", value: "Open setup", act: func(c *Config) { jlxSetupStart(c, true) }},
		jlxSettingsRow{label: "Cursor pack", value: "Blossom", act: func(c *Config) {
			jlxSetBlossomCursor(c)
			jlxNotice("Blossom is the "+jlxName()+" cursor.", false)
		}},
		jlxSettingsRow{label: "Privacy curtain", value: jlxBoolWord(jlx.state.PrivacyCurtain), act: func(*Config) {
			jlx.state.PrivacyCurtain = !jlx.state.PrivacyCurtain
			jlxSaveState()
			PlayToggleSound()
			if jlx.state.PrivacyCurtain {
				jlxNotice("Privacy curtain on while streaming.", false)
			} else {
				jlxNotice("Privacy curtain off.", false)
			}
		}},
		jlxSettingsRow{label: "Streaming status", value: jlxBoolWord(castIsEnabled()), act: func(*Config) {
			if castIsEnabled() {
				jlxNotice("Streaming is on.", false)
			} else {
				jlxNotice("Streaming is off.", false)
			}
		}},
		jlxSettingsRow{label: "Startup sound", value: jlxStartupSoundValue(), act: func(c *Config) {
			if path := jlxCustomBootSoundPath(jlxDefaultPaths()); path != "" {
				jlxPlayCustomBootSound()
				jlxNotice("Playing "+filepath.Base(path)+".", false)
			} else {
				jlxNotice("Put your own sound in data/jukalinux/sounds (untitled*.wav or .ogg).", false)
			}
		}},
		jlxSettingsRow{label: "Lock", value: "Sign-in screen", act: func(c *Config) { jlxLock(c) }},
		jlxSettingsRow{label: "Mode", value: jlxName(), act: func(c *Config) {
			target := jlxModeJukaLinux
			if jlxMode() == jlxModeJukaLinux {
				target = jlxModeEvergreen
			}
			jlxSwitchMode(c, target)
		}},
		jlxSettingsRow{label: "Switch to JukaHub", value: "Hide the desktop", act: func(c *Config) { jlxSwitchToJukaHub(c) }},
		jlxSettingsRow{label: "About", value: jlxName() + " " + jlxVersion, act: func(*Config) {
			// The last minute the desktop was left alone, when one has been
			// measured (jukalinux_session.go): what it costs to leave it on.
			if last := jlx.idle.last; last != "" {
				jlxNotice(uiT("Left alone")+": "+last, false)
				return
			}
			jlxNotice(jlxName()+" "+jlxVersion+", the desktop of JukaHub. Its files are in data/jukalinux.", false)
		}},
	)
}

func jlxDrawSettings(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	m := jlxM()
	rows := jlxSettingsRows(config)
	jlxSettingsCount = len(rows)
	list := sdl.Rect{X: body.X + m.pad, Y: body.Y + m.pad, W: body.W - 2*m.pad, H: body.H - 2*m.pad}
	// On a narrow window each row has two lines, the setting and its value
	// under it: at half of a Brick's panel there is no room to put them beside
	// each other without cutting both to a few words.
	narrow := list.W < jlxS(430)
	rowH, rowContentH := m.rowH, m.rowH
	if narrow {
		rowH, rowContentH = m.row2H, m.row2H
	}
	rowH += jlxS(4)
	first, last := jlxListWindow(w, len(rows), int(list.H/rowH))
	for i := first; i < last; i++ {
		rect := sdl.Rect{X: list.X, Y: list.Y + int32(i-first)*rowH, W: list.W - m.pad, H: rowContentH}
		id := jlxWinID(w, "row:"+strconv.Itoa(i))
		border := sdl.Color{}
		if jlx.focusID == id {
			border = L.accent
		}
		jlxPanel(r, rect, jlxS(8), L.raised, border)
		if narrow {
			label := jlxTruncate(config, "body", rows[i].label, rect.W-3*m.pad)
			value := jlxTruncate(config, "label", rows[i].value, rect.W-3*m.pad)
			top := rect.Y + (rect.H-m.lineH[jlxRoleBody]-m.lineH[jlxRoleLabel])/2
			jlxTextRaw(r, config, "body", label, L.ink, rect.X+m.pad+m.gap, top)
			jlxTextRaw(r, config, "label", value, L.muted, rect.X+m.pad+m.gap, top+m.lineH[jlxRoleBody])
		} else {
			// The label keeps what it needs, up to three fifths of the row;
			// the value has the rest.
			labelRoom := rect.W * 3 / 5
			label := jlxTruncate(config, "body", rows[i].label, labelRoom)
			labelW := jlxTextWidth(config, "body", label)
			jlxText(r, config, "body", label, L.ink, rect.X+m.pad+m.gap, jlxMidY(rect.Y, rect.H, "body"))
			value := jlxTruncate(config, "label", rows[i].value, rect.W-labelW-4*m.pad)
			jlxRightText(r, config, "label", value, L.muted, rect.X+rect.W-m.pad-m.gap, jlxMidY(rect.Y, rect.H, "label"))
		}
		jlxAddHit(id, rect, true, rows[i].act)
	}
	jlxScrollMark(r, L, list, first, last-first, len(rows))
}

// ── Store ────────────────────────────────────────────────────────────────

func jlxOpenStore(config *Config) {
	jlxRefreshApps(config)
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
	m := jlxM()
	// Toolbar: Rescan, then where the apps come from.
	scanW := jlxWinButtonW(config, "Rescan")
	jlxWinButton(r, config, L, jlxWinID(w, "rescan"), sdl.Rect{X: body.X + m.pad, Y: body.Y + m.pad, W: scanW, H: m.btnH}, "Rescan", false, func(*Config) {
		jlxRefreshApps(config)
		jlxNotice(pluralizeCount(len(jlx.store), "app file", "app files")+" in the store folder", false)
	})
	note := fmt.Sprintf("Local apps from data/jukalinux/store  ·  %d installed", len(jlx.installed))
	noteX, noteY := body.X+m.pad+scanW+m.pad, jlxMidY(body.Y+m.pad, m.btnH, "caption")
	room := body.X + body.W - m.pad - noteX
	stacked := room < jlxTextWidth(config, "caption", note)
	if stacked {
		// The note takes a row of its own under the button rather than being
		// cut: beside the button a large text size has no room for it.
		noteX, noteY = body.X+m.pad, body.Y+2*m.pad+m.btnH
		room = body.W - 2*m.pad
	}
	jlxText(r, config, "caption", jlxTruncate(config, "caption", note, room), L.muted, noteX, noteY)

	top := body.Y + 2*m.pad + m.btnH
	if stacked {
		top = noteY + m.lineH[jlxRoleCaption] + m.gap
	}
	list := sdl.Rect{X: body.X + m.pad, Y: top, W: body.W - 2*m.pad, H: body.Y + body.H - m.pad - top}
	if len(jlx.store) == 0 {
		w.rows = 0
		big := jlxS(40)
		iconDraw(r, "store", sdl.Rect{X: list.X + m.pad, Y: list.Y + m.pad, W: big, H: big}, L.muted)
		tx := list.X + 2*m.pad + big
		jlxText(r, config, "body", jlxTruncate(config, "body", "No app files in the store yet", list.X+list.W-tx), L.ink, tx, list.Y+m.pad)
		jlxWrappedText(r, config, "label", "Put a .jlx file in data/jukalinux/store and press Rescan. README.txt in that folder has the format.", L.muted, tx, list.Y+m.pad+m.lineH[jlxRoleBody]+m.gap, list.X+list.W-tx, 4)
		return
	}
	rowH := m.row2H + m.gap
	first, last := jlxListWindow(w, len(jlx.store), int(list.H/rowH))
	icon := jlxS(32)
	for i := first; i < last; i++ {
		app := jlx.store[i]
		rect := sdl.Rect{X: list.X, Y: list.Y + int32(i-first)*rowH, W: list.W - m.pad, H: m.row2H}
		jlxPanel(r, rect, m.radius, L.raised, L.border)
		iconDraw(r, jlxAppIcon(app), sdl.Rect{X: rect.X + m.pad, Y: rect.Y + (rect.H-icon)/2, W: icon, H: icon}, L.ink)
		installed := jlxInstalledByName(app.Name)
		label := "Install"
		if installed.Path != "" {
			label = "Open"
		}
		btnW := jlxWinButtonW(config, label)
		if wide := jlxWinButtonW(config, "Install"); btnW < wide {
			btnW = wide
		}
		tx := rect.X + 2*m.pad + icon
		room := rect.X + rect.W - 2*m.pad - btnW - tx
		ty := rect.Y + (rect.H-m.lineH[jlxRoleBody]-m.lineH[jlxRoleCaption])/2
		jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", app.Name, room), L.ink, tx, ty)
		sub := app.Description
		if sub == "" {
			sub = jlxName() + " app"
		}
		if app.Version != "" {
			sub = "v" + app.Version + " · " + sub
		}
		jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", sub, room), L.muted, tx, ty+m.lineH[jlxRoleBody])

		btn := sdl.Rect{X: rect.X + rect.W - m.pad - btnW, Y: rect.Y + (rect.H-m.btnH)/2, W: btnW, H: m.btnH}
		jlxWinButton(r, config, L, jlxWinID(w, "row:"+strconv.Itoa(i)), btn, label, installed.Path == "", func(c *Config) {
			if installed.Path != "" {
				jlxOpenApp(c, installed)
				return
			}
			got, err := jlxInstallApp(jlx.paths, app.Path)
			if err != nil {
				jlxNotice("Install failed: "+err.Error(), true)
				return
			}
			jlxRefreshApps(c)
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
	m := jlxM()
	devices := jlxCameraDevices()
	scanW := jlxWinButtonW(config, "Rescan")
	const footNote = "Live preview is not connected yet; the device list is live."
	noteX := body.X + 2*m.pad + scanW
	stackNote := body.X+body.W-m.pad-noteX < jlxTextWidth(config, "caption", footNote)
	footH := m.btnH + 2*m.pad
	if stackNote {
		footH += 2*m.lineH[jlxRoleCaption] + jlxS(4) + m.gap
	}
	preview := sdl.Rect{X: body.X + m.pad, Y: body.Y + m.pad, W: body.W - 2*m.pad, H: body.H - footH - m.pad}
	jlxPanel(r, preview, jlxS(12), sdl.Color{R: 0, G: 0, B: 0, A: 255}, L.border)
	cx := preview.X + preview.W/2
	pale := L.muted
	big := jlxS(56)
	lhBody, lhCap := m.lineH[jlxRoleBody], m.lineH[jlxRoleCaption]
	top := preview.Y + (preview.H-big-m.gap-lhBody-lhCap)/2
	if top < preview.Y+m.gap {
		top = preview.Y + m.gap
	}
	iconDraw(r, "camera", sdl.Rect{X: cx - big/2, Y: top, W: big, H: big}, pale)
	room := preview.W - 4*m.pad
	if len(devices) == 0 {
		jlxCenterText(r, config, "body", jlxTruncate(config, "body", "No camera found", room), pale, cx, top+big+m.gap)
		jlxCenterText(r, config, "caption", jlxTruncate(config, "caption", "Connect a USB camera or pair a Bluetooth one, then Rescan.", room), pale, cx, top+big+m.gap+lhBody)
	} else {
		jlxCenterText(r, config, "body", jlxTruncate(config, "body", pluralizeCount(len(devices), "camera device", "camera devices")+" found", room), pale, cx, top+big+m.gap)
		list := jlxTruncateRaw(config, "caption", strings.Join(devices, "  ·  "), room)
		jlxTextRaw(r, config, "caption", list, pale, cx-jlxTextWidthRaw(config, "caption", list)/2, top+big+m.gap+lhBody)
	}
	by := body.Y + body.H - m.pad - m.btnH
	jlxWinButton(r, config, L, jlxWinID(w, "rescan"), sdl.Rect{X: body.X + m.pad, Y: by, W: scanW, H: m.btnH}, "Rescan", true, func(*Config) {
		jlxNotice(pluralizeCount(len(jlxCameraDevices()), "camera device", "camera devices")+" found", false)
	})
	if stackNote {
		// Above the button, on the two lines it has room for.
		jlxWrappedText(r, config, "caption", footNote, L.muted, body.X+m.pad, by-m.gap-2*m.lineH[jlxRoleCaption]-jlxS(4), body.W-2*m.pad, 2)
	} else {
		jlxText(r, config, "caption", jlxTruncate(config, "caption", footNote, body.X+body.W-m.pad-noteX), L.muted, noteX, jlxMidY(by, m.btnH, "caption"))
	}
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
	m := jlxM()
	c := w.calc
	// A calculator in a maximized window keeps a calculator's shape: its
	// keys do not stretch across a whole panel.
	if max := jlxS(460); body.W > max {
		body.X += (body.W - max) / 2
		body.W = max
	}
	lhTitle, lhCap := m.lineH[jlxRoleTitle], m.lineH[jlxRoleCaption]
	screen := sdl.Rect{X: body.X + m.pad, Y: body.Y + m.pad, W: body.W - 2*m.pad, H: lhCap + lhTitle + m.pad}
	jlxPanel(r, screen, m.radius, L.surface2, L.border)
	if c.op != "" {
		jlxTextRaw(r, config, "caption", jlxCalcFormat(c.acc)+" "+c.op, L.muted, screen.X+m.pad, screen.Y+m.gap/2)
	}
	shown := jlxTruncateRaw(config, "title", c.display, screen.W-2*m.pad)
	jlxTextRaw(r, config, "title", shown, L.ink, screen.X+screen.W-m.pad-jlxTextWidthRaw(config, "title", shown), screen.Y+screen.H-lhTitle-m.gap/2)

	gap := m.gap
	gridY := screen.Y + screen.H + m.pad
	keyW := (body.W - 2*m.pad - 3*gap) / 4
	keyH := (body.Y + body.H - m.pad - gridY - 4*gap) / 5
	if keyW < 20 || keyH < 20 {
		return
	}
	// The largest role a key's label fits in.
	font := "heading"
	if m.lineH[jlxRoleHeading] > keyH-4 {
		font = "label"
	}
	for row := 0; row < 5; row++ {
		for col := 0; col < 4; col++ {
			key := jlxCalcKeys[row][col]
			rect := sdl.Rect{X: body.X + m.pad + int32(col)*(keyW+gap), Y: gridY + int32(row)*(keyH+gap), W: keyW, H: keyH}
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
			jlxPanel(r, rect, jlxS(9), fill, border)
			kw := jlxTextWidthRaw(config, font, key)
			jlxTextRaw(r, config, font, key, ink, rect.X+(rect.W-kw)/2, jlxMidY(rect.Y, rect.H, font))
			jlxAddHit(id, rect, true, func(*Config) { jlxCalcPress(c, key) })
		}
	}
}

// ── Tasks ────────────────────────────────────────────────────────────────

// jlxTaskRow is one thing Tasks can act on: an open window, a command
// running in a terminal, or a program started from the desktop. label is
// content (a title, a command); detail is the interface's own words.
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

// jlxSystemProcesses lists every running process on the device (Linux: /proc),
// so the Tasks window shows all of them, not only the ones JukaLinux started.
func jlxSystemProcesses() []jlxTaskRow {
	var rows []jlxTaskRow
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return rows
	}
	self := os.Getpid()
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		// Read the process name.
		data, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue
		}
		// stat format: pid (comm) state ...  comm may contain spaces/parens.
		stat := string(data)
		open := strings.Index(stat, "(")
		close := strings.LastIndex(stat, ")")
		if open < 0 || close < open {
			continue
		}
		name := stat[open+1 : close]
		if name == "" {
			continue
		}
		// Skip kernel threads (names in brackets) to keep the list useful.
		if strings.HasPrefix(name, "[") && strings.HasSuffix(name, "]") {
			continue
		}
		label := name
		if pid == self {
			label = name + " (JukaLinux)"
		}
		pidStr := strconv.Itoa(pid)
		rows = append(rows, jlxTaskRow{
			label:  label,
			detail: "PID " + pidStr,
			icon:   "cpu",
			button: "End",
			act: func(*Config) {
				if p, err := os.FindProcess(pid); err == nil {
					_ = p.Kill()
				}
			},
		})
	}
	// Sort by PID for a stable order.
	sort.Slice(rows, func(i, j int) bool {
		// detail is "PID n"; compare by parsed pid is cleaner, but sort by label then detail.
		return rows[i].detail < rows[j].detail
	})
	return rows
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
				rows = append(rows, jlxTaskRow{label: job.label, detail: uiT("Command") + " · " + jlxElapsed(job.started), icon: "play", button: "Stop",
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
		rows = append(rows, jlxTaskRow{label: p.name, detail: uiT("Program on its own") + " · " + jlxElapsed(p.started), icon: "play", button: "End",
			act: func(*Config) { jlxProcStop(p) },
		})
	}
	// Include every running process on the device, not only the ones this
	// desktop started.
	rows = append(rows, jlxSystemProcesses()...)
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
		parts = append(parts, uiT("Memory")+" "+mem)
	}
	if up := termUptimeText(); up != "" {
		parts = append(parts, up)
	}
	if len(parts) == 0 {
		parts = append(parts, jlxName()+" "+jlxVersion)
	}
	jlxSysLine.at = time.Now()
	jlxSysLine.text = strings.Join(parts, "  ·  ")
	return jlxSysLine.text
}

func jlxDrawTasks(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	m := jlxM()
	rows := jlxTaskRows()
	open := fmt.Sprintf(uiT("%d open"), len(rows))
	sys := jlxSystemLine()
	head := open + "  ·  " + sys
	lhCap := m.lineH[jlxRoleCaption]
	headLines := int32(1)
	if jlxTextWidthRaw(config, "caption", head) > body.W-2*m.pad {
		// The count and what the system is doing take a line each when they
		// do not share one: the count must not be the part that is cut.
		headLines = 2
		jlxTextRaw(r, config, "caption", open, L.muted, body.X+m.pad+m.gap, body.Y+m.pad)
		jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", sys, body.W-2*m.pad), L.muted, body.X+m.pad+m.gap, body.Y+m.pad+lhCap)
	} else {
		jlxTextRaw(r, config, "caption", head, L.muted, body.X+m.pad+m.gap, body.Y+m.pad)
	}

	rowH := m.row2H + m.gap
	top := body.Y + 2*m.pad + headLines*lhCap
	list := sdl.Rect{X: body.X + m.pad, Y: top, W: body.W - 2*m.pad, H: body.Y + body.H - m.pad - top}
	first, last := jlxListWindow(w, len(rows), int(list.H/rowH))
	icon := jlxS(24)
	lhBody := m.lineH[jlxRoleBody]
	for i := first; i < last; i++ {
		row := rows[i]
		rect := sdl.Rect{X: list.X, Y: list.Y + int32(i-first)*rowH, W: list.W - m.pad, H: m.row2H}
		jlxPanel(r, rect, m.radius, L.raised, L.border)
		if row.open != nil {
			jlxAddHit(jlxWinID(w, "open:"+strconv.Itoa(i)), rect, false, row.open)
		}
		iconDraw(r, row.icon, sdl.Rect{X: rect.X + m.pad, Y: rect.Y + (rect.H-icon)/2, W: icon, H: icon}, L.ink)
		btnW := jlxWinButtonW(config, row.button)
		tx := rect.X + 2*m.pad + icon
		room := rect.X + rect.W - 2*m.pad - btnW - tx
		ty := rect.Y + (rect.H-lhBody-lhCap)/2
		jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", row.label, room), L.ink, tx, ty)
		jlxText(r, config, "caption", jlxTruncate(config, "caption", row.detail, room), L.muted, tx, ty+lhBody)
		btn := sdl.Rect{X: rect.X + rect.W - m.pad - btnW, Y: rect.Y + (rect.H-m.btnH)/2, W: btnW, H: m.btnH}
		jlxWinButton(r, config, L, jlxWinID(w, "row:"+strconv.Itoa(i)), btn, row.button, false, row.act)
	}
	jlxScrollMark(r, L, list, first, last-first, len(rows))
}
