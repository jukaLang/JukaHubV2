package main

// settings_all_rows_test.go — Settings shows every row of a section, and the
// rail's plan loses none.
//
// Each section used to open on a handful of "essential" rows with a synthetic
// "More settings (N)" row under them, and About ended with a "Show all
// settings" switch. The owner asked for all of a section's settings on show,
// so the fold and the switch are gone: no section may carry such a row. What
// arranges the pages now is the plan (setplan.go): it orders the rail, puts
// rows under headings, moves some to the page they belong on and leaves out
// the listed second copies — and nothing else.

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

func TestSettingsPlanKeepsEveryRowButTheRetiredOnes(t *testing.T) {
	built := setBuildSections()
	total, retired := 0, 0
	for _, sec := range built {
		for _, row := range sec.Rows {
			total++
			if setRetiredRows[sec.ID+"/"+row.ID] {
				retired++
			}
		}
	}
	arranged := setArrangeSections(built)
	after := 0
	for _, sec := range arranged {
		after += len(sec.Rows)
		// The small sections' rows live on a neighbour's page now.
		switch sec.ID {
		case "datetime", "keyboard", raachSettingsSection, uiModeSectionID:
			t.Fatalf("section %q is still a page of its own", sec.ID)
		}
	}
	if after != total-retired {
		t.Fatalf("the plan shows %d rows; %d were built and %d retired", after, total, retired)
	}

	// Arranging what is already arranged changes nothing: the same pages, the
	// same rows in the same order under the same headings.
	again := setArrangeSections(arranged)
	if len(again) != len(arranged) {
		t.Fatalf("a second pass made %d pages of %d", len(again), len(arranged))
	}
	for i := range arranged {
		if again[i].ID != arranged[i].ID || len(again[i].Rows) != len(arranged[i].Rows) {
			t.Fatalf("a second pass changed page %q: %d rows became %d on %q",
				arranged[i].ID, len(arranged[i].Rows), len(again[i].Rows), again[i].ID)
		}
		for j := range arranged[i].Rows {
			was, is := arranged[i].Rows[j], again[i].Rows[j]
			if was.ID != is.ID || was.Group != is.Group {
				t.Fatalf("a second pass moved %q/%q (%q) to %q (%q)", arranged[i].ID, was.ID, was.Group, is.ID, is.Group)
			}
		}
	}
}
