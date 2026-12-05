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

// A plugin error reads translated to its last sentence: the title, the plugin's
// own layer and the reason are each a catalogue entry, so a Russian screen says
// what failed instead of an English paragraph inside it (2026-12-04: a Save
// guard backup error drew in English over a Russian interface).
func TestUIComposedPluginErrorTranslates(t *testing.T) {
	cat, err := uiParseCatalog("ru", []byte(`{
		"language": "ru", "name": "Русский",
		"strings": {
			"Save guard": "Страж сохранений",
			"Plugin error: %s": "Ошибка плагина: %s",
			"backup failed: %s": "не удалось создать резервную копию: %s",
			"save folders exceed the %s snapshot limit": "папки сохранений превышают лимит снимка (%s)"
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	// The shipped Russian catalogue carries the same entries, so the real
	// notification reads translated and not only this test's copy.
	if ru, err := uiLoadCatalog("ru"); err != nil {
		t.Fatalf("the shipped Russian catalogue: %v", err)
	} else if got, want := ru.translatePlain("Save guard: Plugin error: backup failed: save folders exceed the 1.0 GB snapshot limit"), "Страж сохранений: Ошибка плагина: не удалось создать резервную копию: папки сохранений превышают лимит снимка (1.0 GB)"; got != want {
		t.Fatalf("the shipped catalogue drew %q, want %q", got, want)
	}
	for _, tc := range []struct{ english, want string }{
		{
			"save folders exceed the 1.0 GB snapshot limit",
			"папки сохранений превышают лимит снимка (1.0 GB)",
		},
		{
			"Plugin error: backup failed: save folders exceed the 1.0 GB snapshot limit",
			"Ошибка плагина: не удалось создать резервную копию: папки сохранений превышают лимит снимка (1.0 GB)",
		},
		{
			"Save guard: Plugin error: backup failed: save folders exceed the 1.0 GB snapshot limit",
			"Страж сохранений: Ошибка плагина: не удалось создать резервную копию: папки сохранений превышают лимит снимка (1.0 GB)",
		},
		// A name or a number in a message is not translated.
		{"Plugin error: the port is no longer installed: Futurama.sh", "Ошибка плагина: the port is no longer installed: Futurama.sh"},
	} {
		if got := cat.translatePlain(tc.english); got != tc.want {
			t.Fatalf("%q = %q, want %q", tc.english, got, tc.want)
		}
	}
}
