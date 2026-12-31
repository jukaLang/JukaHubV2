package main

// hakux_speed_test.go — the Xbox speed level against hakuX's own settings
// format. The format is the port's source (profile.c, menu.c: five integers,
// frame skip only when the fifth is exactly 1), and these tests pin the parts
// JukaHub's writer depends on: which files it will and will not rewrite, what
// it emits, and that the restore gives the file back — unless the emulator or
// the player changed it since.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHakuxMenuSettingsParsesWhatTheMenuWouldAccept(t *testing.T) {
	cases := []struct {
		text  string
		count int
		ok    bool
	}{
		{"0 0 0 0 1\n", 5, true},
		{"1 1 0 2 0", 5, true},
		{"3 0 1 3\n", 4, true},   // four numbers: frame skip off (menu.c n>=4)
		{"0 0 0 0 9\n", 5, true}, // the fifth is any number; only 1 means skip
		{"4 0 0 0 1\n", 5, false},
		{"0 2 0 0 1\n", 5, false},
		{"0 0 2 0 1\n", 5, false},
		{"0 0 0 4 1\n", 5, false},
		{"0 0 0\n", 3, false},
		{"", 0, false},
		{"aspect 0 0 0 1\n", 0, false},
	}
	for _, c := range cases {
		_, count, ok := hakuxMenuSettingsParse(c.text)
		if ok != c.ok || (c.ok && count != c.count) {
			t.Errorf("parse(%q) = %d numbers, ok %v; want %d, %v", c.text, count, ok, c.count, c.ok)
		}
	}
}

func TestHakuxMenuSettingsSkipOnKeepsThePictureFields(t *testing.T) {
	// Aspect, filter, FXAA and colour are the player's picture settings and
	// stay; only the fifth number moves.
	if got := hakuxMenuSettingsSkipOn("1 1 0 2 0\n"); got != "1 1 0 2 1\n" {
		t.Errorf("skip on = %q, want 1 1 0 2 1", got)
	}
	// A file that is not there yet: hakuX's own defaults plus the skip.
	if got := hakuxMenuSettingsSkipOn(""); got != "0 0 0 0 1\n" {
		t.Errorf("a fresh install got %q, want 0 0 0 0 1", got)
	}
	// Something the menu would not accept is never rewritten ("").
	for _, text := range []string{"garbage\n", "0 0 0 0 0 0 0\n", "9 9 9 9 1\n"} {
		if got := hakuxMenuSettingsSkipOn(text); got != "" {
			t.Errorf("skip on of %q = %q, want it left alone", text, got)
		}
	}
}

// hakuxTestInstall builds a card with the package's folders and returns its
// launcher and Data/ports/hakux folder.
func hakuxTestInstall(t *testing.T) (launcher, folder string) {
	t.Helper()
	card := t.TempDir()
	folder = filepath.Join(card, "Data", "ports", "hakux")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	emuFolder := filepath.Join(card, "Emus", "XBOX")
	if err := os.MkdirAll(emuFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	launcher = filepath.Join(emuFolder, "launch.sh")
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return launcher, folder
}

func TestHakuxSpeedFolderFindsThePackage(t *testing.T) {
	launcher, folder := hakuxTestInstall(t)
	if got := hakuxSpeedFolder(launcher); got != folder {
		t.Fatalf("folder = %q, want %q", got, folder)
	}
	// A launcher that is not the Xbox one, and one whose Data folder is not
	// there: nothing is written into a folder that is not the package's.
	other := filepath.Join(filepath.Dir(filepath.Dir(launcher)), "GC", "launch.sh")
	if got := hakuxSpeedFolder(other); got != "" {
		t.Errorf("a GameCube launcher resolved to %q", got)
	}
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	if got := hakuxSpeedFolder(launcher); got != "" {
		t.Errorf("a missing Data folder resolved to %q", got)
	}
}

// withHakuxJournal points the journal at a test folder for one test.
func withHakuxJournal(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "journal.json")
	old := hakuxSpeedJournalPath
	hakuxSpeedJournalPath = func() string { return path }
	t.Cleanup(func() { hakuxSpeedJournalPath = old })
	return path
}

func TestHakuxSpeedApplyJournalsAndRestores(t *testing.T) {
	journal := withHakuxJournal(t)
	_, folder := hakuxTestInstall(t)
	path := filepath.Join(folder, hakuxSpeedSettingsFile)
	const before = "1 1 0 2 0\n"
	if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}

	set, err := hakuxSpeedApply(folder, "/roms/xbox/halo.iso", hakuxSpeedFastest)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(set) != 1 || !strings.Contains(set[0], "1 1 0 2 1") {
		t.Fatalf("apply reported %v, want menu-settings = 1 1 0 2 1", set)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "1 1 0 2 1\n" {
		t.Fatalf("menu-settings = %q, want the skip on and the picture fields kept", got)
	}
	// The value that was replaced is on the card before the change: a power cut
	// here leaves something to put back.
	if j := hakuxSpeedReadJournal(); len(j.Edits) != 1 || j.Edits[0].Before != before || j.Edits[0].Wrote != string(got) {
		t.Fatalf("journal = %+v, want the file's own text recorded", j)
	}
	if !regularFile(journal) {
		t.Fatalf("%s was not written", journal)
	}

	if done := hakuxSpeedRestore(); len(done) != 1 {
		t.Fatalf("restore put back %v, want one file", done)
	}
	if got, _ := os.ReadFile(path); string(got) != before {
		t.Fatalf("after the restore menu-settings = %q, want %q", got, before)
	}
	if regularFile(journal) {
		t.Fatalf("the journal survived its restore")
	}
	// A second restore with nothing journalled writes nothing.
	if done := hakuxSpeedRestore(); len(done) != 0 {
		t.Fatalf("a second restore touched %v", done)
	}
}

func TestHakuxSpeedApplyMakesTheFileAndRestoreRemovesIt(t *testing.T) {
	withHakuxJournal(t)
	_, folder := hakuxTestInstall(t)
	path := filepath.Join(folder, hakuxSpeedSettingsFile)

	if _, err := hakuxSpeedApply(folder, "/roms/xbox/game.iso", hakuxSpeedFastest); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "0 0 0 0 1\n" {
		t.Fatalf("a fresh install got %q, want hakuX's defaults with the skip on", got)
	}
	if done := hakuxSpeedRestore(); len(done) != 1 {
		t.Fatalf("restore = %v, want the file it made removed", done)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the file JukaHub made is still there")
	}
}

func TestHakuxSpeedRestoreKeepsAValueChangedSince(t *testing.T) {
	withHakuxJournal(t)
	_, folder := hakuxTestInstall(t)
	path := filepath.Join(folder, hakuxSpeedSettingsFile)
	if err := os.WriteFile(path, []byte("0 0 0 0 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := hakuxSpeedApply(folder, "/roms/xbox/game.iso", hakuxSpeedFastest); err != nil {
		t.Fatalf("apply: %v", err)
	}
	// hakuX wrote the file from its menu during the game (or the player did):
	// that value is theirs and the restore leaves it.
	const theirs = "0 0 0 0 0\n"
	if err := os.WriteFile(path, []byte(theirs), 0o644); err != nil {
		t.Fatal(err)
	}
	if done := hakuxSpeedRestore(); len(done) != 0 {
		t.Fatalf("restore changed %v", done)
	}
	if got, _ := os.ReadFile(path); string(got) != theirs {
		t.Fatalf("menu-settings = %q, want the value written since kept", got)
	}
}

func TestHakuxSpeedApplyNeverRewritesWhatTheMenuWouldNot(t *testing.T) {
	withHakuxJournal(t)
	_, folder := hakuxTestInstall(t)
	path := filepath.Join(folder, hakuxSpeedSettingsFile)
	// A newer port's format, or a file half-written: not something to guess at.
	const strange = "aspect=0 filter=1\n"
	if err := os.WriteFile(path, []byte(strange), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := hakuxSpeedApply(folder, "/roms/xbox/game.iso", hakuxSpeedFastest); err == nil {
		t.Fatalf("apply accepted a menu-settings the emulator would not")
	}
	if got, _ := os.ReadFile(path); string(got) != strange {
		t.Fatalf("menu-settings = %q, want it untouched", got)
	}
	// hakuX's own level writes nothing, and an already-on file is not rewritten.
	if set, err := hakuxSpeedApply(folder, "/roms/xbox/game.iso", hakuxSpeedOwn); err != nil || len(set) != 0 {
		t.Fatalf("hakuX's own = %v, %v; want nothing", set, err)
	}
	path2 := filepath.Join(folder, hakuxSpeedSettingsFile)
	if err := os.WriteFile(path2, []byte("0 0 0 0 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if set, err := hakuxSpeedApply(folder, "/roms/xbox/game.iso", hakuxSpeedFastest); err != nil || len(set) != 0 {
		t.Fatalf("an install already skipping was written again: %v, %v", set, err)
	}
}

// Automatic is a real level (the row's first choice), and it is the same trade
// GameCube's Automatic makes: the fast one.
func TestHakuxSpeedLevels(t *testing.T) {
	c := &Config{}
	if got := hakuxSpeedLevel(c); got != hakuxSpeedFastest {
		t.Fatalf("Automatic = %q, want fastest", got)
	}
	if got := hakuxSpeedLabel(hakuxSpeedAutoLevel()); got != "Fastest" {
		t.Fatalf("Automatic's label = %q", got)
	}
	if len(hakuxSpeedModes) == 0 || hakuxSpeedModes[0] != hakuxSpeedAuto {
		t.Fatalf("modes = %v, want Automatic first", hakuxSpeedModes)
	}
}
