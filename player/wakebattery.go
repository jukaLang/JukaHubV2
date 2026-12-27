package main

// wakebattery.go — the low-battery wake summary (ROADMAP_LOG.md, NextUI).
//
// A handheld that went to sleep on a low battery used to wake with nothing
// saying how much was left: the level sat in the header and the game carried
// on as if nothing changed. Now the first tick after a suspend wake, when the
// battery is under 20% and off the charger, shows one short toast with the
// level and the estimated time left at the current drain — "Battery 15% —
// about 40 min left" — so the drain is obvious before a game starts. One
// toast per wake, and a wake at 20% or more, on the charger, or with an
// unknown level stays quiet. A drained estimate (no measured drain yet) says
// "low, plug in soon" instead of guessing.
//
// The once-a-second widgetsTick feeds it with the same level and cable
// reading as the charge reminder (chargereminder.go). Render thread only.

import (
	"fmt"
)

const (
	// wakeBatteryPct is the level the summary sits below: "under 20%".
	wakeBatteryPct = 20
)

// wakeBatteryState remembers the wake count the last tick saw. Render thread
// only.
type wakeBatteryState struct {
	init bool
	seen uint64
}

var wakeBatteryWakeState wakeBatteryState

// wakeBatteryUnder reports whether a reading calls for the summary: a known
// level under wakeBatteryPct with no cable in. Pure.
func wakeBatteryUnder(percent int, cableIn bool) bool {
	return percent >= 0 && percent < wakeBatteryPct && !cableIn
}

// wakeBatteryWanted reports whether one wake event calls for the summary.
// Only a system suspend counts; a frozen process kept the device awake. Pure.
func wakeBatteryWanted(ev wakeEvent, have bool, percent int, cableIn bool) bool {
	return have && ev.Suspend && wakeBatteryUnder(percent, cableIn)
}

// wakeBatteryMessage is the toast text: the level and the measured time left,
// or "low, plug in soon" while there is no measured drain. "" for a level that
// does not call for the summary. Pure.
func wakeBatteryMessage(percent int, e batteryEstimate) string {
	if percent < 0 || percent >= wakeBatteryPct {
		return ""
	}
	if left := batteryETALeftFor(e); left != "" {
		return fmt.Sprintf("Battery %d%% — %s", percent, left)
	}
	return fmt.Sprintf("Battery %d%% — low, plug in soon", percent)
}

// wakeBatteryStep decides whether a tick shows the summary and what the memory
// becomes. The first tick only records the wake count, so a boot is not a
// wake; a new count with a suspend event under the line shows once, and the
// ticks after it stay quiet until the next wake. Pure.
func wakeBatteryStep(st wakeBatteryState, n uint64, ev wakeEvent, have bool, percent int, cableIn bool) (show bool, next wakeBatteryState) {
	if !st.init {
		return false, wakeBatteryState{init: true, seen: n}
	}
	if n == st.seen {
		return false, st
	}
	next = wakeBatteryState{init: true, seen: n}
	return wakeBatteryWanted(ev, have, percent, cableIn), next
}

// wakeBatteryTick feeds one reading from widgetsTick's once-a-second look.
// Render thread.
func wakeBatteryTick(percent int, cableIn bool) {
	n := wakeCount()
	ev, have := wakeLast()
	show, next := wakeBatteryStep(wakeBatteryWakeState, n, ev, have, percent, cableIn)
	wakeBatteryWakeState = next
	if !show {
		return
	}
	msg := wakeBatteryMessage(percent, batteryETA())
	if msg == "" {
		return
	}
	ShowToast(msg, ToastKindInfo)
	logInfo("battery", "wake summary: %s", msg)
}
