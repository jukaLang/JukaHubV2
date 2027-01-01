package main

// theme_glass.go — per-theme glass strength overrides.
//
// A theme file may set "glassFill" and "glassEdge" (0..300 percent; 100 is
// the shipped strength) to override the active surface recipe's fill and edge
// strength for that theme alone. The named style profiles (themechrome.go)
// still own the focus ring, corner roundness and the default strengths; an
// override replaces just that strength, and picking a theme without one puts
// the recipe's own values back. Reduce Transparency, Increase Contrast and
// Glass opacity still win over a theme's strength, as they do over a style.

import "math"

const (
	// themeGlassMin and themeGlassMax bound a theme file's glass strength,
	// in percent of the shipped glass.
	themeGlassMin = 0.0
	themeGlassMax = 300.0
	// themeGlassDefault is the shipped strength: 100% is the glass recipe's
	// own fill and edge alpha.
	themeGlassDefault = 100.0
)

// themeGlassValid reports whether a theme's glass strength is usable: a
// finite number from 0 to 300 percent.
func themeGlassValid(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= themeGlassMin && v <= themeGlassMax
}

// themeGlassScale turns a stored percent into the multiplier themeChrome
// uses (100% = 1).
func themeGlassScale(v float64) float64 { return v / themeGlassDefault }

// themeGlassApply returns p with the theme's fill and edge overrides applied.
// A nil or out-of-range value leaves the style recipe's own strength.
func themeGlassApply(p themeChromeProfile, fill, edge *float64) themeChromeProfile {
	if fill != nil && themeGlassValid(*fill) {
		p.fillScale = themeGlassScale(*fill)
	}
	if edge != nil && themeGlassValid(*edge) {
		p.edgeScale = themeGlassScale(*edge)
	}
	return p
}

// themeGlassClone copies a stored override so a preset and a file never share
// the same float pointer.
func themeGlassClone(v *float64) *float64 {
	if v == nil {
		return nil
	}
	out := *v
	return &out
}

// themeGlassClamp keeps a spec's value inside the valid range; ok is false
// for NaN or an infinity.
func themeGlassClamp(v float64) (float64, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	if v < themeGlassMin {
		return themeGlassMin, true
	}
	if v > themeGlassMax {
		return themeGlassMax, true
	}
	return v, true
}

// themeGlassEqual reports whether two optional strengths are the same,
// treating nil (follow the style recipe) as its own value.
func themeGlassEqual(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
