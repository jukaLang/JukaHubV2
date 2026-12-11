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
//	jukalinux_wm.go     windows: the stack, moving, resizing, snapping
//	jukalinux_shelf.go  the shelf (taskbar), the desktop icons, the app list
//	jukalinux_input.go  pad, keyboard, mouse and stick routing
//	jukalinux_apps.go   Settings, Store, Camera, Calculator, Tasks
//	jukalinux_files.go  Files and the Text Editor
//	jukalinux_term.go   Terminal, and programs running in the background
//	jukalinux_view.go   JukaHub itself in a window
//	jukalinux_setup.go  first-run setup, sign-in, the on-screen keyboard
//	jukalinux_store.go  users, state and app files on disk
//
// The look is one step away from JukaHub: a dark green desktop, a Windows-like
// shelf and Start menu that can sit on any edge, and windows that are moved
// by their title bar. Blossom is set as the cursor pack when setup finishes.

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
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
	active  bool
	screen  jlxScreen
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
	beltCenter int
	beltOn     bool

	taskbarMenu bool
	menuX       int32
	menuY       int32

	installed []jlxApp
	store     []jlxApp

	notice      string
	noticeBad   bool
	noticeUntil time.Time

	pendingApp *jlxApp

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

	// Programs started from the desktop that are still running.
	procs []*jlxProc

	// The JukaHub window's picture and where it is on screen.
	view jlxView

	lastTick       time.Time
	triggerHeld    [2]bool
	startPageUntil time.Time
	scrollNext     time.Time
	hoverX         int32
	hoverY         int32
	// padPassed: the press of this button went to the JukaHub window, so its
	// release does too. guiDown/guiChord tell a lone Super tap from Super+key.
	padPassed [32]bool
	guiDown   bool
	guiChord  bool

	savedCursor vcursorState
}

// jlxVersion is the desktop's own version, shown in Start and Settings.
const jlxVersion = "0.2"

// jlx is the shell's main-thread state, like tb for the JukaHub Start menu.
var jlx jlxUI

// ── Colours and text ─────────────────────────────────────────────────────

type jlxPalette struct {
	bg, bg2, surface, surface2, raised, border sdl.Color
	ink, muted, accent, accent2, good, bad     sdl.Color
}

func jlxDarkPalette() jlxPalette {
	return jlxPalette{
		bg: sdl.Color{R: 5, G: 14, B: 11, A: 255}, bg2: sdl.Color{R: 9, G: 30, B: 22, A: 255},
		surface: sdl.Color{R: 14, G: 35, B: 27, A: 248}, surface2: sdl.Color{R: 20, G: 48, B: 37, A: 255},
		raised: sdl.Color{R: 27, G: 67, B: 51, A: 255}, border: sdl.Color{R: 44, G: 92, B: 74, A: 255},
		ink: sdl.Color{R: 235, G: 248, B: 240, A: 255}, muted: sdl.Color{R: 154, G: 185, B: 171, A: 255},
		accent: sdl.Color{R: 84, G: 227, B: 154, A: 255}, accent2: sdl.Color{R: 44, G: 179, B: 119, A: 255},
		good: sdl.Color{R: 99, G: 230, B: 164, A: 255}, bad: sdl.Color{R: 255, G: 123, B: 114, A: 255},
	}
}

func jlxLightPalette() jlxPalette {
	return jlxPalette{
		bg: sdl.Color{R: 237, G: 246, B: 240, A: 255}, bg2: sdl.Color{R: 218, G: 236, B: 225, A: 255},
		surface: sdl.Color{R: 255, G: 255, B: 255, A: 248}, surface2: sdl.Color{R: 242, G: 249, B: 245, A: 255},
		raised: sdl.Color{R: 225, G: 241, B: 232, A: 255}, border: sdl.Color{R: 190, G: 217, B: 201, A: 255},
		ink: sdl.Color{R: 16, G: 37, B: 27, A: 255}, muted: sdl.Color{R: 83, G: 112, B: 98, A: 255},
		accent: sdl.Color{R: 20, G: 143, B: 91, A: 255}, accent2: sdl.Color{R: 13, G: 106, B: 67, A: 255},
		good: sdl.Color{R: 26, G: 143, B: 88, A: 255}, bad: sdl.Color{R: 196, G: 57, B: 47, A: 255},
	}
}

func jlxThemeName() string {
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
	if jlxThemeName() == "light" {
		return jlxLightPalette()
	}
	return jlxDarkPalette()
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

// jlxFont resolves a font by name. "small", "medium" and "large" are the
// config's logical fonts, which setup and sign-in are laid out in; the rest
// are the design scale's roles (design.go), which windows use because a
// window has far less room than a full-screen card.
func jlxFont(config *Config, name string) *ttf.Font {
	if config == nil {
		return nil
	}
	switch name {
	case "title":
		return FontForRole(config, TypeTitle)
	case "heading":
		return FontForRole(config, TypeHeading)
	case "body":
		return FontForRole(config, TypeBody)
	case "label":
		return FontForRole(config, TypeLabel)
	case "caption":
		return FontForRole(config, TypeCaption)
	}
	f, _ := getCachedFont(config, name)
	return f
}

// jlxLineH is the height of one line of the named font.
func jlxLineH(config *Config, name string) int32 {
	f := jlxFont(config, name)
	if f == nil {
		return 0
	}
	return int32(f.Height())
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
	_, h := renderTextRaw(r, config, f, text, color, x, y)
	return h
}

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
	_, h := renderText(r, config, f, text, color, x, y)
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
		_, h := renderText(r, config, f, line, color, x, y)
		y += h + 4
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

func jlxTruncate(config *Config, name, text string, maxW int32) string {
	if maxW <= 0 || jlxTextWidth(config, name, text) <= maxW {
		return text
	}
	r := []rune(text)
	for len(r) > 1 {
		r = r[:len(r)-1]
		candidate := string(r) + "…"
		if jlxTextWidth(config, name, candidate) <= maxW {
			return candidate
		}
	}
	return "…"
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

func jlxHitAt(x, y int32) *jlxHit {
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
		return func(string) bool { return true }
	case jlx.pendingApp != nil:
		prefix = "confirm:"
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
	h, ok := jlxNavByID(jlx.focusID)
	if !ok || h.act == nil {
		return false
	}
	PlayActivateSound()
	h.act(config)
	return true
}

func jlxActivateHit(h *jlxHit, config *Config) bool {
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
	vcursor.active = true
	vcursor.dozing = false
	vcursor.x = math.Max(0, math.Min(float64(screenWidth-1), x))
	vcursor.y = math.Max(0, math.Min(float64(screenHeight-1), y))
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

func jlxOpen(config *Config, boot bool) {
	if config == nil {
		return
	}
	if jlx.active {
		return
	}
	tb.startOpen = false
	p := jlxDefaultPaths()
	st, stErr := jlxLoadState(p)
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
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	jlx.pendingApp = nil
	jlx.notice = ""
	jlx.drag = jlxDrag{}
	// A button held while the desktop opens was pressed in JukaHub: its
	// release is JukaHub's too.
	for i := range jlx.padPassed {
		jlx.padPassed[i] = true
	}
	jlx.savedCursor = vcursor
	vcursor.active = true
	vcursor.dozing = false
	vcursor.pressed = false
	if vcursor.placed {
		jlxSetCursor(vcursor.x, vcursor.y)
	} else {
		jlxSetCursor(float64(screenWidth)/2, float64(screenHeight)/2)
	}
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
		jlxNotice("Some JukaLinux data could not be read; defaults were used.", true)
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
	jlx.active = false
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	jlx.pendingApp = nil
	jlx.kb.active = false
	jlx.drag = jlxDrag{}
	jlx.triggerHeld = [2]bool{}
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
	jlxClose(config)
	showToast("JukaLinux is still in Start → Tools → JukaLinux", sdl.Color{R: 84, G: 227, B: 154, A: 255})
}

func jlxDesktopStart(config *Config) {
	jlx.screen = jlxScreenDesktop
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	jlx.kb.active = false
	jlx.pendingApp = nil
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
	// starts with an empty one.
	if id := jlxCurrentID(); id != jlx.winUser {
		jlxWinCloseAll()
		jlx.winUser = id
	}
	jlxRefreshApps()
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
	jlx.startOpen = false
	jlx.screen = jlxScreenDesktop
	jlxRefreshApps()
	jlxSetFocusDefault()
	jlxNotice("JukaLinux shell restarted", false)
	PlaySuccessSound()
}

func jlxSaveState() {
	if err := jlxWriteState(jlx.paths, jlx.state); err != nil {
		jlxNotice("Could not save JukaLinux settings: "+err.Error(), true)
	}
}

func jlxNotice(text string, bad bool) {
	jlx.notice = text
	jlx.noticeBad = bad
	jlx.noticeUntil = time.Now().Add(4 * time.Second)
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

func jlxSignOut(config *Config) {
	jlx.screen = jlxScreenLogin
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.kb.active = false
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

func jlxAppIcon(app jlxApp) string {
	if strings.TrimSpace(app.Icon) != "" {
		return app.Icon
	}
	return "apps"
}

func jlxRefreshApps() {
	jlx.installed = jlxInstalledApps(jlx.paths)
	jlx.store = jlxStoreApps(jlx.paths)
}

// ── Frame input ──────────────────────────────────────────────────────────

func jlxToggleStart(config *Config) {
	if jlx.screen == jlxScreenSetup || jlx.screen == jlxScreenLogin {
		return
	}
	if jlx.startOpen {
		jlx.startOpen = false
		PlayBackSound()
		return
	}
	jlx.taskbarMenu = false
	jlx.startOpen = true
	jlx.menu.open = false
	jlx.startPage = 0
	jlxWinKeepFocus()
	jlxWinDropKeyboard()
	jlx.focusID = "start:app:0"
	PlayToggleSound()
	frameMarkDirty()
}

func jlxStartPage(next bool) {
	apps := jlxDesktopApps(appConfig)
	pages := (len(apps) + jlxStartPerPage - 1) / jlxStartPerPage
	if pages <= 1 {
		return
	}
	if next {
		jlx.startPage = (jlx.startPage + 1) % pages
	} else {
		jlx.startPage = (jlx.startPage + pages - 1) % pages
	}
	jlx.focusID = fmt.Sprintf("start:app:%d", jlx.startPage*jlxStartPerPage)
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

const jlxStartPerPage = 8

func jlxDrawStart(r *sdl.Renderer, config *Config, L jlxPalette) {
	// Dismiss target under the sheet.
	jlxAddHit("start:bg", sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}, false, func(*Config) {
		jlx.startOpen = false
		PlayBackSound()
	})
	w, h := int32(860), int32(560)
	if w > screenWidth-24 {
		w = screenWidth - 24
	}
	x := (screenWidth - w) / 2
	y := (screenHeight - h) / 2
	if jlx.state.Taskbar == "bottom" {
		y -= 18
	}
	if y < 8 {
		y = 8
	}
	card := sdl.Rect{X: x, Y: y, W: w, H: h}
	shadow := sdl.Rect{X: x + 6, Y: y + 8, W: w, H: h}
	jlxPanel(r, shadow, 24, sdl.Color{R: 0, G: 0, B: 0, A: 100}, sdl.Color{})
	jlxPanel(r, card, 24, L.surface, L.border)
	// A click between the sheet's controls is not a click outside it.
	jlxAddHit("start:card", card, false, nil)

	railW := int32(238)
	rail := sdl.Rect{X: card.X, Y: card.Y, W: railW, H: card.H}
	jlxPanel(r, rail, 24, sdl.Color{R: L.accent2.R, G: L.accent2.G, B: L.accent2.B, A: 80}, sdl.Color{})
	jlxDrawAvatar(r, config, L, sdl.Rect{X: rail.X + 24, Y: rail.Y + 30, W: 64, H: 64}, jlxCurrentName(config))
	name := jlxTruncateRaw(config, "medium", jlxCurrentName(config), railW-40)
	jlxTextRaw(r, config, "medium", name, L.ink, rail.X+24, rail.Y+110)
	if u := jlxCurrentUser(config); u != nil {
		jlxTextRaw(r, config, "label", jlxTruncateRaw(config, "label", u.Email, railW-40), L.muted, rail.X+24, rail.Y+144)
	}
	jlxAddHit("start:adduser", sdl.Rect{X: rail.X + 18, Y: rail.Y + 180, W: railW - 36, H: 36}, true, func(c *Config) {
		jlxSetupStart(c, true)
	})
	jlxStartRailRow(r, config, L, "start:adduser", "+ Add user", rail.X+18, rail.Y+180, railW-36)

	railY := rail.Y + card.H - 172
	jlxAddHit("start:desktop", sdl.Rect{X: rail.X + 18, Y: railY, W: railW - 36, H: 36}, true, func(*Config) {
		jlx.startOpen = false
		jlxShowDesktop()
	})
	jlxStartRailRow(r, config, L, "start:desktop", "Show desktop", rail.X+18, railY, railW-36)
	jlxAddHit("start:lock", sdl.Rect{X: rail.X + 18, Y: railY + 40, W: railW - 36, H: 36}, true, func(c *Config) {
		jlx.startOpen = false
		jlxLock(c)
	})
	jlxStartRailRow(r, config, L, "start:lock", "Lock", rail.X+18, railY+40, railW-36)
	jlxAddHit("start:juka", sdl.Rect{X: rail.X + 18, Y: railY + 80, W: railW - 36, H: 36}, true, func(c *Config) {
		jlxSwitchToJukaHub(c)
	})
	jlxStartRailRow(r, config, L, "start:juka", "To JukaHub", rail.X+18, railY+80, railW-36)
	jlxText(r, config, "caption", "JukaLinux "+jlxVersion, L.muted, rail.X+24, rail.Y+card.H-30)

	// App grid on the right.
	gridX := card.X + railW + 28
	gridY := card.Y + 28
	jlxText(r, config, "large", "Apps", L.ink, gridX, gridY)
	apps := jlxDesktopApps(config)
	pages := (len(apps) + jlxStartPerPage - 1) / jlxStartPerPage
	if pages < 1 {
		pages = 1
	}
	jlx.startPage = jlxWrapIndex(jlx.startPage, pages)
	first := jlx.startPage * jlxStartPerPage
	tileW, tileH := int32(136), int32(104)
	gapX, gapY := int32(10), int32(10)
	if pages > 1 {
		jlxRightText(r, config, "label", fmt.Sprintf("Page %d of %d  ·  L1 R1", jlx.startPage+1, pages), L.muted, gridX+4*tileW+3*gapX, gridY+10)
	}
	for i := first; i < len(apps) && i < first+jlxStartPerPage; i++ {
		n := int32(i - first)
		col := n % 4
		row := n / 4
		tx := gridX + col*(tileW+gapX)
		ty := gridY + 46 + row*(tileH+gapY)
		jlxDrawStartApp(r, config, L, apps[i], fmt.Sprintf("start:app:%d", i), sdl.Rect{X: tx, Y: ty, W: tileW, H: tileH})
	}

	// What is open, so a pad can reach any window from here: Menu, then Down.
	winY := gridY + 46 + 2*(tileH+gapY) + 4
	jlxText(r, config, "caption", "OPEN WINDOWS", L.muted, gridX, winY)
	if len(jlx.wins) == 0 {
		jlxText(r, config, "label", "Nothing is open. Pick an app above.", L.muted, gridX, winY+26)
	}
	shown := 0
	for i := len(jlx.wins) - 1; i >= 0 && shown < 4; i-- {
		win := jlx.wins[i]
		rect := sdl.Rect{X: gridX + int32(shown)*(tileW+gapX), Y: winY + 22, W: tileW, H: 36}
		id := fmt.Sprintf("start:win:%d", shown)
		label := win.title
		if shown == 3 && len(jlx.wins) > 4 {
			// The last chip stands for the rest: Tasks lists them all.
			label = fmt.Sprintf("+%d more", len(jlx.wins)-3)
			jlxStartChip(r, config, L, id, rect, "list", label, func(c *Config) { jlxOpenTasks(c) })
		} else {
			jlxStartChip(r, config, L, id, rect, win.icon, label, func(*Config) {
				jlx.startOpen = false
				jlxWinActivate(win.id)
			})
		}
		shown++
	}

	actionsY := card.Y + card.H - 148
	jlxText(r, config, "caption", "SYSTEM", L.muted, gridX, actionsY)
	jlxStartAction(r, config, L, "start:settings", "Settings", "settings", gridX, actionsY+22)
	jlxStartAction(r, config, L, "start:boot", "Start at boot: "+jlxBoolWord(jlx.state.Boot), "power", gridX, actionsY+64)
	jlxStartAction(r, config, L, "start:theme", "Theme: "+strings.Title(jlxThemeName()), "palette", gridX+292, actionsY+22)
	jlxStartAction(r, config, L, "start:tasks", "Tasks", "cpu", gridX+292, actionsY+64)
}

// jlxStartRailRow draws one of the Start rail's text rows, with a frame
// while it has the focus. Its hit is added by the caller.
func jlxStartRailRow(r *sdl.Renderer, config *Config, L jlxPalette, id, label string, x, y, w int32) {
	if jlx.focusID == id {
		jlxPanel(r, sdl.Rect{X: x, Y: y, W: w, H: 36}, 9, sdl.Color{R: L.raised.R, G: L.raised.G, B: L.raised.B, A: 200}, L.accent)
	}
	jlxText(r, config, "body", label, L.ink, x+10, y+(36-jlxLineH(config, "body"))/2)
}

func jlxStartChip(r *sdl.Renderer, config *Config, L jlxPalette, id string, rect sdl.Rect, icon, label string, act func(*Config)) {
	border := L.border
	if jlx.focusID == id {
		border = L.accent
	}
	jlxPanel(r, rect, 10, L.raised, border)
	iconDraw(r, icon, sdl.Rect{X: rect.X + 8, Y: rect.Y + (rect.H-18)/2, W: 18, H: 18}, L.ink)
	jlxTextRaw(r, config, "label", jlxTruncateRaw(config, "label", label, rect.W-40), L.ink, rect.X+32, rect.Y+(rect.H-jlxLineH(config, "label"))/2)
	jlxAddHit(id, rect, true, act)
}

func jlxStartAction(r *sdl.Renderer, config *Config, L jlxPalette, id, label, icon string, x, y int32) {
	rect := sdl.Rect{X: x, Y: y, W: 282, H: 36}
	border := L.border
	if jlx.focusID == id {
		border = L.accent
	}
	jlxPanel(r, rect, 10, L.raised, border)
	iconDraw(r, icon, sdl.Rect{X: rect.X + 8, Y: rect.Y + 8, W: 20, H: 20}, L.muted)
	jlxText(r, config, "body", jlxTruncate(config, "body", label, rect.W-46), L.ink, rect.X+36, rect.Y+(rect.H-jlxLineH(config, "body"))/2)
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
			jlxNotice("JukaLinux will open at boot: "+jlxBoolWord(jlx.state.Boot), false)
		case "start:theme":
			jlxToggleTheme(c)
		}
	})
}

func jlxCurrentName(config *Config) string {
	if u := jlxCurrentUser(config); u != nil {
		return u.Name
	}
	return "JukaLinux"
}

func jlxDrawStartApp(r *sdl.Renderer, config *Config, L jlxPalette, app jlxApp, id string, rect sdl.Rect) {
	focused := jlx.focusID == id
	fill := L.raised
	jlxPanel(r, rect, 14, fill, func() sdl.Color {
		if focused {
			return L.accent
		}
		return L.border
	}())
	iconSize := int32(36)
	iconDraw(r, jlxAppIcon(app), sdl.Rect{X: rect.X + 14, Y: rect.Y + 14, W: iconSize, H: iconSize}, L.ink)
	jlxText(r, config, "small", jlxTruncate(config, "small", app.Name, rect.W-24), L.ink, rect.X+14, rect.Y+60)
	jlxAddHit(id, rect, true, func(c *Config) {
		jlxLaunchApp(c, app)
	})
}

// ── Shelf menu ───────────────────────────────────────────────────────────

func jlxDrawTaskbarMenu(r *sdl.Renderer, config *Config, L jlxPalette) {
	jlxAddHit("tbm:bg", sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}, false, func(*Config) {
		jlx.taskbarMenu = false
	})
	w, h := int32(292), int32(328)
	x := jlx.menuX - w/2
	y := jlx.menuY - h - 12
	if jlx.state.Taskbar == "bottom" {
		y = screenHeight - jlxTaskbarInset() - h - 12
	}
	if jlx.state.Taskbar == "top" {
		y = jlxTaskbarInset() + 12
	}
	if jlx.state.Taskbar == "left" {
		x = jlxTaskbarInset() + 12
	}
	if jlx.state.Taskbar == "right" {
		x = screenWidth - jlxTaskbarInset() - w - 12
	}
	x = jlxClamp(x, 12, screenWidth-w-12)
	y = jlxClamp(y, 12, screenHeight-h-12)
	card := sdl.Rect{X: x, Y: y, W: w, H: h}
	jlxPanel(r, sdl.Rect{X: x + 5, Y: y + 7, W: w, H: h}, 18, sdl.Color{R: 0, G: 0, B: 0, A: 110}, sdl.Color{})
	jlxPanel(r, card, 18, L.surface, L.border)
	jlxAddHit("tbm:card", card, false, nil)
	jlxText(r, config, "medium", "Taskbar", L.ink, x+18, y+14)
	jlxText(r, config, "small", "Left-click the shelf", L.muted, x+18, y+44)

	rowY := y + 90
	for _, pos := range []string{"bottom", "top", "left", "right"} {
		p := pos
		id := "tbm:pos:" + p
		jlxTaskbarMenuRow(r, config, L, id, strings.Title(p), jlx.state.Taskbar == p, x+12, rowY)
		rowY += 38
	}
	jlxTaskbarMenuRow(r, config, L, "tbm:hide", func() string {
		if jlx.state.Collapsed {
			return "Show taskbar"
		}
		return "Hide taskbar"
	}(), false, x+12, rowY)
	rowY += 38
	jlxTaskbarMenuRow(r, config, L, "tbm:settings", "Taskbar settings…", false, x+12, rowY)
}

func jlxTaskbarMenuRow(r *sdl.Renderer, config *Config, L jlxPalette, id, label string, checked bool, x, y int32) {
	rect := sdl.Rect{X: x, Y: y, W: 268, H: 32}
	focused := jlx.focusID == id
	jlxPanel(r, rect, 8, func() sdl.Color {
		if focused {
			return L.raised
		}
		return L.surface2
	}(), func() sdl.Color {
		if focused {
			return L.accent
		}
		return sdl.Color{}
	}())
	if checked {
		iconDraw(r, "check", sdl.Rect{X: rect.X + 8, Y: rect.Y + 7, W: 18, H: 18}, L.accent)
	}
	jlxText(r, config, "small", label, L.ink, rect.X+34, rect.Y+6)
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
		case id == "tbm:settings":
			jlx.taskbarMenu = false
			jlxOpenSettings(c)
		}
	})
}

// ── Settings ─────────────────────────────────────────────────────────────

func jlxButton(r *sdl.Renderer, config *Config, L jlxPalette, id string, rect sdl.Rect, label string, primary bool, act func(*Config)) {
	focused := jlx.focusID == id
	fill := L.raised
	ink := L.ink
	border := L.border
	if primary {
		fill = L.accent
		ink = sdl.Color{R: 4, G: 29, B: 18, A: 255}
		border = L.accent
	}
	if focused {
		border = L.ink
	}
	jlxPanel(r, rect, 10, fill, border)
	label = jlxTruncate(config, "small", label, rect.W-20)
	labelW := jlxTextWidth(config, "small", label)
	labelX := rect.X + (rect.W-labelW)/2
	if labelX < rect.X+12 {
		labelX = rect.X + 12
	}
	jlxText(r, config, "small", label, ink, labelX, rect.Y+8)
	jlxAddHit(id, rect, true, act)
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

func jlxToggleTheme(config *Config) {
	if jlx.screen == jlxScreenSetup {
		if jlxNormalizeTheme(jlx.setup.theme) == "dark" {
			jlx.setup.theme = "light"
		} else {
			jlx.setup.theme = "dark"
		}
		PlayToggleSound()
		return
	}
	u := jlxCurrentUser(config)
	if jlx.screen == jlxScreenLogin {
		u = jlxLoginUser()
	}
	if u == nil {
		return
	}
	if jlxNormalizeTheme(u.Theme) == "dark" {
		u.Theme = "light"
	} else {
		u.Theme = "dark"
	}
	if err := jlxWriteUsers(jlx.paths, jlx.users); err != nil {
		jlxNotice("Could not save the theme: "+err.Error(), true)
	}
	PlayToggleSound()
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
	jlxSetColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 175})
	_ = r.FillRect(&sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight})
	jlxAddHit("confirm:cancel", sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}, false, func(*Config) {
		jlx.pendingApp = nil
	})
	w, h := int32(600), int32(250)
	x, y := (screenWidth-w)/2, (screenHeight-h)/2
	jlxPanel(r, sdl.Rect{X: x, Y: y, W: w, H: h}, 20, L.surface, L.border)
	jlxAddHit("confirm:card", sdl.Rect{X: x, Y: y, W: w, H: h}, false, nil)
	app := jlx.pendingApp
	if app == nil {
		return
	}
	jlxText(r, config, "large", "Run "+jlxTruncate(config, "large", app.Name, w-56)+"?", L.ink, x+28, y+24)
	how := "This starts a program of its own, outside the desktop:"
	if app.Console {
		how = "This runs a program in a terminal window:"
	}
	jlxText(r, config, "small", how, L.muted, x+28, y+74)
	jlxTextRaw(r, config, "small", jlxTruncateRaw(config, "small", app.Exec, w-56), L.ink, x+28, y+100)
	jlxText(r, config, "small", "Only run apps you trust.", L.muted, x+28, y+130)
	jlxButton(r, config, L, "confirm:run", sdl.Rect{X: x + w - 238, Y: y + h - 60, W: 100, H: 36}, "Run", true, func(c *Config) {
		jlxRunPendingApp(c)
	})
	jlxButton(r, config, L, "confirm:cancel2", sdl.Rect{X: x + w - 128, Y: y + h - 60, W: 100, H: 36}, "Cancel", false, func(*Config) {
		jlx.pendingApp = nil
	})
}

func jlxDrawAvatar(r *sdl.Renderer, config *Config, L jlxPalette, rect sdl.Rect, name string) {
	jlxPanel(r, rect, rect.H/2, L.accent, L.accent)
	initial := "J"
	for _, r := range name {
		initial = strings.ToUpper(string(r))
		break
	}
	font := jlxFont(config, "large")
	yText := rect.Y + rect.H/2
	if font != nil {
		yText -= int32(font.Height()) / 2
	}
	jlxCenterText(r, config, "large", initial, sdl.Color{R: 4, G: 29, B: 18, A: 255}, rect.X+rect.W/2, yText)
}

// ── Wallpaper and notice ─────────────────────────────────────────────────

func jlxDrawWallpaper(r *sdl.Renderer, config *Config, L jlxPalette) {
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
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
	// A very faint mark in the corner, like a desktop watermark.
	glow := L.accent
	glow.A = 18
	iconDraw(r, "juka", sdl.Rect{X: screenWidth - 460, Y: 110, W: 420, H: 420}, glow)
	// Diagonals keep the dark field from looking flat on an OLED.
	for i := int32(-2); i < 8; i++ {
		jlxSetColor(r, sdl.Color{R: L.accent.R, G: L.accent.G, B: L.accent.B, A: 10})
		_ = r.DrawLine(i*220, 0, i*220+360, screenHeight)
	}
}

func jlxDrawNotice(r *sdl.Renderer, config *Config, L jlxPalette) {
	if jlx.notice == "" || time.Now().After(jlx.noticeUntil) {
		return
	}
	c := L.ink
	if jlx.noticeBad {
		c = L.bad
	}
	font := "small"
	if jlx.screen == jlxScreenDesktop {
		font = "body"
	}
	text := jlxTruncate(config, font, jlx.notice, screenWidth-160)
	w := jlxTextWidth(config, font, text) + 36
	if w < 260 {
		w = 260
	}
	x := (screenWidth - w) / 2
	y := screenHeight - 60
	if jlx.screen == jlxScreenDesktop {
		area := jlxWorkArea()
		y = area.Y + area.H - 52
	}
	fill := L.surface
	fill.A = 255
	jlxPanel(r, sdl.Rect{X: x, Y: y, W: w, H: 38}, 12, fill, L.border)
	jlxCenterText(r, config, font, text, c, screenWidth/2, y+(38-jlxLineH(config, font))/2)
}

// ── Render ───────────────────────────────────────────────────────────────

// jlxStoodDown reports whether something of JukaHub's has the whole panel
// and its input: a ringing alarm, the startup lock, the screensaver or the
// dock. They are drawn by JukaHub's own frame, so the desktop does not draw
// over them and the JukaHub window does not take the frame they are in.
func jlxStoodDown() bool {
	return alarmFiringActive() || bootLockOverlayUp() || ss.active || ambientIsActive()
}

// jlxShutdown is the app quitting: the terminals' commands are stopped, and
// the panel is the render target again for the goodbye card.
func jlxShutdown(r *sdl.Renderer) {
	for _, w := range jlx.wins {
		if w.kind == jlxWinTerm && w.term != nil {
			jlxTermStop(w.term)
		}
	}
	jlxViewEnd(r)
	jlx.active = false
}

func jlxRender(r *sdl.Renderer, config *Config) {
	if !jlx.active || r == nil || jlxStoodDown() {
		return
	}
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
		if jlx.kb.active && jlx.kb.target == "win" {
			jlxDrawWinKeyboard(r, config, L)
		}
		if jlx.startOpen {
			jlxDrawStart(r, config, L)
		}
		if jlx.taskbarMenu {
			jlxDrawTaskbarMenu(r, config, L)
		}
		if jlx.menu.open {
			jlxDrawMenu(r, config, L)
		}
		if jlx.pendingApp != nil {
			jlxDrawConfirm(r, config, L)
		}
	}
	jlxDrawNotice(r, config, L)
	jlxFocusRepair()
}
