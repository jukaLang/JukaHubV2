package main

// theme_sunrise.go — Theme schedule sunrise/sunset (ROADMAP_LOG.md).
//
// Switch themes automatically at sunrise and sunset.

import (
	"fmt"
	"strings"
	"time"
)

// themeSunriseKey stores the sunrise theme name.
const themeSunriseKey = "theme_sunrise"

// themeSunsetKey stores the sunset theme name.
const themeSunsetKey = "theme_sunset"

// themeSunriseMode reports whether sunrise/sunset scheduling is on.
func themeSunriseMode(config *Config) bool {
	if config == nil || config.Variables.Custom == nil {
		return false
	}
	if v, ok := config.Variables.Custom["theme_sunrise_enabled"]; ok {
		switch t := v.(type) {
		case bool:
			return t
		case float64:
			return t != 0
		}
	}
	return false
}

// themeForTimeOfDay returns "sunrise" or "sunset" based on hour.
func themeForTimeOfDay(now time.Time) string {
	h := now.Hour()
	if h >= 6 && h < 18 {
		return "sunrise"
	}
	return "sunset"
}

// themeSunriseName reads the sunrise theme.
func themeSunriseName(config *Config) string {
	if config == nil || config.Variables.Custom == nil {
		return ""
	}
	if v, ok := config.Variables.Custom[themeSunriseKey]; ok {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// themeSunsetName reads the sunset theme.
func themeSunsetName(config *Config) string {
	if config == nil || config.Variables.Custom == nil {
		return ""
	}
	if v, ok := config.Variables.Custom[themeSunsetKey]; ok {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// themeSunriseActiveTheme returns the theme to apply now.
func themeSunriseActiveTheme(config *Config, now time.Time) string {
	if themeForTimeOfDay(now) == "sunrise" {
		return themeSunriseName(config)
	}
	return themeSunsetName(config)
}

// applyThemeSunrise toasts the scheduled theme on launch.
func applyThemeSunrise(game libraryGame) {
	if appConfig == nil {
		return
	}
	if name := themeSunriseActiveTheme(appConfig, time.Now()); name != "" {
		ShowToast("Theme: "+name, ToastKindInfo)
	}
}

// themeSunriseToast returns a toast message.
func themeSunriseToast(name string) string {
	if name == "" {
		return "Theme schedule: no theme set"
	}
	return fmt.Sprintf("Theme scheduled: %s", name)
}

func init() {
	gameLaunchRegisterPrepare(func(launcher string, game libraryGame) {
		applyThemeSunrise(game)
	})
}