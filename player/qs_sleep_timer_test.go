package main

// qs_sleep_timer_test.go — the Quick Settings Sleep timer row
// (qs_sleep_timer.go): the Off, 15, 30, 60 cycle, its label and tint, and the
// timer it arms and cancels.

import (
	"testing"
	"time"
)

func TestQsSleepTimerNext(t *testing.T) {
	// Forward: Off → 15 → 30 → 60 → Off.
	cur := 0
	for _, want := range []int{15, 30, 60, 0} {
		if got := qsSleepTimerNext(cur, 1); got != want {
			t.Fatalf("next(%d, +1) = %d, want %d", cur, got, want)
		}
		cur = want
	}
	// Backward: Off → 60 → 30 → 15 → Off.
	cur = 0
	for _, want := range []int{60, 30, 15, 0} {
		if got := qsSleepTimerNext(cur, -1); got != want {
			t.Fatalf("next(%d, -1) = %d, want %d", cur, got, want)
		}
		cur = want
	}
	// A value that is not a stop counts as Off; dir 0 stays.
	if got := qsSleepTimerNext(7, 1); got != 15 {
		t.Fatalf("next(7, +1) = %d, want 15", got)
	}
	if got := qsSleepTimerNext(30, 0); got != 30 {
		t.Fatalf("next(30, 0) = %d, want 30", got)
	}
}

func TestQsSleepTimerLabel(t *testing.T) {
	cases := []struct {
		name      string
		minutes   int
		active    bool
		remaining time.Duration
		want      string
	}{
		{"off", 0, false, 0, "Off"},
		{"chosen 15", 15, false, 0, "15 min"},
		{"chosen 60", 60, false, 0, "60 min"},
		{"armed 15", 15, true, 14*time.Minute + 10*time.Second, "15 min left"},
		{"armed less than a minute", 30, true, 10 * time.Second, "1 min left"},
		{"armed at zero still says one", 60, true, 0, "1 min left"},
	}
	for _, c := range cases {
		if got := qsSleepTimerLabel(c.minutes, c.active, c.remaining); got != c.want {
			t.Errorf("%s: label = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestQsSleepTimerStepArmsAndCancels(t *testing.T) {
	oldQS := qs
	oldPower := sleepTimerState.powerOff
	oldNow := sleepTimerState.now
	t.Cleanup(func() {
		sleepTimerCancel()
		qs = oldQS
		sleepTimerState.mu.Lock()
		sleepTimerState.powerOff = oldPower
		sleepTimerState.now = oldNow
		sleepTimerState.mu.Unlock()
		sleepTimerReset()
	})
	sleepTimerReset()
	sleepTimerState.mu.Lock()
	sleepTimerState.powerOff = func() {}
	sleepTimerState.now = time.Now
	sleepTimerState.mu.Unlock()
	qs = qsState{cycles: make([]qsCycle, qsCycleRowAutoOff+1)}
	for i := range qs.cycles {
		qs.cycles[i].Label = "row"
	}

	// A from Off arms 15 minutes.
	qsSleepTimerStep(1)
	if !sleepTimerActive() || sleepTimerMinutes() != 15 {
		t.Fatalf("after +1: active=%v minutes=%d, want active 15", sleepTimerActive(), sleepTimerMinutes())
	}
	if got := qs.cycles[qsCycleRowSleepTimer].Value; got != 15 {
		t.Fatalf("row value = %d, want 15", got)
	}
	if value, tint := qsCycleValue(nil, qsCycleRowSleepTimer); !tint || value != "15 min left" {
		t.Fatalf("active row = (%q, %v), want (\"15 min left\", true)", value, tint)
	}

	// Another +1 re-arms for 30 minutes.
	qsSleepTimerStep(1)
	if !sleepTimerActive() || sleepTimerMinutes() != 30 {
		t.Fatalf("after second +1: active=%v minutes=%d, want active 30", sleepTimerActive(), sleepTimerMinutes())
	}

	// -1 twice returns to Off and cancels the timer.
	qsSleepTimerStep(-1)
	if !sleepTimerActive() || sleepTimerMinutes() != 15 {
		t.Fatalf("after -1: active=%v minutes=%d, want active 15", sleepTimerActive(), sleepTimerMinutes())
	}
	qsSleepTimerStep(-1)
	if sleepTimerActive() || sleepTimerMinutes() != 0 {
		t.Fatalf("after Off: active=%v minutes=%d, want inactive 0", sleepTimerActive(), sleepTimerMinutes())
	}
	// Turning Off keeps the last length (15 min) on the row, not tinted.
	if value, tint := qsCycleValue(nil, qsCycleRowSleepTimer); tint || value != "15 min" {
		t.Fatalf("off row = (%q, %v), want (\"15 min\", false)", value, tint)
	}
	// From Off, one press arms the remembered length again.
	qsSleepTimerStep(-1)
	if !sleepTimerActive() || sleepTimerMinutes() != 15 {
		t.Fatalf("from Off with memory: active=%v minutes=%d, want active 15", sleepTimerActive(), sleepTimerMinutes())
	}
	if value, tint := qsCycleValue(nil, qsCycleRowSleepTimer); !tint || value != "15 min left" {
		t.Fatalf("from Off with memory = (%q, %v), want (\"15 min left\", true)", value, tint)
	}
}

func TestQsSleepTimerRemembersLastLength(t *testing.T) {
	oldQS := qs
	oldPower := sleepTimerState.powerOff
	oldNow := sleepTimerState.now
	t.Cleanup(func() {
		sleepTimerCancel()
		qs = oldQS
		sleepTimerState.mu.Lock()
		sleepTimerState.powerOff = oldPower
		sleepTimerState.now = oldNow
		sleepTimerState.mu.Unlock()
		sleepTimerReset()
	})
	sleepTimerReset()
	sleepTimerState.mu.Lock()
	sleepTimerState.powerOff = func() {}
	sleepTimerState.now = time.Now
	sleepTimerState.mu.Unlock()
	qs = qsState{cycles: make([]qsCycle, qsCycleRowAutoOff+1)}

	// From a fresh Off, stepping backwards still wraps to 60 minutes.
	qsSleepTimerStep(-1)
	if !sleepTimerActive() || sleepTimerMinutes() != 60 {
		t.Fatalf("fresh Off backwards: active=%v minutes=%d, want active 60", sleepTimerActive(), sleepTimerMinutes())
	}
	// Stepping forward from 60 turns the timer Off and remembers 60.
	qsSleepTimerStep(1)
	if sleepTimerActive() || sleepTimerMinutes() != 0 {
		t.Fatalf("off: active=%v minutes=%d, want inactive 0", sleepTimerActive(), sleepTimerMinutes())
	}
	if value, tint := qsCycleValue(nil, qsCycleRowSleepTimer); tint || value != "60 min" {
		t.Fatalf("off row = (%q, %v), want (\"60 min\", false)", value, tint)
	}
	// One press from Off arms the remembered 60 minutes again.
	qsSleepTimerStep(1)
	if !sleepTimerActive() || sleepTimerMinutes() != 60 {
		t.Fatalf("re-arm: active=%v minutes=%d, want active 60", sleepTimerActive(), sleepTimerMinutes())
	}
	if value, tint := qsCycleValue(nil, qsCycleRowSleepTimer); !tint || value != "60 min left" {
		t.Fatalf("re-armed row = (%q, %v), want (\"60 min left\", true)", value, tint)
	}
	// While armed, the presets still step normally: Left moves 60 to 30.
	qsSleepTimerStep(-1)
	if !sleepTimerActive() || sleepTimerMinutes() != 30 {
		t.Fatalf("armed -1: active=%v minutes=%d, want active 30", sleepTimerActive(), sleepTimerMinutes())
	}
}
