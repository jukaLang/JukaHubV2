package main

// background_quiet.go — Download quiet hours for background downloads.
//
// The automatic box-art pass, the community theme updater and the daily
// emulator-update pass already wait for a game to end and for a quiet moment
// (idle or the charger). Settings → Games & emulators → Download quiet hours
// adds a user-set nightly window in which those background downloads pause as
// well. The three schedulers keep their own retry timers, so they resume after
// the window ends at their next idle or charger look, without losing the work
// they already did: covers saved stay saved, theme hashes stay tracked and an
// interrupted update pass is not stamped.
//
// The value is "<from>-<to>" in whole hours ("22-7"), the same shape as the
// notifications' quiet hours (notifParseQuietHours), and empty for off. A
// goroutine reads the mirror; only the main thread touches the config map.

import (
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// backgroundQuietHoursKey is the Custom variable behind the Settings row.
const backgroundQuietHoursKey = "backgroundQuietHours"

// backgroundQuietWindow mirrors the setting as from*100+to, or -1 for off.
var backgroundQuietWindow atomic.Int32

func init() { backgroundQuietWindow.Store(-1) }

// backgroundQuietHoursValue reads the configured window, ok false for off or
// nonsense. Main thread.
func backgroundQuietHoursValue(c *Config) (from, to int, ok bool) {
	if c == nil {
		return 0, 0, false
	}
	v, has := customString(c.Variables.Custom, backgroundQuietHoursKey)
	if !has {
		return 0, 0, false
	}
	return notifParseQuietHours(v)
}

// backgroundQuietBind refreshes the live mirror from config. It rides
// quietModeBind, called at startup and once a second, and the row's Choose.
func backgroundQuietBind(c *Config) {
	w := int32(-1)
	if from, to, ok := backgroundQuietHoursValue(c); ok {
		w = int32(from*100 + to)
	}
	backgroundQuietWindow.Store(w)
}

// backgroundQuietNow reports whether the configured download quiet window
// holds now. It never holds before the clock is set. Any goroutine.
func backgroundQuietNow(now time.Time) bool {
	w := backgroundQuietWindow.Load()
	if w < 0 || now.Year() < 2024 {
		return false
	}
	return notifInQuietHours(int(w/100), int(w%100), now.Hour())
}

// backgroundQuietHoursOptions are the windows offered, labelled in the
// clock's format.
func backgroundQuietHoursOptions(c *Config) []setOption {
	out := []setOption{{Value: "", Label: "Off", Note: "Box art, theme and emulator updates run at any hour"}}
	for _, w := range [][2]int{{22, 7}, {23, 7}, {21, 7}, {22, 8}, {0, 8}, {1, 6}} {
		label := clockDigitsHM(c, w[0], 0) + " – " + clockDigitsHM(c, w[1], 0)
		out = append(out, setOption{
			Value: strconv.Itoa(w[0]) + "-" + strconv.Itoa(w[1]),
			Label: label,
			Note:  "Pause background artwork, theme and emulator downloads until the window ends",
		})
	}
	return out
}

// backgroundQuietHoursRow is Settings → Games & emulators → Download quiet
// hours (background_quiet.go).
func backgroundQuietHoursRow() setRow {
	return setRow{
		ID: backgroundQuietHoursKey, Label: "Download quiet hours", Kind: setKindChoice,
		Detail: func(c *Config) string {
			if from, to, ok := backgroundQuietHoursValue(c); ok {
				return "Pause artwork, theme and emulator updates " + clockDigitsHM(c, from, 0) + " – " + clockDigitsHM(c, to, 0)
			}
			return "Off: artwork, theme and emulator updates run at any hour"
		},
		Options: backgroundQuietHoursOptions,
		Current: func(c *Config) int {
			v, has := customString(c.Variables.Custom, backgroundQuietHoursKey)
			if has {
				v = strings.TrimSpace(v)
				for i, o := range backgroundQuietHoursOptions(c) {
					if o.Value == v {
						return i
					}
				}
			}
			return 0
		},
		Choose: func(c *Config, value string) {
			value = strings.TrimSpace(value)
			setStoreString(c, backgroundQuietHoursKey, value)
			backgroundQuietBind(c)
			label := "Off"
			for _, o := range backgroundQuietHoursOptions(c) {
				if o.Value == value {
					label = o.Label
				}
			}
			setToast("Download quiet hours: " + label)
		},
	}
}
