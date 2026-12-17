package main

import (
	"testing"
	"time"
)

func TestPowerKeyGrabLastsUntilTheWakePressIsOver(t *testing.T) {
	old := powerKeyGrab
	var calls []bool
	powerKeyGrab = func(on bool) bool { calls = append(calls, on); return true }
	setDown := func(down bool) {
		powerKey.mu.Lock()
		powerKey.down = down
		powerKey.mu.Unlock()
	}
	defer func() {
		powerKeyGrab = old
		powerKeyGrabbed.Store(false)
		setDown(false)
	}()

	powerKeyGrabForSleep(false)
	setDown(true)
	powerKeyGrabForSleep(true)
	if len(calls) != 0 {
		t.Fatalf("grabbed without keymon, or under a held key: %v", calls)
	}
	setDown(false)
	powerKeyGrabForSleep(true)
	if !powerKeyGrabbed.Load() {
		t.Fatal("the sleep did not grab the key")
	}

	setDown(true)
	done := make(chan struct{})
	go func() { powerKeyReleaseAfterWake(0, time.Minute); close(done) }()
	select {
	case <-done:
		t.Fatal("released while the wake press was held")
	case <-time.After(150 * time.Millisecond):
	}
	setDown(false)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("not released after the key came up")
	}
	if powerKeyGrabbed.Load() || len(calls) != 2 || calls[1] {
		t.Fatalf("calls = %v, grabbed = %v", calls, powerKeyGrabbed.Load())
	}
}
