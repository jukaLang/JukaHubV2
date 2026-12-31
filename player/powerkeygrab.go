package main

// powerkeygrab.go — the power key is JukaHub's alone during JukaHub's own sleep.
//
// Stock keymon acts on every press of the key it reads. A sleep JukaHub started
// (Auto sleep, the in-game menu, a front key, low battery) is one keymon knows
// nothing about, so the press that wakes it reaches keymon as a fresh "sleep
// now": the screen lights and goes dark again, or stays dark. So for the length
// of such a sleep the key's event device is grabbed (EVIOCGRAB), and let go once
// the wake press is over. The kernel drops the grab if JukaHub dies, and the
// PMIC's long-press power off is in hardware.

import (
	"sync"
	"sync/atomic"
	"time"
)

// powerKeyGrabMax bounds the wait for the wake press's release, so a lost
// release event cannot keep the key from the firmware.
const powerKeyGrabMax = 10 * time.Second

var (
	// powerKeyGrabbed is set while keymon cannot see the key.
	powerKeyGrabbed atomic.Bool
	powerKeyGrabMu  sync.Mutex
	// powerKeyGrab grabs or releases the devices; a var for tests.
	powerKeyGrab = powerKeyGrabDevices
)

// powerKeyGrabForSleep takes the key from stock keymon for a JukaHub sleep.
func powerKeyGrabForSleep(keymonRunning bool) {
	powerKeyGrabMu.Lock()
	defer powerKeyGrabMu.Unlock()
	// A key already down is keymon's press: it must see the release.
	if powerKeyGrabbed.Load() || !keymonRunning || powerKeyIsDown() {
		return
	}
	if powerKeyGrab(true) {
		powerKeyGrabbed.Store(true)
	}
}

// powerKeyReleaseAfterWake gives the key back once the wake press is over: the
// wake guard has passed and the key is up. A new sleep keeps the grab.
func powerKeyReleaseAfterWake(guard, max time.Duration) {
	if !powerKeyGrabbed.Load() {
		return
	}
	start := time.Now()
	for {
		waited := time.Since(start)
		if waited >= guard && (!powerKeyIsDown() || waited >= max) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	powerKeyGrabMu.Lock()
	defer powerKeyGrabMu.Unlock()
	if powerSleepActive() || !powerKeyGrabbed.Load() {
		return
	}
	powerKeyGrab(false)
	powerKeyGrabbed.Store(false)
}

// powerKeyIsDown reports whether the key is held.
func powerKeyIsDown() bool {
	powerKey.mu.Lock()
	defer powerKey.mu.Unlock()
	return powerKey.down
}
