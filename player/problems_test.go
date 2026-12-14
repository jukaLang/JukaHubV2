package main

// problems_test.go — the Problems panel lists only what is actually wrong, in
// a fixed order, and every row has a press that fixes or opens it.

import (
	"strings"
	"testing"
)

func problemTitles(rows []problemRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Title
	}
	return out
}

func TestProblemRowsCollectTheKnownProblems(t *testing.T) {
	rows := problemRows(problemEnv{
		FreeBytes:    40 << 20,
		FreeKnown:    true,
		CardFindings: []string{"Slow card: 1.0 MB/s write."},
		ProbeFailed:  true,
		Online:       false,
		FailedSaves:  2,
		ClockOff:     true,
	})
	want := []string{
		"Card almost full",
		"Card problem",
		"Card write check failed",
		"No Wi-Fi",
		"2 downloads failed",
		"The clock is wrong",
	}
	got := problemTitles(rows)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	for _, r := range rows {
		if r.Run == nil || r.Detail == "" || r.Icon == "" {
			t.Fatalf("row %q has no press, detail or icon: %+v", r.Title, r)
		}
	}
	if !strings.Contains(rows[0].Detail, "40.0 MB") {
		t.Fatalf("the card row does not name the free space: %q", rows[0].Detail)
	}
}

// The background writers' pause is a state, not a toast: the panel lists it
// after the warning is gone, and even once the card is back over its floor.
func TestProblemRowsShowTheStoppedBackgroundWriters(t *testing.T) {
	rows := problemRows(problemEnv{
		FreeBytes:      cardSpaceFloorBytes + 20<<20,
		FreeKnown:      true,
		Online:         true,
		WritersStopped: true,
	})
	if len(rows) != 1 || rows[0].Title != "Card almost full" {
		t.Fatalf("rows = %v, want one card row", problemTitles(rows))
	}
	if !strings.Contains(rows[0].Detail, "background work is paused") {
		t.Fatalf("the row does not say the writers stopped: %q", rows[0].Detail)
	}
	if rows[0].Run == nil {
		t.Fatal("the row has no press")
	}
	// With room back and the writers running, the row is gone.
	rows = problemRows(problemEnv{FreeBytes: cardSpaceClearBytes + 1, FreeKnown: true, Online: true})
	if len(rows) != 0 {
		t.Fatalf("a healthy card listed %v", problemTitles(rows))
	}
}

func TestProblemRowsAreEmptyWhenAllIsWell(t *testing.T) {
	rows := problemRows(problemEnv{
		FreeBytes: cardSpaceFloorBytes + 1,
		FreeKnown: true,
		Online:    true,
	})
	if len(rows) != 0 {
		t.Fatalf("a healthy device listed problems: %v", problemTitles(rows))
	}
}

// A card at or over the floor is not a problem: the guard pauses at the floor,
// and a panel that warns a byte above it would never be empty.
func TestProblemRowsUseTheSameFloorAsTheGuard(t *testing.T) {
	if rows := problemRows(problemEnv{FreeBytes: cardSpaceFloorBytes, FreeKnown: true, Online: true}); len(rows) != 0 {
		t.Fatalf("the floor itself listed a problem: %v", problemTitles(rows))
	}
	if rows := problemRows(problemEnv{FreeBytes: cardSpaceFloorBytes - 1, FreeKnown: true, Online: true}); len(rows) != 1 {
		t.Fatalf("a byte under the floor listed %v", problemTitles(rows))
	}
}

// Home's row is the list's length, so the two cannot disagree.
func TestProblemsCountMatchesTheRows(t *testing.T) {
	env := problemEnv{FreeBytes: 40 << 20, FreeKnown: true, FailedSaves: 1, ClockOff: true}
	if n, rows := problemsCount(env), problemRows(env); n != len(rows) {
		t.Fatalf("count %d != %d rows", n, len(rows))
	}
}
