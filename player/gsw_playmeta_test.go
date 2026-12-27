package main

// gsw_playmeta_test.go — the Game switcher's play time and last-played words
// (gsw_playmeta.go) and how the cards read the playtime ledger.

import (
	"testing"
	"time"
)

func TestGswCardMeta(t *testing.T) {
	now := time.Date(2026, 12, 27, 15, 0, 0, 0, time.Local)
	cases := []struct {
		name     string
		secs     int64
		playedAt time.Time
		wantPlay string
		wantLast string
	}{
		{"no time", 0, now.Add(-10 * time.Minute), "No play time yet", "Last played 10 min ago"},
		{"seconds", 45, now.Add(-2 * time.Minute), "Played 45s", "Last played 2 min ago"},
		{"minutes", 125, now.Add(-59 * time.Minute), "Played 2m", "Last played 59 min ago"},
		{"hours and minutes", 3665, time.Time{}, "Played 1h 01m", ""},
		{"whole hours", 7200, now.Add(-30 * time.Minute), "Played 2h", "Last played 30 min ago"},
	}
	for _, c := range cases {
		played, last := gswCardMeta(c.secs, c.playedAt, now)
		if played != c.wantPlay || last != c.wantLast {
			t.Errorf("%s: gswCardMeta = (%q, %q), want (%q, %q)", c.name, played, last, c.wantPlay, c.wantLast)
		}
	}
}

func TestGswPlayedToday(t *testing.T) {
	now := time.Date(2026, 12, 27, 15, 0, 0, 0, time.Local)
	if !gswPlayedToday(now.Add(-6*time.Hour), now) {
		t.Fatal("earlier today must count as today")
	}
	if !gswPlayedToday(now.Add(-2*time.Minute), now) {
		t.Fatal("two minutes ago must count as today")
	}
	if gswPlayedToday(now.Add(-24*time.Hour), now) {
		t.Fatal("yesterday must not count as today")
	}
	if gswPlayedToday(time.Time{}, now) {
		t.Fatal("zero time must not count as today")
	}
	// Just after midnight, a game played just before midnight is yesterday.
	midnight := time.Date(2026, 12, 27, 0, 5, 0, 0, time.Local)
	if gswPlayedToday(midnight.Add(-15*time.Minute), midnight) {
		t.Fatal("previous local day must not count as today")
	}
}

func TestGswInfoLine(t *testing.T) {
	now := time.Date(2026, 12, 27, 15, 0, 0, 0, time.Local)
	playedAt := now.Add(-30 * time.Minute)
	auto := now.Add(-5 * time.Minute)

	got := gswInfoLine("SNES", 7200, playedAt, auto, now)
	want := "SNES · Played 2h · Last played 30 min ago · Auto-saved 5 min ago"
	if got != want {
		t.Fatalf("full line = %q, want %q", got, want)
	}

	if got := gswInfoLine("GBA", 0, playedAt, time.Time{}, now); got != "GBA · No play time yet · Last played 30 min ago" {
		t.Fatalf("no time line = %q", got)
	}
	if got := gswInfoLine("", 0, time.Time{}, time.Time{}, now); got != "No play time yet" {
		t.Fatalf("empty line = %q, want %q", got, "No play time yet")
	}
}

func TestGswTakeReadsPlaytimeForEachCard(t *testing.T) {
	oldCards, oldLoaded, oldStamp, oldOwner, oldGen := gsw.cards, gsw.loaded, gsw.stamp, gsw.owner, gsw.gen
	gswLoad.mu.Lock()
	oldLoadGen, oldReady, oldLoadCards := gswLoad.gen, gswLoad.ready, gswLoad.cards
	oldLoadStamp, oldPics := gswLoad.stamp, gswLoad.pics
	gswLoad.mu.Unlock()
	oldGames := playtime.data.Games
	t.Cleanup(func() {
		gsw.cards, gsw.loaded, gsw.stamp, gsw.owner, gsw.gen = oldCards, oldLoaded, oldStamp, oldOwner, oldGen
		gswLoad.mu.Lock()
		gswLoad.gen, gswLoad.ready, gswLoad.cards = oldLoadGen, oldReady, oldLoadCards
		gswLoad.stamp, gswLoad.pics = oldLoadStamp, oldPics
		gswLoad.mu.Unlock()
		playtime.data.Games = oldGames
	})
	gsw.cards, gsw.loaded, gsw.stamp, gsw.owner, gsw.gen = nil, false, time.Time{}, nil, 0
	gswLoad.mu.Lock()
	gswLoad.gen, gswLoad.ready, gswLoad.stamp, gswLoad.pics = 0, true, time.Time{}, nil
	gswLoad.cards = []gswCard{
		{game: recentGame{System: "SNES", Title: "Chrono"}},
		{game: recentGame{System: "GBA", Title: "Other"}},
	}
	gswLoad.mu.Unlock()
	playtime.data.Games = map[string]int64{
		playtimeGameKey("SNES", "Chrono"): 3665,
	}

	gswTake(nil)
	if !gsw.loaded || len(gsw.cards) != 2 {
		t.Fatalf("loaded=%v cards=%d, want 2 cards", gsw.loaded, len(gsw.cards))
	}
	if got := gsw.cards[0].playSecs; got != 3665 {
		t.Fatalf("first card playSecs = %d, want 3665", got)
	}
	if got := gsw.cards[1].playSecs; got != 0 {
		t.Fatalf("second card playSecs = %d, want 0", got)
	}
}
