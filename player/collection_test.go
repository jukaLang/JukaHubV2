package main

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCollectionOverviewCountsLibrary(t *testing.T) {
	dir := t.TempDir()
	gameA := filepath.Join(dir, "A.gba")
	gameB := filepath.Join(dir, "B.gba")
	gameC := filepath.Join(dir, "C.sfc")
	for _, p := range []string{gameA, gameB, gameC} {
		if err := os.WriteFile(p, []byte("1234567890"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	state := filepath.Join(dir, "A.state")
	if err := os.WriteFile(state, []byte("state"), 0o644); err != nil {
		t.Fatal(err)
	}
	report := romScanReport{Games: []scannedROM{
		{Path: gameA, System: "Game Boy Advance"},
		{Path: gameB, System: "Game Boy Advance"},
		{Path: gameC, System: "SNES"},
	}}
	lib := gameLibraryReport{
		Total:   3,
		WithArt: 2,
		Systems: []librarySystem{
			{Name: "Game Boy Advance", WithArt: 2, Games: []libraryGame{
				{Path: gameA, System: "Game Boy Advance", Title: "A", HasArt: true},
				{Path: gameB, System: "Game Boy Advance", Title: "B", HasArt: true},
			}},
			{Name: "SNES", Games: []libraryGame{
				{Path: gameC, System: "SNES", Title: "C"},
			}},
		},
	}
	recents := []recentGame{
		{Path: gameA, Title: "A"},
		{Path: filepath.Join(dir, "gone.gba"), Title: "Gone"},
	}
	states := []SaveStateEntry{
		{ID: state, GamePath: gameA, GameTitle: "A"},
		{ID: filepath.Join(dir, "gone.state"), GamePath: gameA, GameTitle: "A"},
	}

	o := collectionOverviewBuild(report, lib, recents, states, 5<<20)
	if o.Games != 3 || o.Systems != 2 || o.WithArt != 2 || o.MissingArt != 1 {
		t.Fatalf("overview counts = %+v", o)
	}
	if o.Bytes != 30 {
		t.Fatalf("library bytes = %d, want 30", o.Bytes)
	}
	if o.Recents != 2 || o.MissingRecents != 1 {
		t.Fatalf("recents = %d missing %d", o.Recents, o.MissingRecents)
	}
	if o.SaveStates != 2 || o.OrphanStates != 1 {
		t.Fatalf("states = %d orphaned %d", o.SaveStates, o.OrphanStates)
	}
	if o.FreeBytes != 5<<20 {
		t.Fatalf("free = %d", o.FreeBytes)
	}
	if len(o.Top) != 2 || o.Top[0].Name != "Game Boy Advance" || o.Top[0].Games != 2 {
		t.Fatalf("top systems = %+v", o.Top)
	}
	text := collectionOverviewReport(o)
	for _, want := range []string{"Games: 3 across 2 systems", "Cover art: 2 of 3 (66%)", "Missing covers: 1",
		"1 missing from the card", "1 missing or orphaned", "Game Boy Advance — 2 games"} {
		if !strings.Contains(text, want) {
			t.Fatalf("overview report lacks %q:\n%s", want, text)
		}
	}
}

func TestLibraryCSVBytesQuotesAndOrders(t *testing.T) {
	lib := gameLibraryReport{
		Total: 2,
		Systems: []librarySystem{
			{Name: "SNES", Games: []libraryGame{
				{System: "SNES", Title: `Zelda, "Link"`, Path: "/roms/Zelda.sfc", Playtime: 90, LastPlayed: time.Unix(1700000000, 0)},
			}},
			{Name: "NES", Games: []libraryGame{
				{System: "NES", Title: "Mario", Path: "/roms/Mario.nes", Art: "/art/Mario.png", HasArt: true},
			}},
		},
	}
	rows, err := csv.NewReader(strings.NewReader(string(libraryCSVBytes(lib)))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("CSV has %d rows, want header + 2 games:\n%v", len(rows), rows)
	}
	if rows[0][0] != "system" || rows[1][1] != `Zelda, "Link"` || rows[1][5] != "90" {
		t.Fatalf("CSV rows = %v", rows)
	}
	if rows[2][4] != "true" || rows[2][3] != "/art/Mario.png" {
		t.Fatalf("cover columns = %v", rows[2])
	}
}

// collectionTestPlatform points JukaHub's data folder at a temp card for one
// test, so the overview reads real files through the production scan.
type collectionTestPlatform struct {
	trimuiLinuxPlatform
	dir string
}

func (p collectionTestPlatform) DataDir() (string, error) { return p.dir, nil }

func TestCollectionOverviewLoadReadsRealCard(t *testing.T) {
	dir := t.TempDir()
	rom := filepath.Join(dir, "Roms", "GBA", "Runtime Game.gba")
	if err := os.MkdirAll(filepath.Dir(rom), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rom, []byte("rom"), 0o644); err != nil {
		t.Fatal(err)
	}
	cover := filepath.Join(dir, "game-art", "Game_Boy_Advance", "Runtime Game.png")
	if err := os.MkdirAll(filepath.Dir(cover), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cover, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := platform
	platform = collectionTestPlatform{dir: dir}
	t.Cleanup(func() { platform = prev })

	report := scanROMLibrary(romLibraryRoots())
	lib := buildGameLibrary(report, libraryArtworkRoot())
	o := collectionOverviewLoad(nil)
	if lib.Total < 1 || lib.WithArt < 1 {
		t.Fatalf("the scan did not find the card's game and cover: total=%d art=%d", lib.Total, lib.WithArt)
	}
	if o.Games != lib.Total || o.Systems != len(lib.Systems) || o.WithArt != lib.WithArt {
		t.Fatalf("overview %+v does not match scan total=%d systems=%d art=%d", o, lib.Total, len(lib.Systems), lib.WithArt)
	}
	var wantBytes int64
	for _, rom := range report.Games {
		if info, err := os.Stat(rom.Path); err == nil && !info.IsDir() {
			wantBytes += info.Size()
		}
	}
	if o.Bytes != wantBytes || o.FreeBytes <= 0 {
		t.Fatalf("overview size/free space = %d/%d, want %d bytes and a measured disk", o.Bytes, o.FreeBytes, wantBytes)
	}
	found := false
	for _, s := range o.Top {
		if s.Name == "Game Boy Advance" && s.Games == 1 && s.WithArt == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("Game Boy Advance is not the scanned system: %+v", o.Top)
	}
}

func TestLibraryExportWritesCSV(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "exports")
	lib := gameLibraryReport{Total: 1, Systems: []librarySystem{
		{Name: "NES", Games: []libraryGame{{System: "NES", Title: "Mario", Path: "/roms/Mario.nes"}}},
	}}
	path, count, err := libraryExportWriteTo(dir, lib)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || path != filepath.Join(dir, "library.csv") {
		t.Fatalf("export = %q %d", path, count)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Mario") || !strings.HasPrefix(string(data), "system,title,path") {
		t.Fatalf("export content = %q", data)
	}
}
