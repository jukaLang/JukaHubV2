package main

import (
	"math"

	"github.com/veandco/go-sdl2/sdl"
)

// themeAmbient is one game theme's animated backdrop feeling: tinted glows
// drifting on slow orbits in the theme's own colours, so Halo's page lights
// up with Forerunner cyan, Doom's simmers in hellfire embers, Final Fantasy's
// glows with crystal sparkle, Zelda's drifts in forest green motes, and
// GTA6's sets a tropical sun on the water behind the neon. None of it draws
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

// drawThemeSunset paints the tropical horizon behind the GTA6 glows: a warm
// band fading up into the night, a sun half-sunk on the waterline and a few
// neon glints sliding across the sea. Every position comes from the clock,
// so it keeps no state and stops the moment motion is off.
func drawThemeSunset(renderer *sdl.Renderer, g *sdl.Texture, t, scale float64) {
	w, h := float64(screenWidth), float64(screenHeight)
	top, horizon := h*0.44, h*0.72
	// The sky in bands, brightest at the waterline.
	const bands = 32
	bandH := int32((horizon-top)/bands) + 1
	for i := 0; i < bands; i++ {
		p := float64(i) / float64(bands-1)
		c := themeSunsetStop(p)
		_ = renderer.SetDrawColor(c.R, c.G, c.B, uint8(10+70*p*p))
		_ = renderer.FillRect(&sdl.Rect{X: 0, Y: int32(top + (horizon-top)*p), W: int32(w), H: bandH})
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
	// The sea below: deep violet water, darker toward the bottom edge.
	for i := 0; i < 16; i++ {
		p := float64(i) / 16
		_ = renderer.SetDrawColor(0x14, 0x09, 0x30, uint8(110-50*p))
		_ = renderer.FillRect(&sdl.Rect{X: 0, Y: int32(horizon + (h-horizon)*p), W: int32(w), H: int32((h-horizon)/16) + 1})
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
