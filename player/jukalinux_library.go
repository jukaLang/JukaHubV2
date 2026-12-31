package main

// jukalinux_library.go — the All apps window.
//
// Start's grid is deliberately small: the apps a user opens every day, a page
// at a time. The library is the other half of the launcher: every app the
// desktop knows, in one searchable list. It pulls together JukaLinux's own
// windows, the .jlx files the Store installed, JukaHub's scene applets and
// what JukaHub's app scanner (apps.go) finds on the device — the portable
// "apps" folder, the Windows Start Menu and package apps. A program the
// scanner found is started here the way JukaLinux starts its own: detached,
// listed in Tasks, and never taking the screen away from the desktop.
//
// The window is a list, so it uses the window manager's row controls
// (jlxListStep and friends): "row:<n>" hits, the D-pad scrolls, L2/R2 page.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxLibrary is one All apps window's list and its search.
type jlxLibrary struct {
	query string
}

// jlxOpenLibrary opens the library, or brings the one open window forward and
// rescans. Opening it is a deliberate act, so the scan is fresh; nothing scans
// per frame.
func jlxOpenLibrary(config *Config) {
	w := jlxWinOpenSingle(jlxWinLibrary, "library", "All apps", "apps", 760, 560, 460, 300)
	if w == nil {
		return
	}
	if w.library == nil {
		w.library = &jlxLibrary{}
		jlxRefreshApps(config)
	}
	frameMarkDirty()
}

// jlxOpenSearch opens All apps with its search ready: the field has the
// focus, and on a pad the on-screen keyboard is up, so a name can be typed at
// once. typed, when it is not empty, is what the user already typed.
func jlxOpenSearch(config *Config, typed string) {
	jlx.startOpen = false
	jlxOpenLibrary(config)
	w := jlxActiveWindow()
	if w == nil || w.kind != jlxWinLibrary || w.library == nil {
		return
	}
	if typed != "" {
		// The field takes at most a typed line (jlxLibraryText); a Start
		// search follows the same rule.
		if r := []rune(typed); len(r) > 64 {
			typed = string(r[:64])
		}
		w.library.query = typed
		w.scroll = 0
	}
	jlx.focusID = jlxWinID(w, "search")
	// A real keyboard types into the field; only a pad needs the on-screen
	// keys, and only the Search entry asks for them.
	if typed == "" && !hintsUseKeyboard() {
		jlxKeyboardOpen("win")
	}
	frameMarkDirty()
}

// jlxExternalApps turns JukaHub's launcher entries into JukaLinux apps. It
// keeps the scanner's order (portable folder, system folders, packages,
// applets) and then sorts by name; the built-in and installed apps the desktop
// already shows are left out, so the library has each app once.
func jlxExternalApps(config *Config) []jlxApp {
	entries := collectAppEntries(config, appsFolder(), systemAppDirs())
	knownNames := map[string]bool{}
	knownScenes := map[string]bool{}
	for _, app := range jlxDesktopApps(config) {
		knownNames[strings.ToLower(app.Name)] = true
		if app.Scene != "" {
			knownScenes[strings.ToLower(app.Scene)] = true
		}
	}
	seen := map[string]bool{}
	var out []jlxApp
	for _, e := range entries {
		name := strings.TrimSuffix(strings.TrimSpace(e.Name), " (built-in)")
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if knownNames[key] || seen[key] {
			continue
		}
		switch {
		case strings.HasPrefix(e.Path, builtinActionPrefix):
			// JukaHub's own panels (Steam, Mail, the App Center) are not
			// windows this desktop can host; leave them to JukaHub.
			continue
		case strings.HasPrefix(e.Path, builtinScenePrefix):
			scene := strings.TrimSpace(strings.TrimPrefix(e.Path, builtinScenePrefix))
			if scene == "" || knownScenes[strings.ToLower(scene)] {
				continue
			}
			seen[key] = true
			knownScenes[strings.ToLower(scene)] = true
			out = append(out, jlxApp{
				Name: name, Scene: scene, Builtin: true,
				Icon: jlxGlyphForName(name), Description: uiT("A JukaHub screen"),
			})
		default:
			if !isLauncherFile(e.Path) {
				continue
			}
			seen[key] = true
			out = append(out, jlxApp{
				Name: name, Exec: e.Path, Path: e.Path, External: true,
				Icon: jlxGlyphForName(name), Logo: appEntryIconPath(e),
				Description: uiT("A program on this device"),
			})
		}
	}
	// Ubuntu programs installed through Linux packages (apt) live as wrappers in
	// <data>/linux/bin. Expose them as console apps so they run in a terminal
	// window on the desktop, with their output visible.
	if linuxPkgSupported() {
		if lay, err := linuxPkgDirs(); err == nil && dirExists(lay.bin) {
			if items, err := os.ReadDir(lay.bin); err == nil {
				for _, it := range items {
					if it.IsDir() {
						continue
					}
					name := it.Name()
					if strings.HasPrefix(name, ".") {
						continue
					}
					key := strings.ToLower(name)
					if knownNames[key] || seen[key] {
						continue
					}
					path := filepath.Join(lay.bin, name)
					seen[key] = true
					out = append(out, jlxApp{
						Name: name, Exec: path, Path: path, External: false,
						Console: true, Icon: jlxGlyphForName(name),
						Description: uiT("An Ubuntu program (Linux packages)"),
					})
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// jlxGlyphForName picks a glyph for an app the scanner only knows by name.
// A wrong guess is still a recognisable icon, never a blank tile.
func jlxGlyphForName(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "browser"), strings.Contains(lower, "web"),
		strings.Contains(lower, "chrome"), strings.Contains(lower, "firefox"),
		lower == "edge", strings.HasPrefix(lower, "microsoft edge"):
		return "browser"
	case strings.Contains(lower, "terminal"), strings.Contains(lower, "console"),
		strings.Contains(lower, "command"), strings.Contains(lower, "shell"):
		return "terminal"
	case strings.Contains(lower, "game"), strings.Contains(lower, "steam"),
		strings.Contains(lower, "emulator"), strings.Contains(lower, "retro"):
		return "games"
	case strings.Contains(lower, "music"), strings.Contains(lower, "audio"),
		strings.Contains(lower, "player"), strings.Contains(lower, "podcast"):
		return "music"
	case strings.Contains(lower, "video"), strings.Contains(lower, "movie"),
		strings.Contains(lower, "media"):
		return "play"
	case strings.Contains(lower, "paint"), strings.Contains(lower, "photo"),
		strings.Contains(lower, "picture"), strings.Contains(lower, "image"):
		return "image"
	case strings.Contains(lower, "note"), strings.Contains(lower, "text"),
		strings.Contains(lower, "write"), strings.Contains(lower, "word"),
		strings.Contains(lower, "editor"):
		return "edit"
	case strings.Contains(lower, "folder"), strings.Contains(lower, "file"),
		strings.Contains(lower, "explorer"):
		return "files"
	case strings.Contains(lower, "camera"):
		return "camera"
	case strings.Contains(lower, "setting"), strings.Contains(lower, "config"),
		strings.Contains(lower, "control"):
		return "settings"
	case strings.Contains(lower, "store"), strings.Contains(lower, "package"),
		strings.Contains(lower, "install"):
		return "store"
	case strings.Contains(lower, "calc"), strings.Contains(lower, "number"):
		return "calculator"
	case strings.Contains(lower, "mail"), strings.Contains(lower, "outlook"):
		return "mail"
	case strings.Contains(lower, "chat"), strings.Contains(lower, "message"),
		strings.Contains(lower, "discord"), strings.Contains(lower, "mumble"):
		return "chat"
	case strings.Contains(lower, "download"):
		return "download"
	case strings.Contains(lower, "wifi"), strings.Contains(lower, "network"),
		strings.Contains(lower, "internet"):
		return "wifi"
	case strings.Contains(lower, "bluetooth"):
		return "bluetooth"
	case strings.Contains(lower, "lock"), strings.Contains(lower, "password"),
		strings.Contains(lower, "security"), strings.Contains(lower, "secret"):
		return "lock"
	case strings.Contains(lower, "clock"), strings.Contains(lower, "time"),
		strings.Contains(lower, "timer"), strings.Contains(lower, "alarm"):
		return "clock"
	case strings.Contains(lower, "weather"):
		return "weather"
	case strings.Contains(lower, "map"), strings.Contains(lower, "location"),
		strings.Contains(lower, "globe"):
		return "globe"
	case strings.Contains(lower, "book"), strings.Contains(lower, "reader"),
		strings.Contains(lower, "pdf"), strings.Contains(lower, "ebook"):
		return "document"
	case strings.Contains(lower, "archive"), strings.Contains(lower, "zip"),
		strings.Contains(lower, "compress"):
		return "box"
	case strings.Contains(lower, "audio"), strings.Contains(lower, "sound"):
		return "audio"
	}
	return "apps"
}

// jlxAppSource is the short word the library shows for where an app comes
// from.
func jlxAppSource(app jlxApp) string {
	switch {
	case app.External:
		return uiT("This device")
	case app.Path != "" && !app.Builtin:
		return uiT("Installed")
	case app.Scene != "":
		return uiT("JukaHub")
	case app.Internal != "":
		return uiT("Built-in")
	}
	return ""
}

// jlxLibraryRows is the library's list after its search, in the order it is
// drawn. A word must appear in the name, the description or the source, so
// "game" finds the Games app and "windows" finds the Start Menu programs.
func jlxLibraryRows(w *jlxWindow, config *Config) []jlxApp {
	apps := jlxAllApps(config)
	if w == nil || w.library == nil {
		return apps
	}
	terms := strings.Fields(strings.ToLower(strings.TrimSpace(w.library.query)))
	if len(terms) == 0 {
		return apps
	}
	out := make([]jlxApp, 0, len(apps))
	// A sum is answered in the first row, which opens Calculator
	// (jukalinux_math.go).
	if v, ok := jlxSearchMath(w.library.query); ok {
		for _, app := range apps {
			if app.Internal == "calc" {
				app.Name = "= " + v
				out = append(out, app)
				break
			}
		}
	}
	for _, app := range apps {
		hay := strings.ToLower(app.Name + " " + app.Description + " " + app.Scene + " " + jlxAppSource(app))
		matches := true
		for _, term := range terms {
			if !strings.Contains(hay, term) {
				matches = false
				break
			}
		}
		if matches {
			out = append(out, app)
		}
	}
	return out
}

// jlxClearSearch empties a library's search and puts the focus back on its
// field, so the next letter types and the whole list is back.
func jlxClearSearch(w *jlxWindow) {
	if w == nil || w.library == nil {
		return
	}
	w.library.query = ""
	w.scroll = 0
	jlx.focusID = jlxWinID(w, "search")
	frameMarkDirty()
}

// jlxLibraryAppAt is the app a "row:<n>" hit stands for in a library window.
func jlxLibraryAppAt(w *jlxWindow, config *Config, name string) (jlxApp, bool) {
	if w == nil || w.library == nil || !strings.HasPrefix(name, "row:") {
		return jlxApp{}, false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(name, "row:"))
	if err != nil {
		return jlxApp{}, false
	}
	apps := jlxLibraryRows(w, config)
	if n < 0 || n >= len(apps) {
		return jlxApp{}, false
	}
	return apps[n], true
}

func jlxDrawLibrary(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	m := jlxM()
	if w.library == nil {
		w.library = &jlxLibrary{}
	}
	apps := jlxLibraryRows(w, config)

	// Toolbar: the search field takes the room, Refresh keeps the list honest
	// after something was installed.
	refreshW := jlxWinButtonW(config, "Refresh")
	field := sdl.Rect{X: body.X + m.pad, Y: body.Y + m.pad, W: body.W - 2*m.pad - refreshW - m.gap, H: m.btnH}
	if field.W < jlxS(150) {
		field.W = body.W - 2*m.pad
		refreshW = 0
	}
	searchID := jlxWinID(w, "search")
	border := L.border
	if jlx.focusID == searchID {
		border = L.accent
	}
	jlxPanel(r, field, m.radius, L.surface2, border)
	icon := m.icon
	iconDraw(r, "search", sdl.Rect{X: field.X + m.pad, Y: field.Y + (field.H-icon)/2, W: icon, H: icon}, L.muted)
	tx := field.X + m.pad + icon + m.gap
	clearRoom := int32(0)
	if w.library.query != "" {
		clearRoom = icon + m.gap
	}
	room := field.X + field.W - m.pad - clearRoom - tx
	label, ink := w.library.query, L.ink
	if label == "" {
		label, ink = uiT("Search every app"), L.muted
	}
	jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", label, room), ink, tx, jlxMidY(field.Y, field.H, "body"))
	jlxAddHit(searchID, field, true, func(*Config) {
		jlx.focusID = searchID
		jlxKeyboardOpen("win")
	})
	if w.library.query != "" {
		clear := sdl.Rect{X: field.X + field.W - m.pad - icon, Y: field.Y + (field.H-icon)/2, W: icon, H: icon}
		iconDraw(r, "close", clear, L.muted)
		jlxAddHit(jlxWinID(w, "search:clear"), sdl.Rect{X: clear.X - m.gap/2, Y: field.Y, W: clear.W + m.gap, H: field.H}, true, func(*Config) {
			jlxClearSearch(w)
		})
	}
	if refreshW > 0 {
		btn := sdl.Rect{X: field.X + field.W + m.gap, Y: field.Y, W: refreshW, H: m.btnH}
		jlxWinButton(r, config, L, jlxWinID(w, "refresh"), btn, "Refresh", false, func(c *Config) {
			jlxRefreshApps(c)
			jlxNotice(pluralizeCount(len(jlxAllApps(c)), "app", "apps")+" found", false)
		})
	}

	sumY := field.Y + field.H + m.gap
	// One app is "1 app", not "1 apps": a count is read, not skimmed.
	count := pluralizeCount(len(apps), "app", "apps")
	if strings.TrimSpace(w.library.query) != "" {
		count = fmt.Sprintf(uiT("%d of %d apps"), len(apps), len(jlxAllApps(config)))
	}
	jlxText(r, config, "caption", jlxTruncate(config, "caption", count, body.W-2*m.pad), L.muted, body.X+m.pad, sumY)

	top := sumY + m.lineH[jlxRoleCaption] + m.gap
	list := sdl.Rect{X: body.X + m.pad, Y: top, W: body.W - 2*m.pad, H: body.Y + body.H - m.pad - top}
	if len(apps) == 0 {
		w.rows = 0
		big := jlxS(40)
		jlxCenterText(r, config, "body", uiT("No app matches"), L.muted, body.X+body.W/2, list.Y+m.pad)
		iconDraw(r, "search", sdl.Rect{X: body.X + body.W/2 - big/2, Y: list.Y + m.pad + m.lineH[jlxRoleBody] + m.gap, W: big, H: big}, L.border)
		note := uiT("Try another word, or clear the search.")
		jlxCenterText(r, config, "caption", jlxTruncate(config, "caption", note, body.W-2*m.pad), L.muted, body.X+body.W/2, list.Y+m.pad+m.lineH[jlxRoleBody]+m.gap+big+m.gap)
		// A pad should not have to reach the field, then the keyboard's delete
		// key, to get its list back: one button clears the search.
		if strings.TrimSpace(w.library.query) != "" {
			label := "Clear the search"
			btnW := jlxWinButtonW(config, label)
			if btnW > body.W-2*m.pad {
				btnW = body.W - 2*m.pad
			}
			by := list.Y + m.pad + m.lineH[jlxRoleBody] + m.gap + big + m.gap + m.lineH[jlxRoleCaption] + m.gap
			if by+m.btnH <= list.Y+list.H {
				jlxWinButton(r, config, L, jlxWinID(w, "search:none"), sdl.Rect{X: body.X + (body.W-btnW)/2, Y: by, W: btnW, H: m.btnH}, label, true, func(*Config) {
					jlxClearSearch(w)
				})
			}
		}
		return
	}

	rowH := m.row2H + m.gap
	first, last := jlxListWindow(w, len(apps), int(list.H/rowH))
	iconSize := m.icon + jlxS(8)
	lhBody, lhCap := m.lineH[jlxRoleBody], m.lineH[jlxRoleCaption]
	for i := first; i < last; i++ {
		app := apps[i]
		id := jlxWinID(w, "row:"+strconv.Itoa(i))
		rect := sdl.Rect{X: list.X, Y: list.Y + int32(i-first)*rowH, W: list.W - m.pad, H: m.row2H}
		fill, border := L.raised, L.border
		if jlx.focusID == id {
			fill, border = jlxMix(L.raised, L.accent, 0.08), L.accent
		}
		jlxPanel(r, rect, m.radius, fill, border)
		jlxDrawAppIcon(r, app, sdl.Rect{X: rect.X + m.pad, Y: rect.Y + (rect.H-iconSize)/2, W: iconSize, H: iconSize}, jlxIconInk(L))

		source, sourceInk := jlxAppSource(app), L.muted
		if running, _ := jlxAppState(config, app); running {
			source, sourceInk = uiT("Open"), L.good
		}
		sourceW := int32(0)
		if source != "" {
			sourceW = jlxTextWidthRaw(config, "caption", source)
			ty := rect.Y + (rect.H-lhBody-lhCap)/2
			jlxRightText(r, config, "caption", source, sourceInk, rect.X+rect.W-m.pad, ty)
			sourceW += m.gap
		}
		textX := rect.X + 2*m.pad + iconSize
		textRoom := rect.X + rect.W - m.pad - sourceW - textX
		ty := rect.Y + (rect.H-lhBody-lhCap)/2
		jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", app.Name, textRoom), L.ink, textX, ty)
		detail := app.Description
		if strings.TrimSpace(detail) == "" {
			detail = source
		}
		jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", detail, textRoom), L.muted, textX, ty+lhBody)
		jlxAddHit(id, rect, true, func(c *Config) {
			jlxOpenApp(c, app)
		})
	}
	jlxScrollMark(r, L, list, first, last-first, len(apps))
}

// jlxLibraryText adds typed text to the search and puts the highlight back on
// the field, so the caret the keyboard previews is the field being changed.
func jlxLibraryText(w *jlxWindow, text string) {
	if w.library == nil {
		w.library = &jlxLibrary{}
	}
	if text == "" || len([]rune(w.library.query))+len([]rune(text)) > 64 {
		return
	}
	w.library.query += text
	w.scroll = 0
	jlx.focusID = jlxWinID(w, "search")
}

// jlxLibraryKey is the library's share of a keyboard: the list's arrows, and
// Enter on the search field for the first match. Enter on a row is left to the
// shell, which presses the row that has the focus.
func jlxLibraryKey(w *jlxWindow, e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil {
		return false
	}
	switch e.Keysym.Sym {
	case sdl.K_UP:
		return jlxListStep(w, -1)
	case sdl.K_DOWN:
		return jlxListStep(w, 1)
	case sdl.K_PAGEUP:
		return jlxListPage(w, -1)
	case sdl.K_PAGEDOWN:
		return jlxListPage(w, 1)
	case sdl.K_RETURN, sdl.K_KP_ENTER:
		if w.library != nil && jlx.focusID == jlxWinID(w, "search") && strings.TrimSpace(w.library.query) != "" {
			jlxLibraryEnter(w, config)
			return true
		}
	}
	return false
}

func jlxLibraryBackspace(w *jlxWindow) {
	if w.library == nil {
		return
	}
	w.library.query = jlxDropLastRune(w.library.query)
	w.scroll = 0
	jlx.focusID = jlxWinID(w, "search")
}

// jlxLibraryEnter opens the first app the search found. With no search there
// is nothing to choose from, so Enter leaves the list as it is.
func jlxLibraryEnter(w *jlxWindow, config *Config) {
	if w.library == nil || strings.TrimSpace(w.library.query) == "" {
		return
	}
	if apps := jlxLibraryRows(w, config); len(apps) > 0 {
		// The list says Open, and Enter takes the same road a row press does:
		// a running app comes forward instead of leaving a second window.
		jlxOpenApp(config, apps[0])
	}
}

// jlxLaunchExternal starts a program the scanner found. .lnk and .url files
// go through the shell's handler; batch files get cmd.exe with the path quoted
// (winBatchCommand); scripts get sh. The program is detached and listed in
// Tasks, and JukaHub keeps the panel.
func jlxLaunchExternal(config *Config, app jlxApp) {
	path := strings.TrimSpace(app.Path)
	if path == "" {
		path = strings.TrimSpace(app.Exec)
	}
	clean, err := cleanUserPath(path)
	if err != nil || !isLaunchableAppPath(clean) || !appLaunchPathRE.MatchString(clean) {
		jlxNotice("That app is outside the folders "+jlxName()+" may start programs from.", true)
		return
	}
	info, err := os.Stat(clean)
	if err != nil || !info.Mode().IsRegular() {
		jlxNotice("Could not find "+filepath.Base(clean)+".", true)
		return
	}
	ext := strings.ToLower(filepath.Ext(clean))
	var cmd *exec.Cmd
	switch {
	case runtime.GOOS == "windows" && (ext == ".lnk" || ext == ".url"):
		cmd = hiddenCommand("rundll32", "url.dll,FileProtocolHandler", clean)
	case runtime.GOOS == "windows" && (ext == ".bat" || ext == ".cmd"):
		cmd, err = winBatchCommand(clean)
		if err != nil {
			jlxNotice(jlxName()+" cannot start "+filepath.Base(clean)+": "+err.Error(), true)
			return
		}
	case ext == ".sh":
		cmd = hiddenCommand("sh", "--", clean)
	case ext == ".exe":
		cmd = jlxExecCommand(clean)
	default:
		jlxNotice(jlxName()+" cannot start "+filepath.Base(clean)+" yet.", true)
		return
	}
	if cmd == nil {
		jlxNotice("Could not prepare "+filepath.Base(clean)+".", true)
		return
	}
	cmd.Dir = filepath.Dir(clean)
	startDetached(cmd)
	if err := cmd.Start(); err != nil {
		jlxNotice("Could not start "+app.Name+": "+err.Error(), true)
		return
	}
	jlxAddProc(app, cmd)
	jlxNotice("Opening "+app.Name+". Tasks lists it and can end it.", false)
	PlaySuccessSound()
}

// jlxAddProc puts a started program on the desktop's list and reaps it in the
// background. The list only ever holds live programs.
func jlxAddProc(app jlxApp, cmd *exec.Cmd) {
	p := &jlxProc{key: jlxAppKey(app), name: app.Name, cmd: cmd, started: time.Now()}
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
		jlxWakeFrame()
	}()
}
