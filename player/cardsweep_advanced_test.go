package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCardSweepDuplicatesLargeEmptyAndBreakdown(t *testing.T) {
	tmp := t.TempDir()
	card := filepath.Join(tmp, "SD")
	app := filepath.Join(card, "Apps", "JukaHub")
	data := filepath.Join(app, "data")
	roots := cardSweepRoots{AppDir: app, DataDir: data, CardRoot: card}

	// Two identical ROM copies and one different copy of the same size.
	dupKeep := filepath.Join(card, "Roms", "GBA", "a.gba")
	dupExtra := filepath.Join(card, "Roms", "GBA", "b.gba")
	unique := filepath.Join(card, "Roms", "GBA", "c.gba")
	cardSweepTestWrite(t, dupKeep, "same-rom-data")
	cardSweepTestWrite(t, dupExtra, "same-rom-data")
	cardSweepTestWrite(t, unique, "other-rom-data")

	// An empty folder nested in Roms, and one in Saves.
	emptyDir := filepath.Join(card, "Roms", "GBA", "Empty")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	saveDir := filepath.Join(card, "Saves", "GBA")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cardSweepTestWrite(t, filepath.Join(saveDir, "game.srm"), "save")
	emptySave := filepath.Join(card, "Saves", "GB")
	if err := os.MkdirAll(emptySave, 0o755); err != nil {
		t.Fatal(err)
	}

	// A large file (sparse) in Videos.
	big := filepath.Join(card, "Videos", "movie.mp4")
	if err := os.MkdirAll(filepath.Dir(big), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(cardSweepLargeBytes + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	// A game save that is duplicated must never be listed as a duplicate.
	saveA := filepath.Join(card, "Saves", "GBA", "one.srm")
	saveB := filepath.Join(card, "Saves", "GBA", "two.srm")
	cardSweepTestWrite(t, saveA, "identical-save")
	cardSweepTestWrite(t, saveB, "identical-save")

	res := cardSweepScanAll(roots)
	byID := map[string]cardSweepGroup{}
	for _, g := range res.Groups {
		byID[g.ID] = g
	}
	has := func(id, p string) bool {
		for _, q := range byID[id].Paths {
			if filepath.Clean(q) == filepath.Clean(p) {
				return true
			}
		}
		return false
	}

	dups := byID[cardSweepDuplicates]
	if dups.Count != 1 || !has(cardSweepDuplicates, dupExtra) || has(cardSweepDuplicates, dupKeep) {
		t.Fatalf("duplicates: count=%d paths=%v", dups.Count, dups.Paths)
	}
	for _, p := range dups.Paths {
		if filepath.Clean(p) == filepath.Clean(saveA) || filepath.Clean(p) == filepath.Clean(saveB) {
			t.Fatalf("a save file was listed as a duplicate: %s", p)
		}
	}
	if dups.Note == "" {
		t.Error("duplicates group has no note")
	}
	if cardSweepDefaultOn(cardSweepDuplicates) || cardSweepDefaultOn(cardSweepLarge) || !cardSweepDefaultOn(cardSweepEmpty) {
		t.Error("default switches are wrong")
	}

	if !has(cardSweepLarge, big) {
		t.Fatalf("large file not listed: %v", byID[cardSweepLarge].Paths)
	}
	if !has(cardSweepEmpty, emptyDir) || !has(cardSweepEmpty, emptySave) {
		t.Fatalf("empty folders not listed: %v", byID[cardSweepEmpty].Paths)
	}
	if has(cardSweepEmpty, filepath.Join(card, "Roms")) || has(cardSweepEmpty, filepath.Join(card, "Roms", "GBA")) {
		t.Error("a content folder root or non-empty folder was listed as empty")
	}

	found := false
	for _, f := range res.Folders {
		if f.Name == "Roms" && f.Bytes >= 3*int64(len("same-rom-data"))-20 {
			found = true
		}
	}
	if !found {
		t.Fatalf("folder breakdown missing Roms: %+v", res.Folders)
	}

	// Clean only the safe empty folders (0 bytes freed, still counts).
	on := map[string]bool{cardSweepEmpty: true}
	del := cardSweepDelete(res.Groups, on, roots)
	if del.Failed != 0 || del.Removed != 2 {
		t.Fatalf("empty clean: removed=%d failed=%d err=%s", del.Removed, del.Failed, del.FirstError)
	}
	if _, err := os.Lstat(emptyDir); !os.IsNotExist(err) {
		t.Error("empty folder still exists")
	}
	if _, err := os.Lstat(saveA); err != nil {
		t.Error("save folder was damaged")
	}

	// The report names what went and where it is.
	report := cardSweepWriteReport(roots, del, []cardSweepGroup{byID[cardSweepEmpty]})
	if report == "" {
		t.Fatal("report not written")
	}
	reportData, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(reportData), emptyDir) || !strings.Contains(string(reportData), "Removed:") {
		t.Fatalf("report content unexpected:\n%s", reportData)
	}
}
