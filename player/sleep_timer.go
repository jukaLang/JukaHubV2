package main

// sleep_timer.go — the handheld sleep timer.
//
// Shuts the handheld down after a chosen idle time. The timer is armed for a
// number of minutes; while it is armed a toast counts down and a cancel button
// (or any input) disarms it. When it fires it uses the same clean power-off
// path as the power card (devPowerRequest), so a running game is saved first.

import (
	"fmt"
	"sync"
	"time"
)

const (
	sleepTimerMinMinutes = 1
	sleepTimerMaxMinutes = 240
)

// sleepTimerState holds the armed timer. Access is guarded by mu.
var sleepTimerState struct {
	mu      sync.Mutex
	minutes int
	// last is the length last chosen, kept while the timer is off so the row
	// can offer the same bedtime timer again in one press.
	last     int
	deadline time.Time
	active   bool
	cancel   chan struct{}
	// now and powerOff are injectable for tests.
	now      func() time.Time
	powerOff func()
	// music fade state for the last 30 seconds before power off.
	musicFadeOriginal float64
	musicFadeActive   bool
}

func init() {
	sleepTimerState.now = time.Now
	sleepTimerState.powerOff = func() { devPowerRequest(devPowerPoweroff) }
}

// sleepTimerSetMinutes stores the chosen idle time (clamped). It does not arm
// the timer.
func sleepTimerSetMinutes(m int) {
	if m < sleepTimerMinMinutes {
		m = 0
	}
	if m > sleepTimerMaxMinutes {
		m = sleepTimerMaxMinutes
	}
	sleepTimerState.mu.Lock()
	sleepTimerState.minutes = m
	if m > 0 {
		sleepTimerState.last = m
	}
	sleepTimerState.mu.Unlock()
}

// sleepTimerLastMinutes reports the last non-zero length chosen, even while
// the timer is off; zero when none has been chosen.
func sleepTimerLastMinutes() int {
	sleepTimerState.mu.Lock()
	defer sleepTimerState.mu.Unlock()
	return sleepTimerState.last
}

// sleepTimerMinutes reports the chosen idle time in minutes.
func sleepTimerMinutes() int {
	sleepTimerState.mu.Lock()
	defer sleepTimerState.mu.Unlock()
	return sleepTimerState.minutes
}

// sleepTimerActive reports whether a countdown is running.
func sleepTimerActive() bool {
	sleepTimerState.mu.Lock()
	defer sleepTimerState.mu.Unlock()
	return sleepTimerState.active
}

// sleepTimerHomeChip is the Home clock card's chip text while a timer runs
// ("15 min left"), or "" when none is armed. Render thread.
func sleepTimerHomeChip() string {
	if !sleepTimerActive() {
		return ""
	}
	return qsSleepTimerLabel(0, true, sleepTimerRemaining())
}

// sleepTimerRemaining reports the time left before the power off. It is zero
// when no timer is armed.
func sleepTimerRemaining() time.Duration {
	sleepTimerState.mu.Lock()
	defer sleepTimerState.mu.Unlock()
	if !sleepTimerState.active {
		return 0
	}
	left := sleepTimerState.deadline.Sub(sleepTimerState.now())
	if left < 0 {
		return 0
	}
	return left
}

// sleepTimerArm arms the timer for the chosen number of minutes. If minutes is
// zero or negative the timer is not armed. It cancels any timer already running.
func sleepTimerArm(minutes int) bool {
	if minutes <= 0 {
		return false
	}
	if minutes < sleepTimerMinMinutes {
		minutes = sleepTimerMinMinutes
	}
	if minutes > sleepTimerMaxMinutes {
		minutes = sleepTimerMaxMinutes
	}
	sleepTimerCancel()
	sleepTimerState.mu.Lock()
	sleepTimerState.minutes = minutes
	sleepTimerState.last = minutes
	sleepTimerState.deadline = sleepTimerState.now().Add(time.Duration(minutes) * time.Minute)
	sleepTimerState.active = true
	cancel := make(chan struct{})
	sleepTimerState.cancel = cancel
	sleepTimerState.mu.Unlock()
	offAt := sleepTimerState.now().Add(time.Duration(minutes) * time.Minute).Format("15:04")
	ShowToast(fmt.Sprintf("Sleep timer: %d min \u00b7 off at %s", minutes, offAt), ToastKindInfo)
	go sleepTimerRun(cancel)
	go sleepTimerMusicFade(cancel, sleepTimerState.deadline)
	return true
}

// sleepTimerArmStored arms the timer using the stored minute choice.
func sleepTimerArmStored() bool {
	return sleepTimerArm(sleepTimerMinutes())
}

// sleepTimerCancel disarms a running timer. It reports whether one was running.
func sleepTimerCancel() bool {
	sleepTimerState.mu.Lock()
	if !sleepTimerState.active {
		sleepTimerState.mu.Unlock()
		return false
	}
	cancel := sleepTimerState.cancel
	sleepTimerState.active = false
	sleepTimerState.deadline = time.Time{}
	sleepTimerState.cancel = nil
	sleepTimerState.mu.Unlock()
	if cancel != nil {
		close(cancel)
	}
	ShowToast("Sleep timer cancelled", ToastKindInfo)
	return true
}

// sleepTimerRun waits for the deadline, showing a toast countdown, and powers
// off when it is reached unless cancelled.
func sleepTimerRun(cancel <-chan struct{}) {
	minutes := sleepTimerMinutes()
	for m := minutes; m > 0; m-- {
		// Wait one minute, or until cancelled.
		select {
		case <-cancel:
			return
		case <-time.After(time.Minute):
		}
		// Re-check cancellation and active state after the wait.
		if !sleepTimerActive() {
			return
		}
		if m > 1 {
			ShowToast(fmt.Sprintf("Sleep timer: %d min left", m-1), ToastKindInfo)
		}
	}
	if !sleepTimerActive() {
		return
	}
	// Fire.
	sleepTimerState.mu.Lock()
	sleepTimerState.active = false
	sleepTimerState.cancel = nil
	sleepTimerState.mu.Unlock()
	ShowToast("Sleep timer: powering off", ToastKindWarning)
	sleepTimerState.powerOff()
}

// sleepTimerCheck is a test-friendly, non-blocking check: if the timer's
// deadline has passed it fires the power off and reports true. It does not
// start a goroutine.
func sleepTimerCheck(now time.Time) bool {
	sleepTimerState.mu.Lock()
	if !sleepTimerState.active {
		sleepTimerState.mu.Unlock()
		return false
	}
	if now.Before(sleepTimerState.deadline) {
		sleepTimerState.mu.Unlock()
		return false
	}
	cancel := sleepTimerState.cancel
	sleepTimerState.active = false
	sleepTimerState.cancel = nil
	sleepTimerState.mu.Unlock()
	if cancel != nil {
		// Avoid double close if a goroutine is also waiting.
	}
	ShowToast("Sleep timer: powering off", ToastKindWarning)
	sleepTimerState.powerOff()
	return true
}

// sleepTimerMusicFade fades the background music down over the last 30 seconds
// of the sleep timer, and restores it if the timer is cancelled.
func sleepTimerMusicFade(cancel <-chan struct{}, deadline time.Time) {
	fadeStart := deadline.Add(-30 * time.Second)
	for {
		now := sleepTimerState.now()
		if !now.Before(fadeStart) {
			break
		}
		select {
		case <-cancel:
			return
		case <-time.After(time.Second):
		}
		if !sleepTimerActive() {
			return
		}
	}
	original := musicVolume()
	sleepTimerState.mu.Lock()
	sleepTimerState.musicFadeOriginal = original
	sleepTimerState.musicFadeActive = true
	sleepTimerState.mu.Unlock()
	steps := 30
	for i := 1; i <= steps; i++ {
		select {
		case <-cancel:
			musicSetVolume(original)
			sleepTimerState.mu.Lock()
			sleepTimerState.musicFadeActive = false
			sleepTimerState.mu.Unlock()
			ShowToast(fmt.Sprintf("Sleep timer cancelled · volume restored to %d%%", int(original*100+0.5)), ToastKindInfo)
			return
		case <-time.After(time.Second):
		}
		if !sleepTimerActive() {
			return
		}
		musicSetVolume(original * (1 - float64(i)/float64(steps)))
	}
	sleepTimerState.mu.Lock()
	sleepTimerState.musicFadeActive = false
	sleepTimerState.mu.Unlock()
}

// sleepTimerReset clears all state. Intended for tests.
func sleepTimerReset() {
	sleepTimerCancel()
	sleepTimerState.mu.Lock()
	sleepTimerState.minutes = 0
	sleepTimerState.last = 0
	sleepTimerState.deadline = time.Time{}
	sleepTimerState.active = false
	sleepTimerState.cancel = nil
	sleepTimerState.now = time.Now
	sleepTimerState.powerOff = func() { devPowerRequest(devPowerPoweroff) }
	sleepTimerState.mu.Unlock()
}
