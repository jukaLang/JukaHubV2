package main

// settings_all_rows_test.go — Settings shows every row of a section.
//
// Each section used to open on a handful of "essential" rows with a synthetic
// "More settings (N)" row under them, and About ended with a "Show all
// settings" switch. The owner asked for all of a section's settings on show,
// so the fold and the switch are gone: no section may carry such a row, and
// the rail's only arrangement left is moving Date & time and Keyboard into
// their neighbours, which keeps every row.

import (
	"strings"
	"testing"
)

func TestSettingsSectionsCarryNoMoreOrShowAllRows(t *testing.T) {
	for _, sec := range setSections() {
		for _, row := range sec.Rows {
			if strings.HasPrefix(row.Label, "More settings") || row.Label == "Fewer settings" ||
				row.Label == "Show all settings" {
				t.Fatalf("section %q still carries the fold row %q", sec.ID, row.Label)
			}
		}
	}
}

func TestSettingsArrangementKeepsEveryRow(t *testing.T) {
	before := 0
	for _, sec := range setSections() {
		before += len(sec.Rows)
	}
	arranged := setArrangeSections(setSections())
	after := 0
	for _, sec := range arranged {
		after += len(sec.Rows)
	}
	if after != before {
		t.Fatalf("the rail's arrangement changed the row count: %d rows became %d", before, after)
	}
	// The two small sections are still folded into their neighbours, so the
	// rail is short without losing a row.
	for _, sec := range arranged {
		if sec.ID == "datetime" || sec.ID == "keyboard" {
			t.Fatalf("section %q is still a page of its own", sec.ID)
		}
	}
}
