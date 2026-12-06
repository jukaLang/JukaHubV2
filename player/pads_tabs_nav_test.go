package main

// pads_tabs_nav_test.go — the Pads page's own tab bar is a band the D-pad
// stands on: up from the first row of any page, left and right through the six
// pages, down or A back to the pads (padsDo, padsAtTop).

import "testing"

// padsNavSave keeps the Pads' cursor and the project across a test.
func padsNavSave(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	prevUI := padsUI
	t.Cleanup(func() { padsUI = prevUI })
}

// TestPadsDPadReachesEveryPageTab walks the Pads' tab bar from every page of
// the app, and comes back to the pads from each.
func TestPadsDPadReachesEveryPageTab(t *testing.T) {
	padsNavSave(t)
	config := &Config{}
	padsUI.tab, padsUI.cur, padsUI.band = padsTabPlay, 1, false
	padsUI.drum, padsUI.br.open = false, false

	padsDo(padsInUp, padsHeld{}, config)
	if !padsUI.band {
		t.Fatalf("Up from the first pad row left the Pads' tabs out of reach")
	}
	seen := map[int]bool{}
	for i := 0; i < padsTabCount; i++ {
		seen[padsUI.tab] = true
		padsDo(padsInRight, padsHeld{}, config)
	}
	if len(seen) != padsTabCount {
		t.Fatalf("walking the Pads' tab bar reached %d of %d pages", len(seen), padsTabCount)
	}
	if !padsUI.band {
		t.Fatal("Right on the Pads' tab bar stepped off it")
	}

	// The first row of every page is a way onto the bar, and Down is the way
	// back to the pads.
	for tab := 0; tab < padsTabCount; tab++ {
		padsUI.tab, padsUI.band = tab, false
		padsUI.cur, padsUI.row, padsUI.padRow = 0, 0, 0
		padsUI.songRow, padsUI.fxRow, padsUI.mixRow = 0, 0, 0
		padsUI.drum = false
		padsDo(padsInUp, padsHeld{}, config)
		if !padsUI.band {
			t.Fatalf("Up from the first row of %q did not reach the tab bar", padsTabNames[tab])
		}
		padsDo(padsInDown, padsHeld{}, config)
		if padsUI.band {
			t.Fatalf("Down did not come back from the tab bar of %q", padsTabNames[tab])
		}
		if padsUI.tab != tab {
			t.Fatalf("Down from the tab bar changed the page from %q to %q", padsTabNames[tab], padsTabNames[padsUI.tab])
		}
	}

	// A row below the first still moves the pads' cursor, not the band.
	padsUI.tab, padsUI.cur, padsUI.band = padsTabPlay, 9, false
	padsDo(padsInUp, padsHeld{}, config)
	if padsUI.band || padsUI.cur != 5 {
		t.Fatalf("Up from row 2 went to band %v, pad %d", padsUI.band, padsUI.cur)
	}

	// A bank above the first keeps Up as the way up a bank; the first bank is
	// the one that leaves for the tab bar.
	padsUI.tab, padsUI.band, padsUI.bank, padsUI.cur = padsTabPlay, false, 1, 0
	padsDo(padsInUp, padsHeld{}, config)
	if padsUI.band || padsUI.bank != 0 || padsUI.cur != 12 {
		t.Fatalf("Up on the second bank went to band %v, bank %d, pad %d", padsUI.band, padsUI.bank, padsUI.cur)
	}
	padsUI.cur = 0
	padsDo(padsInUp, padsHeld{}, config)
	if !padsUI.band {
		t.Fatal("Up from the first pad of the first bank did not reach the tab bar")
	}

	// Finger drumming keeps Up as a pad, even on the first row of the first
	// bank: the D-pad belongs to the drums there.
	padsUI.tab, padsUI.band, padsUI.bank, padsUI.cur, padsUI.drum = padsTabPlay, false, 0, 0, true
	padsDo(padsInUp, padsHeld{}, config)
	if padsUI.band {
		t.Fatal("Up while finger drumming opened the tab bar instead of playing a pad")
	}
	padsUI.drum = false
}
