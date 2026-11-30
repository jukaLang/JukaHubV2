package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCatalogues(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAnalyzeAndStarter(t *testing.T) {
	dir := t.TempDir()
	writeCatalogues(t, dir, map[string]string{
		"en.json":      `{"language":"en","strings":{"Play":"Play","Stop":"Stop","Open":"Open"}}`,
		"ja.json":      `{"language":"ja","strings":{"Play":"再生"}}`,
		"fr.json":      `{"language":"fr","strings":{"Play":"Jouer","Open":"Ouvrir"}}`,
		"en.tour.json": `{"language":"en","strings":{"Tour only":"Tour only","Play":"Spielen"}}`,
	})
	r, err := readCatalogues(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.problems) != 0 {
		t.Fatalf("problems: %v", r.problems)
	}
	if got := strings.Join(r.missing("ja"), ","); got != "Open,Stop,Tour only" {
		t.Fatalf("Japanese missing = %v", got)
	}
	if got := strings.Join(r.missing("fr"), ","); got != "Stop,Tour only" {
		t.Fatalf("French missing = %v", got)
	}
	if len(r.missing("en")) != 0 {
		t.Fatalf("the union's own language missed nothing: %v", r.missing("en"))
	}
	// The main file's exact keys win over a part's, as in the loader.
	if got := r.strings["en"]["Play"]; got != "Play" {
		t.Fatalf("a part overrode the main file: Play = %q", got)
	}
	starterBytes := starter("ja", r.missing("ja"))
	var doc catalogue
	if err := json.Unmarshal(starterBytes, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Language != "ja" || len(doc.Strings) != 3 || doc.Strings["Open"] != "" {
		t.Fatalf("starter = %+v", doc)
	}
}

// TestPartWithoutItsMainIsRefused: the player merges a part into its main
// file, and a part whose main file is missing is never loaded — CI must not
// pass on it, or deleting de.json would hide every German string.
func TestPartWithoutItsMainIsRefused(t *testing.T) {
	dir := t.TempDir()
	writeCatalogues(t, dir, map[string]string{
		"en.json":      `{"language":"en","strings":{"Play":"Play"}}`,
		"de.tour.json": `{"language":"de","strings":{"Play":"Spielen"}}`,
	})
	r, err := readCatalogues(dir)
	if err != nil {
		t.Fatal(err)
	}
	if joined := strings.Join(r.problems, "\n"); !strings.Contains(joined, "de.tour.json: no de.json") {
		t.Fatalf("problems = %v", r.problems)
	}
	if _, ok := r.strings["de"]; ok {
		t.Fatalf("an orphan part was counted as a language: %v", r.strings["de"])
	}
}

// TestPartPatternDefersToMain: a part's pattern that repeats one of the main
// file's is not an ambiguity. The player appends the part's patterns and
// re-sorts stably by literal length; an identical pattern has the same length,
// so the main file's stays first and wins, exactly like an exact key. CI must
// not fail on it.
func TestPartPatternDefersToMain(t *testing.T) {
	dir := t.TempDir()
	writeCatalogues(t, dir, map[string]string{
		"en.json":      `{"language":"en","strings":{"%d games":"%d games"}}`,
		"en.tour.json": `{"language":"en","strings":{"%d games":"%d Spielen"}}`,
	})
	r, err := readCatalogues(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.problems) != 0 {
		t.Fatalf("a part repeating the main pattern was called a defect: %v", r.problems)
	}
	if got := r.strings["en"]["%d games"]; got != "%d games" {
		t.Fatalf("the part's pattern won: %q", got)
	}
}

// TestReadCataloguesFindsDefects: each defect the player silently drops an
// entry for, or that loses a translation, is named and the entry is not
// counted as translated.
func TestReadCataloguesFindsDefects(t *testing.T) {
	dir := t.TempDir()
	writeCatalogues(t, dir, map[string]string{
		"de.json": `{"language":"de","strings":{
			"Settings":"Einstellungen",
			"%d games":"%s Spiele",
			"%d files":"%d Dateien",
			"%d files":"%d Dateien (dup)",
			"Empty":"",
			"": "Nameless"
		}}`,
		"ru.json": `{"language":"pt-BR","strings":{"Settings":"Настройки"}}`,
	})
	r, err := readCatalogues(dir)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(r.problems, "\n")
	for _, want := range []string{
		`de.json: "%d games" -> "%s Spiele" names different placeholders`,
		`de.json: duplicate key "%d files"`,
		`de.json: "Empty" has an empty value`,
		`de.json: "" has an empty value`,
		`ru.json: "language" is "pt-BR", want "ru"`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("problems do not name %q:\n%s", want, joined)
		}
	}
	if _, ok := r.strings["de"]["%d games"]; ok {
		t.Error("an entry with mismatched placeholders was counted as translated")
	}
	if got := r.strings["de"]["Settings"]; got != "Einstellungen" {
		t.Errorf("the valid entry was dropped: %q", got)
	}
	if !r.corpus["Settings"] {
		t.Error("a valid key did not reach the corpus")
	}
}

// TestLeftInEnglish: a value copied from its key is a gap, unless it is a
// product name or an acronym, which no translator changes.
func TestLeftInEnglish(t *testing.T) {
	yes := []string{"Settings", "Add games", "Wi-Fi Networks"}
	for _, key := range yes {
		if !leftInEnglish(key, key) {
			t.Errorf("%q should read as left in English", key)
		}
	}
	for _, key := range []string{"USB", "Wi-Fi", "N64", "CHIP-8", "OK"} {
		if leftInEnglish(key, key) {
			t.Errorf("%q is the same in every language", key)
		}
	}
	if leftInEnglish("Settings", "Einstellungen") {
		t.Error("a translation was called English")
	}
}
