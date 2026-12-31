package main

import (
	"math"

	"github.com/veandco/go-sdl2/sdl"
)

// themeAmbient is one game theme's animated backdrop feeling: tinted glows
// drifting on slow orbits in the theme's own colours, so Halo's page lights
// up with Forerunner cyan, Doom's simmers in hellfire embers, Final Fantasy's
// glows with crystal sparkle, Zelda's drifts in forest green motes, GTA6's
// sets a tropical sun on the water behind the neon, Metroid's sparkles in
// acid green through the dark, Resident Evil's ripples out like blood in
// water, Tetris's rushes rows of piece colour across the board, and
// Fallout's turns vault dust in the amber lamplight. None of it draws
// when Reduced Motion or Low Power is on, every position
// is computed straight from the clock so there is no per-particle state to
// keep or reset, and the per-frame cost is a handful of tinted texture
// copies on top of the backdrop the theme already owns.
type themeAmbient struct {
	// kind is the visual language: "orbit", "sparkle", "ember", "scan",
	// "ripple", "streak", "petal", "tropic".
	kind string
	// blobs are the orbiting glows; nil when kind draws its own shapes.
	blobs []themeBlob
}

// themeBlob is one tinted glow drifting on an elliptical orbit: center point
// as a fraction of screen, orbit radii, speed in radians per second, phase,
// size in design px at 720p, colour and alpha.
type themeBlob struct {
	ox, oy float64 // center orbit point, fractions of screen
	rx, ry float64 // orbit radii, fractions of screen
	speed  float64
	phase  float64
	size   float64
	color  sdl.Color
	alpha  uint8
}

// themeAmbientFor returns the backdrop effect for the active theme preset,
// or nil when it keeps the shared ambient background (or nothing at all).
func themeAmbientFor(name string) *themeAmbient {
	switch name {
	case "halo":
		return &themeAmbient{
			kind: "orbit",
			blobs: []themeBlob{
				// Forerunner energy: slow cyan core at top left.
				{0.28, 0.30, 0.10, 0.08, 0.07, 0.0, 720, ambientHex("#20a080"), 42},
				{0.62, 0.58, 0.11, 0.09, -0.05, 2.2, 620, ambientHex("#1060a0"), 38},
				// The energy core pulses softly in the middle of the page.
				{0.50, 0.44, 0.00, 0.00, 0.00, 0.0, 0, ambientHex("#c0f0e0"), 26},
			},
		}
	case "doom":
		return &themeAmbient{
			kind: "ember",
			blobs: []themeBlob{
				// Hellfire embers rising from the bottom: fast, small, pulsing.
				{0.30, 0.88, 0.06, 0.04, 0.22, 0.0, 220, ambientHex("#ff4030"), 52},
				{0.55, 0.90, 0.05, 0.03, -0.18, 1.8, 180, ambientHex("#e0a030"), 46},
				{0.78, 0.86, 0.07, 0.05, 0.20, 3.4, 240, ambientHex("#f0d0c0"), 40},
				{0.44, 0.92, 0.04, 0.04, -0.21, 5.1, 160, ambientHex("#603020"), 34},
			},
		}
	case "final-fantasy":
		return &themeAmbient{
			kind: "sparkle",
			blobs: []themeBlob{
				// Crystal sparkles drifting upward in the dark.
				{0.34, 0.60, 0.07, 0.05, 0.11, 0.0, 340, ambientHex("#c0a030"), 38},
				{0.66, 0.50, 0.06, 0.04, -0.10, 2.6, 300, ambientHex("#3060c0"), 34},
				{0.48, 0.40, 0.05, 0.03, 0.09, 4.8, 260, ambientHex("#40c060"), 30},
				{0.72, 0.70, 0.04, 0.03, -0.08, 1.5, 280, ambientHex("#5090ff"), 28},
			},
		}
	case "zelda":
		return &themeAmbient{
			kind: "petal",
			blobs: []themeBlob{
				// Forest green motes drifting like leaves on a breeze.
				{0.30, 0.55, 0.09, 0.06, 0.08, 0.0, 400, ambientHex("#208040"), 36},
				{0.60, 0.65, 0.07, 0.05, -0.07, 2.4, 340, ambientHex("#90a870"), 32},
				{0.42, 0.75, 0.05, 0.04, 0.06, 4.2, 300, ambientHex("#f0e8c0"), 28},
				{0.75, 0.48, 0.06, 0.05, -0.05, 1.1, 360, ambientHex("#d0b040"), 34},
			},
		}
	case "minecraft":
		return &themeAmbient{
			kind: "streak",
			blobs: []themeBlob{
				// Block-world dust: grass green, sky blue and dirt brown motes
				// drifting up in little rises.
				{0.32, 0.70, 0.06, 0.04, 0.10, 0.0, 240, ambientHex("#70c050"), 34},
				{0.58, 0.60, 0.05, 0.03, -0.09, 2.8, 200, ambientHex("#5090d0"), 30},
				{0.45, 0.80, 0.04, 0.03, 0.07, 5.4, 180, ambientHex("#605040"), 26},
				{0.70, 0.72, 0.03, 0.02, -0.06, 3.9, 220, ambientHex("#806040"), 24},
			},
		}
	case "sonic":
		return &themeAmbient{
			kind: "streak",
			blobs: []themeBlob{
				// Speed: cyan and blue streaks rushing horizontally.
				{0.20, 0.42, 0.00, 0.00, 0.00, 0.0, 0, ambientHex("#30d0ff"), 44},
				{0.55, 0.58, 0.00, 0.00, 0.00, 0.0, 0, ambientHex("#3090ff"), 38},
				{0.38, 0.72, 0.00, 0.00, 0.00, 0.0, 0, ambientHex("#2050c0"), 32},
			},
		}
	case "pokemon":
		return &themeAmbient{
			kind: "sparkle",
			blobs: []themeBlob{
				// Pokéball float: white spheres with a red pulse.
				{0.36, 0.58, 0.08, 0.06, 0.07, 0.0, 380, ambientHex("#f0f0f0"), 36},
				{0.64, 0.50, 0.06, 0.04, -0.06, 2.0, 320, ambientHex("#3050a0"), 32},
				{0.50, 0.42, 0.05, 0.03, 0.05, 4.6, 280, ambientHex("#ff4040"), 34},
				{0.75, 0.66, 0.04, 0.03, -0.04, 1.3, 340, ambientHex("#c0c0d8"), 28},
			},
		}
	case "portal":
		return &themeAmbient{
			kind: "ripple",
			blobs: []themeBlob{
				// Aperture Science: orange and blue portal rings on test grey.
				{0.35, 0.50, 0.00, 0.00, 0.00, 0.0, 0, ambientHex("#ff7020"), 34},
				{0.65, 0.50, 0.00, 0.00, 0.00, 0.0, 0, ambientHex("#2080ff"), 34},
			},
		}
	case "stardew":
		return &themeAmbient{
			kind: "sparkle",
			blobs: []themeBlob{
				// Fireflies over the farm: blinking golden motes.
				{0.30, 0.72, 0.06, 0.04, 0.09, 0.0, 260, ambientHex("#c0a030"), 40},
				{0.60, 0.64, 0.05, 0.03, -0.08, 2.2, 220, ambientHex("#50a040"), 34},
				{0.45, 0.58, 0.04, 0.03, 0.06, 4.0, 200, ambientHex("#f0e8d0"), 30},
				{0.72, 0.78, 0.03, 0.02, -0.05, 3.1, 240, ambientHex("#b8b0a0"), 28},
			},
		}
	case "animal-crossing":
		return &themeAmbient{
			kind: "petal",
			blobs: []themeBlob{
				// Island petals drifting down the light sky.
				{0.28, 0.30, 0.07, 0.05, 0.08, 0.0, 360, ambientHex("#80d080"), 34},
				{0.62, 0.42, 0.06, 0.04, -0.07, 2.5, 300, ambientHex("#60a0e0"), 30},
				{0.45, 0.55, 0.04, 0.03, 0.05, 4.4, 280, ambientHex("#e0a030"), 28},
				{0.78, 0.68, 0.03, 0.02, -0.04, 1.2, 320, ambientHex("#5a6a50"), 26},
			},
		}
	case "among-us":
		return &themeAmbient{
			kind: "sparkle",
			blobs: []themeBlob{
				// Starship stars: slow twinkling cyan, white and crew-red dots.
				{0.25, 0.40, 0.08, 0.05, 0.06, 0.0, 500, ambientHex("#30a0c0"), 32},
				{0.55, 0.30, 0.07, 0.04, -0.05, 1.9, 440, ambientHex("#e0e0f0"), 30},
				{0.75, 0.50, 0.06, 0.05, 0.04, 3.3, 380, ambientHex("#ff4040"), 34},
				{0.40, 0.65, 0.05, 0.04, -0.03, 2.7, 460, ambientHex("#b0b0d0"), 28},
			},
		}
	case "terraria":
		return &themeAmbient{
			kind: "ripple",
			blobs: []themeBlob{
				// Underground glow: crystal pulses in purple and green.
				{0.34, 0.60, 0.00, 0.00, 0.00, 0.0, 0, ambientHex("#a040e0"), 32},
				{0.66, 0.52, 0.00, 0.00, 0.00, 0.0, 0, ambientHex("#30a060"), 32},
			},
		}
	case "koi-pond":
		return &themeAmbient{
			kind: "ripple",
			blobs: []themeBlob{
				// Koi water: deep teal ripple rings at the pond's edge.
				{0.30, 0.70, 0.00, 0.00, 0.00, 0.0, 0, ambientHex("#1a60a0"), 28},
				{0.70, 0.62, 0.00, 0.00, 0.00, 0.0, 0, ambientHex("#0a3060"), 24},
			},
		}
	case "gta6":
		return &themeAmbient{
			kind: "tropic",
			blobs: []themeBlob{
				// Vice City night: neon signs drifting on Ocean Drive —
				// hot pink on the left, cyan further out to sea.
				{0.24, 0.34, 0.10, 0.07, 0.06, 0.0, 760, ambientHex("#ff3ea5"), 44},
				{0.72, 0.44, 0.11, 0.08, -0.05, 2.1, 700, ambientHex("#2ff0d0"), 40},
				// The sunset's warm heart hangs low over the water.
				{0.54, 0.74, 0.05, 0.03, 0.04, 4.0, 880, ambientHex("#ff8a3c"), 34},
				// A palm-shadowed violet wash between them.
				{0.40, 0.58, 0.07, 0.05, -0.07, 5.2, 640, ambientHex("#b64cff"), 30},
			},
		}
	case "metroid":
		return &themeAmbient{
			kind: "sparkle",
			blobs: []themeBlob{
				// Phazon and spores drifting up the dark of Zebes: acid
				// green first, ice-beam blue further out.
				{0.30, 0.58, 0.07, 0.05, 0.10, 0.0, 340, ambientHex("#7cff3f"), 38},
				{0.66, 0.48, 0.06, 0.04, -0.09, 2.6, 300, ambientHex("#4fd0ff"), 34},
				// The visor's warm HUD light hangs in the middle.
				{0.48, 0.38, 0.05, 0.03, 0.08, 4.8, 260, ambientHex("#ff9a3c"), 30},
				// A dim green mineral glow low in the cavern.
				{0.72, 0.70, 0.04, 0.03, -0.07, 1.5, 280, ambientHex("#3fae6a"), 28},
			},
		}
	case "resident-evil":
		return &themeAmbient{
			kind: "ripple",
			blobs: []themeBlob{
				// Rings spreading through the dark like blood in water,
				// each on its own cycle — brighter than the pond rings
				// because they have a near-black page to read on.
				{0.34, 0.44, 0.00, 0.00, 0.00, 0.0, 0, ambientHex("#ff2b2b"), 72},
				{0.68, 0.56, 0.00, 0.00, 0.00, 2.2, 0, ambientHex("#7a1010"), 64},
				// One faint green herb glow swelling at the floor.
				{0.52, 0.76, 0.00, 0.00, 0.00, 4.4, 0, ambientHex("#4fae6a"), 44},
			},
		}
	case "tetris":
		return &themeAmbient{
			kind: "streak",
			blobs: []themeBlob{
				// Rows of piece colour rushing across the board: the cyan
				// I, the yellow O, the purple T and the red Z, each on
				// its own period so lines clear at different moments.
				{0.00, 0.00, 0.00, 0.00, 0.00, 0.0, 0, ambientHex("#4fd0ff"), 40},
				{0.00, 0.00, 0.00, 0.00, 0.00, 0.8, 0, ambientHex("#ffd23a"), 36},
				{0.00, 0.00, 0.00, 0.00, 0.00, 1.6, 0, ambientHex("#b64cff"), 34},
				{0.00, 0.00, 0.00, 0.00, 0.00, 2.4, 0, ambientHex("#ff4d6d"), 32},
			},
		}
	case "fallout":
		return &themeAmbient{
			kind: "sparkle",
			blobs: []themeBlob{
				// Vault dust turning in the amber lamplight: brass, olive
				// and warning yellow motes drifting up the dark.
				{0.30, 0.58, 0.07, 0.05, 0.09, 0.0, 340, ambientHex("#ffb642"), 36},
				{0.66, 0.48, 0.06, 0.04, -0.08, 2.6, 300, ambientHex("#9acd32"), 30},
				{0.48, 0.36, 0.05, 0.03, 0.07, 4.8, 260, ambientHex("#ffcc00"), 30},
				{0.70, 0.70, 0.04, 0.03, -0.06, 1.5, 280, ambientHex("#d9b25c"), 26},
			},
		}
	}
	return nil
}

// ambientHex parses "#rrggbb" and panics on a typo, so a bad theme colour
// fails loudly at load time instead of drawing silently invisible.
func ambientHex(hex string) sdl.Color {
	c, ok := parseHexColor(hex)
	if !ok {
		panic("themeambientfx: bad colour " + hex)
	}
	return c
}

// renderThemeAmbientBackground paints the active theme's backdrop feeling over
// the page. It reports whether it drew anything, so the caller can fall back to
// the shared ambient background for themes without their own effect. It is
// cheap: one orbit computation per glow, no state kept between frames.
func renderThemeAmbientBackground(renderer *sdl.Renderer, config *Config) bool {
	if renderer == nil || !uiMotionEnabled(config) {
		return false
	}
	if config == nil {
		config = appConfig
	}
	name, _ := customString(config.Variables.Custom, "theme_preset")
	fx := themeAmbientFor(name)
	if fx == nil {
		return false
	}
	g := ambientGlowFor(renderer)
	if g == nil {
		return false
	}
	t := float64(sdl.GetTicks64()) / 1000.0
	scale := float64(min32(screenWidth, screenHeight)) / 720.0

	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	switch fx.kind {
	case "orbit", "sparkle", "ember", "petal":
		for _, b := range fx.blobs {
			drawThemeBlob(renderer, g, t, scale, b)
		}
	case "scan":
		for _, b := range fx.blobs {
			drawThemeBlob(renderer, g, t, scale, b)
		}
	case "streak":
		// Speed streaks rush horizontally across the page, one per blob row.
		drawThemeStreaks(renderer, t, fx.blobs)
	case "ripple":
		// Expanding rings bloom and fade, one per blob centre.
		drawThemeRipples(renderer, t, fx.blobs)
	case "tropic":
		// A sunset on the water first, then the neon glows over it.
		drawThemeSunset(renderer, g, t, scale)
		for _, b := range fx.blobs {
			drawThemeBlob(renderer, g, t, scale, b)
		}
	}
	// Restore texture state so later draws are not tinted.
	_ = g.SetColorMod(255, 255, 255)
	_ = g.SetAlphaMod(255)
	return true
}

// drawThemeBlob paints one glowing orbit: its centre drifts on an ellipse,
// its size pulses gently and its alpha breathes.
func drawThemeBlob(renderer *sdl.Renderer, g *sdl.Texture, t, scale float64, b themeBlob) {
	cx := float64(screenWidth) * (b.ox + b.rx*math.Cos(t*b.speed+b.phase))
	cy := float64(screenHeight) * (b.oy + b.ry*math.Sin(t*b.speed*0.8+b.phase))
	pulse := 1.0 + 0.14*math.Sin(t*1.1+b.phase)
	d := int32(b.size * scale * pulse)
	if d < 16 {
		d = 16
	}
	alpha := uint8(float64(b.alpha) * (0.78 + 0.22*math.Sin(t*0.9+b.phase)))
	if alpha > 255 {
		alpha = 255
	}
	_ = g.SetColorMod(b.color.R, b.color.G, b.color.B)
	_ = g.SetAlphaMod(alpha)
	_ = renderer.Copy(g, nil, &sdl.Rect{
		X: int32(cx) - d/2,
		Y: int32(cy) - d/2,
		W: d,
		H: d,
	})
}

// themeSunsetStops are the four colour stops of the tropical sky: night
// violet at the top of the band, through magenta, to sunset orange on the
// water.
var themeSunsetStops = []sdl.Color{
	{R: 0x2a, G: 0x0f, B: 0x4d},
	{R: 0x7a, G: 0x1f, B: 0x6b},
	{R: 0xd6, G: 0x3a, B: 0x7a},
	{R: 0xff, G: 0x8a, B: 0x3c},
}

// themeSunsetGlints are the neon reflections sliding over the sea: a row
// down the water (as a fraction of the screen) and its colour, one each
// for the pink, cyan and orange of the palette.
var themeSunsetGlints = []struct {
	row float64
	c   sdl.Color
}{
	{0.80, ambientHex("#ff3ea5")},
	{0.86, ambientHex("#2ff0d0")},
	{0.93, ambientHex("#ff8a3c")},
}

// themeSunsetStars are the fixed stars in the night above the sunset: their
// place never changes, only their twinkle, so the sky reads as one picture —
// dark violet night at the top of the screen easing down into the band.
var themeSunsetStars = []struct {
	x, y   float64 // fractions of the screen
	phase  float64
	bright float64
}{
	{0.06, 0.07, 0.0, 1.0},
	{0.15, 0.21, 1.1, 0.6},
	{0.24, 0.10, 2.3, 0.8},
	{0.33, 0.29, 3.5, 0.5},
	{0.41, 0.06, 4.2, 0.9},
	{0.48, 0.18, 5.0, 0.55},
	{0.56, 0.33, 0.7, 0.65},
	{0.63, 0.09, 1.9, 1.0},
	{0.70, 0.24, 2.8, 0.5},
	{0.78, 0.13, 3.9, 0.75},
	{0.86, 0.30, 4.8, 0.6},
	{0.93, 0.08, 5.6, 0.9},
	{0.11, 0.36, 0.4, 0.5},
	{0.37, 0.38, 1.5, 0.45},
	{0.67, 0.37, 2.2, 0.5},
	{0.88, 0.40, 3.3, 0.55},
}

// themeSunsetSigns are the distant neon along the coast: a strip of signage
// on each side of the sun, sitting on the waterline, each buzzing with its
// own sputter like a sign on Ocean Drive that never quite settles.
var themeSunsetSigns = []struct {
	from, to float64 // x span of the strip, fractions of screen width
	phase    float64
	c        sdl.Color
}{
	{0.05, 0.38, 0.0, ambientHex("#ff3ea5")},
	{0.62, 0.95, 2.6, ambientHex("#2ff0d0")},
}

// themeNeonFlicker is one sign's brightness at time t: a slow hum with a
// brief sputter now and then. Deterministic from the clock, so the buzz
// needs no state and stops when motion is off.
func themeNeonFlicker(t, phase float64) float64 {
	hum := 0.82 + 0.18*math.Sin(t*1.6+phase)
	sput := math.Sin(t*11.0+phase*3.1) * math.Sin(t*4.7+phase*1.3)
	if sput > 0.86 {
		hum *= 0.30
	}
	return hum
}

// themeSunsetStop walks the sky's colour stops. p is 0..1 down the band.
func themeSunsetStop(p float64) sdl.Color {
	stops := themeSunsetStops
	if p <= 0 {
		return stops[0]
	}
	if p >= 1 {
		return stops[len(stops)-1]
	}
	seg := p * float64(len(stops)-1)
	i := int(seg)
	return lerpColorF64(stops[i], stops[i+1], seg-float64(i))
}

// drawThemeSunset paints the tropical night behind the GTA6 glows: stars
// twinkling over a warm band that fades up into the night, a sun half-sunk
// on the waterline, neon signs buzzing along the coast and their reflections
// shaking in the sea with a few neon glints sliding across it. Every position
// comes from the clock, so it keeps no state and stops when motion is off.
func drawThemeSunset(renderer *sdl.Renderer, g *sdl.Texture, t, scale float64) {
	w, h := float64(screenWidth), float64(screenHeight)
	top, horizon := h*0.44, h*0.72
	// Stars in the night above the band: soft points that twinkle out of
	// phase, so the top of the page reads as sky rather than flat colour.
	if g != nil {
		for _, s := range themeSunsetStars {
			tw := 0.45 + 0.55*(0.5+0.5*math.Sin(t*1.3+s.phase))
			d := max32(3, int32((3+5*s.bright)*scale))
			_ = g.SetColorMod(0xe8, 0xdc, 0xff)
			_ = g.SetAlphaMod(uint8(26 + 96*tw*s.bright))
			_ = renderer.Copy(g, nil, &sdl.Rect{
				X: int32(w*s.x) - d/2, Y: int32(h*s.y) - d/2, W: d, H: d,
			})
		}
	}
	// The sky in bands, brightest at the waterline. Each band runs from its
	// own boundary to the next: a shared +1 height made neighbouring bands
	// overlap, and two half-transparent rows over the same line read as a
	// brighter seam across the whole sky.
	const bands = 32
	for i := 0; i < bands; i++ {
		p := float64(i) / float64(bands-1)
		c := themeSunsetStop(p)
		y0 := int32(top + (horizon-top)*float64(i)/bands)
		y1 := int32(top + (horizon-top)*float64(i+1)/bands)
		_ = renderer.SetDrawColor(c.R, c.G, c.B, uint8(10+70*p*p))
		_ = renderer.FillRect(&sdl.Rect{X: 0, Y: y0, W: int32(w), H: max32(1, y1-y0)})
	}
	// The sun sits on the horizon: a warm glow with a hotter pink core,
	// both breathing slowly.
	if g != nil {
		sun := int32(430 * scale * (1 + 0.03*math.Sin(t*0.6)))
		_ = g.SetColorMod(255, 150, 70)
		_ = g.SetAlphaMod(96)
		_ = renderer.Copy(g, nil, &sdl.Rect{X: int32(w*0.5) - sun/2, Y: int32(horizon) - sun/2, W: sun, H: sun})
		core := sun / 2
		_ = g.SetColorMod(255, 90, 170)
		_ = g.SetAlphaMod(72)
		_ = renderer.Copy(g, nil, &sdl.Rect{X: int32(w*0.5) - core/2, Y: int32(horizon) - core/2, W: core, H: core})
	}
	// The sea below: deep violet water, darker toward the bottom edge —
	// boundary to boundary, so no band overlaps its neighbour.
	for i := 0; i < 16; i++ {
		p := float64(i) / 16
		y0 := int32(horizon + (h-horizon)*float64(i)/16)
		y1 := int32(horizon + (h-horizon)*float64(i+1)/16)
		_ = renderer.SetDrawColor(0x14, 0x09, 0x30, uint8(110-50*p))
		_ = renderer.FillRect(&sdl.Rect{X: 0, Y: y0, W: int32(w), H: max32(1, y1-y0)})
	}
	// Neon reflections on the water: thin bands that brighten and drift
	// on their own phase, one colour each.
	glints := themeSunsetGlints
	for i, glint := range glints {
		a := uint8(46 + 70*(0.5+0.5*math.Sin(t*0.8+float64(i)*2.1)))
		_ = renderer.SetDrawColor(glint.c.R, glint.c.G, glint.c.B, a)
		x := float64(screenWidth)*(0.10+0.14*float64(i)) +
			math.Sin(t*0.22+float64(i)*2.0)*float64(screenWidth)*0.05
		_ = renderer.FillRect(&sdl.Rect{
			X: int32(x), Y: int32(float64(screenHeight) * glint.row),
			W: int32(float64(screenWidth) * 0.30), H: max32(2, int32(3*scale)),
		})
	}
	// The coast's neon: a soft glow sitting on the waterline with a bright
	// core over it, and a broken reflection shaking in the water below —
	// pink off to the left of the sun, cyan off to the right.
	lineH := max32(2, int32(3*scale))
	for _, sign := range themeSunsetSigns {
		f := themeNeonFlicker(t, sign.phase)
		x0 := int32(w * sign.from)
		segW := int32(w * (sign.to - sign.from))
		if segW <= 0 {
			continue
		}
		if g != nil {
			gh := max32(8, int32(46*scale))
			_ = g.SetColorMod(sign.c.R, sign.c.G, sign.c.B)
			_ = g.SetAlphaMod(uint8(34 * f))
			_ = renderer.Copy(g, nil, &sdl.Rect{X: x0, Y: int32(horizon) - gh/2, W: segW, H: gh})
		}
		_ = renderer.SetDrawColor(sign.c.R, sign.c.G, sign.c.B, uint8(215*f))
		_ = renderer.FillRect(&sdl.Rect{X: x0, Y: int32(horizon) - lineH/2, W: segW, H: lineH})
		// The reflection: three dashes in the water, dimmer with depth and
		// sliding sideways as the swell moves.
		for r := 0; r < 3; r++ {
			jit := math.Sin(t*2.2+sign.phase+float64(r)*1.7) * 12 * scale
			inset := int32(float64(segW) * 0.08 * float64(r))
			_ = renderer.SetDrawColor(sign.c.R, sign.c.G, sign.c.B, uint8(64*f/float64(r+1)))
			_ = renderer.FillRect(&sdl.Rect{
				X: x0 + inset + int32(jit),
				Y: int32(horizon) + int32((10+16*float64(r))*scale),
				W: segW - 2*inset, H: lineH,
			})
		}
	}
}

// drawThemeStreaks draws horizontal speed streaks rushing across the page.
// Each streak's x runs off the right edge and re-enters on the left over its
// own period, so rows of light keep moving without per-streak state.
func drawThemeStreaks(renderer *sdl.Renderer, t float64, blobs []themeBlob) {
	if len(blobs) == 0 {
		return
	}
	h := float64(screenHeight) / float64(len(blobs)+1)
	for i, b := range blobs {
		// The streak's vertical band.
		y0 := h * float64(i+1)
		y1 := y0 + h*0.5
		if y1 > float64(screenHeight) {
			y1 = float64(screenHeight)
		}
		// Runs off screen right and wraps around left over a theme period.
		period := 6.0 + 2.0*b.phase
		x := math.Mod(t*float64(screenWidth)/period, float64(screenWidth)+float64(600))
		if x > float64(screenWidth) {
			x -= float64(screenWidth) + 600
		}
		// One long thin glow per streak, bright at its head.
		d := 18 * scaleX(1, screenWidth)
		_ = renderer.SetDrawColor(b.color.R, b.color.G, b.color.B, b.alpha/3)
		_ = renderer.FillRect(&sdl.Rect{X: int32(x - 550), Y: int32(y0), W: 600, H: int32(y1 - y0)})
		_ = renderer.SetDrawColor(b.color.R, b.color.G, b.color.B, b.alpha)
		_ = renderer.FillRect(&sdl.Rect{X: int32(x) - d/2, Y: int32(y0), W: d, H: int32(y1 - y0)})
	}
}

// drawThemeRipples draws expanding rings that bloom at each blob centre and
// fade out, like ripples on koi water or portal rings charging up.
func drawThemeRipples(renderer *sdl.Renderer, t float64, blobs []themeBlob) {
	for _, b := range blobs {
		cx := float64(screenWidth) * b.ox
		cy := float64(screenHeight) * b.oy
		// Charge up over ~6 seconds, then fade; immediately starts the next.
		phase := math.Mod(t*0.55+b.phase, 6.0)
		if phase > 6.0 {
			phase = 6.0
		}
		p := phase / 6.0
		r := float64(min32(screenWidth, screenHeight)) * 0.06 * p * p
		a := uint8(float64(b.alpha) * (1.0 - p))
		if a == 0 {
			continue
		}
		thickness := max32(2, int32(6*float64(scaleX(1, screenWidth))*(1-p)))
		_ = renderer.SetDrawColor(b.color.R, b.color.G, b.color.B, a)
		drawThemeRing(renderer, int32(cx), int32(cy), int32(r), thickness)
	}
}

// drawThemeRing strokes a thin circle at (cx, cy) with radius r and line
// thickness, keeping to fills only so nothing depends on a line-cap.
func drawThemeRing(renderer *sdl.Renderer, cx, cy, r, thick int32) {
	if r <= 0 || thick <= 0 {
		return
	}
	// One pass of thin rects around the circle: cheap, crisp at any size.
	const steps = 24
	for i := 0; i < steps; i++ {
		a0 := float64(i) * 2 * math.Pi / steps
		a1 := float64(i+1) * 2 * math.Pi / steps
		x0 := cx + int32(math.Cos(a0)*float64(r))
		y0 := cy + int32(math.Sin(a0)*float64(r))
		x1 := cx + int32(math.Cos(a1)*float64(r))
		y1 := cy + int32(math.Sin(a1)*float64(r))
		_ = renderer.FillRect(&sdl.Rect{X: min32(x0, x1), Y: min32(y0, y1), W: absI32(x1-x0) + thick, H: absI32(y1-y0) + thick})
	}
}
