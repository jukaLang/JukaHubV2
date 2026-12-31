package main

// home_sleep_timer_test.go — the Home clock card's sleep timer chip text.

import (
	"testing"
	"time"
)

func TestSleepTimerHomeChip(t *testing.T) {
	oldActive, oldDeadline, oldNow := sleepTimerState.active, sleepTimerState.deadline, sleepTimerState.now
	t.Cleanup(func() {
		sleepTimerState.mu.Lock()
		sleepTimerState.active, sleepTimerState.deadline, sleepTimerState.now = oldActive, oldDeadline, oldNow
		sleepTimerState.mu.Unlock()
	})
	fixed := time.Now()
	sleepTimerState.mu.Lock()
	sleepTimerState.active = false
	sleepTimerState.deadline = time.Time{}
	sleepTimerState.now = func() time.Time { return fixed }
	sleepTimerState.mu.Unlock()

	if got := sleepTimerHomeChip(); got != "" {
		t.Fatalf("no timer: chip = %q, want empty", got)
	}

	sleepTimerState.mu.Lock()
	sleepTimerState.active = true
	sleepTimerState.deadline = fixed.Add(15 * time.Minute)
	sleepTimerState.mu.Unlock()
	if got := sleepTimerHomeChip(); got != "15 min left" {
		t.Fatalf("15 min timer: chip = %q, want 15 min left", got)
	}

	// Less than a minute left still reads one minute, like the Quick Settings row.
	sleepTimerState.mu.Lock()
	sleepTimerState.deadline = fixed.Add(30 * time.Second)
	sleepTimerState.mu.Unlock()
	if got := sleepTimerHomeChip(); got != "1 min left" {
		t.Fatalf("30 s timer: chip = %q, want 1 min left", got)
	}
}
