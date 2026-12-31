package main

// theme_modern_test.go — every shipped theme holds the modern palette and the
// modern look settings, so the Colour, Styles and Experience tabs of Settings
// → Theme & look can show and apply it. A theme added without a token, or a
// conversion without a layout, would otherwise fall back to the shipped values
// silently; this turns that into a test failure.

import (
	"strings"
	"testing"
)

// themeModernColourOK accepts the two colour forms a preset may use: opaque
// #RRGGBB and #RRGGBBAA, as docs/THEMES.md promises.
func themeModernColourOK(raw string) bool {
	h := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if len(h) != 6 && len(h) != 8 {
		return false
	}
	for _, ch := range h {
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') && (ch < 'A' || ch > 'F') {
			return false
		}
	}
	return true
}

func themeModernColours() []struct {
	name  string
	value func(ThemePreset) string
} {
	return []struct {
		name  string
		value func(ThemePreset) string
	}{
		{"background", func(p ThemePreset) string { return p.Background }},
		{"buttonColor", func(p ThemePreset) string { return p.ButtonColor }},
		{"labelColor", func(p ThemePreset) string { return p.LabelColor }},
		{"inputColor", func(p ThemePreset) string { return p.InputColor }},
		{"surface", func(p ThemePreset) string { return p.Surface }},
		{"surfaceAlt", func(p ThemePreset) string { return p.SurfaceAlt }},
		{"surfaceRaised", func(p ThemePreset) string { return p.SurfaceRaised }},
		{"textPrimary", func(p ThemePreset) string { return p.TextPrimary }},
		{"textSecondary", func(p ThemePreset) string { return p.TextSecondary }},
		{"textTertiary", func(p ThemePreset) string { return p.TextTertiary }},
		{"borderSubtle", func(p ThemePreset) string { return p.BorderSubtle }},
		{"borderDefault", func(p ThemePreset) string { return p.BorderDefault }},
		{"borderFocus", func(p ThemePreset) string { return p.BorderFocus }},
		{"success", func(p ThemePreset) string { return p.Success }},
		{"warning", func(p ThemePreset) string { return p.Warning }},
		{"danger", func(p ThemePreset) string { return p.Danger }},
		{"info", func(p ThemePreset) string { return p.Info }},
		{"overlay", func(p ThemePreset) string { return p.Overlay }},
	}
}

// TestShippedThemesCarryEveryModernColour keeps a palette complete: each of the
// eighteen colour tokens the UI paints must be there and parse.
func TestShippedThemesCarryEveryModernColour(t *testing.T) {
	for _, name := range ListThemePresets() {
		p := themePresets[name]
		for _, field := range themeModernColours() {
			raw := strings.TrimSpace(field.value(p))
			if raw == "" {
				t.Errorf("%s: %s is empty", name, field.name)
				continue
			}
			if !themeModernColourOK(raw) {
				t.Errorf("%s: %s = %q is not a colour", name, field.name, raw)
			}
		}
	}
}

// TestShippedThemesCarryModernLookSettings keeps the console look in the
// optional fields consistent with the settings that install it: a conversion
// names its layout and summary, a carousel style is one the renderer knows, a
// tile radius is in range, and a second ring colour needs a first.
func TestShippedThemesCarryModernLookSettings(t *testing.T) {
	knownArrangement := map[string]bool{
		"":                       true, // a colour preset leaves Home alone
		homeArrangementCustom:    true,
		homeArrangementGrid:      true,
		homeArrangementCarousel:  true,
		homeArrangementWidgets:   true,
		homeArrangementDashboard: true,
		homeArrangementTabs:      true,
	}
	for _, name := range ListThemePresets() {
		p := themePresets[name]
		if p.Kind == themeKindConversion {
			if strings.TrimSpace(p.Summary) == "" {
				t.Errorf("%s: conversion has no summary", name)
			}
			if !knownArrangement[p.Arrangement] {
				t.Errorf("%s: conversion arrangement %q is not a Home layout", name, p.Arrangement)
			}
		}
		if style := strings.TrimSpace(p.CarouselStyle); style != "" {
			if style != strings.ToLower(style) {
				t.Errorf("%s: carousel style %q is not lowercase", name, style)
			}
			// Switch and Library keep their own flag rather than a
			// normalised name, so they are valid without one.
			if normalizeCarouselStyle(style) == "" && !homeIsSwitchHomeStyle(style) && !homeIsLibraryStyle(style) {
				t.Errorf("%s: carousel style %q is not one the renderer knows", name, style)
			}
		}
		if p.TileRadius < 0 || p.TileRadius > homeTileRadiusMax {
			t.Errorf("%s: tile radius %d is outside 0..%d", name, p.TileRadius, homeTileRadiusMax)
		}
		if p.FocusRing != "" {
			if _, ok := parseHexColor(p.FocusRing); !ok {
				t.Errorf("%s: focusRing %q is not a colour", name, p.FocusRing)
			}
		}
		if p.FocusRing2 != "" {
			if p.FocusRing == "" {
				t.Errorf("%s: focusRing2 without focusRing", name)
			} else if _, ok := parseHexColor(p.FocusRing2); !ok {
				t.Errorf("%s: focusRing2 %q is not a colour", name, p.FocusRing2)
			}
		}
	}
}

// TestThemeSettingsOrderingIsComplete keeps the Settings tabs able to reach
// every built-in: the curated Styles order names real conversions, and every
// id in the canonical order exists.
func TestThemeSettingsOrderingIsComplete(t *testing.T) {
	for _, id := range themeStyleTabOrder {
		p, ok := themePresets[id]
		if !ok {
			t.Errorf("Styles order names %q, which is not a preset", id)
			continue
		}
		if p.Kind != themeKindConversion || !themePresetIsStyle(id) {
			t.Errorf("Styles order names %q, which is not a distinctive style", id)
		}
	}
	listed := make(map[string]bool, len(themeStyleTabOrder))
	for _, id := range themeStyleTabOrder {
		listed[id] = true
	}
	for _, name := range ListThemePresets() {
		if themePresetIsStyle(name) && !listed[name] {
			t.Errorf("style %q is not in the Settings → Styles order", name)
		}
	}
	seen := make(map[string]bool, len(themePresetOrder))
	for _, id := range themePresetOrder {
		if seen[id] {
			t.Errorf("themePresetOrder lists %q twice", id)
		}
		seen[id] = true
		if _, ok := themePresets[id]; !ok {
			t.Errorf("themePresetOrder names %q, which is not a preset", id)
		}
	}
}

// TestPS3StyleIsATheme checks the cross media bar is a full theme: a palette in
// the Colour tab, a conversion in Styles, and the console look the renderer
// switches on.
func TestPS3StyleIsATheme(t *testing.T) {
	colour, ok := themePresets["ps3"]
	if !ok {
		t.Fatal("the ps3 palette is missing")
	}
	if colour.Kind != themeKindColour || colour.Arrangement != "" || colour.CarouselStyle != "" {
		t.Fatalf("ps3 palette changes Home: %+v", colour)
	}
	style, ok := themePresets["convert-ps3"]
	if !ok {
		t.Fatal("PS3 Style is missing")
	}
	if style.Kind != themeKindConversion || style.Arrangement != homeArrangementCarousel {
		t.Fatalf("PS3 Style is not a Carousel conversion: %+v", style)
	}
	if style.CarouselStyle != homeCarouselPS3 || normalizeCarouselStyle(style.CarouselStyle) != homeCarouselPS3 {
		t.Fatalf("PS3 Style carousel = %q", style.CarouselStyle)
	}
	if normalizeCarouselStyle("xmb") != homeCarouselPS3 {
		t.Fatal("the xmb alias does not reach the PS3 style")
	}
	if !themePresetIsStyle("convert-ps3") {
		t.Fatal("PS3 Style is not treated as a style")
	}
}

// TestPS3CrossMediaBarGeometry checks the bar's column stays inside Home and
// that Up and Down walk it while Left and Right step off it.
func TestPS3CrossMediaBarGeometry(t *testing.T) {
	previous := homeConsoleLook.carousel
	defer func() { homeConsoleLook.carousel = previous }()
	homeConsoleLook.carousel = homeCarouselPS3
	for _, size := range [][2]int32{{1280, 720}, {1024, 768}} {
		h := retroTestLayout(size[0], size[1], 9, 4)
		shown := 0
		for i := range h.dyn.tiles {
			r, ok := h.retroTileRect(i)
			if !ok {
				continue
			}
			shown++
			if r.W <= 0 || r.H <= 0 || r.X < 0 || r.X+r.W > h.Width ||
				r.Y < 148 || r.Y+r.H >= 650*h.Height/HomeBaseHeight {
				t.Errorf("%dx%d PS3 tile %d escaped the body: %+v", h.Width, h.Height, i, r)
			}
		}
		if shown != 5 {
			t.Errorf("%dx%d PS3 shows %d tiles, want the 5 around the crossing", h.Width, h.Height, shown)
		}
	}
	h := retroTestLayout(1280, 720, 9, 4)
	if next, ok := h.retroStepFrom(h.dyn.tiles[4].ID, 4, FocusDown); !ok || next != h.dyn.tiles[5].ID {
		t.Fatalf("PS3 down did not walk the column: %q, %v", next, ok)
	}
	if _, ok := h.retroStepFrom(h.dyn.tiles[0].ID, 0, FocusUp); ok {
		t.Fatal("PS3 up at the first item should reach the top bar")
	}
	if _, ok := h.retroStepFrom(h.dyn.tiles[4].ID, 4, FocusLeft); ok {
		t.Fatal("PS3 left should step off the column")
	}
}

// TestPlayStationCarouselStylesAreAllRetro checks every PlayStation style is
// one the retro Home draw and the tile hit test handle.
func TestPlayStationCarouselStylesAreAllRetro(t *testing.T) {
	for _, style := range []string{homeCarouselPS1, homeCarouselPS2, homeCarouselPS3, homeCarouselPSP} {
		if !homeRetroStyle(style) {
			t.Errorf("%q is not handled as a retro style", style)
		}
	}
	for _, c := range themeRetroConversions {
		if _, ok := themePresets[c.palette]; !ok {
			t.Errorf("%s: palette %q is missing", c.key, c.palette)
		}
		// A PlayStation style must be one the retro Home draws; other
		// conversions may use the shelf, strip or hub.
		if strings.HasPrefix(c.carousel, "ps") && !homeRetroStyle(c.carousel) {
			t.Errorf("%s: carousel %q is not a retro style", c.key, c.carousel)
		}
	}
}
