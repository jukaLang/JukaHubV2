package main

// fnswitch.go — what the Smart Pro's FN switch does: the stock Fnkey setting's
// multi-selection — CPU performance, mute, stick lights off, airplane mode —
// plus Travel lock.
//
// The switch was Travel lock's alone (travellock.go). Settings → Power &
// battery → "Fn key setting" is now TrimUI's own Fnkey setting, whose 1.0.3
// editor selects several functions at once; A opens a set sheet in which the
// functions are checked, and each checked one runs while the switch is slid:
//
//   - CPU performance: the game CPU boost set to always while slid, and
//     JukaHub's menus held at the fast clock (uiboost.go); the game mode it
//     had is put back when slid back (cpuboost.go).
//   - Mute: slid, the speaker goes to 0 through the header speaker's own path
//     (volumectl.go); slid back, the level it had comes back.
//   - Stick lights off: the lights go dark, over games too, and come back to
//     the user's mode (ledsilky.go).
//   - Airplane mode: Wi-Fi and Bluetooth off; slid back, exactly the radios
//     that were on come back (one the user had off stays off).
//   - Travel lock: travellock.go, unchanged — its setting, its calibration and
//     its boot hook. It is exclusive: checking it clears the others, and
//     checking one of them turns it off (which takes the boot hook off the
//     card). A config with Travel lock on reads as this choice.
//
// Calibration. Which reading of the pin is which side is not documented, so
// this does what Travel lock does: the first function checked stores the
// position the switch is in right then as "off" (the device is in use as it
// is) and the other as "on" (fnSwitchAtKey). A device whose config carries the
// setting but no reading gets one on the reader's first refresh. That also
// makes it fail safe: a pin that is not a switch never changes, so it never
// mutes anything.
//
// The notification. Every settled move of the switch raises JukaHub's own
// card — "FN on · Mute + Stick lights off", or "FN off" — whatever the setting
// is, even with nothing checked (fnhud.go). It is drawn rather than left to
// the stock OSD, whose pop-up belongs to the firmware's own layer and can
// linger; this one takes itself away.
//
// Set, not toggled. The switch's position decides: "on" mutes, darkens or
// blocks only what is not so already, "off" undoes only what the switch did
// (fnSwitchHeldKey keeps that across a restart: the level it muted from, the
// radios it blocked). A start with the switch on applies the action again (a
// reboot brings the radios back); a start with it off undoes what an earlier
// run left. An unchanged switch never mutes or unmutes by itself.
//
// The reader. A goroutine reads the pin every 250 ms with Travel lock's reader
// (travelLockReadSwitch), armed whenever the board has the pin, and believes a
// new position once two readings agree. The main loop applies it
// (fnSwitchTick, from powerKeyTick: every frame, and every parked iteration
// while a game owns the screen), so the switch works in games too; toasts only
// when JukaHub has the screen. Only on the boards Travel lock supports
// (travelLockHardware) is the switch JukaHub's; on the other TrimUI handhelds
// the firmware reads it and runs its own Fnkey setting, so the row is shown,
// disabled, and names that screen. The Brick's F1/F2 keys are frontkeys*.go's,
// not this switch.

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// fnSwitchModeKey is the old single-choice setting: one of the fnSwitch*
	// modes below. It is still read, so a config saved by an earlier build
	// keeps running the function it picked; a pick writes fnSwitchModesKey.
	// Travel lock is read from travelLockKey, its own setting.
	fnSwitchModeKey = "fnSwitchMode"
	// fnSwitchModesKey is the stock-style multi-selection: the functions the
	// switch runs, comma separated (fnSwitchIsAction's values). TrimUI's own
	// Fnkey setting is a multi-selection too (its 1.0.3 notes: "Fn key editor.
	// multi-selection for cpu mode/LED/Silent/…"), so several can be on.
	fnSwitchModesKey = "fnSwitchModes"
	// fnSwitchAtKey is the reading that means "on", "0" or "1", stored when
	// a function is picked (or the first time JukaHub sees the switch).
	// Bookkeeping (cfgdocRuntimeKeys): another device's switch may read the
	// other way round.
	fnSwitchAtKey = "fnSwitchAt"
	// fnSwitchHeldKey is what the switch holds now: one entry per function,
	// separated by ';'. An entry is "mute:<level>" (the level it muted from),
	// "lights", "airplane:<radios>" (fnSwitchRadios.String) or "perf:<mode>"
	// (the CPU boost mode it replaced), and "" for nothing. A single entry
	// with no ';' is an earlier build's value and parses the same way.
	// Bookkeeping too.
	fnSwitchHeldKey = "fnSwitchHeld"

	fnSwitchNothing  = "off"
	fnSwitchTravel   = "travel"
	fnSwitchMute     = "mute"
	fnSwitchLights   = "lights"
	fnSwitchAirplane = "airplane"
	// fnSwitchPerf is the stock editor's "CPU Performance Mode": the CPU boost
	// in games set to always while the switch is slid (cpuboost.go).
	fnSwitchPerf = "perf"
	// fnSwitchFast is Fast forward: while slid, a RetroArch game runs at fast
	// speed (gamehotkeys.go); slid back, normal speed.
	fnSwitchFast = "fast"
	// fnSwitchNight is Night mode: a warmer screen while slid (nightmode.go).
	fnSwitchNight = "night"

	// fnSwitchPoll is the reader's pace while an action is picked,
	// fnSwitchIdlePoll its check for one while none is.
	fnSwitchPoll     = 250 * time.Millisecond
	fnSwitchIdlePoll = 2 * time.Second
	// fnSwitchTickEvery throttles the main loop's part; fnSwitchConfigEvery is
	// how often it reads the setting again (a pick refreshes it at once).
	fnSwitchTickEvery   = 100 * time.Millisecond
	fnSwitchConfigEvery = 500 * time.Millisecond
)

// fnSwitch is the switch's live state.
var fnSwitch struct {
	// pos is the settled reading, -1 before there is one; the reader writes
	// it. armed tells the reader to read.
	pos   atomic.Int32
	armed atomic.Bool
	start sync.Once

	// The rest belongs to the main thread.
	tickAt   time.Time
	configAt time.Time
	mode     []string          // fnSwitchActionsOf as last read
	onAt     int32             // the "on" reading, -1 when none is stored
	held     fnSwitchHeldState // what the switch holds now, per function
	loaded   bool              // held was read from the config
	decided  bool              // the first decision since start has run
	shownPos int32             // the position the notification last showed
	// calibrated notes the first refresh stored the switch's "on" reading
	// (a device that never picked a function still needs one to be shown).
	calibrated bool
}

// fnSwitchRadios is what the radios were before the switch blocked them:
// already, Airplane mode was on; else whether Wi-Fi and Bluetooth were on (a
// reading that failed counts as on, so slid back never leaves one off that
// might have been on).
type fnSwitchRadios struct {
	already  bool
	wifi, bt bool
}

// String is the form fnSwitchHeldKey keeps: "was", or "wifi", "bt", "wifi,bt"
// or "" for none.
func (r fnSwitchRadios) String() string {
	if r.already {
		return "was"
	}
	var parts []string
	if r.wifi {
		parts = append(parts, "wifi")
	}
	if r.bt {
		parts = append(parts, "bt")
	}
	return strings.Join(parts, ",")
}

// fnSwitchRadio is Airplane mode's snapshot, shared by the radio workers and
// the main thread. save is set when a worker changed it, for the main thread
// to store.
var fnSwitchRadio struct {
	mu   sync.Mutex
	snap fnSwitchRadios
	have bool
	save bool
}

// fnSwitchRadioSeq is the newest Airplane mode request: a worker whose request
// is no longer the newest leaves the radios to the newer one.
var fnSwitchRadioSeq atomic.Uint64

func init() { fnSwitch.pos.Store(-1); fnSwitch.shownPos = -1 }

// fnSwitchHardwareProbe is the board test; tests replace it.
var fnSwitchHardwareProbe = func() bool { return travelLockHardware() }

// fnSwitchReadSwitch reads the pin; tests replace it.
var fnSwitchReadSwitch = func() (int, bool) { return travelLockReadSwitch() }

// fnSwitchHardware reports a board whose FN switch JukaHub can read. On the
// other TrimUI handhelds the firmware reads the switch and runs TrimUI's own
// Fnkey setting, so JukaHub shows that setting's name instead of driving it.
func fnSwitchHardware() bool { return fnSwitchHardwareProbe() }

// fnSwitchBoostHeld reports the CPU performance function held by the switch
// now: the menus' pinned boost follows it (uiboost.go). Main thread, like the
// held state it reads.
func fnSwitchBoostHeld() bool {
	return fnSwitchHardware() && fnSwitchContains(fnSwitch.held.actions, fnSwitchPerf)
}

// fnSwitchActionOrder is the order the functions are listed and stored in:
// the stock editor's own order (CPU mode, LED, Silent), then the two JukaHub
// adds (airplane mode, travel lock is a row of its own).
func fnSwitchSortKey(action string) int {
	switch action {
	case fnSwitchPerf:
		return 0
	case fnSwitchMute:
		return 1
	case fnSwitchLights:
		return 2
	case fnSwitchAirplane:
		return 3
	case fnSwitchFast:
		return 4
	case fnSwitchNight:
		return 5
	case fnSwitchTravel:
		return 6
	}
	return 7
}

func fnSwitchContains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// fnSwitchAddUnique appends want, keeping fnSwitchSortKey's order.
func fnSwitchAddUnique(list []string, want string) []string {
	if fnSwitchContains(list, want) {
		return list
	}
	out := append(append([]string(nil), list...), want)
	for i := len(out) - 1; i > 0; i-- {
		if fnSwitchSortKey(out[i-1]) > fnSwitchSortKey(out[i]) {
			out[i-1], out[i] = out[i], out[i-1]
		}
	}
	return out
}

func fnSwitchRemove(list []string, unwanted string) []string {
	out := list[:0]
	for _, v := range list {
		if v != unwanted {
			out = append(out, v)
		}
	}
	return out
}

func fnSwitchSameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for _, v := range a {
		if !fnSwitchContains(b, v) {
			return false
		}
	}
	return true
}

// fnSwitchActionLabel names one function in the words the settings and the
// notification use.
func fnSwitchActionLabel(action string) string {
	switch action {
	case fnSwitchPerf:
		return "CPU performance"
	case fnSwitchMute:
		return "Mute"
	case fnSwitchLights:
		return "Stick lights off"
	case fnSwitchAirplane:
		return "Airplane mode"
	case fnSwitchFast:
		return "Fast forward"
	case fnSwitchNight:
		return "Night mode"
	case fnSwitchTravel:
		return "Travel lock"
	}
	return "Nothing"
}

// fnSwitchActionsLabel names a set: "Mute + Stick lights off".
func fnSwitchActionsLabel(actions []string) string {
	if len(actions) == 0 {
		return "Nothing"
	}
	parts := make([]string, 0, len(actions))
	for _, a := range actions {
		parts = append(parts, fnSwitchActionLabel(a))
	}
	return strings.Join(parts, " + ")
}

// ── The setting ────────────────────────────────────────────────────────────

// fnSwitchIsAction reports whether mode is one of this file's actions (not
// Nothing, not Travel lock).
func fnSwitchIsAction(mode string) bool {
	return mode == fnSwitchPerf || mode == fnSwitchMute || mode == fnSwitchLights || mode == fnSwitchAirplane ||
		mode == fnSwitchFast || mode == fnSwitchNight
}

// fnSwitchIsActionSet reports a set with at least one action in it (Travel
// lock is not one: travellock.go owns it).
func fnSwitchIsActionSet(actions []string) bool {
	for _, a := range actions {
		if fnSwitchIsAction(a) {
			return true
		}
	}
	return false
}

// fnSwitchOnValue is the stored "on" reading; ok false when there is none.
func fnSwitchOnValue(c *Config) (int, bool) {
	if c == nil {
		return 0, false
	}
	s, ok := customString(c.Variables.Custom, fnSwitchAtKey)
	if !ok {
		return 0, false
	}
	switch strings.TrimSpace(s) {
	case "0":
		return 0, true
	case "1":
		return 1, true
	}
	return 0, false
}

// fnSwitchStoredActions is the multi-selection as stored, without the "is
// there an 'on' reading yet" check: exactly what the user switched on.
func fnSwitchStoredActions(c *Config) []string {
	if c == nil {
		return nil
	}
	raw, _ := customString(c.Variables.Custom, fnSwitchModesKey)
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if m := strings.ToLower(strings.TrimSpace(p)); fnSwitchIsAction(m) {
			out = fnSwitchAddUnique(out, m)
		}
	}
	return out
}

// fnSwitchPickedActions is the multi-selection with the old single pick folded
// in: what the user has switched on, whether or not the switch's "on" reading
// exists yet. Travel lock (on, with its reading stored) is exclusive, because
// it owns the boot hook.
func fnSwitchPickedActions(c *Config) []string {
	if c == nil {
		return nil
	}
	if _, ok := travelLockLockedValue(c); ok && travelLockEnabled(c) {
		return []string{fnSwitchTravel}
	}
	if out := fnSwitchStoredActions(c); len(out) > 0 {
		return out
	}
	raw, _ := customString(c.Variables.Custom, fnSwitchModeKey)
	if m := strings.ToLower(strings.TrimSpace(raw)); fnSwitchIsAction(m) {
		return []string{m}
	}
	return nil
}

// fnSwitchActionsOf is what the switch runs under c. A function needs the
// switch's "on" reading, or it is Nothing here: a config carried from another
// handheld must not mute this one.
func fnSwitchActionsOf(c *Config) []string {
	out := fnSwitchPickedActions(c)
	if len(out) == 0 {
		return nil
	}
	if !fnSwitchContains(out, fnSwitchTravel) {
		if _, ok := fnSwitchOnValue(c); !ok {
			return nil
		}
	}
	return out
}

// fnSwitchModeOf is the first function, for the lines that name one;
// fnSwitchActionsOf is the real answer.
func fnSwitchModeOf(c *Config) string {
	if actions := fnSwitchActionsOf(c); len(actions) > 0 {
		return actions[0]
	}
	return fnSwitchNothing
}

// fnSwitchHasAction reports one function being switched on.
func fnSwitchHasAction(c *Config, action string) bool {
	if action == fnSwitchTravel {
		_, ok := travelLockLockedValue(c)
		return ok && travelLockEnabled(c)
	}
	return fnSwitchContains(fnSwitchStoredActions(c), action)
}

// fnSwitchHeldState is what the switch holds now: one entry per function and
// whatever that function needs to undo itself — the level Mute took the
// speaker from, the radios Airplane mode blocked, the CPU boost mode CPU
// performance replaced. actions keeps fnSwitchSortKey's order, so the stored
// text reads the same every time.
type fnSwitchHeldState struct {
	actions    []string
	muteFrom   int
	radios     fnSwitchRadios
	radiosHave bool
	perfFrom   string
	fastOn     bool // Fast forward was turned on by the switch; slide back turns it off
}

// String is the stored form: "mute:35;lights;airplane:wifi,bt;perf:auto".
func (h fnSwitchHeldState) String() string {
	parts := make([]string, 0, len(h.actions))
	for _, a := range h.actions {
		switch a {
		case fnSwitchMute:
			if h.muteFrom > 0 {
				parts = append(parts, "mute:"+strconv.Itoa(h.muteFrom))
			} else {
				parts = append(parts, fnSwitchMute)
			}
		case fnSwitchAirplane:
			if h.radiosHave {
				parts = append(parts, "airplane:"+h.radios.String())
			} else {
				parts = append(parts, fnSwitchAirplane)
			}
		case fnSwitchPerf:
			if h.perfFrom != "" {
				parts = append(parts, "perf:"+h.perfFrom)
			} else {
				parts = append(parts, fnSwitchPerf)
			}
		case fnSwitchFast:
			if h.fastOn {
				parts = append(parts, "fast:1")
			} else {
				parts = append(parts, fnSwitchFast)
			}
		default:
			parts = append(parts, a)
		}
	}
	return strings.Join(parts, ";")
}

// fnSwitchParseHeld reads fnSwitchHeldKey: the functions held and what each
// needs to undo itself. ';' separates the entries; a single entry with none is
// an earlier build's value and parses the same way. A bare "airplane" (stored
// before the snapshot was taken) counts both radios as on. Pure.
func fnSwitchParseHeld(raw string) fnSwitchHeldState {
	var h fnSwitchHeldState
	for _, entry := range strings.Split(strings.ToLower(strings.TrimSpace(raw)), ";") {
		head, rest, has := strings.Cut(strings.TrimSpace(entry), ":")
		switch head {
		case fnSwitchMute:
			h.actions = fnSwitchAddUnique(h.actions, fnSwitchMute)
			if has {
				if n, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil && n > 0 && n <= 100 {
					h.muteFrom = n
				}
			}
		case fnSwitchLights:
			h.actions = fnSwitchAddUnique(h.actions, fnSwitchLights)
		case fnSwitchAirplane:
			h.actions = fnSwitchAddUnique(h.actions, fnSwitchAirplane)
			h.radiosHave = true
			if !has {
				h.radios = fnSwitchRadios{wifi: true, bt: true}
				continue
			}
			for _, p := range strings.Split(rest, ",") {
				switch strings.TrimSpace(p) {
				case "was":
					h.radios.already = true
				case "wifi":
					h.radios.wifi = true
				case "bt":
					h.radios.bt = true
				}
			}
		case fnSwitchFast:
			h.actions = fnSwitchAddUnique(h.actions, fnSwitchFast)
			if has && strings.TrimSpace(rest) == "1" {
				h.fastOn = true
			}
		case fnSwitchNight:
			h.actions = fnSwitchAddUnique(h.actions, fnSwitchNight)
		case fnSwitchPerf:
			h.actions = fnSwitchAddUnique(h.actions, fnSwitchPerf)
			if has {
				switch m := strings.TrimSpace(rest); m {
				case cpuBoostAuto, cpuBoostAlways, cpuBoostOff:
					h.perfFrom = m
				}
			}
		}
	}
	return h
}

// fnSwitchPersistHeld stores what the switch holds. Main thread.
func fnSwitchPersistHeld(c *Config) {
	if c == nil {
		return
	}
	v := fnSwitch.held.String()
	if c.Variables.Custom == nil {
		c.Variables.Custom = map[string]interface{}{}
	}
	if old, ok := customString(c.Variables.Custom, fnSwitchHeldKey); ok && old == v {
		return
	}
	c.Variables.Custom[fnSwitchHeldKey] = v
	saveUserConfigDebounced(userConfigFromVariables(c))
}

// fnSwitchRefresh reads the setting into fnSwitch's copy and makes sure the
// switch has a calibration: a device that never had a function picked stores
// the position it is in now (the device is in use, so that is the open one),
// so the notification can say on from off. Main thread.
func fnSwitchRefresh(c *Config, now time.Time) {
	fnSwitch.configAt = now
	fnSwitch.mode = fnSwitchActionsOf(c)
	fnSwitch.onAt = -1
	if on, ok := fnSwitchOnValue(c); ok {
		fnSwitch.onAt = int32(on)
		return
	}
	if fnSwitch.calibrated || c == nil {
		return
	}
	pos, ok := fnSwitchReadSwitch()
	if !ok {
		return
	}
	fnSwitch.calibrated = true
	if c.Variables.Custom == nil {
		c.Variables.Custom = map[string]interface{}{}
	}
	c.Variables.Custom[fnSwitchAtKey] = strconv.Itoa(1 - pos)
	saveUserConfigDebounced(userConfigFromVariables(c))
	fnSwitch.onAt = int32(1 - pos)
	logInfo("power", "FN switch: the position now is 'off' (%d); the other is 'on'", pos)
}

// ── The reader ─────────────────────────────────────────────────────────────

// fnSwitchWatch reads the switch while an action is picked: a reading becomes
// the position once two in a row agree (a slide caught half way, or a contact
// bounce, never counts). Its own goroutine, for the whole run; idle it only
// checks the flag.
func fnSwitchWatch() {
	last, same := int32(-1), 0
	for {
		if !fnSwitch.armed.Load() {
			// A reading kept from before would be stale when an action is
			// picked again (a pick stores its own).
			last, same = -1, 0
			fnSwitch.pos.Store(-1)
			time.Sleep(fnSwitchIdlePoll)
			continue
		}
		if pos, ok := travelLockReadSwitch(); ok {
			if int32(pos) == last {
				same++
			} else {
				last, same = int32(pos), 1
			}
			if same >= 2 {
				fnSwitch.pos.Store(last)
			}
		} else {
			same = 0
		}
		time.Sleep(fnSwitchPoll)
	}
}

// ── The main loop's part ───────────────────────────────────────────────────

// fnSwitchTick applies the switch's position: powerKeyTick calls it every
// frame and every parked iteration (a game owns the screen). parked: no
// toasts. Main thread.
func fnSwitchTick(c *Config, parked bool) {
	now := time.Now()
	if !fnSwitch.tickAt.IsZero() && !now.Before(fnSwitch.tickAt) && now.Sub(fnSwitch.tickAt) < fnSwitchTickEvery {
		return
	}
	fnSwitch.tickAt = now
	if c == nil || !fnSwitchHardware() {
		fnSwitch.armed.Store(false)
		return
	}
	if !fnSwitch.loaded {
		fnSwitch.loaded = true
		fnSwitchLoadHeld(c)
	}
	if fnSwitch.configAt.IsZero() || now.Before(fnSwitch.configAt) || now.Sub(fnSwitch.configAt) >= fnSwitchConfigEvery {
		fnSwitchRefresh(c, now)
	}
	fnSwitchStoreRadios(c)
	// The pin is read whenever the board has it, even with nothing picked: the
	// notification has to be able to say what the switch is, and a device that
	// never picked a function still gets a calibration (fnSwitchRefresh).
	fnSwitch.armed.Store(true)
	fnSwitch.start.Do(func() { go fnSwitchWatch() })
	if fnSwitchContains(fnSwitch.held.actions, fnSwitchLights) {
		ledSilkyKeepDark(c, now)
	}
	pos := fnSwitch.pos.Load()
	if pos < 0 {
		return // no settled reading yet: nothing changes
	}
	// Every move of the switch is announced, whatever it is set to: this is
	// the notification the stock OSD would draw, and the one that still shows
	// when nothing is picked (fnhud.go).
	if !parked && !gameScreenSuspended() && !powerSleepActive() &&
		fnSwitch.shownPos >= 0 && pos != fnSwitch.shownPos {
		on := fnSwitch.onAt >= 0 && pos == fnSwitch.onAt
		label := ""
		if on {
			label = fnSwitchActionsLabel(fnSwitch.mode)
		}
		fnHUDShow(on, label)
	}
	fnSwitch.shownPos = pos
	// Travel lock has no action to apply (travellock.go owns it, and its own
	// tick says when it locks); the notification above still ran.
	if !fnSwitchIsActionSet(fnSwitch.mode) {
		return
	}
	var want []string
	if fnSwitch.onAt >= 0 && pos == fnSwitch.onAt {
		want = fnSwitch.mode
	}
	first := !fnSwitch.decided
	fnSwitch.decided = true
	if fnSwitchSameSet(want, fnSwitch.held.actions) {
		if first && len(want) > 0 {
			// A start with the switch on: again, in case what the last run did
			// did not last (a reboot brings the radios back).
			for _, a := range want {
				fnSwitchEngage(c, a, false)
			}
		}
		return
	}
	// Toasts only on JukaHub's own screen, and none for what a start finds.
	say := !first && !parked && !gameScreenSuspended() && !powerSleepActive()
	held := append([]string(nil), fnSwitch.held.actions...)
	for _, a := range held {
		if !fnSwitchContains(want, a) {
			fnSwitchRelease(c, a, say)
		}
	}
	for _, a := range want {
		if !fnSwitchContains(fnSwitch.held.actions, a) {
			fnSwitchEngage(c, a, say)
		}
	}
}

// fnSwitchLoadHeld reads what an earlier run left held. Main thread.
func fnSwitchLoadHeld(c *Config) {
	raw, _ := customString(c.Variables.Custom, fnSwitchHeldKey)
	fnSwitch.held = fnSwitchParseHeld(raw)
	if fnSwitchContains(fnSwitch.held.actions, fnSwitchPerf) {
		// A start with the switch already slid: the menus' boost comes up with
		// the first tick instead of waiting for a press.
		uiBoostPublish(c)
	}
	if fnSwitchContains(fnSwitch.held.actions, fnSwitchAirplane) {
		fnSwitchRadio.mu.Lock()
		fnSwitchRadio.snap, fnSwitchRadio.have = fnSwitch.held.radios, fnSwitch.held.radiosHave
		fnSwitchRadio.mu.Unlock()
	}
}

// fnSwitchStoreRadios stores a snapshot a radio worker took. Main thread.
func fnSwitchStoreRadios(c *Config) {
	fnSwitchRadio.mu.Lock()
	save, snap, have := fnSwitchRadio.save, fnSwitchRadio.snap, fnSwitchRadio.have
	fnSwitchRadio.save = false
	fnSwitchRadio.mu.Unlock()
	if save && fnSwitchContains(fnSwitch.held.actions, fnSwitchAirplane) {
		// The worker took the snapshot: what it blocked is what sliding back
		// must put back, so it is stored with the held state.
		fnSwitch.held.radios, fnSwitch.held.radiosHave = snap, have
		fnSwitchPersistHeld(c)
	}
}

// fnSwitchEngage applies action for the switch slid on. say: toast it. Main
// thread.
func fnSwitchEngage(c *Config, action string, say bool) {
	msg := ""
	switch action {
	case fnSwitchMute:
		if volumeControlAvailable() {
			if lvl := fnSwitchVolumeNow(); lvl > 0 {
				// A level held from before (a restart re-applying the switch)
				// stays the one to put back.
				if fnSwitch.held.muteFrom <= 0 {
					fnSwitch.held.muteFrom = lvl
				}
				volumeSetLevel(c, 0)
			}
		}
		msg = "Muted: slide FN back for sound"
	case fnSwitchLights:
		ledSilkySetDark(c, true)
		msg = "Stick lights off: slide FN back to light them"
	case fnSwitchAirplane:
		fnSwitchRadiosRequest(true)
		msg = "Airplane mode: Wi-Fi and Bluetooth off"
	case fnSwitchPerf:
		// The stock editor's "CPU Performance Mode": the game CPU boost set to
		// always while the switch is slid, and the menus held fast too
		// (uiboost.go), remembering what the boost was.
		if fnSwitch.held.perfFrom == "" {
			fnSwitch.held.perfFrom = cpuBoostMode(c)
		}
		if c != nil {
			if c.Variables.Custom == nil {
				c.Variables.Custom = map[string]interface{}{}
			}
			c.Variables.Custom[cpuBoostKey] = cpuBoostAlways
			saveUserConfigDebounced(userConfigFromVariables(c))
		}
		msg = "CPU performance: boost on"
	case fnSwitchFast:
		if port, fast := fnSwitchGameFast(); port > 0 && !fast {
			gameHotkeysFastToggle(port)
			fnSwitch.held.fastOn = true
			msg = "Fast forward on"
		} else {
			msg = "Fast forward: start a game first"
		}
	case fnSwitchNight:
		nightModeEnter(c, false)
		msg = "Night mode: warmer screen"
	default:
		return
	}
	logInfo("power", "FN switch: %s on", action)
	fnSwitch.held.actions = fnSwitchAddUnique(fnSwitch.held.actions, action)
	fnSwitchPersistHeld(c)
	if action == fnSwitchPerf {
		uiBoostPublish(c)
	}
	if say {
		ShowToast(msg, ToastKindInfo)
	}
}

// fnSwitchRelease undoes one function the switch holds. say: toast it. Main
// thread.
func fnSwitchRelease(c *Config, action string, say bool) {
	msg := ""
	switch action {
	case fnSwitchMute:
		// Only a mute the switch made, and only while it still holds: the
		// level it took the speaker from, kept across a restart.
		if lvl := fnSwitch.held.muteFrom; lvl > 0 && volumeControlAvailable() && fnSwitchVolumeNow() == 0 {
			volumeSetLevel(c, lvl)
		}
		fnSwitch.held.muteFrom = 0
		msg = "Sound on"
	case fnSwitchLights:
		ledSilkySetDark(c, false)
		msg = "Stick lights on"
	case fnSwitchAirplane:
		fnSwitchRadiosRequest(false)
		msg = "Airplane mode off: Wi-Fi and Bluetooth as they were"
	case fnSwitchPerf:
		prev := fnSwitch.held.perfFrom
		if prev == "" {
			prev = cpuBoostAuto
		}
		if c != nil {
			if c.Variables.Custom == nil {
				c.Variables.Custom = map[string]interface{}{}
			}
			c.Variables.Custom[cpuBoostKey] = prev
			saveUserConfigDebounced(userConfigFromVariables(c))
		}
		fnSwitch.held.perfFrom = ""
		msg = "CPU performance: boost back to " + prev
	case fnSwitchFast:
		if fnSwitch.held.fastOn {
			if port, fast := fnSwitchGameFast(); port > 0 && fast {
				gameHotkeysFastToggle(port)
			}
		}
		fnSwitch.held.fastOn = false
		msg = "Fast forward off"
	case fnSwitchNight:
		nightModeLeave(c, false)
		msg = "Night mode off"
	}
	if action != "" {
		logInfo("power", "FN switch: %s off", action)
	}
	fnSwitch.held.actions = fnSwitchRemove(fnSwitch.held.actions, action)
	fnSwitchPersistHeld(c)
	if action == fnSwitchPerf {
		uiBoostPublish(c)
	}
	if say && msg != "" {
		ShowToast(msg, ToastKindInfo)
	}
}

// fnSwitchGameFast reports the running RetroArch game's port and whether fast
// forward is on now; port 0 when no game is running.
func fnSwitchGameFast() (int, bool) {
	retroTransport.Lock()
	defer retroTransport.Unlock()
	if retroTransport.port <= 0 || retroTransport.rom == "" {
		return 0, retroTransport.fast
	}
	return retroTransport.port, retroTransport.fast
}

// fnSwitchVolumeNow is the level as the speaker button knows it: the cache, or
// before the first reading where a step would start (volumeBase).
func fnSwitchVolumeNow() int {
	volumeLevel.mu.Lock()
	pct, known := volumeLevel.pct, volumeLevel.known
	volumeLevel.mu.Unlock()
	if !known {
		return volumeBase()
	}
	return pct
}

// ── Airplane mode ──────────────────────────────────────────────────────────

// fnSwitchRadiosRequest hands the radios to a worker: rfkill, nmcli and
// bluetoothctl take seconds. Main thread.
func fnSwitchRadiosRequest(on bool) {
	seq := fnSwitchRadioSeq.Add(1)
	go fnSwitchRadioRun(seq, on)
}

// fnSwitchRadioRun blocks or brings back the radios for request seq. One radio
// change at a time, Quick Settings' included (qsRadioMu). Slid on, the radios
// are read first unless a snapshot is held already (the switch went on again
// before they were brought back, or a restart found it on); slid off, they
// come back from the snapshot, and without one there is nothing to undo.
func fnSwitchRadioRun(seq uint64, on bool) {
	qsRadioMu.Lock()
	defer qsRadioMu.Unlock()
	if seq != fnSwitchRadioSeq.Load() {
		return // the switch moved again: the newer request runs instead
	}
	fnSwitchRadio.mu.Lock()
	snap, have := fnSwitchRadio.snap, fnSwitchRadio.have
	fnSwitchRadio.mu.Unlock()
	var err error
	switch {
	case on:
		if !have {
			snap = fnSwitchReadRadios()
			fnSwitchRadio.mu.Lock()
			fnSwitchRadio.snap, fnSwitchRadio.have, fnSwitchRadio.save = snap, true, true
			fnSwitchRadio.mu.Unlock()
		}
		err = fnSwitchRadiosOff(snap)
	case have:
		err = fnSwitchRadiosBack(snap)
		fnSwitchRadio.mu.Lock()
		fnSwitchRadio.have, fnSwitchRadio.save = false, true
		fnSwitchRadio.mu.Unlock()
	}
	if err != nil {
		logWarn("power", "FN switch airplane mode: %v", err)
		if !gameScreenSuspended() {
			ShowToast("Airplane mode: "+firstLine(err.Error()), ToastKindWarning)
		}
	}
	tbxPost(fnSwitchRadiosChanged)
}

// fnSwitchReadRadios is the snapshot: Airplane mode already on, else which of
// Wi-Fi and Bluetooth are on (a failed reading counts as on).
func fnSwitchReadRadios() fnSwitchRadios {
	if on, ok := airplaneEnabled(); ok && on {
		return fnSwitchRadios{already: true}
	}
	wifi, wifiOK := wifiEnabled()
	bt, btOK := bluetoothEnabled()
	return fnSwitchRadios{wifi: wifi || !wifiOK, bt: bt || !btOK}
}

// fnSwitchRadiosOff blocks the radios: every one at once where rfkill can
// (Quick Settings' Airplane Mode), else Wi-Fi and Bluetooth one by one.
func fnSwitchRadiosOff(r fnSwitchRadios) error {
	if r.already {
		return nil
	}
	if airplaneBackend() {
		return setAirplaneMode(true)
	}
	var errs []error
	if r.wifi {
		if err := setWifiEnabled(false); err != nil {
			errs = append(errs, err)
		}
	}
	if r.bt {
		if err := setBluetoothEnabled(false); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// fnSwitchRadiosBack puts the radios back as the snapshot had them. rfkill
// lets every radio go at once, so one that was off goes back off, as Quick
// Settings' Airplane Mode does.
func fnSwitchRadiosBack(r fnSwitchRadios) error {
	if r.already {
		return nil // Airplane mode was on before the switch: it stays on
	}
	if airplaneBackend() {
		if err := setAirplaneMode(false); err != nil {
			return err
		}
		if !r.wifi {
			_ = setWifiEnabled(false)
		}
		if !r.bt || btSwitchStillOff() {
			_ = setBluetoothEnabled(false)
		}
		return nil
	}
	var errs []error
	if r.wifi {
		if err := setWifiEnabled(true); err != nil {
			errs = append(errs, err)
		} else {
			wifiKeeperRadioOn() // saved networks join again (wifi_keeper.go)
		}
	}
	if r.bt && !btSwitchStillOff() {
		if err := setBluetoothEnabled(true); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// fnSwitchRadiosChanged has the screens that show the radios read them again.
// Main thread (tbxPost).
func fnSwitchRadiosChanged() {
	if qs.open && len(qs.toggles) > 2 && len(qs.sliders) > 0 {
		qsStartProbe()
	}
	// Home's Wi-Fi tile and the idle screens (home_quicktiles.go).
	saverWifiInvalidate()
}

// ── Settings → Power & battery ─────────────────────────────────────────────

// fnSwitchSettingsRow is Settings → Power & battery → "Fn key setting":
// TrimUI's own Fnkey setting, whose 1.0.3 editor selects several functions at
// once, so A opens a list that stays open while options are checked
// (setSheetOpenSet). It is shown on every TrimUI handheld; where the firmware
// reads the switch itself (everything but the original Smart Pro) the row is
// disabled and names the stock menu, because JukaHub has no pin to drive there.
func fnSwitchSettingsRow() setRow {
	return setRow{
		ID: "fnSwitch", Label: "Fn key setting", Kind: setKindChoice,
		Visible:  func(*Config) bool { return IsTrimuiDevice() },
		Disabled: func(*Config) bool { return !fnSwitchHardware() },
		Detail:   fnSwitchDetail,
		Value: func(c *Config) string {
			if !fnSwitchHardware() {
				return "TrimUI"
			}
			return fnSwitchActionsLabel(fnSwitchPickedActions(c))
		},
		Options:    func(*Config) []setOption { return nil },
		Current:    func(*Config) int { return -1 },
		Sheet:      fnSwitchSheetOptions,
		SheetTitle: "Fn key setting",
		SheetChecked: func(c *Config) map[string]bool {
			out := make(map[string]bool, 4)
			for _, a := range fnSwitchPickedActions(c) {
				out[a] = true
			}
			return out
		},
		SheetToggle: func(c *Config, value string) {
			fnSwitchSetAction(c, value, !fnSwitchHasAction(c, value))
		},
		SheetNote: "Pick one or more, as in TrimUI's Fnkey setting: each runs while FN is slid",
	}
}

// fnSwitchSheetOptions is the editor's list: the stock functions first, then
// the ones JukaHub adds. Mute, Lights off and Travel lock only where the device
// has something for them to drive.
func fnSwitchSheetOptions(c *Config) []setOption {
	out := []setOption{
		{Value: fnSwitchPerf, Label: "CPU performance", Note: "The menus stay fast and the game CPU boost stays on while slid"},
	}
	if volumeControlAvailable() {
		out = append(out, setOption{Value: fnSwitchMute, Label: "Mute", Note: "Speaker muted while slid; slid back, the level it had"})
	}
	if c == nil || ledSettingsAvailable(c) {
		out = append(out, setOption{Value: fnSwitchLights, Label: "Stick lights off", Note: "The lights go dark while slid, in games too"})
	}
	out = append(out, setOption{Value: fnSwitchAirplane, Label: "Airplane mode", Note: "Wi-Fi and Bluetooth off while slid; slid back as they were"})
	out = append(out, setOption{Value: fnSwitchFast, Label: "Fast forward", Note: "In a game: fast-forward while slid; slid back, normal speed"})
	out = append(out, setOption{Value: fnSwitchNight, Label: "Night mode", Note: "A warmer screen while slid; slid back, your picture as it was"})
	if travelLockHardware() {
		out = append(out, setOption{Value: fnSwitchTravel, Label: "Travel lock", Note: "The power button can't turn the device on while slid"})
	}
	return out
}

// fnSwitchDetail is the summary row's second line: what the switch runs, and
// what it holds now. Cheap: drawn every frame.
func fnSwitchDetail(c *Config) string {
	if !fnSwitchHardware() {
		return "Set in TrimUI under App → Fnkey setting; this model's switch is the firmware's"
	}
	picked := fnSwitchPickedActions(c)
	if len(picked) == 0 {
		return "Slide FN for nothing yet: pick one or more functions in this list, as in TrimUI"
	}
	if fnSwitchContains(picked, fnSwitchTravel) {
		return travelLockSettingsRow().Detail(c)
	}
	state := "the switch is back"
	if pos := fnSwitch.pos.Load(); pos >= 0 && fnSwitch.onAt >= 0 && pos == fnSwitch.onAt {
		state = "holding now"
	}
	return fnSwitchActionsLabel(picked) + " when slid · " + state
}

// fnSwitchSetAction switches one function on or off, the stock editor's
// multi-selection. The first pick on a device defines the switch's "on"
// position (the position now is "off": the device is in use), and turning
// Travel lock on clears the other functions, because it owns the boot hook.
// Main thread.
func fnSwitchSetAction(c *Config, action string, on bool) {
	if c == nil {
		return
	}
	if c.Variables.Custom == nil {
		c.Variables.Custom = map[string]interface{}{}
	}
	if action == fnSwitchTravel {
		if !on {
			travelLockSet(c, false)
			fnSwitch.configAt = time.Time{}
			return
		}
		for _, a := range append([]string(nil), fnSwitchStoredActions(c)...) {
			fnSwitchSetAction(c, a, false)
		}
		travelLockSet(c, true)
		if travelLockEnabled(c) {
			c.Variables.Custom[fnSwitchModeKey] = fnSwitchTravel
			saveUserConfigDebounced(userConfigFromVariables(c))
		}
		fnSwitch.configAt = time.Time{}
		return
	}
	if !fnSwitchIsAction(action) {
		return
	}
	if on {
		// A function needs the switch's "on" reading: the first pick stores
		// the position the switch is in now as "off" (fnSwitchAtKey), the way
		// Travel lock always has.
		if _, ok := fnSwitchOnValue(c); !ok {
			pos, ok := fnSwitchReadSwitch()
			if !ok {
				setToast("JukaHub cannot read the FN switch here")
				return
			}
			c.Variables.Custom[fnSwitchAtKey] = strconv.Itoa(1 - pos)
			fnSwitch.onAt = int32(1 - pos)
			fnSwitch.pos.Store(int32(pos))
			fnSwitch.shownPos = int32(pos)
		}
		if travelLockEnabled(c) {
			fnSwitchTravelOff(c)
		}
		list := fnSwitchAddUnique(fnSwitchStoredActions(c), action)
		c.Variables.Custom[fnSwitchModesKey] = strings.Join(list, ",")
	} else {
		list := fnSwitchRemove(fnSwitchStoredActions(c), action)
		c.Variables.Custom[fnSwitchModesKey] = strings.Join(list, ",")
		if fnSwitchContains(fnSwitch.held.actions, action) {
			fnSwitchRelease(c, action, false)
		}
	}
	// The old single-choice key follows the first function, so a build without
	// the multi-selection still runs something sensible.
	if list := fnSwitchStoredActions(c); len(list) > 0 {
		c.Variables.Custom[fnSwitchModeKey] = list[0]
	} else {
		c.Variables.Custom[fnSwitchModeKey] = fnSwitchNothing
	}
	saveUserConfigDebounced(userConfigFromVariables(c))
	fnSwitch.configAt = time.Time{} // read again on the next tick
	if fnSwitchHardware() {
		fnSwitch.armed.Store(true)
		fnSwitch.start.Do(func() { go fnSwitchWatch() })
	}
	setToast(fnSwitchActionLabel(action) + ": " + setOnOff(on))
}

// fnSwitchTravelOff turns Travel lock off quietly (the pick says what the
// switch does now): travelLockSet(false) without its toast. The caller saves.
func fnSwitchTravelOff(c *Config) {
	if !travelLockEnabled(c) {
		return
	}
	c.Variables.Custom[travelLockKey] = boolString(false)
	travelLockNoteConfig(c)
	if err := travelLockRemoveHook(); err != nil {
		logWarn("power", "travel lock: could not remove the boot hook: %v", err)
	}
}
