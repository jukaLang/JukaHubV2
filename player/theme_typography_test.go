package main

// theme_typography_test.go — themes now carry a typeface and a surface recipe
// as well as a palette. These tests keep the catalogue profiles, the theme-file
// schema and the chrome recipes consistent with the renderer.

import (
	"testing"
)

func TestThemeLookProfilesAreValid(t *testing.T) {
	for id, look := range themeLookProfiles {
		if _, ok := themePresets[id]; !ok {
			t.Errorf("themeLookProfiles names %q, which is not a preset", id)
			continue
		}
		if !themeFontValid(look.font) {
			t.Errorf("%s: font %q is not a valid theme font", id, look.font)
		}
		if !themeChromeValid(look.style) {
			t.Errorf("%s: style %q is not a valid surface recipe", id, look.style)
		}
	}
	// A distinctive style must actually differ from the shipped glass recipe.
	distinct := 0
	for _, name := range themeStyleTabOrder {
		p, ok := themePresets[name]
		if !ok {
			continue
		}
		if p.Font != "" || p.Style != "" {
			distinct++
		}
	}
	if distinct < 10 {
		t.Errorf("only %d Styles entries carry a font or surface recipe", distinct)
	}
}

func TestThemeFileCarriesFontAndStyle(t *testing.T) {
	base := themePresets["dark"]
	f := themeFile{
		Name:       "Mono Desk",
		Background: base.Background, ButtonColor: base.ButtonColor,
		LabelColor: base.LabelColor, InputColor: base.InputColor,
		Surface: base.Surface, SurfaceAlt: base.SurfaceAlt,
		SurfaceRaised: base.SurfaceRaised, TextPrimary: base.TextPrimary,
		TextSecondary: base.TextSecondary, TextTertiary: base.TextTertiary,
		BorderSubtle: base.BorderSubtle, BorderDefault: base.BorderDefault,
		BorderFocus: base.BorderFocus, Success: base.Success,
		Warning: base.Warning, Danger: base.Danger, Info: base.Info,
		Overlay: base.Overlay,
		Font:    "sharetechmono",
		Style:   "terminal",
	}
	p, err := f.toPreset()
	if err != nil {
		t.Fatalf("toPreset: %v", err)
	}
	if p.Font != "sharetechmono" || p.Style != "terminal" {
		t.Fatalf("font/style = %q / %q, want sharetechmono / terminal", p.Font, p.Style)
	}
	f.Font = "not-a-font"
	if _, err := f.toPreset(); err == nil {
		t.Error("an unknown font should be rejected")
	}
	f.Font, f.Style = "", "neon"
	if _, err := f.toPreset(); err == nil {
		t.Error("an unknown style should be rejected")
	}
}

func TestThemeChromeRecipesAreDistinct(t *testing.T) {
	previous := themeChrome
	prevContrast := a11y.increaseContrast
	defer func() {
		themeChrome = previous
		a11y.increaseContrast = prevContrast
	}()
	a11y.increaseContrast = false
	applyThemeChrome("glass")
	glassFill, glassEdge, glassRing, glassRadius := themeChromeAlpha(20, false), themeChromeEdgeInk(20).A, themeFocusRingWidth(), themeChromeRadius(20)
	for _, style := range []string{"flat", "outlined", "terminal", "paper", "elevated"} {
		applyThemeChrome(style)
		fill, edge, ring, radius := themeChromeAlpha(20, false), themeChromeEdgeInk(20).A, themeFocusRingWidth(), themeChromeRadius(20)
		if fill == glassFill && edge == glassEdge && ring == glassRing && radius == glassRadius {
			t.Errorf("%s has the same surface recipe as glass", style)
		}
		if fill > 255 || edge > 255 {
			t.Errorf("%s alpha escaped 0..255", style)
		}
	}
	// Increase Contrast always widens the ring, whatever the style asks.
	applyThemeChrome("terminal")
	a11y.increaseContrast = true
	if got := themeFocusRingWidth(); got != 5 {
		t.Errorf("Increase Contrast ring width = %d, want 5", got)
	}
}

func TestApplyThemeColorsInstallsFontAndChrome(t *testing.T) {
	prevChoice, prevTheme := uiFontState.choice, uiFontState.themeChoice
	prevChrome := themeChrome
	defer func() {
		uiFontState.choice, uiFontState.themeChoice = prevChoice, prevTheme
		uiFontState.resolved = false
		themeChrome = prevChrome
	}()
	// An explicit font pick must keep the theme from taking over (and from
	// downloading anything during this test).
	uiFontState.choice = "inter"
	p := themePresets["convert-pipboy"]
	if p.Font == "" || p.Style == "" {
		t.Skip("Pip-Boy style has no font or chrome profile")
	}
	ApplyThemeColors(p)
	if got := uiFontState.themeChoice; got != p.Font {
		t.Errorf("theme font = %q, want %q", got, p.Font)
	}
	if themeChrome != themeChromeStyles[p.Style] {
		t.Errorf("theme chrome = %+v, want %+v", themeChrome, themeChromeStyles[p.Style])
	}
	if got := uiFontFile(); got != "" {
		t.Errorf("explicit Inter pick was overridden by %q", got)
	}
}

func TestThemeAIFontAndStyleKeywords(t *testing.T) {
	for _, tc := range []struct {
		request, font, style string
	}{
		{"make it a pixel font with flat surfaces", "pressstart", "flat"},
		{"use a monospace font and terminal style", "sharetechmono", "terminal"},
		{"rounded font with elevated style", "poppins", "elevated"},
	} {
		spec, ok := themeAIParseLocal(tc.request)
		if !ok {
			t.Errorf("%q: nothing recognised", tc.request)
			continue
		}
		if spec.Font != tc.font || spec.Style != tc.style {
			t.Errorf("%q: font/style = %q/%q, want %q/%q", tc.request, spec.Font, spec.Style, tc.font, tc.style)
		}
		if !themeAISpecHasChange(spec) {
			t.Errorf("%q: spec has no change", tc.request)
		}
	}
}
