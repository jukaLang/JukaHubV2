package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestGMetaROMPathsCollectsVariantsOfTheSameTitle(t *testing.T) {
	oldLib := gameLib.lib
	t.Cleanup(func() { gameLib.lib = oldLib })
	gameLib.lib = gameLibraryReport{Systems: []librarySystem{
		{
			Name: "Game Boy Advance",
			Games: []libraryGame{
				{Path: "/card/Roms/GBA/Pokemon_Emerald_(USA).gba", System: "Game Boy Advance", Title: "Pokemon Emerald"},
				{Path: "/card/Roms/GBA/Pokemon_Emerald_(Europe).gba", System: "Game Boy Advance", Title: "Pokemon Emerald"},
				{Path: "/card/Roms/GBA/Pokemon_Emerald_(Japan).gba", System: "Game Boy Advance", Title: "Pokemon Emerald", Hidden: true},
				{Path: "/card/Roms/GBA/Pokemon_Ruby_(USA).gba", System: "Game Boy Advance", Title: "Pokemon Ruby"},
				{Path: "/card/Roms/GB/Pokemon_Emerald_(USA).gb", System: "Game Boy", Title: "Pokemon Emerald"},
			},
		},
		{
			Name: "PlayStation",
			Games: []libraryGame{
				{Path: "/card/Roms/PS/Final_Fantasy_VII_(Disc_1).chd", System: "PlayStation", Title: "Final Fantasy VII"},
				{Path: "/card/Roms/PS/Final_Fantasy_VII_(Disc_2).chd", System: "PlayStation", Title: "Final Fantasy VII"},
			},
		},
	}}

	game := libraryGame{Path: "/card/Roms/GBA/Pokemon_Emerald_(USA).gba", System: "Game Boy Advance", Title: "Pokemon Emerald"}
	want := []string{
		"/card/Roms/GBA/Pokemon_Emerald_(USA).gba",
		"/card/Roms/GBA/Pokemon_Emerald_(Europe).gba",
	}
	if got := gmetaROMPaths(game); !reflect.DeepEqual(got, want) {
		t.Fatalf("gmetaROMPaths = %v, want %v", got, want)
	}

	// The current ROM is always included, even when hidden or absent from the
	// visible library: the game page must never show an empty ROM section.
	hidden := libraryGame{Path: "/card/Roms/GBA/Pokemon_Emerald_(Japan).gba", System: "Game Boy Advance", Title: "Pokemon Emerald"}
	wantHidden := []string{hidden.Path,
		"/card/Roms/GBA/Pokemon_Emerald_(Europe).gba",
		"/card/Roms/GBA/Pokemon_Emerald_(USA).gba"}
	if got := gmetaROMPaths(hidden); !reflect.DeepEqual(got, wantHidden) {
		t.Fatalf("hidden game ROMs = %v, want %v", got, wantHidden)
	}
	standalone := libraryGame{Path: "/card/Roms/Unknown/Only.gba", System: "Game Boy Advance", Title: "Only"}
	if got := gmetaROMPaths(standalone); !reflect.DeepEqual(got, []string{standalone.Path}) {
		t.Fatalf("standalone game ROMs = %v, want only itself", got)
	}

	// Browser games have no ROM files.
	if got := gmetaROMPaths(libraryGame{Path: "/card/Games/HTML5/Celeste/index.html", System: html5LibrarySystem}); got != nil {
		t.Fatalf("HTML5 game ROMs = %v, want nil", got)
	}

	// Multi-disc sets are collected the same way.
	disc1 := libraryGame{Path: "/card/Roms/PS/Final_Fantasy_VII_(Disc_1).chd", System: "PlayStation", Title: "Final Fantasy VII"}
	wantDiscs := []string{
		"/card/Roms/PS/Final_Fantasy_VII_(Disc_1).chd",
		"/card/Roms/PS/Final_Fantasy_VII_(Disc_2).chd",
	}
	if got := gmetaROMPaths(disc1); !reflect.DeepEqual(got, wantDiscs) {
		t.Fatalf("multi-disc ROMs = %v, want %v", got, wantDiscs)
	}
}

func TestGMetaInspectROMsReadsRegionAndSize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Pokemon_Emerald_(USA).gba")
	if err := os.WriteFile(path, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	roms := gmetaInspectROMs([]string{path})
	if len(roms) != 1 {
		t.Fatalf("roms = %v, want one", roms)
	}
	if roms[0].region != "USA" {
		t.Errorf("region = %q, want USA", roms[0].region)
	}
	if roms[0].size != 10 {
		t.Errorf("size = %d, want 10", roms[0].size)
	}
	if got := gmetaROMSummary(roms[0]); got == "" {
		t.Errorf("summary is empty for a real ROM")
	}
}

func TestGMetaNextROM(t *testing.T) {
	oldUI := gmetaUI
	t.Cleanup(func() { gmetaUI = oldUI })
	gmetaUI = gmetaDetails{
		game: libraryGame{Path: "b.gba", System: "Game Boy Advance", Title: "Game"},
		roms: gmetaInitialROMs([]string{"a.gba", "b.gba", "c.gba"}),
	}
	if path, ok := gmetaNextROM(1); !ok || path != "c.gba" {
		t.Errorf("next = %q, %v; want c.gba, true", path, ok)
	}
	if path, ok := gmetaNextROM(-1); !ok || path != "a.gba" {
		t.Errorf("previous = %q, %v; want a.gba, true", path, ok)
	}
	if _, ok := gmetaNextROM(2); ok {
		t.Errorf("past the end should report false")
	}
	gmetaUI.roms = gmetaInitialROMs([]string{"b.gba"})
	if _, ok := gmetaNextROM(1); ok {
		t.Errorf("a single ROM should report false")
	}
}
