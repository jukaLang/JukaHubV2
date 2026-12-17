package main

// jukalinux_switcher_test.go — the window switcher as a desktop task switcher
// and the shelf's per-window task entries.

import (
	"fmt"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestJukaLinuxSwitcherCyclesConfirmsAndRestoresMinimized(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenCalc(cfg)
	jlxOpenSettings(cfg)
	jlxOpenTasks(cfg)
	calc, settings, tasks := jlx.wins[0], jlx.wins[1], jlx.wins[2]
	if jlxActiveWindow() != tasks {
		t.Fatal("Tasks is not in front after opening it")
	}
	g.frame()

	// Pad: R1 opens the overlay over the windows, highlighting the previous
	// window. Every open window has a card, plus the Desktop card.
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER)
	if !jlx.switcher.open || jlx.switcher.keyboard || jlx.switcher.sel != 1 || jlx.focusID != "sw:1" {
		t.Fatalf("R1 opened the switcher at %d (keyboard %v, focus %q)", jlx.switcher.sel, jlx.switcher.keyboard, jlx.focusID)
	}
	g.frame()
	for i := 0; i < len(jlx.wins)+1; i++ {
		if _, _, ok := jlxTestHitCenter(t, fmt.Sprintf("sw:%d", i)); !ok {
			t.Fatalf("the switcher overlay has no card hit sw:%d", i)
		}
	}

	// L1/R1 cycle in both directions and wrap round both ends.
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_LEFTSHOULDER)
	if jlx.switcher.sel != 0 {
		t.Fatalf("L1 from card 1 reached %d, want 0", jlx.switcher.sel)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_LEFTSHOULDER)
	if jlx.switcher.sel != 3 {
		t.Fatalf("L1 from card 0 reached %d, want the wrapped desktop card 3", jlx.switcher.sel)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER)
	if jlx.switcher.sel != 0 {
		t.Fatalf("R1 from the last card reached %d, want the wrapped first card 0", jlx.switcher.sel)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER, sdl.CONTROLLER_BUTTON_LEFTSHOULDER)
	if jlx.switcher.sel != 1 {
		t.Fatalf("forward, forward, back ended on card %d, want 1", jlx.switcher.sel)
	}

	// B cancels: the focused window is the one it was before the switcher.
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_B)
	if jlx.switcher.open || jlxActiveWindow() != tasks || tasks.minimized {
		t.Fatalf("B cancel left switcher open=%v, active %+v, minimized %v", jlx.switcher.open, jlxActiveWindow(), tasks.minimized)
	}

	// A on a minimized window's card brings it back and focuses it.
	jlxWinMinimize(settings)
	if !settings.minimized || jlxActiveWindow() != tasks {
		t.Fatal("minimizing Settings did not leave Tasks in front")
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_RIGHTSHOULDER)
	if !jlx.switcher.open || jlx.switcher.sel != 1 {
		t.Fatalf("R1 after minimizing Settings selected %d", jlx.switcher.sel)
	}
	g.frame()
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_A)
	if jlx.switcher.open || settings.minimized || jlxActiveWindow() != settings || jlxWinTop() != settings {
		t.Fatalf("A on the minimized window left open=%v minimized=%v active=%+v top=%+v", jlx.switcher.open, settings.minimized, jlxActiveWindow(), jlxWinTop())
	}
	g.frame()

	keyTab := func(mod uint16) {
		jlxKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_TAB, Mod: mod}}, cfg)
	}
	altUp := func() {
		jlxKeyUp(&sdl.KeyboardEvent{Type: sdl.KEYUP, Keysym: sdl.Keysym{Sym: sdl.K_LALT}}, cfg)
	}

	// Keyboard: Alt+Tab opens the same overlay in keyboard mode and moves the
	// highlight without changing the focused window until Alt is released.
	// The cards are now Settings, Tasks, Calculator.
	keyTab(sdl.KMOD_LALT)
	if !jlx.switcher.open || !jlx.switcher.keyboard || jlx.switcher.sel != 1 || jlx.focusID != "sw:1" {
		t.Fatalf("Alt+Tab opened open=%v keyboard=%v sel=%d focus=%q, want card 1", jlx.switcher.open, jlx.switcher.keyboard, jlx.switcher.sel, jlx.focusID)
	}
	if jlxActiveWindow() != settings {
		t.Fatal("Alt+Tab changed the focused window before Alt was released")
	}
	g.frame()
	for i := 0; i < len(jlx.wins)+1; i++ {
		if _, _, ok := jlxTestHitCenter(t, fmt.Sprintf("sw:%d", i)); !ok {
			t.Fatalf("the Alt+Tab overlay has no card hit sw:%d", i)
		}
	}
	keyTab(sdl.KMOD_LALT)
	if jlx.switcher.sel != 2 {
		t.Fatalf("second Alt+Tab reached card %d, want 2", jlx.switcher.sel)
	}
	keyTab(sdl.KMOD_LALT | sdl.KMOD_SHIFT)
	if jlx.switcher.sel != 1 {
		t.Fatalf("Shift+Alt+Tab from card 2 reached %d, want 1", jlx.switcher.sel)
	}
	altUp()
	if jlx.switcher.open || jlxActiveWindow() != tasks || jlxWinTop() != tasks {
		t.Fatalf("releasing Alt left switcher open=%v, active %+v, want Tasks", jlx.switcher.open, jlxActiveWindow())
	}
	g.frame()

	// Esc cancels the keyboard switcher and leaves the focused window alone.
	keyTab(sdl.KMOD_LALT)
	jlxKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_ESCAPE}}, cfg)
	if jlx.switcher.open || jlxActiveWindow() != tasks {
		t.Fatalf("Esc cancel left open=%v, active %+v, want Tasks", jlx.switcher.open, jlxActiveWindow())
	}
	altUp()
	if jlxActiveWindow() != tasks {
		t.Fatal("releasing Alt after Esc changed the focused window")
	}

	// Shift+Alt+Tab opens on the oldest window (the backward step) and picks it.
	// Cards are Tasks, Settings, Calculator: the oldest window is Calculator.
	keyTab(sdl.KMOD_LALT | sdl.KMOD_SHIFT)
	if !jlx.switcher.open || !jlx.switcher.keyboard || jlx.switcher.sel != 2 {
		t.Fatalf("Shift+Alt+Tab opened open=%v keyboard=%v sel=%d, want the backward card 2", jlx.switcher.open, jlx.switcher.keyboard, jlx.switcher.sel)
	}
	altUp()
	if jlx.switcher.open || jlxActiveWindow() != calc || jlxWinTop() != calc {
		t.Fatalf("Shift+Alt+Tab release focused %+v, want Calculator", jlxActiveWindow())
	}
}

func TestJukaLinuxShelfTaskEntriesFocusMinimizeAndDisappear(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	jlxTestUser(t, "u1", "Stepan")
	jlxOpenSettings(cfg)
	settings := jlxWinTop()
	jlxOpenFiles(cfg, "")
	files := jlxWinTop()
	if settings == nil || files == nil || settings == files || len(jlx.wins) != 2 {
		t.Fatalf("Settings and Files did not both open: %+v, %+v (%d windows)", settings, files, len(jlx.wins))
	}
	if jlxActiveWindow() != files {
		t.Fatal("Files is not in front after opening it")
	}
	g.frame()

	taskEntries := func() []jlxShelfItem {
		t.Helper()
		var out []jlxShelfItem
		for _, it := range jlxShelfItems(cfg) {
			if it.win != 0 {
				out = append(out, it)
			}
		}
		return out
	}
	taskHit := func(w *jlxWindow) (string, int32, int32, bool) {
		t.Helper()
		for _, it := range jlxShelfItems(cfg) {
			if it.win != w.id {
				continue
			}
			idx := -1
			for i, other := range jlxShelfItems(cfg) {
				if other.win == w.id && other.key == it.key {
					idx = i
					break
				}
			}
			if idx < 0 {
				return "", 0, 0, false
			}
			id := fmt.Sprintf("tb:%d", idx)
			cx, cy, ok := jlxTestHitCenter(t, id)
			return id, cx, cy, ok
		}
		return "", 0, 0, false
	}

	// One task entry per open window, in addition to the app icons.
	entries := taskEntries()
	if len(entries) != len(jlx.wins) {
		t.Fatalf("the shelf has %d task entries for %d open windows", len(entries), len(jlx.wins))
	}
	seen := map[int]bool{}
	for _, it := range entries {
		seen[it.win] = true
	}
	if !seen[settings.id] || !seen[files.id] {
		t.Fatalf("the shelf task entries %v do not name Settings (%d) and Files (%d)", seen, settings.id, files.id)
	}

	// Each entry is a pointer hit target, the same way a shelf icon is.
	sid, sx, sy, ok := taskHit(settings)
	if !ok {
		t.Fatal("Settings has no shelf task entry on screen")
	}
	if h := jlxHitAt(sx, sy); h == nil || h.id != sid {
		t.Fatalf("the Settings task entry is not on top at its centre: %+v, want %q", h, sid)
	}

	// A pointer click on the unfocused Settings entry focuses and raises it.
	jlxMouseMotion(sx, sy)
	if !jlx.pointer.shown {
		t.Fatal("moving the pointer to the task entry did not show the pointer")
	}
	jlxTestPadDown(t, cfg, sdl.CONTROLLER_BUTTON_A)
	jlxTestPadUp(t, cfg, sdl.CONTROLLER_BUTTON_A)
	if jlxActiveWindow() != settings || jlxWinTop() != settings || settings.minimized {
		t.Fatalf("clicking Settings's task entry gave active %+v, top %+v, minimized %v", jlxActiveWindow(), jlxWinTop(), settings.minimized)
	}

	// Clicking the entry of the already-focused window minimizes it.
	g.frame()
	sid, sx, sy, ok = taskHit(settings)
	if !ok {
		t.Fatal("Settings lost its task entry while focused")
	}
	if h := jlxHitAt(sx, sy); h == nil || h.id != sid {
		t.Fatalf("the focused Settings task entry is not on top: %+v, want %q", h, sid)
	}
	jlxMouseMotion(sx, sy)
	jlxTestPadDown(t, cfg, sdl.CONTROLLER_BUTTON_A)
	jlxTestPadUp(t, cfg, sdl.CONTROLLER_BUTTON_A)
	if !settings.minimized || jlxActiveWindow() == settings {
		t.Fatalf("clicking the focused Settings task entry left minimized=%v active=%+v", settings.minimized, jlxActiveWindow())
	}
	if jlxActiveWindow() != files {
		t.Fatalf("after minimizing Settings the active window is %+v, want Files", jlxActiveWindow())
	}

	// The minimized window keeps its task entry; clicking it restores and
	// focuses the window.
	g.frame()
	if got := len(taskEntries()); got != 2 {
		t.Fatalf("a minimized window's task entry disappeared: %d entries for 2 windows", got)
	}
	sid, sx, sy, ok = taskHit(settings)
	if !ok {
		t.Fatal("the minimized Settings window has no shelf task entry")
	}
	jlxMouseMotion(sx, sy)
	jlxTestPadDown(t, cfg, sdl.CONTROLLER_BUTTON_A)
	jlxTestPadUp(t, cfg, sdl.CONTROLLER_BUTTON_A)
	if settings.minimized || jlxActiveWindow() != settings || jlxWinTop() != settings {
		t.Fatalf("clicking the minimized Settings entry left minimized=%v active=%+v top=%+v", settings.minimized, jlxActiveWindow(), jlxWinTop())
	}

	// A window opened later gets its own entry, right away.
	jlxOpenTerminal(cfg, t.TempDir())
	term := jlxWinTop()
	if term == nil || term.kind != jlxWinTerm {
		t.Fatal("Terminal did not open")
	}
	g.frame()
	if got := len(taskEntries()); got != len(jlx.wins) {
		t.Fatalf("after opening Terminal the shelf has %d task entries for %d windows", got, len(jlx.wins))
	}
	tid, tx, ty, ok := taskHit(term)
	if !ok {
		t.Fatal("the new Terminal window has no shelf task entry")
	}
	if h := jlxHitAt(tx, ty); h == nil || h.id != tid {
		t.Fatalf("the Terminal task entry is not on top: %+v, want %q", h, tid)
	}

	// Closing a window removes its entry: no stale task button is left behind.
	jlxWinClose(term, cfg)
	g.frame()
	if _, _, _, ok := taskHit(term); ok {
		t.Fatal("the closed Terminal window left a shelf task entry behind")
	}
	entries = taskEntries()
	if len(entries) != len(jlx.wins) {
		t.Fatalf("after closing Terminal the shelf has %d task entries for %d windows", len(entries), len(jlx.wins))
	}
	for _, it := range entries {
		if jlxWinByID(it.win) == nil {
			t.Fatalf("the shelf task entry %q names a window that is no longer open", it.key)
		}
	}
	if jlxActiveWindow() != settings {
		t.Fatalf("closing the Terminal left %+v active, want Settings", jlxActiveWindow())
	}
}
