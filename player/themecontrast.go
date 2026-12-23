package main

// themecontrast.go — Settings → Theme & look → Contrast check.
//
// It reads the colours the app is painting right now (the theme, the user's
// colour overrides, high contrast and the colour-blind palettes) and checks:
//   - the three text inks against the page and the three surfaces: 4.5:1,
//     or 7:1 while Increase Contrast is on;
//   - the focus ring against the page and the three surfaces: 3:1, both for
//     normal vision and as protanopia, deuteranopia and tritanopia see them.
//
// Weak pairs are listed in a sheet with their ratio and the ratio they need;
// a theme that passes every check says so in one row. The row's right-hand
// read-out is the summary, so the state is visible without opening the sheet.

import (
	"fmt"
	"math"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// themeContrastSample is the set of colours the check reads.
type themeContrastSample struct {
	Background, Surface, SurfaceAlt, SurfaceRaised sdl.Color
	TextPrimary, TextSecondary, TextTertiary        sdl.Color
	Focus                                           sdl.Color
	// TextMin is the ratio text must reach (4.5, or 7 with Increase Contrast).
	TextMin float64
	// FocusMin is the ratio the focus ring must reach (3.0).
	FocusMin float64
}

// themeContrastIssue is one weak pair. Blind is "" for normal vision, else the
// colour-blind view that sees the pair weakly ("Deuteranopia" and so on).
type themeContrastIssue struct {
	Label string
	Ratio float64
	Min   float64
	Blind string
}

// themeBlindViews are the three simulated colour-blind views, named as the
// Colour-blind palette row names them. The matrices are the Machado et al.
// (2009) severity-1.0 transforms, applied to linear RGB.
var themeBlindViews = []struct {
	name string
	m    [3][3]float64
}{
	{"Protanopia", [3][3]float64{
		{0.152286, 1.052583, -0.204868},
		{0.114503, 0.786281, 0.099216},
		{-0.003882, -0.048116, 1.051998},
	}},
	{"Deuteranopia", [3][3]float64{
		{0.367322, 0.860646, -0.227968},
		{0.280085, 0.672501, 0.047413},
		{-0.011820, 0.042940, 0.968881},
	}},
	{"Tritanopia", [3][3]float64{
		{1.255528, -0.076749, -0.178779},
		{-0.078411, 0.930809, 0.147602},
		{0.004733, 0.691367, 0.303900},
	}},
}

// themeSRGBToLinear and themeLinearToSRGB convert one channel.
func themeSRGBToLinear(v uint8) float64 {
	s := float64(v) / 255
	if s <= 0.04045 {
		return s / 12.92
	}
	return math.Pow((s+0.055)/1.055, 2.4)
}

func themeLinearToSRGB(v float64) uint8 {
	if v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	if v <= 0.0031308 {
		return uint8(math.Round(v * 12.92 * 255))
	}
	return uint8(math.Round((1.055*math.Pow(v, 1/2.4) - 0.055) * 255))
}

// themeBlindSimulate is c as the named colour-blind view sees it.
func themeBlindSimulate(c sdl.Color, m [3][3]float64) sdl.Color {
	r, g, b := themeSRGBToLinear(c.R), themeSRGBToLinear(c.G), themeSRGBToLinear(c.B)
	lin := [3]float64{
		m[0][0]*r + m[0][1]*g + m[0][2]*b,
		m[1][0]*r + m[1][1]*g + m[1][2]*b,
		m[2][0]*r + m[2][1]*g + m[2][2]*b,
	}
	return sdl.Color{R: themeLinearToSRGB(lin[0]), G: themeLinearToSRGB(lin[1]), B: themeLinearToSRGB(lin[2]), A: 255}
}

// themeContrastCheck returns every pair that is weaker than its target.
func themeContrastCheck(s themeContrastSample) []themeContrastIssue {
	textMin := s.TextMin
	if textMin <= 0 {
		textMin = textInkMinContrast
	}
	focusMin := s.FocusMin
	if focusMin <= 0 {
		focusMin = 3.0
	}
	surfaces := []struct {
		name string
		c    sdl.Color
	}{
		{"background", s.Background},
		{"surface", s.Surface},
		{"surface alt", s.SurfaceAlt},
		{"surface raised", s.SurfaceRaised},
	}
	inks := []struct {
		name string
		c    sdl.Color
	}{
		{"Text primary", s.TextPrimary},
		{"Text secondary", s.TextSecondary},
		{"Text tertiary", s.TextTertiary},
	}
	var issues []themeContrastIssue
	for _, ink := range inks {
		for _, surf := range surfaces {
			ratio := wcagContrast(ink.c, surf.c)
			if ratio < textMin {
				issues = append(issues, themeContrastIssue{
					Label: fmt.Sprintf("%s on %s", ink.name, surf.name),
					Ratio: ratio, Min: textMin,
				})
			}
		}
	}
	for _, surf := range surfaces {
		ratio := wcagContrast(s.Focus, surf.c)
		if ratio < focusMin {
			issues = append(issues, themeContrastIssue{
				Label: fmt.Sprintf("Focus ring on %s", surf.name),
				Ratio: ratio, Min: focusMin,
			})
		}
	}
	for _, view := range themeBlindViews {
		ring := themeBlindSimulate(s.Focus, view.m)
		for _, surf := range surfaces {
			seen := themeBlindSimulate(surf.c, view.m)
			ratio := wcagContrast(ring, seen)
			if ratio < focusMin {
				issues = append(issues, themeContrastIssue{
					Label: fmt.Sprintf("Focus ring on %s · %s", surf.name, view.name),
					Ratio: ratio, Min: focusMin, Blind: view.name,
				})
			}
		}
	}
	return issues
}

// liveThemeContrastSample reads the colours on screen now.
func liveThemeContrastSample() themeContrastSample {
	textMin := float64(textInkMinContrast)
	if a11y.increaseContrast {
		textMin = 7.0
	}
	bg, surface, alt, raised := ColorBackground, ColorSurface, ColorSurfaceAlt, ColorSurfaceRaised
	return themeContrastSample{
		Background:    sdl.Color{R: bg.R, G: bg.G, B: bg.B, A: 255},
		Surface:       sdl.Color{R: surface.R, G: surface.G, B: surface.B, A: 255},
		SurfaceAlt:    sdl.Color{R: alt.R, G: alt.G, B: alt.B, A: 255},
		SurfaceRaised: sdl.Color{R: raised.R, G: raised.G, B: raised.B, A: 255},
		TextPrimary:   ColorTextPrimary(),
		TextSecondary: ColorTextSecondary(),
		TextTertiary:  ColorTextTertiary(),
		Focus:         sdl.Color{R: glassFocusRingColour().R, G: glassFocusRingColour().G, B: glassFocusRingColour().B, A: 255},
		TextMin:       textMin,
		FocusMin:      3.0,
	}
}

// liveThemeContrastIssues is the check on the colours on screen now.
func liveThemeContrastIssues() []themeContrastIssue {
	return themeContrastCheck(liveThemeContrastSample())
}

// themeContrastSummary is the row's read-out: "All pairs pass" or the count of
// weak pairs.
func themeContrastSummary(issues []themeContrastIssue) string {
	if len(issues) == 0 {
		return "All pairs pass"
	}
	if len(issues) == 1 {
		return "1 weak pair"
	}
	return fmt.Sprintf("%d weak pairs", len(issues))
}

// themeContrastOptions are the sheet's rows: one per weak pair, or one row
// that says every pair passes.
func themeContrastOptions(c *Config) []setOption {
	var issues []themeContrastIssue
	if c != nil {
		issues = liveThemeContrastIssues()
	}
	if len(issues) == 0 {
		return []setOption{{
			Value: "ok", Label: "All pairs pass",
			Note: "Text and the focus ring read well, including colour-blind views",
		}}
	}
	out := make([]setOption, 0, len(issues))
	for i, issue := range issues {
		out = append(out, setOption{
			Value: fmt.Sprintf("issue-%d", i),
			Label: issue.Label,
			Note:  fmt.Sprintf("%.1f:1, needs %.1f:1", issue.Ratio, issue.Min),
		})
	}
	return out
}

// themeContrastRow is Theme & look → Contrast check. A opens the list of weak
// pairs (or the all-pass note); the row itself carries the summary.
func themeContrastRow() setRow {
	return setRow{
		ID: "themeContrast", Label: "Contrast check", Kind: setKindChoice,
		Detail: setStatic("Checks text, surface and focus colours, including colour-blind views"),
		Value: func(c *Config) string {
			if c == nil {
				return ""
			}
			return strings.TrimSpace(themeContrastSummary(liveThemeContrastIssues()))
		},
		Sheet:      themeContrastOptions,
		SheetTitle: "Contrast check",
		SheetNote:  "Text needs 4.5:1 and the focus ring 3:1",
		// A pick in the report changes nothing; the sheet just closes.
		Choose: func(*Config, string) {},
	}
}
