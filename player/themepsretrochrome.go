package main

// themepsretrochrome.go — the furniture around the PlayStation styles' tiles.
//
// themepsretrohome.go places the tiles and walks the menus; this file draws
// what makes each screen read as the console's own system software rather than
// a themed list: the PS1 menu's bevelled faces, cursor brackets and page
// arrows; the PS2 browser's tower of light, list panel, scrollbar and detail
// readout; the XMB's dim category strip and translucent item preview (shared
// by the PS3 and the PSP); and the PS4 shelf's oversized item splash. All of it
// is chrome: it never moves a hit rectangle, so focus, clicks and activation
// stay the tile list's.

import (
	"github.com/veandco/go-sdl2/sdl"
)

// retroBevelFace draws the edge light of a raised console face: a bright line
// along the top and left, a shadow along the bottom and right, with the
// rounded corners left to the fill.
func retroBevelFace(renderer *sdl.Renderer, r sdl.Rect, radius int32, light, dark sdl.Color) {
	if renderer == nil || r.W <= 6 || r.H <= 6 {
		return
	}
	rad := min32(max32(radius, 2), min32(r.W, r.H)/3)
	x0, y0 := r.X+rad, r.Y+rad
	x1, y1 := r.X+r.W-rad, r.Y+r.H-rad
	setDrawColor(renderer, light)
	_ = renderer.DrawLine(x0, r.Y, x1, r.Y)
	_ = renderer.DrawLine(r.X, y0, r.X, y1)
	setDrawColor(renderer, dark)
	_ = renderer.DrawLine(x0, r.Y+r.H-1, x1, r.Y+r.H-1)
	_ = renderer.DrawLine(r.X+r.W-1, y0, r.X+r.W-1, y1)
}

// retroCornerBrackets marks a selected tile the way a system menu's cursor
// does: four L-shaped corners inset from the tile's edge.
func retroCornerBrackets(renderer *sdl.Renderer, r sdl.Rect, c sdl.Color) {
	if renderer == nil || r.W <= 8 || r.H <= 8 {
		return
	}
	arm := max32(6, min32(r.W, r.H)/7)
	thick := max32(2, arm/6)
	setDrawColor(renderer, c)
	bar := func(x, y, w, h int32) {
		if w > 0 && h > 0 {
			_ = renderer.FillRect(&sdl.Rect{X: x, Y: y, W: w, H: h})
		}
	}
	bar(r.X, r.Y, arm, thick)
	bar(r.X, r.Y, thick, arm)
	bar(r.X+r.W-arm, r.Y, arm, thick)
	bar(r.X+r.W-thick, r.Y, thick, arm)
	bar(r.X, r.Y+r.H-thick, arm, thick)
	bar(r.X, r.Y+r.H-arm, thick, arm)
	bar(r.X+r.W-arm, r.Y+r.H-thick, arm, thick)
	bar(r.X+r.W-thick, r.Y+r.H-arm, thick, arm)
}

// retroChevron draws a page arrow at (cx, cy); dir is -1 (left) or 1 (right).
func retroChevron(renderer *sdl.Renderer, cx, cy, size, dir int32, c sdl.Color) {
	if renderer == nil || size < 6 || dir == 0 {
		return
	}
	tipX := cx + dir*size/2
	backX := cx - dir*size/2
	setDrawColor(renderer, c)
	for _, dy := range []int32{-1, 0, 1} {
		_ = renderer.DrawLine(backX, cy-size/2+dy, tipX, cy+dy)
		_ = renderer.DrawLine(tipX, cy+dy, backX, cy+size/2+dy)
	}
}

// ── PS1 ───────────────────────────────────────────────────────────────────

// ps1Backdrop is the system menu's quiet page: a faint grid and a soft light
// behind the panel, so the grey panel reads as a floating sheet.
func (h *HomeLayout) ps1Backdrop(renderer *sdl.Renderer) {
	if renderer == nil {
		return
	}
	homeGlowBlob(renderer, ScaleHomeRect(sdl.Rect{X: 190, Y: 190, W: 900, H: 350}, h.Width, h.Height), ColorInfo, 26)
	stepX := scaleX(64, h.Width)
	stepY := scaleY(48, h.Height)
	if stepX <= 0 || stepY <= 0 {
		return
	}
	top := scaleY(150, h.Height)
	bottom := scaleY(640, h.Height)
	setDrawColor(renderer, WithAlpha(ColorTextPrimary(), 7))
	for x := int32(0); x <= h.Width; x += stepX {
		_ = renderer.DrawLine(x, top, x, bottom)
	}
	setDrawColor(renderer, WithAlpha(ColorTextPrimary(), 5))
	for y := top; y <= bottom; y += stepY {
		_ = renderer.DrawLine(0, y, h.Width, y)
	}
}

// ps1PageChrome draws the arrows that say the menu has another page each way.
func (h *HomeLayout) ps1PageChrome(renderer *sdl.Renderer) {
	if renderer == nil {
		return
	}
	pages := max(1, (len(h.dyn.tiles)+homePS1PageSize-1)/homePS1PageSize)
	if pages < 2 {
		return
	}
	page := h.dyn.carIdx / homePS1PageSize
	cy := scaleY(383, h.Height)
	size := max32(8, scaleY(16, h.Height))
	if page > 0 {
		retroChevron(renderer, scaleX(92, h.Width), cy, size, -1, WithAlpha(ColorTextPrimary(), 180))
	}
	if page < pages-1 {
		retroChevron(renderer, scaleX(1188, h.Width), cy, size, 1, WithAlpha(ColorTextPrimary(), 180))
	}
}

// ── PS2 ───────────────────────────────────────────────────────────────────

// ps2Tower draws the browser's column of light: the glowing shaft that rises
// and falls through the orb, the console's one piece of scenery.
func (h *HomeLayout) ps2Tower(renderer *sdl.Renderer, orb sdl.Rect) {
	if renderer == nil || orb.W <= 0 {
		return
	}
	cx := orb.X + orb.W/2
	top := scaleY(122, h.Height)
	bottom := scaleY(632, h.Height)
	base := max32(2, scaleX(16, h.Width))
	for i := -5; i <= 5; i++ {
		d := 5 - absInt(i)
		w := max32(1, base*int32(d)/5)
		alpha := uint8(7 + d*5)
		x := cx + int32(float64(i)*float64(orb.W)/24) - w/2
		fillRoundedRect(renderer, x, top, w, orb.Y+orb.H/2-top, w/2, WithAlpha(ColorAccent, alpha))
		fillRoundedRect(renderer, x, orb.Y+orb.H/2, w, bottom-(orb.Y+orb.H/2), w/2, WithAlpha(ColorAccent, alpha/2+4))
	}
}

// ── XMB (PS3 and PSP) ─────────────────────────────────────────────────────

// xmbCategories is the dim glyph row across the top of an XMB screen: the
// console's category headings. They are scenery, not controls; the D-pad
// walks the items below.
var xmbCategories = [...]string{"user", "settings", "image", "music", "video", "game", "network"}

// ── PS4 ───────────────────────────────────────────────────────────────────
