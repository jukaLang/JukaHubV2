package main

// playtime_system_test.go — a console's total play time in the library header.

import (
	"strings"
	"testing"
)

func TestPlaytimeSystemSeconds(t *testing.T) {
	system := librarySystem{
		Name: "SNES",
		Games: []libraryGame{
			{System: "SNES", Title: "Chrono Trigger"},
			{System: "SNES", Title: "Super Metroid"},
			{System: "SNES", Title: "Never Played"},
		},
	}
	games := map[string]int64{
		playtimeGameKey("SNES", "Chrono Trigger"): 3600,
		playtimeGameKey("SNES", "Super Metroid"):  1800,
		playtimeGameKey("NES", "Super Metroid"):   9999,
	}
	if got := playtimeSystemSecondsWith(games, nil, nil, system); got != 5400 {
		t.Fatalf("console total = %d, want 5400", got)
	}
	// A console with no games has no total.
	if got := playtimeSystemSecondsWith(games, nil, nil, librarySystem{Name: "NES"}); got != 0 {
		t.Fatalf("empty console total = %d, want 0", got)
	}
	// A legacy bare-title entry counts once for the one console that owns it.
	legacy := map[string]int64{"Chrono Trigger": 900}
	recents := []recentGame{{System: "SNES", Title: "Chrono Trigger"}}
	if got := playtimeSystemSecondsWith(legacy, recents, nil, system); got != 900 {
		t.Fatalf("legacy console total = %d, want 900", got)
	}
}

func TestLibrarySystemStatusShowsPlayedTotal(t *testing.T) {
	prevData, prevLoaded, prevRev := playtime.data, playtime.loaded, playtime.rev
	t.Cleanup(func() {
		playtime.data, playtime.loaded, playtime.rev = prevData, prevLoaded, prevRev
		playtimeSystemTotalCache = struct {
			rev                 uint64
			system, first, last string
			n                   int
			total               int64
			valid               bool
		}{}
	})
	playtime.loaded = true
	playtime.rev++
	playtime.data = newPlaytimeData()
	playtime.data.Games[playtimeGameKey("SNES", "Chrono Trigger")] = 3600
	playtime.data.Games[playtimeGameKey("SNES", "Super Metroid")] = 1800

	system := librarySystem{
		Name: "SNES",
		Games: []libraryGame{
			{System: "SNES", Title: "Chrono Trigger"},
			{System: "SNES", Title: "Super Metroid"},
		},
	}
	status := gameLibrarySystemStatus(system)
	if !strings.Contains(status, "Played 1h 30m") {
		t.Fatalf("status = %q, want Played 1h 30m", status)
	}
	// A console with no recorded time says nothing about play time.
	empty := librarySystem{Name: "NES", Games: []libraryGame{{System: "NES", Title: "Metroid"}}}
	if got := gameLibrarySystemStatus(empty); strings.Contains(got, "Played") {
		t.Fatalf("unplayed console status = %q, should not mention play time", got)
	}
}
