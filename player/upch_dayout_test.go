package main

// upch_dayout_test.go — the day-out rule: an update nobody answered for a day
// is scheduled the way "while charging and idle" schedules it (upch.go), and
// the day is counted from the first time that release was offered
// (autoupdate.go). Both halves are what makes "JukaHub does not seem to update"
// stop being true on a device whose owner never opens Patch.

import (
	"testing"
	"time"
)

func TestUpchDayOutPlan(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name      string
		seen      time.Time
		seenOK    bool
		skipped   bool
		scheduled bool
		cached    bool
		want      upchDayOutPlan
	}{
		{"no stamp", time.Time{}, false, false, false, true, upchDayOutIdle},
		{"an hour old", now.Add(-time.Hour), true, false, false, true, upchDayOutIdle},
		{"a day less a minute", now.Add(-(upchNoAnswerAfter - time.Minute)), true, false, false, true, upchDayOutIdle},
		{"exactly a day", now.Add(-upchNoAnswerAfter), true, false, false, true, upchDayOutNow},
		{"three days", now.Add(-3 * upchNoAnswerAfter), true, false, false, true, upchDayOutNow},
		{"clock rolled back", now.Add(time.Hour), true, false, false, true, upchDayOutIdle},
		{"skipped by the user", now.Add(-2 * upchNoAnswerAfter), true, true, false, true, upchDayOutIdle},
		{"already scheduled", now.Add(-2 * upchNoAnswerAfter), true, false, true, true, upchDayOutIdle},
		{"not in the cache yet", now.Add(-2 * upchNoAnswerAfter), true, false, false, false, upchDayOutWait},
	}
	for _, tc := range cases {
		if got := upchDayOutPlanFor(tc.seen, tc.seenOK, tc.skipped, tc.scheduled, tc.cached, now); got != tc.want {
			t.Errorf("%s: plan %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The day is counted from the first offer of a release, not from the last check
// that happened to find it again: a device that checks every launch must not
// restart the clock and never install anything.
func TestMarkUpdateAvailableKeepsTheFirstOfferStamp(t *testing.T) {
	_ = withTempPatchState(t)
	const offer = "JukaHub-20261120000000"
	first := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	patchStateMu.Lock()
	prev := patchState
	patchState = &PatchState{Schema: 1, AvailableUpdateTag: offer, AvailableUpdateSeenAt: first.Format(time.RFC3339)}
	patchStateMu.Unlock()
	t.Cleanup(func() {
		patchStateMu.Lock()
		patchState = prev
		patchStateMu.Unlock()
	})

	rel := &githubRelease{TagName: offer}
	markUpdateAvailable(rel)
	if got, ok := availableUpdateSeen(); !ok || !got.Equal(first) {
		t.Fatalf("a re-check restamped the offer: %v (%v), want %v", got, ok, first)
	}

	// A different release starts its own day.
	next := &githubRelease{TagName: "JukaHub-20261127000000"}
	markUpdateAvailable(next)
	got, ok := availableUpdateSeen()
	if !ok || !got.After(first) {
		t.Fatalf("a new release kept the old stamp: %v (%v), want after %v", got, ok, first)
	}

	// Clearing the offer clears its stamp with it.
	clearAvailableUpdate()
	if _, ok := availableUpdateSeen(); ok {
		t.Fatal("a cleared offer kept its stamp")
	}
}
