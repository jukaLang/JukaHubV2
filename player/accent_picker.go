package main

// accent_picker.go — Custom accent color picker (ROADMAP_LOG.md).
//
// Let the user pick a custom accent color.

import (
	"fmt"
	"strings"
)

// accentPickerKey stores the chosen hex color.
const accentPickerKey = "custom_accent_color"

// accentPickerDefault is the default accent.
const accentPickerDefault = "#4F8EF7"

// normaliseAccentColor validates a hex color.
func normaliseAccentColor(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "#") {
		s = "#" + s
	}
	if len(s) != 7 {
		return ""
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return ""
		}
	}
	return strings.ToUpper(s)
}

// accentPickerFromConfig reads the chosen color.
func accentPickerFromConfig(config *Config) string {
	if config == nil || config.Variables.Custom == nil {
		return accentPickerDefault
	}
	if v, ok := config.Variables.Custom[accentPickerKey]; ok {
		if s, ok := v.(string); ok {
			if c := normaliseAccentColor(s); c != "" {
				return c
			}
		}
	}
	return accentPickerDefault
}

// applyAccentPicker toasts the chosen accent on launch.
func applyAccentPicker(game libraryGame) {
	if appConfig == nil {
		return
	}
	ShowToast("Accent: "+accentPickerFromConfig(appConfig), ToastKindInfo)
}

// accentPickerLabel returns a display label.
func accentPickerLabel(color string) string {
	if color == "" {
		color = accentPickerDefault
	}
	return fmt.Sprintf("Accent: %s", color)
}

func init() {
	gameLaunchRegisterPrepare(func(launcher string, game libraryGame) {
		applyAccentPicker(game)
	})
}