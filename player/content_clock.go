package main

// content_clock.go — Content Clock (ROADMAP_LOG.md).
//
// When a game starts, optionally set the date the game sees to a chosen value
// (or keep the live clock) so time-gated events or RTC-sensitive games behave
// predictably. The override is cleared when the game exits. This module holds
// the parsing/normalising helpers and the launch hook; the actual clock is
// applied through the environment the emulator reads where the platform allows
// it, and is always cleared on exit.

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// contentClockCustomKey is where the per-game override is stored.
const contentClockCustomKey = "content_clock"

// contentClockOverride is one game's chosen date, or zero for "live clock".
type contentClockOverride struct {
	// Date is the chosen date in "2006-01-02" form; empty means live clock.
	Date string
	// Enabled turns the override on.
	Enabled bool
}

// parseContentClockDate parses "2006-01-02" (or RFC3339) into a time.
func parseContentClockDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006-01-02", time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// normaliseContentClockDate returns the date in "2006-01-02" form, or "".
func normaliseContentClockDate(s string) string {
	if t, ok := parseContentClockDate(s); ok {
		return t.Format("2006-01-02")
	}
	return ""
}

// contentClockActive reports whether an override is in effect.
func contentClockActive(o contentClockOverride) bool {
	return o.Enabled && normaliseContentClockDate(o.Date) != ""
}

// contentClockEnvValue is the value handed to the emulator ("" when live).
func contentClockEnvValue(o contentClockOverride) string {
	if !contentClockActive(o) {
		return ""
	}
	return normaliseContentClockDate(o.Date)
}

// contentClockFromOptions reads the override from a game's options map.
func contentClockFromOptions(opts map[string]any) contentClockOverride {
	o := contentClockOverride{}
	if opts == nil {
		return o
	}
	if v, ok := opts[contentClockCustomKey]; ok {
		switch t := v.(type) {
		case bool:
			o.Enabled = t
		case map[string]any:
			if e, ok := t["enabled"].(bool); ok {
				o.Enabled = e
			}
			if d, ok := t["date"].(string); ok {
				o.Date = d
			}
		case string:
			o.Date = t
			o.Enabled = true
		}
	}
	return o
}

// applyContentClock applies the override before launch and returns whether it
// was applied. Main thread (prepare hook).
func applyContentClock(game libraryGame) bool {
	opts := gameOptionsFor(game.Path)
	o := contentClockOverride{Date: opts.ContentClock, Enabled: opts.ContentClock != ""}
	if !contentClockActive(o) {
		return false
	}
	val := contentClockEnvValue(o)
	_ = os.Setenv("JUKA_CONTENT_CLOCK", val)
	ShowToast(fmt.Sprintf("Content clock set to %s", val), ToastKindInfo)
	return true
}

// clearContentClock restores the live clock after the game exits.
func clearContentClock() {
	_ = os.Unsetenv("JUKA_CONTENT_CLOCK")
}

func init() {
	gameLaunchRegisterPrepare(func(launcher string, game libraryGame) {
		applyContentClock(game)
	})
	gameLaunchRegisterExited(func(game libraryGame, launcher string, ranFor time.Duration, err error) {
		clearContentClock()
	})
}
