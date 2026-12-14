package main

// jukalinux_workspaces_test.go — the four workspaces and the Task view: a
// window keeps running off screen, the shelf and Start show only this
// workspace, the overview picks any of them, and the session brings every
// window back where it was.

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestJukaLinuxWorkspacesKeepWindowsApart drives the workspaces from the pad:
// the tray's dots open the Task view, a window on another workspace is one
// press away, and the workspace and each window's place survive a restore.
func TestJukaLinuxWorkspacesKeepWindowsApart(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	home := jlxTestUser(t, "u1", "Stepan")
	g.frame()

	jlxOpenTerminal(cfg, "")
	term := jlxWinTop()
	if term == nil || term.kind != jlxWinTerm {
		t.Fatalf("the terminal opened %+v", term)
	}
	if term.workspace != 0 {
		t.Fatalf("the first window opened on workspace %d", term.workspace)
	}

	// Workspace 2 is empty, and the terminal there is hidden, not closed.
	jlxWorkspaceGo(1)
	if jlx.workspace != 1 {
		t.Fatalf("the desktop shows workspace %d, want 1", jlx.workspace)
	}
	if top := jlxWinTop(); top != nil {
		t.Fatalf("workspace 2 shows %q from another workspace", top.title)
	}
	if jlxActiveWindow() != nil {
		t.Fatal("a hidden window still has the focus")
	}
	g.frame()
	if _, ok := jlxNavByID("tb:taskview"); !ok {
		t.Fatal("the tray's workspace dots are not a control")
	}

	jlxOpenFiles(cfg, home)
	files := jlxWinTop()
	if files == nil || files.kind != jlxWinFiles || files.workspace != 1 {
		t.Fatalf("Files on workspace 2 is %+v", files)
	}

	// Back on the first workspace the terminal is in front again, and the
	// shelf does not mark Files, which is on the other one.
	jlxWorkspaceGo(0)
	if jlx.workspace != 0 || jlxWinTop() != term {
		t.Fatalf("workspace 1 shows %+v (at %d)", jlxWinTop(), jlx.workspace)
	}
	for _, it := range jlxShelfItems(cfg) {
		if it.key == files.app && it.running {
			t.Fatal("the shelf marks Files while it is on another workspace")
		}
	}

	// A opens the Task view from the tray's dots; the overview lists the
	// windows on both workspaces.
	jlx.focusID = "tb:taskview"
	g.press(sdl.CONTROLLER_BUTTON_A)
	if !jlx.taskView {
		t.Fatal("A on the workspace dots did not open the Task view")
	}
	g.frame()
	if _, ok := jlxNavByID("tv:ws:1"); !ok {
		t.Fatal("the Task view has no card for workspace 2")
	}
	row := fmt.Sprintf("tv:win:%d", files.id)
	if _, ok := jlxNavByID(row); !ok {
		t.Fatalf("the Task view has no row for the Files window (%q)", row)
	}

	// Walking to that row and pressing A goes to workspace 2 and raises it.
	g.walk(row)
	g.press(sdl.CONTROLLER_BUTTON_A)
	if jlx.taskView {
		t.Fatal("picking a window left the Task view open")
	}
	if jlx.workspace != 1 || jlxWinTop() != files {
		t.Fatalf("picking Files landed on workspace %d with %+v", jlx.workspace, jlxWinTop())
	}

	// The window menu sends it on to the next workspace; it stays open.
	jlxWinMenu(files, 10, 10)
	found := -1
	for i, item := range jlx.menu.items {
		if item.label == "Move to next workspace" {
			found = i
		}
	}
	if found < 0 {
		t.Fatal("the window menu has no Move to next workspace")
	}
	jlx.menu.items[found].act(cfg)
	jlx.menu.open = false
	if files.workspace != 2 {
		t.Fatalf("the window moved to workspace %d, want 3", files.workspace)
	}
	if jlxWinTop() != nil {
		t.Fatalf("workspace 2 still shows %q after its last window moved", jlxWinTop().title)
	}

	// Go where the Files window is, so the session has a workspace on screen
	// with windows on the others: all of it must come back.
	jlxWorkspaceGo(2)
	jlxWinActivate(files.id)
	jlxSessionSave(true)

	snap := jlxSessionSnapshot()
	if snap.Workspace != 2 {
		t.Fatalf("the session saves workspace %d, want 3", snap.Workspace)
	}
	seen := map[int]bool{}
	for _, sw := range snap.Windows {
		seen[sw.Workspace] = true
	}
	if !seen[0] || !seen[2] {
		t.Fatalf("the session saves windows on workspaces %v, want 1 and 3", seen)
	}

	// A restart brings the workspace and every window back.
	jlxWinCloseAll()
	jlx.workspace = 0
	jlxSessionRestore(cfg)
	if jlx.workspace != 2 {
		t.Fatalf("restore came back to workspace %d, want 3", jlx.workspace)
	}
	if w := jlxWinTop(); w == nil || w.kind != jlxWinFiles {
		t.Fatalf("restore put %+v in front on workspace 3", w)
	}
	restored := jlxWinsInWorkspace(2)
	if len(restored) != 1 || restored[0].kind != jlxWinFiles {
		t.Fatalf("workspace 3 came back with %d windows", len(restored))
	}
	if wins := jlxWinsInWorkspace(0); len(wins) != 1 || wins[0].kind != jlxWinTerm {
		t.Fatalf("workspace 1 came back with %d windows", len(wins))
	}

	// The Task view closes with B without changing a window.
	jlxTaskViewOpen()
	g.press(sdl.CONTROLLER_BUTTON_B)
	if jlx.taskView {
		t.Fatal("B did not close the Task view")
	}
	if jlx.workspace != 2 {
		t.Fatalf("closing the Task view changed the workspace to %d", jlx.workspace)
	}
}

// TestJukaLinuxHiddenMaximizedWindowLeavesTheDesktop checks the stack scans
// that skip windows on other workspaces: a maximized window that is not on
// screen must not stop this workspace's window or its desktop from drawing.
func TestJukaLinuxHiddenMaximizedWindowLeavesTheDesktop(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	home := jlxTestUser(t, "u1", "Stepan")
	jlxOpenTerminal(cfg, "")
	term := jlxWinTop()
	if term == nil {
		t.Fatal("the terminal did not open")
	}
	jlxWorkspaceGo(1)
	jlxOpenFiles(cfg, home)
	files := jlxWinTop()
	if files == nil {
		t.Fatal("Files did not open")
	}
	jlxWinSetPlace(files, jlxPlaceMax)
	// Leave the hidden maximized window on top of the stack, as it is right
	// after a switch to the first workspace.
	jlx.workspace = 0
	jlx.activeWin = 0
	if jlxWinTop() != term {
		t.Fatalf("workspace 1 came back to %+v", jlxWinTop())
	}
	g.frame()
	if _, ok := jlxNavByID(jlxWinID(term, "close")); !ok {
		t.Fatal("a maximized window on another workspace hid this workspace's terminal")
	}
	// The desktop's icons on a third workspace are not hidden either.
	jlx.workspace = 2
	jlx.activeWin = 0
	g.frame()
	if _, ok := jlxNavByID("dapp:0"); !ok {
		t.Fatal("a maximized window on another workspace hid the desktop's icons")
	}
}

// TestJukaLinuxTaskViewCanCloseAWindow keeps the overview's X honest: it
// closes the window the focus is on and stays open on what is left.
func TestJukaLinuxTaskViewCanCloseAWindow(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenTerminal(cfg, "")
	term := jlxWinTop()
	g.frame()
	jlx.focusID = fmt.Sprintf("tv:win:%d", term.id)
	jlxTaskViewOpen()
	g.frame()
	if _, ok := jlxNavByID(fmt.Sprintf("tv:win:%d", term.id)); !ok {
		t.Fatal("the Task view does not list the terminal")
	}
	jlx.focusID = fmt.Sprintf("tv:win:%d", term.id)
	g.press(sdl.CONTROLLER_BUTTON_X)
	if jlxWinByID(term.id) != nil {
		t.Fatal("X in the Task view did not close the window")
	}
	if !jlx.taskView {
		t.Fatal("closing a window also closed the Task view")
	}
	if _, ok := jlxNavByID("tv:ws:0"); !ok {
		t.Fatal("the Task view lost its workspace card")
	}
}

// TestJukaLinuxWorkspaceShortcutMovesTheScreen checks the keyboard road and
// wraps round both ends.
func TestJukaLinuxWorkspaceShortcutMovesTheScreen(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlxTestUser(t, "u1", "Stepan")
	g.frame()

	// The key, not just the function it calls: a Super+Ctrl arrow switches
	// workspace instead of snapping a window.
	jlx.workspace = 0
	if !jlxKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_RIGHT, Mod: sdl.KMOD_CTRL | sdl.KMOD_GUI}}, g.cfg) {
		t.Fatal("the Super+Ctrl+Right key was not handled")
	}
	if jlx.workspace != 1 {
		t.Fatalf("Super+Ctrl+Right went to workspace %d, want 2", jlx.workspace)
	}
	// Super+3 goes straight to the third workspace.
	jlx.workspace = 0
	if !jlxKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_3, Mod: sdl.KMOD_GUI}}, g.cfg) {
		t.Fatal("the Super+3 key was not handled")
	}
	if jlx.workspace != 2 {
		t.Fatalf("Super+3 went to workspace %d, want 3", jlx.workspace)
	}
	jlx.workspace = 0
	jlxWorkspaceStep(-1)
	if jlx.workspace != jlxWorkspaces-1 {
		t.Fatalf("back from workspace 1 is %d, want %d", jlx.workspace, jlxWorkspaces-1)
	}
	jlxWorkspaceStep(1)
	if jlx.workspace != 0 {
		t.Fatalf("forward from the last workspace is %d, want 0", jlx.workspace)
	}
	jlxWorkspaceGo(99)
	if jlx.workspace != jlxWorkspaces-1 {
		t.Fatalf("workspace 99 clamped to %d", jlx.workspace)
	}
	if got := strconv.Itoa(jlxWorkspaceClamp(-4)); got != "0" {
		t.Fatalf("workspace -4 clamped to %s", got)
	}
}
