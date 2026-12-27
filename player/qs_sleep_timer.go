package main

// qs_sleep_timer.go — the Sleep timer row in Quick Settings (ROADMAP_LOG.md,
// NextUI).
//
// The handheld sleep timer (sleep_timer.go) powers the device off after a
// chosen time, saving a running game first. Its row in Quick Settings makes it
// one press away: A or Left/Right steps through Off, 15, 30 and 60 minutes.
// A non-zero stop arms the timer for that long (re-arming one that runs), and
// Off cancels it. While the timer runs, the row shows the minutes left and is
// tinted like a switch that is on. Main/render thread only.

import (
	"fmt"
	"math"
	"time"
)

// qsSleepTimerPresets are the row's stops, in cycle order. 0 is Off.
var qsSleepTimerPresets = [...]int{0, 15, 30, 60}

// qsSleepTimerIndex is the stop's place on qsSleepTimerPresets, or -1 for a
// value that is not a stop. Pure.
func qsSleepTimerIndex(minutes int) int {
	for i, m := range qsSleepTimerPresets {
		if m == minutes {
			return i
		}
	}
	return -1
}

// qsSleepTimerNext is the stop after (dir > 0) or before (dir < 0) the current
// minutes, wrapping through Off. A value that is not a stop counts as Off.
// Pure.
func qsSleepTimerNext(current, dir int) int {
	i := qsSleepTimerIndex(current)
	if i < 0 {
		i = 0
	}
	switch {
	case dir > 0:
		i = (i + 1) % len(qsSleepTimerPresets)
	case dir < 0:
		i = (i - 1 + len(qsSleepTimerPresets)) % len(qsSleepTimerPresets)
	}
	return qsSleepTimerPresets[i]
}

// qsSleepTimerLabel is the row's value: "Off", or the chosen length; while a
// timer runs, the whole minutes left ("15 min left"), rounding up so an armed
// timer never reads "0 min left". Pure.
func qsSleepTimerLabel(minutes int, active bool, remaining time.Duration) string {
	if active {
		m := int(math.Ceil(remaining.Minutes()))
		if m < 1 {
			m = 1
		}
		return fmt.Sprintf("%d min left", m)
	}
	if minutes <= 0 {
		return "Off"
	}
	return fmt.Sprintf("%d min", minutes)
}

// qsSleepTimerStepFrom is the stop a step chooses. While the timer is off and
// a length was chosen before, either direction re-arms that same length, so
// the same bedtime timer takes one press; otherwise it steps through the
// presets from current. Pure.
func qsSleepTimerStepFrom(current, last int, active bool, dir int) int {
	if dir == 0 {
		return current
	}
	if !active && qsSleepTimerIndex(last) > 0 {
		return last
	}
	return qsSleepTimerNext(current, dir)
}

// qsSleepTimerValue is the Sleep timer row's value and tint for qsCycleValue.
// When the timer is off the row still names the length last chosen.
func qsSleepTimerValue(row int) (string, bool) {
	minutes := 0
	if row >= 0 && row < len(qs.cycles) {
		minutes = qs.cycles[row].Value
	}
	active := sleepTimerActive()
	if active {
		return qsSleepTimerLabel(minutes, true, sleepTimerRemaining()), true
	}
	if last := sleepTimerLastMinutes(); last > 0 {
		return qsSleepTimerLabel(last, false, 0), false
	}
	return qsSleepTimerLabel(sleepTimerMinutes(), false, 0), false
}

// qsSleepTimerStep moves the row one stop and applies it: a non-zero stop arms
// the timer for those minutes (or re-arms the last length from Off), and Off
// cancels it while remembering the length.
func qsSleepTimerStep(dir int) {
	next := qsSleepTimerStepFrom(sleepTimerMinutes(), sleepTimerLastMinutes(), sleepTimerActive(), dir)
	if qsCycleRowSleepTimer < len(qs.cycles) {
		qs.cycles[qsCycleRowSleepTimer].Value = next
	}
	if next <= 0 {
		sleepTimerSetMinutes(0)
		if !sleepTimerCancel() {
			ShowToast("Sleep timer: off", ToastKindInfo)
		}
	} else {
		sleepTimerArm(next)
	}
	PlayNavSound()
}
