package main

import (
	"testing"
)

func TestRaMasteryBuildItemsSortingAndExclusion(t *testing.T) {
	// Set up RA progress cache.
	raState.mu.Lock()
	raState.loaded = true
	raState.cache = raCache{
		Progress: []raGameProgress{
			{Title: "Zeta", MaxPossible: 10, NumAwarded: 9},   // 1 left
			{Title: "Alpha", MaxPossible: 5, NumAwarded: 5},   // 0 left -> excluded
			{Title: "Beta", MaxPossible: 4, NumAwarded: 1},    // 3 left
			{Title: "NoMatch", MaxPossible: 2, NumAwarded: 0}, // no local game -> excluded
			{Title: "Gamma", MaxPossible: 0, NumAwarded: 0},   // no RA data -> excluded
		},
	}
	raState.mu.Unlock()

	// Set up library with matching games.
	gameLib.lib = gameLibraryReport{
		Systems: []librarySystem{
			{Games: []libraryGame{
				{Title: "Zeta"},
				{Title: "Alpha"},
				{Title: "Beta"},
			}},
		},
	}

	items := raMasteryBuildItems()
	if len(items) != 2 {
		t.Fatalf("want 2 items, got %d", len(items))
	}
	if items[0].game.Title != "Zeta" || items[0].remaining != 1 {
		t.Fatalf("first item wrong: %+v", items[0])
	}
	if items[1].game.Title != "Beta" || items[1].remaining != 3 {
		t.Fatalf("second item wrong: %+v", items[1])
	}
}
