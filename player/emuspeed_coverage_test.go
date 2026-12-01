package main

// emuspeed_coverage_test.go — "did we actually cover all emulators?" answered
// by a test over the app's own core catalogue (emusystems.go, emuCoreSystems),
// not over a list written from memory.
//
// Every core in that catalogue must be in exactly one of two states: a speed
// table in emuspeed.go, or a written reason in emuSpeedExamined
// (emuspeed_coverage.go). A core added to emuCoreSystems without a decision
// fails this test, which is the point: the catalogue cannot grow silently.

import (
	"sort"
	"strings"
	"testing"
)

// TestEveryCatalogueCoreIsMappedToATableOrAReason is the coverage invariant.
func TestEveryCatalogueCoreIsMappedToATableOrAReason(t *testing.T) {
	catalogue := emuSpeedCatalogue()
	tabled, explained := 0, 0
	for _, core := range catalogue {
		if emuSpeedHasTable(core) {
			tabled++
			continue
		}
		explained++
	}
	t.Logf("the shipped catalogue (emuCoreSystems) expands to %d core stems: %d with speed tables, %d with a no-change reason",
		len(catalogue), tabled, explained)
	var both, neither, weak []string
	for _, core := range catalogue {
		table := emuSpeedHasTable(core)
		reason, examined := emuSpeedExamined[core]
		switch {
		case table && examined:
			both = append(both, core)
		case !table && !examined:
			neither = append(neither, core)
		case examined && !emuSpeedReasonSaysWhatWasChecked(reason):
			weak = append(weak, core)
		}
	}
	if len(both) > 0 {
		t.Errorf("these cores have both a table and a no-change reason: %v", both)
	}
	if len(neither) > 0 {
		t.Errorf("these supported cores are unexamined (no table, no reason): %v", neither)
	}
	if len(weak) > 0 {
		t.Errorf("these reasons do not say what was checked: %v", weak)
	}
	if len(catalogue) < 70 {
		t.Errorf("the catalogue expanded to only %d stems; emuCoreSystems should name far more", len(catalogue))
	}
}

// TestEveryCatalogueRowReachesTheCatalogue: a row whose prefix neither is a
// stem nor has an alias is a core the coverage map would silently skip.
func TestEveryCatalogueRowReachesTheCatalogue(t *testing.T) {
	for _, row := range emuCoreSystems {
		if !emuSpeedCatalogueHas(row.prefix) {
			t.Errorf("emuCoreSystems row %q reaches no catalogue stem (add it or an emuSpeedCoreAliases entry)", row.prefix)
		}
	}
}

// TestExaminedReasonsAreSpecific: the map is documentation, so every entry must
// carry a real reason and no entry may name a core the catalogue does not have
// (a stale reason for a core that moved or was renamed).
func TestExaminedReasonsAreSpecific(t *testing.T) {
	known := map[string]bool{}
	for _, core := range emuSpeedCatalogue() {
		known[core] = true
	}
	var stale []string
	for core, reason := range emuSpeedExamined {
		if !known[core] {
			stale = append(stale, core)
		}
		if strings.TrimSpace(reason) == "" || strings.Contains(strings.ToUpper(reason), "TODO") {
			t.Errorf("%s: empty or placeholder reason %q", core, reason)
		}
	}
	sort.Strings(stale)
	if len(stale) > 0 {
		t.Errorf("reasons for cores the catalogue does not name: %v", stale)
	}
}

// TestCoverageNamesTheArcadeTrades: the MAME 2003-family frameskip keys are the
// arcade trades, and every frozen-romset MAME build the catalogue names is
// either tabled or explained.
func TestCoverageNamesTheArcadeTrades(t *testing.T) {
	for _, core := range []string{"mame2000", "mame2003", "mame2003_plus", "mame2010", "mame2015", "mame2016", "mame2003_midway", "mame"} {
		if !emuSpeedHasTable(core) && emuSpeedExamined[core] == "" {
			t.Errorf("%s is neither tabled nor explained", core)
		}
	}
}
