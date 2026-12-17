package main

// jukalinux_pointer_test.go — the pad works at the cursor when the pointer is
// on screen: A clicks and drags, B right-clicks, X opens the menu there and Y
// maximizes the window there. Out-of-window presses no longer land in the
// focused window.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxTestHitCenter finds the last hit with id and returns its centre.
func jlxTestHitCenter(t *testing.T, id string) (int32, int32, bool) {
	t.Helper()
	for i := len(jlx.hits) - 1; i >= 0; i-- {
		if jlx.hits[i].id == id {
			x, y := jlx.hits[i].center()
			return x, y, true
		}
	}
	return 0, 0, false
}

// jlxTestPadDown presses one pad button and fails when the desktop ignores it.
func jlxTestPadDown(t *testing.T, cfg *Config, button uint8) {
	t.Helper()
	if !jlxPad(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: button, State: sdl.PRESSED}, cfg) {
		t.Fatalf("the desktop did not take pad button %d", button)
	}
}

// jlxTestPadUp releases one pad button.
func jlxTestPadUp(t *testing.T, cfg *Config, button uint8) {
	t.Helper()
	jlxPad(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONUP, Button: button, State: sdl.RELEASED}, cfg)
}

func TestJukaLinuxPointerAClicksTheShelfAndOpensApps(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenSettings(g.cfg)
	settings := jlxWinTop()
	g.frame()
	if len(jlx.wins) != 1 {
		t.Fatalf("Settings opened %d windows", len(jlx.wins))
	}

	// The shelf is drawn above the window. With the pointer up, A on a shelf
	// icon opens that app; it must not press a control in Settings.
	items := jlxShelfItems(g.cfg)
	target := -1
	for i, it := range items {
		if it.app.Internal == "files" {
			target = i
			break
		}
	}
	if target < 0 {
		t.Fatal("the shelf has no Files icon")
	}
	cx, cy, ok := jlxTestHitCenter(t, fmt.Sprintf("tb:%d", target))
	if !ok {
		t.Fatalf("the shelf drew no hit for Files")
	}
	jlxMouseMotion(cx, cy)
	if !jlx.pointer.shown {
		t.Fatal("moving the mouse did not show the pointer")
	}
	if !strings.HasPrefix(jlx.focusID, jlxWinPrefix(settings)) {
		t.Fatalf("before the click the focus was %q, not in Settings", jlx.focusID)
	}
	jlxTestPadDown(t, g.cfg, sdl.CONTROLLER_BUTTON_A)
	if !jlx.pointer.clicking[0] || !vcursor.pressed {
		t.Fatal("A with the pointer up did not hold the pointer's left button")
	}
	jlxTestPadUp(t, g.cfg, sdl.CONTROLLER_BUTTON_A)
	if jlx.pointer.clicking[0] || vcursor.pressed {
		t.Fatal("releasing A left the pointer's left button down")
	}
	g.frame()
	if len(jlx.wins) != 2 {
		t.Fatalf("A on the shelf icon opened %d windows, want 2", len(jlx.wins))
	}
	if w := jlxWinTop(); w == nil || w.kind != jlxWinFiles {
		t.Fatalf("A on the shelf Files gave %+v", w)
	}
}

func TestJukaLinuxPointerAClicksADesktopIconOutsideTheWindow(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenSettings(g.cfg)
	settings := jlxWinTop()
	// Put Settings on the right half so the desktop icons on the left stay
	// visible and uncovered.
	jlxWinSetPlace(settings, jlxPlaceRight)
	g.frame()
	apps := jlxDesktopApps(g.cfg)
	px, py := int32(-1), int32(-1)
	wantInternal := ""
	for _, h := range jlx.hits {
		if !strings.HasPrefix(h.id, "dapp:") {
			continue
		}
		var n int
		if _, err := fmt.Sscanf(h.id, "dapp:%d", &n); err != nil || n < 0 || n >= len(apps) {
			continue
		}
		app := apps[n]
		if app.Internal == "" || app.Internal == "settings" {
			continue
		}
		cx, cy := h.center()
		if cx >= jlxWorkArea().X+jlxWorkArea().W/2 {
			continue
		}
		top := jlxHitAt(cx, cy)
		if top == nil || top.id != h.id {
			continue
		}
		px, py, wantInternal = cx, cy, app.Internal
		break
	}
	if px < 0 {
		t.Fatal("no uncovered desktop icon was found on the left half")
	}
	jlxMouseMotion(px, py)
	if !jlx.pointer.shown {
		t.Fatal("the pointer did not show over the desktop icon")
	}
	before := len(jlx.wins)
	jlxTestPadDown(t, g.cfg, sdl.CONTROLLER_BUTTON_A)
	jlxTestPadUp(t, g.cfg, sdl.CONTROLLER_BUTTON_A)
	g.frame()
	if len(jlx.wins) <= before {
		t.Fatalf("A on the desktop icon (%s) did not open a window; active is %+v", wantInternal, jlxActiveWindow())
	}
	if jlxActiveWindow() == settings {
		t.Fatalf("A on the desktop icon left Settings in front (focus %q)", jlx.focusID)
	}
}

func TestJukaLinuxPointerADragsWindowWithStick(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenSettings(g.cfg)
	w := jlxWinTop()
	g.frame()
	tx, ty, ok := jlxTestHitCenter(t, jlxWinID(w, "title"))
	if !ok {
		t.Fatal("the window drew no title bar")
	}
	jlxMouseMotion(tx, ty)
	from := w.rect
	// Hold A on the title bar, then move the left stick: the window follows.
	jlxTestPadDown(t, g.cfg, sdl.CONTROLLER_BUTTON_A)
	if jlx.drag.win != w.id || jlx.drag.resize {
		t.Fatalf("A on the title bar started drag %+v", jlx.drag)
	}
	oldStick := jlxStickNow
	jlxStickNow = func(_ *Config, stick int) (float64, float64) {
		if stick == stickLeft {
			return 0.8, 0
		}
		return 0, 0
	}
	t.Cleanup(func() { jlxStickNow = oldStick })
	for i := 0; i < 5; i++ {
		jlx.lastTick = time.Now().Add(-20 * time.Millisecond)
		jlxTick(g.cfg)
	}
	if w.rect.X <= from.X+10 {
		t.Fatalf("holding A on the title bar and pushing the stick moved the window from %+v to %+v", from, w.rect)
	}
	// The pointer stays up while A is held, however long the drag takes.
	jlxPointerTick(time.Now().Add(pointerIdleHide + time.Second))
	if !jlx.pointer.shown {
		t.Fatal("the pointer went away in the middle of an A drag")
	}
	jlxTestPadUp(t, g.cfg, sdl.CONTROLLER_BUTTON_A)
	if jlx.drag.win != 0 || vcursor.pressed || jlx.pointer.clicking[0] {
		t.Fatalf("releasing A left drag %+v, pressed %v, clicking %v", jlx.drag, vcursor.pressed, jlx.pointer.clicking)
	}
	if w.rect.X <= from.X+10 {
		t.Fatalf("releasing A put the window back to %+v from %+v", w.rect, from)
	}
	jlxStickNow = func(*Config, int) (float64, float64) { return 0, 0 }

	// The documented L2 path still drags too.
	g.frame()
	tx, ty, _ = jlxTestHitCenter(t, jlxWinID(w, "title"))
	jlxMouseMotion(tx, ty)
	from = w.rect
	jlxTestTrigger(false, 32000)
	if jlx.drag.win != w.id {
		t.Fatalf("L2 on the title bar started drag %+v", jlx.drag)
	}
	jlxStickNow = func(_ *Config, stick int) (float64, float64) {
		if stick == stickLeft {
			return 0.8, 0
		}
		return 0, 0
	}
	for i := 0; i < 5; i++ {
		jlx.lastTick = time.Now().Add(-20 * time.Millisecond)
		jlxTick(g.cfg)
	}
	jlxTestTrigger(false, 0)
	if jlx.drag.win != 0 {
		t.Fatalf("releasing L2 left drag %+v", jlx.drag)
	}
	if w.rect.X <= from.X+10 {
		t.Fatalf("L2 drag moved the window from %+v to %+v", from, w.rect)
	}
}

func TestJukaLinuxPointerADragSnapsAndDrops(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenSettings(g.cfg)
	w := jlxWinTop()
	g.frame()
	tx, ty, ok := jlxTestHitCenter(t, jlxWinID(w, "title"))
	if !ok {
		t.Fatal("the window drew no title bar")
	}
	jlxMouseMotion(tx, ty)
	jlxTestPadDown(t, g.cfg, sdl.CONTROLLER_BUTTON_A)
	area := jlxWorkArea()
	jlxMouseMotion(area.X+area.W-1, area.Y+area.H/2)
	jlxTestPadUp(t, g.cfg, sdl.CONTROLLER_BUTTON_A)
	if w.place != jlxPlaceRight {
		t.Fatalf("dropping with A on the right edge gave place %d, want right half", w.place)
	}
}

func TestJukaLinuxPointerAResizesFromTheEdge(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenSettings(g.cfg)
	w := jlxWinTop()
	g.frame()
	hx, hy, ok := jlxTestHitCenter(t, jlxWinID(w, "resize-e"))
	if !ok {
		t.Fatal("the window drew no right resize edge")
	}
	jlxMouseMotion(hx, hy)
	from := w.rect
	jlxTestPadDown(t, g.cfg, sdl.CONTROLLER_BUTTON_A)
	if jlx.drag.win != w.id || !jlx.drag.resize {
		t.Fatalf("A on the right edge started drag %+v", jlx.drag)
	}
	jlxMouseMotion(hx-60, hy)
	jlxTestPadUp(t, g.cfg, sdl.CONTROLLER_BUTTON_A)
	if w.rect.W != from.W-60 || w.rect.X != from.X {
		t.Fatalf("A drag on the edge gave %+v, want width %d at X %d (from %+v)", w.rect, from.W-60, from.X, from)
	}
}

func TestJukaLinuxPointerXAndYActOnTheWindowAtTheCursor(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenSettings(g.cfg)
	settings := jlxWinTop()
	jlxOpenCalc(g.cfg)
	calc := jlxWinTop()
	if settings == nil || calc == nil || settings == calc {
		t.Fatal("Settings and Calculator did not both open")
	}
	g.frame()
	sf, cf := jlxWinFrame(settings), jlxWinFrame(calc)
	// A point inside Settings that Calculator does not cover.
	px, py := int32(-1), int32(-1)
	for _, p := range [][2]int32{
		{sf.X + 40, sf.Y + jlxM().titleH + 60},
		{sf.X + 40, sf.Y + 40},
		{sf.X + sf.W - 40, sf.Y + jlxM().titleH + 60},
		{sf.X + 40, sf.Y + sf.H - 60},
		{sf.X + sf.W/4, sf.Y + sf.H/2},
	} {
		if pointInRect(p[0], p[1], cf) {
			continue
		}
		h := jlxHitAt(p[0], p[1])
		if h != nil && jlxHitWinID(h.id) == settings.id {
			px, py = p[0], p[1]
			break
		}
	}
	if px < 0 {
		t.Fatal("found no point of Settings outside Calculator")
	}
	jlxMouseMotion(px, py)
	jlxTestPadDown(t, g.cfg, sdl.CONTROLLER_BUTTON_X)
	jlxTestPadUp(t, g.cfg, sdl.CONTROLLER_BUTTON_X)
	if !jlx.menu.open || jlx.menu.title != settings.title {
		t.Fatalf("X at the pointer opened menu %q (open %v), want %q", jlx.menu.title, jlx.menu.open, settings.title)
	}
	if jlx.activeWin != settings.id {
		t.Fatalf("X at the pointer left window %d active, want Settings %d", jlx.activeWin, settings.id)
	}
	jlx.menu.open = false
	g.frame()
	// Y restores/maximizes the window under the cursor, even though it is
	// not the focused one when X did not run.
	jlxWinActivate(calc.id)
	g.frame()
	jlxMouseMotion(px, py)
	jlxTestPadDown(t, g.cfg, sdl.CONTROLLER_BUTTON_Y)
	jlxTestPadUp(t, g.cfg, sdl.CONTROLLER_BUTTON_Y)
	if settings.place != jlxPlaceMax || jlx.activeWin != settings.id {
		t.Fatalf("Y at the pointer gave Settings place %d, active %d; want maximized and in front", settings.place, jlx.activeWin)
	}
	g.frame()
	jlxMouseMotion(px, py)
	jlxTestPadDown(t, g.cfg, sdl.CONTROLLER_BUTTON_Y)
	jlxTestPadUp(t, g.cfg, sdl.CONTROLLER_BUTTON_Y)
	if settings.place != jlxPlaceNormal {
		t.Fatalf("a second Y at the pointer left Settings at place %d, want restored", settings.place)
	}
}

func TestJukaLinuxPointerBRightClickOnFilesRowOpensActions(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	home := jlxTestUser(t, "u1", "Stepan")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "notes.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	jlxOpenFiles(g.cfg, home)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinFiles || w.files == nil {
		t.Fatal("Files did not open")
	}
	jlxFilesWait(w.files)
	g.frame()
	rowID := jlxWinID(w, "row:0")
	rx, ry, ok := jlxTestHitCenter(t, rowID)
	if !ok {
		t.Fatal("Files drew no first row")
	}
	jlxMouseMotion(rx, ry)
	jlxTestPadDown(t, g.cfg, sdl.CONTROLLER_BUTTON_B)
	jlxTestPadUp(t, g.cfg, sdl.CONTROLLER_BUTTON_B)
	if !jlx.menu.open {
		t.Fatalf("B at the pointer on a Files row opened no menu (focus %q)", jlx.focusID)
	}
	has := map[string]bool{}
	for _, it := range jlx.menu.items {
		has[it.label] = true
	}
	for _, want := range []string{"Rename", "Copy", "Cut", "Delete"} {
		if !has[want] {
			t.Fatalf("Files row menu misses %q: %+v", want, jlx.menu.items)
		}
	}
	if w.files.dir != home {
		t.Fatalf("right-clicking a Files row left the folder: %q, want %q", w.files.dir, home)
	}
	jlx.menu.open = false
	// The mouse's right click does the same.
	jlxPointerDown(rx, ry, true, g.cfg)
	if !jlx.menu.open {
		t.Fatal("a mouse right click on a Files row opened no menu")
	}
	jlx.menu.open = false
}

func TestJukaLinuxPointerOutsideJukaHubWindowIsThePointers(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenView(g.cfg, "")
	v := jlxViewWindow()
	if v == nil {
		t.Fatal("the JukaHub window did not open")
	}
	g.frame()
	jlx.view.fresh = true
	g.frame()
	if !jlxViewHasInput() {
		t.Fatal("the focused JukaHub window is not taking input")
	}
	// Move the pointer to a shelf icon outside the JukaHub window: A must
	// open that app, not reach the JukaHub window behind the pointer.
	items := jlxShelfItems(g.cfg)
	target := -1
	for i, it := range items {
		if it.app.Internal == "files" {
			target = i
			break
		}
	}
	if target < 0 {
		t.Fatal("the shelf has no Files icon")
	}
	cx, cy, ok := jlxTestHitCenter(t, fmt.Sprintf("tb:%d", target))
	if !ok {
		t.Fatal("the shelf drew no Files hit")
	}
	jlxMouseMotion(cx, cy)
	before := len(jlx.wins)
	jlxTestPadDown(t, g.cfg, sdl.CONTROLLER_BUTTON_A)
	jlxTestPadUp(t, g.cfg, sdl.CONTROLLER_BUTTON_A)
	g.frame()
	if len(jlx.wins) <= before || jlxActiveWindow() == v {
		t.Fatalf("A on the shelf outside the JukaHub window left it in front (%d windows, active %+v)", len(jlx.wins), jlxActiveWindow())
	}

	// Over the JukaHub window itself its focus still takes the buttons, as
	// before: the press goes on to JukaHub, not to the desktop.
	jlxWinActivate(v.id)
	g.frame()
	vx, vy, ok := jlxTestHitCenter(t, jlxWinID(v, "jukaview"))
	if !ok {
		t.Fatal("the JukaHub window drew no picture hit")
	}
	jlxMouseMotion(vx, vy)
	down := &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_A, State: sdl.PRESSED}
	if jlxPad(down, g.cfg) {
		t.Fatal("A over the focused JukaHub window was taken from JukaHub")
	}
	up := &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONUP, Button: sdl.CONTROLLER_BUTTON_A, State: sdl.RELEASED}
	if jlxPad(up, g.cfg) {
		t.Fatal("the release of A over the JukaHub window was taken from JukaHub")
	}
}
