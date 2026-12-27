package main

// gsw_remember_test.go — the Game switcher returns to the card last looked at
// unless a new game was played since.

import (
	"testing"
	"time"
)

func gswRememberCards() []gswCard {
	return []gswCard{
		{game: recentGame{Path: "/roms/new.sfc", Title: "New Game"}},
		{game: recentGame{Path: "/roms/old.sfc", Title: "Old Game"}},
		{game: recentGame{Path: "/roms/other.sfc", Title: "Other Game"}},
	}
}

func TestGswRestoreCursor(t *testing.T) {
	cards := gswRememberCards()
	stamp := time.Unix(1700000000, 0)

	if got := gswRestoreCursor(cards, "/roms/old.sfc", stamp, stamp); got != 1 {
		t.Fatalf("same recents: cursor = %d, want 1", got)
	}
	// A new game was played since: back to the newest card.
	newer := stamp.Add(time.Minute)
	if got := gswRestoreCursor(cards, "/roms/old.sfc", stamp, newer); got != 0 {
		t.Fatalf("new game played: cursor = %d, want 0", got)
	}
	// The remembered game is no longer in the recents.
	if got := gswRestoreCursor(cards, "/roms/gone.sfc", stamp, stamp); got != 0 {
		t.Fatalf("missing remembered game: cursor = %d, want 0", got)
	}
	if got := gswRestoreCursor(cards, "", stamp, stamp); got != 0 {
		t.Fatalf("no remembered game: cursor = %d, want 0", got)
	}
	// The newest card itself is still restored as index 0.
	if got := gswRestoreCursor(cards, "/roms/new.sfc", stamp, stamp); got != 0 {
		t.Fatalf("newest remembered game: cursor = %d, want 0", got)
	}
}
