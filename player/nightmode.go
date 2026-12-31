package main

// nightmode.go — Night mode: a warmer screen for dim rooms, switched on by
// the FN switch (fnswitch.go) and stopped again when it slides back.
//
// Where the panel's driver has a colour temperature node (displaytune.go) the
// warm offset is written to it, so games and JukaHub both get it; elsewhere
// JukaHub's own soft tint (displaytune_soft.go) draws it over its screens.
// The user's saved Colour temperature row is never changed: the night offset
// is laid on top while the mode is on, and sliding FN back puts the saved
// picture back.

import (
	"strings"
	"sync/atomic"
)

// nightModeTemp is the colour temperature offset used while Night mode is on:
// warm, well inside the row's -20..20 range.
const nightModeTemp = -14

// nightModeOn is read by the soft tint (displaytune_soft.go), which runs on
// the main thread; atomic keeps a stray reader safe.
var nightModeOn atomic.Bool

// nightModeActive reports whether Night mode is on.
func nightModeActive() bool { return nightModeOn.Load() }

// nightModeControl is the Colour temperature row.
func nightModeControl() (displayTuneControl, bool) {
	return displayTuneControlFor("display_colortemp")
}

// nightModeApply lays the warm offset on while the flag is on and puts the
// saved picture back while it is off, without touching the flag: the shared
// body of enter and leave, and the call when another warm source — the Night
// light (nightlight.go) — toggles the same picture beside this one.
func nightModeApply(c *Config) {
	ctl, ok := nightModeControl()
	if ok && displayTuneNodeOK(ctl.node) {
		if base, has := displayTuneBaseFor(c, ctl); has {
			want := base + displayTuneOffset(c, ctl)
			if nightModeOn.Load() {
				want = base + nightModeTemp
			}
			if err := displayTuneWriteFn(ctl.node, want); err != nil {
				logWarn("display", "night mode: could not write %s: %v", ctl.node, err)
			}
		}
	}
	displayTuneSoftSync(c)
}

// nightModeEnter turns Night mode on. Main thread.
func nightModeEnter(c *Config, say bool) {
	if nightModeOn.Swap(true) {
		return
	}
	nightModeApply(c)
	if say {
		ShowToast("Night mode: warmer screen", ToastKindInfo)
	}
}

// nightModeLeave puts the saved picture back. Main thread.
func nightModeLeave(c *Config, say bool) {
	if !nightModeOn.Swap(false) {
		return
	}
	nightModeApply(c)
	if say {
		ShowToast("Night mode off", ToastKindInfo)
	}
}

// nightModeReset stops Night mode without a toast (tests, shutdown).
func nightModeReset() {
	nightModeOn.Store(false)
	displayTuneSoftSync(appConfig)
}

// batteryTimeLeftText is the compact time left (or time to full) beside the
// battery percentage: "4h 10m", "40m to full", "~3h". Empty when unknown.
func batteryTimeLeftText() string {
	if !statusBatteryTimeShown() {
		return ""
	}
	s := strings.TrimSpace(batteryETAShortCached())
	if s == "" {
		return ""
	}
	s = strings.TrimSpace(strings.TrimSuffix(s, " left"))
	return s
}
