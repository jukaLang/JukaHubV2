package main

import (
	"path/filepath"
	"testing"
)

func TestHiddenItemsManagerListsAndUnhidesAll(t *testing.T) {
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
	prevLib := gameLib.lib
	t.Cleanup(func() {
		libraryViewPath = prevPath
		gameLib.lib = prevLib
		libraryViewStore.mu.Lock()
		libraryViewStore.loaded, libraryViewStore.data = prevLoaded, prevData
		libraryViewStore.mu.Unlock()
	})

	setLibraryConsoleHidden("SNES", true)
	setLibraryGameHidden("key-contra", true)
	gameLib.lib = gameLibraryReport{Systems: []librarySystem{
		{Name: "NES", Games: []libraryGame{
			{Title: "Contra", Path: "/nonexistent/Contra.nes", ContentKey: "key-contra", Hidden: true},
			{Title: "Metroid", Path: "/nonexistent/Metroid.nes", ContentKey: "key-metroid"},
		}},
		{Name: "SNES", Games: []libraryGame{
			{Title: "Super Metroid", Path: "/nonexistent/Super Metroid.sfc", ContentKey: "key-super"},
		}},
	}}

	items := buildHiddenItems()
	if len(items) != 2 {
		t.Fatalf("hidden items = %+v, want a console and a game", items)
	}
	if !items[0].console || items[0].title != "SNES" || items[0].detail != "Console · 1 game" {
		t.Fatalf("first row = %+v, want the hidden SNES console", items[0])
	}
	if items[1].console || items[1].title != "Contra" || items[1].key != "key-contra" || items[1].detail != "NES · Game" {
		t.Fatalf("second row = %+v, want Contra on NES", items[1])
	}
	if got := hiddenItemsCount(); got != 2 {
		t.Fatalf("hiddenItemsCount = %d, want 2", got)
	}

	libraryUnhideAll()
	snap := libraryViewSnapshot()
	if len(snap.HiddenConsoles) != 0 {
		t.Fatalf("hidden consoles after unhide all = %v", snap.HiddenConsoles)
	}
	for key, view := range snap.Games {
		if view.Hidden {
			t.Fatalf("game %q still hidden after unhide all", key)
		}
	}
	gameLib.lib.Systems[0].Games[0].Hidden = false
	gameLib.lib.Systems[0].Games[1].Hidden = false
	gameLib.lib.Systems[1].Games[0].Hidden = false
	if got := len(buildHiddenItems()); got != 0 {
		t.Fatalf("rows after unhide all = %d, want 0", got)
	}
}
