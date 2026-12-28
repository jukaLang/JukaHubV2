package main

import (
	"os"
	"path/filepath"
	"testing"
)

func playNextTestGame(t *testing.T, dir, name, title string) libraryGame {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("rom "+name), 0o644); err != nil {
		t.Fatal(err)
	}
	return libraryGame{Path: p, System: "nes", Title: title}
}

func playNextTestReset(t *testing.T, path string) {
	t.Helper()
	prevPath := playNextPathOverride
	playNextStore.mu.Lock()
	prevLoaded, prevItems := playNextStore.loaded, playNextStore.items
	playNextStore.loaded, playNextStore.items = false, nil
	playNextStore.mu.Unlock()
	playNextPathOverride = path
	t.Cleanup(func() {
		playNextPathOverride = prevPath
		playNextStore.mu.Lock()
		playNextStore.loaded, playNextStore.items = prevLoaded, prevItems
		playNextStore.mu.Unlock()
	})
}

func TestPlayNextQueueStoreAndOrder(t *testing.T) {
	dir := t.TempDir()
	playNextTestReset(t, filepath.Join(dir, "play-next.json"))
	romDir := filepath.Join(dir, "roms")
	if err := os.MkdirAll(romDir, 0o755); err != nil {
		t.Fatal(err)
	}
	a := playNextTestGame(t, romDir, "a.nes", "Alpha")
	b := playNextTestGame(t, romDir, "b.nes", "Beta")
	c := playNextTestGame(t, romDir, "c.nes", "Gamma")

	for _, g := range []libraryGame{a, b, c} {
		e, ok := playNextEntryFor(g)
		if !ok {
			t.Fatalf("entry for %s not made", g.Path)
		}
		if added, full := playNextAddEntry(e); !added || full {
			t.Fatalf("add %s: added=%v full=%v", g.Title, added, full)
		}
	}
	// Adding the same game again is refused.
	if e, _ := playNextEntryFor(a); func() bool { added, _ := playNextAddEntry(e); return added }() {
		t.Fatal("duplicate game was added")
	}
	list := playNextList()
	if len(list) != 3 || list[0].Title != "Alpha" || list[1].Title != "Beta" || list[2].Title != "Gamma" {
		t.Fatalf("queue order = %+v", list)
	}
	// Move Beta to the front, then persist and reload from disk.
	if !playNextMove(1, -1) {
		t.Fatal("move failed")
	}
	if next, ok := playNextNext(); !ok || next.Title != "Beta" {
		t.Fatalf("next = %+v, ok=%v", next, ok)
	}
	playNextStore.mu.Lock()
	playNextStore.loaded, playNextStore.items = false, nil
	playNextStore.mu.Unlock()
	list = playNextList()
	if len(list) != 3 || list[0].Title != "Beta" || list[1].Title != "Alpha" {
		t.Fatalf("reloaded queue = %+v", list)
	}
	// Launching a queued game removes it by path.
	if !playNextRemoveGame(libraryGame{Path: b.Path, System: "nes"}) {
		t.Fatal("remove by launch failed")
	}
	if items := playNextList(); len(items) != 2 || items[0].Title != "Alpha" {
		t.Fatalf("after remove = %+v", items)
	}
	if _, ok := playNextRemoveAt(9); ok {
		t.Fatal("out of range remove succeeded")
	}
	if playNextMove(0, -1) {
		t.Fatal("move past the start succeeded")
	}
}
