package main

// bootthemelink.go — pair a boot animation with a theme (ROADMAP_LOG.md,
// ZyperOS).
//
// Settings → General → Link boot animation to theme saves the boot animation
// the active theme uses in variables.Custom.bootStyleByTheme, a JSON object
// keyed by theme preset name ("synthwave": "cinematic"). While a theme has a
// link, bootStyleSetting returns the linked style, and the Boot animation row
// edits that link rather than the global choice. Unlinking brings the global
// bootStyle choice back. Without a link, nothing changes.

import (
	"encoding/json"
	"fmt"
	"strings"
)

// bootStyleThemeLinkKey is the Custom setting that holds the links.
const bootStyleThemeLinkKey = "bootStyleByTheme"

// bootStyleActiveTheme is the theme preset in force, in lower case, or "" when
// no preset has been picked.
func bootStyleActiveTheme(c *Config) string {
	if c == nil {
		return ""
	}
	v, ok := customString(c.Variables.Custom, "theme_preset")
	if !ok {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(v))
}

// bootStyleThemeLinkMap reads the theme → style links. A stored JSON string and
// an already-parsed object (a config written by hand or the web builder) both
// work; a broken value reads as no links.
func bootStyleThemeLinkMap(c *Config) map[string]string {
	out := map[string]string{}
	if c == nil {
		return out
	}
	raw, ok := customValue(c.Variables.Custom, bootStyleThemeLinkKey)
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

// bootStyleThemeChoice normalises a stored style word (single style, several,
// Surprise me or None) to the form the rest of bootstyles.go uses. A value it
// does not know reads as "" (no style).
func bootStyleThemeChoice(v string) string {
	switch s := strings.ToLower(strings.TrimSpace(v)); s {
	case bootStyleCinematic, bootStyleRoll, bootStyleImage, bootStyleClassic, bootStyleRandom, bootStyleNone:
		return s
	default:
		if set := bootStyleParseSet(s); len(set) > 0 {
			return bootStyleJoin(set)
		}
	}
	return ""
}

// bootStyleLinkedForTheme is the normalised boot animation linked to theme, or
// "" when there is none.
func bootStyleLinkedForTheme(c *Config, theme string) string {
	theme = strings.ToLower(strings.TrimSpace(theme))
	if theme == "" {
		return ""
	}
	raw, ok := bootStyleThemeLinkMap(c)[theme]
	if !ok {
		return ""
	}
	return bootStyleThemeChoice(raw)
}

// bootStyleThemeLinkSet saves style under theme, or removes the link when
// style is "". The links are written as a JSON object string in Custom.
func bootStyleThemeLinkSet(c *Config, theme, style string) {
	if c == nil {
		return
	}
	theme = strings.ToLower(strings.TrimSpace(theme))
	if theme == "" {
		return
	}
	m := bootStyleThemeLinkMap(c)
	choice := bootStyleThemeChoice(style)
	if choice == "" {
		delete(m, theme)
	} else {
		m[theme] = choice
	}
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	setStoreString(c, bootStyleThemeLinkKey, string(b))
}

// bootStyleThemeName is the display name of a theme key, for toasts and the
// row's detail line. The stored "dark" is the fallback name of an unknown key.
func bootStyleThemeName(theme string) string {
	t := strings.ToLower(strings.TrimSpace(theme))
	if t == "" {
		return "default theme"
	}
	p, ok := themePresets[t]
	if !ok || p.Name == "" {
		return t
	}
	return p.Name
}

// bootStyleThemeValueLabel names a stored or linked style in the row's value.
func bootStyleThemeValueLabel(v string) string {
	switch v {
	case "":
		return "Not linked"
	case bootStyleNone:
		return "None"
	case bootStyleRandom:
		return "Surprise me"
	}
	return bootStyleSetLabel(bootStyleParseSet(v))
}

// bootStyleThemeLinkDetail is the line under "Link boot animation to theme".
func bootStyleThemeLinkDetail(c *Config) string {
	theme := bootStyleActiveTheme(c)
	if theme == "" {
		return "Pick a theme preset first; A links this theme's boot animation to it"
	}
	if linked := bootStyleLinkedForTheme(c, theme); linked != "" {
		return fmt.Sprintf("Plays while %s is active; Boot animation edits this link", bootStyleThemeName(theme))
	}
	return "A links the boot animation to " + bootStyleThemeName(theme) + ": it plays whenever that theme is active"
}

// bootStyleThemeLinkValue is the right-hand reading: the linked style, or
// "Not linked".
func bootStyleThemeLinkValue(c *Config) string {
	return bootStyleThemeValueLabel(bootStyleLinkedForTheme(c, bootStyleActiveTheme(c)))
}

// bootStyleThemeLinkOpen is A on the row: link the active theme to its current
// boot animation, or remove an existing link.
func bootStyleThemeLinkOpen(c *Config) {
	if c == nil {
		return
	}
	theme := bootStyleActiveTheme(c)
	if theme == "" {
		setToast("Pick a theme preset first, then link it")
		return
	}
	name := bootStyleThemeName(theme)
	if linked := bootStyleLinkedForTheme(c, theme); linked != "" {
		bootStyleThemeLinkSet(c, theme, "")
		setToast("Boot animation unlinked from " + name)
		return
	}
	style := bootStyleSetting(c)
	bootStyleThemeLinkSet(c, theme, style)
	setToast("Boot animation linked to " + name + ": " + bootStyleThemeValueLabel(style))
}

// bootStyleStore writes a boot animation choice from the Boot animation row.
// While the active theme is linked, the choice goes into that link, so the row
// edits the animation the linked theme plays; otherwise it writes the global
// bootStyle setting.
func bootStyleStore(c *Config, value string) {
	if c == nil {
		return
	}
	if theme := bootStyleActiveTheme(c); theme != "" && bootStyleLinkedForTheme(c, theme) != "" {
		bootStyleThemeLinkSet(c, theme, value)
		return
	}
	if console := bootStyleActiveConsole(c); console != "" && bootStyleLinkedForConsole(c, console) != "" {
		bootStyleConsoleLinkSet(c, console, value)
		return
	}
	setStoreString(c, bootStyleKey, value)
}
