package main

import "testing"

// TestHomeSearchRecentRows checks the recent-search contract: a query that led
// somewhere goes to the top of the list, repeats are folded without regard to
// case, the list is capped, and an empty sheet offers the saved queries as
// one-press rows (Keep + Fill) even in a fresh session.
func TestHomeSearchRecentRows(t *testing.T) {
	oldApp, oldOpen := appConfig, globalSearchOpen
	oldHistory := homeSearch.history
	oldQuery, oldResults, oldCursor := gsQuery, gsResults, gsCursor
	t.Cleanup(func() {
		appConfig, globalSearchOpen = oldApp, oldOpen
		homeSearch.history = oldHistory
		gsQuery, gsResults, gsCursor = oldQuery, oldResults, oldCursor
	})
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{}
	appConfig = cfg
	homeSearch.history = nil
	globalSearchOpen = false

	for _, q := range []string{"zelda", "mario", "ZELDA", "  ", "doom", "metroid", "kirby", "sonic"} {
		homeSearchRemember(cfg, q)
	}
	want := []string{"sonic", "kirby", "metroid", "doom", "ZELDA"}
	if len(homeSearch.history) != len(want) {
		t.Fatalf("history = %q, want %q", homeSearch.history, want)
	}
	for i := range want {
		if homeSearch.history[i] != want[i] {
			t.Fatalf("history[%d] = %q, want %q (all: %q)", i, homeSearch.history[i], want[i], homeSearch.history)
		}
	}

	// Saved in the user config as a JSON-safe list.
	if _, ok := cfg.Variables.Custom[homeSearchRecentKey].([]interface{}); !ok {
		t.Fatalf("saved history type = %T, want []interface{}", cfg.Variables.Custom[homeSearchRecentKey])
	}

	// A fresh session loads the saved list and lists it on the empty sheet.
	homeSearch.history = nil
	homeSearchLoadRecent(cfg)
	rows := homeSearchStartPage(homeSearchSources{history: homeSearch.history})
	if len(rows) < len(want) {
		t.Fatalf("start page has %d rows, want at least %d recent rows", len(rows), len(want))
	}
	for i, q := range want {
		r := rows[i]
		if r.Category != homeSearchGroupRecent || r.Title != q || !r.Keep || r.Fill != q {
			t.Fatalf("row %d = %+v, want a one-press recent row for %q", i, r, q)
		}
	}
}

// TestHomeSearchOpenOffersSavedRecents runs the real open path on a config with
// saved queries and checks the empty sheet lists them.
func TestHomeSearchOpenOffersSavedRecents(t *testing.T) {
	oldApp, oldOpen := appConfig, globalSearchOpen
	oldHistory := homeSearch.history
	oldQuery, oldResults, oldCursor := gsQuery, gsResults, gsCursor
	t.Cleanup(func() {
		appConfig, globalSearchOpen = oldApp, oldOpen
		homeSearch.history = oldHistory
		gsQuery, gsResults, gsCursor = oldQuery, oldResults, oldCursor
		homeSearchClose()
	})
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{
		homeSearchRecentKey: []interface{}{"pikmin", "mario"},
	}
	appConfig = cfg
	homeSearch.history = nil
	homeSearchBegin(cfg)
	defer homeSearchClose()

	found := 0
	for _, r := range gsResults {
		if r.Category != homeSearchGroupRecent {
			continue
		}
		if found < 2 && ((found == 0 && r.Title != "pikmin") || (found == 1 && r.Title != "mario")) {
			t.Fatalf("recent row %d = %q, want the saved order", found, r.Title)
		}
		if !r.Keep || r.Fill != r.Title {
			t.Fatalf("recent row %+v is not a one-press refill", r)
		}
		found++
	}
	if found != 2 {
		t.Fatalf("empty sheet listed %d recent searches, want 2", found)
	}
}
