package main

// bootconsolelink.go — pair a boot animation with a console (ROADMAP_LOG.md,
// ZyperOS). Mirrors bootthemelink.go, keyed by console name instead of theme.

import (
	"encoding/json"
	"strings"
)

// bootStyleConsoleLinkKey is the Custom setting that holds the console links.
const bootStyleConsoleLinkKey = "bootStyleByConsole"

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
