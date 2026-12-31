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
	var empty string
	if err := json.Unmarshal(doc.Strings["Open"], &empty); err != nil || empty != "" {
		t.Fatalf("starter = %+v", doc)
	}
	if doc.Language != "ja" || len(doc.Strings) != 3 {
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
		`de.json: "" has an empty key`,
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

// TestPluralCatalogueValues: a counted key may carry CLDR plural forms as an
// object. The report counts the key once, shows a usable form, and names every
// form the player would drop (unknown category, empty, wrong placeholders),
// plus an object on a key with no count that could choose a form.
func TestPluralCatalogueValues(t *testing.T) {
	dir := t.TempDir()
	writeCatalogues(t, dir, map[string]string{
		"fr.json": `{"language":"fr","strings":{
			"%d headphones":{"one":"%d casque","many":"%d casques","other":"%d casques"}
		}}`,
		"ru.json": `{"language":"ru","strings":{
			"%d headphones":{"one":"%d наушник","few":"%d наушника","many":"%d наушников"}
		}}`,
		"de.json": `{"language":"de","strings":{
			"%d headphones":{"one":"%d Kopfhörer","few":"","zero":"%d Kopfhörer","other":"%s Kopfhörer"}
		}}`,
		"es.json": `{"language":"es","strings":{
			"Settings":{"one":"Ajustes"}
		}}`,
		"it.json": `{"language":"it","strings":{"Broken":3}}`,
	})
	r, err := readCatalogues(dir)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(r.problems, "\n")
	for _, want := range []string{
		`de.json: "%d headphones" names unknown plural category "zero"`,
		`de.json: "%d headphones" has an empty "few" form`,
		`de.json: "%d headphones" has a "other" form with different placeholders`,
		`es.json: "Settings" names plural forms but has no single %d count`,
		`it.json: "Broken" is neither a string nor a plural object`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("problems do not name %q:\n%s", want, joined)
		}
	}
	if got := r.strings["fr"]["%d headphones"]; got != "%d casques" {
		t.Errorf("the reported French form = %q", got)
	}
	if got := r.strings["de"]["%d headphones"]; got != "%d Kopfhörer" {
		t.Errorf("the German key was not counted once with its usable form: %q", got)
	}
	if _, ok := r.strings["es"]["Settings"]; ok {
		t.Error("a plural object with no count was counted as translated")
	}
	if !r.corpus["%d headphones"] {
		t.Error("the plural key did not reach the corpus")
	}
}

// TestPluralKeyMustBeOneThePlayerCanMatch: the checker shares the player's key
// parser, so it cannot certify a plural key the player's matcher rejects:
// adjacent placeholders, a literal shorter than three characters, or indexed
// key placeholders (the key parser does not read them).
func TestPluralKeyMustBeOneThePlayerCanMatch(t *testing.T) {
	dir := t.TempDir()
	writeCatalogues(t, dir, map[string]string{
		"fr.json": `{"language":"fr","strings":{
			"abc %d%s":{"one":"abc %d%s","other":"abc %d%s"},
			"ab %d":{"one":"ab %d","other":"ab %d"},
			"%[1]d items":{"one":"%[1]d article","other":"%[1]d articles"},
			"%[1]d rows":"%[1]d lignes",
			"%d plus %[1]d items":{"one":"%d article","other":"%d articles"},
			"%d of %[2]s":"%d de %[2]s",
			"%d of %[3]s":{"one":"%d de %s","other":"%d de %s"},
			"%d of %s items":"%[2]s parmi %[1]d",
			"Settings2":"Réglages",
			"%d items":{"one":"%d article","other":"%d articles"}
		}}`,
	})
	r, err := readCatalogues(dir)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(r.problems, "\n")
	for _, key := range []string{"abc %d%s", "ab %d", "%[1]d items", "%d of %[2]s", "%d of %[3]s"} {
		if _, ok := r.strings["fr"][key]; ok {
			t.Errorf("%q was counted as translated though the player cannot match it", key)
		}
		if !strings.Contains(joined, key) {
			t.Errorf("no problem names %q:\n%s", key, joined)
		}
	}
	// An exact key's value that names a placeholder is dead, not malformed:
	// the player drops it, and the checker leaves it out of the count.
	if _, ok := r.strings["fr"]["%[1]d rows"]; ok {
		t.Error("a dead exact-key value was counted as translated")
	}
	if !r.dead["fr"]["%[1]d rows"] {
		t.Error("a dead exact-key value was not reported as ignored")
	}
	// A real %d beside an indexed placeholder the key parser treats as text
	// is one count to the player, so the checker must accept it too.
	if _, ok := r.strings["fr"]["%d plus %[1]d items"]; !ok {
		t.Error("a key with one real count and one literal indexed placeholder was rejected")
	}
	for _, key := range []string{"%d items", "%d of %s items", "Settings2"} {
		if _, ok := r.strings["fr"][key]; !ok {
			t.Errorf("the usable key %q was not counted", key)
		}
	}
}
