package main

// collection_tools_test.go — proves the two collection tools are reachable from
// the UI's real registries, not merely defined. The Tools hub test builds the
// same tile list the page draws and then runs toolsHubActivate; the Home search
// test runs the same screen index and query function the sheet uses. The CSV
// test exports a real scanned card and checks the header and one row per game.

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollectionToolsAreInToolsRegistry(t *testing.T) {
	tiles := toolsHubBuildTiles(&Config{}, toolsHubNet{}, toolsHubSlowValues{}, "")
	want := map[string]string{
		"collection": "Collection overview",
		"exportlib":  "Export game list",
	}
	found := map[string]bool{}
	for _, tile := range tiles {
		if label, ok := want[tile.id]; ok {
			if tile.label != label {
				t.Fatalf("tile %q label = %q, want %q", tile.id, tile.label, label)
			}
			found[tile.id] = true
		}
	}
	for id := range want {
		if !found[id] {
			t.Fatalf("Tools registry is missing tile %q", id)
		}
	}
}

func TestCollectionToolsLaunchFromTheirTiles(t *testing.T) {
	prevTiles := toolsHub.tiles
	prevSound := toolsHubActivateSound
	prevCollection := collectionOverviewLaunch
	prevExport := libraryExportLaunch
	t.Cleanup(func() {
		toolsHub.tiles = prevTiles
		toolsHubActivateSound = prevSound
		collectionOverviewLaunch = prevCollection
		libraryExportLaunch = prevExport
	})
	toolsHubActivateSound = func() {}
	launched := ""
	collectionOverviewLaunch = func(*Config) { launched = "collection" }
	libraryExportLaunch = func(*Config) { launched = "exportlib" }

	for _, id := range []string{"collection", "exportlib"} {
		toolsHub.tiles = []toolsHubTile{{id: id, label: id}}
		launched = ""
		toolsHubActivate(&Config{}, 0)
		if launched != id {
			t.Fatalf("activating tile %q launched %q", id, launched)
		}
	}
}

func TestCollectionToolsAreInHomeSearch(t *testing.T) {
	prevCollection := collectionOverviewLaunch
	prevExport := libraryExportLaunch
	t.Cleanup(func() {
		collectionOverviewLaunch = prevCollection
		libraryExportLaunch = prevExport
	})
	launched := ""
	collectionOverviewLaunch = func(*Config) { launched = "Collection overview" }
	libraryExportLaunch = func(*Config) { launched = "Export game list" }

	screens := homeSearchScreens(nil)
	for query, title := range map[string]string{
		"collection overview": "Collection overview",
		"export game list":    "Export game list",
	} {
		rows := homeSearchResults(query, homeSearchSources{screens: screens, online: true})
		found := false
		for _, row := range rows {
			if row.Title == title {
				found = true
				if row.Action == nil {
					t.Fatalf("%q row has no action", title)
				}
				launched = ""
				row.Action(&Config{})
				if launched != title {
					t.Fatalf("Home search %q opened %q, want %q", query, launched, title)
				}
			}
		}
		if !found {
			t.Fatalf("Home search for %q did not surface %q", query, title)
		}
	}
}

func TestLibraryExportCSVMatchesScannedLibrary(t *testing.T) {
	dir := t.TempDir()
	romDir := filepath.Join(dir, "Roms", "GBA")
	if err := os.MkdirAll(romDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var games []string
	for _, name := range []string{"One.gba", "Two, with comma.gba"} {
		path := filepath.Join(romDir, name)
		if err := os.WriteFile(path, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		games = append(games, filepath.Clean(path))
	}
	prev := platform
	platform = collectionTestPlatform{dir: dir}
	t.Cleanup(func() { platform = prev })

	report := scanROMLibrary(romLibraryRoots())
	lib := buildGameLibrary(report, libraryArtworkRoot())
	path, count, err := libraryExportWriteTo(t.TempDir(), lib)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(string(mustReadFile(t, path)))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(rows[0], ",") != strings.Join(libraryCSVHeader, ",") {
		t.Fatalf("CSV header = %v, want %v", rows[0], libraryCSVHeader)
	}
	if count != lib.Total || len(rows)-1 != lib.Total {
		t.Fatalf("export count=%d rows=%d library total=%d", count, len(rows)-1, lib.Total)
	}
	if lib.Total < len(games) {
		t.Fatalf("scan found %d games, want at least the %d written", lib.Total, len(games))
	}
	exported := map[string]bool{}
	for _, row := range rows[1:] {
		if len(row) != len(libraryCSVHeader) {
			t.Fatalf("malformed CSV row: %v", row)
		}
		exported[filepath.Clean(row[2])] = true
	}
	for _, path := range games {
		if !exported[path] {
			t.Fatalf("CSV is missing scanned game %q", path)
		}
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
