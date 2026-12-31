package main

// fnswitch_test.go — the FN switch: what a stored held-state means, the stock
// Fnkey setting's multi-selection, and the on/off card (fnhud.go) that stands
// in for the stock OSD pop-up.

import (
	"strings"
	"testing"
	"time"
)

func fnSwitchTestHardware(t *testing.T, pos int) {
	t.Helper()
	prevProbe, prevRead, prevApp := fnSwitchHardwareProbe, fnSwitchReadSwitch, appConfig
	fnSwitchHardwareProbe = func() bool { return true }
	fnSwitchReadSwitch = func() (int, bool) { return pos, true }
	t.Cleanup(func() {
		fnSwitchHardwareProbe, fnSwitchReadSwitch, appConfig = prevProbe, prevRead, prevApp
	})
}

// TestFNSwitchHeldStateRoundTrip keeps what an undo needs across a restart: a
// mixed multi-selection is written as ';'-separated entries and read back with
// its level, its radios and its boost mode intact.
func TestFNSwitchHeldStateRoundTrip(t *testing.T) {
	held := fnSwitchHeldState{
		actions:    []string{fnSwitchPerf, fnSwitchMute, fnSwitchAirplane},
		muteFrom:   35,
		radiosHave: true,
		radios:     fnSwitchRadios{wifi: true},
		perfFrom:   cpuBoostAuto,
	}
	raw := held.String()
	if !strings.Contains(raw, "mute:35") || !strings.Contains(raw, "airplane:wifi") || !strings.Contains(raw, "perf:auto") {
		t.Fatalf("stored form: %q", raw)
	}
	back := fnSwitchParseHeld(raw)
	if !fnSwitchSameSet(back.actions, held.actions) || back.muteFrom != 35 || !back.radiosHave ||
		back.radios.already || !back.radios.wifi || back.radios.bt || back.perfFrom != cpuBoostAuto {
		t.Fatalf("round trip: %+v (from %q)", back, raw)
	}

	// An earlier build's single entry, and the bare airplane reading stored
	// before a snapshot was taken, still parse.
	if h := fnSwitchParseHeld("mute:20"); !fnSwitchSameSet(h.actions, []string{fnSwitchMute}) || h.muteFrom != 20 {
		t.Errorf("single entry: %+v", h)
	}
	if h := fnSwitchParseHeld("airplane"); !h.radiosHave || !h.radios.wifi || !h.radios.bt {
		t.Errorf("bare airplane: %+v", h)
	}
	if h := fnSwitchParseHeld("mute:900;perf:fast;lights"); h.muteFrom != 0 || h.perfFrom != "" || !fnSwitchContains(h.actions, fnSwitchLights) {
		t.Errorf("impossible values must be dropped, not trusted: %+v", h)
	}
	if h := fnSwitchParseHeld(""); len(h.actions) != 0 {
		t.Errorf("empty: %+v", h)
	}
}

// TestFNSwitchFastAndNight covers the fast and night switch jobs: Fast forward
// in a game and Night mode's warm screen, plus their held-state bookkeeping.
func TestFNSwitchFastAndNight(t *testing.T) {
	fnSwitchTestHardware(t, 0)
	cfg := cursorTestConfig(map[string]interface{}{})
	prevHeld, prevLoaded := fnSwitch.held, fnSwitch.loaded
	t.Cleanup(func() {
		fnSwitch.held, fnSwitch.loaded = prevHeld, prevLoaded
		fnSwitch.held.fastOn = false
		nightModeReset()
	})
	fnSwitch.held = fnSwitchHeldState{}
	fnSwitch.loaded = true

	opts := map[string]bool{}
	for _, o := range fnSwitchSheetOptions(cfg) {
		opts[o.Value] = true
	}
	if !opts[fnSwitchFast] || !opts[fnSwitchNight] {
		t.Fatalf("sheet options miss fast/night: %v", opts)
	}
	if !fnSwitchIsAction(fnSwitchFast) || !fnSwitchIsAction(fnSwitchNight) {
		t.Fatal("fast and night must be switch actions")
	}
	if got := fnSwitchActionLabel(fnSwitchFast); got != "Fast forward" {
		t.Fatalf("fast label: %q", got)
	}
	if got := fnSwitchActionLabel(fnSwitchNight); got != "Night mode" {
		t.Fatalf("night label: %q", got)
	}

	if h := fnSwitchParseHeld("fast:1"); !fnSwitchContains(h.actions, fnSwitchFast) || !h.fastOn {
		t.Fatalf("fast:1 parse: %+v", h)
	}
	if h := fnSwitchParseHeld("fast"); !fnSwitchContains(h.actions, fnSwitchFast) || h.fastOn {
		t.Fatalf("bare fast parse: %+v", h)
	}
	if raw := (fnSwitchHeldState{actions: []string{fnSwitchFast}, fastOn: true}).String(); raw != "fast:1" {
		t.Fatalf("fast stored form: %q", raw)
	}

	fnSwitchEngage(cfg, fnSwitchNight, false)
	if !nightModeActive() || !fnSwitchContains(fnSwitch.held.actions, fnSwitchNight) {
		t.Fatal("sliding Night mode on did not turn the warm screen on")
	}
	fnSwitchRelease(cfg, fnSwitchNight, false)
	if nightModeActive() || fnSwitchContains(fnSwitch.held.actions, fnSwitchNight) {
		t.Fatal("sliding Night mode back did not restore the picture")
	}

	// Fast forward with no game running is harmless and holds no state.
	fnSwitchEngage(cfg, fnSwitchFast, false)
	if fnSwitch.held.fastOn {
		t.Fatal("fast forward claimed state with no game running")
	}
	fnSwitchRelease(cfg, fnSwitchFast, false)
	if fnSwitchContains(fnSwitch.held.actions, fnSwitchFast) {
		t.Fatal("fast forward stayed held after release")
	}
}

// TestFNSwitchPerfPinsTheHubBoost pins the stock CPU mode's live effect: while
// the switch holds CPU performance the menus' boost stays pinned (uiboost.go),
// not only the next game's CPU boost.
func TestFNSwitchPerfPinsTheHubBoost(t *testing.T) {
	fnSwitchTestHardware(t, 0)
	cfg := cursorTestConfig(map[string]interface{}{
		fnSwitchModesKey: fnSwitchPerf,
		fnSwitchAtKey:    "1",
	})
	prevHeld, prevLoaded := fnSwitch.held, fnSwitch.loaded
	prevFnPinned := uiBoostFnPinned.Load()
	t.Cleanup(func() {
		fnSwitch.held, fnSwitch.loaded = prevHeld, prevLoaded
		uiBoostFnPinned.Store(prevFnPinned)
	})
	fnSwitch.held = fnSwitchHeldState{}
	fnSwitch.loaded = true

	if fnSwitchBoostHeld() {
		t.Fatal("the hub boost is pinned before the switch is slid")
	}
	fnSwitchEngage(cfg, fnSwitchPerf, false)
	if !fnSwitchBoostHeld() {
		t.Fatal("sliding CPU performance on did not pin the hub boost")
	}
	if got := cpuBoostMode(cfg); got != cpuBoostAlways {
		t.Fatalf("the game CPU boost is %q, want always", got)
	}

	fnSwitchRelease(cfg, fnSwitchPerf, false)
	if fnSwitchBoostHeld() {
		t.Fatal("sliding CPU performance back left the hub boost pinned")
	}
	if got := cpuBoostMode(cfg); got != cpuBoostAuto {
		t.Fatalf("the game CPU boost is %q after release, want auto", got)
	}

	fnSwitchHardwareProbe = func() bool { return false }
	if fnSwitchBoostHeld() {
		t.Fatal("a board without the switch claimed the hub boost")
	}
}

// TestFNSwitchPickedActionsReadsBothForms is the migration: the old single
// pick still runs, a newer list wins over it, and a function with no "on"
// reading is not run (a config from another handheld must not mute this one).
func TestFNSwitchPickedActionsReadsBothForms(t *testing.T) {
	legacy := cursorTestConfig(map[string]interface{}{
		fnSwitchModeKey: fnSwitchAirplane,
		fnSwitchAtKey:   "0",
	})
	if got := fnSwitchActionsOf(legacy); !fnSwitchSameSet(got, []string{fnSwitchAirplane}) {
		t.Errorf("old single pick: %v", got)
	}
	if got := fnSwitchActionsOf(cursorTestConfig(map[string]interface{}{fnSwitchModeKey: fnSwitchMute})); len(got) != 0 {
		t.Errorf("a function with no 'on' reading must not run: %v", got)
	}

	multi := cursorTestConfig(map[string]interface{}{
		fnSwitchModeKey:  fnSwitchMute, // the old key follows the first function
		fnSwitchModesKey: "mute,lights",
		fnSwitchAtKey:    "0",
	})
	if got := fnSwitchActionsOf(multi); !fnSwitchSameSet(got, []string{fnSwitchMute, fnSwitchLights}) {
		t.Errorf("multi-selection: %v", got)
	}
	if got := fnSwitchPickedActions(multi); !fnSwitchSameSet(got, []string{fnSwitchMute, fnSwitchLights}) {
		t.Errorf("picked: %v", got)
	}
	multi.Variables.Custom[fnSwitchModesKey] = "mute,nonsense"
	if got := fnSwitchPickedActions(multi); !fnSwitchSameSet(got, []string{fnSwitchMute}) {
		t.Errorf("an unknown name must be ignored: %v", got)
	}

	// The notification's label names every function; the stored list is kept
	// in the stock order (perf, mute, lights, airplane), so the card reads the
	// same way every time.
	if got := fnSwitchActionsLabel([]string{fnSwitchMute, fnSwitchAirplane}); got != "Mute + Airplane mode" {
		t.Errorf("label: %q", got)
	}
	if got := fnSwitchAddUnique([]string{fnSwitchAirplane}, fnSwitchMute); !fnSwitchSameSet(got, []string{fnSwitchMute, fnSwitchAirplane}) {
		t.Errorf("stored order: %v", got)
	}
}

// TestFNSwitchSetActionCalibratesAndToggles is the setting the stock Fnkey
// editor has (firmware 1.0.3): several functions at once. The first pick on a
// device also stores the switch's "on" reading, the position now being off.
func TestFNSwitchSetActionCalibratesAndToggles(t *testing.T) {
	clearToastAfterTest(t)
	fnSwitchTestHardware(t, 0)
	cfg := cursorTestConfig(nil)

	fnSwitchSetAction(cfg, fnSwitchPerf, true)
	if !fnSwitchHasAction(cfg, fnSwitchPerf) {
		t.Fatalf("perf not stored: %v", cfg.Variables.Custom)
	}
	if at, _ := customString(cfg.Variables.Custom, fnSwitchAtKey); at != "1" {
		t.Errorf("the position now (0) is off, so the other is on: %q", at)
	}
	if raw, _ := customString(cfg.Variables.Custom, fnSwitchModesKey); raw != fnSwitchPerf {
		t.Errorf("modes: %q", raw)
	}
	if raw, _ := customString(cfg.Variables.Custom, fnSwitchModeKey); raw != fnSwitchPerf {
		t.Errorf("the old single key follows the first function: %q", raw)
	}

	// A second function joins it, the stock editor's multi-selection.
	fnSwitchSetAction(cfg, fnSwitchAirplane, true)
	if raw, _ := customString(cfg.Variables.Custom, fnSwitchModesKey); raw != "perf,airplane" {
		t.Errorf("modes after the second pick: %q", raw)
	}
	if got := fnSwitchActionsOf(cfg); !fnSwitchSameSet(got, []string{fnSwitchPerf, fnSwitchAirplane}) {
		t.Errorf("running functions: %v", got)
	}

	fnSwitchSetAction(cfg, fnSwitchPerf, false)
	if fnSwitchHasAction(cfg, fnSwitchPerf) || !fnSwitchHasAction(cfg, fnSwitchAirplane) {
		t.Errorf("taking one out must leave the other: %v", cfg.Variables.Custom)
	}
	if raw, _ := customString(cfg.Variables.Custom, fnSwitchModesKey); raw != fnSwitchAirplane {
		t.Errorf("modes after removing one: %q", raw)
	}
}

// TestFNSwitchNotificationOnEveryMove is the card the stock OSD pop-up leaves
// behind: every settled move raises JukaHub's own, on and off, naming what the
// switch runs now.
func TestFNSwitchNotificationOnEveryMove(t *testing.T) {
	fnSwitchTestHardware(t, 0)
	cfg := cursorTestConfig(map[string]interface{}{
		fnSwitchModesKey: fnSwitchPerf,
		fnSwitchAtKey:    "1",
	})
	appConfig = cfg

	prevClock := fnHUDClock
	base := time.Unix(1700000000, 0)
	fnHUDClock = func() time.Time { return base }
	prevPos, prevOnAt, prevMode, prevHeld, prevFirst, prevShown := fnSwitch.pos.Load(), fnSwitch.onAt, fnSwitch.mode, fnSwitch.held, fnSwitch.decided, fnSwitch.shownPos
	prevLoaded := fnSwitch.loaded
	t.Cleanup(func() {
		fnHUDClock = prevClock
		fnHUDClear()
		fnSwitch.pos.Store(prevPos)
		fnSwitch.onAt, fnSwitch.mode, fnSwitch.held = prevOnAt, prevMode, prevHeld
		fnSwitch.decided, fnSwitch.shownPos, fnSwitch.loaded = prevFirst, prevShown, prevLoaded
	})
	fnHUDClear()
	fnSwitch.loaded = true // the held state is the zero value here on purpose
	fnSwitch.decided = true
	fnSwitch.pos.Store(0)
	fnSwitch.shownPos = 0

	// A settled reading in the position the config calls off: no card.
	fnSwitch.tickAt = time.Time{}
	fnSwitchTick(cfg, false)
	if fnHUDVisible() {
		t.Fatal("a switch that has not moved must not raise the card")
	}

	// Slid: the card says on, and names the function it runs.
	fnSwitch.pos.Store(1)
	fnSwitch.tickAt = time.Time{}
	fnSwitchTick(cfg, false)
	if !fnHUDVisible() || !fnHUDState.on || !strings.Contains(fnHUDState.label, "CPU performance") {
		t.Fatalf("on: visible=%v state=%+v", fnHUDVisible(), fnHUDState)
	}

	// Slid back: it says off, even though the setting still picks a function.
	fnSwitch.pos.Store(0)
	fnSwitch.tickAt = time.Time{}
	fnSwitchTick(cfg, false)
	if !fnHUDVisible() || fnHUDState.on || fnHUDState.label != "" {
		t.Fatalf("off: visible=%v state=%+v", fnHUDVisible(), fnHUDState)
	}

	// And it goes away by itself.
	base = base.Add(fnHUDHold + time.Millisecond)
	if fnHUDVisible() {
		t.Fatal("the card must not linger like the stock one")
	}
}
