package main

// incognito.go — Incognito mode: while it is on,
// JukaHub remembers nothing the user typed, watched or opened, and shows a
// clear mark so the user knows.
//
// The toggle lives in Settings and is stored in the user config under the
// "incognito" Custom key, like every other setting. Other modules ask
// incognitoOn() before they record anything; a fresh install is off.

import (
	"strings"
)

const incognitoKey = "incognito"

// incognitoOn reports whether Incognito mode is on for this config.
func incognitoOn(c *Config) bool {
	if c == nil {
		return false
	}
	if v, ok := c.Variables.Custom[incognitoKey]; ok {
		switch t := v.(type) {
		case bool:
			return t
		case string:
			return strings.EqualFold(strings.TrimSpace(t), "true") || strings.TrimSpace(t) == "1"
		}
	}
	return false
}

// incognitoSet turns Incognito mode on or off and saves it.
func incognitoSet(c *Config, on bool) {
	if c == nil {
		return
	}
	if c.Variables.Custom == nil {
		c.Variables.Custom = map[string]interface{}{}
	}
	c.Variables.Custom[incognitoKey] = boolString(on)
	syncVariableOverrides(c)
}

// incognitoSettingsRows is the Settings row for Incognito mode.
func incognitoSettingsRows() []setRow {
	return []setRow{
		{
			ID: "incognito", Label: "Incognito mode", Kind: setKindToggle,
			Detail: func(c *Config) string {
				if incognitoOn(c) {
					return "On: nothing is remembered — no recent searches, no history, no recent plays"
				}
				return "Off: JukaHub remembers searches, history and recent plays as usual"
			},
			Get: func(c *Config) bool { return incognitoOn(c) },
			Set: func(c *Config, on bool) {
				incognitoSet(c, on)
				if on {
					setToast("Incognito mode on — nothing will be remembered")
				} else {
					setToast("Incognito mode off")
				}
			},
		},
	}
}