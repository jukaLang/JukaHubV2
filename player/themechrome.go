package main

// themechrome.go — how a theme's surfaces are built, not just what colour they
// are. A style profile changes the strength of glass fills and edges, the
// weight of the focus ring, and how round cards and controls are, so an
// "outlined" terminal and an "elevated" phone launcher feel like different
// interfaces even when they share a palette.
//
// The default ("glass", or empty) is the shipped recipe: every multiplier is
// 1, so themes without a style draw exactly as before.

import (
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// themeChromeProfile is the active theme's surface recipe.
type themeChromeProfile struct {
	fillScale   float64 // multiplies the glass alpha tokens
	edgeScale   float64 // multiplies edge and hairline alphas
	ringWidth   int32   // focus ring width in px; 0 keeps the a11y default (3 or 5)
	radiusScale float64 // multiplies caller-supplied corner radii
	tileRadius  int32   // Home's tile radius when the preset names none (0 = default 20)
}

var themeChrome = themeChromeProfile{fillScale: 1, edgeScale: 1, radiusScale: 1}

// themeChromeStyles are the named surface recipes a theme (or theme file) can
// ask for in its "style" key.
var themeChromeStyles = map[string]themeChromeProfile{
	"":         {fillScale: 1, edgeScale: 1, radiusScale: 1},
	"glass":    {fillScale: 1, edgeScale: 1, radiusScale: 1},
	"flat":     {fillScale: 0.45, edgeScale: 1.15, ringWidth: 2, radiusScale: 0.65, tileRadius: 12},
	"outlined": {fillScale: 0.18, edgeScale: 1.55, ringWidth: 2, radiusScale: 0.35, tileRadius: 6},
	"terminal": {fillScale: 0.22, edgeScale: 1.45, ringWidth: 1, radiusScale: 0.2, tileRadius: 3},
	"paper":    {fillScale: 0.6, edgeScale: 1.2, ringWidth: 2, radiusScale: 0.8, tileRadius: 14},
	"elevated": {fillScale: 1.3, edgeScale: 0.8, ringWidth: 3, radiusScale: 1.2, tileRadius: 22},
}

// themeChromeValid reports whether style is a known surface recipe.
func themeChromeValid(style string) bool {
	_, ok := themeChromeStyles[strings.ToLower(strings.TrimSpace(style))]
	return ok
}

// themePatternValues are the backdrop patterns a theme (or theme file) can
// ask for in its "pattern" key.
var themePatternValues = map[string]bool{
	"scanlines": true,
	"grid":      true,
	"dots":      true,
	"grain":     true,
}

// themePatternValid reports whether pattern is a known backdrop pattern.
func themePatternValid(pattern string) bool {
	if pattern == "" {
		return true
	}
	return themePatternValues[strings.ToLower(strings.TrimSpace(pattern))] == true
}

// applyThemeChrome installs the active theme's surface recipe.
func applyThemeChrome(style string) {
	applyThemeChromeGlass(style, nil, nil)
}

// applyThemeChromeGlass installs the active theme's surface recipe, then
// applies the theme's own glass fill and edge strengths over it
// (theme_glass.go). Nil overrides keep the recipe's own values.
func applyThemeChromeGlass(style string, fill, edge *float64) {
	p, ok := themeChromeStyles[strings.ToLower(strings.TrimSpace(style))]
	if !ok {
		p = themeChromeStyles["glass"]
	}
	themeChrome = themeGlassApply(p, fill, edge)
}

// themeChromeSurfaceAlpha scales a surface fill's alpha for the active style.
// Reduce Transparency's solid surfaces are left alone so the style never
// breaks the opacity setting or readability rules.
func themeChromeSurfaceAlpha(alpha uint8) uint8 {
	if a11y.reduceTransparency || themeChrome.fillScale == 1 {
		return alpha
	}
	v := int(float64(alpha)*themeChrome.fillScale + 0.5)
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

// themeFocusRingWidth is the focus ring's width for the active style. Increase
// Contrast always widens the ring for legibility, whatever the style asks.
func themeFocusRingWidth() int32 {
	if a11y.increaseContrast {
		return max32(glassFocusRingWidth, 5)
	}
	if themeChrome.ringWidth > 0 {
		return themeChrome.ringWidth
	}
	return glassFocusRingWidth
}

// themeChromeRadius scales a corner radius for the active style.
func themeChromeRadius(radius int32) int32 {
	if radius <= 0 || themeChrome.radiusScale == 1 {
		return radius
	}
	r := int32(float64(radius)*themeChrome.radiusScale + 0.5)
	if r < 0 {
		return 0
	}
	if r > homeTileRadiusMax {
		return homeTileRadiusMax
	}
	return r
}

// themeChromeEdgeInk is the active style's edge colour at an alpha token.
func themeChromeEdgeInk(alpha uint8) sdl.Color {
	scale := themeChrome.edgeScale
	if scale == 1 || a11y.reduceTransparency {
		return glassA(alpha)
	}
	v := int(float64(alpha)*scale + 0.5)
	if v < 0 {
		v = 0
	}
	if v > 255 {
		v = 255
	}
	return glassA(uint8(v))
}
