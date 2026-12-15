package main

// jukalinux_desktop_test.go — the desktop's own surfaces: the tray clock's
// month card, the bare desktop's menu, and the folder Files can make.
// The every-screen layout test draws each of them (jukalinux_test.go).

import (
	"fmt"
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
