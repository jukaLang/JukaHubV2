package main

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// TestConsoleSupportRecordIsValid checks the built-in record, that the public
// console-support.json matches it, and that every heavy console has both chips.
func TestConsoleSupportRecordIsValid(t *testing.T) {
	raw := consoleSupportJSON
	data, err := consoleSupportParse(raw)
	if err != nil {
		t.Fatalf("built-in console support record: %v", err)
	}
	if len(data.Entries) != 10 {
		t.Fatalf("console support entries = %d, want 10 (5 consoles x 2 chips)", len(data.Entries))
	}
	if data.Updated == "" {
		t.Fatal("console support record has no updated date")
	}
	for _, system := range []string{"GameCube", "Wii", "Nintendo 3DS", "PlayStation 2", "Xbox"} {
		for _, chip := range []string{"A133P", "A523"} {
			e, ok := consoleSupportEntryFor(system, chip)
			if !ok {
				t.Errorf("no record entry for %s on %s", system, chip)
				continue
			}
			if e.Runs == "" || e.Evidence == "" || e.Limits == "" {
				t.Errorf("%s entry %q is missing runs, evidence or limits: %+v", system, e.ID, e)
			}
		}
	}

	public, err := os.ReadFile("../console-support.json")
	if err != nil {
		t.Fatalf("public console-support.json: %v", err)
	}
	pub, err := consoleSupportParse(public)
	if err != nil {
		t.Fatalf("public console-support.json does not parse: %v", err)
	}
	if !reflect.DeepEqual(pub, data) {
		t.Fatal("public console-support.json differs from player/console_support.json")
	}
}

// TestConsoleSupportTiersMatchCompat keeps the open record and the
// compatibility panel's tiers in step.
func TestConsoleSupportTiersMatchCompat(t *testing.T) {
	for _, soc := range []string{socA133P, socA523} {
		chip := consoleSupportChipName(soc)
		for system := range compatHeavyConsoles {
			entry, ok := consoleSupportEntryFor(system, chip)
			if !ok {
				t.Fatalf("no record for %s on %s", system, chip)
			}
			got, ok := consoleSupportTierValue(entry.Tier)
			if !ok {
				t.Fatalf("%s/%s tier %q is not a known tier", system, chip, entry.Tier)
			}
			want := systemCompatTierOn(system, soc)
			if got != want {
				t.Errorf("%s on %s: record tier %q (%v), compat tier %v", system, chip, entry.Tier, got, want)
			}
			if entry.Tier != consoleSupportTierName(want) {
				t.Errorf("%s on %s: record tier %q, want %q", system, chip, entry.Tier, consoleSupportTierName(want))
			}
		}
	}
	if got := consoleSupportChipName(""); got != "A133P" {
		t.Errorf("PC/baseline chip = %q, want A133P", got)
	}
}

// TestConsoleSupportSheetStatesTheLimits checks the sheet text names the
// limits, all four consoles and the update date.
func TestConsoleSupportSheetStatesTheLimits(t *testing.T) {
	text := consoleSupportText()
	for _, want := range []string{
		"updated " + consoleSupportRecord().Updated,
		"GameCube", "Wii", "Nintendo 3DS", "PlayStation 2", "Xbox",
		"Still untested:", "hardware expectations", "console-support.json",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("console support sheet text is missing %q", want)
		}
	}
	// The old claim of a measured handheld benchmark must not creep in as a
	// promise: the sheet says most games have no measured handheld frame count.
	if !strings.Contains(text, "no measured handheld frame count") {
		t.Error("console support sheet does not say that most games are unmeasured")
	}
}

// TestConsoleSupportGameRowOnlyHeavy checks the game page row is offered for
// the five heavy consoles only and names the record.
func TestConsoleSupportGameRowOnlyHeavy(t *testing.T) {
	for _, system := range []string{"GameCube", "Wii", "Nintendo 3DS", "PlayStation 2", "Xbox"} {
		label, detail, ok := consoleSupportGameRow(libraryGame{System: system})
		if !ok || label != "How well it runs" {
			t.Errorf("%s row = %q, %v; want How well it runs", system, label, ok)
			continue
		}
		if !strings.Contains(detail, "Open record") {
			t.Errorf("%s row detail = %q, want Open record", system, detail)
		}
	}
	for _, system := range []string{"NES", "PlayStation", "Nintendo 64", ""} {
		if _, _, ok := consoleSupportGameRow(libraryGame{System: system}); ok {
			t.Errorf("%s got a How well it runs row; only the four heavy consoles should", system)
		}
	}
}
