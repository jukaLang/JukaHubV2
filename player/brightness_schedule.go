package main

// brightness_schedule.go — a nightly brightness cap (ROADMAP_LOG.md, ZyperOS).
//
// Settings → Display → Brightness schedule lowers the screen during a chosen
// nightly window and puts the user's own level back when the window ends. Two
// Custom keys drive it:
//
//	brightnessSchedule       "22-7" (from-to whole hours, same shape as the
//	                         notification and download quiet hours), "" = off
//	brightnessScheduleLevel  the level held during the window, in percent
//	                         (default 30)
//
// alarmCheck calls brightnessScheduleTick once a second on the main thread, so
// the schedule applies at boot, after sleep and when a boundary passes without
// any extra timer. It stands aside while a game owns the screen (per-game
// brightness and game menus win) and while the backlight is off. A brightness
// change the user makes during the window is respected: the schedule then
// leaves the new level alone instead of overwriting it or restoring over it.

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	brightnessScheduleKey         = "brightnessSchedule"
	brightnessScheduleLevelKey    = "brightnessScheduleLevel"
	brightnessScheduleDefaultLvl  = 30
	brightnessScheduleMinLvl      = 10
	brightnessScheduleMaxLvl      = 70
	brightnessScheduleLevelStep   = 10
	brightnessSchedulePhaseNone   = 0
	brightnessSchedulePhaseIdle   = 1
	brightnessSchedulePhaseActive = 2
)

type brightnessScheduleWindowPreset struct {
	from, to int
}

// brightnessScheduleWindows are the offered nightly windows.
var brightnessScheduleWindows = []brightnessScheduleWindowPreset{
	{22, 7},
	{23, 7},
	{21, 7},
	{22, 8},
	{0, 7},
}

// brightnessScheduleWindow reads the configured window; ok false for off.
func brightnessScheduleWindow(c *Config) (from, to int, ok bool) {
	if c == nil {
		return 0, 0, false
	}
	v, has := customString(c.Variables.Custom, brightnessScheduleKey)
	if !has {
		return 0, 0, false
	}
	return notifParseQuietHours(v)
}

// brightnessScheduleLevel is the level held during the window.
func brightnessScheduleLevel(c *Config) int {
	if c == nil {
		return brightnessScheduleDefaultLvl
	}
	n := customIntValue(c.Variables.Custom, brightnessScheduleLevelKey, brightnessScheduleDefaultLvl)
	if n < brightnessScheduleMinLvl || n > brightnessScheduleMaxLvl {
		return brightnessScheduleDefaultLvl
	}
	return n
}

// brightnessScheduleOptions are the schedule row's choices.
func brightnessScheduleOptions(c *Config) []setOption {
	out := []setOption{{Value: "", Label: "Off", Note: "Brightness follows your own setting all day"}}
	for _, w := range brightnessScheduleWindows {
		label := clockDigitsHM(c, w.from, 0) + " – " + clockDigitsHM(c, w.to, 0)
		out = append(out, setOption{
			Value: strconv.Itoa(w.from) + "-" + strconv.Itoa(w.to),
			Label: label,
			Note:  "Hold the scheduled brightness during this window",
		})
	}
	return out
}

// brightnessScheduleLevelOptions are the scheduled level's choices.
func brightnessScheduleLevelOptions() []setOption {
	out := make([]setOption, 0, (brightnessScheduleMaxLvl-brightnessScheduleMinLvl)/brightnessScheduleLevelStep+1)
	for pct := brightnessScheduleMinLvl; pct <= brightnessScheduleMaxLvl; pct += brightnessScheduleLevelStep {
		out = append(out, setOption{Value: strconv.Itoa(pct), Label: strconv.Itoa(pct) + "%"})
	}
	return out
}

// brightnessScheduleDetail is the line under the Brightness schedule row.
func brightnessScheduleDetail(c *Config) string {
	from, to, ok := brightnessScheduleWindow(c)
	if !ok {
		return "Off: brightness stays where you set it"
	}
	return fmt.Sprintf("Caps brightness at %d%% from %s to %s",
		brightnessScheduleLevel(c), clockDigitsHM(c, from, 0), clockDigitsHM(c, to, 0))
}

// brightnessScheduleRow is Settings → Display → Brightness schedule.
func brightnessScheduleRow() setRow {
	return setRow{
		ID: "brightnessSchedule", Label: "Brightness schedule", Kind: setKindChoice,
		Detail:  brightnessScheduleDetail,
		Options: brightnessScheduleOptions,
		Current: func(c *Config) int {
			v, has := customString(c.Variables.Custom, brightnessScheduleKey)
			if has {
				v = strings.TrimSpace(v)
				for i, o := range brightnessScheduleOptions(c) {
					if o.Value == v {
						return i
					}
				}
			}
			return 0
		},
		Choose: func(c *Config, value string) {
			value = strings.TrimSpace(value)
			setStoreString(c, brightnessScheduleKey, value)
			brightnessScheduleRefresh(c)
			label := "Off"
			for _, o := range brightnessScheduleOptions(c) {
				if o.Value == value {
					label = o.Label
				}
			}
			setToast("Brightness schedule: " + label)
		},
	}
}

// brightnessScheduleLevelRow picks the level held during the window.
func brightnessScheduleLevelRow() setRow {
	return setRow{
		ID: "brightnessScheduleLevel", Label: "Scheduled brightness", Kind: setKindChoice, Clamp: true,
		Detail:  setStatic("The screen is held at this level during the brightness schedule"),
		Visible: func(c *Config) bool { _, _, ok := brightnessScheduleWindow(c); return ok },
		Options: func(*Config) []setOption { return brightnessScheduleLevelOptions() },
		Current: func(c *Config) int {
			return setNearestStop(brightnessScheduleLevelOptions(), brightnessScheduleLevel(c))
		},
		Value: func(c *Config) string { return strconv.Itoa(brightnessScheduleLevel(c)) + "%" },
		Choose: func(c *Config, value string) {
			pct, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || pct < brightnessScheduleMinLvl || pct > brightnessScheduleMaxLvl {
				return
			}
			setStoreString(c, brightnessScheduleLevelKey, strconv.Itoa(pct))
			brightnessScheduleRefresh(c)
			setToast("Scheduled brightness: " + strconv.Itoa(pct) + "%")
		},
	}
}

// brightnessScheduleRun is the schedule's bookkeeping. Main thread only: the
// once-a-second alarmCheck tick and the Settings rows all run there.
var brightnessScheduleRun struct {
	phase   int
	key     string
	saved   int
	applied int
	held    bool
}

// brightnessScheduleRefresh applies a changed schedule at once.
func brightnessScheduleRefresh(c *Config) {
	brightnessScheduleTick(c, time.Now())
}

// brightnessScheduleRelease puts the saved level back, unless the user moved
// brightness during the window.
func brightnessScheduleRelease() {
	st := &brightnessScheduleRun
	if !st.held {
		return
	}
	st.held = false
	if brightnessBase() != st.applied {
		logInfo("brightness", "schedule: brightness changed during the window (%d%%); left as it is", brightnessBase())
		return
	}
	restored := brightnessApplyLevel(st.saved)
	qsNoteBrightnessLevel(restored)
	logInfo("brightness", "schedule: brightness back to %d%%", restored)
}

// brightnessScheduleEnd releases any hold and marks the schedule idle.
func brightnessScheduleEnd() {
	brightnessScheduleRelease()
	st := &brightnessScheduleRun
	st.phase = brightnessSchedulePhaseIdle
	st.key = ""
}

// brightnessScheduleTick is the once-a-second decision. Main thread only.
func brightnessScheduleTick(c *Config, now time.Time) {
	if c == nil {
		return
	}
	from, to, ok := brightnessScheduleWindow(c)
	if !ok {
		brightnessScheduleEnd()
		return
	}
	if gameScreenSuspended() || backlightIsOff.Load() {
		return
	}
	level := brightnessScheduleLevel(c)
	key := fmt.Sprintf("%d-%d@%d", from, to, level)
	activeNow := notifInQuietHours(from, to, now.Hour())
	st := &brightnessScheduleRun
	if activeNow {
		if st.phase == brightnessSchedulePhaseActive && st.key == key {
			return
		}
		// A changed schedule while holding: let go of the old level first.
		brightnessScheduleRelease()
		st.phase = brightnessSchedulePhaseActive
		st.key = key
		cur := brightnessBase()
		if cur <= level {
			return
		}
		saved := cur
		applied := brightnessApplyLevel(level)
		qsNoteBrightnessLevel(applied)
		if applied >= saved {
			return
		}
		st.saved, st.applied, st.held = saved, applied, true
		logInfo("brightness", "schedule: %d%% → %d%%", saved, applied)
		return
	}
	if st.phase == brightnessSchedulePhaseActive || st.held {
		brightnessScheduleEnd()
	}
	st.phase = brightnessSchedulePhaseIdle
}
