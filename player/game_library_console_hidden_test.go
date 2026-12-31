package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLibraryHiddenConsolesFilterAndPersist(t *testing.T) {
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

	setLibraryConsoleHidden("Game Boy Advance", true)
	setLibraryConsoleHidden("game boy advance", true) // same console: folded
	setLibraryConsoleHidden("  NES ", true)
	if !libraryConsoleHidden("Game Boy Advance") || libraryConsoleHidden("SNES") {
		t.Fatalf("console hidden flags wrong: GBA=%v SNES=%v", libraryConsoleHidden("Game Boy Advance"), libraryConsoleHidden("SNES"))
	}
	if got := libraryConsoleHiddenCount(); got != 2 {
		t.Fatalf("hidden console count = %d, want 2", got)
	}

	systems := []librarySystem{
		{Name: "NES", Games: []libraryGame{{Title: "Contra"}}},
		{Name: "SNES", Games: []libraryGame{{Title: "Super Metroid"}}},
		{Name: "Game Boy Advance", Games: []libraryGame{{Title: "Zelda"}}},
		{Name: "Empty Console", Games: nil},
	}
	shown := filterHiddenLibrarySystems(systems, false)
	if len(shown) != 1 || shown[0].Name != "SNES" {
		t.Fatalf("filtered systems = %+v, want only SNES", shown)
	}
	if all := filterHiddenLibrarySystems(systems, true); len(all) != len(systems) {
		t.Fatalf("show hidden returned %d systems, want %d", len(all), len(systems))
	}

	// The choice is saved in game-library.json.
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		t.Fatalf("library view not saved: %v", err)
	}
	setLibraryConsoleHidden("NES", false)
	if libraryConsoleHidden("NES") || libraryConsoleHiddenCount() != 1 {
		t.Fatalf("showing NES again left hidden=%v count=%d", libraryConsoleHidden("NES"), libraryConsoleHiddenCount())
	}
}
