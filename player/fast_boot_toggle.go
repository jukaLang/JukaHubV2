package main

// fast_boot_toggle.go — Fast boot toggle (ROADMAP_LOG.md).
//
// Toggle fast boot mode from settings.

import (
	"fmt"
)

// fastBootKey stores the toggle.
const fastBootKey = "fast_boot_enabled"

// fastBootEnabled reads the toggle.
func fastBootEnabled(config *Config) bool {
	if config == nil || config.Variables.Custom == nil {
		return false
	}
	if v, ok := config.Variables.Custom[fastBootKey]; ok {
		switch t := v.(type) {
		case bool:
			return t
		case float64:
			return t != 0
		}
	}
	return false
}

// fastBootSet stores the toggle.
func fastBootSet(config *Config, on bool) {
	if config == nil {
		return
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	config.Variables.Custom[fastBootKey] = on
}

// fastBootLabel returns a display label.
func fastBootLabel(on bool) string {
	if on {
		return "Fast boot: on"
	}
	return "Fast boot: off"
}

// fastBootToast returns a toast message.
func fastBootToast(on bool) string {
	if on {
		return "Fast boot enabled"
	}
	return "Fast boot disabled"
}

var _ = fmt.Sprintf