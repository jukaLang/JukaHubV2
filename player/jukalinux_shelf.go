package main

// jukalinux_shelf.go — the shelf (taskbar), the desktop icons and the list of
// apps behind both.
//
// The shelf holds the Start button, the pinned apps, whatever else is open,
// and the clock. An app with a window has a mark under its icon, a longer
// one while its window has the focus; pressing the icon brings the window
// forward, or minimizes it when it is already in front. Past eight icons the
// shelf turns into its rotating belt.

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// jlxBarSize is the shelf's thickness on whichever edge it sits.
	jlxBarSize = 60
	// jlxDefaultPins is the shelf of a user who has pinned nothing yet.
	jlxDefaultPins = "files,terminal,scene:Browser,store,settings"
	// The shelf shows its icons side by side up to jlxShelfRowMax; more than
	// that turn into a belt of jlxBeltSlots.
	jlxShelfRowMax = 8
	jlxBeltSlots   = 7
	// Room the clock and battery take from the icons, along the shelf.
	jlxTrayW = 136
	jlxTrayH = 40
)

// jlxProc is a program started from the desktop that runs on its own, with
// no window here. Tasks lists it and can stop it.
type jlxProc struct {
	key     string
	name    string
	cmd     *exec.Cmd
	started time.Time
	done    atomic.Bool
}

// jlxShelfItem is one icon on the shelf.
type jlxShelfItem struct {
	app     jlxApp
	key     string
	pinned  bool
	running bool
	active  bool
}

type jlxShelfGeom struct {
	horizontal bool
	bar        sdl.Rect
	start      sdl.Rect
	menu       sdl.Rect
}

// ── Apps ─────────────────────────────────────────────────────────────────

func jlxBuiltinApps(config *Config) []jlxApp {
	apps := []jlxApp{
		{Name: "Files", Icon: "files", Internal: "files", Builtin: true, Description: "Browse folders and open files"},
		{Name: "Terminal", Icon: "terminal", Internal: "terminal", Builtin: true, Description: "Run commands, several at once"},
		{Name: "Text Editor", Icon: "edit", Internal: "editor", Builtin: true, Description: "Write and change text files"},
		{Name: "Calculator", Icon: "calculator", Internal: "calc", Builtin: true, Description: "Quick sums"},
		{Name: "Tasks", Icon: "cpu", Internal: "tasks", Builtin: true, Description: "What is open and running"},
		{Name: "Store", Icon: "store", Internal: "store", Builtin: true, Description: "Install local apps"},
		{Name: "Settings", Icon: "settings", Internal: "settings", Builtin: true, Description: "JukaLinux settings"},
		{Name: "Camera", Icon: "camera", Internal: "camera", Builtin: true, Description: "Camera devices"},
	}
	addScene := func(name, icon, scene, desc string) {
		if config != nil && sceneIndexExact(config, scene) >= 0 {
			apps = append(apps, jlxApp{Name: name, Icon: icon, Scene: scene, Builtin: true, Description: desc})
		}
	}
	addScene("Browser", "browser", "Browser", "The JukaHub web browser")
	addScene("Notes", "text", "Notes", "Write on this device")
	addScene("Music", "music", "MusicPlayer", "Play your music")
	addScene("Games", "games", "Games", "Your game library")
	apps = append(apps, jlxApp{Name: "JukaHub", Icon: "juka", Internal: "juka", Builtin: true, Description: "JukaHub in a window"})
	return apps
}

// jlxAppKey names an app for the shelf's pins and for matching a window or a
// running program to its icon.
func jlxAppKey(app jlxApp) string {
	switch {
	case app.Internal != "":
		return app.Internal
	case app.Scene != "" && app.Builtin:
		return "scene:" + app.Scene
	case app.Path != "":
		return "file:" + app.Path
	}
	return "name:" + app.Name
}

// jlxAppInView reports whether the app is a JukaHub screen: all of those
// share the one JukaHub window.
func jlxAppInView(app jlxApp) bool {
	return app.Internal == "juka" || (app.Internal == "" && app.Scene != "")
}

// jlxAppState reports whether an app has something open, and whether that
// is the window with the focus.
func jlxAppState(config *Config, app jlxApp) (running, active bool) {
	if jlxAppInView(app) {
		v := jlxViewWindow()
		if v == nil {
			return false, false
		}
		if app.Scene != "" && sceneIndexExact(config, app.Scene) != currentSceneIndex {
			return false, false
		}
		return true, jlxActiveWindow() == v
	}
	key := jlxAppKey(app)
	focused := jlxActiveWindow()
	for _, w := range jlx.wins {
		if w.app != key {
			continue
		}
		running = true
		if w == focused {
			active = true
		}
	}
	if !running {
		for _, p := range jlx.procs {
			if p.key == key && !p.done.Load() {
				return true, false
			}
		}
	}
	return running, active
}

// jlxPins is the shelf's pinned apps, in order.
func jlxPins() []string {
	raw := strings.TrimSpace(jlx.state.Pins)
	if raw == "" {
		raw = jlxDefaultPins
	}
	if raw == "-" {
		return nil
	}
	var out []string
	for _, key := range strings.Split(raw, ",") {
		if key = strings.TrimSpace(key); key != "" {
			out = append(out, key)
		}
	}
	return out
}

func jlxIsPinned(key string) bool {
	for _, pin := range jlxPins() {
		if pin == key {
			return true
		}
	}
	return false
}

func jlxSetPinned(key string, on bool) {
	if strings.ContainsAny(key, ",\r\n") {
		jlxNotice("That app's file name has a comma in it, so it cannot be pinned.", true)
		return
	}
	var out []string
	for _, pin := range jlxPins() {
		if pin != key {
			out = append(out, pin)
		}
	}
	if on {
		out = append(out, key)
	}
	if len(out) == 0 {
		jlx.state.Pins = "-"
	} else {
		jlx.state.Pins = strings.Join(out, ",")
	}
	jlxSaveState()
	frameMarkDirty()
}

// jlxShelfItems is what the shelf shows: the pinned apps, then anything else
// that is open or running.
func jlxShelfItems(config *Config) []jlxShelfItem {
	byKey := map[string]jlxApp{}
	for _, app := range jlxDesktopApps(config) {
		byKey[jlxAppKey(app)] = app
	}
	seen := map[string]bool{}
	var items []jlxShelfItem
	viewShown := false
	add := func(key string, pinned bool) {
		app, ok := byKey[key]
		if !ok || seen[key] {
			return
		}
		seen[key] = true
		running, active := jlxAppState(config, app)
		if !pinned && !running {
			return
		}
		if running && jlxAppInView(app) {
			viewShown = true
		}
		items = append(items, jlxShelfItem{app: app, key: key, pinned: pinned, running: running, active: active})
	}
	for _, key := range jlxPins() {
		add(key, true)
	}
	for _, w := range jlx.wins {
		if w.kind != jlxWinView {
			add(w.app, false)
		}
	}
	// The JukaHub window is marked on the pinned app whose screen it shows,
	// or it gets JukaHub's own icon.
	if jlxViewWindow() != nil && !viewShown {
		add("juka", false)
	}
	for _, p := range jlx.procs {
		if !p.done.Load() {
			add(p.key, false)
		}
	}
	return items
}

// jlxShelfActivate is a press on a shelf icon: start the app, bring its
// window forward, or minimize the window that is already in front.
func jlxShelfActivate(config *Config, it jlxShelfItem) {
	if !it.running {
		jlxLaunchApp(config, it.app)
		return
	}
	if jlxAppInView(it.app) {
		v := jlxViewWindow()
		switch {
		case v == nil:
			jlxLaunchApp(config, it.app)
		case it.active:
			jlxWinMinimize(v)
		default:
			jlxWinActivate(v.id)
		}
		return
	}
	wins := jlxWinsOfApp(it.key)
	switch {
	case len(wins) == 0:
		// A program running on its own has no window to show: Tasks has it.
		jlxOpenTasks(config)
	case it.active:
		jlxWinMinimize(jlxActiveWindow())
	default:
		jlxWinActivate(wins[len(wins)-1].id)
	}
}

// jlxAppMenu is the menu of an app's icon, on the shelf or on the desktop.
func jlxAppMenu(config *Config, app jlxApp, x, y int32) {
	key := jlxAppKey(app)
	running, _ := jlxAppState(config, app)
	open := "Open"
	if running && (key == "files" || key == "terminal" || key == "editor" || key == "calc") {
		open = "New window"
	}
	items := []jlxMenuItem{{label: open, icon: "play", act: func(c *Config) { jlxLaunchApp(c, app) }}}
	if running {
		items = append(items, jlxMenuItem{label: "Close", icon: "close", act: func(c *Config) { jlxCloseApp(c, app) }})
	}
	if jlxIsPinned(key) {
		items = append(items, jlxMenuItem{label: "Unpin from the shelf", icon: "minus", act: func(*Config) { jlxSetPinned(key, false) }})
	} else {
		items = append(items, jlxMenuItem{label: "Pin to the shelf", icon: "plus", act: func(*Config) { jlxSetPinned(key, true) }})
	}
	jlxMenuOpen(app.Name, x, y, items)
}

// jlxCloseApp closes everything an app has open.
func jlxCloseApp(config *Config, app jlxApp) {
	if jlxAppInView(app) {
		jlxWinClose(jlxViewWindow(), config)
		return
	}
	key := jlxAppKey(app)
	for _, w := range jlxWinsOfApp(key) {
		jlxWinClose(w, config)
	}
	for _, p := range jlx.procs {
		if p.key == key {
			jlxProcStop(p)
		}
	}
}

func jlxLaunchApp(config *Config, app jlxApp) {
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	switch app.Internal {
	case "files":
		jlxOpenFiles(config, "")
	case "terminal":
		jlxOpenTerminal(config, "")
	case "editor":
		jlxOpenEditor(config, "")
	case "calc":
		jlxOpenCalc(config)
	case "tasks":
		jlxOpenTasks(config)
	case "store":
		jlxOpenStore(config)
	case "settings":
		jlxOpenSettings(config)
	case "camera":
		jlxOpenCamera(config)
	case "juka":
		jlxOpenView(config, "")
	}
	if app.Internal != "" {
		return
	}
	if app.Scene != "" {
		jlxOpenView(config, app.Scene)
		return
	}
	if app.Exec != "" {
		picked := app
		jlx.pendingApp = &picked
		return
	}
	jlxNotice("That app has no screen or program to open.", true)
}

// jlxRunPendingApp starts the program the confirmation card asked about. A
// console program gets a terminal window; any other starts on its own and
// is listed in Tasks. Either way the desktop stays up.
func jlxRunPendingApp(config *Config) {
	app := jlx.pendingApp
	jlx.pendingApp = nil
	if app == nil || app.Exec == "" {
		return
	}
	if app.Console {
		jlxOpenTerminalFor(config, *app)
		return
	}
	cmd := jlxExecCommand(app.Exec, app.Args...)
	if cmd == nil {
		jlxNotice("Could not prepare that program.", true)
		return
	}
	cmd.Dir = filepath.Dir(app.Exec)
	startDetached(cmd)
	if err := cmd.Start(); err != nil {
		jlxNotice("Could not start "+app.Name+": "+err.Error(), true)
		return
	}
	p := &jlxProc{key: jlxAppKey(*app), name: app.Name, cmd: cmd, started: time.Now()}
	// Finished programs leave the list when the next one starts.
	live := jlx.procs[:0]
	for _, old := range jlx.procs {
		if !old.done.Load() {
			live = append(live, old)
		}
	}
	jlx.procs = append(live, p)
	go func() {
		_ = cmd.Wait()
		p.done.Store(true)
		frameMarkDirty()
	}()
	jlxNotice(app.Name+" is running. Tasks lists it and can stop it.", false)
}

func jlxProcStop(p *jlxProc) {
	if p == nil || p.done.Load() || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	// The whole tree: startDetached made the program the leader of its own
	// group, and what it started must not outlive "End".
	_ = termKillTree(p.cmd)
}

// jlxExecCommand is a small seam: tests can inspect the command line
// without starting a process.
func jlxExecCommand(path string, args ...string) *exec.Cmd {
	return exec.Command(path, args...)
}

// ── Shelf ────────────────────────────────────────────────────────────────

func jlxShelfLayout() jlxShelfGeom {
	g := jlxShelfGeom{horizontal: true}
	switch jlx.state.Taskbar {
	case "top":
		g.bar = sdl.Rect{X: 0, Y: 0, W: screenWidth, H: jlxBarSize}
	case "left":
		g.horizontal = false
		g.bar = sdl.Rect{X: 0, Y: 0, W: jlxBarSize, H: screenHeight}
	case "right":
		g.horizontal = false
		g.bar = sdl.Rect{X: screenWidth - jlxBarSize, Y: 0, W: jlxBarSize, H: screenHeight}
	default:
		g.bar = sdl.Rect{X: 0, Y: screenHeight - jlxBarSize, W: screenWidth, H: jlxBarSize}
	}
	if g.horizontal {
		g.start = sdl.Rect{X: g.bar.X + 10, Y: g.bar.Y + 8, W: 44, H: 44}
		g.menu = sdl.Rect{X: g.bar.X + g.bar.W - 44, Y: g.bar.Y + 12, W: 36, H: 36}
	} else {
		g.start = sdl.Rect{X: g.bar.X + 8, Y: g.bar.Y + 10, W: 44, H: 44}
		g.menu = sdl.Rect{X: g.bar.X + 12, Y: g.bar.Y + g.bar.H - 44, W: 36, H: 36}
	}
	return g
}

// jlxTaskbarInset is the room the shelf takes from its edge of the screen.
func jlxTaskbarInset() int32 {
	if jlx.state.Collapsed {
		return 10
	}
	return jlxBarSize
}

func jlxOpenTaskbarMenu(x, y int32) {
	if jlx.screen != jlxScreenDesktop {
		return
	}
	jlx.taskbarMenu = true
	jlx.menu.open = false
	jlx.menuX, jlx.menuY = x, y
	jlxWinKeepFocus()
	jlxWinDropKeyboard()
	jlx.focusID = "tbm:pos:bottom"
	PlayToggleSound()
	frameMarkDirty()
}

func jlxRotateBelt(config *Config, delta int) {
	n := len(jlxShelfItems(config))
	if n == 0 {
		return
	}
	jlx.beltCenter = jlxWrapIndex(jlx.beltCenter+delta, n)
	jlx.focusID = fmt.Sprintf("tb:%d", jlx.beltCenter)
	jlx.navFocus = true
	PlayNavSound()
	frameMarkDirty()
}

// jlxShelfItemAt is the shelf item a "tb:<n>" hit stands for.
func jlxShelfItemAt(config *Config, id string) (jlxShelfItem, bool) {
	n, err := strconv.Atoi(strings.TrimPrefix(id, "tb:"))
	if err != nil || !strings.HasPrefix(id, "tb:") {
		return jlxShelfItem{}, false
	}
	items := jlxShelfItems(config)
	if n < 0 || n >= len(items) {
		return jlxShelfItem{}, false
	}
	return items[n], true
}

func jlxDrawShelf(r *sdl.Renderer, config *Config, L jlxPalette) {
	g := jlxShelfLayout()
	jlx.beltOn = false
	if jlx.state.Collapsed && !jlx.startOpen {
		jlxDrawCollapsedShelf(r, config, L)
		return
	}
	fill := L.surface
	fill.A = 255
	jlxPanel(r, g.bar, 0, fill, L.border)
	// A thin accent line on the inner edge, so the shelf reads as a shelf
	// even with a window right against it.
	var edge sdl.Rect
	switch jlx.state.Taskbar {
	case "top":
		edge = sdl.Rect{X: 0, Y: g.bar.Y + g.bar.H - 2, W: screenWidth, H: 2}
	case "left":
		edge = sdl.Rect{X: g.bar.X + g.bar.W - 2, Y: g.bar.Y, W: 2, H: g.bar.H}
	case "right":
		edge = sdl.Rect{X: g.bar.X, Y: g.bar.Y, W: 2, H: g.bar.H}
	default:
		edge = sdl.Rect{X: 0, Y: g.bar.Y, W: screenWidth, H: 2}
	}
	jlxSetColor(r, L.accent2)
	_ = r.FillRect(&edge)

	// The empty shelf is a click target for its own menu.
	jlxAddHit("tb:bg", g.bar, false, func(*Config) {
		jlxOpenTaskbarMenu(jlxPointer())
	})

	// Start button.
	if jlx.focusID == "tb:start" {
		ring := sdl.Rect{X: g.start.X - 3, Y: g.start.Y - 3, W: g.start.W + 6, H: g.start.H + 6}
		jlxPanel(r, ring, ring.W/2, L.ink, sdl.Color{})
	}
	jlxPanel(r, g.start, g.start.W/2, L.accent, L.accent)
	iconDraw(r, "grid", sdl.Rect{X: g.start.X + 11, Y: g.start.Y + 11, W: g.start.W - 22, H: g.start.H - 22}, sdl.Color{R: 6, G: 31, B: 20, A: 255})
	jlxAddHit("tb:start", g.start, true, func(c *Config) { jlxToggleStart(c) })

	jlxDrawShelfItems(r, config, L, g, jlxShelfItems(config))

	// Clock and battery in the tray.
	now := time.Now()
	if g.horizontal {
		right := g.menu.X - 10
		jlxRightText(r, config, "label", now.Format("15:04"), L.ink, right, g.bar.Y+9)
		jlxRightText(r, config, "caption", now.Format("Mon 2 Jan"), L.muted, right, g.bar.Y+32)
		if pct := getBatteryPercent(); pct >= 0 {
			jlxRightText(r, config, "label", fmt.Sprintf("%d%%", pct), L.muted, right-78, g.bar.Y+20)
		}
	} else {
		jlxCenterText(r, config, "label", now.Format("15:04"), L.ink, g.bar.X+g.bar.W/2, g.menu.Y-32)
	}

	// Shelf menu button.
	border := L.border
	if jlx.focusID == "tb:menu" {
		border = L.accent
	}
	jlxPanel(r, g.menu, 9, L.raised, border)
	cx, cy := g.menu.X+g.menu.W/2, g.menu.Y+g.menu.H/2
	jlxSetColor(r, L.muted)
	_ = r.DrawLine(cx-7, cy-2, cx, cy+5)
	_ = r.DrawLine(cx, cy+5, cx+7, cy-2)
	jlxAddHit("tb:menu", g.menu, true, func(*Config) {
		if jlx.taskbarMenu {
			jlx.taskbarMenu = false
		} else {
			jlxOpenTaskbarMenu(g.menu.X+g.menu.W/2, g.menu.Y)
		}
	})
}

func jlxDrawCollapsedShelf(r *sdl.Renderer, config *Config, L jlxPalette) {
	var strip, handle sdl.Rect
	horizontal := true
	switch jlx.state.Taskbar {
	case "top":
		strip = sdl.Rect{X: 0, Y: 0, W: screenWidth, H: 6}
		handle = sdl.Rect{X: screenWidth/2 - 60, Y: 6, W: 120, H: 26}
	case "left":
		horizontal = false
		strip = sdl.Rect{X: 0, Y: 0, W: 6, H: screenHeight}
		handle = sdl.Rect{X: 6, Y: screenHeight/2 - 36, W: 18, H: 72}
	case "right":
		horizontal = false
		strip = sdl.Rect{X: screenWidth - 6, Y: 0, W: 6, H: screenHeight}
		handle = sdl.Rect{X: screenWidth - 24, Y: screenHeight/2 - 36, W: 18, H: 72}
	default:
		strip = sdl.Rect{X: 0, Y: screenHeight - 6, W: screenWidth, H: 6}
		handle = sdl.Rect{X: screenWidth/2 - 60, Y: screenHeight - 32, W: 120, H: 26}
	}
	jlxSetColor(r, L.accent)
	_ = r.FillRect(&strip)
	border := L.border
	if jlx.focusID == "tb:handle" {
		border = L.accent
	}
	jlxPanel(r, handle, 9, L.raised, border)
	if horizontal {
		jlxCenterText(r, config, "caption", "JukaLinux", L.muted, handle.X+handle.W/2, handle.Y+(handle.H-jlxLineH(config, "caption"))/2)
	}
	jlxAddHit("tb:handle", handle, true, func(*Config) {
		jlx.state.Collapsed = false
		jlxSaveState()
		PlayToggleSound()
	})
}

// jlxDrawShelfItems lays the icons along the shelf between the Start button
// and the tray: side by side while they fit, as a rotating belt once there
// are too many. The belt's centre icon is the largest and the ones beside it
// step back; it wraps, so the first and last app sit next to each other.
func jlxDrawShelfItems(r *sdl.Renderer, config *Config, L jlxPalette, g jlxShelfGeom, items []jlxShelfItem) {
	if len(items) == 0 {
		return
	}
	const size, gap = 44, 6
	var from, to int32
	if g.horizontal {
		from = g.start.X + g.start.W + 12
		to = g.menu.X - jlxTrayW - 8
	} else {
		from = g.start.Y + g.start.H + 12
		to = g.menu.Y - jlxTrayH - 8
	}
	if to-from < size {
		return
	}
	place := func(pos, side int32) sdl.Rect {
		if g.horizontal {
			return sdl.Rect{X: pos, Y: g.bar.Y + (g.bar.H-side)/2, W: side, H: side}
		}
		return sdl.Rect{X: g.bar.X + (g.bar.W-side)/2, Y: pos, W: side, H: side}
	}
	capacity := int((to - from + gap) / (size + gap))
	if len(items) <= jlxShelfRowMax && len(items) <= capacity {
		for i, it := range items {
			jlxDrawShelfItem(r, L, it, fmt.Sprintf("tb:%d", i), place(from+int32(i)*(size+gap), size), g.horizontal)
		}
		return
	}
	jlx.beltOn = true
	slots := jlxBeltSlots
	for slots > 1 && int32(slots)*60 > to-from {
		slots -= 2
	}
	indices, offsets := jlxBeltWindow(len(items), jlx.beltCenter, slots)
	mid := from + (to-from)/2
	for i, idx := range indices {
		off := offsets[i]
		side := int32(size) - int32(jlxAbsInt(off))*5
		if side < 28 {
			side = 28
		}
		jlxDrawShelfItem(r, L, items[idx], fmt.Sprintf("tb:%d", idx), place(mid+int32(off)*60-side/2, side), g.horizontal)
	}
	// A hint that the belt turns: a short row of dots, not another control.
	jlxSetColor(r, L.border)
	for i := int32(0); i < 5; i++ {
		if g.horizontal {
			_ = r.FillRect(&sdl.Rect{X: mid - 20 + i*9, Y: g.bar.Y + g.bar.H - 5, W: 4, H: 2})
		} else {
			_ = r.FillRect(&sdl.Rect{X: g.bar.X + g.bar.W - 5, Y: mid - 20 + i*9, W: 2, H: 4})
		}
	}
}

func jlxDrawShelfItem(r *sdl.Renderer, L jlxPalette, it jlxShelfItem, id string, rect sdl.Rect, horizontal bool) {
	fill, border := L.surface2, L.border
	if it.active {
		fill, border = L.raised, L.accent2
	}
	if jlx.focusID == id {
		border = L.accent
	}
	jlxPanel(r, rect, 11, fill, border)
	pad := rect.W / 4
	iconDraw(r, jlxAppIcon(it.app), sdl.Rect{X: rect.X + pad, Y: rect.Y + pad, W: rect.W - 2*pad, H: rect.H - 2*pad}, L.ink)
	if it.running {
		// The mark of an open app; longer under the one in front.
		n := int32(10)
		if it.active {
			n = 22
		}
		jlxSetColor(r, L.accent)
		if horizontal {
			_ = r.FillRect(&sdl.Rect{X: rect.X + (rect.W-n)/2, Y: rect.Y + rect.H + 2, W: n, H: 3})
		} else {
			_ = r.FillRect(&sdl.Rect{X: rect.X - 5, Y: rect.Y + (rect.H-n)/2, W: 3, H: n})
		}
	}
	jlxAddHit(id, rect, true, func(c *Config) {
		jlxShelfActivate(c, it)
	})
}

// ── Desktop ──────────────────────────────────────────────────────────────

func jlxDrawDesktop(r *sdl.Renderer, config *Config, L jlxPalette) {
	jlxDrawWallpaper(r, config, L)
	area := jlxWorkArea()
	// A click on the bare desktop takes the focus from the windows.
	jlxAddHit("desk:bg", area, false, func(*Config) { jlxDesktopFocus() })

	// Icons fill columns from the left edge, top to bottom, the way a
	// desktop does; what does not fit is still in Start.
	const cellW, cellH = 104, 102
	rows := int((area.H - 28) / cellH)
	if rows < 1 {
		rows = 1
	}
	cols := int((area.W - 28) / cellW)
	if cols < 1 {
		cols = 1
	}
	for i, app := range jlxDesktopApps(config) {
		col, row := i/rows, i%rows
		if col >= cols {
			break
		}
		rect := sdl.Rect{X: area.X + 16 + int32(col)*cellW, Y: area.Y + 14 + int32(row)*cellH, W: cellW - 8, H: cellH - 6}
		jlxDrawDesktopApp(r, config, L, app, fmt.Sprintf("dapp:%d", i), rect)
	}
	if len(jlx.wins) == 0 && !jlx.startOpen && !jlx.taskbarMenu && !jlx.menu.open {
		hint := "A open  ·  L2 click, hold to drag  ·  R2 menu  ·  Menu start  ·  L1 R1 switch windows"
		jlxCenterText(r, config, "caption", jlxTruncate(config, "caption", hint, area.W-40), L.muted, area.X+area.W/2, area.Y+area.H-28)
	}
}

func jlxDrawDesktopApp(r *sdl.Renderer, config *Config, L jlxPalette, app jlxApp, id string, rect sdl.Rect) {
	tile := sdl.Rect{X: rect.X + (rect.W-60)/2, Y: rect.Y + 2, W: 60, H: 60}
	border := L.border
	if jlx.focusID == id {
		border = L.accent
	}
	jlxPanel(r, tile, 16, L.raised, border)
	iconDraw(r, jlxAppIcon(app), sdl.Rect{X: tile.X + 14, Y: tile.Y + 14, W: 32, H: 32}, L.ink)
	label := jlxTruncate(config, "label", app.Name, rect.W)
	jlxCenterText(r, config, "label", label, L.ink, rect.X+rect.W/2, rect.Y+68)
	jlxAddHit(id, rect, true, func(c *Config) {
		jlxLaunchApp(c, app)
	})
}

// jlxDesktopAppAt is the app a "dapp:<n>" hit stands for.
func jlxDesktopAppAt(config *Config, id string) (jlxApp, bool) {
	n, err := strconv.Atoi(strings.TrimPrefix(id, "dapp:"))
	if err != nil || !strings.HasPrefix(id, "dapp:") {
		return jlxApp{}, false
	}
	apps := jlxDesktopApps(config)
	if n < 0 || n >= len(apps) {
		return jlxApp{}, false
	}
	return apps[n], true
}
