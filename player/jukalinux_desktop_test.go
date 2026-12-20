package main

// jukalinux_desktop_test.go — the desktop's own surfaces: the tray clock's
// month card, the bare desktop's menu, and the folder Files can make.
// The every-screen layout test draws each of them (jukalinux_test.go).

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// TestJukaLinuxTrayClockOpensTheMonthCard drives the clock from the pad: the
// D-pad reaches the tray, A opens the card, the arrows, Today and Close are
// pressed as controls, the months roll the year both ways, B, X and a click
// outside behave, and the card fits a top and a vertical shelf.
func TestJukaLinuxTrayClockOpensTheMonthCard(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	jlxTestUser(t, "u1", "Stepan")
	g.frame()

	if _, ok := jlxNavByID("tb:clock"); !ok {
		t.Fatal("the tray clock is not a control the pad can reach")
	}
	g.walk("tb:clock")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if !jlx.clockOpen {
		t.Fatal("A on the tray clock did not open the month card")
	}
	g.frame()
	if !strings.HasPrefix(jlx.focusID, "clock:") {
		t.Fatalf("the D-pad's scope inside the card is %q", jlx.focusID)
	}
	for _, id := range []string{"clock:prev", "clock:next", "clock:today", "clock:close"} {
		if _, ok := jlxNavByID(id); !ok {
			t.Fatalf("the clock card draws no %q control", id)
		}
	}

	// The next arrow, pressed with A, turns the month.
	now := shotClock(time.Now())
	jlx.clockYear, jlx.clockMonth = now.Year(), now.Month()
	g.frame()
	g.walk("clock:next")
	g.press(sdl.CONTROLLER_BUTTON_A)
	wantYear, wantMonth := now.Year(), now.Month()
	if wantMonth == time.December {
		wantYear, wantMonth = wantYear+1, time.January
	} else {
		wantMonth++
	}
	if y, m := jlxClockShownMonth(); y != wantYear || m != wantMonth {
		t.Fatalf("next month from %s %d is %s %d, want %s %d", now.Month(), now.Year(), m, y, wantMonth, wantYear)
	}
	// December rolls the year, and the back arrow rolls it back.
	jlx.clockYear, jlx.clockMonth = 2026, time.December
	g.frame()
	g.walk("clock:next")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if y, m := jlxClockShownMonth(); y != 2027 || m != time.January {
		t.Fatalf("next month after December 2026 is %s %d, want January 2027", m, y)
	}
	jlx.clockYear, jlx.clockMonth = 2026, time.January
	g.frame()
	g.walk("clock:prev")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if y, m := jlxClockShownMonth(); y != 2025 || m != time.December {
		t.Fatalf("back from January 2026 is %s %d, want December 2025", m, y)
	}

	// Today, pressed with A, comes back to this month.
	g.walk("clock:today")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if y, m := jlxClockShownMonth(); y != now.Year() || m != now.Month() {
		t.Fatalf("Today shows %s %d, want %s %d", m, y, now.Month(), now.Year())
	}

	// Close is a button the pad can reach and press, and it hands the focus
	// back to the clock that opened the card.
	g.walk("clock:close")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if jlx.clockOpen {
		t.Fatal("the Close button did not close the clock card")
	}
	if jlx.focusID != "tb:clock" {
		t.Fatalf("after closing, the focus is %q, not the clock", jlx.focusID)
	}

	// A opens it again, and B leaves it.
	g.press(sdl.CONTROLLER_BUTTON_A)
	if !jlx.clockOpen {
		t.Fatal("A on the clock did not open the month card again")
	}
	g.press(sdl.CONTROLLER_BUTTON_B)
	if jlx.clockOpen {
		t.Fatal("B did not close the clock card")
	}

	// X on the clock opens the same card, as a menu button should.
	jlx.focusID = "tb:clock"
	g.press(sdl.CONTROLLER_BUTTON_X)
	if !jlx.clockOpen {
		t.Fatal("X on the tray clock did not open the month card")
	}
	// A press outside the card is the pointer's Back.
	outside := &sdl.MouseButtonEvent{Type: sdl.MOUSEBUTTONDOWN, Button: sdl.BUTTON_LEFT, X: 5, Y: 5}
	jlxMouseButton(outside, cfg)
	jlxMouseButton(&sdl.MouseButtonEvent{Type: sdl.MOUSEBUTTONUP, Button: sdl.BUTTON_LEFT, X: 5, Y: 5}, cfg)
	if jlx.clockOpen {
		t.Fatal("a click outside the card did not close it")
	}

	// The clock and the card hold up on a top shelf (the card opens under it)
	// and on a vertical shelf (the clock is a control there too).
	for _, edge := range []string{"top", "left"} {
		jlx.state.Taskbar = edge
		jlx.focusID = "dapp:0"
		jlx.navFocus = true
		g.frame()
		g.walk("tb:clock")
		g.press(sdl.CONTROLLER_BUTTON_A)
		if !jlx.clockOpen {
			t.Fatalf("%s shelf: A on the tray clock did not open the card", edge)
		}
		g.frame()
		var card sdl.Rect
		for _, h := range jlx.hits {
			if h.id == "clock:card" {
				card = h.rect
			}
		}
		if card.W < 1 || card.H < 1 {
			t.Fatalf("%s shelf: the card has no bounds", edge)
		}
		area := jlxWorkArea()
		if card.X < area.X || card.Y < area.Y || card.X+card.W > area.X+area.W || card.Y+card.H > area.Y+area.H {
			t.Fatalf("%s shelf: the card %+v is outside the work area %+v", edge, card, area)
		}
		if edge == "top" && card.Y < jlxM().bar {
			t.Fatalf("top shelf: the card starts at %d, under the %d-high shelf", card.Y, jlxM().bar)
		}
		g.press(sdl.CONTROLLER_BUTTON_B)
	}
	jlx.state.Taskbar = "bottom"
}

// TestJukaLinuxWallpaperGalleryPicksShippedPicture checks the visual gallery:
// every shipped picture has a preview card, a click applies it and saves it,
// the Settings row opens the gallery, and Auto returns to the theme picture.
func TestJukaLinuxWallpaperGalleryPicksShippedPicture(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	g.frame()
	hasApp := false
	for _, app := range jlxDesktopApps(g.cfg) {
		if app.Internal == "wallpapers" {
			hasApp = true
			break
		}
	}
	if !hasApp {
		t.Fatal("the desktop has no Wallpapers app")
	}
	jlxOpenWallpapers(g.cfg)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinWallpapers {
		t.Fatalf("Wallpapers opened %+v", w)
	}
	g.frame()
	choices := jlxWallpaperChoices()
	for i := range choices {
		id := jlxWinID(w, "row:"+strconv.Itoa(i))
		if _, ok := jlxNavByID(id); !ok {
			t.Fatalf("the gallery has no card for %q", choices[i].label)
		}
	}
	target := -1
	for i, c := range choices {
		if c.key == "neon-horizon" {
			target = i
			break
		}
	}
	if target < 0 {
		t.Fatal("the gallery has no Neon Horizon choice")
	}
	jlxE2EClick(t, g, jlxWinID(w, "row:"+strconv.Itoa(target)))
	if jlx.state.Wallpaper != "neon-horizon" || jlxWallpaperID() != "neon-horizon" {
		t.Fatalf("selecting Neon Horizon set state %q and drew %q", jlx.state.Wallpaper, jlxWallpaperID())
	}
	st, err := jlxLoadState(jlx.paths)
	if err != nil || st.Wallpaper != "neon-horizon" {
		t.Fatalf("saved state wallpaper = %q, %v; want neon-horizon", st.Wallpaper, err)
	}
	for _, wp := range themeWallpaperList {
		if jlxGalleryTexture(g.r, wp.id) == nil {
			t.Fatalf("the gallery could not load the preview for %q", wp.id)
		}
	}

	// The Settings row opens the same window.
	jlxWinClose(w, g.cfg)
	jlxOpenSettings(g.cfg)
	g.frame()
	sw := jlxWinTop()
	rowIdx := -1
	for i, row := range jlxSettingsRows(g.cfg) {
		if row.label == "Wallpaper gallery" {
			rowIdx = i
			break
		}
	}
	if sw == nil || sw.kind != jlxWinSettings || rowIdx < 0 {
		t.Fatalf("Settings has no Wallpaper gallery row (window %+v, row %d)", sw, rowIdx)
	}
	jlxE2EClick(t, g, jlxWinID(sw, "row:"+strconv.Itoa(rowIdx)))
	gw := jlxWinTop()
	if gw == nil || gw.kind != jlxWinWallpapers {
		t.Fatalf("the Settings row opened %+v, want the Wallpapers window", gw)
	}
	g.frame()
	jlxE2EClick(t, g, jlxWinID(gw, "row:0"))
	if jlx.state.Wallpaper != "" || jlxWallpaperID() != "midnight-aurora" {
		t.Fatalf("Auto set state %q and drew %q, want Auto / midnight-aurora", jlx.state.Wallpaper, jlxWallpaperID())
	}
}

// TestJukaLinuxBottomDockCentersAppIcons checks the macOS-style dock: the app
// icons sit centered between the Start mark and the status tray.
func TestJukaLinuxBottomDockCentersAppIcons(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	g.frame()
	items := jlxShelfItems(g.cfg)
	if len(items) < 2 {
		t.Fatalf("the shelf has %d items", len(items))
	}
	left, right := screenWidth, int32(0)
	for i := range items {
		h, ok := jlxNavByID(fmt.Sprintf("tb:%d", i))
		if !ok {
			t.Fatalf("the shelf has no control for item %d", i)
		}
		if h.rect.X < left {
			left = h.rect.X
		}
		if h.rect.X+h.rect.W > right {
			right = h.rect.X + h.rect.W
		}
	}
	if diff := (left+right)/2 - screenWidth/2; diff < -jlxS(4) || diff > jlxS(4) {
		t.Fatalf("the dock spans %d..%d, center %d is %d from the screen center", left, right, (left+right)/2, diff)
	}
	start, ok := jlxNavByID("tb:start")
	if !ok || start.rect.X+start.rect.W > left {
		t.Fatalf("the Start mark is not left of the dock: %+v, dock starts at %d", start.rect, left)
	}
	menu, ok := jlxNavByID("tb:menu")
	if !ok || menu.rect.X < right {
		t.Fatalf("the status tray is not right of the dock: menu at %+v, dock ends at %d", menu.rect, right)
	}
}

// TestJukaLinuxBareDesktopHasItsOwnMenu checks that a right click on the
// desktop opens the desktop's menu while the shelf keeps its own, and that a
// row of it does what it says.
func TestJukaLinuxBareDesktopHasItsOwnMenu(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	jlxTestUser(t, "u1", "Stepan")
	g.frame()

	// The middle of the desktop is empty: the icons fill columns from the
	// left and the shelf is at the bottom.
	x, y := screenWidth/2, screenHeight/2
	h := jlxHitAt(x, y)
	if h == nil || h.id != "desk:bg" {
		t.Fatalf("the middle of the desktop is %+v, not the bare desktop", h)
	}
	jlxRightClick(x, y, h, cfg)
	if !jlx.menu.open || jlx.taskbarMenu {
		t.Fatalf("a right click on the desktop opened menu=%v taskbar=%v", jlx.menu.open, jlx.taskbarMenu)
	}
	if !strings.EqualFold(jlx.menu.title, uiT("Desktop")) {
		t.Fatalf("the desktop menu is titled %q", jlx.menu.title)
	}
	for _, want := range []string{"New terminal", "Files", "Next theme", "Desktop settings", "Show desktop", "Lock"} {
		found := false
		for _, item := range jlx.menu.items {
			if item.label == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("the desktop menu has no %q row", want)
		}
	}

	// New terminal makes a terminal window and closes the menu through the
	// same hit a press uses.
	g.frame()
	row := g.menuRow("New terminal")
	hit, ok := jlxNavByID(row)
	if !ok {
		t.Fatalf("the %q row is not a control", row)
	}
	jlxActivateHit(&hit, cfg)
	if jlx.menu.open {
		t.Fatal("choosing New terminal left the menu open")
	}
	if w := jlxWinTop(); w == nil || w.kind != jlxWinTerm {
		t.Fatalf("New terminal opened %+v", jlxWinTop())
	}

	// The shelf's own strip still opens the shelf's menu.
	jlxWinCloseAll()
	g.frame()
	sx := screenWidth / 3
	sy := screenHeight - jlxM().bar/2
	sh := jlxHitAt(sx, sy)
	if sh == nil || sh.id != "tb:bg" {
		t.Fatalf("a point on the shelf is %+v, not the bare shelf", sh)
	}
	jlxRightClick(sx, sy, sh, cfg)
	if !jlx.taskbarMenu || jlx.menu.open {
		t.Fatalf("a right click on the shelf opened taskbar=%v menu=%v", jlx.taskbarMenu, jlx.menu.open)
	}
	jlxBack(cfg)
}

// TestJukaLinuxFilesMakesANewFolder checks the toolbar's New folder: the
// folder appears on disk, the list shows it, and a second press picks the
// next free name instead of a name that is already there.
func TestJukaLinuxFilesMakesANewFolder(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	home := jlxTestUser(t, "u1", "Stepan")
	jlxOpenFiles(cfg, home)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinFiles || w.files == nil {
		t.Fatalf("Files opened %+v", w)
	}
	g.frame()
	if _, ok := jlxNavByID(jlxWinID(w, "folder")); !ok {
		t.Fatal("the Files toolbar has no New folder button")
	}

	base := uiT("New folder")
	jlxFilesNewFolder(w)
	jlxFilesWait(w.files)
	g.frame()
	first := filepath.Join(home, base)
	if info, err := os.Stat(first); err != nil || !info.IsDir() {
		t.Fatalf("New folder made no %q: %v", base, err)
	}
	if idx := jlxFilesRowOf(w, base); idx < 0 {
		t.Fatalf("the list does not show %q", base)
	} else if jlx.focusID != jlxWinID(w, "row:"+strconv.Itoa(idx)) {
		t.Fatalf("the new folder's row is not focused: %q", jlx.focusID)
	}

	second := base + " 2"
	jlxFilesNewFolder(w)
	jlxFilesWait(w.files)
	g.frame()
	if info, err := os.Stat(filepath.Join(home, second)); err != nil || !info.IsDir() {
		t.Fatalf("the second New folder made no %q: %v", second, err)
	}
	if idx := jlxFilesRowOf(w, second); idx < 0 {
		t.Fatalf("the list does not show %q", second)
	} else if jlx.focusID != jlxWinID(w, "row:"+strconv.Itoa(idx)) {
		t.Fatalf("the second folder's row is not focused: %q", jlx.focusID)
	}

	// The window menu has the same action, so a pad reaches it from X too.
	jlxWinMenu(w, 40, 60)
	found := false
	for _, item := range jlx.menu.items {
		if item.label == "New folder" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("the Files window menu has no New folder row")
	}
	jlx.menu.open = false
}

// jlxFilesRowOf is the row a folder has in a Files window, or -1.
func TestJukaLinuxFilesAsyncStaleResult(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	first := t.TempDir()
	second := t.TempDir()
	os.WriteFile(filepath.Join(first, "a.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(second, "b.txt"), []byte("y"), 0o644)
	jlxOpenFiles(g.cfg, first)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinFiles {
		t.Fatal("no files window")
	}
	jlxFilesGo(w, first)
	jlxFilesGo(w, second)
	jlxFilesWait(w.files)
	g.frame()
	w.files.mu.Lock()
	dir := w.files.dir
	w.files.mu.Unlock()
	if dir != second {
		t.Fatalf("stale result won: got %s, want %s", dir, second)
	}
}

// jlxTestFileKey sends one keyboard event to the desktop.
func jlxTestFileKey(cfg *Config, sym sdl.Keycode, mod uint16) bool {
	return jlxKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sym, Mod: mod}}, cfg)
}

// TestJukaLinuxGlobalTopBarAndControlCenter drives the macOS-style top bar and
// its quick-settings panel: the bar menu, the active window title and menu,
// Control Center by pointer, pad and keyboard, its switches, wallpaper and
// notifications rows, and the session Lock button.
func TestJukaLinuxGlobalTopBarAndControlCenter(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	g.frame()
	for _, id := range []string{"gmb:menu", "gmb:title", "gmb:control", "gmb:notify", "gmb:clock"} {
		if _, ok := jlxNavByID(id); !ok {
			t.Fatalf("the top bar draws no %q control", id)
		}
	}
	// The brand mark opens the desktop's global menu.
	g.walk("gmb:menu")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if !jlx.menu.open || jlx.menu.title != jlxName() {
		t.Fatalf("the top bar menu = open:%v title:%q, want %q", jlx.menu.open, jlx.menu.title, jlxName())
	}
	if !jlxTestFileKey(g.cfg, sdl.K_ESCAPE, 0) || jlx.menu.open {
		t.Fatal("Esc did not close the top bar menu")
	}

	// X on a top-bar control opens that control's own surface, not the
	// shelf menu: the clock card, then the Control Center.
	g.walk("gmb:clock")
	g.press(sdl.CONTROLLER_BUTTON_X)
	if !jlx.clockOpen {
		t.Fatal("X on the top bar clock did not open the month card")
	}
	g.press(sdl.CONTROLLER_BUTTON_B)
	if jlx.clockOpen {
		t.Fatal("B did not close the top bar clock card")
	}
	g.walk("gmb:control")
	g.press(sdl.CONTROLLER_BUTTON_X)
	if !jlx.controlCenter {
		t.Fatal("X on the top bar Control Center control did not open the panel")
	}
	g.press(sdl.CONTROLLER_BUTTON_B)
	if jlx.controlCenter {
		t.Fatal("B did not close Control Center opened with X")
	}

	// A window's title is shown on the bar, and a click opens its own menu.
	jlxOpenTerminal(g.cfg, "")
	term := jlxWinTop()
	g.frame()
	if icon, title := jlxGlobalTitle(); title != term.title || icon != term.icon {
		t.Fatalf("top bar title = %q/%q, want %q/%q", title, icon, term.title, term.icon)
	}
	if h, ok := jlxNavByID("gmb:title"); !ok {
		t.Fatal("the top bar title is not a hit while a window is open")
	} else {
		x, y := h.center()
		jlxPointerDown(x, y, false, g.cfg)
		jlxPointerUp(x, y)
	}
	if !jlx.menu.open || jlx.menu.title != term.title {
		t.Fatalf("top bar title menu = open:%v title:%q, want the window menu %q", jlx.menu.open, jlx.menu.title, term.title)
	}
	jlx.menu.open = false

	// A click on the bar's Control Center button opens the panel and keeps
	// the window behind it in front.
	if h, ok := jlxNavByID("gmb:control"); !ok {
		t.Fatal("the top bar Control Center control is missing")
	} else {
		x, y := h.center()
		jlxPointerDown(x, y, false, g.cfg)
		jlxPointerUp(x, y)
	}
	if !jlx.controlCenter {
		t.Fatal("the top bar Control Center button did not open the panel")
	}
	if jlx.activeWin != term.id {
		t.Fatal("Control Center took the focus from the window behind it")
	}
	g.frame()
	for _, id := range []string{"cc:tile:theme", "cc:tile:dnd", "cc:tile:sound", "cc:tile:display", "cc:wallpaper", "cc:notify", "cc:lock", "cc:settings"} {
		if _, ok := jlxNavByID(id); !ok {
			t.Fatalf("Control Center draws no %q control", id)
		}
	}
	g.walk("cc:tile:dnd")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if !jlxNc.dndOn() {
		t.Fatal("the Do not disturb tile did not turn Do not disturb on")
	}
	g.press(sdl.CONTROLLER_BUTTON_A)
	if jlxNc.dndOn() {
		t.Fatal("the Do not disturb tile did not turn Do not disturb off")
	}

	// Sound and Display use the desktop's existing mute and dim controls.
	oldVolNow, oldVolToggle := jlxCCVolumeNow, jlxCCVolumeToggle
	oldBriNow, oldBriToggle := jlxCCBrightnessNow, jlxCCBrightnessToggle
	defer func() {
		jlxCCVolumeNow, jlxCCVolumeToggle = oldVolNow, oldVolToggle
		jlxCCBrightnessNow, jlxCCBrightnessToggle = oldBriNow, oldBriToggle
	}()
	vol, muted, volToggles := 40, false, 0
	jlxCCVolumeNow = func() (int, bool) { return vol, true }
	jlxCCVolumeToggle = func(*Config) int {
		volToggles++
		muted = !muted
		if muted {
			vol = 0
		} else {
			vol = 40
		}
		return vol
	}
	g.walk("cc:tile:sound")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if volToggles != 1 || !muted {
		t.Fatalf("Sound tile toggles=%d muted=%v, want one mute", volToggles, muted)
	}
	briToggles := 0
	jlxCCBrightnessNow = func() (int, bool) { return 80, true }
	jlxCCBrightnessToggle = func(*Config) int { briToggles++; return 0 }
	g.walk("cc:tile:display")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if briToggles != 1 {
		t.Fatalf("Display tile toggles=%d, want one dim toggle", briToggles)
	}

	// The keyboard shortcut toggles the panel from anywhere on the desktop.
	if !jlxTestFileKey(g.cfg, sdl.K_c, sdl.KMOD_GUI|sdl.KMOD_SHIFT) || jlx.controlCenter {
		t.Fatal("Super+Shift+C did not close Control Center")
	}
	if !jlxTestFileKey(g.cfg, sdl.K_c, sdl.KMOD_GUI|sdl.KMOD_SHIFT) || !jlx.controlCenter {
		t.Fatal("Super+Shift+C did not open Control Center")
	}
	g.frame()
	// The Wallpaper row opens the gallery and closes the panel.
	g.walk("cc:wallpaper")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if jlx.controlCenter {
		t.Fatal("the Wallpaper row left Control Center open")
	}
	if top := jlxWinTop(); top == nil || top.kind != jlxWinWallpapers {
		t.Fatal("the Wallpaper row did not open the Wallpapers gallery")
	}
	jlxWinClose(jlxWinTop(), g.cfg)

	// The Notifications row opens the notification center;
	// B closes Control Center and gives the window its focus again.
	if !jlxTestFileKey(g.cfg, sdl.K_c, sdl.KMOD_GUI|sdl.KMOD_SHIFT) || !jlx.controlCenter {
		t.Fatal("Super+Shift+C did not reopen Control Center")
	}
	g.frame()
	g.walk("cc:notify")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if !jlx.notifyPanel || jlx.controlCenter {
		t.Fatalf("the Notifications row = panel:%v control:%v, want the notification center", jlx.notifyPanel, jlx.controlCenter)
	}
	jlxNotifyPanelClose()
	if !jlxTestFileKey(g.cfg, sdl.K_n, sdl.KMOD_GUI) || !jlx.notifyPanel {
		t.Fatal("Super+N did not reopen the notification center")
	}
	jlxNotifyPanelClose()
	if !jlxTestFileKey(g.cfg, sdl.K_c, sdl.KMOD_GUI|sdl.KMOD_SHIFT) || !jlx.controlCenter {
		t.Fatal("Super+Shift+C did not open Control Center for the pad test")
	}
	g.frame()
	g.press(sdl.CONTROLLER_BUTTON_B)
	if jlx.controlCenter {
		t.Fatal("B did not close Control Center")
	}
	if jlx.focusID != term.focus {
		t.Fatalf("closing Control Center left the focus on %q, want the window's %q", jlx.focusID, term.focus)
	}

	// Lock is the session action on the panel's footer.
	if !jlxTestFileKey(g.cfg, sdl.K_c, sdl.KMOD_GUI|sdl.KMOD_SHIFT) || !jlx.controlCenter {
		t.Fatal("Super+Shift+C did not open Control Center for Lock")
	}
	g.frame()
	g.walk("cc:lock")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if jlx.screen != jlxScreenLogin || jlx.controlCenter {
		t.Fatalf("Lock left screen=%v controlCenter=%v, want the sign-in screen", jlx.screen, jlx.controlCenter)
	}
}

// TestJukaLinuxStartPadOpensControlCenterWithWindow keeps the quick-settings
// panel reachable on a pad-only device while a window owns the D-pad: Menu
// opens Start, and Start's Control Center row opens the panel.
func TestJukaLinuxStartPadOpensControlCenterWithWindow(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenTerminal(g.cfg, "")
	active := jlx.activeWin
	g.frame()
	g.press(sdl.CONTROLLER_BUTTON_GUIDE)
	if !jlx.startOpen {
		t.Fatal("Menu did not open Start while a window had the focus")
	}
	if _, ok := jlxNavByID("start:cc"); !ok {
		t.Fatal("Start drew no Control Center row")
	}
	g.walk("start:cc")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if !jlx.controlCenter {
		t.Fatal("A on Start's Control Center row did not open the panel")
	}
	if jlx.startOpen {
		t.Fatal("opening Control Center left Start behind it")
	}
	if jlx.activeWin != active {
		t.Fatal("opening Control Center changed the active window")
	}
	if jlx.focusID != "cc:tile:theme" {
		t.Fatalf("Control Center opened with the focus on %q", jlx.focusID)
	}
	g.press(sdl.CONTROLLER_BUTTON_B)
	if jlx.controlCenter {
		t.Fatal("B did not close Control Center")
	}
	if jlx.activeWin != active {
		t.Fatal("closing Control Center changed the active window")
	}
}

// jlxTestOpenFolder puts a Files window on dir and waits for its list.
func jlxTestOpenFolder(t *testing.T, g *jlxTestRig, w *jlxWindow, dir string) {
	t.Helper()
	jlxFilesGo(w, dir)
	jlxFilesWait(w.files)
	g.frame()
}

// jlxTestFocusFile puts the focus on a row by name in the open Files
// window, the way the D-pad does, and draws the frame.
func jlxTestFocusFile(t *testing.T, g *jlxTestRig, w *jlxWindow, name string) {
	t.Helper()
	if !jlxFilesFocusName(w, name) {
		t.Fatalf("the Files list has no row %q", name)
	}
	g.frame()
}

// jlxTestFileAction opens a Files row's Actions submenu with the pad and
// presses the named row in it.
func jlxTestFileAction(t *testing.T, g *jlxTestRig, w *jlxWindow, name, label string) {
	t.Helper()
	jlxTestFocusFile(t, g, w, name)
	g.press(sdl.CONTROLLER_BUTTON_X)
	if !jlx.menu.open {
		t.Fatal("X did not open the Files window menu")
	}
	actions := -1
	for i, item := range jlx.menu.items {
		if item.label == "Actions" {
			actions = i
			break
		}
	}
	if actions < 0 {
		t.Fatalf("the Files window menu has no Actions row: %+v", jlx.menu.items)
	}
	g.walk("menu:" + strconv.Itoa(actions))
	g.press(sdl.CONTROLLER_BUTTON_A)
	if !jlx.menu.open {
		t.Fatal("Actions did not open the entry menu")
	}
	idx := -1
	for i, item := range jlx.menu.items {
		if item.label == label {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatalf("the entry menu has no %q row: %+v", label, jlx.menu.items)
	}
	g.walk("menu:" + strconv.Itoa(idx))
	g.press(sdl.CONTROLLER_BUTTON_A)
	jlxFilesWait(w.files)
	g.frame()
}

// TestJukaLinuxFilesCopiesPastesAndRenames drives the Files item actions:
// Ctrl+C/Ctrl+V copies a file and a folder (with a second name on clash),
// a folder cannot be copied into itself, Ctrl+X/Ctrl+V moves a file, the
// window menu's Actions submenu renames through the on-screen keyboard, and
// Delete moves a file and a folder to the user's Trash.
func TestJukaLinuxFilesCopiesPastesAndRenames(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	home := jlxTestUser(t, "u1", "Stepan")
	os.WriteFile(filepath.Join(home, "alpha.txt"), []byte("one"), 0o644)
	os.MkdirAll(filepath.Join(home, "Other"), 0o755)
	os.MkdirAll(filepath.Join(home, "Docs", "Sub"), 0o755)
	os.WriteFile(filepath.Join(home, "Docs", "Sub", "note.txt"), []byte("deep"), 0o644)

	jlxOpenFiles(cfg, home)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinFiles {
		t.Fatal("Files did not open")
	}
	jlxFilesWait(w.files)
	g.frame()

	// Ctrl+C copies alpha.txt; Ctrl+V in the same folder makes "alpha 2.txt".
	jlxTestFocusFile(t, g, w, "alpha.txt")
	if !jlxTestFileKey(cfg, sdl.K_c, sdl.KMOD_CTRL) {
		t.Fatal("Ctrl+C was not taken in Files")
	}
	if got := filepath.Clean(jlx.fileClip.path); got != filepath.Join(home, "alpha.txt") || jlx.fileClip.cut {
		t.Fatalf("Ctrl+C put %+v on the clipboard", jlx.fileClip)
	}
	if !jlxTestFileKey(cfg, sdl.K_v, sdl.KMOD_CTRL) {
		t.Fatal("Ctrl+V was not taken in Files")
	}
	jlxFilesWait(w.files)
	g.frame()
	if data, err := os.ReadFile(filepath.Join(home, "alpha 2.txt")); err != nil || string(data) != "one" {
		t.Fatalf("same-folder copy is %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(home, "alpha.txt")); err != nil || string(data) != "one" {
		t.Fatalf("the copied original changed: %q, %v", data, err)
	}
	if idx := jlxFilesRowOf(w, "alpha 2.txt"); idx < 0 || jlx.focusID != jlxWinID(w, "row:"+strconv.Itoa(idx)) {
		t.Fatalf("the pasted copy is not focused: %q (row %d)", jlx.focusID, idx)
	}

	// Copy Docs into Other, including its subfolder.
	jlxTestFocusFile(t, g, w, "Docs")
	jlxTestFileKey(cfg, sdl.K_c, sdl.KMOD_CTRL)
	jlxTestOpenFolder(t, g, w, filepath.Join(home, "Other"))
	jlxTestFileKey(cfg, sdl.K_v, sdl.KMOD_CTRL)
	jlxFilesWait(w.files)
	g.frame()
	if data, err := os.ReadFile(filepath.Join(home, "Other", "Docs", "Sub", "note.txt")); err != nil || string(data) != "deep" {
		t.Fatalf("folder copy is %q, %v", data, err)
	}

	// A folder cannot be copied into itself.
	jlxTestOpenFolder(t, g, w, filepath.Join(home, "Docs"))
	jlxTestFileKey(cfg, sdl.K_v, sdl.KMOD_CTRL)
	if !jlx.noticeBad || !strings.Contains(jlx.notice, "itself") {
		t.Fatalf("copying a folder into itself said %q (bad %v)", jlx.notice, jlx.noticeBad)
	}
	if _, err := os.Stat(filepath.Join(home, "Docs", "Docs")); !os.IsNotExist(err) {
		t.Fatalf("copying a folder into itself made something: %v", err)
	}

	// Ctrl+X then Ctrl+V moves a file and clears the clipboard.
	jlxTestOpenFolder(t, g, w, home)
	os.WriteFile(filepath.Join(home, "move.txt"), []byte("move"), 0o644)
	jlxTestOpenFolder(t, g, w, home)
	jlxTestFocusFile(t, g, w, "move.txt")
	jlxTestFileKey(cfg, sdl.K_x, sdl.KMOD_CTRL)
	if !jlx.fileClip.cut {
		t.Fatal("Ctrl+X did not mark the clipboard as cut")
	}
	jlxTestOpenFolder(t, g, w, filepath.Join(home, "Other"))
	jlxTestFileKey(cfg, sdl.K_v, sdl.KMOD_CTRL)
	jlxFilesWait(w.files)
	g.frame()
	if data, err := os.ReadFile(filepath.Join(home, "Other", "move.txt")); err != nil || string(data) != "move" {
		t.Fatalf("moved file is %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(home, "move.txt")); !os.IsNotExist(err) {
		t.Fatalf("the moved file is still in its old folder: %v", err)
	}
	if jlx.fileClip.path != "" {
		t.Fatalf("a finished cut left %q on the clipboard", jlx.fileClip.path)
	}

	// Rename through the pad's X menu: X opens the window menu, A opens
	// Actions, and A on Rename opens the on-screen keyboard. Typing replaces
	// the selected old name; Enter renames the file on disk.
	jlxTestOpenFolder(t, g, w, home)
	os.WriteFile(filepath.Join(home, "old.txt"), []byte("hello"), 0o644)
	jlxTestOpenFolder(t, g, w, home)
	jlxTestFocusFile(t, g, w, "old.txt")
	g.press(sdl.CONTROLLER_BUTTON_X)
	if !jlx.menu.open {
		t.Fatal("X did not open the Files window menu")
	}
	actions := -1
	for i, item := range jlx.menu.items {
		if item.label == "Actions" {
			actions = i
			break
		}
	}
	if actions < 0 {
		t.Fatalf("the Files window menu has no Actions row: %+v", jlx.menu.items)
	}
	g.walk("menu:" + strconv.Itoa(actions))
	g.press(sdl.CONTROLLER_BUTTON_A)
	if !jlx.menu.open {
		t.Fatal("Actions did not open the entry menu")
	}
	rename := -1
	for i, item := range jlx.menu.items {
		if item.label == "Rename" {
			rename = i
			break
		}
	}
	if rename < 0 {
		t.Fatalf("the entry menu has no Rename row: %+v", jlx.menu.items)
	}
	g.walk("menu:" + strconv.Itoa(rename))
	g.press(sdl.CONTROLLER_BUTTON_A)
	w = jlxWinTop()
	if w == nil || w.kind != jlxWinFiles || w.files == nil {
		t.Fatal("Files disappeared after Rename")
	}
	w.files.mu.Lock()
	renaming, from, typed := w.files.renameActive, w.files.renameFrom, w.files.renameName
	w.files.mu.Unlock()
	if !renaming || from != "old.txt" || typed != "old.txt" {
		t.Fatalf("Rename did not start on old.txt: active=%v from=%q name=%q", renaming, from, typed)
	}
	if !jlx.kb.active {
		t.Fatal("Rename did not bring up the on-screen keyboard for the pad")
	}
	jlxWinText(w, "new.txt")
	w.files.mu.Lock()
	typed = w.files.renameName
	w.files.mu.Unlock()
	if typed != "new.txt" {
		t.Fatalf("typing into Rename gave %q, want the old name replaced", typed)
	}
	jlxWinEnter(w, cfg)
	jlxFilesWait(w.files)
	g.frame()
	if data, err := os.ReadFile(filepath.Join(home, "new.txt")); err != nil || string(data) != "hello" {
		t.Fatalf("renamed file is %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(home, "old.txt")); !os.IsNotExist(err) {
		t.Fatalf("the old name still exists: %v", err)
	}
	if idx := jlxFilesRowOf(w, "new.txt"); idx < 0 || jlx.focusID != jlxWinID(w, "row:"+strconv.Itoa(idx)) {
		t.Fatalf("the renamed file is not focused: %q (row %d)", jlx.focusID, idx)
	}
	if jlx.kb.active {
		t.Fatal("the keyboard stayed open after Rename")
	}

	// A name that is already taken is refused, and B cancels the field.
	os.WriteFile(filepath.Join(home, "taken.txt"), []byte("t"), 0o644)
	jlxTestOpenFolder(t, g, w, home)
	jlxTestFocusFile(t, g, w, "new.txt")
	if !jlxTestFileKey(cfg, sdl.K_F2, 0) {
		t.Fatal("F2 did not start Rename")
	}
	jlxWinText(w, "taken.txt")
	jlxWinEnter(w, cfg)
	if !jlx.noticeBad || !strings.Contains(jlx.notice, "already") {
		t.Fatalf("renaming onto an existing file said %q (bad %v)", jlx.notice, jlx.noticeBad)
	}
	w.files.mu.Lock()
	still := w.files.renameActive
	w.files.mu.Unlock()
	if !still {
		t.Fatal("a refused rename closed the field")
	}
	if !jlxWinBack(w, cfg) {
		t.Fatal("B did not cancel Rename")
	}
	w.files.mu.Lock()
	still = w.files.renameActive
	w.files.mu.Unlock()
	if still {
		t.Fatal("B left Rename open")
	}

	// Delete moves a file and a folder to the user's Trash with a record.
	os.WriteFile(filepath.Join(home, "victim.txt"), []byte("gone"), 0o644)
	os.MkdirAll(filepath.Join(home, "Box", "Inner"), 0o755)
	os.WriteFile(filepath.Join(home, "Box", "Inner", "child.txt"), []byte("kid"), 0o644)
	jlxTestOpenFolder(t, g, w, home)
	jlxTestFocusFile(t, g, w, "victim.txt")
	if !jlxTestFileKey(cfg, sdl.K_DELETE, 0) {
		t.Fatal("Delete did not act on the focused file")
	}
	jlxFilesWait(w.files)
	g.frame()
	if _, err := os.Stat(filepath.Join(home, "victim.txt")); !os.IsNotExist(err) {
		t.Fatalf("the deleted file is still there: %v", err)
	}
	trashDir := filepath.Join(home, ".local", "share", "Trash")
	if data, err := os.ReadFile(filepath.Join(trashDir, "files", "victim.txt")); err != nil || string(data) != "gone" {
		t.Fatalf("the file is not in Trash: %q, %v", data, err)
	}
	info, err := os.ReadFile(filepath.Join(trashDir, "info", "victim.txt.trashinfo"))
	if err != nil || !strings.Contains(string(info), "victim.txt") || !strings.Contains(string(info), "[Trash Info]") {
		t.Fatalf("the Trash record is %q, %v", info, err)
	}
	if jlx.noticeBad || !strings.Contains(jlx.notice, "Trash") {
		t.Fatalf("Delete said %q (bad %v)", jlx.notice, jlx.noticeBad)
	}

	jlxTestFocusFile(t, g, w, "Box")
	if !jlxTestFileKey(cfg, sdl.K_DELETE, 0) {
		t.Fatal("Delete did not act on the focused folder")
	}
	jlxFilesWait(w.files)
	g.frame()
	if data, err := os.ReadFile(filepath.Join(trashDir, "files", "Box", "Inner", "child.txt")); err != nil || string(data) != "kid" {
		t.Fatalf("the folder is not in Trash: %q, %v", data, err)
	}

	// Restore from Trash puts an item back where its record says it came
	// from, through the same Actions submenu. A file in the way is never
	// overwritten.
	jlxTestOpenFolder(t, g, w, filepath.Join(trashDir, "files"))
	jlxTestFileAction(t, g, w, "victim.txt", "Restore")
	if data, err := os.ReadFile(filepath.Join(home, "victim.txt")); err != nil || string(data) != "gone" {
		t.Fatalf("the restored file is %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(trashDir, "files", "victim.txt")); !os.IsNotExist(err) {
		t.Fatalf("the restored file is still in Trash: %v", err)
	}
	if _, err := os.Stat(filepath.Join(trashDir, "info", "victim.txt.trashinfo")); !os.IsNotExist(err) {
		t.Fatalf("the restored file kept its Trash record: %v", err)
	}
	if !strings.Contains(jlx.notice, "Restored") || jlx.noticeBad {
		t.Fatalf("Restore said %q (bad %v)", jlx.notice, jlx.noticeBad)
	}
	jlxTestFileAction(t, g, w, "Box", "Restore")
	if data, err := os.ReadFile(filepath.Join(home, "Box", "Inner", "child.txt")); err != nil || string(data) != "kid" {
		t.Fatalf("the restored folder is %q, %v", data, err)
	}

	// Delete again, put a new file in its place and try to restore: the file
	// in the folder wins and the trashed one waits.
	jlxTestOpenFolder(t, g, w, home)
	jlxTestFocusFile(t, g, w, "victim.txt")
	if !jlxTestFileKey(cfg, sdl.K_DELETE, 0) {
		t.Fatal("Delete did not move victim.txt to Trash again")
	}
	jlxFilesWait(w.files)
	g.frame()
	os.WriteFile(filepath.Join(home, "victim.txt"), []byte("new"), 0o644)
	jlxTestOpenFolder(t, g, w, filepath.Join(trashDir, "files"))
	jlxTestFileAction(t, g, w, "victim.txt", "Restore")
	if !jlx.noticeBad || !strings.Contains(jlx.notice, "already") {
		t.Fatalf("restoring over a file said %q (bad %v)", jlx.notice, jlx.noticeBad)
	}
	if data, err := os.ReadFile(filepath.Join(home, "victim.txt")); err != nil || string(data) != "new" {
		t.Fatalf("Restore overwrote the file in the way: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(trashDir, "files", "victim.txt")); err != nil {
		t.Fatalf("the refused restore lost the trashed file: %v", err)
	}

	// Empty Trash, the shelf's own action, removes what Files put there.
	jlxEmptyTrash() // removes in the background
	var left int
	for i := 0; i < 200; i++ {
		entries, err := os.ReadDir(filepath.Join(trashDir, "files"))
		if left = len(entries); err == nil && left == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if left != 0 {
		t.Fatalf("Empty Trash left %d files", left)
	}
}

func jlxFilesRowOf(w *jlxWindow, name string) int {
	if w == nil || w.files == nil {
		return -1
	}
	w.files.mu.Lock()
	defer w.files.mu.Unlock()
	for i, entry := range w.files.entries {
		if entry.name == name {
			return i
		}
	}
	return -1
}

// TestJukaLinuxWindowSnapGeometryAndWindowList drives maximize, half snaps and
// restore from the keyboard, the pad and the pointer. Each state checks the
// exact frame rectangle and the pre-snap geometry a restore gives back, and
// checks that the shelf mark, Tasks window list and switcher card say where
// the window sits.
func TestJukaLinuxWindowSnapGeometryAndWindowList(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	cfg := g.cfg
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenSettings(cfg)
	w := jlxWinTop()
	if w == nil {
		t.Fatal("Settings did not open a window")
	}
	area := jlxWorkArea()
	start := jlxWinFrame(w)
	full := sdl.Rect{X: area.X, Y: area.Y, W: area.W, H: area.H}
	left := sdl.Rect{X: area.X, Y: area.Y, W: area.W / 2, H: area.H}
	right := sdl.Rect{X: area.X + area.W/2, Y: area.Y, W: area.W - area.W/2, H: area.H}

	check := func(step string, wantPlace int, wantFrame sdl.Rect) {
		t.Helper()
		if w.place != wantPlace || jlxWinFrame(w) != wantFrame {
			t.Fatalf("%s: place %d, frame %+v; want place %d, frame %+v", step, w.place, jlxWinFrame(w), wantPlace, wantFrame)
		}
		if wantPlace == jlxPlaceNormal && w.rect != start {
			t.Fatalf("%s: restored rect %+v, want the pre-snap rect %+v", step, w.rect, start)
		}
		if jlx.activeWin != w.id {
			t.Fatalf("%s: the window lost the focus", step)
		}

		// The shelf (taskbar) item follows the window's placement.
		shelfFound := false
		for _, it := range jlxShelfItems(cfg) {
			if it.key != "settings" {
				continue
			}
			shelfFound = true
			if it.place != wantPlace {
				t.Fatalf("%s: shelf item place %d, want %d", step, it.place, wantPlace)
			}
		}
		if !shelfFound {
			t.Fatalf("%s: no Settings item on the shelf", step)
		}

		// Tasks' window list names the geometry.
		wantDetail := "Window"
		switch wantPlace {
		case jlxPlaceMax:
			wantDetail = "Window, maximized"
		case jlxPlaceLeft:
			wantDetail = "Window, left half"
		case jlxPlaceRight:
			wantDetail = "Window, right half"
		}
		taskFound := false
		for _, row := range jlxTaskRows() {
			if row.label == w.title {
				taskFound = true
				if row.detail != wantDetail {
					t.Fatalf("%s: Tasks detail %q, want %q", step, row.detail, wantDetail)
				}
				break
			}
		}
		if !taskFound {
			t.Fatalf("%s: Tasks has no %q row", step, w.title)
		}

		// The switcher's card names the geometry after its focus state.
		wantState := "In front"
		switch wantPlace {
		case jlxPlaceMax:
			wantState = "In front · Maximized"
		case jlxPlaceLeft:
			wantState = "In front · Left half"
		case jlxPlaceRight:
			wantState = "In front · Right half"
		}
		if got := jlxWindowState(w); got != wantState {
			t.Fatalf("%s: switcher state %q, want %q", step, got, wantState)
		}
		g.frame()
	}

	key := func(sym sdl.Keycode) {
		t.Helper()
		if !jlxKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sym, Mod: sdl.KMOD_GUI}}, cfg) {
			t.Fatalf("Super+%v was not taken", sym)
		}
		g.frame()
	}
	check("initial", jlxPlaceNormal, start)

	// Keyboard: maximize and restore, then both halves and restore, and a
	// chain of snaps that still restores the original floating rect.
	key(sdl.K_UP)
	check("Super+Up maximize", jlxPlaceMax, full)
	key(sdl.K_DOWN)
	check("Super+Down restore from maximize", jlxPlaceNormal, start)
	key(sdl.K_LEFT)
	check("Super+Left snap", jlxPlaceLeft, left)
	key(sdl.K_DOWN)
	check("Super+Down restore from left half", jlxPlaceNormal, start)
	key(sdl.K_RIGHT)
	check("Super+Right snap", jlxPlaceRight, right)
	key(sdl.K_DOWN)
	check("Super+Down restore from right half", jlxPlaceNormal, start)
	key(sdl.K_LEFT)
	key(sdl.K_RIGHT)
	key(sdl.K_UP)
	check("Super chords chain to maximize", jlxPlaceMax, full)
	key(sdl.K_DOWN)
	check("Super+Down after chained snaps", jlxPlaceNormal, start)

	// Pad: Y toggles maximize and restore.
	g.press(sdl.CONTROLLER_BUTTON_Y)
	check("pad Y maximize", jlxPlaceMax, full)
	g.press(sdl.CONTROLLER_BUTTON_Y)
	check("pad Y restore", jlxPlaceNormal, start)

	// Pad window menu: Maximize, Snap left and Snap right, with Restore size
	// after each. Choosing the menu walks it with the D-pad, as a pad does.
	menuPick := func(label string) {
		t.Helper()
		g.press(sdl.CONTROLLER_BUTTON_X)
		if !jlx.menu.open {
			t.Fatalf("X did not open the window menu for %q", label)
		}
		g.walk(g.menuRow(label))
		g.press(sdl.CONTROLLER_BUTTON_A)
		g.frame()
	}
	menuPick("Snap left")
	check("pad menu Snap left", jlxPlaceLeft, left)
	menuPick("Restore size")
	check("pad menu Restore size from left", jlxPlaceNormal, start)
	menuPick("Snap right")
	check("pad menu Snap right", jlxPlaceRight, right)
	menuPick("Restore size")
	check("pad menu Restore size from right", jlxPlaceNormal, start)
	menuPick("Maximize")
	check("pad menu Maximize", jlxPlaceMax, full)
	menuPick("Restore size")
	check("pad menu Restore size from maximize", jlxPlaceNormal, start)

	// Pointer: double-clicking the title bar maximizes it and double-clicking
	// again brings back the exact rect it had before.
	doubleClickTitle := func() {
		t.Helper()
		g.frame()
		frame := jlxWinFrame(w)
		px, py := frame.X+frame.W/3, frame.Y+jlxM().titleH/2
		for i := 0; i < 2; i++ {
			jlxPointerDown(px, py, false, cfg)
			jlxPointerUp(px, py)
		}
		g.frame()
	}
	doubleClickTitle()
	check("pointer double-click maximize", jlxPlaceMax, full)
	doubleClickTitle()
	check("pointer double-click restore", jlxPlaceNormal, start)

	// Pointer drag to an edge snaps; restoring with the keyboard returns to
	// the rect from before the drag, not to the edge it was dropped on.
	dragTitleTo := func(toX, toY int32) {
		t.Helper()
		g.frame()
		frame := jlxWinFrame(w)
		px, py := frame.X+frame.W/3, frame.Y+jlxM().titleH/2
		jlxPointerDown(px, py, false, cfg)
		jlxMouseMotion(toX, toY)
		jlxPointerUp(toX, toY)
		g.frame()
	}
	dragTitleTo(area.X+area.W-1, area.Y+area.H/2)
	check("pointer drag right edge", jlxPlaceRight, right)
	key(sdl.K_DOWN)
	check("restore after pointer right snap", jlxPlaceNormal, start)

	dragTitleTo(area.X, area.Y+area.H/2)
	check("pointer drag left edge", jlxPlaceLeft, left)
	// Drag the snapped window to the other edge: the restore rect stays the
	// original floating rect.
	dragTitleTo(area.X+area.W-1, area.Y+area.H/2)
	check("pointer drag left snap to right edge", jlxPlaceRight, right)
	key(sdl.K_DOWN)
	check("restore after left-to-right pointer snap", jlxPlaceNormal, start)

	dragTitleTo(area.X+area.W/2, area.Y)
	check("pointer drag top edge maximize", jlxPlaceMax, full)
	key(sdl.K_DOWN)
	check("restore after pointer top snap", jlxPlaceNormal, start)
}

// TestJukaLinuxDesktopMenuRowsAreReachable keeps the menu honest for a pad:
// every row it draws is a control the D-pad can walk to (the menu is the
// pointer's, but its rows are ordinary controls, not painted text).
func TestJukaLinuxDesktopMenuRowsAreReachable(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlxTestUser(t, "u1", "Stepan")
	g.frame()
	jlxOpenDesktopMenu(screenWidth/2, screenHeight/2)
	g.frame()
	for i := range jlx.menu.items {
		id := fmt.Sprintf("menu:%d", i)
		if _, ok := jlxNavByID(id); !ok {
			t.Fatalf("the desktop menu's row %d is not a control", i)
		}
		g.walk(id)
	}
}

// jlxTestWriteJPEG writes a real JPEG at path. minSize pads bytes after the
// end marker so the file can be larger than the Text Editor's limit without
// changing the picture.
func jlxTestWriteJPEG(t *testing.T, path string, minSize int) {
	t.Helper()
	pic := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			pic.SetRGBA(x, y, color.RGBA{R: uint8(x * 16), G: uint8(y * 16), B: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, pic, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	for buf.Len() < minSize {
		buf.WriteByte(0)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// jlxTestWaitPicture waits for the picture viewer to finish decoding the
// picture at want, which must be the picture it is showing.
func jlxTestWaitPicture(t *testing.T, name, want string) {
	t.Helper()
	if imageViewerPath != want {
		t.Fatalf("%s opened the picture viewer on %q, want %q", name, imageViewerPath, want)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		imgvLoad.mu.Lock()
		done := imgvLoad.done
		gen := imgvLoad.gen
		imgvLoad.mu.Unlock()
		if done != nil && done.gen == gen {
			if done.err != nil {
				t.Fatalf("picture viewer could not decode %s: %v", name, done.err)
			}
			if done.full == nil || done.origW <= 0 || done.origH <= 0 {
				t.Fatalf("picture viewer decoded %s to an empty picture", name)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("picture viewer did not finish decoding %s", name)
		}
		time.Sleep(time.Millisecond)
	}
}

// TestJukaLinuxFilesOpensJPEGPictures presses A on a .jpg and on a .jpeg
// larger than the Text Editor opens: the JukaHub window comes forward with the
// file in its picture viewer, and the picture decodes.
func TestJukaLinuxFilesOpensJPEGPictures(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	cfg := g.cfg
	home := jlxTestUser(t, "u1", "Stepan")
	dir := filepath.Join(home, "Pictures")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	jlxTestWriteJPEG(t, filepath.Join(dir, "photo.jpg"), 0)
	jlxTestWriteJPEG(t, filepath.Join(dir, "photo.jpeg"), jlxEditMaxBytes+1024)

	closeImageViewer()
	defer closeImageViewer()
	jlxOpenFiles(cfg, dir)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinFiles || w.files == nil {
		t.Fatal("Files did not open")
	}
	jlxFilesWait(w.files)
	g.frame()

	for _, name := range []string{"photo.jpg", "photo.jpeg"} {
		want := filepath.Join(dir, name)
		closeImageViewer()
		for _, open := range append([]*jlxWindow(nil), jlx.wins...) {
			if open.kind == jlxWinView {
				jlxWinClose(open, cfg)
			}
		}
		jlxWinActivate(w.id)
		jlxTestFocusFile(t, g, w, name)
		g.press(sdl.CONTROLLER_BUTTON_A)

		v := jlxViewWindow()
		if v == nil {
			t.Fatalf("A on %s did not open the JukaHub window", name)
		}
		if jlx.activeWin != v.id {
			t.Fatalf("A on %s left the JukaHub window behind", name)
		}
		if imageViewerPath != want {
			t.Fatalf("A on %s opened the picture viewer on %q, want %q (notice %q)", name, imageViewerPath, want, jlx.notice)
		}
		jlxTestWaitPicture(t, name, want)
	}
}

// TestJukaLinuxFileExplorerOpensJPEG presses the Files window's "Open with
// JukaHub" button, lands on JukaHub's File Explorer, and opens a .jpeg row
// there: the picture viewer shows it and decodes, as it does for .jpg.
func TestJukaLinuxFileExplorerOpensJPEG(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	cfg := g.cfg
	home := jlxTestUser(t, "u1", "Stepan")
	dir := filepath.Join(home, "Pictures")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	jpegPath := filepath.Join(dir, "photo.jpeg")
	jlxTestWriteJPEG(t, jpegPath, jlxEditMaxBytes+1024)

	withFEGlobals(t)
	prevScene, prevPending, prevPhase := currentSceneIndex, pendingSceneIndex, transitionPhase
	prevNav := filesNav
	prevHistory := append([]int(nil), sceneHistory...)
	t.Cleanup(func() {
		currentSceneIndex, pendingSceneIndex, transitionPhase = prevScene, prevPending, prevPhase
		filesNav = prevNav
		sceneHistory = prevHistory
	})
	filesNav = filesNavState{}
	cfg.Variables.FileExplorerRoot = dir
	if cfg.Variables.Custom == nil {
		cfg.Variables.Custom = map[string]interface{}{}
	}
	cfg.Variables.Custom["fe_path"] = dir
	cfg.Scenes = []SceneConfig{
		{Name: "Main"},
		{Name: "FileExplorer", Elements: []Element{{Type: "dynamiclist", Variable: "fe_entries"}}},
	}
	currentSceneIndex = 0
	pendingSceneIndex = -1
	transitionPhase = "none"
	closeImageViewer()
	defer closeImageViewer()

	jlxOpenFiles(cfg, dir)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinFiles || w.files == nil {
		t.Fatal("Files did not open")
	}
	jlxFilesWait(w.files)
	g.frame()
	btn, ok := jlxNavByID(jlxWinID(w, "full"))
	if !ok {
		t.Fatal("Files drew no Open with JukaHub button")
	}
	cx, cy := btn.center()
	jlxMouseMotion(cx, cy)
	jlxPointerDown(cx, cy, false, cfg)
	jlxPointerUp(cx, cy)
	v := jlxViewWindow()
	if v == nil {
		t.Fatal("Open with JukaHub did not open the JukaHub window")
	}
	if jlx.activeWin != v.id {
		t.Fatal("Open with JukaHub did not bring the JukaHub window forward")
	}
	wantScene := sceneIndexExact(cfg, "FileExplorer")
	if currentSceneIndex != wantScene && pendingSceneIndex != wantScene {
		t.Fatalf("Open with JukaHub left JukaHub on scene %d (pending %d), want %d", currentSceneIndex, pendingSceneIndex, wantScene)
	}
	if pendingSceneIndex == wantScene {
		completeSceneTransition(cfg)
		transitionPhase = "none"
	}
	feListDirectory(cfg)
	idx := -1
	entries, _ := cfg.Variables.Custom["fe_entries"].([]FileEntry)
	for i, entry := range entries {
		if entry.Name == "photo.jpeg" {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatalf("File Explorer did not list photo.jpeg: %+v", entries)
	}
	focusedFileIndex = idx
	feEnterFocused(cfg)
	jlxTestWaitPicture(t, "File Explorer .jpeg", jpegPath)
	if imageViewerIndex < 0 || imageViewerIndex >= len(imageViewerFiles) || imageViewerFiles[imageViewerIndex] != jpegPath {
		t.Fatalf("picture viewer list = %v at %d, want %q", imageViewerFiles, imageViewerIndex, jpegPath)
	}
}
