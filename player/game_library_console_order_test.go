package main

import (
	"path/filepath"
	"testing"
)

func TestLibraryConsoleOrderRoundTrip(t *testing.T) {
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

	if got := libraryConsoleOrder(); got != nil {
		t.Fatalf("order defaults to %v, want nil", got)
	}
	setLibraryConsoleOrder([]string{"SNES", "nes", "SNES", " ", "Game Boy"})
	got := libraryConsoleOrder()
	want := []string{"SNES", "nes", "Game Boy"}
	if len(got) != len(want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	setLibraryConsoleOrder(nil)
	if got := libraryConsoleOrder(); got != nil {
		t.Fatalf("clear did not stick: %v", got)
	}
}
