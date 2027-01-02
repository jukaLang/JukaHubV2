package main

// screenrec_quality.go — Settings → Display → Screen recording quality.
//
// High quality keeps the recorder's original 640 px, 30 fps, q 5 command for
// sharp text and small files. Higher FPS records 384 px at 60 fps with q 8
// for smoother motion and a softer picture: its smaller frames keep the
// encoder's pixels per second below the high profile, and both profiles stay
// on one encoder thread at nice 10 (screenrec.go), so the game still wins the
// CPU. The choice applies to new recordings; one already running keeps the
// command it started with.

import (
	"strings"
)

const (
	screenRecQualityKey  = "screenRecQuality"
	screenRecQualityHigh = "high"
	screenRecQualityFast = "fast"
)

// screenRecProfile is one recording command's picture settings.
type screenRecProfile struct {
	width int
	fps   int
	q     int
}

var (
	screenRecHighProfile = screenRecProfile{width: screenRecWidth, fps: screenRecFPS, q: screenRecQ}
	screenRecFastProfile = screenRecProfile{width: 384, fps: 60, q: 8}
)

// screenRecQualityChoice reads the stored quality, High quality unless Higher
// FPS was chosen.
func screenRecQualityChoice(c *Config) string {
	if c != nil {
		if v, ok := customString(c.Variables.Custom, screenRecQualityKey); ok &&
			strings.EqualFold(strings.TrimSpace(v), screenRecQualityFast) {
			return screenRecQualityFast
		}
	}
	return screenRecQualityHigh
}

// screenRecQualityLabel is the quality's name in toasts and the row.
func screenRecQualityLabel(choice string) string {
	if choice == screenRecQualityFast {
		return "Higher FPS"
	}
	return "High quality"
}

// screenRecQualityProfile is the recording profile for the stored quality.
func screenRecQualityProfile(c *Config) screenRecProfile {
	if screenRecQualityChoice(c) == screenRecQualityFast {
		return screenRecFastProfile
	}
	return screenRecHighProfile
}

// screenRecQualityOptions are the row's two choices.
func screenRecQualityOptions() []setOption {
	return []setOption{
		{Value: screenRecQualityHigh, Label: "High quality", Note: "640 px · 30 fps · sharp text"},
		{Value: screenRecQualityFast, Label: "Higher FPS", Note: "384 px · 60 fps · lower quality, smoother motion"},
	}
}

// screenRecQualityDetail is the line under the quality row: what the chosen
// profile records and that it applies to new recordings.
func screenRecQualityDetail(c *Config) string {
	if screenRecQualityChoice(c) == screenRecQualityFast {
		return "384 px at 60 fps with lighter compression — smoother motion for fast games; new recordings only"
	}
	return "640 px at 30 fps — sharp text and a small file; Higher FPS trades detail for 60 fps; new recordings only"
}

// screenRecQualitySettingsRow is Settings → Display → Screen recording quality.
func screenRecQualitySettingsRow() setRow {
	return setRow{
		ID:     screenRecQualityKey,
		Label:  "Screen recording quality",
		Kind:   setKindChoice,
		Detail: screenRecQualityDetail,
		Visible: func(*Config) bool {
			return screenRecSupported()
		},
		Options: func(*Config) []setOption { return screenRecQualityOptions() },
		Current: func(c *Config) int {
			if screenRecQualityChoice(c) == screenRecQualityFast {
				return 1
			}
			return 0
		},
		Choose: func(c *Config, value string) {
			value = strings.TrimSpace(value)
			if value != screenRecQualityFast {
				value = screenRecQualityHigh
			}
			setStoreString(c, screenRecQualityKey, value)
			setToast("Screen recording quality: " + screenRecQualityLabel(value))
		},
	}
}
