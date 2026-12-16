package main

// jukalinux_files_filter_test.go — Files can filter a folder by name and
// sort it: the toolbar's Filter button and Sort button, Ctrl+F, typing,
// Enter for the first match, Esc and the crosses and menu row to clear,
// and the name/size/newest orders with folders always first. Row numbers
// count into the filtered view, so what is opened is what is seen.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxTestViewNames is the names a Files window shows, in draw order.
func jlxTestViewNames(w *jlxWindow) []string {
	var out []string
	for _, e := range jlxFilesView(w.files) {
		out = append(out, e.name)
	}
	return out
}

func jlxTestFilesFilter(t *testing.T, w *jlxWindow) string {
	t.Helper()
	w.files.mu.Lock()
	defer w.files.mu.Unlock()
	return w.files.filter
}

// TestJukaLinuxFilesFilterNarrowsTheList drives the toolbar's Filter button
// and typing: the list narrows to the matches, the focus follows the typed
// text, a row press opens the file the filtered row names, and Esc brings
// the whole list back.
func TestJukaLinuxFilesFilterNarrowsTheList(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	jlxTestUser(t, "u1", "Stepan")
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, "alpha.txt"), []byte("one"), 0o644)
	os.WriteFile(filepath.Join(home, "alpine.zip"), []byte("two"), 0o644)
	os.WriteFile(filepath.Join(home, "beta.txt"), []byte("three"), 0o644)
	os.MkdirAll(filepath.Join(home, "Alps"), 0o755)

	jlxOpenFiles(cfg, home)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinFiles {
		t.Fatal("Files did not open")
	}
	jlxFilesWait(w.files)
	g.frame()
	if _, ok := jlxNavByID(jlxWinID(w, "filterbtn")); !ok {
		t.Fatal("the Files toolbar has no Filter button")
	}
	if _, ok := jlxNavByID(jlxWinID(w, "sort")); !ok {
		t.Fatal("the Files toolbar has no Sort button")
	}

	// The Filter button brings the field up with the on-screen keyboard.
	g.walk(jlxWinID(w, "filterbtn"))
	g.press(sdl.CONTROLLER_BUTTON_A)
	if !jlx.kb.active {
		t.Fatal("the Filter button did not bring up the on-screen keyboard")
	}
	w.files.mu.Lock()
	filterOn := w.files.filterOn
	w.files.mu.Unlock()
	if !filterOn {
		t.Fatal("the Filter button did not put the typing on the filter field")
	}

	// Typing narrows the list: every word must appear in the name.
	jlxWinText(w, "alp")
	g.frame()
	got := jlxTestViewNames(w)
	want := []string{"Alps", "alpha.txt", "alpine.zip"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("filter \"alp\" shows %v, want %v", got, want)
	}
	// The field drawn is a control the pad can reach, with its clear cross.
	if _, ok := jlxNavByID(jlxWinID(w, "filter:clear")); !ok {
		t.Fatal("the filter field has no clear cross a pad can reach")
	}

	// A second word narrows further.
	jlxWinText(w, " txt")
	g.frame()
	got = jlxTestViewNames(w)
	if strings.Join(got, ",") != "alpha.txt" {
		t.Fatalf("filter \"alp txt\" shows %v, want [alpha.txt]", got)
	}

	// Backspace widens it again, one rune at a time.
	jlxWinBackspace(w)
	jlxWinBackspace(w)
	jlxWinBackspace(w)
	jlxWinBackspace(w)
	if f := jlxTestFilesFilter(t, w); f != "alp" {
		t.Fatalf("four backspaces left filter %q, want alp", f)
	}
	g.frame()
	if got := jlxTestViewNames(w); len(got) != 3 {
		t.Fatalf("filter %q shows %v, want the three matches", jlxTestFilesFilter(t, w), got)
	}

	// The focused entry is the filtered row's file, and opening row 0
	// opens what is drawn first ('Alps' is a folder: Files goes into it,
	// and the filter goes away with the folder).
	jlxFilesFocusName(w, "alpha.txt")
	if entry, ok := jlxFilesFocusedEntry(w); !ok || entry.name != "alpha.txt" {
		t.Fatalf("the focused entry is %+v (%v), want alpha.txt", entry, ok)
	}
	jlxFilesOpenEntry(w, cfg, 0)
	jlxFilesWait(w.files)
	g.frame()
	if dir := jlxFilesDir(w.files); filepath.Clean(dir) != filepath.Join(home, "Alps") {
		t.Fatalf("opening the first filtered row went to %q, want the Alps folder", dir)
	}
	if f := jlxTestFilesFilter(t, w); f != "" {
		t.Fatalf("going into a folder left filter %q behind", f)
	}

	// Esc on the field clears it and puts the whole list back. Back in the
	// folder with files, a filter that matches nothing offers one button
	// to clear it, so a pad need not reach the field's delete key.
	if !jlxFilesUp(w) {
		t.Fatal("Up did not leave the Alps folder")
	}
	jlxFilesWait(w.files)
	jlxFilesFocusFilter(w)
	jlxWinText(w, "zzz")
	g.frame()
	if got := jlxTestViewNames(w); len(got) != 0 {
		t.Fatalf("filter \"zzz\" shows %v, want nothing", got)
	}
	if _, ok := jlxNavByID(jlxWinID(w, "filter:none")); !ok {
		t.Fatal("a filter with no matches has no Clear the filter button")
	}
	// The first Esc puts the on-screen keyboard away (as B does); the
	// second, back on the field, clears the filter.
	if !jlxTestFileKey(cfg, sdl.K_ESCAPE, 0) {
		t.Fatal("the first Esc was not taken")
	}
	if jlx.kb.active {
		t.Fatal("the first Esc did not put the keyboard away")
	}
	if !jlxTestFileKey(cfg, sdl.K_ESCAPE, 0) {
		t.Fatal("Esc was not taken on the filter field")
	}
	if f := jlxTestFilesFilter(t, w); f != "" {
		t.Fatalf("Esc left filter %q, want it cleared", f)
	}
	w.files.mu.Lock()
	on := w.files.filterOn
	w.files.mu.Unlock()
	if on {
		t.Fatal("Esc left the filter field up")
	}
	g.frame()
	if got := jlxTestViewNames(w); len(got) != 4 {
		t.Fatalf("after Esc the list shows %v, want the whole folder back", got)
	}
}

// TestJukaLinuxFilesFilterEnterAndClear checks Enter on the field opens the
// first match, the clear cross empties the words but keeps the field, the
// window menu's Clear the filter row is there while filtering, and B on
// the field clears instead of going up.
func TestJukaLinuxFilesFilterEnterAndClear(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	jlxTestUser(t, "u1", "Stepan")
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, "notes-one.txt"), []byte("one"), 0o644)
	os.WriteFile(filepath.Join(home, "notes-two.txt"), []byte("two"), 0o644)

	jlxOpenFiles(cfg, home)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinFiles {
		t.Fatal("Files did not open")
	}
	jlxFilesWait(w.files)
	g.frame()

	// Ctrl+F puts the typing on the filter field.
	if !jlxTestFileKey(cfg, sdl.K_f, sdl.KMOD_CTRL) {
		t.Fatal("Ctrl+F was not taken in Files")
	}
	jlxWinText(w, "two")
	if jlx.focusID != jlxWinID(w, "filter") {
		t.Fatalf("typing after Ctrl+F left the focus on %q, not the filter field", jlx.focusID)
	}
	g.frame()

	// The window menu offers to clear the filter while there is one.
	jlxWinMenu(w, 40, 60)
	found := false
	for _, item := range jlx.menu.items {
		if item.label == "Clear the filter" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("the Files window menu has no Clear the filter row while filtering")
	}
	jlx.menu.open = false
	jlx.focusID = jlxWinID(w, "filter")

	// Enter opens the first (only) match in the editor, and the keyboard goes.
	jlxWinEnter(w, cfg)
	top := jlxWinTop()
	if top == nil || top.kind != jlxWinEdit || top.edit == nil || filepath.Clean(top.edit.path) != filepath.Join(home, "notes-two.txt") {
		t.Fatalf("Enter on the filter opened %+v, want the editor on notes-two.txt", top)
	}
	if jlx.kb.active {
		t.Fatal("the keyboard stayed open after Enter opened the match")
	}
	jlxWinClose(top, cfg)
	jlxWinActivate(w.id)
	g.frame()

	// The field's clear cross empties the words but keeps the field up.
	jlxFilesClearFilter(w, true)
	jlxWinText(w, "one")
	clear := jlxWinID(w, "filter:clear")
	hit, ok := jlxNavByID(clear)
	if !ok {
		t.Fatalf("the filter field has no %q a pad can reach", clear)
	}
	jlxActivateHit(&hit, cfg)
	if f := jlxTestFilesFilter(t, w); f != "" {
		t.Fatalf("the clear cross left filter %q", f)
	}
	if jlx.focusID != jlxWinID(w, "filter") {
		t.Fatalf("the clear cross focused %q, not the still-open field", jlx.focusID)
	}
	g.frame()
	if got := jlxTestViewNames(w); len(got) != 2 {
		t.Fatalf("after clearing, the list shows %v, want both files", got)
	}

	// B on the field (keyboard put away) clears the filter instead of
	// going up; the next B goes up as it always did.
	jlxWinText(w, "one")
	jlxKeyboardClose()
	if !jlxWinBack(w, cfg) {
		t.Fatal("B on the filter field was not taken")
	}
	if f := jlxTestFilesFilter(t, w); f != "" {
		t.Fatalf("B left filter %q, want it cleared", f)
	}
	if dir := jlxFilesDir(w.files); filepath.Clean(dir) != filepath.Clean(home) {
		t.Fatalf("B on the field went to %q, want to stay in the folder", dir)
	}
}

// TestJukaLinuxFilesSortOrders checks the Sort button's three orders:
// folders first in each, name then largest then newest, with the focused
// file staying focused across a re-sort.
func TestJukaLinuxFilesSortOrders(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	cfg := g.cfg
	jlxTestUser(t, "u1", "Stepan")
	home := t.TempDir()
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)
	write := func(name, data string, mod time.Time) {
		path := filepath.Join(home, name)
		os.WriteFile(path, []byte(data), 0o644)
		os.Chtimes(path, mod, mod)
	}
	// Name, size and newest each give a different order here: aaa is the
	// newest and smallest, bbb the largest and oldest, ccc in between.
	write("aaa.txt", "xx", base.Add(2*time.Hour))
	write("bbb.txt", strings.Repeat("x", 5000), base)
	write("ccc.txt", strings.Repeat("x", 60), base.Add(time.Hour))
	os.MkdirAll(filepath.Join(home, "Folder"), 0o755)

	jlxOpenFiles(cfg, home)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinFiles {
		t.Fatal("Files did not open")
	}
	jlxFilesWait(w.files)
	g.frame()

	names := func() string { return strings.Join(jlxTestViewNames(w), ",") }
	if got := names(); got != "Folder,aaa.txt,bbb.txt,ccc.txt" {
		t.Fatalf("by name the list is %s", got)
	}

	// Focus ccc.txt, then cycle to size: folders stay first, largest next,
	// and the focused file keeps the focus.
	jlxTestFocusFile(t, g, w, "ccc.txt")
	jlxFilesCycleSort(w)
	g.frame()
	if got := names(); got != "Folder,bbb.txt,ccc.txt,aaa.txt" {
		t.Fatalf("by size the list is %s, want Folder,bbb.txt,ccc.txt,aaa.txt", got)
	}
	if entry, ok := jlxFilesFocusedEntry(w); !ok || entry.name != "ccc.txt" {
		t.Fatalf("after sorting by size the focused entry is %+v (%v), want ccc.txt", entry, ok)
	}
	if !strings.Contains(jlx.notice, "size") {
		t.Fatalf("sorting by size said %q", jlx.notice)
	}

	// Newest first: aaa (base+2h), ccc (base+1h), bbb (base).
	jlxFilesCycleSort(w)
	g.frame()
	if got := names(); got != "Folder,aaa.txt,ccc.txt,bbb.txt" {
		t.Fatalf("by newest the list is %s, want Folder,aaa.txt,ccc.txt,bbb.txt", got)
	}

	// And back to name.
	jlxFilesCycleSort(w)
	g.frame()
	if got := names(); got != "Folder,aaa.txt,bbb.txt,ccc.txt" {
		t.Fatalf("back by name the list is %s", got)
	}
	w.files.mu.Lock()
	mode := w.files.sortMode
	w.files.mu.Unlock()
	if mode != jlxFilesSortName {
		t.Fatalf("three cycles left sort mode %d, want name", mode)
	}

	// The sort survives standing still: a refresh keeps the order.
	jlxFilesCycleSort(w) // size
	jlxFilesRefresh(home)
	g.frame()
	if got := names(); got != "Folder,bbb.txt,ccc.txt,aaa.txt" {
		t.Fatalf("after a refresh the list is %s, want the size order kept", got)
	}
}

// TestJukaLinuxFilesFilterSortOnTheBrickHalf checks the new toolbar
// buttons and the filter field fit a Brick's half window at the largest
// text size: every control the window draws is inside it.
func TestJukaLinuxFilesFilterSortOnTheBrickHalf(t *testing.T) {
	g := newJlxTestRig(t, 1024, 768, 3.5, true, false)
	cfg := g.cfg
	home := jlxTestUser(t, "u1", "Stepan")
	os.WriteFile(filepath.Join(home, "alpha.txt"), []byte("one"), 0o644)
	jlxOpenFiles(cfg, home)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinFiles {
		t.Fatal("Files did not open")
	}
	jlxFilesWait(w.files)
	jlxTestTextSize(t, 1.45)
	g.frame()
	for _, id := range []string{"filterbtn", "sort"} {
		hit, ok := jlxNavByID(jlxWinID(w, id))
		if !ok {
			t.Fatalf("the Brick half has no %q control", id)
		}
		if hit.rect.X < w.rect.X || hit.rect.Y < w.rect.Y ||
			hit.rect.X+hit.rect.W > w.rect.X+w.rect.W ||
			hit.rect.Y+hit.rect.H > w.rect.Y+w.rect.H {
			t.Fatalf("the %q button at %+v is outside its window %+v", id, hit.rect, w.rect)
		}
	}
	// The filter field fits too, with a word and its count in it.
	jlxFilesFocusFilter(w)
	jlxWinText(w, "alp")
	g.frame()
	hit, ok := jlxNavByID(jlxWinID(w, "filter"))
	if !ok {
		t.Fatal("the filter field is not a control on the Brick half")
	}
	if hit.rect.X < w.rect.X || hit.rect.X+hit.rect.W > w.rect.X+w.rect.W {
		t.Fatalf("the filter field at %+v is outside its window %+v", hit.rect, w.rect)
	}
}
