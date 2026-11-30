package main

import (
	"reflect"
	"testing"
	"time"
)

func TestGMetaPlayDays(t *testing.T) {
	now := time.Date(2026, 11, 29, 15, 0, 0, 0, time.Local)
	day := func(offset int) string { return now.AddDate(0, 0, -offset).Format(wrappedDayKey) }
	sessions := []playtimeSession{
		{System: "SNES", Title: "Zelda", Day: day(0), Seconds: 600},
		{System: "SNES", Title: "Zelda", Day: day(0), Seconds: 300},
		{System: "SNES", Title: "Zelda", Day: day(2), Seconds: 120},
		{System: "SNES", Title: "Zelda", Day: day(13), Seconds: 60},
		{System: "SNES", Title: "Zelda", Day: day(14), Seconds: 999}, // before the window
		{System: "SNES", Title: "Other", Day: day(0), Seconds: 500},  // another game
		{System: "NES", Title: "Zelda", Day: day(1), Seconds: 400},   // another console
		{System: "SNES", Title: "Zelda", Day: "", Seconds: 700},      // no day recorded
	}

	got := gmetaPlayDays(sessions, "SNES", "Zelda", 14, now)
	want := make([]int64, 14)
	want[0] = 60   // thirteen days ago
	want[11] = 120 // two days ago
	want[13] = 900 // today, both sessions together
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("days = %v, want %v", got, want)
	}
	if total := gmetaPlayDaysTotal(got); total != 1080 {
		t.Fatalf("total = %d, want 1080", total)
	}

	// A game with no sessions is all zeroes, and the page leaves the graph out.
	if quiet := gmetaPlayDays(sessions, "Genesis", "Sonic", 14, now); gmetaPlayDaysTotal(quiet) != 0 {
		t.Fatalf("an unplayed game has time: %v", quiet)
	}
	// A window of no days asks for nothing.
	if none := gmetaPlayDays(sessions, "SNES", "Zelda", 0, now); none != nil {
		t.Fatalf("zero days = %v", none)
	}
	// Two days is the shortest window the page can ask for.
	if short := gmetaPlayDays(sessions, "SNES", "Zelda", 2, now); !reflect.DeepEqual(short, []int64{0, 900}) {
		t.Fatalf("two days = %v", short)
	}
}
