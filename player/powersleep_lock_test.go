package main

import (
	"sync/atomic"
	"testing"
)

// holdCounter is a child whose resume count the test reads.
type holdCounter struct {
	resumed atomic.Int32
}

func (h *holdCounter) held(pid int) powerSleepHeld {
	return powerSleepHeld{children: []childHandle{{
		stop: func(stop bool) error {
			if !stop {
				h.resumed.Add(1)
			}
			return nil
		},
		pid: pid,
	}}}
}

// TestSleepGameWaitsForStartupUnlock: a wake during the startup lock must not
// resume the game behind the lock screen, and the unlock must give it back
// exactly once (powersleep.go, bootlock.go).
func TestSleepGameWaitsForStartupUnlock(t *testing.T) {
	var h holdCounter
	defer bootLockUp.Store(false)
	bootLockUp.Store(true)
	powerSleepRelease(h.held(4242))
	if h.resumed.Load() != 0 {
		t.Fatal("a game resumed behind the startup lock")
	}
	// The unlock clears the flag first (bootLockFinish), then gives back what
	// the sleep held.
	bootLockUp.Store(false)
	powerSleepReleaseAfterUnlock()
	if h.resumed.Load() != 1 {
		t.Fatalf("the unlock resumed the game %d times, want 1", h.resumed.Load())
	}
	powerSleepReleaseAfterUnlock()
	if h.resumed.Load() != 1 {
		t.Fatalf("a second unlock resumed it again (%d)", h.resumed.Load())
	}
}

// TestSleepGameWaitsForArmedWakeLock: on "Lock when" = wake the lock screen
// comes with the next frame, after the sleep's release has already run. The
// release must park on the armed setting, not on a lock that is not up yet
// (powersleep.go, bootlock.go).
func TestSleepGameWaitsForArmedWakeLock(t *testing.T) {
	var h holdCounter
	defer bootLockUp.Store(false)
	defer bootLockWakeArmed.Store(false)
	bootLockWakeArmed.Store(true)
	powerSleepRelease(h.held(4343))
	if h.resumed.Load() != 0 {
		t.Fatal("a game resumed before the wake lock went up")
	}
	// The next frame raises the lock; the unlock then takes it down.
	bootLockUp.Store(true)
	bootLockUp.Store(false)
	powerSleepReleaseAfterUnlock()
	if h.resumed.Load() != 1 {
		t.Fatalf("the unlock resumed the game %d times, want 1", h.resumed.Load())
	}
}

// TestFrameDrainResumesParkedGame: the frame drain in bootLockTick — not the
// unlock path — is what gives back a game parked after a wake lock that never
// came up. The tick must do nothing while the lock is up, and resume exactly
// once on the first frame that finds the screen free (bootlock.go).
func TestFrameDrainResumesParkedGame(t *testing.T) {
	var h holdCounter
	prevMode := bootLock.mode
	defer func() {
		bootLock.mode = prevMode
		bootLockUp.Store(false)
		bootLockWakeArmed.Store(false)
		bootLockSlept.Store(false)
	}()
	bootLock.mode = bootLockModeOff
	bootLockSlept.Store(false)
	bootLockWakeArmed.Store(true)
	powerSleepRelease(h.held(4545))
	if h.resumed.Load() != 0 || !powerSleepParked.Load() {
		t.Fatalf("resumed %d times, parked=%v before any frame", h.resumed.Load(), powerSleepParked.Load())
	}
	// The lock went up with the next frame and is still up: the drain waits.
	bootLockUp.Store(true)
	bootLockTick(&Config{})
	if h.resumed.Load() != 0 {
		t.Fatal("a frame resumed the game behind the lock")
	}
	// The unlock clears the flag; the next frame, not the unlock itself, gives
	// the game back.
	bootLockUp.Store(false)
	bootLockTick(&Config{})
	if h.resumed.Load() != 1 || powerSleepParked.Load() {
		t.Fatalf("resumed %d times, parked=%v after the free frame", h.resumed.Load(), powerSleepParked.Load())
	}
	bootLockTick(&Config{})
	if h.resumed.Load() != 1 {
		t.Fatalf("a second frame resumed it again (%d)", h.resumed.Load())
	}
}

// TestParkedSleepResumesWhenNoLockComes: the lock can be switched off while
// "Lock when" is still wake, and the release can park after the frame that
// would have drained it. Nothing waits for an unlock then; the frame drain
// must still give the game back (bootLockTick).
func TestParkedSleepResumesWhenNoLockComes(t *testing.T) {
	var h holdCounter
	defer bootLockUp.Store(false)
	defer bootLockWakeArmed.Store(false)
	bootLockWakeArmed.Store(true)
	powerSleepRelease(h.held(4444))
	if h.resumed.Load() != 0 {
		t.Fatal("the game resumed before the lock was due")
	}
	if !powerSleepParked.Load() {
		t.Fatal("the held bundle was not marked parked")
	}
	bootLockWakeArmed.Store(false) // the lock was turned off meanwhile
	powerSleepReleaseAfterUnlock()
	if h.resumed.Load() != 1 || powerSleepParked.Load() {
		t.Fatalf("resumed %d times, parked=%v", h.resumed.Load(), powerSleepParked.Load())
	}
}
