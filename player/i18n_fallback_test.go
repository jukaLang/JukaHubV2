package main

import "testing"

// TestUICatalogueMissingKeyFallsBack: a catalogue that does not know a string
// draws the English one, never an empty label and never a broken pattern. The
// UI is written in English, so the key is the fallback value.
func TestUICatalogueMissingKeyFallsBack(t *testing.T) {
	cat, err := uiParseCatalog("es", []byte(`{
		"language": "es", "name": "Español",
		"strings": {
			"Settings": "Ajustes",
			"%d games": "%d juegos",
			"Deleted %d files": "Se borraron %d archivos",
			"Empty": "",
			"Bad placeholders": "%s and %s"
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ english, want string }{
		{"Settings", "Ajustes"},
		{"12 games", "12 juegos"},
		{"Deleted 3 files", "Se borraron 3 archivos"}, // the pattern
		{"Settings: On", "Ajustes: On"},               // a known label, a value that is no key
		{"Empty", "Empty"},                            // an empty value is dropped at parse time
		{"Bad placeholders", "Bad placeholders"},      // it does not match its key
		{"Not in the catalogue", "Not in the catalogue"},
		{"", ""},
	} {
		if got := cat.translatePlain(tc.english); got != tc.want {
			t.Fatalf("%q = %q, want %q", tc.english, got, tc.want)
		}
	}
	// The English fast path is no catalogue: the string itself.
	prev := uiActive.Load()
	uiActive.Store(nil)
	defer uiActive.Store(prev)
	if got := uiT("Settings"); got != "Settings" {
		t.Fatalf("uiT with no catalogue = %q", got)
	}
}
