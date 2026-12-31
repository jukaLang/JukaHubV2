package main

// themeschedule_crossfade.go — the light & dark schedule crossfades at its
// day/night boundary instead of jumping.
//
// When the boundary passes (the day theme stops and the night theme starts,
// or the other way round), the switch is blended from the theme on screen
// towards the theme the switch asked for, over themeCrossfadeDuration. The
// blend moves the preset's colours, so the surfaces, the text and the
// borders glide between the two themes. The target is applied for real
// once the blend reaches it, which also stores it in the config variables
// as a plain switch would.

import (
	"strings"
	"sync"
	"time"
)

const (
	// themeCrossfadeDuration is how long a schedule switch takes to blend
	// from the theme on screen towards the theme the switch wanted.
	themeCrossfadeDuration = 900 * time.Millisecond
)

// themeCrossfade is one running switch: from the preset on screen, towards
// the preset the schedule's boundary asked for.
type themeCrossfade struct {
	from, to string
	start    time.Time
}

var (
	themeCrossfadeMu     sync.Mutex
	themeCrossfadeNow    = time.Now
	themeCrossfadeActive *themeCrossfade
)

// themeCrossfadeStart records a switch from from to to, replacing any
// crossfade still running.
func themeCrossfadeStart(from, to string) {
	themeCrossfadeMu.Lock()
	defer themeCrossfadeMu.Unlock()
	themeCrossfadeActive = &themeCrossfade{from: from, to: to, start: themeCrossfadeNow()}
}

// themeCrossfadeCancel drops a running crossfade, as a theme picked by
// hand does: a crossfade only exists until something else owns the theme.
func themeCrossfadeCancel() {
	themeCrossfadeMu.Lock()
	defer themeCrossfadeMu.Unlock()
	themeCrossfadeActive = nil
}

// themeCrossfadeStep advances the running crossfade to now and applies the
// blended preset, so the colours move towards the theme the switch wanted.
// Once the blend reaches the target, the target preset is applied for
// real and the crossfade is dropped.
func themeCrossfadeStep(config *Config, now time.Time) {
	themeCrossfadeMu.Lock()
	cf := themeCrossfadeActive
	themeCrossfadeMu.Unlock()
	if cf == nil {
		return
	}
	elapsed := now.Sub(cf.start)
	t := float64(elapsed) / float64(themeCrossfadeDuration)
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	from := GetThemePreset(cf.from)
	to := GetThemePreset(cf.to)
	merged := themeCrossfadeBlend(from, to, float32(t))
	ApplyThemeColors(merged)
	if t >= 1 {
		themeCrossfadeCancel()
		applyThemePreset(config, cf.to, false)
	}
}

// themeCrossfadeBlend returns preset with its colour fields lerped from
// from towards to at t: 0 is from, 1 is to. A colour either side cannot
// read stays as from had it.
func themeCrossfadeBlend(from, to ThemePreset, t float32) ThemePreset {
	out := from
	out.Background = themeCrossfadeColorBetween(from.Background, to.Background, t)
	out.ButtonColor = themeCrossfadeColorBetween(from.ButtonColor, to.ButtonColor, t)
	out.LabelColor = themeCrossfadeColorBetween(from.LabelColor, to.LabelColor, t)
	out.InputColor = themeCrossfadeColorBetween(from.InputColor, to.InputColor, t)
	out.Surface = themeCrossfadeColorBetween(from.Surface, to.Surface, t)
	out.SurfaceAlt = themeCrossfadeColorBetween(from.SurfaceAlt, to.SurfaceAlt, t)
	out.SurfaceRaised = themeCrossfadeColorBetween(from.SurfaceRaised, to.SurfaceRaised, t)
	out.TextPrimary = themeCrossfadeColorBetween(from.TextPrimary, to.TextPrimary, t)
	out.TextSecondary = themeCrossfadeColorBetween(from.TextSecondary, to.TextSecondary, t)
	out.TextTertiary = themeCrossfadeColorBetween(from.TextTertiary, to.TextTertiary, t)
	out.BorderSubtle = themeCrossfadeColorBetween(from.BorderSubtle, to.BorderSubtle, t)
	out.BorderDefault = themeCrossfadeColorBetween(from.BorderDefault, to.BorderDefault, t)
	out.BorderFocus = themeCrossfadeColorBetween(from.BorderFocus, to.BorderFocus, t)
	out.Success = themeCrossfadeColorBetween(from.Success, to.Success, t)
	out.Warning = themeCrossfadeColorBetween(from.Warning, to.Warning, t)
	out.Danger = themeCrossfadeColorBetween(from.Danger, to.Danger, t)
	out.Info = themeCrossfadeColorBetween(from.Info, to.Info, t)
	out.Overlay = themeCrossfadeColorBetween(from.Overlay, to.Overlay, t)
	return out
}

// themeCrossfadeColorBetween lerps a and b at t: 0 is a, 1 is b, and
// anything outside 0..1 is clamped. A colour either side cannot read
// keeps a.
func themeCrossfadeColorBetween(a, b string, t float32) string {
	ca, okA := themeCrossfadeParse(a)
	cb, okB := themeCrossfadeParse(b)
	if !okA || !okB {
		return a
	}
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	lerp := func(from, to int) int {
		v := from + int(float32(to-from)*t)
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return v
	}
	return rgbHex(RGB{R: lerp(ca.R, cb.R), G: lerp(ca.G, cb.G), B: lerp(ca.B, cb.B)})
}

// themeCrossfadeParse reads a preset colour in any of the forms the app
// stores: "#rrggbb", "#rrggbbaa", "rrggbb" or "r,g,b".
func themeCrossfadeParse(s string) (RGB, bool) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "#") && len(s) == 9 {
		s = s[:7]
	}
	return parseColorValue(s)
}
