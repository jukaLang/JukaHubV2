package main

// playtime_last_session_test.go — the game page's last session length, read
// from the session log beside the play time total.

import (
	"testing"
	"time"
)

func TestPlaytimeLastSessionSeconds(t *testing.T) {
	base := time.Unix(1700000000, 0)
	sessions := []playtimeSession{
		{System: "snes", Title: "Chrono", Start: base, Seconds: 100},
		{System: "snes", Title: "Chrono", Start: base.Add(2 * time.Hour), Seconds: 2700},
		{System: "snes", Title: "Chrono", Start: base.Add(-time.Hour), Seconds: 9999},
		{System: "gba", Title: "Chrono", Start: base.Add(3 * time.Hour), Seconds: 50},
		{System: "snes", Title: "Other", Start: base.Add(3 * time.Hour), Seconds: 50},
		{System: "snes", Title: "Chrono", Start: base.Add(4 * time.Hour), Seconds: 0},
	}
	if got := playtimeLastSessionSeconds(sessions, "snes", "Chrono"); got != 2700 {
		t.Fatalf("last session = %d, want 2700", got)
	}
	if got := playtimeLastSessionSeconds(sessions, "gba", "Chrono"); got != 50 {
		t.Fatalf("other console last session = %d, want 50", got)
	}
	if got := playtimeLastSessionSeconds(sessions, "snes", "Missing"); got != 0 {
		t.Fatalf("missing game last session = %d, want 0", got)
	}
	if got := playtimeLastSessionSeconds(nil, "snes", "Chrono"); got != 0 {
		t.Fatalf("empty log last session = %d, want 0", got)
	}
}

func TestGmetaPlayedLine(t *testing.T) {
	cases := []struct {
		secs, last int64
		want       string
	}{
		{0, 0, "Not played on this device yet"},
		{3600, 0, "Played 1h"},
		{3600, 2700, "Played 1h · Last session 45m"},
		{5400, 30, "Played 1h 30m · Last session 30s"},
	}
	for _, c := range cases {
		if got := gmetaPlayedLine(c.secs, c.last); got != c.want {
			t.Errorf("gmetaPlayedLine(%d, %d) = %q, want %q", c.secs, c.last, got, c.want)
		}
	}
}
