package main

// wakeramp.go — gentle wake brightness ramp (ROADMAP_LOG.md, NextUI).
//
// When the screen wakes from the screensaver's dark panel or from sleep, the
// TrimUI backlight is switched back on by devpower.go's backlightOn. Instead
// of jumping straight to the user's level, the backlight starts low and eases
// up to the same raw level over wakeRampDuration. The fade runs on the frame
// loop (wakeRampTick, called from brightnessFrameTick) and writes the raw
// backlight level directly to the backend the light was switched off through
// (/dev/disp or sysfs). The user's brightness cache is not touched: when the
// fade ends the panel is at the same level as before.
//
// Settings → Display → Gentle wake switches it off (Custom key
// "wakeBrightnessRamp", on by default). A brightness change from the card,
// Quick Settings or a hardware key cancels the fade and the new level wins at
// once.

import (
	"math"
	"sync"
	"time"
)

const (
	// wakeRampKey is the Custom switch behind Settings → Display → Gentle wake.
	wakeRampKey = "wakeBrightnessRamp"

	// wakeRampDuration is how long the panel takes to ease from the low start
	// level up to the saved level.
	wakeRampDuration = 320 * time.Millisecond
	// wakeRampStartPct is where the fade starts, as a percentage of the target
	// raw level: low enough to feel gentle, bright enough to see at once.
	wakeRampStartPct = 25
)

type wakeRampState struct {
	mu      sync.Mutex
	active  bool
	gen     int
	sysfs   bool
	from    int
	to      int
	last    int
	started time.Time
}

var wakeRamp wakeRampState

// wakeRampNow and wakeRampWrite are variables so the tests can drive the fade
// without a clock or real hardware.
var (
	wakeRampNow   = time.Now
	wakeRampWrite = func(sysfs bool, raw int) error {
		if sysfs {
			return sysfsSetBacklightRaw(raw)
		}
		return dispSetBrightnessRaw(raw)
	}
)

func init() {
	Cleanup = append(Cleanup, wakeRampFinishNow)
}

// wakeRampEnabled reads the Custom switch. Missing means on: the fade is the
// behaviour, not an opt-in extra.
func wakeRampEnabled(c *Config) bool {
	if c == nil {
		return true
	}
	return customBool(c.Variables.Custom, wakeRampKey, true)
}

// wakeRampRow is Settings → Display → Gentle wake, on the handheld only (the
// fade belongs to the backlight devpower.go switches off and on).
func wakeRampRow() setRow {
	return setRow{
		ID: "wakeBrightnessRamp", Label: "Gentle wake", Kind: setKindToggle, Quiet: true,
		Detail:  setStatic("Fade the backlight up from a low level when the screen wakes"),
		Visible: func(*Config) bool { return backlightSupported() },
		Get:     wakeRampEnabled,
		Set: func(c *Config, on bool) {
			setStoreBool(c, wakeRampKey, on)
		},
	}
}

// wakeRampStartRaw is the raw level the fade starts from: a quarter of the
// target, at least 1, and never the target itself (targets of 0 or 1 do not
// ramp). Pure.
func wakeRampStartRaw(target int) int {
	if target <= 1 {
		return 0
	}
	start := target * wakeRampStartPct / 100
	if start < 1 {
		start = 1
	}
	if start >= target {
		start = target - 1
	}
	return start
}

// wakeRampRaw is the raw level for progress t in [0,1]: a cubic ease-out, so
// the panel brightens quickly at first and settles softly at the saved level.
// Pure.
func wakeRampRaw(start, target int, t float64) int {
	if t <= 0 {
		return start
	}
	if t >= 1 {
		return target
	}
	e := 1 - math.Pow(1-t, 3)
	v := float64(start) + (float64(target)-float64(start))*e
	raw := int(math.Round(v))
	if start < target {
		if raw < start {
			raw = start
		}
		if raw > target {
			raw = target
		}
	} else {
		if raw > start {
			raw = start
		}
		if raw < target {
			raw = target
		}
	}
	return raw
}

// wakeRampTargetRaw is the level the fade eases up to: the light's level as the
// wake found it (known when the switch-off kept it, else read back from the
// panel). 0 means there is no level to ramp to. Any goroutine.
func wakeRampTargetRaw(sysfs bool, known int) int {
	if sysfs {
		if raw, _, err := sysfsBacklightRaw(); err == nil && raw > 1 {
			return raw
		}
		return 0
	}
	if known > 1 {
		return known
	}
	if raw, err := dispBrightnessRaw(); err == nil && raw > 1 {
		return raw
	}
	return 0
}

// wakeRampBegin starts the fade for a wake that switched the light on through
// sysfs (or /dev/disp) with the panel at target. It writes the low start level
// at once; wakeRampTick eases it up on the frame loop. Any goroutine.
func wakeRampBegin(sysfs bool, target int) {
	if !wakeRampEnabled(appConfig) || target <= 1 {
		wakeRampCancel()
		return
	}
	from := wakeRampStartRaw(target)
	if from <= 0 || from >= target {
		wakeRampCancel()
		return
	}
	wakeRamp.mu.Lock()
	wakeRamp.active = true
	wakeRamp.gen++
	gen := wakeRamp.gen
	wakeRamp.sysfs, wakeRamp.from, wakeRamp.to = sysfs, from, target
	wakeRamp.last = from
	wakeRamp.started = wakeRampNow()
	wakeRamp.mu.Unlock()
	if err := wakeRampWrite(sysfs, from); err != nil {
		logDebug("backlight", "wake fade could not start at raw %d: %v", from, err)
		wakeRamp.mu.Lock()
		if wakeRamp.active && wakeRamp.gen == gen {
			wakeRamp.active = false
		}
		wakeRamp.mu.Unlock()
	}
}

// wakeRampTick advances an active fade; the main loop's brightnessFrameTick
// calls it on the main thread. It writes only a level that changed, and clears
// the fade once the target is reached. A write error ends the fade.
func wakeRampTick() {
	if !wakeRampActive() {
		return
	}
	now := wakeRampNow()
	wakeRamp.mu.Lock()
	if !wakeRamp.active {
		wakeRamp.mu.Unlock()
		return
	}
	gen := wakeRamp.gen
	sysfs, from, to, started, last := wakeRamp.sysfs, wakeRamp.from, wakeRamp.to, wakeRamp.started, wakeRamp.last
	wakeRamp.mu.Unlock()
	t := 1.0
	if wakeRampDuration > 0 {
		t = float64(now.Sub(started)) / float64(wakeRampDuration)
	}
	raw := wakeRampRaw(from, to, t)
	done := t >= 1
	if raw != last {
		if err := wakeRampWrite(sysfs, raw); err != nil {
			logDebug("backlight", "wake fade stopped at raw %d: %v", raw, err)
			wakeRamp.mu.Lock()
			if wakeRamp.gen == gen {
				wakeRamp.active = false
			}
			wakeRamp.mu.Unlock()
			return
		}
	}
	wakeRamp.mu.Lock()
	if wakeRamp.gen == gen {
		wakeRamp.last = raw
		if done {
			wakeRamp.active = false
		}
	}
	wakeRamp.mu.Unlock()
}

// wakeRampCancel stops a fade without writing anything more: the light is
// going off again, or a brightness change is on its way.
func wakeRampCancel() {
	wakeRamp.mu.Lock()
	wakeRamp.active = false
	wakeRamp.gen++
	wakeRamp.mu.Unlock()
}

// wakeRampActive reports whether a fade is running.
func wakeRampActive() bool {
	wakeRamp.mu.Lock()
	defer wakeRamp.mu.Unlock()
	return wakeRamp.active
}

// wakeRampFinishNow ends a running fade at its target level at once: the exit
// path must not leave the panel half-way up the fade.
func wakeRampFinishNow() {
	wakeRamp.mu.Lock()
	if !wakeRamp.active {
		wakeRamp.mu.Unlock()
		return
	}
	sysfs, to := wakeRamp.sysfs, wakeRamp.to
	wakeRamp.active = false
	wakeRamp.gen++
	wakeRamp.mu.Unlock()
	if err := wakeRampWrite(sysfs, to); err != nil {
		logDebug("backlight", "wake fade could not finish at raw %d: %v", to, err)
	}
}
