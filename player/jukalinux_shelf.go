package main

// jukalinux_shelf.go — the shelf (taskbar), the desktop icons and the list of
// apps behind both.
//
// The shelf holds the Start button, the pinned apps, whatever else is open,
// and the tray: Wi-Fi, the battery and the clock. An app with a window has a
// mark under its icon, a longer one while its window has the focus; pressing
// the icon brings the window forward, or minimizes it when it is already in
// front. Past eight icons the shelf turns into its rotating belt.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// jlxDefaultPins is the shelf of a user who has pinned nothing yet.
	jlxDefaultPins = "files,terminal,browser,store,settings"
	// The shelf shows its icons side by side up to jlxShelfRowMax; more than
	// that turn into a belt of jlxBeltSlots.
	jlxShelfRowMax = 8
	jlxBeltSlots   = 7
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

// jlxShelfItem is one icon on the shelf. A task entry stands for one open
// window (win is its id and title its name); an app icon has win 0.
type jlxShelfItem struct {
	app     jlxApp
	key     string
	pinned  bool
	running bool
	active  bool
	// place is where the app's front window sits, for the shelf's mark.
	place int
	win   int
	title string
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
		{Name: "Package Manager", Icon: "apps", Internal: "installer", Builtin: true, Description: "Install and run Linux apps (LibreOffice, Notepad++)"},
		{Name: "Packages", Icon: "packages", Internal: "packages", Builtin: true, Description: "Install Ubuntu packages (apt)"},
		{Name: "Search", Icon: "search", Internal: "search", Builtin: true, Description: "Find every app on the device"},
		{Name: "Help", Icon: "help", Internal: "help", Builtin: true, Description: "What the buttons and keys do here"},
		{Name: "Settings", Icon: "settings", Internal: "settings", Builtin: true, Description: "Desktop settings"},
		{Name: "Browser", Icon: "browser", Internal: "browser", Builtin: true, Description: "Browse the web in a window"},
		{Name: "Clock", Icon: "clock", Internal: "clock", Builtin: true, Description: "A live clock and focus timer"},
	}
	// Evergreen is a fixed green skin: a theme picker there could only
	// promise a look the mode does not keep, so it is left out.
	if !jlxFixedSkin() {
		apps = append(apps, jlxApp{Name: "Themes", Icon: "palette", Internal: "themes", Builtin: true, Description: "Pick the look of the desktop"})
	}
	apps = append(apps,
		jlxApp{Name: "Wallpapers", Icon: "photo", Internal: "wallpapers", Builtin: true, Description: "Pick a desktop background"},
		jlxApp{Name: "Camera", Icon: "camera", Internal: "camera", Builtin: true, Description: "Camera devices"},
		jlxApp{Name: "Antivirus", Icon: "antivirus", Scene: antivirusSceneName, Builtin: true, Description: "Scan for viruses and update definitions"},
	)
	addScene := func(name, icon, scene, desc string) {
		if config != nil && sceneIndexExact(config, scene) >= 0 {
			apps = append(apps, jlxApp{Name: name, Icon: icon, Scene: scene, Builtin: true, Description: desc})
		}
	}
	addScene("Notes", "text", "Notes", "Write on this device")
	addScene("Music", "music", "MusicPlayer", "Play your music")
	addScene("Games", "games", "Games", "Your game library")
	addScene("Recordings", "video", "Recordings", "Gameplay videos and captures")
	addScene("Screenshots", "image", captureOrganizerSceneName, "Screenshots by game")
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
		if v == nil || v.workspace != jlx.workspace {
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
		if w.app != key || w.workspace != jlx.workspace {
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

// jlxAppPlace is where an app's front window sits: the focused one when it
// has the focus, else the top one on this workspace. A program with no
// window, or an empty shelf item, is normal.
func jlxAppPlace(app jlxApp) int {
	if jlxAppInView(app) {
		if v := jlxViewWindow(); v != nil && v.workspace == jlx.workspace {
			return v.place
		}
		return jlxPlaceNormal
	}
	key := jlxAppKey(app)
	focused := jlxActiveWindow()
	place := jlxPlaceNormal
	for _, w := range jlx.wins {
		if w.app != key || w.workspace != jlx.workspace {
			continue
		}
		if w == focused {
			return w.place
		}
		place = w.place
	}
	return place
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
			// Older desktops pinned the JukaHub Browser scene. The pin now
			// opens JukaLinux's own Browser window, so old state files keep
			// their place on the shelf without losing the icon.
			if key == "scene:Browser" {
				key = "browser"
			}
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
	for _, app := range jlxAllApps(config) {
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
		items = append(items, jlxShelfItem{app: app, key: key, pinned: pinned, running: running, active: active, place: jlxAppPlace(app)})
	}
	for _, key := range jlxPins() {
		add(key, true)
	}
	for _, w := range jlxWinsHere() {
		if w.kind != jlxWinView {
			add(w.app, false)
		}
	}
	// The JukaHub window is marked on the pinned app whose screen it shows,
	// or it gets JukaHub's own icon.
	if v := jlxViewWindow(); v != nil && v.workspace == jlx.workspace && !viewShown {
		add("juka", false)
	}
	for _, p := range jlx.procs {
		if !p.done.Load() {
			add(p.key, false)
		}
	}
	// One task entry per open window on this workspace, most recently used
	// first: the pointer's taskbar buttons. They come and go with the windows
	// (_shelfTasks).
	active := jlxActiveWindow()
	for _, w := range jlxWinsHereTopFirst() {
		items = append(items, jlxShelfItem{
			app:     jlxShelfTaskAppIn(byKey, w),
			key:     fmt.Sprintf("win:%d", w.id),
			running: true,
			active:  active == w,
			place:   w.place,
			win:     w.id,
			title:   w.title,
		})
	}
	return items
}

// jlxShelfTaskAppIn is jlxShelfTaskApp against a catalogue already built for
// this frame, so a shelf with several open windows does not rebuild the app
// list once per task entry.
func jlxShelfTaskAppIn(byKey map[string]jlxApp, w *jlxWindow) jlxApp {
	if app, ok := byKey[w.app]; ok {
		return app
	}
	if w.kind == jlxWinView {
		if app, ok := byKey["juka"]; ok {
			return app
		}
	}
	icon := w.icon
	if icon == "" {
		icon = "grid"
	}
	return jlxApp{Name: w.title, Icon: icon, Internal: w.app, Builtin: true}
}

// jlxShelfActivate is a press on a shelf icon: start the app, bring its
// window forward, or minimize the window that is already in front. A task
// entry does the same for its own window: it comes forward (restored from
// minimized), or the focused one is minimized.
func jlxShelfActivate(config *Config, it jlxShelfItem) {
	if it.win != 0 {
		w := jlxWinByID(it.win)
		if w == nil {
			return
		}
		if jlxActiveWindow() == w {
			jlxWinMinimize(w)
		} else {
			jlxWinActivate(w.id)
		}
		return
	}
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

// jlxOpenApp is what a list's "Open" does: a running app's window comes
// forward, and only an app with nothing open starts. A list must not leave a
// second copy of a window the user already has.
func jlxOpenApp(config *Config, app jlxApp) {
	if running, _ := jlxAppState(config, app); running {
		if jlxAppInView(app) {
			if v := jlxViewWindow(); v != nil {
				jlxWinActivate(v.id)
				return
			}
		} else if wins := jlxWinsOfApp(jlxAppKey(app)); len(wins) > 0 {
			jlxWinActivate(wins[len(wins)-1].id)
			return
		}
		// A program running on its own has no window to show.
		jlxOpenTasks(config)
		return
	}
	jlxLaunchApp(config, app)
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
	case "installer":
		jlxOpenInstaller(config)
	case "packages":
		jlxOpenView(config, "")
		linuxPkgOpenScreen(config)
	case "search":
		jlxOpenSearch(config, "")
	case "help":
		jlxOpenHelp(config)
	case "settings":
		jlxOpenSettings(config)
	case "themes":
		jlxOpenThemes(config)
	case "wallpapers":
		jlxOpenWallpapers(config)
	case "camera":
		jlxOpenCamera(config)
	case "juka":
		jlxOpenView(config, "")
	case "library":
		jlxOpenLibrary(config)
	case "browser":
		jlxOpenBrowser(config)
	case "clock":
		jlxOpenClockApp(config)
	}
	if app.Internal != "" {
		return
	}
	if app.Package != "" {
		jlxPkgRunInWindow(config, app.Package)
		return
	}
	if app.Scene != "" {
		jlxOpenView(config, app.Scene)
		return
	}
	if app.External {
		jlxLaunchExternal(config, app)
		return
	}
	if app.Exec != "" {
		picked := app
		jlx.pendingApp = &picked
		jlx.focusID = "confirm:run"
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
	if app.Package != "" {
		jlxPkgRunInWindow(config, app.Package)
		return
	}
	if app.Console {
		if _, err := jlxLookPath(app.Exec); err != nil {
			jlxNotice(app.Name+" needs "+app.Exec+" on this device.", true)
			return
		}
		jlxOpenTerminalFor(config, *app)
		return
	}
	if _, err := jlxLookPath(app.Exec); err != nil {
		jlxNotice(app.Name+" needs "+app.Exec+" on this device.", true)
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
	jlxAddProc(*app, cmd)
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
var jlxExecCommand = func(path string, args ...string) *exec.Cmd {
	return exec.Command(path, args...)
}

// ── Shelf ────────────────────────────────────────────────────────────────

func jlxShelfLayout() jlxShelfGeom {
	m := jlxM()
	bar := m.bar
	top := jlxTopBarH()
	g := jlxShelfGeom{horizontal: true}
	switch jlx.state.Taskbar {
	case "top":
		g.bar = sdl.Rect{X: 0, Y: top, W: screenWidth, H: bar}
	case "left":
		g.horizontal = false
		g.bar = sdl.Rect{X: 0, Y: top, W: bar, H: screenHeight - top}
	case "right":
		g.horizontal = false
		g.bar = sdl.Rect{X: screenWidth - bar, Y: top, W: bar, H: screenHeight - top}
	default:
		g.bar = sdl.Rect{X: 0, Y: screenHeight - bar, W: screenWidth, H: bar}
	}
	btn := m.shelfBtn
	chev := btn * 4 / 5
	edge := (bar - btn) / 2
	if g.horizontal {
		g.start = sdl.Rect{X: g.bar.X + m.pad, Y: g.bar.Y + edge, W: btn, H: btn}
		g.menu = sdl.Rect{X: g.bar.X + g.bar.W - m.pad - chev, Y: g.bar.Y + (bar-chev)/2, W: chev, H: chev}
	} else {
		g.start = sdl.Rect{X: g.bar.X + edge, Y: g.bar.Y + m.pad, W: btn, H: btn}
		g.menu = sdl.Rect{X: g.bar.X + (bar-chev)/2, Y: g.bar.Y + g.bar.H - m.pad - chev, W: chev, H: chev}
	}
	return g
}

// jlxTaskbarInset is the room the shelf takes from its edge of the screen.
func jlxTaskbarInset() int32 {
	if jlx.state.Collapsed {
		return jlxS(10)
	}
	return jlxM().bar
}

func jlxOpenTaskbarMenu(x, y int32) {
	if jlx.screen != jlxScreenDesktop {
		return
	}
	jlx.taskbarMenu = true
	jlx.menu.open = false
	jlx.notifyPanel = false
	jlx.controlCenter = false
	jlx.switcher.open = false
	jlx.menuX, jlx.menuY = x, y
	jlxWinKeepFocus()
	jlxWinDropKeyboard()
	jlx.focusID = "tbm:pos:bottom"
	jlx.navFocus = true
	PlayToggleSound()
	frameMarkDirty()
}

// jlxOpenDesktopMenu is the bare desktop's own menu: a right click on the
// desktop, not on the shelf. It is the pointer's menu; the pad reaches the
// same actions through Start and the apps themselves.
func jlxOpenDesktopMenu(x, y int32) {
	if jlx.screen != jlxScreenDesktop {
		return
	}
	items := []jlxMenuItem{
		{label: "New terminal", icon: "terminal", key: "Ctrl+Alt+T", act: func(c *Config) { jlxOpenTerminal(c, "") }},
		{label: "New browser window", icon: "browser", act: func(c *Config) { jlxOpenBrowser(c) }},
		{label: "Files", icon: "files", act: func(c *Config) { jlxOpenFiles(c, "") }},
		{label: "Home", icon: "files", act: func(c *Config) { jlxOpenFiles(c, jlxUserHome(jlx.paths, jlxCurrentID())) }},
		{label: "Documents", icon: "files", act: func(c *Config) { jlxOpenFiles(c, filepath.Join(jlxUserHome(jlx.paths, jlxCurrentID()), "Documents")) }},
		{label: "Downloads", icon: "files", act: func(c *Config) { jlxOpenFiles(c, filepath.Join(jlxUserHome(jlx.paths, jlxCurrentID()), "Downloads")) }},
		{label: "Trash", icon: "files", act: func(c *Config) {
			jlxOpenFiles(c, filepath.Join(jlxUserHome(jlx.paths, jlxCurrentID()), ".local", "share", "Trash", "files"))
		}},
		{label: "Empty Trash", icon: "cleanup", act: func(c *Config) { jlxEmptyTrash() }},
		{label: "Quick play (15 min)", icon: "continue", act: func(c *Config) { jlxQuickPlay() }},
		{label: "Next theme", icon: "palette", act: func(c *Config) {
			if jlxFixedSkin() {
				jlxNotice("Evergreen stays green. Open JukaLinux for other themes.", false)
				return
			}
			jlxThemeCycle(c)
		}},
		{label: "Next wallpaper", icon: "photo", act: func(*Config) { jlxWallpaperCycle() }},
		{label: "Desktop settings", icon: "settings", act: func(c *Config) { jlxOpenSettings(c) }},
		{label: "Help", icon: "help", act: func(c *Config) { jlxOpenHelp(c) }},
		{label: "Mission Control", icon: "grid", key: "Super+Tab", act: func(*Config) { jlxTaskViewOpen() }},
		{label: "Show desktop", icon: "grid", key: "Super+D", act: func(*Config) { jlxShowDesktop() }},
		{label: "Cascade windows", icon: "cascade", act: func(*Config) { jlxWinCascade() }},
		{label: "Tile windows", icon: "grid", act: func(*Config) { jlxWinTile() }},
		{label: "Lock", icon: "lock", act: func(c *Config) { jlxLock(c) }},
	}
	// The menu's title is drawn as written, so it is translated here: the rows
	// below it go through the usual interface text path.
	jlxMenuOpen(uiT("Desktop"), x, y, items)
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

// jlxShelfMenu opens the menu of a shelf item at (x, y): a window's own menu
// for a task entry (bringing that window forward first), the app's menu for
// an app icon.
func jlxShelfMenu(config *Config, it jlxShelfItem, x, y int32) {
	if it.win != 0 {
		if w := jlxWinByID(it.win); w != nil {
			jlxWinActivate(w.id)
			jlxWinMenu(w, x, y)
			return
		}
	}
	jlxAppMenu(config, it.app, x, y)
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

// jlxTray is what the shelf's tray shows, read once a frame.
type jlxTray struct {
	clock, date string
	battery     string
	low, charge bool
	// wifi is the meter's state (statusbar_status.go): 1..4 bars, 0 for no
	// link, -1 for a link nobody can measure; wifiOn says the device has one.
	wifi   int
	wifiOn bool
}

// jlxTrayHasWiFi reports whether the tray shows the Wi-Fi meter: on a
// handheld. A PC's network is its own system's to show.
var jlxTrayHasWiFi = func() bool { return P().IsHandheld() }

// jlxBatteryNow is the charge in percent (below zero: no battery) and
// whether it is charging, as JukaHub's own header reads them. A variable, so
// a test can run the battery down.
var jlxBatteryNow = func() (pct int, charging bool) { return getBatteryPercent(), getBatteryCharging() }

// jlxTrayNow reads the tray. The clock and the date are JukaHub's own
// (clockformat.go): the 12- or 24-hour clock the user chose, the date in
// their order and language, and 9:41 in a screenshot tour.
func jlxTrayNow(config *Config) jlxTray {
	now := shotClock(time.Now())
	t := jlxTray{clock: clockDigits(config, now), date: formatDateBrief(config, now)}
	if pct, charging := jlxBatteryNow(); pct >= 0 {
		t.battery = strconv.Itoa(pct) + "%"
		t.charge = charging
		t.low = !charging && batteryWarnHeaderRed(pct)
	}
	if jlxTrayHasWiFi() {
		t.wifiOn = true
		t.wifi = readWiFiSignalLevel()
	}
	return t
}

// jlxTrayWidth is the room the tray takes along a horizontal shelf.
func jlxTrayWidth(config *Config, t jlxTray) int32 {
	m := jlxM()
	w := jlxTextWidthRaw(config, "label", t.clock)
	if dw := jlxTextWidthRaw(config, "caption", t.date); dw > w {
		w = dw
	}
	if t.battery != "" {
		w += m.gap + jlxTextWidthRaw(config, "label", "100%")
	}
	if t.wifiOn {
		w += m.gap + m.icon*3/2
	}
	// The notification bell shows the unread count and opens the center; the
	// workspace dots sit at the left of the tray: the current place is one
	// press from the overview. The chevron and the edge padding are part of the
	// tray's footprint so the centered dock never overlaps its controls.
	w += m.gap + jlxNotifyBellSize()
	w += m.gap + jlxWorkspaceDotsW()
	w += m.gap + m.icon + m.pad
	return w
}

// jlxDockCapsule paints one floating glass capsule of the macOS-style shelf.
func jlxDockCapsule(r *sdl.Renderer, rect sdl.Rect, radius int32, L jlxPalette) {
	if r == nil || rect.W <= 0 || rect.H <= 0 {
		return
	}
	shadow := sdl.Rect{X: rect.X + jlxS(2), Y: rect.Y + jlxS(4), W: rect.W, H: rect.H}
	jlxPanel(r, shadow, radius, sdl.Color{R: 0, G: 0, B: 0, A: 90}, sdl.Color{})
	fill := L.surface
	fill.A = 232
	edge := jlxMix(L.border, L.ink, 0.16)
	jlxPanel(r, rect, radius, fill, edge)
	if rect.W > 2*radius && rect.H > jlxS(10) {
		gloss := jlxMix(fill, L.ink, 0.10)
		gloss.A = 85
		fillRoundedRect(r, rect.X+radius, rect.Y+jlxS(2), rect.W-2*radius, jlxS(2), jlxS(1), gloss)
	}
}

func jlxDrawShelf(r *sdl.Renderer, config *Config, L jlxPalette) {
	m := jlxM()
	g := jlxShelfLayout()
	jlx.beltOn = false
	if jlx.state.Collapsed && !jlx.startOpen {
		jlxDrawCollapsedShelf(r, config, L)
		return
	}
	// Bottom is the macOS-style layout: the wallpaper shows through a soft
	// shade, the app icons float in a centered glass dock, and the status
	// tray sits in its own capsule at the right. Other edges keep one glass
	// capsule along the shelf. Its footprint stays the work area's edge so
	// windows still end where the shelf leaves them.
	bottomDock := jlx.state.Taskbar == "bottom" && g.horizontal
	if bottomDock {
		const bands = 6
		for i := int32(0); i < bands; i++ {
			f := float64(i) / float64(bands-1)
			jlxSetColor(r, sdl.Color{R: 0, G: 0, B: 0, A: uint8(14 + 70*f)})
			h := g.bar.H/bands + 1
			_ = r.FillRect(&sdl.Rect{X: g.bar.X, Y: g.bar.Y + i*(g.bar.H/bands), W: g.bar.W, H: h})
		}
	} else {
		dock := sdl.Rect{X: g.bar.X + jlxS(4), Y: g.bar.Y + jlxS(4), W: g.bar.W - jlxS(8), H: g.bar.H - jlxS(8)}
		dockR := dock.H / 2
		if !g.horizontal {
			dockR = dock.W / 2
		}
		if dockR > jlxS(26) {
			dockR = jlxS(26)
		}
		shadow := sdl.Rect{X: dock.X + jlxS(2), Y: dock.Y + jlxS(5), W: dock.W, H: dock.H}
		jlxPanel(r, shadow, dockR, sdl.Color{R: 0, G: 0, B: 0, A: 95}, sdl.Color{})
		dockFill := L.surface
		dockFill.A = 232
		dockEdge := jlxMix(L.border, L.ink, 0.16)
		jlxPanel(r, dock, dockR, dockFill, dockEdge)
		// A faint gloss along the inner edge gives the glass its top light.
		gloss := jlxMix(dockFill, L.ink, 0.10)
		gloss.A = 90
		if g.horizontal {
			fillRoundedRect(r, dock.X+dockR, dock.Y+jlxS(2), dock.W-2*dockR, jlxS(2), jlxS(1), gloss)
		} else {
			fillRoundedRect(r, dock.X+jlxS(2), dock.Y+dockR, jlxS(2), dock.H-2*dockR, jlxS(1), gloss)
		}
	}

	// The empty shelf is a click target for its own menu.
	jlxAddHit("tb:bg", g.bar, false, func(*Config) {
		jlxOpenTaskbarMenu(jlxPointer())
	})

	// Start is JukaHub's own mark: the button opens the shell, and the logo is
	// the one piece of the app that is the same everywhere.
	if bottomDock {
		sh := sdl.Rect{X: g.start.X + jlxS(1), Y: g.start.Y + jlxS(4), W: g.start.W, H: g.start.H}
		jlxPanel(r, sh, g.start.W/3, sdl.Color{R: 0, G: 0, B: 0, A: 80}, sdl.Color{})
	}
	if jlx.focusID == "tb:start" {
		ring := sdl.Rect{X: g.start.X - 3, Y: g.start.Y - 3, W: g.start.W + 6, H: g.start.H + 6}
		jlxPanel(r, ring, ring.W/2, L.ink, sdl.Color{})
	}
	jlxBrandMark(r, g.start, L)
	jlxAddHit("tb:start", g.start, true, func(c *Config) { jlxToggleStart(c) })

	// The tray: Wi-Fi, the battery, the clock.
	tray := jlxTrayNow(config)
	var trayRoom int32
	battInk := L.muted
	if tray.low {
		battInk = L.bad
	} else if tray.charge {
		battInk = L.good
	}
	lhLabel, lhCap := m.lineH[jlxRoleLabel], m.lineH[jlxRoleCaption]
	if g.horizontal {
		trayRoom = jlxTrayWidth(config, tray)
		if bottomDock {
			capX := g.menu.X - m.pad - trayRoom - m.gap
			capRight := g.menu.X + g.menu.W + m.pad
			if capRight > screenWidth-jlxS(4) {
				capRight = screenWidth - jlxS(4)
			}
			if capX < g.start.X+g.start.W+m.gap {
				capX = g.start.X + g.start.W + m.gap
			}
			capRect := sdl.Rect{X: capX, Y: g.bar.Y + jlxS(4), W: capRight - capX, H: g.bar.H - jlxS(8)}
			jlxDockCapsule(r, capRect, capRect.H/2, L)
		}
		right := g.menu.X - m.pad
		top := g.bar.Y + (g.bar.H-lhLabel-lhCap)/2
		cw := jlxTextWidthRaw(config, "label", tray.clock)
		dw := jlxTextWidthRaw(config, "caption", tray.date)
		left := right - cw
		if dw > cw {
			left = right - dw
		}
		// The clock and the date are one control: pressing them opens the
		// month card (jukalinux_clock.go).
		clockHit := sdl.Rect{X: left - m.pad/2, Y: top - m.pad/2, W: right - left + m.pad, H: lhLabel + lhCap + m.pad}
		if clockHit.Y < g.bar.Y {
			clockHit.H -= g.bar.Y - clockHit.Y
			clockHit.Y = g.bar.Y
		}
		if bottom := g.bar.Y + g.bar.H; clockHit.Y+clockHit.H > bottom {
			clockHit.H = bottom - clockHit.Y
		}
		if jlx.focusID == "tb:clock" {
			jlxPanel(r, clockHit, jlxS(8), L.raised, L.accent)
		}
		jlxTextRaw(r, config, "label", tray.clock, L.ink, right-cw, top)
		jlxTextRaw(r, config, "caption", tray.date, L.muted, right-dw, top+lhLabel)
		jlxAddHit("tb:clock", clockHit, true, func(*Config) { jlxClockOpen() })
		x := left
		if tray.battery != "" {
			bw := jlxTextWidthRaw(config, "label", tray.battery)
			x -= m.gap + bw
			jlxTextRaw(r, config, "label", tray.battery, battInk, x, jlxMidY(g.bar.Y, g.bar.H, "label"))
		}
		if tray.wifiOn {
			ww, wh := m.icon*3/2, m.icon
			x -= m.gap + ww
			drawStatusSignalBars(r, x, g.bar.Y+(g.bar.H-wh)/2, ww, wh, tray.wifi, L.bad)
		}
		// Overflow area (Windows-style): secondary tray icons live behind a
		// chevron until the user expands them.
		chevW := m.icon
		if jlxTrayOverflow {
			// bluetooth
			if statusBluetoothAvailable() {
				iw := m.icon
				x -= m.gap + iw
				iconDraw(r, "bluetooth", sdl.Rect{X: x, Y: g.bar.Y + (g.bar.H-iw)/2, W: iw, H: iw}, L.ink)
			}
			// weather temperature
			if wt := jlxTrayWeather(config); wt != "" {
				tw := jlxTextWidthRaw(config, "caption", wt)
				x -= m.gap + tw
				jlxTextRaw(r, config, "caption", wt, L.ink, x, jlxMidY(g.bar.Y, g.bar.H, "caption"))
			}
		}
		// chevron toggle
		x -= m.gap + chevW
		chevRect := sdl.Rect{X: x, Y: g.bar.Y + (g.bar.H-chevW)/2, W: chevW, H: chevW}
		chevName := "chevron-up"
		if !jlxTrayOverflow {
			chevName = "chevron-down"
		}
		iconDraw(r, chevName, chevRect, L.ink)
		jlxAddHit("tb:trayoverflow", sdl.Rect{X: chevRect.X - jlxS(2), Y: chevRect.Y - jlxS(2), W: chevW + jlxS(4), H: chevW + jlxS(4)}, true, func(*Config) { jlxTrayOverflow = !jlxTrayOverflow; frameMarkDirty() })
		// The notification bell: the unread badge, and a click or A opens the
		// center on every workspace.
		bellW := jlxNotifyBellSize()
		x -= m.gap + bellW
		bell := sdl.Rect{X: x, Y: g.bar.Y + (g.bar.H-bellW)/2, W: bellW, H: bellW}
		bellHit := sdl.Rect{X: bell.X - jlxS(2), Y: bell.Y - jlxS(2), W: bellW + jlxS(4), H: bellW + jlxS(4)}
		jlxDrawNotifyBell(r, config, L, bell)
		jlxAddHit("tb:notify", bellHit, true, func(*Config) { jlxNotifyPanelToggle() })
		// The workspace dots: four places, the one on screen filled.
		dotsW := jlxWorkspaceDotsW()
		x -= m.gap + dotsW
		hit := sdl.Rect{X: x - m.pad/2, Y: g.bar.Y + jlxS(2), W: dotsW + m.pad/2, H: g.bar.H - jlxS(4)}
		if jlx.focusID == "tb:taskview" {
			jlxPanel(r, hit, jlxS(8), L.raised, L.accent)
		}
		jlxDrawWorkspaceDots(r, L, sdl.Rect{X: x, Y: g.bar.Y, W: dotsW, H: g.bar.H})
		jlxAddHit("tb:taskview", hit, true, func(*Config) { jlxTaskViewOpen() })
	} else {
		// A shelf on a side has room for the clock, the battery, the
		// notification bell and the workspace dots above the menu.
		dotsH := jlxS(7) + jlxS(4)
		bellW := jlxNotifyBellSize()
		trayRoom = lhLabel + lhCap + m.gap + dotsH + m.gap + bellW + m.gap
		cx := g.bar.X + g.bar.W/2
		top := g.menu.Y - m.gap - trayRoom
		clockHit := sdl.Rect{X: g.bar.X + 2, Y: top - jlxS(4), W: g.bar.W - 4, H: lhLabel + lhCap + jlxS(4)}
		if clockHit.Y < g.bar.Y {
			clockHit.H -= g.bar.Y - clockHit.Y
			clockHit.Y = g.bar.Y
		}
		if bottom := g.menu.Y - m.gap; clockHit.Y+clockHit.H > bottom {
			clockHit.H = bottom - clockHit.Y
		}
		if jlx.focusID == "tb:clock" {
			jlxPanel(r, clockHit, jlxS(8), L.raised, L.accent)
		}
		// A 12-hour clock is wider than the bar: a size smaller, then cut.
		font := "label"
		if jlxTextWidthRaw(config, font, tray.clock) > g.bar.W-4 {
			font = "caption"
		}
		tray.clock = jlxTruncateRaw(config, font, tray.clock, g.bar.W-4)
		cw := jlxTextWidthRaw(config, font, tray.clock)
		jlxTextRaw(r, config, font, tray.clock, L.ink, cx-cw/2, jlxMidY(top, lhLabel, font))
		if tray.battery != "" {
			bw := jlxTextWidthRaw(config, "caption", tray.battery)
			jlxTextRaw(r, config, "caption", tray.battery, battInk, cx-bw/2, top+lhLabel)
		}
		jlxAddHit("tb:clock", clockHit, true, func(*Config) { jlxClockOpen() })
		// The bell sits above the tray menu; the dots sit above the bell.
		bellY := g.menu.Y - m.gap - bellW
		bell := sdl.Rect{X: cx - bellW/2, Y: bellY, W: bellW, H: bellW}
		bellHit := sdl.Rect{X: bell.X - jlxS(2), Y: bell.Y - jlxS(2), W: bellW + jlxS(4), H: bellW + jlxS(4)}
		jlxDrawNotifyBell(r, config, L, bell)
		jlxAddHit("tb:notify", bellHit, true, func(*Config) { jlxNotifyPanelToggle() })
		dotsW := jlxWorkspaceDotsW()
		dotsY := top + lhLabel + lhCap + m.gap
		// The hit takes the whole room between the battery and the bell, so it
		// is a control a pad can press, not a 15-pixel sliver.
		hitY := top + lhLabel + lhCap
		hitH := bellY - m.gap - hitY
		if hitH < jlxS(16) {
			hitH = jlxS(16)
		}
		hit := sdl.Rect{X: cx - dotsW/2 - m.pad/2, Y: hitY, W: dotsW + m.pad, H: hitH}
		if jlx.focusID == "tb:taskview" {
			jlxPanel(r, hit, jlxS(8), L.raised, L.accent)
		}
		jlxDrawWorkspaceDots(r, L, sdl.Rect{X: cx - dotsW/2, Y: dotsY, W: dotsW, H: dotsH})
		jlxAddHit("tb:taskview", hit, true, func(*Config) { jlxTaskViewOpen() })
	}

	jlxDrawShelfItems(r, config, L, g, jlxShelfItems(config), trayRoom)

	// Shelf menu button.
	if bottomDock {
		if jlx.focusID == "tb:menu" {
			jlxPanel(r, g.menu, g.menu.W/2, L.raised, L.accent)
		}
	} else {
		border := L.border
		if jlx.focusID == "tb:menu" {
			border = L.accent
		}
		jlxPanel(r, g.menu, jlxS(9), L.raised, border)
	}
	cx, cy := g.menu.X+g.menu.W/2, g.menu.Y+g.menu.H/2
	arm := g.menu.W / 5
	jlxSetColor(r, L.muted)
	_ = r.DrawLine(cx-arm, cy-arm/3, cx, cy+arm*2/3)
	_ = r.DrawLine(cx, cy+arm*2/3, cx+arm, cy-arm/3)
	jlxAddHit("tb:menu", g.menu, true, func(*Config) {
		if jlx.taskbarMenu {
			jlx.taskbarMenu = false
		} else {
			jlxOpenTaskbarMenu(g.menu.X+g.menu.W/2, g.menu.Y)
		}
	})
}

// jlxCollapsedSize is the hidden shelf: the line along its edge, and how far
// its handle stands out from that line on a horizontal and on a vertical edge.
func jlxCollapsedSize() (strip, thick, side int32) {
	m := jlxM()
	return jlxS(6), m.lineH[jlxRoleCaption] + m.pad, jlxS(18)
}

// jlxDesktopArea is the room the desktop's icons and legend have: the work
// area, less the hidden shelf's handle, which still sits on the shelf's edge.
func jlxDesktopArea() sdl.Rect {
	area := jlxWorkArea()
	if !jlx.state.Collapsed {
		return area
	}
	strip, thick, side := jlxCollapsedSize()
	switch jlx.state.Taskbar {
	case "top":
		area.Y += strip + thick
		area.H -= strip + thick
	case "left":
		area.X += strip + side
		area.W -= strip + side
	case "right":
		area.W -= strip + side
	default:
		area.H -= strip + thick
	}
	return area
}

func jlxDrawCollapsedShelf(r *sdl.Renderer, config *Config, L jlxPalette) {
	m := jlxM()
	top := jlxTopBarH()
	strip6, thick, side := jlxCollapsedSize()
	long := jlxTextWidth(config, "caption", jlxName()) + 4*m.pad
	var strip, handle sdl.Rect
	horizontal := true
	switch jlx.state.Taskbar {
	case "top":
		strip = sdl.Rect{X: 0, Y: top, W: screenWidth, H: strip6}
		handle = sdl.Rect{X: screenWidth/2 - long/2, Y: top + strip6, W: long, H: thick}
	case "left":
		horizontal = false
		strip = sdl.Rect{X: 0, Y: top, W: strip6, H: screenHeight - top}
		handle = sdl.Rect{X: strip6, Y: top + (screenHeight-top)/2 - jlxS(36), W: side, H: jlxS(72)}
	case "right":
		horizontal = false
		strip = sdl.Rect{X: screenWidth - strip6, Y: top, W: strip6, H: screenHeight - top}
		handle = sdl.Rect{X: screenWidth - strip6 - side, Y: top + (screenHeight-top)/2 - jlxS(36), W: side, H: jlxS(72)}
	default:
		strip = sdl.Rect{X: 0, Y: screenHeight - strip6, W: screenWidth, H: strip6}
		handle = sdl.Rect{X: screenWidth/2 - long/2, Y: screenHeight - strip6 - thick, W: long, H: thick}
	}
	jlxBrandRule(r, strip, L)
	border := L.border
	if jlx.focusID == "tb:handle" {
		border = L.accent
	}
	jlxPanel(r, handle, jlxS(9), L.raised, border)
	if horizontal {
		jlxCenterText(r, config, "caption", jlxName(), L.muted, handle.X+handle.W/2, jlxMidY(handle.Y, handle.H, "caption"))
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
func jlxDrawShelfItems(r *sdl.Renderer, config *Config, L jlxPalette, g jlxShelfGeom, items []jlxShelfItem, trayRoom int32) {
	if len(items) == 0 {
		return
	}
	m := jlxM()
	size, gap := m.shelfBtn, m.gap
	var from, to int32
	if g.horizontal {
		from = g.start.X + g.start.W + 2*gap
		to = g.menu.X - m.pad - trayRoom - 2*gap
	} else {
		from = g.start.Y + g.start.H + 2*gap
		to = g.menu.Y - m.gap - trayRoom - 2*gap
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
	bottomDock := g.horizontal && jlx.state.Taskbar == "bottom"
	rowW := int32(len(items))*size + int32(len(items)-1)*gap
	if len(items) <= jlxShelfRowMax && rowW <= to-from {
		start := from
		if bottomDock {
			// The macOS dock floats in the middle of the panel, clamped to the
			// room between the Start mark and the status tray.
			start = screenWidth/2 - rowW/2
			if start < from {
				start = from
			}
			if max := to - rowW; start > max {
				start = max
			}
			pad := m.gap
			capRect := sdl.Rect{X: start - pad, Y: g.bar.Y + jlxS(4), W: rowW + 2*pad, H: g.bar.H - jlxS(8)}
			jlxDockCapsule(r, capRect, capRect.H/2, L)
		}
		for i, it := range items {
			jlxDrawShelfItem(r, config, L, it, fmt.Sprintf("tb:%d", i), place(start+int32(i)*(size+gap), size), g.horizontal)
		}
		return
	}
	jlx.beltOn = true
	pitch := size + gap + jlxS(10)
	slots := jlxBeltSlots
	for slots > 1 && int32(slots)*pitch > to-from {
		slots -= 2
	}
	indices, offsets := jlxBeltWindow(len(items), jlx.beltCenter, slots)
	mid := from + (to-from)/2
	if bottomDock {
		mid = screenWidth / 2
		half := int32(slots) * pitch / 2
		if mid-half < from {
			mid = from + half
		}
		if mid+half > to {
			mid = to - half
		}
		pad := m.gap
		capRect := sdl.Rect{X: mid - int32(slots)*pitch/2 - pad, Y: g.bar.Y + jlxS(4), W: int32(slots)*pitch + 2*pad, H: g.bar.H - jlxS(8)}
		jlxDockCapsule(r, capRect, capRect.H/2, L)
	}
	for i, idx := range indices {
		off := offsets[i]
		side := size - int32(jlxAbsInt(off))*jlxS(5)
		if min := size * 5 / 8; side < min {
			side = min
		}
		jlxDrawShelfItem(r, config, L, items[idx], fmt.Sprintf("tb:%d", idx), place(mid+int32(off)*pitch-side/2, side), g.horizontal)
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

func jlxDrawShelfItem(r *sdl.Renderer, config *Config, L jlxPalette, it jlxShelfItem, id string, rect sdl.Rect, horizontal bool) {
	if it.win != 0 {
		jlxDrawShelfTask(r, config, L, it, id, rect, horizontal)
		return
	}
	// Dock tiles: rounded squircles with a glass gloss. A pinned app is quiet
	// until it runs; the active one lifts with the accent's edge.
	fill := jlxMix(L.surface2, L.raised, 0.45)
	border := sdl.Color{}
	if it.active {
		fill, border = jlxMix(L.raised, L.accent2, 0.12), jlxMix(L.border, L.accent2, 0.55)
	}
	if jlx.focusID == id {
		border = L.accent
	}
	jlxPanel(r, rect, rect.W/3, fill, border)
	gloss := jlxMix(fill, L.ink, 0.14)
	gloss.A = 80
	fillRoundedRect(r, rect.X+rect.W/5, rect.Y+rect.H/12, rect.W*3/5, rect.H/9, rect.H/18, gloss)
	pad := rect.W / 4
	jlxDrawAppIcon(r, it.app, sdl.Rect{X: rect.X + pad, Y: rect.Y + pad, W: rect.W - 2*pad, H: rect.H - 2*pad}, jlxIconInk(L))
	if it.running {
		// The mark of an open app; longer under the one in front. On a
		// horizontal shelf the mark also mirrors the front window's edge:
		// full width for maximized, the left or right half for a snap.
		n := rect.W / 4
		start := rect.X + (rect.W-n)/2
		if horizontal {
			if it.active {
				n = rect.W / 2
				switch it.place {
				case jlxPlaceMax:
					n, start = rect.W-4, rect.X+2
				case jlxPlaceLeft:
					start = rect.X + 2
				case jlxPlaceRight:
					start = rect.X + rect.W - 2 - n
				default:
					start = rect.X + (rect.W-n)/2
				}
			}
		} else if it.active {
			n = rect.H / 2
			if it.place == jlxPlaceMax {
				n = rect.H - 4
			}
		}
		jlxSetColor(r, L.accent)
		if horizontal {
			_ = r.FillRect(&sdl.Rect{X: start, Y: rect.Y + rect.H + 2, W: n, H: 3})
		} else {
			start = rect.Y + (rect.H-n)/2
			if it.active && it.place == jlxPlaceMax {
				start = rect.Y + 2
			}
			_ = r.FillRect(&sdl.Rect{X: rect.X - 5, Y: start, W: 3, H: n})
		}
	}
	jlxAddHit(id, rect, true, func(c *Config) {
		jlxShelfActivate(c, it)
	})
}

// jlxDrawShelfTask paints one open window's task entry: its icon and its
// title, with the accent edge while it is the focused window. A small belt
// slot drops the title and keeps the icon.
func jlxDrawShelfTask(r *sdl.Renderer, config *Config, L jlxPalette, it jlxShelfItem, id string, rect sdl.Rect, horizontal bool) {
	m := jlxM()
	fill := jlxMix(L.surface2, L.raised, 0.45)
	border := jlxMix(L.border, L.accent2, 0.25)
	if it.active {
		fill, border = jlxMix(L.raised, L.accent2, 0.18), jlxMix(L.border, L.accent2, 0.65)
	} else if w := jlxWinByID(it.win); w != nil && w.minimized {
		fill, border = jlxMix(L.surface2, L.surface, 0.35), L.border
	}
	if jlx.focusID == id {
		border = L.accent
	}
	jlxPanel(r, rect, rect.W/4, fill, border)
	showTitle := rect.W >= jlxS(34) && rect.H >= jlxS(34)
	iconSide := rect.W * 3 / 5
	iconRect := sdl.Rect{X: rect.X + (rect.W-iconSide)/2, Y: rect.Y + (rect.H-iconSide)/2, W: iconSide, H: iconSide}
	if showTitle {
		iconSide = rect.H*3/5 - jlxS(2)
		iconRect = sdl.Rect{X: rect.X + (rect.W-iconSide)/2, Y: rect.Y + jlxS(3), W: iconSide, H: iconSide}
	}
	jlxDrawAppIcon(r, it.app, iconRect, jlxIconInk(L))
	if showTitle {
		caption := jlxTruncateRaw(config, "caption", it.title, rect.W-4)
		ty := rect.Y + rect.H - m.lineH[jlxRoleCaption] - jlxS(2)
		tw := jlxTextWidthRaw(config, "caption", caption)
		jlxTextRaw(r, config, "caption", caption, L.ink, rect.X+(rect.W-tw)/2, ty)
	}
	if it.active {
		jlxSetColor(r, L.accent)
		bar := sdl.Rect{X: rect.X + rect.W/4, Y: rect.Y + rect.H - 2, W: rect.W / 2, H: 2}
		if !horizontal {
			bar = sdl.Rect{X: rect.X + rect.W - 2, Y: rect.Y + rect.H/4, W: 2, H: rect.H / 2}
		}
		_ = r.FillRect(&bar)
	}
	jlxAddHit(id, rect, true, func(c *Config) {
		jlxShelfActivate(c, it)
	})
}

// ── Desktop ──────────────────────────────────────────────────────────────

// jlxDesktopHints is the desktop's legend: the controls this device has, in
// the words of what is in hand (ADR 0003). A stick and its click are named
// only where there is a stick.
func jlxDesktopHints() []FooterHint {
	hints := []FooterHint{{"A", "Open"}, {"X / Right-click", "Menu"}, {"Menu / Super", "Start"}}
	if len(jlxWinsHere()) > 0 {
		hints = append(hints, FooterHint{"L1/R1 / Alt+Tab", "Windows"})
	}
	return append(hints, jlxPointerHints()...)
}

func jlxDrawDesktop(r *sdl.Renderer, config *Config, L jlxPalette) {
	m := jlxM()
	jlxDrawWallpaper(r, config, L)
	// A click on the bare desktop takes the focus from the windows.
	jlxAddHit("desk:bg", jlxWorkArea(), false, func(*Config) { jlxDesktopFocus() })
	area := jlxDesktopArea()
	// Under a maximized window nothing of the desktop shows: its icons are
	// not drawn, and not offered to a click.
	for _, w := range jlx.wins {
		if !w.minimized && w.workspace == jlx.workspace && w.place == jlxPlaceMax {
			return
		}
	}

	// Icons fill columns from the left edge, top to bottom, the way a
	// desktop does; what does not fit is still in Start.
	hintH := m.lineH[jlxRoleCaption] + m.pad
	lhLabel := m.lineH[jlxRoleLabel]
	cellW := m.tile + jlxS(44)
	if min := lhLabel * 5; cellW < min {
		cellW = min
	}
	cellH := m.tile + jlxS(6) + lhLabel + 2*m.gap
	rows := int((area.H - 2*m.pad - hintH) / cellH)
	if rows < 1 {
		rows = 1
	}
	cols := int((area.W - 2*m.pad) / cellW)
	if cols < 1 {
		cols = 1
	}
	for i, app := range jlxDesktopApps(config) {
		col, row := i/rows, i%rows
		if col >= cols {
			break
		}
		rect := sdl.Rect{X: area.X + m.pad + int32(col)*cellW, Y: area.Y + m.pad + int32(row)*cellH, W: cellW - m.gap, H: cellH - m.gap}
		jlxDrawDesktopApp(r, config, L, app, fmt.Sprintf("dapp:%d", i), rect)
	}
	// Surface a small set of Home widgets on the desktop: the clock, the
	// battery and, when weather is on, today's forecast. They mirror the
	// Home info widgets without opening JukaHub.
	jlxDrawDesktopWidgets(r, config, L, area, hintH)

	// Surface the Home now-playing widget on the desktop, so what is playing
	// is visible without opening JukaHub.
	if title, pos, dur, playing, paused := ambientNowPlaying(); playing && strings.TrimSpace(title) != "" {
		status := uiT("Playing")
		if paused {
			status = uiT("Paused")
		}
		panelH := m.rowH + jlxS(10)
		panelW := area.W / 3
		if panelW < jlxS(240) {
			panelW = jlxS(240)
		}
		if panelW > jlxS(380) {
			panelW = jlxS(380)
		}
		panel := sdl.Rect{X: area.X + m.pad, Y: area.Y + area.H - hintH - m.pad - panelH - m.gap, W: panelW, H: panelH}
		jlxPanel(r, panel, m.radius, L.surface, L.border)
		// Read-only like the widget strip, and it covers desktop icons too.
		jlxAddHit("desk:nowplaying", panel, false, nil)
		iconDraw(r, "music", sdl.Rect{X: panel.X + m.pad, Y: panel.Y + jlxS(6), W: m.icon, H: m.icon}, L.accent)
		textX := panel.X + m.pad + m.icon + m.gap
		statusW := jlxTextWidthRaw(config, "caption", status)
		jlxTextRaw(r, config, "caption", status, L.muted, panel.X+panel.W-m.pad-statusW, panel.Y+jlxS(8))
		titleY := panel.Y + jlxS(8) + m.lineH[jlxRoleCaption] + jlxS(2)
		room := panel.X + panel.W - m.pad - textX
		jlxTextRaw(r, config, "label", jlxTruncateRaw(config, "label", title, room), L.ink, textX, titleY)
		if dur > 0 {
			barY := titleY + m.lineH[jlxRoleLabel] + jlxS(4)
			bar := sdl.Rect{X: textX, Y: barY, W: room, H: jlxS(4)}
			jlxPanel(r, bar, jlxS(2), L.surface2, sdl.Color{})
			frac := pos / dur
			if frac < 0 {
				frac = 0
			}
			if frac > 1 {
				frac = 1
			}
			fillW := int32(float64(bar.W) * frac)
			if fillW > 0 {
				jlxPanel(r, sdl.Rect{X: bar.X, Y: bar.Y, W: fillW, H: bar.H}, jlxS(2), L.accent, sdl.Color{})
			}
		}
	}
	if jlxWinTop() == nil && !jlx.startOpen && !jlx.taskbarMenu && !jlx.menu.open && !jlx.clockOpen && !jlx.quickLook.open && !jlx.switcher.open && !jlx.notifyPanel && !jlx.controlCenter {
		jlxDrawHint(r, config, L, sdl.Rect{X: area.X, Y: area.Y + area.H - hintH - m.gap, W: area.W, H: hintH}, jlxDesktopHints()...)
	}
}

func jlxDrawDesktopApp(r *sdl.Renderer, config *Config, L jlxPalette, app jlxApp, id string, rect sdl.Rect) {
	m := jlxM()
	tile := sdl.Rect{X: rect.X + (rect.W-m.tile)/2, Y: rect.Y + 2, W: m.tile, H: m.tile}
	border := sdl.Color{}
	if jlx.focusID == id {
		border = L.accent
	}
	// A macOS-like desktop tile: soft shadow, squircle glass, a faint top gloss.
	shadow := sdl.Rect{X: tile.X + jlxS(1), Y: tile.Y + jlxS(4), W: tile.W, H: tile.H}
	jlxPanel(r, shadow, m.tile/3, sdl.Color{R: 0, G: 0, B: 0, A: 70}, sdl.Color{})
	tileFill := jlxMix(L.raised, L.surface, 0.25)
	tileFill.A = 232
	jlxPanel(r, tile, m.tile/3, tileFill, border)
	gloss := jlxMix(tileFill, L.ink, 0.16)
	gloss.A = 85
	fillRoundedRect(r, tile.X+tile.W/5, tile.Y+jlxS(3), tile.W*3/5, tile.H/9, tile.H/18, gloss)
	inset := m.tile / 4
	jlxDrawAppIcon(r, app, sdl.Rect{X: tile.X + inset, Y: tile.Y + inset, W: m.tile - 2*inset, H: m.tile - 2*inset}, jlxIconInk(L))
	label := jlxTruncate(config, "label", app.Name, rect.W)
	labelY := tile.Y + m.tile + jlxS(6)
	// A soft shadow under the label keeps it readable over a photograph.
	jlxCenterText(r, config, "label", label, sdl.Color{R: 0, G: 0, B: 0, A: 120}, rect.X+rect.W/2+jlxS(1), labelY+jlxS(1))
	jlxCenterText(r, config, "label", label, L.ink, rect.X+rect.W/2, labelY)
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

// jlxTrayWeather returns a short temperature string for the tray, or "" when
// weather is off or not ready.
func jlxTrayWeather(config *Config) string {
	desc, temps := ambientWeather(config)
	if desc == "" && temps == "" {
		return ""
	}
	if temps == "" {
		return ""
	}
	return temps
}

var jlxTrayOverflow bool

// jlxEmptyTrash empties the user's Trash folder, like MATE's Empty Trash. The
// removal runs in a goroutine: a Trash holding a big folder tree took seconds
// of deletes on the render thread, a frozen desktop on a handheld's card.
func jlxEmptyTrash() {
	home := jlxUserHome(jlx.paths, jlxCurrentID())
	trashRoot := filepath.Join(home, ".local", "share", "Trash")
	if _, err := os.Stat(filepath.Join(trashRoot, "files")); err != nil {
		PlayBackSound()
		return
	}
	ShowToast("Emptying Trash...", ToastKindInfo)
	go func() {
		for _, sub := range []string{"files", "info"} {
			dir := filepath.Join(trashRoot, sub)
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range entries {
				_ = os.RemoveAll(filepath.Join(dir, e.Name()))
			}
		}
		tbxPost(func() {
			PlayActivateSound()
			frameMarkDirty()
		})
	}()
}

// jlxQuickPlay suggests a couple of recently played games for a short session.
func jlxQuickPlay() {
	recents := recentGames()
	if len(recents) == 0 {
		ShowToast("No recent games to suggest", ToastKindInfo)
		return
	}
	n := 3
	if len(recents) < n {
		n = len(recents)
	}
	names := make([]string, 0, n)
	for i := 0; i < n; i++ {
		names = append(names, recents[i].Title)
	}
	ShowToast("Try: "+strings.Join(names, ", "), ToastKindInfo)
	PlayActivateSound()
}
