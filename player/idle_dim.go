package main

// idle_dim.go — Settings → Display → "Dim screen when idle": after the chosen
// time without input on JukaHub's own screens the backlight goes down to the
// floor level, and the first button brings it back. It is the home-screen
// counterpart of "Dim when idle in games" (idlewatch.go) and shares its dim:
// the same floor level and the same restore rules (a brightness change made
// meanwhile wins).
//
// It never runs while an idle screen is up (the lock screen and the clock dock
// own the panel then), while the clock dock is switched on, while something is
// playing, downloading or waiting on a modal (idleScreenHoldOff), or while a
// game or app owns the screen. A game start or exit resets the clock so the
// screen never dims the moment a game closes.

import (
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// idleDimKey is the Custom key: the seconds without input before the dim,
// "0" (the default) for Off.
const idleDimKey = "idleDimAfter"

// idleDimCheck throttles the decision: the state changes on events far slower
// than a frame.
const idleDimCheck = 250 * time.Millisecond

// idleDimSteps are the row's stops, in seconds; 0 is Off.
var idleDimSteps = []int{0, 15, 30, 60, 120, 300}

// idleDimed is set while this feature has the screen dimmed.
var idleDimed atomic.Bool

// idleDimLastCheck is the time of the last tick that made the decision.
// Event thread only.
var idleDimLastCheck time.Time

func init() {
	gameLaunchRegisterStarted(func(libraryGame, string, *exec.Cmd) { idleDimRelease("game start") })
	gameLaunchRegisterExited(func(libraryGame, string, time.Duration, error) {
		// The game took the clock: the screen starts awake when JukaHub is back.
		noteUserInputTime(time.Now())
		idleDimRelease("game exit")
	})
	Cleanup = append(Cleanup, func() { idleDimRelease("exit") })
}

// idleDimSupported reports whether the dim has a hardware backlight to move:
// the same backends in-game idle uses (idlewatch_linux.go idleWatchDim).
func idleDimSupported() bool {
	b := brightnessKnownBackend()
	return b == brightnessBackendDisp || b == brightnessBackendSysfs
}

// idleDimSeconds reads the setting; 0 when off or unreadable.
func idleDimSeconds(c *Config) int {
	if c == nil {
		return 0
	}
	s, ok := customString(c.Variables.Custom, idleDimKey)
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 || n > 3600 {
		return 0
	}
	return n
}

// idleDimLabel is a stop's text.
func idleDimLabel(n int) string {
	switch {
	case n <= 0:
		return "Off"
	case n < 60:
		return strconv.Itoa(n) + " s"
	}
	return strconv.Itoa(n/60) + " min"
}

// idleDimSettingsRow is Settings → Display → Dim screen when idle.
func idleDimSettingsRow() setRow {
	return setRow{
		ID: idleDimKey, Label: "Dim screen when idle", Kind: setKindChoice, Clamp: true,
		Detail: func(c *Config) string {
			base := "No input for this long on menus: the screen dims; any button brings it back"
			// The lock screen owns the panel once it is up: at this length it
			// would come first, so the dim would never be seen.
			if sec := idleDimSeconds(c); sec > 0 && c != nil && c.Variables.ScreensaverTimeout > 0 && c.Variables.ScreensaverTimeout <= sec {
				return base + " · Lock screen after is " + screenTimeoutLabel(c.Variables.ScreensaverTimeout) + ": make it longer than this to see the dim"
			}
			return base
		},
		Visible: func(*Config) bool { return idleDimSupported() },
		Options: func(*Config) []setOption {
			out := make([]setOption, 0, len(idleDimSteps))
			for _, n := range idleDimSteps {
				out = append(out, setOption{Value: strconv.Itoa(n), Label: idleDimLabel(n)})
			}
			return out
		},
		Current: func(c *Config) int {
			cur := idleDimSeconds(c)
			for i, n := range idleDimSteps {
				if n == cur {
					return i
				}
			}
			return -1
		},
		Value: func(c *Config) string { return idleDimLabel(idleDimSeconds(c)) },
		Choose: func(c *Config, value string) {
			n, err := strconv.Atoi(value)
			if err != nil {
				return
			}
			setStoreString(c, idleDimKey, strconv.Itoa(n))
			setToast("Dim screen when idle: " + idleDimLabel(n))
		},
	}
}

// idleDimWant is the pure decision: dim the screen now? sec is the setting in
// seconds, awake means no idle screen owns the panel, busy is the screen
// hold-off (media, downloads, modals) and idle is the time since the last
// input.
func idleDimWant(sec int, supported, awake, busy bool, idle time.Duration) bool {
	return sec > 0 && supported && awake && !busy && idle >= time.Duration(sec)*time.Second
}

// idleDimTick runs every frame on the event thread (screensaverAutoTick calls
// it): dims after the chosen idle time and brings the light back on input.
func idleDimTick(config *Config, now time.Time) {
	if config == nil {
		idleDimRelease("no config")
		return
	}
	if !idleDimLastCheck.IsZero() && now.Sub(idleDimLastCheck) < idleDimCheck {
		return
	}
	idleDimLastCheck = now
	sec := idleDimSeconds(config)
	awake := !ss.active && !ambientIsActive() && !ambientModeEnabled(config)
	want := idleDimWant(sec, idleDimSupported(), awake, idleScreenHoldOff(config), userInputAge(now))
	if want && !idleDimed.Swap(true) {
		idleWatchDim()
		logDebug("idle", "screen dimmed after %s without input", idleDimLabel(sec))
		return
	}
	if !want && idleDimed.Swap(false) {
		idleWatchUndim("idle dim ended")
	}
}

// idleDimRelease takes the dim back if this feature set it (a game start or
// exit, the end of a config, shutdown). Any goroutine.
func idleDimRelease(why string) {
	if idleDimed.Swap(false) {
		idleWatchUndim(why)
	}
}
