package main

// nightlight.go — Scheduled night light: a warmer screen during a daily window,
// with a one-press Quick Settings switch (ROADMAP_LOG.md, MustardOS).
//
// Settings → Display → "Night light schedule" stores the window in the Custom
// key nightLightSchedule ("22-7", same shape as the quiet hours), and the
// nightlightQuick switch in Quick Settings (or the schedule) turns the same
// warm offset on. The offset is the one Night mode uses (nightmode.go): the
// panel driver's colour temperature node where it exists, else JukaHub's own
// soft tint. Night light and the FN Night mode share the warm picture without
// cancelling each other, and the saved Colour temperature row is never changed.
//
// alarmCheck calls nightLightTick once a second on the main thread, so the
// schedule applies at boot, after sleep and when a window boundary passes. A
// manual switch during the window is respected: the schedule does not fight
// it, and a light the schedule turned on goes off when the window ends.

import (
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const nightLightScheduleKey = "nightLightSchedule"

// nightLightOn is the Night light switch (Quick Settings or the schedule).
// displaytune_soft.go reads it through nightModeActive, so it is atomic.
var nightLightOn atomic.Bool

// nightLightWindowPreset is one offered daily window.
type nightLightWindowPreset struct {
	from, to int
}

// nightLightWindows are the offered nightly windows, the same set as the
// brightness schedule.
var nightLightWindows = []nightLightWindowPreset{
	{22, 7},
	{23, 7},
	{21, 7},
	{22, 8},
	{0, 7},
}

// nightLightEnabled reports whether Night light is on now.
func nightLightEnabled() bool { return nightLightOn.Load() }

// nightLightScheduleWindow reads the configured night light window; ok false
// for off.
func nightLightScheduleWindow(c *Config) (from, to int, ok bool) {
	if c == nil {
		return 0, 0, false
	}
	v, has := customString(c.Variables.Custom, nightLightScheduleKey)
	if !has {
		return 0, 0, false
	}
	return notifParseQuietHours(v)
}

// nightLightScheduleOptions are the schedule row's choices.
func nightLightScheduleOptions(c *Config) []setOption {
	out := []setOption{{Value: "", Label: "Off", Note: "Night light follows the Quick Settings switch only"}}
	for _, w := range nightLightWindows {
		label := clockDigitsHM(c, w.from, 0) + " – " + clockDigitsHM(c, w.to, 0)
		out = append(out, setOption{
			Value: strconv.Itoa(w.from) + "-" + strconv.Itoa(w.to),
			Label: label,
			Note:  "Turn Night light on during this window",
		})
	}
	return out
}

// nightLightScheduleDetail is the line under the Night light schedule row.
func nightLightScheduleDetail(c *Config) string {
	from, to, ok := nightLightScheduleWindow(c)
	if !ok {
		return "Off: use the Night light switch in Quick Settings"
	}
	return fmt.Sprintf("Warmer screen from %s to %s", clockDigitsHM(c, from, 0), clockDigitsHM(c, to, 0))
}

// nightLightScheduleRow is Settings → Display → Night light schedule.
func nightLightScheduleRow() setRow {
	return setRow{
		ID:      nightLightScheduleKey,
		Label:   "Night light schedule",
		Kind:    setKindChoice,
		Detail:  nightLightScheduleDetail,
		Options: nightLightScheduleOptions,
		Current: func(c *Config) int {
			v, has := customString(c.Variables.Custom, nightLightScheduleKey)
			if has {
				v = strings.TrimSpace(v)
				for i, o := range nightLightScheduleOptions(c) {
					if o.Value == v {
						return i
					}
				}
			}
			return 0
		},
		Choose: func(c *Config, value string) {
			value = strings.TrimSpace(value)
			setStoreString(c, nightLightScheduleKey, value)
			nightLightScheduleRefresh(c)
			label := "Off"
			for _, o := range nightLightScheduleOptions(c) {
				if o.Value == value {
					label = o.Label
				}
			}
			setToast("Night light schedule: " + label)
		},
	}
}

// nightLightRun is the schedule's bookkeeping. Main thread only: the
// once-a-second alarmCheck tick and the Quick Settings switch both run there.
var nightLightRun struct {
	key      string
	inWindow bool
	auto     bool
}

// nightLightScheduleRefresh applies a changed schedule at once.
func nightLightScheduleRefresh(c *Config) {
	nightLightTick(c, time.Now())
}

// nightLightSet stores the switch and applies the shared warm picture.
func nightLightSet(c *Config, on, say bool) {
	if nightLightOn.Swap(on) == on {
		return
	}
	nightModeApply(c)
	if on {
		logInfo("display", "night light on")
	} else {
		logInfo("display", "night light off")
	}
	if say {
		if on {
			ShowToast("Night light: warmer screen", ToastKindInfo)
		} else {
			ShowToast("Night light off", ToastKindInfo)
		}
	}
}

// nightLightSetUser runs the Quick Settings switch. A manual press during a
// window is not overridden by the schedule.
func nightLightSetUser(c *Config, on bool) {
	if !on && nightLightRun.inWindow {
		nightLightRun.auto = false
	}
	if on {
		nightLightRun.auto = false
	}
	nightLightSet(c, on, true)
}

// nightLightTick is the once-a-second decision. Main thread only.
func nightLightTick(c *Config, now time.Time) {
	if c == nil {
		return
	}
	from, to, ok := nightLightScheduleWindow(c)
	if !ok {
		if nightLightRun.auto && nightLightOn.Load() {
			nightLightSet(c, false, false)
		}
		nightLightRun = struct {
			key      string
			inWindow bool
			auto     bool
		}{}
		return
	}
	key := fmt.Sprintf("%d-%d", from, to)
	st := &nightLightRun
	if st.key != key {
		if st.auto && nightLightOn.Load() {
			nightLightSet(c, false, false)
		}
		st.key = key
		st.inWindow = false
		st.auto = false
	}
	activeNow := notifInQuietHours(from, to, now.Hour())
	if activeNow && !st.inWindow {
		st.inWindow = true
		if !nightLightOn.Load() {
			nightLightSet(c, true, false)
			st.auto = true
			logInfo("display", "night light schedule: window %s–%s",
				clockDigitsHM(c, from, 0), clockDigitsHM(c, to, 0))
		} else {
			st.auto = false
		}
	}
	if !activeNow && st.inWindow {
		st.inWindow = false
		if st.auto && nightLightOn.Load() {
			nightLightSet(c, false, false)
			logInfo("display", "night light schedule: window ended")
		}
		st.auto = false
	}
}
