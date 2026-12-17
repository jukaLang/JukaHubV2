package main

// jukalinux_metrics.go — every size the JukaLinux desktop lays out with, in
// one place, and what the device in hand can do.
//
// The desktop was drawn with fixed pixels: a 36 px title bar, 32 px keyboard
// keys, 44 px shelf icons. That is 3 mm on the Smart Pro's 4.96" panel and
// 2 mm on a Brick's 3.2" one, and none of it grew with the text size, so at
// the largest text a key's label was taller than its key. Now:
//
//   - a size is authored for the reference panel (the Smart Pro: 1280x720 at
//     4.96", 296 px per inch) and scaled by the panel's density, so it is the
//     same number of millimetres on every handheld (jlxS). A PC window, a TV
//     and a panel nobody has measured are density 1: nothing changes there;
//   - a box that holds text is never smaller than its text: its height comes
//     from the font's own line height, after the legibility floor and the
//     accessibility text size (the row, button, key and bar sizes below);
//   - text is drawn in the design scale's five roles (FontForRole), and on a
//     panel so dense that a role would be less than jlxMinTextShare of its
//     size on the reference panel, the next role up that is large enough is
//     drawn instead (jlxRoleLift). The 1024-wide canvas scales type down to
//     0.8 while a Brick's pixels are a third smaller, so without this a file
//     name there was 0.8 mm tall.
//
// The same file answers "does this device have sticks, a pointer, a
// keyboard", because the hints must name only what is there (ADR 0003).
//
// Nothing here was measured on a device: the panel sizes are the table's
// (devicedrivers.go), and the arithmetic is tested in jukalinux_test.go.

import (
	"math"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// The roles text is drawn in, smallest first. jlxFont takes their names.
const (
	jlxRoleCaption = iota
	jlxRoleLabel
	jlxRoleBody
	jlxRoleHeading
	jlxRoleTitle
	jlxRoleCount
)

const (
	// jlxRefPPI is the reference panel's density: the Smart Pro, 1280x720 on
	// 4.96 inches.
	jlxRefPPI = 296.1
	// jlxMaxDensity bounds the scale for a panel the table gets wrong.
	jlxMaxDensity = 1.5
	// jlxMinTextShare: text may be this share of its physical size on the
	// reference panel, not less. 0.7 lifts the roles on a Brick (3.2") and
	// leaves a Brick Pro (3.95") as it is.
	jlxMinTextShare = 0.7
)

var jlxRoleTypes = [jlxRoleCount]TypeRole{TypeCaption, TypeLabel, TypeBody, TypeHeading, TypeTitle}

// jlxMetrics is the layout of one frame. Sizes are canvas pixels.
type jlxMetrics struct {
	w, h    int32
	density float64
	// compact: a handheld's own small panel. New windows open on half there.
	compact bool
	// lift[r] is the role that role r is drawn in on this panel.
	lift  [jlxRoleCount]int
	fonts [jlxRoleCount]*ttf.Font
	lineH [jlxRoleCount]int32

	pad, gap int32 // the common inset and the space between controls
	border   int32 // a window's frame
	radius   int32
	titleH   int32 // a window's title bar
	titleBtn int32 // a title-bar button's width
	grip     int32 // the resize corner
	bar      int32 // the shelf's thickness
	shelfBtn int32 // a shelf icon
	icon     int32 // an icon beside a label
	btnH     int32 // a button with a label
	rowH     int32 // a one-line list row
	row2H    int32 // a row with a title and a detail line
	menuRowH int32
	fieldH   int32 // a text field
	keyH     int32 // a key of the on-screen keyboard
	tile     int32 // a desktop icon's tile
}

var jlxMetricsNow jlxMetrics

// jlxPanelHW is the device's panel as the metrics see it: its pixels, its
// diagonal in inches, and whether it is a handheld's own screen (not a TV).
// A variable, so a test can lay the desktop out for a Brick on any host.
var jlxPanelHW = func() (w, h int32, inch float64, handheld bool) {
	hw := deviceHardwareCurrent()
	return hw.PanelW, hw.PanelH, hw.PanelInch, P().IsHandheld() && !tvModeActive.Load()
}

// jlxDensityFor is how much larger a size is drawn on a panel than on the
// reference one, so that it is the same physical size: 1 for a canvas that is
// not the device's own measured panel.
func jlxDensityFor(canvasW, canvasH, panelW, panelH int32, inch float64) float64 {
	if inch <= 0 || panelW <= 0 || panelH <= 0 || canvasW != panelW || canvasH != panelH {
		return 1
	}
	ppi := math.Hypot(float64(panelW), float64(panelH)) / inch
	d := ppi / jlxRefPPI
	if d < 1 {
		return 1
	}
	if d > jlxMaxDensity {
		return jlxMaxDensity
	}
	return d
}

// jlxRoleLift picks, for each role, the role it is drawn in: itself, or the
// first larger one whose size on this panel is at least jlxMinTextShare of
// the role's size on the reference panel. sizes are the roles' pixel sizes on
// this canvas before the accessibility scale, so the user's own text size
// still applies on top of the answer.
func jlxRoleLift(density float64, sizes [jlxRoleCount]int) [jlxRoleCount]int {
	var lift [jlxRoleCount]int
	for r := 0; r < jlxRoleCount; r++ {
		lift[r] = r
		if density <= 1 {
			continue
		}
		want := float64(jlxRoleTypes[r].Size()) * jlxMinTextShare * density
		pick := jlxRoleCount - 1
		for j := r; j < jlxRoleCount; j++ {
			if float64(sizes[j]) >= want-0.01 {
				pick = j
				break
			}
		}
		lift[r] = pick
	}
	return lift
}

// jlxMetricsRefresh makes the metrics match the canvas, the panel and the
// text size. It runs at the top of every frame and costs five font lookups
// when nothing changed; a new text size, canvas or font face rebuilds them.
func jlxMetricsRefresh(config *Config) *jlxMetrics {
	m := &jlxMetricsNow
	if config == nil {
		if m.w == 0 {
			jlxMetricsBuild(m, nil)
		}
		return m
	}
	stale := m.w != screenWidth || m.h != screenHeight
	if !stale {
		for r := 0; r < jlxRoleCount; r++ {
			if FontForRole(config, jlxRoleTypes[m.lift[r]]) != m.fonts[r] {
				stale = true
				break
			}
		}
	}
	if stale {
		jlxMetricsBuild(m, config)
	}
	return m
}

// jlxM is the current metrics, built on first use.
func jlxM() *jlxMetrics {
	m := &jlxMetricsNow
	if m.w != screenWidth || m.h != screenHeight {
		jlxMetricsBuild(m, appConfig)
	}
	return m
}

func jlxMetricsBuild(m *jlxMetrics, config *Config) {
	pw, ph, inch, handheld := jlxPanelHW()
	*m = jlxMetrics{w: screenWidth, h: screenHeight}
	m.density = jlxDensityFor(screenWidth, screenHeight, pw, ph, inch)
	m.compact = handheld
	var sizes [jlxRoleCount]int
	for r := 0; r < jlxRoleCount; r++ {
		sizes[r] = uiLegibleFontSize(int(jlxRoleTypes[r].Size()))
	}
	m.lift = jlxRoleLift(m.density, sizes)
	for r := 0; r < jlxRoleCount; r++ {
		// A line height for a canvas with no fonts (a test without SDL_ttf):
		// the usual ratio of the face.
		m.lineH[r] = int32(sizes[m.lift[r]]*5/4) + 1
		if config == nil {
			continue
		}
		if f := FontForRole(config, jlxRoleTypes[m.lift[r]]); f != nil {
			m.fonts[r] = f
			m.lineH[r] = int32(f.Height())
		}
	}
	s := func(n int32) int32 { return jlxScale(n, m.density) }
	atLeast := func(a, b int32) int32 {
		if a > b {
			return a
		}
		return b
	}
	m.pad = s(8)
	m.gap = s(6)
	m.border = atLeast(2, s(2))
	m.radius = s(10)
	m.icon = atLeast(s(18), m.lineH[jlxRoleLabel]*4/5)
	m.titleH = atLeast(s(36), m.lineH[jlxRoleLabel]+s(12))
	m.titleBtn = atLeast(s(36), m.titleH)
	m.grip = s(22)
	m.btnH = atLeast(s(30), m.lineH[jlxRoleLabel]+s(10))
	m.rowH = atLeast(s(36), m.lineH[jlxRoleBody]+s(14))
	m.row2H = atLeast(s(52), m.lineH[jlxRoleBody]+m.lineH[jlxRoleCaption]+s(14))
	m.menuRowH = atLeast(s(36), m.lineH[jlxRoleBody]+s(12))
	m.fieldH = atLeast(s(40), m.lineH[jlxRoleBody]+s(16))
	m.keyH = atLeast(s(36), m.lineH[jlxRoleHeading]+s(8))
	m.bar = atLeast(s(60), m.lineH[jlxRoleLabel]+m.lineH[jlxRoleCaption]+s(14))
	m.shelfBtn = m.bar - 2*s(8)
	m.tile = s(60)
}

// jlxMetricsReset makes the next frame work the sizes out again: the panel
// may have changed (a TV plugged in while the desktop was down).
func jlxMetricsReset() {
	jlxMetricsNow.w = 0
}

// jlxScale is a size authored for the reference panel on a panel of the
// given density.
func jlxScale(n int32, density float64) int32 {
	if density == 1 {
		return n
	}
	return int32(math.Round(float64(n) * density))
}

// jlxS scales a size authored for the reference panel to this panel.
func jlxS(n int32) int32 {
	return jlxScale(n, jlxM().density)
}

// jlxUnscale is jlxS backwards: a size in this panel's pixels as it would be
// authored for the reference panel.
func jlxUnscale(n int32) int32 {
	d := jlxM().density
	if d == 1 {
		return n
	}
	return int32(math.Round(float64(n) / d))
}

// jlxRoleIndex is the role a font name stands for. "small", "medium" and
// "large" are the names setup and sign-in were written in.
func jlxRoleIndex(name string) int {
	switch name {
	case "caption":
		return jlxRoleCaption
	case "label":
		return jlxRoleLabel
	case "body", "small":
		return jlxRoleBody
	case "heading", "medium":
		return jlxRoleHeading
	case "title", "large":
		return jlxRoleTitle
	}
	return jlxRoleBody
}

// jlxFont resolves a role's font for this panel: the role's own face from the
// design scale (design.go), or the larger one a dense panel is given.
func jlxFont(config *Config, name string) *ttf.Font {
	if config == nil {
		return nil
	}
	m := jlxM()
	r := jlxRoleIndex(name)
	if f := m.fonts[r]; f != nil {
		return f
	}
	return FontForRole(config, jlxRoleTypes[m.lift[r]])
}

// jlxLineH is the height of one line of the named role.
func jlxLineH(config *Config, name string) int32 {
	return jlxM().lineH[jlxRoleIndex(name)]
}

// jlxMidY is where a line of the named role starts so that it sits in the
// middle of a box.
func jlxMidY(top, height int32, name string) int32 {
	return top + (height-jlxM().lineH[jlxRoleIndex(name)])/2
}

// jlxMaxDefault reports whether a new window opens maximized: the explicit
// Maximized setting. Auto no longer fills a handheld's panel; see
// jlxHalfDefault.
func jlxMaxDefault() bool {
	return jlx.state.Maximize == "on"
}

// jlxHalfDefault reports whether a new window opens on half of the work area:
// the explicit Half screen setting, or Auto on a handheld's own panel. Auto
// floats on a PC or a TV.
func jlxHalfDefault() bool {
	switch jlx.state.Maximize {
	case "half":
		return true
	case "on", "off":
		return false
	}
	return jlxM().compact
}

// ── What the device has ──────────────────────────────────────────────────

// jlxSticksHW reports whether the device has analog sticks (stickcal_ui.go).
// A variable, so a test can be a Brick.
var jlxSticksHW = func() bool { return stickHardware() }

// jlxPadSticks reports whether the hints may name a stick: the pad in hand
// has them (a Brick and a Hammer do not) and the hints speak the pad's words.
func jlxPadSticks() bool {
	return jlxSticksHW() && !hintsUseKeyboard()
}

// jlxPointerHints is the part of a pad's legend that needs a pointer: the
// stick that moves it and the trigger that clicks. Nothing on a handheld
// without sticks, and nothing for someone at a keyboard, whose mouse needs no
// introduction.
func jlxPointerHints() []FooterHint {
	if !jlxPadSticks() {
		return nil
	}
	return []FooterHint{{"Left stick", "Pointer"}, {"A / L2", "Click"}}
}

// jlxHintLine is hintLine (extras.go): the buttons in this frame's words, the
// labels in the interface language.
func jlxHintLine(hints ...FooterHint) string {
	return hintLine(hints...)
}

// jlxHintPillH is the height of a legend drawn on a strip of its own.
func jlxHintPillH() int32 {
	m := jlxM()
	return m.lineH[jlxRoleLabel] + 2*m.pad
}

// jlxDrawHintPill draws a legend on a solid strip of its own, centred on cx
// with its top at y and no wider than maxW: for a legend that lies over other
// things (the switcher, a window being moved), where bare text could not be
// read. It returns the strip.
func jlxDrawHintPill(r *sdl.Renderer, config *Config, L jlxPalette, cx, y, maxW int32, hints ...FooterHint) sdl.Rect {
	m := jlxM()
	line := jlxTruncateRaw(config, "label", jlxHintLine(hints...), maxW-4*m.pad)
	tw := jlxTextWidthRaw(config, "label", line)
	strip := sdl.Rect{X: cx - tw/2 - 2*m.pad, Y: y, W: tw + 4*m.pad, H: jlxHintPillH()}
	fill := L.surface
	fill.A = 255
	jlxPanel(r, strip, jlxS(12), fill, L.accent)
	jlxTextRaw(r, config, "label", line, L.ink, strip.X+2*m.pad, jlxMidY(strip.Y, strip.H, "label"))
	return strip
}

// jlxDrawHint draws a legend centred in a strip, cut to its width.
func jlxDrawHint(r *sdl.Renderer, config *Config, L jlxPalette, strip sdl.Rect, hints ...FooterHint) {
	line := jlxTruncateRaw(config, "caption", jlxHintLine(hints...), strip.W-2*jlxM().pad)
	w := jlxTextWidthRaw(config, "caption", line)
	jlxTextRaw(r, config, "caption", line, L.muted, strip.X+(strip.W-w)/2, jlxMidY(strip.Y, strip.H, "caption"))
}
