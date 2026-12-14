package main

// jukalinux_start_test.go — the Start menu's All apps entry, pressed the way a
// pad presses it: the Start menu is drawn for real (jlxRender builds its hit
// map), the entry is focused and activated, and the window it opens is checked.

import "testing"

// TestJlxStartEntryOpensTheAllAppsWindow draws the Start menu at a desktop's
// size, finds the All apps entry in the controls a pad can reach, presses it,
// and checks that the All apps window opens and the menu closes. A second
// press brings the same window forward instead of opening another.
func TestJlxStartEntryOpensTheAllAppsWindow(t *testing.T) {
	jlxTestDesktop(t)
	// Real fonts, so the entry's room on screen is measured from its words.
	legibleTestInitFonts(t)
	renderer := menuContainmentRenderer(t, 1280, 720)
	config := &Config{}

	jlx.startOpen = true
	jlxRender(renderer, config)

	hit, ok := jlxNavByID("start:library")
	if !ok {
		t.Fatalf("the Start menu has no All apps entry a pad can reach; its controls are %v", jlxNavIDs())
	}
	if hit.rect.W <= 0 || hit.rect.H <= 0 {
		t.Fatalf("the All apps entry has no room on screen: %+v", hit.rect)
	}
	if hit.rect.X < 0 || hit.rect.Y < 0 || hit.rect.X+hit.rect.W > screenWidth || hit.rect.Y+hit.rect.H > screenHeight {
		t.Fatalf("the All apps entry is outside the screen: %+v in %dx%d", hit.rect, screenWidth, screenHeight)
	}

	jlxSetFocus("start:library")
	if jlx.focusID != "start:library" {
		t.Fatalf("the pad cannot focus the All apps entry: focus is %q", jlx.focusID)
	}
	if !jlxActivateFocused(config) {
		t.Fatal("the All apps entry answered no press")
	}
	w := jlxActiveWindow()
	if w == nil {
		t.Fatal("the All apps entry opened no window")
	}
	if w.kind != jlxWinLibrary {
		t.Fatalf("the All apps entry opened %q (kind %d), want the All apps window", w.title, w.kind)
	}
	if w.title != "All apps" {
		t.Fatalf("the window is called %q, want \"All apps\"", w.title)
	}
	if jlx.startOpen {
		t.Fatal("the Start menu stayed open over the window it opened")
	}

	// A second press is the same window brought forward, not a copy.
	jlx.startOpen = true
	jlxRender(renderer, config)
	jlxSetFocus("start:library")
	jlxActivateFocused(config)
	if n := len(jlx.wins); n != 1 || jlxActiveWindow() != w {
		t.Fatalf("a second press left %s and focus on %v, want the same one", pluralizeCount(n, "window", "windows"), jlxActiveWindow())
	}

	// The window is usable: it draws its search field and Refresh, and a pad
	// can reach both.
	jlx.startOpen = false
	jlxRender(renderer, config)
	for _, id := range []string{jlxWinID(w, "search"), jlxWinID(w, "refresh")} {
		if _, ok := jlxNavByID(id); !ok {
			t.Fatalf("the All apps window has no %q control to press", id)
		}
	}

	// The typed search reaches the list the window draws: two letters name an
	// app and the list narrows to what matches.
	apps := jlxAllApps(config)
	if len(apps) == 0 {
		t.Fatal("the desktop knows no app to list")
	}
	jlxLibraryText(w, apps[0].Name[:1])
	if rows := jlxLibraryRows(w, config); len(rows) == 0 || len(rows) > len(apps) {
		t.Fatalf("one letter of %q listed %d of %d apps", apps[0].Name, len(rows), len(apps))
	}
}

// TestJlxStartSearchOpensTheSearchField presses Start's Search entry the way a
// pad does: the All apps window opens with its field ready and, on a pad, the
// on-screen keyboard up. Typing a letter in Start is the keyboard's way to the
// same place.
func TestJlxStartSearchOpensTheSearchField(t *testing.T) {
	jlxTestDesktop(t)
	legibleTestInitFonts(t)
	renderer := menuContainmentRenderer(t, 1280, 720)
	config := &Config{}

	jlx.startOpen = true
	jlxRender(renderer, config)
	hit, ok := jlxNavByID("start:search")
	if !ok {
		t.Fatalf("the Start menu has no Search entry a pad can reach; its controls are %v", jlxNavIDs())
	}
	if hit.rect.W <= 0 || hit.rect.H <= 0 {
		t.Fatalf("the Search entry has no room on screen: %+v", hit.rect)
	}

	jlxSetFocus("start:search")
	if !jlxActivateFocused(config) {
		t.Fatal("the Search entry answered no press")
	}
	w := jlxActiveWindow()
	if w == nil || w.kind != jlxWinLibrary || w.library == nil {
		t.Fatal("the Search entry did not open the All apps window")
	}
	if jlx.startOpen {
		t.Fatal("the Start menu stayed open over the search")
	}
	field := jlxWinID(w, "search")
	if !jlx.kb.active || jlx.kb.target != "win" {
		t.Fatal("a pad's Search entry did not open the on-screen keyboard")
	}
	if jlx.kb.back != field {
		t.Fatalf("the keyboard types into %q, want the search field %q", jlx.kb.back, field)
	}
	// A letter on the on-screen keyboard reaches the field: this is the path
	// a pad's A press on a key takes.
	jlxKbInsert("p", config)
	if w.library.query != "p" {
		t.Fatalf("an on-screen key typed %q into the search, want p", w.library.query)
	}
	jlxKeyboardClose()
	if jlx.focusID != field {
		t.Fatalf("closing the keyboard left the focus on %q, want %q", jlx.focusID, field)
	}

	// A letter typed in Start is the search: the window opens with it inside.
	jlx.startOpen = true
	jlxTextInput(companionTextEvent("pl"), config)
	if jlx.startOpen {
		t.Fatal("typing in Start left the menu open")
	}
	if w.library.query != "pl" {
		t.Fatalf("typing in Start searched for %q, want pl", w.library.query)
	}
	if jlx.focusID != field || jlx.kb.active {
		t.Fatalf("typing in Start left focus %q (keyboard %v), want the field without the keyboard", jlx.focusID, jlx.kb.active)
	}
	if n := len(jlx.wins); n != 1 {
		t.Fatalf("typing in Start opened %d windows, want the one library", n)
	}
}

// TestJlxStartEntryFitsAHandheld is the same entry on the smallest shipped
// canvas: the chip is drawn from the heading row, so a Brick must still hold
// it, on screen and inside the menu card.
func TestJlxStartEntryFitsAHandheld(t *testing.T) {
	profile, ok := deviceScreenProfileFor(DeviceTrimuiBrick)
	if !ok {
		t.Fatal("the Brick's screen profile is missing")
	}
	jlxTestPanel(t, profile.CanvasW, profile.CanvasH, 0, true, false)
	oldUI, oldCursor := jlx, vcursor
	jlx = jlxUI{active: true, screen: jlxScreenDesktop, state: jlxState{Taskbar: "bottom"}, paths: jlxPathsFor(t.TempDir())}
	t.Cleanup(func() {
		jlxWinCloseAll()
		jlx, vcursor = oldUI, oldCursor
	})
	legibleTestInitFonts(t)
	renderer := menuContainmentRenderer(t, profile.CanvasW, profile.CanvasH)
	config := &Config{}

	jlx.startOpen = true
	jlxRender(renderer, config)
	for _, id := range []string{"start:library", "start:search"} {
		hit, ok := jlxNavByID(id)
		if !ok {
			t.Fatalf("the Start menu has no %s entry on a %dx%d screen; its controls are %v",
				id, profile.CanvasW, profile.CanvasH, jlxNavIDs())
		}
		if hit.rect.X < 0 || hit.rect.Y < 0 ||
			hit.rect.X+hit.rect.W > profile.CanvasW || hit.rect.Y+hit.rect.H > profile.CanvasH {
			t.Fatalf("the %s entry is off the %dx%d screen: %+v", id, profile.CanvasW, profile.CanvasH, hit.rect)
		}
		if card, ok := jlxNavByID("start:card"); ok {
			c, r := card.rect, hit.rect
			if r.X < c.X || r.Y < c.Y || r.X+r.W > c.X+c.W || r.Y+r.H > c.Y+c.H {
				t.Fatalf("the %s entry %+v is outside the Start menu's card %+v", id, r, c)
			}
		}
	}

	jlxSetFocus("start:library")
	jlxActivateFocused(config)
	w := jlxActiveWindow()
	if w == nil || w.kind != jlxWinLibrary {
		t.Fatal("the All apps entry opens no All apps window on the handheld canvas")
	}
}

// jlxNavIDs names the controls the last drawing left reachable, for a failure
// message that shows what the pad could press instead.
func jlxNavIDs() []string {
	ids := make([]string, 0, len(jlx.nav))
	for _, h := range jlx.nav {
		ids = append(ids, h.id)
	}
	return ids
}
