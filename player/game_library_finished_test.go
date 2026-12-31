package main

import (
	"path/filepath"
	"testing"
)

func TestLibraryGameFinishedRoundTrip(t *testing.T) {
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

	key := "nes/supermario.nes"
	if libraryGameFinished(key) {
		t.Fatal("finished defaults on")
	}
	setLibraryGameFinished(key, true)
	if !libraryGameFinished(key) {
		t.Fatal("finished did not stick")
	}
	setLibraryGameFinished(key, false)
	if libraryGameFinished(key) {
		t.Fatal("finished did not clear")
	}
	setLibraryGameFinished("", true)
	if libraryGameFinished("") {
		t.Fatal("empty key finished")
	}
}
