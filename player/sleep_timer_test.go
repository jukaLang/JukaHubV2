package main

import (
	"testing"
	"time"
)

func TestSleepTimerCore(t *testing.T) {
	sleepTimerReset()
	defer sleepTimerReset()

	// No timer armed initially.
	if sleepTimerActive() {
		t.Fatal("timer active initially")
	}
	if sleepTimerRemaining() != 0 {
		t.Fatal("remaining initially")
	}

	// Store minutes.
	sleepTimerSetMinutes(15)
	if sleepTimerMinutes() != 15 {
		t.Fatalf("minutes = %d", sleepTimerMinutes())
	}

	// Arm stores deadline and activates.
	now := time.Now()
	sleepTimerState.mu.Lock()
	sleepTimerState.now = func() time.Time { return now }
	powered := false
	sleepTimerState.powerOff = func() { powered = true }
	sleepTimerState.mu.Unlock()

	if !sleepTimerArm(10) {
		t.Fatal("arm failed")
	}
	if !sleepTimerActive() {
		t.Fatal("not active after arm")
	}
	if sleepTimerRemaining() <= 0 {
		t.Fatal("no remaining")
	}

	// Not fired before deadline.
	if sleepTimerCheck(now.Add(5 * time.Minute)) {
		t.Fatal("fired early")
	}
	if !sleepTimerActive() {
		t.Fatal("deactivated early")
	}

	// Cancel.
	if !sleepTimerCancel() {
		t.Fatal("cancel failed")
	}
	if sleepTimerActive() {
		t.Fatal("still active after cancel")
	}
	if sleepTimerCancel() {
		t.Fatal("cancel succeeded twice")
	}

	// Arm again and fire.
	sleepTimerArm(1)
	sleepTimerState.mu.Lock()
	sleepTimerState.now = func() time.Time { return now.Add(2 * time.Minute) }
	sleepTimerState.mu.Unlock()
	if !sleepTimerCheck(now.Add(2 * time.Minute)) {
		t.Fatal("did not fire")
	}
	if sleepTimerActive() {
		t.Fatal("still active after fire")
	}
	if !powered {
		t.Fatal("power off not called")
	}
}
