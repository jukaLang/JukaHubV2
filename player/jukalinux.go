package main

// jukalinux.go — the JukaLinux desktop.
//
// JukaLinux is JukaHub's desktop front end. It is a full-screen overlay above
// JukaHub rather than a scene:
// setup, the sign-in screen, the desktop, the shelf and every window must own
// the pad and the pointer while they are up. It is opened from Start → Tools →
// JukaLinux, and after the first setup it can open at boot.
//
// This file holds the shell's state, its text and hit helpers, the Start
// menu and the frame. The rest is split by job:
//
//	jukalinux_metrics.go  every size, from the panel and the text size
//	jukalinux_wm.go       windows: the stack, moving, resizing, snapping
//	jukalinux_pad.go      what only a pad needs: the window switcher, Move and
//	                      Resize, when the pointer shows
//	jukalinux_shelf.go    the shelf (taskbar), the desktop icons, the app list
//	jukalinux_clock.go    the tray clock's month card
//	jukalinux_input.go    pad, keyboard, mouse and stick routing
//	jukalinux_apps.go     Settings, Store, Camera, Calculator, Tasks
//	jukalinux_files.go    Files and the Text Editor
//	jukalinux_term.go     Terminal, and programs running in the background
//	jukalinux_view.go     JukaHub itself in a window
//	jukalinux_setup.go    first-run setup, sign-in
//	jukalinux_keys.go     the on-screen keyboard
//	jukalinux_session.go  what is open, kept across a restart; editor drafts
//	jukalinux_store.go    users, state and app files on disk
//
// It is driven by a pad first: every control is reached with the D-pad and
// pressed with A, and nothing needs a stick. The pointer is an extra for the
// handhelds that have sticks, for a mouse and for a TV.
//
// The look is JukaHub's own: the navy backdrop, the cyan and violet of the
// logo, glass panels and a Windows-like shelf and Start menu that can sit on
// any edge, with windows moved by their title bar. Blossom is set as the
// cursor pack when setup finishes.

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

type jlxScreen int

const (
	jlxScreenSetup jlxScreen = iota
	jlxScreenLogin
	jlxScreenDesktop
)

type jlxHit struct {
	id    string
	rect  sdl.Rect
	act   func(*Config)
	focus bool
}

type jlxUI struct {
	active bool
	screen jlxScreen
	// mode is JukaLinux or Evergreen (jukalinux_modes.go). It is loaded from
	// the state on open and saved with it, so boot opens the last one used.
	mode    string
	paths   jlxPaths
	state   jlxState
	users   []jlxUser
	current int

	setup jlxSetup
	login jlxLogin
	kb    jlxKeyboard

	hits    []jlxHit
	nav     []jlxHit
	focusID string
	// navFocus: the focus was last moved by the D-pad or the arrow keys, not
	// by the pointer passing over a control. Enter in a text window only
	// presses a focused button the user walked to.
	navFocus bool
	// clip is the window body being drawn: a hit added inside it is cut to
	// it, so a control scrolled out of its window cannot be clicked.
	clip   sdl.Rect
	clipOn bool

	startOpen  bool
	startPage  int
	startPer   int
	beltCenter int
	beltOn     bool

	taskbarMenu bool
	menuX       int32
	menuY       int32

	// The tray clock's card (jukalinux_clock.go): whether it is up, and the
	// month it shows. The month is not saved: the card opens on this one.
	clockOpen  bool
	clockYear  int
	clockMonth time.Month

	// The workspace on screen (0..jlxWorkspaces-1) and the Task view that
	// shows all of them (jukalinux_workspaces.go). Windows carry their own
	// workspace, so a window stays open while another workspace is shown.
	workspace int
	taskView  bool
	// The notification center and quick settings (jukalinux_notifications.go):
	// whether the panel is up and the first notification row it shows.
	notifyPanel  bool
	notifyScroll int
	// controlCenter is the top bar's quick-settings panel
	// (jukalinux_menubar.go). clockReturn is the control the month card
	// gives the focus back to when it closes.
	controlCenter bool
	clockReturn   string

	installed []jlxApp
	store     []jlxApp
	// external is what JukaHub's own app scanner found: portable programs,
	// Start Menu shortcuts, package apps and JukaHub's applets. It is read
	// when the desktop starts or the library is refreshed, never per frame.
	external []jlxApp
	// externalMu guards external and externalGen.
	externalMu *sync.Mutex
	// externalGen is bumped on every refresh request; a stale scan with an
	// older generation must not overwrite newer state.
	externalGen uint64
	// externalPending is true while a background scan is running.
	externalPending bool

	notice      string
	noticeBad   bool
	noticeUntil time.Time

	pendingApp *jlxApp

	// The item copied or cut in Files. It survives going to another folder
	// or closing the Files window.
	fileClip jlxFileClipboard

	// The windows, bottom of the stack first; activeWin is the id of the one
	// with the focus (0: the desktop has it) and winUser whose they are.
	wins      []*jlxWindow
	nextWinID int
	activeWin int
	winUser   string
	drag      jlxDrag
	menu      jlxMenu
	titleWin  int
	titleAt   time.Time

	// What a pad drives without a pointer (jukalinux_pad.go).
	switcher jlxSwitcher
	adjust   jlxAdjust
	pointer  jlxPointerState
	hold     jlxHold

	// Programs started from the desktop that are still running.
	procs []*jlxProc

	// The JukaHub window's picture and where it is on screen.
	view jlxView

	// What is open, as it was last written to disk (jukalinux_session.go),
	// and what the desktop costs while nobody touches it. renders counts the
	// frames the desktop itself drew.
	session jlxSessionState
	idle    jlxIdleMeter
	renders uint64

	lastTick       time.Time
	triggerHeld    [2]bool
	startPageUntil time.Time
	scrollNext     time.Time
	pageNext       time.Time
	hoverX         int32
	hoverY         int32
	// lowBattery is the charge the last low-battery notice was shown at.
	lowBattery int
	// padPassed: the press of this button went to the JukaHub window, so its
	// release does too. guiDown/guiChord tell a lone Super tap from Super+key.
	padPassed [32]bool
	guiDown   bool
	guiChord  bool

	savedCursor vcursorState
}

// jlxVersion is the desktop's own version, shown in Start and Settings.
const jlxVersion = "0.5"

// jlx is the shell's main-thread state, like tb for the JukaHub Start menu.
// jlxNoticeHook, when set, observes every desktop notice. It is a test seam
// for code paths that report progress from background goroutines.
var jlxNoticeHook func(string, bool)
var jlx jlxUI

func init() {
	jlx.externalMu = &sync.Mutex{}
}

// jlxExtMu returns the mutex guarding jlx.external, creating it on demand so
// a zero-value jlxUI (as tests use) never dereferences a nil mutex.
func jlxExtMu() *sync.Mutex {
	if jlx.externalMu == nil {
		jlx.externalMu = &sync.Mutex{}
	}
	return jlx.externalMu
}

// ── Colours and text ─────────────────────────────────────────────────────

type jlxPalette struct {
	bg, bg2, surface, surface2, raised, border sdl.Color
	ink, muted, accent, accent2, good, bad     sdl.Color
}

// jlxDarkPalette is JukaHub's own glass look: the navy backdrop, cyan focus
// and the violet of the logo's lower bloom. The desktop used to be green — a
// step away from JukaHub — and now it carries the same colours as the app
// around it.
func jlxDarkPalette() jlxPalette {
	return jlxPalette{
		bg: sdl.Color{R: 7, G: 11, B: 18, A: 255}, bg2: sdl.Color{R: 11, G: 20, B: 38, A: 255},
		surface: sdl.Color{R: 18, G: 26, B: 41, A: 250}, surface2: sdl.Color{R: 27, G: 32, B: 41, A: 255},
		raised: sdl.Color{R: 36, G: 43, B: 55, A: 255}, border: sdl.Color{R: 58, G: 75, B: 107, A: 255},
		ink: sdl.Color{R: 246, G: 248, B: 252, A: 255}, muted: sdl.Color{R: 180, G: 193, B: 212, A: 255},
		accent: sdl.Color{R: 85, G: 214, B: 255, A: 255}, accent2: sdl.Color{R: 139, G: 124, B: 255, A: 255},
		good: sdl.Color{R: 87, G: 214, B: 141, A: 255}, bad: sdl.Color{R: 255, G: 122, B: 136, A: 255},
	}
}

// jlxLightPalette is the same brand in daylight: a cool paper sky, a deep
// cyan that still reads as the focus ring, and the logo's violet.
func jlxLightPalette() jlxPalette {
	return jlxPalette{
		bg: sdl.Color{R: 238, G: 243, B: 250, A: 255}, bg2: sdl.Color{R: 220, G: 231, B: 247, A: 255},
		surface: sdl.Color{R: 255, G: 255, B: 255, A: 250}, surface2: sdl.Color{R: 244, G: 247, B: 252, A: 255},
		raised: sdl.Color{R: 230, G: 237, B: 248, A: 255}, border: sdl.Color{R: 196, G: 211, B: 231, A: 255},
		ink: sdl.Color{R: 16, G: 27, B: 45, A: 255}, muted: sdl.Color{R: 91, G: 111, B: 141, A: 255},
		accent: sdl.Color{R: 14, G: 156, B: 201, A: 255}, accent2: sdl.Color{R: 109, G: 92, B: 231, A: 255},
		good: sdl.Color{R: 26, G: 143, B: 88, A: 255}, bad: sdl.Color{R: 196, G: 57, B: 47, A: 255},
	}
}

// jlxMidnightPalette is the same desktop later at night: a deeper blue-black,
// with the logo's violet in the border and a brighter cyan for the focus.
func jlxMidnightPalette() jlxPalette {
	return jlxPalette{
		bg: sdl.Color{R: 9, G: 11, B: 20, A: 255}, bg2: sdl.Color{R: 21, G: 25, B: 39, A: 255},
		surface: sdl.Color{R: 13, G: 16, B: 24, A: 250}, surface2: sdl.Color{R: 21, G: 25, B: 39, A: 255},
		raised: sdl.Color{R: 28, G: 33, B: 48, A: 255}, border: sdl.Color{R: 46, G: 58, B: 84, A: 255},
		ink: sdl.Color{R: 245, G: 247, B: 255, A: 255}, muted: sdl.Color{R: 154, G: 164, B: 184, A: 255},
		accent: sdl.Color{R: 110, G: 231, B: 255, A: 255}, accent2: sdl.Color{R: 139, G: 124, B: 255, A: 255},
		good: sdl.Color{R: 72, G: 213, B: 151, A: 255}, bad: sdl.Color{R: 255, G: 100, B: 124, A: 255},
	}
}

// jlxOLEDPalette is true black for an OLED panel: the pixels that are not
// the picture are off, and the cyan focus stays bright enough to find.
func jlxOLEDPalette() jlxPalette {
	return jlxPalette{
		bg: sdl.Color{R: 0, G: 0, B: 0, A: 255}, bg2: sdl.Color{R: 5, G: 7, B: 10, A: 255},
		surface: sdl.Color{R: 0, G: 0, B: 0, A: 250}, surface2: sdl.Color{R: 10, G: 13, B: 18, A: 255},
		raised: sdl.Color{R: 18, G: 22, B: 31, A: 255}, border: sdl.Color{R: 42, G: 49, B: 64, A: 255},
		ink: sdl.Color{R: 255, G: 255, B: 255, A: 255}, muted: sdl.Color{R: 184, G: 192, B: 206, A: 255},
		accent: sdl.Color{R: 85, G: 214, B: 255, A: 255}, accent2: sdl.Color{R: 167, G: 139, B: 255, A: 255},
		good: sdl.Color{R: 87, G: 214, B: 141, A: 255}, bad: sdl.Color{R: 255, G: 122, B: 136, A: 255},
	}
}

// jlxSunsetPalette is the warm one: plum and coral instead of the navy, for a
// desk that reads softer in a lamp-lit room. It keeps the same contrast steps.
func jlxSunsetPalette() jlxPalette {
	return jlxPalette{
		bg: sdl.Color{R: 26, G: 15, B: 20, A: 255}, bg2: sdl.Color{R: 43, G: 26, B: 36, A: 255},
		surface: sdl.Color{R: 32, G: 18, B: 25, A: 250}, surface2: sdl.Color{R: 43, G: 26, B: 36, A: 255},
		raised: sdl.Color{R: 58, G: 37, B: 49, A: 255}, border: sdl.Color{R: 90, G: 58, B: 73, A: 255},
		ink: sdl.Color{R: 255, G: 245, B: 247, A: 255}, muted: sdl.Color{R: 224, G: 184, B: 194, A: 255},
		accent: sdl.Color{R: 255, G: 158, B: 125, A: 255}, accent2: sdl.Color{R: 255, G: 198, B: 110, A: 255},
		good: sdl.Color{R: 110, G: 231, B: 168, A: 255}, bad: sdl.Color{R: 255, G: 107, B: 122, A: 255},
	}
}

// jlxHighContrastPalette is the accessibility look: pure black, pure white
// text and a yellow focus that clears WCAG AAA at handheld distance. The
// wallpaper drops its decoration (jlxDrawWallpaper) so nothing softens it.
func jlxHighContrastPalette() jlxPalette {
	return jlxPalette{
		bg: sdl.Color{R: 0, G: 0, B: 0, A: 255}, bg2: sdl.Color{R: 0, G: 0, B: 0, A: 255},
		surface: sdl.Color{R: 0, G: 0, B: 0, A: 255}, surface2: sdl.Color{R: 10, G: 10, B: 10, A: 255},
		raised: sdl.Color{R: 20, G: 20, B: 20, A: 255}, border: sdl.Color{R: 255, G: 255, B: 255, A: 255},
		ink: sdl.Color{R: 255, G: 255, B: 255, A: 255}, muted: sdl.Color{R: 230, G: 230, B: 230, A: 255},
		accent: sdl.Color{R: 255, G: 221, B: 0, A: 255}, accent2: sdl.Color{R: 255, G: 255, B: 255, A: 255},
		good: sdl.Color{R: 0, G: 255, B: 136, A: 255}, bad: sdl.Color{R: 255, G: 85, B: 85, A: 255},
	}
}

// jlxThemeOrder is the order the Themes window lists and the order F2's
// neighbour, the menu's Next theme, walks. Dark stays first because it is
// the default and the value an unreadable record falls back to.
var jlxThemeOrder = []string{"dark", "light", "midnight", "oled", "sunset", "evergreen", "highcontrast"}

// jlxThemeLabel is the word the desktop shows for a theme key.
func jlxThemeLabel(theme string) string {
	switch jlxNormalizeTheme(theme) {
	case "light":
		return "Light"
	case "midnight":
		return "Midnight"
	case "oled":
		return "OLED"
	case "sunset":
		return "Sunset"
	case "evergreen":
		return "Evergreen"
	case "highcontrast":
		return "High Contrast"
	}
	return "Dark"
}

// jlxThemeDescription is the one line under a theme's name.
func jlxThemeDescription(theme string) string {
	switch jlxNormalizeTheme(theme) {
	case "light":
		return uiT("Cool daylight paper, still JukaHub's own")
	case "midnight":
		return uiT("A deeper blue-violet night for a dim room")
	case "oled":
		return uiT("True black for OLED panels, with a bright focus")
	case "sunset":
		return uiT("Warm plum for a softer dark, easy in a lamp-lit room")
	case "evergreen":
		return uiT("Deep forest green with leaf-green icons, for Evergreen")
	case "highcontrast":
		return uiT("Black and white with a bright focus, for easier reading")
	}
	return uiT("JukaHub's navy backdrop and the logo's bloom")
}

// jlxPaletteFor is the palette of one theme key.
func jlxPaletteFor(theme string) jlxPalette {
	switch jlxNormalizeTheme(theme) {
	case "light":
		return jlxLightPalette()
	case "midnight":
		return jlxMidnightPalette()
	case "oled":
		return jlxOLEDPalette()
	case "sunset":
		return jlxSunsetPalette()
	case "evergreen":
		return jlxEvergreenPalette()
	case "highcontrast":
		return jlxHighContrastPalette()
	}
	return jlxDarkPalette()
}

// jlxThemeIndex is a theme's place in jlxThemeOrder, or -1.
func jlxThemeIndex(theme string) int {
	theme = jlxNormalizeTheme(theme)
	for i, key := range jlxThemeOrder {
		if key == theme {
			return i
		}
	}
	return -1
}

// jlxMix blends a toward b by t and returns an opaque colour. It is used for
// the glass edges, the brand rule and the dimmed step labels.
func jlxMix(a, b sdl.Color, t float64) sdl.Color {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	mix := func(x, y uint8) uint8 {
		return uint8(math.Round(float64(x) + (float64(y)-float64(x))*t))
	}
	return sdl.Color{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: 255}
}

// jlxBrandRule paints the JukaHub brand line: cyan running into violet, along
// a horizontal or vertical strip. It is the one repeated piece of the logo in
// the desktop — the shelf edge, an active window's title bar and the card
// headers — so the shell reads as Juka's without a wordmark on every screen.
func jlxBrandRule(r *sdl.Renderer, rect sdl.Rect, L jlxPalette) {
	if r == nil || rect.W <= 0 || rect.H <= 0 {
		return
	}
	const steps = 32
	jlxSetColor(r, L.accent)
	_ = r.FillRect(&rect)
	if rect.W >= rect.H {
		for i := int32(0); i < steps; i++ {
			c := jlxMix(L.accent, L.accent2, float64(i)/float64(steps-1))
			jlxSetColor(r, c)
			x := rect.X + i*rect.W/steps
			next := rect.X + (i+1)*rect.W/steps
			_ = r.FillRect(&sdl.Rect{X: x, Y: rect.Y, W: next - x, H: rect.H})
		}
		return
	}
	for i := int32(0); i < steps; i++ {
		c := jlxMix(L.accent, L.accent2, float64(i)/float64(steps-1))
		jlxSetColor(r, c)
		y := rect.Y + i*rect.H/steps
		next := rect.Y + (i+1)*rect.H/steps
		_ = r.FillRect(&sdl.Rect{X: rect.X, Y: y, W: rect.W, H: next - y})
	}
}

// jlxBrandMark draws JukaHub's actual mark (branding/mklogo.py) when the
// renderer can take the embedded artwork, and a drawn stand-in when it
// cannot. The mark is used small — the Start button, the setup rail — and
// keeps its own tile so it reads on both themes.
func jlxBrandMark(r *sdl.Renderer, rect sdl.Rect, L jlxPalette) {
	if jlxIsEvergreen() {
		// The same mark in the mode's own green, on a forest tile: the real
		// artwork is JukaHub's blue and would sit oddly on an evergreen desk.
		jlxPanel(r, rect, rect.W/4, sdl.Color{R: 5, G: 18, B: 10, A: 255}, L.accent2)
		inset := rect.W / 4
		jlxPanel(r, sdl.Rect{X: rect.X + inset/2, Y: rect.Y + inset/2, W: rect.W - inset, H: rect.H - inset}, (rect.W-inset)/4,
			sdl.Color{R: 10, G: 34, B: 20, A: 255}, sdl.Color{R: L.accent.R, G: L.accent.G, B: L.accent.B, A: 90})
		iconDraw(r, "juka", sdl.Rect{X: rect.X + inset, Y: rect.Y + inset, W: rect.W - 2*inset, H: rect.H - 2*inset}, L.accent)
		return
	}
	if drawBrandLogo(r, rect) {
		return
	}
	tile := sdl.Color{R: 7, G: 11, B: 20, A: 255}
	jlxPanel(r, rect, rect.W/4, tile, L.accent2)
	inset := rect.W / 4
	jlxPanel(r, sdl.Rect{X: rect.X + inset/2, Y: rect.Y + inset/2, W: rect.W - inset, H: rect.H - inset}, (rect.W-inset)/4,
		sdl.Color{R: 11, G: 20, B: 38, A: 255}, sdl.Color{R: L.accent.R, G: L.accent.G, B: L.accent.B, A: 90})
	iconDraw(r, "juka", sdl.Rect{X: rect.X + inset, Y: rect.Y + inset, W: rect.W - 2*inset, H: rect.H - 2*inset}, L.ink)
}

func jlxThemeName() string {
	// Evergreen owns its palette on every screen, so the user's JukaLinux
	// theme is never overwritten and is waiting when JukaLinux opens again.
	if jlxIsEvergreen() {
		return jlxThemeEvergreen
	}
	if jlx.screen == jlxScreenSetup {
		return jlxNormalizeTheme(jlx.setup.theme)
	}
	if u := jlxCurrentUser(nil); u != nil {
		return jlxNormalizeTheme(u.Theme)
	}
	if u := jlxLoginUser(); u != nil {
		return jlxNormalizeTheme(u.Theme)
	}
	return "dark"
}

func jlxPaletteNow() jlxPalette {
	if jlxIsEvergreen() {
		// The mode's green, with its own leaf accent: a JukaLinux accent or
		// theme must not leak into the Evergreen skin.
		return jlxEvergreenPalette()
	}
	theme := jlxThemeName()
	return jlxPaletteWithAccent(jlxPaletteFor(theme), theme, jlxAccentName())
}

func jlxSetColor(r *sdl.Renderer, c sdl.Color) {
	if r == nil {
		return
	}
	_ = r.SetDrawColor(c.R, c.G, c.B, c.A)
}

func jlxPanel(r *sdl.Renderer, rect sdl.Rect, radius int32, fill, border sdl.Color) {
	if r == nil || rect.W <= 0 || rect.H <= 0 {
		return
	}
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	if border.A > 0 && rect.W > 3 && rect.H > 3 {
		// drawRoundedRect fills its rectangle in this codebase. Paint it as
		// the outer edge, then inset the real fill so a panel keeps a visible
		// 2px outline instead of becoming a solid block of border colour.
		fillRoundedRect(r, rect.X, rect.Y, rect.W, rect.H, radius, border)
		inner := sdl.Rect{X: rect.X + 2, Y: rect.Y + 2, W: rect.W - 4, H: rect.H - 4}
		innerRadius := radius - 2
		if innerRadius < 0 {
			innerRadius = 0
		}
		fillRoundedRect(r, inner.X, inner.Y, inner.W, inner.H, innerRadius, fill)
		return
	}
	fillRoundedRect(r, rect.X, rect.Y, rect.W, rect.H, radius, fill)
}

// jlxTextWidthRaw, jlxTextRaw and jlxTruncateRaw are for text that is not
// the interface's own — a file name, a command's output, what the user typed
// — which must be drawn as written and never looked up in the translations.
func jlxTextWidthRaw(config *Config, name, text string) int32 {
	f := jlxFont(config, name)
	if f == nil || text == "" {
		return 0
	}
	w, _ := measureTextRaw(f, text)
	return w
}

func jlxTextRaw(r *sdl.Renderer, config *Config, name, text string, color sdl.Color, x, y int32) int32 {
	f := jlxFont(config, name)
	if f == nil || text == "" {
		return 0
	}
	w, h := renderTextRaw(r, config, f, text, color, x, y)
	if jlxTextSeen != nil {
		jlxTextSeen(text, sdl.Rect{X: x, Y: y, W: w, H: h})
	}
	return h
}

// jlxTextSeen, when a test sets it, is told every piece of text the desktop
// draws and where it lands: the layout tests check that none of it is off
// the panel. Nil in the app.
var jlxTextSeen func(text string, at sdl.Rect)

func jlxTruncateRaw(config *Config, name, text string, maxW int32) string {
	if maxW <= 0 {
		return ""
	}
	if jlxTextWidthRaw(config, name, text) <= maxW {
		return text
	}
	// Halve towards the longest prefix that fits with its ellipsis: a long
	// line of output must not cost one measurement per character.
	runes := []rune(text)
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if jlxTextWidthRaw(config, name, string(runes[:mid])+"…") <= maxW {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(runes[:lo]) + "…"
}

func jlxTextWidth(config *Config, name, text string) int32 {
	f := jlxFont(config, name)
	if f == nil {
		return 0
	}
	w, _, err := measureUIText(f, text)
	if err != nil {
		return 0
	}
	return int32(w)
}

func jlxText(r *sdl.Renderer, config *Config, name, text string, color sdl.Color, x, y int32) int32 {
	f := jlxFont(config, name)
	if f == nil || text == "" {
		return 0
	}
	w, h := renderText(r, config, f, text, color, x, y)
	if jlxTextSeen != nil {
		jlxTextSeen(text, sdl.Rect{X: x, Y: y, W: w, H: h})
	}
	return h
}

// jlxWrappedText draws a short paragraph inside width, one line at a time,
// so a translation or a large accessibility font cannot run under the next
// control. It returns the y just under the last line.
func jlxWrappedText(r *sdl.Renderer, config *Config, name, text string, color sdl.Color, x, y, width int32, maxLines int) int32 {
	f := jlxFont(config, name)
	if f == nil || text == "" || width <= 0 {
		return y
	}
	lines := wrapTextLines(f, text, width, maxLines)
	for _, line := range lines {
		w, h := renderText(r, config, f, line, color, x, y)
		if jlxTextSeen != nil {
			jlxTextSeen(line, sdl.Rect{X: x, Y: y, W: w, H: h})
		}
		y += h + jlxS(4)
	}
	return y
}

func jlxCenterText(r *sdl.Renderer, config *Config, name, text string, color sdl.Color, cx, y int32) int32 {
	w := jlxTextWidth(config, name, text)
	return jlxText(r, config, name, text, color, cx-w/2, y)
}

func jlxRightText(r *sdl.Renderer, config *Config, name, text string, color sdl.Color, right, y int32) int32 {
	w := jlxTextWidth(config, name, text)
	return jlxText(r, config, name, text, color, right-w, y)
}

// jlxTruncate cuts interface text to a width. The text is cut in the
// interface language, the one it is drawn in: an English prefix would be
// measured at one width and drawn, untranslated, at another.
func jlxTruncate(config *Config, name, text string, maxW int32) string {
	if maxW <= 0 {
		return ""
	}
	if jlxTextWidth(config, name, text) <= maxW {
		return text
	}
	return jlxTruncateRaw(config, name, uiT(text), maxW)
}

func jlxClamp(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func jlxWrapIndex(i, n int) int {
	if n <= 0 {
		return 0
	}
	i %= n
	if i < 0 {
		i += n
	}
	return i
}

// ── Hit map and focus ────────────────────────────────────────────────────

func jlxResetHits() {
	jlx.hits = jlx.hits[:0]
	jlx.nav = jlx.nav[:0]
}

func jlxAddHit(id string, rect sdl.Rect, focus bool, act func(*Config)) {
	if jlx.clipOn {
		cut, ok := rect.Intersect(&jlx.clip)
		if !ok {
			return
		}
		rect = cut
	}
	if rect.W <= 0 || rect.H <= 0 {
		return
	}
	h := jlxHit{id: id, rect: rect, act: act, focus: focus}
	jlx.hits = append(jlx.hits, h)
	if focus {
		jlx.nav = append(jlx.nav, h)
	}
}

func (h jlxHit) center() (int32, int32) {
	return h.rect.X + h.rect.W/2, h.rect.Y + h.rect.H/2
}

// jlxPrivacyCurtainActive reports whether the privacy curtain is currently
// covering the desktop.
func jlxPrivacyCurtainActive() bool {
	return jlx.active && jlx.state.PrivacyCurtain && castIsEnabled()
}

func jlxHitAt(x, y int32) *jlxHit {
	if jlxPrivacyCurtainActive() {
		return nil
	}
	for i := len(jlx.hits) - 1; i >= 0; i-- {
		if pointInRect(x, y, jlx.hits[i].rect) {
			return &jlx.hits[i]
		}
	}
	return nil
}

func jlxNavByID(id string) (jlxHit, bool) {
	for _, h := range jlx.nav {
		if h.id == id {
			return h, true
		}
	}
	return jlxHit{}, false
}

func jlxFocusExists() bool {
	if jlx.focusID == "" {
		return false
	}
	_, ok := jlxNavByID(jlx.focusID)
	return ok
}

func jlxSetFocus(id string) {
	if id == "" || id == jlx.focusID {
		return
	}
	if _, ok := jlxNavByID(id); !ok {
		return
	}
	jlx.focusID = id
	PlayNavSound()
}

func jlxFirstNav(prefix string) string {
	for _, h := range jlx.nav {
		if prefix == "" || strings.HasPrefix(h.id, prefix) {
			return h.id
		}
	}
	return ""
}

// jlxNavScope is which controls the D-pad may reach right now: the open
// menu's, else the focused window's, else the desktop's and the shelf's. A
// control of a window behind the focused one is on screen but out of reach
// until its window is brought forward.
func jlxNavScope() func(string) bool {
	prefix := ""
	switch {
	case jlx.screen != jlxScreenDesktop:
		if jlx.kb.active {
			prefix = "kbk:"
			break
		}
		return func(string) bool { return true }
	case jlx.pendingApp != nil:
		prefix = "confirm:"
	case jlx.clockOpen:
		prefix = "clock:"
	case jlx.notifyPanel:
		prefix = "nc:"
	case jlx.controlCenter:
		prefix = "cc:"
	case jlx.taskView:
		prefix = "tv:"
	case jlx.switcher.open:
		prefix = "sw:"
	case jlx.menu.open:
		prefix = "menu:"
	case jlx.taskbarMenu:
		prefix = "tbm:"
	case jlx.startOpen:
		prefix = "start:"
	case jlx.kb.active:
		prefix = "kbk:"
	default:
		w := jlxActiveWindow()
		if w == nil {
			return func(id string) bool { return jlxHitWinID(id) == 0 }
		}
		prefix = jlxWinPrefix(w)
	}
	return func(id string) bool { return strings.HasPrefix(id, prefix) }
}

// jlxMoveFocus moves the focus to the nearest control in a direction, among
// those whose id starts with prefix.
func jlxMoveFocus(dx, dy int32, prefix string) bool {
	return jlxMoveFocusIn(dx, dy, func(id string) bool { return strings.HasPrefix(id, prefix) })
}

// jlxMoveFocusIn is jlxMoveFocus over the controls a scope allows.
func jlxMoveFocusIn(dx, dy int32, allowed func(string) bool) bool {
	if dx == 0 && dy == 0 {
		return false
	}
	cur, ok := jlxNavByID(jlx.focusID)
	if !ok || !allowed(cur.id) {
		for _, h := range jlx.nav {
			if allowed(h.id) {
				jlx.focusID = h.id
				jlx.navFocus = true
				PlayNavSound()
				return true
			}
		}
		return false
	}
	cx, cy := cur.center()
	bestScore := float64(1 << 30)
	bestID := ""
	for _, h := range jlx.nav {
		if h.id == cur.id || !allowed(h.id) {
			continue
		}
		hx, hy := h.center()
		vx, vy := hx-cx, hy-cy
		primary := float64(vx*dx + vy*dy)
		if primary <= 4 {
			continue
		}
		perp := math.Abs(float64(vx*dy - vy*dx))
		if score := primary + perp*1.7; score < bestScore {
			bestScore = score
			bestID = h.id
		}
	}
	if bestID == "" {
		return false
	}
	jlx.focusID = bestID
	jlx.navFocus = true
	PlayNavSound()
	return true
}

// jlxFocusRepair puts the focus on the first control in reach when the one
// that had it is gone or out of reach: a window just opened, a menu just
// closed, a row scrolled away.
func jlxFocusRepair() {
	allowed := jlxNavScope()
	if h, ok := jlxNavByID(jlx.focusID); ok && allowed(h.id) {
		return
	}
	jlx.navFocus = false
	// A menu that closes gives the focus back to the control that had it.
	if w := jlxActiveWindow(); w != nil && w.focus != "" && allowed(w.focus) {
		if _, ok := jlxNavByID(w.focus); ok {
			jlx.focusID = w.focus
			return
		}
	}
	for _, h := range jlx.nav {
		if allowed(h.id) {
			jlx.focusID = h.id
			return
		}
	}
}

func jlxActivateFocused(config *Config) bool {
	if jlxPrivacyCurtainActive() {
		return false
	}
	h, ok := jlxNavByID(jlx.focusID)
	if !ok || h.act == nil {
		return false
	}
	PlayActivateSound()
	h.act(config)
	return true
}

func jlxActivateHit(h *jlxHit, config *Config) bool {
	if jlxPrivacyCurtainActive() {
		return false
	}
	if h == nil || h.act == nil {
		return false
	}
	PlayActivateSound()
	h.act(config)
	return true
}

func jlxPointer() (int32, int32) {
	if vcursor.active && !vcursor.dozing {
		return int32(math.Round(vcursor.x)), int32(math.Round(vcursor.y))
	}
	return mouseX, mouseY
}

func jlxSetCursor(x, y float64) {
	vcursor.x = math.Max(0, math.Min(float64(screenWidth-1), x))
	vcursor.y = math.Max(0, math.Min(float64(screenHeight-1), y))
	vcursor.placed = true
}

// ── Open, close and boot ─────────────────────────────────────────────────

func jlxBootIfNeeded(config *Config) {
	if config == nil || jlx.active || onboarding.active {
		return
	}
	// The data folder's state says whether to open at boot.
	p := jlxDefaultPaths()
	st, err := jlxLoadState(p)
	if err != nil {
		logInfo("jukalinux", "state: %v", err)
	}
	if !st.SetupDone || !st.Boot {
		return
	}
	users, uerr := jlxLoadUsers(p)
	if uerr != nil {
		logInfo("jukalinux", "users: %v", uerr)
	}
	if len(users) == 0 {
		return
	}
	jlxOpen(config, true)
	if jlx.active {
		logInfo("jukalinux", "booted into the account picker (%d user(s))", len(users))
	}
}

// jlxOpen opens the desktop in the mode it was last used in.
func jlxOpen(config *Config, boot bool) {
	jlxOpenMode(config, "", boot)
}

// jlxOpenMode opens the desktop in a mode; "" keeps the mode saved with the
// state. The Start menu's JukaLinux and Evergreen entries call it.
func jlxOpenMode(config *Config, mode string, boot bool) {
	if config == nil {
		return
	}
	if jlx.active {
		return
	}
	tb.startOpen = false
	p := jlxDefaultPaths()
	st, stErr := jlxLoadState(p)
	savedMode := st.Mode
	if strings.TrimSpace(mode) == "" {
		mode = savedMode
	}
	mode = jlxNormalizeMode(mode)
	st.Mode = mode
	// The mode is known before the store's README is written: a fresh
	// Evergreen install must not write a JukaLinux title into it.
	jlx.mode = mode
	users, userErr := jlxLoadUsers(p)
	_ = p.ensure()
	jlxEnsureStoreReadme(p)

	jlx.paths = p
	jlx.state = st
	if jlx.state.Taskbar == "" {
		jlx.state.Taskbar = "bottom"
	}
	jlx.users = users
	jlx.current = 0
	for i := range users {
		if users[i].ID == st.Current {
			jlx.current = i
			break
		}
	}
	jlx.installed = jlxInstalledApps(p)
	jlx.store = jlxStoreApps(p)

	jlx.active = true
	// A sound file in data/jukalinux/sounds plays as JukaLinux's own startup
	// sound when the desktop opens at boot; otherwise the JukaHub chime is all
	// there is, as before.
	if boot && jlxCustomBootSoundPath(jlx.paths) != "" {
		go jlxPlayCustomBootSound()
	}
	if jlxNormalizeMode(savedMode) != mode {
		jlxSaveState()
	}
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	jlx.clockOpen = false
	jlx.pendingApp = nil
	jlx.notice = ""
	jlxInputReset()
	// A button held while the desktop opens was pressed in JukaHub: its
	// release is JukaHub's too.
	for i := range jlx.padPassed {
		jlx.padPassed[i] = true
	}
	// The panel may have changed since the desktop was last up (a TV plugged
	// in): the sizes are worked out again.
	jlxMetricsReset()
	jlx.savedCursor = vcursor
	vcursor.pressed = false
	if vcursor.placed {
		jlxSetCursor(vcursor.x, vcursor.y)
	} else {
		jlxSetCursor(float64(screenWidth)/2, float64(screenHeight)/2)
	}
	// The pointer is not drawn until a stick or a mouse moves it: a pad
	// drives the desktop by its focus, and a Brick has nothing to move a
	// pointer with (jukalinux_pad.go).
	jlxPointerHide()
	vcursor.last = time.Now()
	jlx.lastTick = time.Now()
	jlx.startPage = 0
	jlx.beltCenter = 0
	jlx.login = jlxLogin{}
	sdl.StartTextInput()

	switch {
	case !st.SetupDone || len(users) == 0:
		jlxSetupStart(config, false)
	case boot:
		// Even a single-account device asks which user at boot, as requested.
		jlxLoginStart(config, true)
	default:
		jlxDesktopStart(config)
	}
	if stErr != nil || userErr != nil {
		jlxNotice("Some "+jlxName()+" data could not be read; defaults were used.", true)
	}
	frameMarkDirty()
}

// jlxClose hides the desktop and gives the screen back to JukaHub. The
// windows stay as they are, and a command running in a terminal goes on
// running: opening JukaLinux again finds the desktop the way it was left.
func jlxClose(config *Config) {
	if !jlx.active {
		return
	}
	jlx.notifyPanel = false
	jlx.controlCenter = false
	jlxNotifyLive.Store(false)
	// What is open is written now: the next thing that happens may be a game,
	// or a battery that runs flat inside one.
	jlxSessionSave(true)
	jlx.active = false
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	jlx.clockOpen = false
	jlx.pendingApp = nil
	jlx.kb.active = false
	jlxInputReset()
	jlxCameraPauseAll()
	jlxViewForget()
	// SDL text input stays on: JukaHub keeps it on for its whole session
	// (main.go), and its fields would go deaf to a keyboard without it.
	cursorHoverShape = cursorArrow
	vcursor = jlx.savedCursor
	vcursor.pressed = false
	if vcursor.active {
		vcursor.last = time.Now()
	}
	frameMarkDirty()
}

func jlxSwitchToJukaHub(config *Config) {
	name := jlxName()
	jlxClose(config)
	showToast(name+" is still in Start → Tools → "+name, sdl.Color{R: 85, G: 214, B: 255, A: 255})
}

func jlxDesktopStart(config *Config) {
	jlxNotifyLive.Store(true)
	jlx.notifyPanel = false
	jlx.controlCenter = false
	jlx.notifyScroll = 0
	jlx.clockReturn = ""
	jlx.screen = jlxScreenDesktop
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	jlx.clockOpen = false
	jlx.taskView = false
	jlx.workspace = 0
	jlx.kb.active = false
	jlx.pendingApp = nil
	jlx.switcher.open = false
	jlx.adjust = jlxAdjust{}
	jlx.startPage = 0
	jlx.beltCenter = 0
	jlx.triggerHeld = [2]bool{}
	if u := jlxCurrentUser(config); u != nil {
		if jlx.state.Current != u.ID {
			jlx.state.Current = u.ID
			jlxSaveState()
		}
	}
	// The windows on the desktop are their user's: someone else signing in
	// starts with their own, as they left them. The ones that were open are
	// written down first, unsaved text included, so their owner finds them
	// again (jukalinux_session.go).
	if id := jlxCurrentID(); id != jlx.winUser {
		if jlx.winUser != "" {
			jlxSessionPark()
		}
		jlxWinCloseAll()
		// A different person's events must not show in their center; their
		// own session restore puts back their Do Not Disturb. The same user
		// signing in again keeps the history that has not been dismissed.
		jlxNotifyReset()
		jlx.winUser = id
		jlxSessionRestore(config)
	}
	jlxRefreshApps(config)
	jlxEnsureFlatpak()
	jlxSetFocusDefault()
}

// jlxSetFocusDefault leaves the focus for the frame to place: the first
// control in reach on the desktop, the sign-in screen's own first field.
func jlxSetFocusDefault() {
	jlx.focusID = ""
	if jlx.screen == jlxScreenLogin {
		jlx.focusID = jlxLoginFocus()
		return
	}
	if w := jlxActiveWindow(); w != nil {
		jlx.focusID = w.focus
	}
}

func jlxOpenAgain(config *Config) {
	jlxNotifyLive.Store(true)
	jlx.startOpen = false
	jlx.taskView = false
	jlx.notifyPanel = false
	jlx.controlCenter = false
	jlx.screen = jlxScreenDesktop
	jlxRefreshApps(config)
	jlxSetFocusDefault()
	jlxNotice(jlxName()+" shell restarted", false)
	PlaySuccessSound()
}

func jlxSaveState() {
	if err := jlxWriteState(jlx.paths, jlx.state); err != nil {
		jlxNotice("Could not save "+jlxName()+" settings: "+err.Error(), true)
	}
}

func jlxNotice(text string, bad bool) {
	jlx.notice = text
	jlx.noticeBad = bad
	jlx.noticeUntil = time.Now().Add(4 * time.Second)
	// A failure is a real event, not a status line: it goes into the one
	// store, where the bell, the banner and the notification center can act
	// on it. The banner takes over from the old strip, which would show the
	// same failure twice.
	if bad && jlxNotifyLive.Load() {
		jlxNc.add(jlxName(), text, "", "alert", jlxUrgencyError, false, true, time.Now())
		jlx.noticeUntil = time.Time{}
	}
	if jlxNoticeHook != nil {
		jlxNoticeHook(text, bad)
	}
	frameMarkDirty()
}

func jlxCurrentUser(config *Config) *jlxUser {
	if jlx.current < 0 || jlx.current >= len(jlx.users) {
		return nil
	}
	return &jlx.users[jlx.current]
}

func jlxCurrentID() string {
	if u := jlxCurrentUser(nil); u != nil {
		return u.ID
	}
	return ""
}

// jlxResetLogin clears the signed-in user's login secret and returns to the
// sign-in screen, so a forgotten PIN, pattern, combo or password can be set
// again by signing in with no secret and using Add user or setup.
func jlxResetLogin(config *Config) {
	u := jlxCurrentUser(config)
	if u == nil {
		jlxNotice("No user is signed in.", true)
		return
	}
	u.LoginKind = "none"
	u.LoginSalt = ""
	u.LoginHash = ""
	u.LoginIter = 0
	jlx.users[jlx.current] = *u
	if err := jlxWriteUsers(jlx.paths, jlx.users); err != nil {
		jlxNotice("Could not reset sign-in: "+err.Error(), true)
		return
	}
	jlxNotice("Sign-in reset to none. Sign in to set a new one.", false)
	jlxSignOut(config)
}

func jlxSignOut(config *Config) {
	jlx.screen = jlxScreenLogin
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.clockOpen = false
	jlx.controlCenter = false
	jlx.notifyPanel = false
	jlx.taskView = false
	jlx.workspace = 0
	jlx.kb.active = false
	jlx.switcher.open = false
	jlx.adjust = jlxAdjust{}
	jlx.login = jlxLogin{}
	jlxLoginStart(config, false)
}

func jlxLock(config *Config) {
	jlxSignOut(config)
}

// ── Apps ─────────────────────────────────────────────────────────────────

func jlxDesktopApps(config *Config) []jlxApp {
	apps := jlxBuiltinApps(config)
	apps = append(apps, jlx.installed...)
	return apps
}

// jlxAllApps is every app the desktop can open: its own, the .jlx files the
// Store installed, and what JukaHub's scanner found on this device. The shelf
// uses it so a pinned program still has its icon; Start and the desktop grid
// keep to jlxDesktopApps so hundreds of Start Menu entries do not bury them.
func jlxAllApps(config *Config) []jlxApp {
	apps := jlxDesktopApps(config)
	seen := make(map[string]bool, len(apps)+len(jlx.external))
	for _, app := range apps {
		seen[jlxAppKey(app)] = true
		seen["name:"+strings.ToLower(app.Name)] = true
	}
	jlxExtMu().Lock()
	externalSnap := append([]jlxApp(nil), jlx.external...)
	jlxExtMu().Unlock()
	for _, app := range externalSnap {
		key := jlxAppKey(app)
		name := "name:" + strings.ToLower(app.Name)
		if seen[key] || seen[name] {
			continue
		}
		seen[key], seen[name] = true, true
		apps = append(apps, app)
	}
	return apps
}

func jlxAppIcon(app jlxApp) string {
	if strings.TrimSpace(app.Icon) != "" {
		return app.Icon
	}
	return "apps"
}

// jlxDrawAppIcon paints an app's own logo when the device has one, and the
// shared glyph otherwise, so a scanned program keeps its real icon instead of
// a guessed one, and a missing picture never leaves a blank tile.
func jlxDrawAppIcon(r *sdl.Renderer, app jlxApp, rect sdl.Rect, ink sdl.Color) {
	if r == nil || rect.W <= 0 || rect.H <= 0 {
		return
	}
	if path := strings.TrimSpace(app.Logo); path != "" {
		if tex := appIconTexture(r, path); tex != nil {
			if _, _, tw, th, err := tex.Query(); err == nil && tw > 0 && th > 0 {
				dst := appFitArtwork(rect, tw, th)
				_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
				_ = r.Copy(tex, nil, &dst)
				return
			}
		}
	}
	iconDraw(r, jlxAppIcon(app), rect, ink)
}

func jlxRefreshApps(config *Config) {
	jlx.installed = jlxInstalledApps(jlx.paths)
	jlx.store = jlxStoreApps(jlx.paths)
	// A program's extracted icon may have appeared since the last scan (the
	// Windows helper runs in the background); resolve the paths again.
	dropAppIconPathCache()
	// The external scan walks the whole app folder tree and can take a
	// while: run it on its own goroutine so the desktop keeps drawing, and
	// stamp it with a generation so a slow scan that finishes after a newer
	// one cannot overwrite the newer result.
	jlxExtMu().Lock()
	jlx.externalGen++
	gen := jlx.externalGen
	jlx.externalPending = true
	jlxExtMu().Unlock()
	go func(cfg *Config, g uint64) {
		res := jlxExternalApps(cfg)
		jlxExtMu().Lock()
		defer jlxExtMu().Unlock()
		// Stale result: a newer refresh has started since this one.
		if g != jlx.externalGen {
			return
		}
		jlx.external = res
		jlx.externalPending = false
	}(config, gen)
}

// ── Frame input ──────────────────────────────────────────────────────────

func jlxToggleStart(config *Config) {
	if jlx.screen == jlxScreenSetup || jlx.screen == jlxScreenLogin {
		return
	}
	if jlx.startOpen {
		jlx.startOpen = false
		PlayBackSound()
		frameMarkDirty()
		return
	}
	jlx.taskbarMenu = false
	jlx.startOpen = true
	jlx.notifyPanel = false
	jlx.controlCenter = false
	jlx.menu.open = false
	jlx.clockOpen = false
	jlx.taskView = false
	jlx.switcher.open = false
	jlxAdjustEnd(false)
	jlx.startPage = 0
	jlxWinKeepFocus()
	jlxWinDropKeyboard()
	jlx.focusID = "start:app:0"
	PlayToggleSound()
	frameMarkDirty()
}

// jlxStartPerPage is how many apps one page of Start shows: two rows of four
// where they fit, one row on a short panel with large text.
func jlxStartPerPage() int {
	if jlx.startPer > 0 {
		return jlx.startPer
	}
	return 8
}

func jlxStartPage(next bool) {
	apps := jlxDesktopApps(appConfig)
	per := jlxStartPerPage()
	pages := (len(apps) + per - 1) / per
	if pages <= 1 {
		return
	}
	if next {
		jlx.startPage = (jlx.startPage + 1) % pages
	} else {
		jlx.startPage = (jlx.startPage + pages - 1) % pages
	}
	jlx.focusID = fmt.Sprintf("start:app:%d", jlx.startPage*per)
	PlayNavSound()
	frameMarkDirty()
}

// ── Taskbar belt ─────────────────────────────────────────────────────────

// jlxBeltWindow returns the visible app indices and their offset from the
// centre. A full shelf becomes a RetroArch-like rotating belt: the centre app
// is largest and the two on each side step back. The window wraps, so the
// first and last app sit beside each other.
func jlxBeltWindow(count, center, slots int) ([]int, []int) {
	if count <= 0 || slots <= 0 {
		return nil, nil
	}
	if count <= slots {
		indices := make([]int, count)
		offsets := make([]int, count)
		for i := 0; i < count; i++ {
			indices[i] = i
		}
		return indices, offsets
	}
	center = jlxWrapIndex(center, count)
	first := -(slots / 2)
	indices := make([]int, 0, slots)
	offsets := make([]int, 0, slots)
	for i := 0; i < slots; i++ {
		offset := first + i
		indices = append(indices, jlxWrapIndex(center+offset, count))
		offsets = append(offsets, offset)
	}
	return indices, offsets
}

func jlxAbsInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// ── Start ────────────────────────────────────────────────────────────────

func jlxDrawStart(r *sdl.Renderer, config *Config, L jlxPalette) {
	m := jlxM()
	// Dismiss target under the sheet.
	jlxAddHit("start:bg", sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}, false, func(*Config) {
		jlx.startOpen = false
		PlayBackSound()
	})
	area := jlxWorkArea()
	lhCap, lhLabel, lhHead := m.lineH[jlxRoleCaption], m.lineH[jlxRoleLabel], m.lineH[jlxRoleHeading]
	inset := 2 * m.pad
	iconSize := jlxS(36)
	tileH := m.pad + iconSize + jlxS(4) + lhLabel + m.pad
	chipH := m.btnH
	rowH := m.menuRowH
	// Everything under the app grid: the open windows, the system rows.
	below := m.gap + lhCap + jlxS(4) + chipH + m.gap + lhCap + jlxS(4) + 2*rowH + m.gap
	head := lhHead + m.gap
	// The heading row also carries the All apps chip, so it is at least as
	// tall as a button.
	if m.btnH > lhHead {
		head = m.btnH + m.gap
	}
	maxH := area.H - 2*m.pad
	rows := int32(2)
	if 2*inset+head+2*tileH+m.gap+below > maxH {
		rows = 1
	}
	jlx.startPer = int(rows) * 4
	h := 2*inset + head + rows*tileH + (rows-1)*m.gap + below
	if h > maxH {
		h = maxH
	}
	w := jlxS(860)
	if w > area.W-2*m.pad {
		w = area.W - 2*m.pad
	}
	x := area.X + (area.W-w)/2
	y := area.Y + (area.H-h)/2
	card := sdl.Rect{X: x, Y: y, W: w, H: h}
	shadow := sdl.Rect{X: x + jlxS(6), Y: y + jlxS(8), W: w, H: h}
	radius := jlxS(24)
	jlxPanel(r, shadow, radius, sdl.Color{R: 0, G: 0, B: 0, A: 100}, sdl.Color{})
	jlxPanel(r, card, radius, L.surface, L.border)
	// A click between the sheet's controls is not a click outside it.
	jlxAddHit("start:card", card, false, nil)

	// The rail: who is signed in, and the ways out.
	railW := jlxS(238)
	if railW > w*32/100 {
		railW = w * 32 / 100
	}
	rail := sdl.Rect{X: card.X, Y: card.Y, W: railW, H: card.H}
	jlxPanel(r, rail, radius, sdl.Color{R: L.accent2.R, G: L.accent2.G, B: L.accent2.B, A: 80}, sdl.Color{})
	jlxBrandRule(r, sdl.Rect{X: x + radius, Y: y, W: w - 2*radius, H: 3}, L)
	rx, rw := rail.X+inset, railW-2*inset
	avatar := jlxS(56)
	ry := rail.Y + inset
	jlxDrawAvatar(r, config, L, sdl.Rect{X: rx, Y: ry, W: avatar, H: avatar}, jlxCurrentName(config))
	ry += avatar + m.gap
	jlxTextRaw(r, config, "heading", jlxTruncateRaw(config, "heading", jlxCurrentName(config), rw), L.ink, rx, ry)
	ry += lhHead
	if u := jlxCurrentUser(config); u != nil {
		jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", u.Email, rw), L.muted, rx, ry)
	}
	ry += lhCap + m.gap
	railRow := func(id, label string, top int32, act func(*Config)) {
		rect := sdl.Rect{X: rail.X + m.pad, Y: top, W: railW - 2*m.pad, H: rowH}
		if rect.Y < ry || rect.Y+rect.H > rail.Y+rail.H-m.pad {
			return
		}
		jlxAddHit(id, rect, true, act)
		jlxStartRailRow(r, config, L, id, label, rect)
	}
	// The ways out sit at the bottom; Add user fills the gap when there is one.
	bottom := rail.Y + rail.H - inset - lhCap - m.gap
	railRow("start:juka", "To JukaHub", bottom-rowH, func(c *Config) { jlxSwitchToJukaHub(c) })
	railRow("start:lock", "Lock", bottom-2*rowH, func(c *Config) {
		jlx.startOpen = false
		jlxLock(c)
	})
	railRow("start:cc", "Control Center", bottom-5*rowH, func(*Config) {
		jlxControlCenterOpen()
	})
	railRow("start:notify", "Notifications", bottom-4*rowH, func(*Config) {
		jlxNotifyPanelOpen()
		PlayActivateSound()
	})
	railRow("start:desktop", "Show desktop", bottom-3*rowH, func(*Config) {
		jlx.startOpen = false
		jlxShowDesktop()
	})
	if ry+rowH <= bottom-5*rowH {
		railRow("start:adduser", "+ Add user", ry, func(c *Config) { jlxSetupStart(c, true) })
	}
	footY := rail.Y + rail.H - inset - lhCap
	dot := jlxS(7)
	jlxPanel(r, sdl.Rect{X: rx, Y: jlxMidY(footY, lhCap, "caption") + lhCap/2 - dot/2, W: dot, H: dot}, dot/2, L.accent, sdl.Color{})
	jlxText(r, config, "caption", jlxTruncate(config, "caption", jlxName()+" "+jlxVersion, rw-dot-m.gap), L.muted, rx+dot+m.gap, footY)

	// App grid on the right.
	gridX := card.X + railW + inset
	gridW := card.X + card.W - inset - gridX
	gridY := card.Y + inset
	headingW := jlxTextWidth(config, "heading", "Apps")
	jlxText(r, config, "heading", "Apps", L.ink, gridX, gridY)
	// Search and All apps sit at the right of the heading: every app on the
	// device is one press away, whatever page the Start grid is on.
	allLabel := uiT("All apps")
	allW := 2*m.pad + m.icon + m.gap + jlxTextWidthRaw(config, "label", allLabel)
	if allW > gridW/2 {
		allW = gridW / 2
	}
	allRect := sdl.Rect{X: gridX + gridW - allW, Y: gridY, W: allW, H: head - m.gap}
	jlxStartChip(r, config, L, "start:library", allRect, "apps", allLabel, func(c *Config) {
		jlx.startOpen = false
		jlxOpenLibrary(c)
	})
	apps := jlxDesktopApps(config)
	per := jlxStartPerPage()
	pages := (len(apps) + per - 1) / per
	if pages < 1 {
		pages = 1
	}
	jlx.startPage = jlxWrapIndex(jlx.startPage, pages)
	first := jlx.startPage * per
	tileW := (gridW - 3*m.gap) / 4
	turn := ""
	turnW := int32(0)
	if pages > 1 {
		turn = fmt.Sprintf("%d / %d", jlx.startPage+1, pages)
		turnW = jlxTextWidthRaw(config, "caption", turn)
	}
	// Search opens the same list with the keyboard ready. It takes the room
	// between the heading, the page turn and All apps; a panel too narrow for
	// all three keeps All apps and the window's own search field.
	searchLabel := uiT("Search")
	searchW := 2*m.pad + m.icon + m.gap + jlxTextWidthRaw(config, "label", searchLabel)
	if searchW > gridW/2 {
		searchW = gridW / 2
	}
	searchX := allRect.X - m.gap - searchW
	showSearch := searchX >= gridX+headingW+m.gap+turnW
	if showSearch {
		jlxStartChip(r, config, L, "start:search", sdl.Rect{X: searchX, Y: gridY, W: searchW, H: head - m.gap}, "search", searchLabel, func(c *Config) {
			jlxOpenSearch(c, "")
		})
	}
	if turn != "" {
		right := allRect.X - m.gap
		if showSearch {
			right = searchX - m.gap
		}
		if right-turnW >= gridX+headingW+m.gap/2 {
			jlxTextRaw(r, config, "caption", turn, L.muted, right-turnW, jlxMidY(gridY, head-m.gap, "caption"))
		}
	}
	ty := gridY + head
	for i := first; i < len(apps) && i < first+per; i++ {
		n := int32(i - first)
		col, row := n%4, n/4
		rect := sdl.Rect{X: gridX + col*(tileW+m.gap), Y: ty + row*(tileH+m.gap), W: tileW, H: tileH}
		jlxDrawStartApp(r, config, L, apps[i], fmt.Sprintf("start:app:%d", i), rect, iconSize)
	}

	// What is open, so a pad can reach any window from here: Menu, then Down.
	winY := ty + rows*tileH + (rows-1)*m.gap + m.gap
	jlxText(r, config, "caption", "OPEN WINDOWS", L.muted, gridX, winY)
	chipY := winY + lhCap + jlxS(4)
	// Only the windows on this workspace: the others are a Task view away.
	here := jlxWinsHereTopFirst()
	if len(here) == 0 {
		jlxText(r, config, "label", jlxTruncate(config, "label", "Nothing is open. Pick an app above.", gridW), L.muted, gridX, jlxMidY(chipY, chipH, "label"))
	}
	shown := 0
	for i := 0; i < len(here) && shown < 4; i++ {
		win := here[i]
		rect := sdl.Rect{X: gridX + int32(shown)*(tileW+m.gap), Y: chipY, W: tileW, H: chipH}
		id := fmt.Sprintf("start:win:%d", shown)
		if shown == 3 && len(here) > 4 {
			// The last chip stands for the rest: the switcher shows them all.
			// Its words are dropped before they are cut short.
			more := jlxMoreLabel(len(here) - 3)
			if jlxTextWidthRaw(config, "label", more) > tileW-2*m.pad-m.icon-m.gap {
				more = fmt.Sprintf("+%d", len(here)-3)
			}
			jlxStartChip(r, config, L, id, rect, "list", more, func(*Config) {
				jlx.startOpen = false
				jlxSwitcherOpen(0)
			})
		} else {
			jlxStartChip(r, config, L, id, rect, win.icon, win.title, func(*Config) {
				jlx.startOpen = false
				jlxWinActivate(win.id)
			})
		}
		shown++
	}

	actionsY := chipY + chipH + m.gap
	jlxText(r, config, "caption", "SYSTEM", L.muted, gridX, actionsY)
	actionsY += lhCap + jlxS(4)
	half := (gridW - m.gap) / 2
	jlxStartAction(r, config, L, "start:settings", "Settings", "settings", sdl.Rect{X: gridX, Y: actionsY, W: half, H: rowH})
	jlxStartAction(r, config, L, "start:theme", "Theme: "+jlxThemeLabel(jlxThemeName()), "palette", sdl.Rect{X: gridX + half + m.gap, Y: actionsY, W: half, H: rowH})
	jlxStartAction(r, config, L, "start:boot", "Start at boot: "+jlxBoolWord(jlx.state.Boot), "power", sdl.Rect{X: gridX, Y: actionsY + rowH + jlxS(4), W: half, H: rowH})
	jlxStartAction(r, config, L, "start:tasks", "Tasks", "cpu", sdl.Rect{X: gridX + half + m.gap, Y: actionsY + rowH + jlxS(4), W: half, H: rowH})
}

// jlxStartWindowAt is the window a "start:win:<n>" chip stands for.
func jlxStartWindowAt(id string) *jlxWindow {
	var n int
	if _, err := fmt.Sscanf(strings.TrimPrefix(id, "start:win:"), "%d", &n); err != nil || !strings.HasPrefix(id, "start:win:") {
		return nil
	}
	here := jlxWinsHereTopFirst()
	if n < 0 || n >= len(here) || (n == 3 && len(here) > 4) {
		return nil
	}
	return here[n]
}

// jlxStartRailRow draws one of the Start rail's text rows, with a frame
// while it has the focus. Its hit is added by the caller.
func jlxStartRailRow(r *sdl.Renderer, config *Config, L jlxPalette, id, label string, rect sdl.Rect) {
	if jlx.focusID == id {
		jlxPanel(r, rect, jlxS(9), sdl.Color{R: L.raised.R, G: L.raised.G, B: L.raised.B, A: 200}, L.accent)
	}
	jlxText(r, config, "body", jlxTruncate(config, "body", label, rect.W-2*jlxM().pad), L.ink, rect.X+jlxM().pad, jlxMidY(rect.Y, rect.H, "body"))
}

// jlxStartChip is a chip of the Start menu's row of open windows. Its label
// is content (a window's title, a count) and is drawn as written.
func jlxStartChip(r *sdl.Renderer, config *Config, L jlxPalette, id string, rect sdl.Rect, icon, label string, act func(*Config)) {
	m := jlxM()
	border := L.border
	if jlx.focusID == id {
		border = L.accent
	}
	jlxPanel(r, rect, m.radius, L.raised, border)
	iconDraw(r, icon, sdl.Rect{X: rect.X + m.pad, Y: rect.Y + (rect.H-m.icon)/2, W: m.icon, H: m.icon}, L.ink)
	textX := rect.X + m.pad + m.icon + m.gap
	room := rect.X + rect.W - m.pad - textX
	jlxTextRaw(r, config, "label", jlxTruncateRaw(config, "label", label, room), L.ink, textX, jlxMidY(rect.Y, rect.H, "label"))
	jlxAddHit(id, rect, true, act)
}

func jlxStartAction(r *sdl.Renderer, config *Config, L jlxPalette, id, label, icon string, rect sdl.Rect) {
	m := jlxM()
	border := L.border
	if jlx.focusID == id {
		border = L.accent
	}
	jlxPanel(r, rect, m.radius, L.raised, border)
	iconDraw(r, icon, sdl.Rect{X: rect.X + m.pad, Y: rect.Y + (rect.H-m.icon)/2, W: m.icon, H: m.icon}, L.muted)
	textX := rect.X + m.pad + m.icon + m.gap
	jlxText(r, config, "body", jlxTruncate(config, "body", label, rect.X+rect.W-m.pad-textX), L.ink, textX, jlxMidY(rect.Y, rect.H, "body"))
	jlxAddHit(id, rect, true, func(c *Config) {
		switch id {
		case "start:settings":
			jlx.startOpen = false
			jlxOpenSettings(c)
		case "start:tasks":
			jlx.startOpen = false
			jlxOpenTasks(c)
		case "start:boot":
			jlx.state.Boot = !jlx.state.Boot
			jlxSaveState()
			jlxNotice(jlxName()+" will open at boot: "+jlxBoolWord(jlx.state.Boot), false)
		case "start:theme":
			jlx.startOpen = false
			if jlxFixedSkin() {
				jlxNotice("Evergreen stays green. Open JukaLinux for other themes.", false)
			} else {
				jlxOpenThemes(c)
			}
		}
	})
}

func jlxCurrentName(config *Config) string {
	if u := jlxCurrentUser(config); u != nil {
		return u.Name
	}
	return jlxName()
}

func jlxDrawStartApp(r *sdl.Renderer, config *Config, L jlxPalette, app jlxApp, id string, rect sdl.Rect, iconSize int32) {
	m := jlxM()
	border := L.border
	if jlx.focusID == id {
		border = L.accent
	}
	jlxPanel(r, rect, jlxS(14), jlxMix(L.raised, L.accent, 0.06), border)
	jlxDrawAppIcon(r, app, sdl.Rect{X: rect.X + m.pad, Y: rect.Y + m.pad, W: iconSize, H: iconSize}, jlxIconInk(L))
	// A name too long for the tile is drawn a size smaller before it is cut.
	font, room := "label", rect.W-2*m.pad
	if jlxTextWidth(config, font, app.Name) > room {
		font = "caption"
	}
	jlxText(r, config, font, jlxTruncate(config, font, app.Name, room), L.ink, rect.X+m.pad, rect.Y+m.pad+iconSize+jlxS(4))
	jlxAddHit(id, rect, true, func(c *Config) {
		jlxLaunchApp(c, app)
	})
}

// ── Shelf menu ───────────────────────────────────────────────────────────

func jlxDrawTaskbarMenu(r *sdl.Renderer, config *Config, L jlxPalette) {
	m := jlxM()
	jlxAddHit("tbm:bg", sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}, false, func(*Config) {
		jlx.taskbarMenu = false
	})
	rowH := m.menuRowH
	w := jlxS(292)
	h := 2*m.pad + m.lineH[jlxRoleHeading] + m.gap + 7*rowH
	x := jlx.menuX - w/2
	y := jlx.menuY - h - m.pad
	inset := jlxTaskbarInset() + m.pad
	switch jlx.state.Taskbar {
	case "top":
		y = jlxTopBarH() + inset
	case "left":
		x = inset
	case "right":
		x = screenWidth - inset - w
	default:
		y = screenHeight - inset - h
	}
	x = jlxClamp(x, m.pad, screenWidth-w-m.pad)
	y = jlxClamp(y, m.pad, screenHeight-h-m.pad)
	card := sdl.Rect{X: x, Y: y, W: w, H: h}
	jlxPanel(r, sdl.Rect{X: x + jlxS(5), Y: y + jlxS(7), W: w, H: h}, jlxS(18), sdl.Color{R: 0, G: 0, B: 0, A: 110}, sdl.Color{})
	jlxPanel(r, card, jlxS(18), L.surface, L.border)
	jlxAddHit("tbm:card", card, false, nil)
	jlxText(r, config, "heading", "Taskbar", L.ink, x+2*m.pad, y+m.pad)

	rowY := y + m.pad + m.lineH[jlxRoleHeading] + m.gap
	for _, pos := range []string{"bottom", "top", "left", "right"} {
		p := pos
		id := "tbm:pos:" + p
		jlxTaskbarMenuRow(r, config, L, id, strings.Title(p), jlx.state.Taskbar == p, sdl.Rect{X: x + m.pad, Y: rowY, W: w - 2*m.pad, H: rowH})
		rowY += rowH
	}
	hide := "Hide taskbar"
	if jlx.state.Collapsed {
		hide = "Show taskbar"
	}
	jlxTaskbarMenuRow(r, config, L, "tbm:hide", hide, false, sdl.Rect{X: x + m.pad, Y: rowY, W: w - 2*m.pad, H: rowH})
	rowY += rowH
	jlxTaskbarMenuRow(r, config, L, "tbm:taskview", "Task view", false, sdl.Rect{X: x + m.pad, Y: rowY, W: w - 2*m.pad, H: rowH})
	rowY += rowH
	jlxTaskbarMenuRow(r, config, L, "tbm:settings", "Taskbar settings…", false, sdl.Rect{X: x + m.pad, Y: rowY, W: w - 2*m.pad, H: rowH})
}

func jlxTaskbarMenuRow(r *sdl.Renderer, config *Config, L jlxPalette, id, label string, checked bool, row sdl.Rect) {
	m := jlxM()
	rect := sdl.Rect{X: row.X, Y: row.Y + jlxS(2), W: row.W, H: row.H - jlxS(4)}
	focused := jlx.focusID == id
	fill, border := L.surface2, sdl.Color{}
	if focused {
		fill, border = L.raised, L.accent
	}
	jlxPanel(r, rect, jlxS(8), fill, border)
	if checked {
		iconDraw(r, "check", sdl.Rect{X: rect.X + m.pad, Y: rect.Y + (rect.H-m.icon)/2, W: m.icon, H: m.icon}, L.accent)
	}
	textX := rect.X + m.pad + m.icon + m.gap
	jlxText(r, config, "body", jlxTruncate(config, "body", label, rect.X+rect.W-m.pad-textX), L.ink, textX, jlxMidY(rect.Y, rect.H, "body"))
	jlxAddHit(id, rect, true, func(c *Config) {
		switch {
		case strings.HasPrefix(id, "tbm:pos:"):
			pos := strings.TrimPrefix(id, "tbm:pos:")
			jlx.state.Taskbar = pos
			jlxSaveState()
			jlx.taskbarMenu = false
			jlxNotice("Taskbar moved to the "+pos+" edge", false)
			PlayToggleSound()
		case id == "tbm:hide":
			jlx.state.Collapsed = !jlx.state.Collapsed
			jlxSaveState()
			jlx.taskbarMenu = false
			PlayToggleSound()
		case id == "tbm:taskview":
			jlx.taskbarMenu = false
			jlxTaskViewOpen()
		case id == "tbm:settings":
			jlx.taskbarMenu = false
			jlxOpenSettings(c)
		}
	})
}

// ── Settings ─────────────────────────────────────────────────────────────

// jlxButton is a button of setup and sign-in: the label role, centred.
func jlxButton(r *sdl.Renderer, config *Config, L jlxPalette, id string, rect sdl.Rect, label string, primary bool, act func(*Config)) {
	focused := jlx.focusID == id
	fill := L.raised
	ink := L.ink
	border := L.border
	if primary {
		fill = L.accent
		ink = jlxDarkInk
		border = L.accent
	}
	if focused {
		border = L.ink
	}
	jlxPanel(r, rect, jlxM().radius, fill, border)
	label = jlxTruncate(config, "label", label, rect.W-2*jlxM().pad)
	jlxCenterText(r, config, "label", label, ink, rect.X+rect.W/2, jlxMidY(rect.Y, rect.H, "label"))
	jlxAddHit(id, rect, true, act)
}

// jlxButtonW is the width a button needs for its label.
func jlxButtonW(config *Config, label string) int32 {
	w := jlxTextWidth(config, "label", label) + 4*jlxM().pad
	if min := jlxS(96); w < min {
		w = min
	}
	return w
}

func jlxNextTaskbar(pos string) string {
	switch pos {
	case "bottom":
		return "top"
	case "top":
		return "left"
	case "left":
		return "right"
	default:
		return "bottom"
	}
}

// jlxThemeApply makes a theme the look of the desktop. Setup keeps it on the
// account being made; everywhere else it goes on the current (or signing-in)
// user's record, so the choice survives a lock and a restart.
func jlxThemeApply(config *Config, theme string) {
	if jlxFixedSkin() {
		if jlx.screen != jlxScreenSetup {
			jlxNotice("Evergreen stays green. Open JukaLinux for other themes.", false)
		}
		return
	}
	theme = jlxNormalizeTheme(theme)
	if jlx.screen == jlxScreenSetup {
		jlx.setup.theme = theme
		PlayToggleSound()
		frameMarkDirty()
		return
	}
	u := jlxCurrentUser(config)
	if jlx.screen == jlxScreenLogin {
		u = jlxLoginUser()
	}
	if u == nil {
		return
	}
	if jlxNormalizeTheme(u.Theme) == theme {
		return
	}
	u.Theme = theme
	if err := jlxWriteUsers(jlx.paths, jlx.users); err != nil {
		jlxNotice("Could not save the theme: "+err.Error(), true)
	}
	PlayToggleSound()
	frameMarkDirty()
}

// jlxToggleTheme is the quick switch: F2, and the setup step's own button
// before a user has a record. It flips the two daytime looks and leaves a
// richer theme for the Themes window.
func jlxToggleTheme(config *Config) {
	next := "light"
	if jlxThemeName() == "light" {
		next = "dark"
	}
	jlxThemeApply(config, next)
}

// jlxThemeCycle walks jlxThemeOrder from the current look: the Themes
// window's menu item, and setup's Next theme button.
func jlxThemeCycle(config *Config) {
	idx := jlxThemeIndex(jlxThemeName())
	if idx < 0 {
		idx = 0
	}
	jlxThemeApply(config, jlxThemeOrder[(idx+1)%len(jlxThemeOrder)])
}

func jlxSetBlossomCursor(config *Config) {
	if config == nil {
		return
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	config.Variables.Custom[cursorPackKey] = cursorPackBlossom
	saveUserConfigDebounced(userConfigFromVariables(config))
	PlaySuccessSound()
}

// ── Confirm and notice ───────────────────────────────────────────────────

func jlxDrawConfirm(r *sdl.Renderer, config *Config, L jlxPalette) {
	m := jlxM()
	jlxSetColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 175})
	_ = r.FillRect(&sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight})
	jlxAddHit("confirm:cancel", sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}, false, func(*Config) {
		jlx.pendingApp = nil
	})
	app := jlx.pendingApp
	if app == nil {
		return
	}
	inset := 3 * m.pad
	lhBody := m.lineH[jlxRoleBody]
	w := jlxS(600)
	if w > screenWidth-2*m.pad {
		w = screenWidth - 2*m.pad
	}
	h := 2*inset + m.lineH[jlxRoleTitle] + m.gap + 3*(lhBody+jlxS(4)) + 2*m.gap + m.btnH
	x, y := (screenWidth-w)/2, (screenHeight-h)/2
	if y < m.pad {
		y = m.pad
	}
	jlxPanel(r, sdl.Rect{X: x, Y: y, W: w, H: h}, jlxS(20), L.surface, L.border)
	jlxAddHit("confirm:card", sdl.Rect{X: x, Y: y, W: w, H: h}, false, nil)
	tx, tw := x+inset, w-2*inset
	ty := y + inset
	// The app's name is content: the sentence around it is the interface's.
	jlxTextRaw(r, config, "title", jlxTruncateRaw(config, "title", uiT("Run")+" "+app.Name+"?", tw), L.ink, tx, ty)
	ty += m.lineH[jlxRoleTitle] + m.gap
	how := "This starts a program of its own, outside the desktop:"
	if app.Console {
		how = "This runs a program in a terminal window:"
	}
	jlxText(r, config, "body", jlxTruncate(config, "body", how, tw), L.muted, tx, ty)
	ty += lhBody + jlxS(4)
	jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", app.Exec, tw), L.ink, tx, ty)
	ty += lhBody + jlxS(4)
	jlxText(r, config, "body", jlxTruncate(config, "body", "Only run apps you trust.", tw), L.muted, tx, ty)
	by := y + h - inset - m.btnH
	cancelW := jlxButtonW(config, "Cancel")
	runW := jlxButtonW(config, "Run")
	jlxButton(r, config, L, "confirm:run", sdl.Rect{X: x + w - inset - cancelW - m.gap - runW, Y: by, W: runW, H: m.btnH}, "Run", true, func(c *Config) {
		jlxRunPendingApp(c)
	})
	jlxButton(r, config, L, "confirm:cancel2", sdl.Rect{X: x + w - inset - cancelW, Y: by, W: cancelW, H: m.btnH}, "Cancel", false, func(*Config) {
		jlx.pendingApp = nil
	})
}

func jlxDrawAvatar(r *sdl.Renderer, config *Config, L jlxPalette, rect sdl.Rect, name string) {
	jlxPanel(r, rect, rect.H/2, L.accent, L.accent2)
	initial := "J"
	for _, r := range name {
		initial = strings.ToUpper(string(r))
		break
	}
	// The letter in the largest role that fits the circle.
	role := "title"
	if jlxLineH(config, role) > rect.H {
		role = "body"
	}
	w := jlxTextWidthRaw(config, role, initial)
	jlxTextRaw(r, config, role, initial, jlxDarkInk, rect.X+(rect.W-w)/2, jlxMidY(rect.Y, rect.H, role))
}

// ── Wallpaper and notice ─────────────────────────────────────────────────

func jlxDrawWallpaper(r *sdl.Renderer, config *Config, L jlxPalette) {
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	// A shipped picture behind the desk when the theme or Settings asks for
	// one (jukalinux_wallpaper.go). High Contrast keeps its flat black field.
	if jlxThemeName() != "highcontrast" {
		if id := jlxWallpaperID(); id != "" {
			if tex := jlxWallpaperTexture(r, id); jlxDrawWallpaperPicture(r, tex, L) {
				return
			}
		}
	}
	for i := int32(0); i < 24; i++ {
		f := float64(i) / 23.0
		c := sdl.Color{
			R: uint8(float64(L.bg.R)*(1-f) + float64(L.bg2.R)*f),
			G: uint8(float64(L.bg.G)*(1-f) + float64(L.bg2.G)*f),
			B: uint8(float64(L.bg.B)*(1-f) + float64(L.bg2.B)*f),
			A: 255,
		}
		jlxSetColor(r, c)
		h := screenHeight/24 + 1
		_ = r.FillRect(&sdl.Rect{X: 0, Y: i * h, W: screenWidth, H: h})
	}
	// Home's two blooms: cyan behind the upper left, the logo's violet in the
	// lower right. The same glow texture as Home, so the desktop sits in the
	// app's light instead of on a flat slab. High Contrast leaves them out:
	// its job is the sharpest possible edge, not atmosphere.
	if jlxThemeName() != "highcontrast" {
		blob := screenHeight * 9 / 8
		if blob < screenWidth/2 {
			blob = screenWidth / 2
		}
		homeGlowBlob(r, sdl.Rect{X: -blob / 3, Y: -blob / 2, W: blob, H: blob}, L.accent, 42)
		homeGlowBlob(r, sdl.Rect{X: screenWidth - blob*2/3, Y: screenHeight - blob/2, W: blob, H: blob}, L.accent2, 36)
		// A very faint J in the corner, the logo's mark without its tile.
		glow := L.accent
		glow.A = 18
		mark := screenHeight * 58 / 100
		iconDraw(r, "juka", sdl.Rect{X: screenWidth - mark - screenWidth/32, Y: (screenHeight - mark) / 2, W: mark, H: mark}, glow)
		// Hairline diagonals keep the dark field from looking flat on an OLED.
		for i := int32(-2); i < 8; i++ {
			jlxSetColor(r, sdl.Color{R: L.accent.R, G: L.accent.G, B: L.accent.B, A: 7})
			_ = r.DrawLine(i*220, 0, i*220+360, screenHeight)
		}
	}
	// A brand rule the width of the panel at the very top, the same one the
	// shelf and an active window wear.
	jlxBrandRule(r, sdl.Rect{X: 0, Y: 0, W: screenWidth, H: 2}, L)
}

func jlxDrawNotice(r *sdl.Renderer, config *Config, L jlxPalette) {
	if jlx.notice == "" || time.Now().After(jlx.noticeUntil) {
		return
	}
	m := jlxM()
	c := L.ink
	if jlx.noticeBad {
		c = L.bad
	}
	const font = "body"
	h := m.lineH[jlxRoleBody] + 2*m.pad
	text := jlxTruncate(config, font, jlx.notice, screenWidth-8*m.pad)
	w := jlxTextWidth(config, font, text) + 4*m.pad
	if min := jlxS(260); w < min {
		w = min
	}
	if w > screenWidth-2*m.pad {
		w = screenWidth - 2*m.pad
	}
	x := (screenWidth - w) / 2
	y := screenHeight - h - 2*m.pad
	if jlx.screen == jlxScreenDesktop {
		area := jlxWorkArea()
		y = area.Y + area.H - h - m.pad
	}
	fill := L.surface
	fill.A = 255
	jlxPanel(r, sdl.Rect{X: x, Y: y, W: w, H: h}, jlxS(12), fill, L.border)
	jlxCenterText(r, config, font, text, c, screenWidth/2, jlxMidY(y, h, font))
}

// ── Render ───────────────────────────────────────────────────────────────

// jlxStoodDown reports whether something of JukaHub's has the whole panel
// and its input: a ringing alarm, the startup lock, the screensaver or the
// dock. They are drawn by JukaHub's own frame, so the desktop does not draw
// over them and the JukaHub window does not take the frame they are in.
func jlxStoodDown() bool {
	return alarmFiringActive() || bootLockOverlayUp() || ss.active || ambientIsActive()
}

// jlxCoversScene reports whether the desktop hides the whole JukaHub screen
// this frame: it is up, it is opaque, and no JukaHub window is taking the
// frame for its picture. The main loop does not paint the scene under it.
func jlxCoversScene() bool {
	return jlx.active && !jlx.view.capturing && !jlxStoodDown()
}

// jlxShutdown is the app quitting: what is open is written down, the
// terminals' commands are stopped, and the panel is the render target again
// for the goodbye card.
func jlxShutdown(r *sdl.Renderer) {
	jlxSessionSave(true)
	for _, w := range jlx.wins {
		if w.kind == jlxWinTerm && w.term != nil {
			jlxTermStop(w.term)
		}
		if w.kind == jlxWinBrowser {
			jlxBrowserStop(w)
		}
	}
	jlxWallpaperRelease()
	jlxCameraReleaseAll()
	jlxViewEnd(r)
	jlx.active = false
}

func jlxRender(r *sdl.Renderer, config *Config) {
	if !jlx.active || r == nil || jlxStoodDown() {
		return
	}
	jlx.renders++
	jlxMetricsRefresh(config)
	jlxResetHits()
	jlx.clipOn = false
	L := jlxPaletteNow()
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	_ = r.SetClipRect(nil)
	switch jlx.screen {
	case jlxScreenSetup:
		jlxDrawSetup(r, config, L)
	case jlxScreenLogin:
		jlxDrawLogin(r, config, L)
	case jlxScreenDesktop:
		// Bottom to top: icons, windows, the shelf, the keyboard, then the
		// menus. The hit map is built in the same order, so the topmost
		// thing under the pointer is the one a click reaches.
		jlxDrawDesktop(r, config, L)
		jlxDrawWindows(r, config, L)
		jlxDrawShelf(r, config, L)
		jlxDrawGlobalBar(r, config, L)
		if jlx.adjust.win != 0 {
			jlxDrawAdjust(r, config, L)
		}
		if jlx.kb.active && jlx.kb.target == "win" {
			jlxDrawWinKeyboard(r, config, L)
		}
		if jlx.startOpen {
			jlxDrawStart(r, config, L)
		}
		if jlx.taskbarMenu {
			jlxDrawTaskbarMenu(r, config, L)
		}
		if jlx.clockOpen {
			jlxDrawClock(r, config, L)
		}
		if jlx.switcher.open {
			jlxDrawSwitcher(r, config, L)
		}
		if jlx.taskView {
			jlxDrawTaskView(r, config, L)
		}
		// Banners are above the Task view so a job that finishes while the
		// overview is up is still seen; the center is above both, and its
		// backdrop covers the shelf, so no sliver of shelf shows through.
		jlxNotifyDrawBanners(r, config, L)
		if jlx.notifyPanel {
			jlxNotifyDrawPanel(r, config, L)
		}
		if jlx.controlCenter {
			jlxDrawControlCenter(r, config, L)
		}
		if jlx.menu.open {
			jlxDrawMenu(r, config, L)
		}
		if jlx.pendingApp != nil {
			jlxDrawConfirm(r, config, L)
		}
		// The rim's resize arrow follows the topmost hit, after every panel
		// and menu has added its own. A still pointer over an edge, or an
		// edge moving under it during a drag, keeps the right shape.
		jlxNoteResizeHover()
		// Privacy curtain: while screen sharing/streaming is on and the user
		// asked for it, cover the desktop so the shared screen shows nothing
		// private, with the streaming status on top.
		if jlx.state.PrivacyCurtain && castIsEnabled() {
			curtain := sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}
			jlxPanel(r, curtain, 0, sdl.Color{R: 0, G: 0, B: 0, A: 200}, sdl.Color{})
			jlxCenterText(r, config, "heading", "Privacy curtain", L.ink, screenWidth/2, screenHeight/2-jlxS(18))
			jlxCenterText(r, config, "label", "Screen sharing is on", L.muted, screenWidth/2, screenHeight/2+jlxS(12))
		}
	}
	if !jlx.notifyPanel {
		jlxDrawNotice(r, config, L)
		// JukaHub's own toasts — the battery, a finished download, a keyboard
		// plugged in — were drawn with its frame, which is under the desktop.
		// They are drawn again here, where they can be read. The notification
		// center is above them while it is open: a toast must not land on it.
		renderToast(r, config)
	}
	jlxFocusRepair()
}
