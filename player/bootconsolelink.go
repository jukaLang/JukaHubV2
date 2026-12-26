package main

// bootconsolelink.go — pair a boot animation with a console (ROADMAP_LOG.md,
// ZyperOS). Mirrors bootthemelink.go, keyed by console name instead of theme.

import (
	"encoding/json"
	"strings"
)

// bootStyleConsoleLinkKey is the Custom setting that holds the console links.
const bootStyleConsoleLinkKey = "bootStyleByConsole"

// bootStyleConsoleOverride is the console in force for this launch, set by the
// launch path (the resumed game's console, or the newest recent game's). It
// wins over anything stored in Custom, so a per-console boot animation can
// follow the game being played. Empty means "resolve from Custom or recent
// games".
var bootStyleConsoleOverride string

// bootStyleConsoleOverrideSet records the console in force for this launch.
func bootStyleConsoleOverrideSet(console string) {
	bootStyleConsoleOverride = strings.TrimSpace(console)
}

// bootStyleActiveConsole is the console in force, in lower case, or "" when no
// console has been picked. It reads the launch override first, then a stored
// Custom key (mirroring theme_preset), then the resumed game's console.
func bootStyleActiveConsole(c *Config) string {
	if v := strings.TrimSpace(bootStyleConsoleOverride); v != "" {
		return strings.ToLower(v)
	}
	if c != nil && c.Variables.Custom != nil {
		for _, key := range []string{
			"console_preset", "active_console", "boot_console", "launch_console",
			"last_console", "lastConsole", "lastPlayedConsole", "console",
			"current_console", "activeConsole",
		} {
			if v, ok := customString(c.Variables.Custom, key); ok {
				if s := strings.TrimSpace(v); s != "" {
					return strings.ToLower(s)
				}
			}
		}
	}
	// The power-on resume names the console it is bringing back.
	if quickBoot.pending && strings.TrimSpace(quickBoot.marker.System) != "" {
		return strings.ToLower(strings.TrimSpace(quickBoot.marker.System))
	}
	return ""
}

// bootStyleConsoleLinkMap reads the console → style links.
func bootStyleConsoleLinkMap(c *Config) map[string]string {
	out := map[string]string{}
	if c == nil {
		return out
	}
	raw, ok := customValue(c.Variables.Custom, bootStyleConsoleLinkKey)
	if !ok || raw == nil {
		return out
	}
	switch m := raw.(type) {
	case map[string]interface{}:
		for k, v := range m {
			if s, ok := v.(string); ok {
				out[strings.ToLower(strings.TrimSpace(k))] = s
			}
		}
	case string:
		if err := json.Unmarshal([]byte(m), &out); err != nil {
			return map[string]string{}
		}
		for k, v := range out {
			out[strings.ToLower(strings.TrimSpace(k))] = v
		}
	}
	return out
}

// bootStyleLinkedForConsole is the normalised boot animation linked to a
// console, or "" when there is none.
func bootStyleLinkedForConsole(c *Config, console string) string {
	console = strings.ToLower(strings.TrimSpace(console))
	if console == "" {
		return ""
	}
	raw, ok := bootStyleConsoleLinkMap(c)[console]
	if !ok {
		return ""
	}
	return bootStyleThemeChoice(raw)
}

// bootStyleConsoleLinkSet saves style under console, or removes the link when
// style is "".
func bootStyleConsoleLinkSet(c *Config, console, style string) {
	if c == nil {
		return
	}
	console = strings.ToLower(strings.TrimSpace(console))
	if console == "" {
		return
	}
	m := bootStyleConsoleLinkMap(c)
	choice := bootStyleThemeChoice(style)
	if choice == "" {
		delete(m, console)
	} else {
		m[console] = choice
	}
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	setStoreString(c, bootStyleConsoleLinkKey, string(b))
}

// bootStyleSettingForConsole is an explicit spelling of bootStyleSetting with a
// console argument, for callers and tests that name the console.
func bootStyleSettingForConsole(c *Config, console string) string {
	return bootStyleSetting(c, console)
}

// bootStyleResolveForConsole mirrors bootStyleResolve with a console argument.
func bootStyleResolveForConsole(c *Config, console string, motion, quick bool) bootStyleRun {
	return bootStyleResolve(c, motion, quick, console)
}

// bootStyleConsoleSetting is an alias for bootStyleSetting.
func bootStyleConsoleSetting(c *Config, console ...string) string {
	return bootStyleSetting(c, console...)
}
