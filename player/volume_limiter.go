package main

// volume_limiter.go — a user-set maximum volume (ROADMAP_LOG.md, TortOS).
//
// Settings → Sound & haptics → Volume limit caps the speaker and headphone
// level at all times, unlike the night cap (volumenight.go) which only applies
// during a nightly window. The value is stored in variables.Custom.volumeLimit
// as a percentage, "0" (the default) for off. Every JukaHub volume change walks
// through volumeSetLevel or Quick Settings' slider, and both apply the limit
// after the night cap, so a lower night cap still wins.

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	volumeLimitKey  = "volumeLimit"
	volumeLimitStep = 10
	volumeLimitMax  = 90
)

// volumeLimitPercent is the stored limit in percent; 0 (or 100) means off.
func volumeLimitPercent(c *Config) int {
	if c == nil {
		return 0
	}
	n := customIntValue(c.Variables.Custom, volumeLimitKey, 0)
	if n <= 0 || n >= 100 {
		return 0
	}
	if n > volumeLimitMax {
		return volumeLimitMax
	}
	return n
}

// volumeLimitApply lowers pct to the configured maximum, if any.
func volumeLimitApply(c *Config, pct int) int {
	pct = volumeClamp(pct)
	if lim := volumeLimitPercent(c); lim > 0 && pct > lim {
		return lim
	}
	return pct
}

// volumeLimitOptions are the row's stops: Off, then 10% steps up to 90%.
func volumeLimitOptions() []setOption {
	out := []setOption{{Value: "0", Label: "Off", Note: "Volume goes up to 100%"}}
	for pct := volumeLimitStep; pct <= volumeLimitMax; pct += volumeLimitStep {
		out = append(out, setOption{Value: strconv.Itoa(pct), Label: strconv.Itoa(pct) + "%"})
	}
	return out
}

// volumeLimitDetail is the line under the Volume limit row.
func volumeLimitDetail(c *Config) string {
	if pct := volumeLimitPercent(c); pct > 0 {
		return fmt.Sprintf("Maximum volume is %d%%", pct)
	}
	return "Off: volume goes up to 100%"
}

// volumeLimitRow is the Settings → Sound & haptics row.
func volumeLimitRow() setRow {
	return setRow{
		ID: "volumeLimit", Label: "Volume limit", Kind: setKindChoice, Quiet: true,
		Detail:  volumeLimitDetail,
		Options: func(*Config) []setOption { return volumeLimitOptions() },
		Current: func(c *Config) int { return setNearestStop(volumeLimitOptions(), volumeLimitPercent(c)) },
		Choose: func(c *Config, value string) {
			pct, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || pct < 0 || pct > 100 {
				return
			}
			setStoreString(c, volumeLimitKey, strconv.Itoa(pct))
			// A lower cap takes effect at once.
			if lim := volumeLimitPercent(c); lim > 0 && lim < volumeBase() {
				volumeSetLevel(c, lim)
			}
			setToast(volumeLimitDetail(c))
		},
	}
}
