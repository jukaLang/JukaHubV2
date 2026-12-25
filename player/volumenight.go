package main

// volumenight.go — the night volume cap (ROADMAP_LOG.md, NextUI).
//
// Settings → Sound & haptics → Night volume cap limits the speaker and
// headphone level at night, for sleeping or a shared room. Three Custom keys
// drive it:
//
//	nightVolumeCap     the cap in percent, 0 = off (stored by the Settings row)
//	nightVolumeStart   the hour the window starts, 0–23 (default 22)
//	nightVolumeEnd     the hour the window ends, 0–23 (default 7)
//
// A window that crosses midnight (22 → 7) covers the hours from 22:00 to 06:59;
// a window with start < end covers the same day; start == end turns the window
// off. While the window is active, every volume change through Settings,
// Quick Settings, the volume card and the voice commands stops at the cap. The
// saved level is the capped one, so the cap also holds after a restart.

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	volumeNightCapKey        = "nightVolumeCap"
	volumeNightStartKey      = "nightVolumeStart"
	volumeNightEndKey        = "nightVolumeEnd"
	volumeNightStartDefault  = 22
	volumeNightEndDefault    = 7
	volumeNightNoCap         = 100
	volumeNightCapStopStep   = 10
	volumeNightCapStopMax    = 80
)

// volumeNightNow is the clock the cap reads. A test replaces it to pin the
// hour of day.
var volumeNightNow = func() time.Time { return time.Now() }

// volumeNightCapPercent is the stored cap in percent; 0 means off.
func volumeNightCapPercent(c *Config) int {
	if c == nil {
		return 0
	}
	n := customIntValue(c.Variables.Custom, volumeNightCapKey, 0)
	if n <= 0 {
		return 0
	}
	if n > 100 {
		n = 100
	}
	return n
}

// volumeNightWindow is the night window's start and end hour, each 0–23.
func volumeNightWindow(c *Config) (start, end int) {
	start, end = volumeNightStartDefault, volumeNightEndDefault
	if c == nil {
		return start, end
	}
	if n := customIntValue(c.Variables.Custom, volumeNightStartKey, start); n >= 0 && n <= 23 {
		start = n
	}
	if n := customIntValue(c.Variables.Custom, volumeNightEndKey, end); n >= 0 && n <= 23 {
		end = n
	}
	return start, end
}

// volumeNightActive reports whether the cap applies at hour (0–23): the cap is
// on, the window is not empty (start == end), and hour is inside it.
func volumeNightActive(c *Config, hour int) bool {
	if volumeNightCapPercent(c) <= 0 {
		return false
	}
	start, end := volumeNightWindow(c)
	if start == end {
		return false
	}
	hour = ((hour % 24) + 24) % 24
	if start < end {
		return hour >= start && hour < end
	}
	return hour >= start || hour < end
}

// volumeNightLimit is the highest level allowed at hour (0–23): the cap while
// the window is active, else 100 (no limit).
func volumeNightLimit(c *Config, hour int) int {
	if !volumeNightActive(c, hour) {
		return volumeNightNoCap
	}
	return volumeNightCapPercent(c)
}

// volumeNightLimitNow is volumeNightLimit at the current local hour.
func volumeNightLimitNow(c *Config) int {
	return volumeNightLimit(c, volumeNightNow().Hour())
}

// volumeNightApply lowers pct to the cap while the night window is active.
func volumeNightApply(c *Config, pct int) int {
	pct = volumeClamp(pct)
	if lim := volumeNightLimitNow(c); pct > lim {
		return lim
	}
	return pct
}

// volumeNightCapOptions are the Settings row's stops: Off, then 10% steps up
// to 80%.
func volumeNightCapOptions() []setOption {
	out := []setOption{{Value: "0", Label: "Off", Note: "Volume is never capped"}}
	for pct := volumeNightCapStopStep; pct <= volumeNightCapStopMax; pct += volumeNightCapStopStep {
		out = append(out, setOption{Value: strconv.Itoa(pct), Label: strconv.Itoa(pct) + "%"})
	}
	return out
}

// volumeNightCapDetail is the line under the Night volume cap row.
func volumeNightCapDetail(c *Config) string {
	cap := volumeNightCapPercent(c)
	if cap <= 0 {
		return "Limit the volume at night; off means no cap"
	}
	start, end := volumeNightWindow(c)
	if start == end {
		return fmt.Sprintf("Caps the volume at %d%%; the window is empty (start hour equals end hour)", cap)
	}
	return fmt.Sprintf("Caps the volume at %d%% from %02d:00 to %02d:00", cap, start, end)
}

// volumeNightCapRow is the Settings → Sound & haptics row.
func volumeNightCapRow() setRow {
	return setRow{
		ID: "nightVolumeCap", Label: "Night volume cap", Kind: setKindChoice, Quiet: true,
		Detail:  volumeNightCapDetail,
		Options: func(*Config) []setOption { return volumeNightCapOptions() },
		Current: func(c *Config) int { return setNearestStop(volumeNightCapOptions(), volumeNightCapPercent(c)) },
		Choose: func(c *Config, value string) {
			pct, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || pct < 0 || pct > 100 {
				return
			}
			setStoreString(c, volumeNightCapKey, strconv.Itoa(pct))
			// A cap chosen inside the window takes effect at once.
			if lim := volumeNightLimitNow(c); lim < volumeBase() {
				volumeSetLevel(c, lim)
			}
			setToast(volumeNightCapDetail(c))
		},
	}
}
