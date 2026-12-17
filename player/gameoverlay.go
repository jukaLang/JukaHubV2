package main

// gameoverlay.go — the in-game screen overlay: old TV, scanlines, pixel
// transparency and an LCD grid over the paused game's picture.
//
// The in-game menu (Select + L2, gamemenu.go) freezes the game, keeps its last
// frame (gaOverlay.frame, gameassist.go) and draws that picture as its own
// backdrop, with the menu card on top. This setting changes only that picture:
// the filter runs on the captured game frame when its texture is built, and
// the menu card, the quick settings card and the assistant's words are drawn
// afterwards, untouched. Nothing is applied to JukaHub's own screens, and a
// game that runs normally keeps the picture its emulator draws.
//
// The choice is one Custom key (gameScreenOverlay), saved like the other
// in-game menu settings. Changing it in the menu drops the picture's texture,
// so the next frame draws the game in the new look at once.

import (
	"image"
	"strings"
)

const (
	// gameScreenOverlayKey is the Custom key holding the chosen effect.
	gameScreenOverlayKey = "gameScreenOverlay"
	// gameOverlayOff is no effect (the plain paused picture).
	gameOverlayOff = "off"
)

// gameOverlayMode is one effect: its stored key, the menu's label and the
// line under it.
type gameOverlayMode struct {
	key   string
	label string
	note  string
}

// gameOverlayModes are the choices, in the order Left/Right steps through
// them.
var gameOverlayModes = []gameOverlayMode{
	{key: gameOverlayOff, label: "Off", note: "The game picture as it is"},
	{key: "crt", label: "Old TV", note: "Scanlines, soft colour and dark corners, like a CRT"},
	{key: "scanlines", label: "Scanlines", note: "A dark line between every other row"},
	{key: "pt", label: "Pixel transparency", note: "Pixel grid with see-through borders, like a Game Boy screen"},
	{key: "lcd", label: "LCD grid", note: "A fine grid over the pixels, like an LCD panel"},
}

// normaliseGameOverlay maps a stored value onto a known effect key.
func normaliseGameOverlay(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, m := range gameOverlayModes {
		if m.key == v {
			return v
		}
	}
	return gameOverlayOff
}

// gameOverlayForConfig is the stored effect, Off when unset.
func gameOverlayForConfig(c *Config) string {
	if c == nil {
		return gameOverlayOff
	}
	if s, ok := customString(c.Variables.Custom, gameScreenOverlayKey); ok {
		return normaliseGameOverlay(s)
	}
	return gameOverlayOff
}

// gameOverlayModeFor is the mode record for key.
func gameOverlayModeFor(key string) gameOverlayMode {
	key = normaliseGameOverlay(key)
	for _, m := range gameOverlayModes {
		if m.key == key {
			return m
		}
	}
	return gameOverlayModes[0]
}

// gameOverlayModeLabel names the effect for a menu row or toast.
func gameOverlayModeLabel(key string) string {
	return gameOverlayModeFor(key).label
}

// gameOverlayValue is the in-game menu row's read-out.
func gameOverlayValue(c *Config) string {
	return gameOverlayModeLabel(gameOverlayForConfig(c)) + " · Left/Right change"
}

// gameOverlaySet stores the effect and redraws the paused picture: the game
// texture is dropped so the next frame uploads the frame with the new filter.
// Main thread.
func gameOverlaySet(c *Config, key string) {
	key = normaliseGameOverlay(key)
	if c != nil {
		if c.Variables.Custom == nil {
			c.Variables.Custom = map[string]interface{}{}
		}
		c.Variables.Custom[gameScreenOverlayKey] = key
		saveUserConfigDebounced(userConfigFromVariables(c))
	}
	gameOverlayInvalidate()
	ShowToast("Screen overlay: "+gameOverlayModeLabel(key), ToastKindInfo)
}

// gameOverlayStep moves the choice one stop in dir, wrapping round.
func gameOverlayStep(c *Config, dir int) {
	if dir == 0 {
		return
	}
	cur := normaliseGameOverlay(gameOverlayForConfig(c))
	idx := 0
	for i, m := range gameOverlayModes {
		if m.key == cur {
			idx = i
			break
		}
	}
	n := len(gameOverlayModes)
	idx = ((idx+dir)%n + n) % n
	gameOverlaySet(c, gameOverlayModes[idx].key)
}

// gameOverlayInvalidate drops the paused picture's texture so the next frame
// builds it again with the current effect. Main thread.
func gameOverlayInvalidate() {
	if gaOverlay.tex != nil {
		_ = gaOverlay.tex.Destroy()
		gaOverlay.tex = nil
	}
	gaOverlay.texW, gaOverlay.texH = 0, 0
	gaOverlay.texFailed = false
}

// gameOverlayApply returns the game picture with the effect drawn on it, or
// src itself for Off (or no picture). It never changes src: the next effect
// starts again from the clean frame. Pure apart from the allocation.
func gameOverlayApply(src *image.RGBA, mode string) *image.RGBA {
	mode = normaliseGameOverlay(mode)
	if src == nil || len(src.Pix) == 0 || mode == gameOverlayOff {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if w <= 0 || h <= 0 {
		return src
	}
	dst := image.NewRGBA(src.Rect)
	switch mode {
	case "crt":
		gameOverlayCRT(src, dst, w, h)
	case "scanlines":
		gameOverlayScanlines(src, dst, w, h)
	case "pt":
		gameOverlayPT(src, dst, w, h)
	case "lcd":
		gameOverlayLCD(src, dst, w, h)
	default:
		return src
	}
	return dst
}

// gameOverlaySetPixel writes one opaque RGBA pixel at (x, y) inside dst.
func gameOverlaySetPixel(dst *image.RGBA, x, y int, r, g, b uint8) {
	i := dst.PixOffset(dst.Rect.Min.X+x, dst.Rect.Min.Y+y)
	dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = r, g, b, 255
}

// gameOverlaySrcPixel reads one RGBA pixel at (x, y) inside src.
func gameOverlaySrcPixel(src *image.RGBA, x, y int) (r, g, b uint8) {
	i := src.PixOffset(src.Rect.Min.X+x, src.Rect.Min.Y+y)
	return src.Pix[i], src.Pix[i+1], src.Pix[i+2]
}

// gameOverlayScanlines darkens every other row, so the lines are visible over
// dark and bright parts of the picture alike.
func gameOverlayScanlines(src, dst *image.RGBA, w, h int) {
	for y := 0; y < h; y++ {
		dark := y%2 == 1
		for x := 0; x < w; x++ {
			r, g, b := gameOverlaySrcPixel(src, x, y)
			if dark {
				r, g, b = r*11/16, g*11/16, b*11/16
			}
			gameOverlaySetPixel(dst, x, y, r, g, b)
		}
	}
}

// gameOverlayCRT is the old television: scanlines, a slight warm tint, a
// soft horizontal bleed and dark corners.
func gameOverlayCRT(src, dst *image.RGBA, w, h int) {
	for y := 0; y < h; y++ {
		dark := y%2 == 1
		vy := (2*y - h + 1) * 100 / h
		if vy < 0 {
			vy = -vy
		}
		for x := 0; x < w; x++ {
			r, g, b := gameOverlaySrcPixel(src, x, y)
			// Soft horizontal bleed: a little of each neighbour.
			if x > 0 && x+1 < w {
				lr, lg, lb := gameOverlaySrcPixel(src, x-1, y)
				rr, rg, rb := gameOverlaySrcPixel(src, x+1, y)
				r = uint8((int(r)*6 + int(lr) + int(rr)) / 8)
				g = uint8((int(g)*6 + int(lg) + int(rg)) / 8)
				b = uint8((int(b)*6 + int(lb) + int(rb)) / 8)
			}
			if dark {
				r, g, b = r*12/16, g*12/16, b*12/16
			}
			// Warm picture.
			r = uint8(minInt(255, int(r)*108/100))
			b = uint8(int(b) * 92 / 100)
			// Dark corners (vignette).
			vx := (2*x - w + 1) * 100 / w
			if vx < 0 {
				vx = -vx
			}
			d2 := vx*vx + vy*vy
			if d2 > 3200 {
				cut := minInt(45, (d2-3200)/45)
				keep := 100 - cut
				r, g, b = uint8(int(r)*keep/100), uint8(int(g)*keep/100), uint8(int(b)*keep/100)
			}
			gameOverlaySetPixel(dst, x, y, r, g, b)
		}
	}
}

// gameOverlayPT is "pixel transparency": each 3×3 cell keeps a bright pixel
// and blends its border with the dark backing, as the Game Boy screen shader
// does over its backing.
func gameOverlayPT(src, dst *image.RGBA, w, h int) {
	for y := 0; y < h; y++ {
		borderY := y%3 == 2
		for x := 0; x < w; x++ {
			r, g, b := gameOverlaySrcPixel(src, x, y)
			if borderY || x%3 == 2 {
				// See-through border: 60% of the dark backing shows through.
				r = uint8((int(r)*40 + 8*60) / 100)
				g = uint8((int(g)*40 + 9*60) / 100)
				b = uint8((int(b)*40 + 14*60) / 100)
			} else if x%3 == 0 && y%3 == 0 {
				// The pixel's hot corner: a touch brighter.
				r = uint8(minInt(255, int(r)*110/100))
				g = uint8(minInt(255, int(g)*110/100))
				b = uint8(minInt(255, int(b)*110/100))
			}
			gameOverlaySetPixel(dst, x, y, r, g, b)
		}
	}
}

// gameOverlayLCD darkens the cell borders every 3 pixels and keeps a cool
// panel tint, like a handheld LCD's dot grid.
func gameOverlayLCD(src, dst *image.RGBA, w, h int) {
	for y := 0; y < h; y++ {
		lineY := y%3 == 2
		for x := 0; x < w; x++ {
			r, g, b := gameOverlaySrcPixel(src, x, y)
			if lineY || x%3 == 2 {
				r, g, b = r*9/16, g*9/16, b*10/16
			} else {
				// A faint green-blue cast of the LCD panel.
				g = uint8(minInt(255, int(g)*104/100))
				b = uint8(minInt(255, int(b)*106/100))
			}
			gameOverlaySetPixel(dst, x, y, r, g, b)
		}
	}
}
