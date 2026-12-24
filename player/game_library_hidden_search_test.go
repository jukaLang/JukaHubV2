package main

import (
	"path/filepath"
	"testing"
)

// A hidden game stays out of normal browsing, but a search finds it, marks it
// (hidden), and lets one press put it back. The same holds for a game in a
// hidden console.
func TestHiddenGamesAppearInSearchAndUnhide(t *testing.T) {
	prevPath := libraryViewPath
	libraryViewStore.mu.Lock()
	prevLoaded, prevData := libraryViewStore.loaded, libraryViewStore.data
	libraryViewStore.mu.Unlock()
	path := filepath.Join(t.TempDir(), "game-library.json")
	libraryViewPath = func() string { return path }
	libraryViewStore.mu.Lock()
	libraryViewStore.loaded = false
	libraryViewStore.data = libraryViewFile{}
	libraryViewStore.mu.Unlock()
	t.Cleanup(func() {
		libraryViewPath = prevPath
		libraryViewStore.mu.Lock()
		libraryViewStore.loaded, libraryViewStore.data = prevLoaded, prevData
		libraryViewStore.mu.Unlock()
	})

	setLibraryConsoleHidden("SNES", true)
	setLibraryGameHidden("key-contra", true)
	systems := []librarySystem{
		{Name: "NES", Games: []libraryGame{
			{Title: "Contra", Path: "/roms/Contra.nes", System: "NES", ContentKey: "key-contra", Hidden: true},
			{Title: "Metroid", Path: "/roms/Metroid.nes", System: "NES", ContentKey: "key-metroid"},
		}},
		{Name: "SNES", Games: []libraryGame{
			{Title: "Super Metroid", Path: "/roms/Super Metroid.sfc", System: "SNES", ContentKey: "key-super"},
		}},
	}

	// Normal browsing hides the hidden game and the hidden console.
	browsed := libraryHiddenFilteredSystems(systems, "", false)
	if len(browsed) != 1 || browsed[0].Name != "NES" || len(browsed[0].Games) != 1 || browsed[0].Games[0].Title != "Metroid" {
		t.Fatalf("browsing showed %+v, want only NES Metroid", browsed)
	}

	// A search finds the hidden game even with Show hidden off.
	hits := filterLibrarySystems(libraryHiddenFilteredSystems(systems, "contra", false), "contra")
	if len(hits) != 1 || len(hits[0].Games) != 1 || hits[0].Games[0].Title != "Contra" || !hits[0].Games[0].Hidden {
		t.Fatalf("search for hidden Contra = %+v", hits)
	}
	if !libraryGameHiddenTag(hits[0].Games[0]) {
		t.Fatal("hidden search result has no (hidden) tag")
	}

	// A search also finds a game whose console is hidden, and marks it hidden.
	snesHits := filterLibrarySystems(libraryHiddenFilteredSystems(systems, "super metroid", false), "super metroid")
	if len(snesHits) != 1 || len(snesHits[0].Games) != 1 || snesHits[0].Games[0].Title != "Super Metroid" {
		t.Fatalf("search for game in hidden console = %+v", snesHits)
	}
	if !libraryGameHiddenTag(snesHits[0].Games[0]) {
		t.Fatal("game in a hidden console has no (hidden) tag in search")
	}

	// One press unhides the hidden game.
	if msg, ok := libraryUnhideSearchGame(hits[0].Games[0]); !ok || msg == "" {
		t.Fatalf("unhide hidden game = %q, %v", msg, ok)
	}
	if libraryViewSnapshot().Games["key-contra"].Hidden {
		t.Fatal("Contra still hidden after one-press unhide")
	}
	// The app refreshes the decorated library after an unhide; mirror that on
	// this hand-built snapshot.
	systems[0].Games[0].Hidden = false
	if again := libraryHiddenFilteredSystems(systems, "", false); len(again) != 1 || len(again[0].Games) != 2 {
		t.Fatalf("NES after unhide = %+v, want Contra and Metroid", again)
	}

	// One press on a game in a hidden console brings the console back.
	if msg, ok := libraryUnhideSearchGame(snesHits[0].Games[0]); !ok || msg == "" {
		t.Fatalf("unhide hidden console game = %q, %v", msg, ok)
	}
	if libraryConsoleHidden("SNES") || libraryConsoleHiddenCount() != 0 {
		t.Fatalf("SNES still hidden after one-press unhide (hidden=%v count=%d)", libraryConsoleHidden("SNES"), libraryConsoleHiddenCount())
	}
	if again := libraryHiddenFilteredSystems(systems, "", false); len(again) != 2 {
		t.Fatalf("systems after console unhide = %+v, want NES and SNES", again)
	}
}
