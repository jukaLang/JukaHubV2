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
	"math"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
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

// retroSquare centres a square of `side` design units at (cx, cy): console
// icons stay square even on the compact 4:3 canvas.
func (h *HomeLayout) retroSquare(cx, cy, side float64) sdl.Rect {
	pix := h.mobilePix(side)
	at := h.carDesignRect(cx, cy, 0, 0)
	return sdl.Rect{X: at.X - pix/2, Y: at.Y - pix/2, W: pix, H: pix}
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

// ps2ListPanel is the glass sheet the browser rows stand on, with its
// scrollbar when the list runs past the seven visible rows.
func (h *HomeLayout) ps2ListPanel(renderer *sdl.Renderer) {
	if renderer == nil {
		return
	}
	panel := ScaleHomeRect(sdl.Rect{X: 116, Y: 190, W: 700, H: 404}, h.Width, h.Height)
	if panel.W <= 0 || panel.H <= 0 {
		return
	}
	radius := scaleX(10, h.Width)
	fillRoundedRect(renderer, panel.X, panel.Y, panel.W, panel.H, radius, WithAlpha(ColorSurface, 118))
	strokeRoundedRect(renderer, panel.X, panel.Y, panel.W, panel.H, radius, 1, WithAlpha(ColorTextPrimary(), 18))
	// The header rule under BROWSER.
	setDrawColor(renderer, WithAlpha(ColorTextPrimary(), 16))
	_ = renderer.DrawLine(panel.X+scaleX(26, h.Width), panel.Y+scaleY(46, h.Height),
		panel.X+panel.W-scaleX(20, h.Width), panel.Y+scaleY(46, h.Height))
	h.ps2Scrollbar(renderer, panel)
}

// ps2Scrollbar is the browser's place marker: a track down the panel's right
// edge with a thumb the size of the visible share of the list.
func (h *HomeLayout) ps2Scrollbar(renderer *sdl.Renderer, panel sdl.Rect) {
	n := len(h.dyn.tiles)
	const visible = 7
	if n <= visible {
		return
	}
	trackX := panel.X + panel.W - scaleX(16, h.Width)
	trackY := panel.Y + scaleY(62, h.Height)
	trackH := panel.H - scaleY(84, h.Height)
	if trackH <= 0 {
		return
	}
	setDrawColor(renderer, WithAlpha(ColorTextPrimary(), 16))
	_ = renderer.FillRect(&sdl.Rect{X: trackX, Y: trackY, W: max32(1, scaleX(3, h.Width)), H: trackH})
	thumbH := max32(scaleY(18, h.Height), trackH*visible/int32(n))
	if thumbH > trackH {
		thumbH = trackH
	}
	room := trackH - thumbH
	pos := int32(0)
	if n > 1 {
		pos = int32(math.Round(float64(room) * float64(h.dyn.carIdx) / float64(n-1)))
	}
	fillRoundedRect(renderer, trackX, trackY+pos, max32(1, scaleX(3, h.Width)), thumbH,
		max32(1, scaleX(2, h.Width)), WithAlpha(ColorAccent, 175))
}

// ps2RowIcon is the little square badge before each browser row.
func (h *HomeLayout) ps2RowIcon(renderer *sdl.Renderer, r sdl.Rect, icon string, ink sdl.Color) {
	side := min32(scaleX(28, h.Width), scaleY(28, h.Height))
	box := sdl.Rect{X: r.X + scaleX(14, h.Width), Y: r.Y + (r.H-side)/2, W: side, H: side}
	if box.W <= 0 || box.H <= 0 {
		return
	}
	radius := scaleX(6, h.Width)
	fillRoundedRect(renderer, box.X, box.Y, box.W, box.H, radius, WithAlpha(ColorIconSurface, 165))
	g := box.W * 62 / 100
	drawHomeGlyphTinted(renderer, icon, sdl.Rect{X: box.X + (box.W-g)/2, Y: box.Y + (box.H-g)/2, W: g, H: g}, ink)
}

// ps2Detail names the selected item inside the orb.
func (h *HomeLayout) ps2Detail(renderer *sdl.Renderer, fonts HomeFonts, orb sdl.Rect, cx, cy, side int32) {
	i := h.dyn.carIdx
	if renderer == nil || i < 0 || i >= len(h.dyn.tiles) {
		return
	}
	item := h.Items[h.dyn.tiles[i].ID]
	maxW := orb.W - scaleX(36, h.Width)
	if maxW <= 0 {
		return
	}
	y := cy + side/2 + scaleY(14, h.Height)
	if fonts.Card != nil {
		drawText(renderer, fonts.Card, ellipsize(fonts.Card, item.Title, maxW), cx, y, ColorTextPrimary(), textAlignCenter)
		y += int32(fonts.Card.Height()) + scaleY(4, h.Height)
	}
	if fonts.Small != nil && item.Subtitle != "" {
		drawText(renderer, fonts.Small, ellipsize(fonts.Small, item.Subtitle, maxW), cx, y, ColorTextSecondary(), textAlignCenter)
	}
}

// ── XMB (PS3 and PSP) ─────────────────────────────────────────────────────

// xmbCategories is the dim glyph row across the top of an XMB screen: the
// console's category headings. They are scenery, not controls; the D-pad
// walks the items below.
var xmbCategories = [...]string{"user", "settings", "image", "music", "video", "game", "network"}

// xmbCategoryStrip draws the category row and its hairline. size is the
// design-unit glyph size; the first heading is the one the bar is "on".
func (h *HomeLayout) xmbCategoryStrip(renderer *sdl.Renderer, y, size float64) {
	if renderer == nil || len(xmbCategories) == 0 {
		return
	}
	left, right := 150.0, 1130.0
	step := (right - left) / float64(len(xmbCategories)-1)
	for i, name := range xmbCategories {
		cx := left + float64(i)*step
		ink := WithAlpha(ColorTextPrimary(), 96)
		if i == 0 {
			ink = WithAlpha(ColorTextPrimary(), 210)
		}
		drawHomeGlyphTinted(renderer, name, h.retroSquare(cx, y, size), ink)
		if i == 0 {
			bar := h.carDesignRect(cx-9, y+size*0.62, 18, 2)
			fillRoundedRect(renderer, bar.X, bar.Y, bar.W, bar.H, bar.H/2, WithAlpha(ColorAccent, 210))
		}
	}
	rule := h.carDesignRect(left-size*2, y+size*0.95, right-left+size*4, 1)
	setDrawColor(renderer, WithAlpha(ColorTextPrimary(), 16))
	_ = renderer.FillRect(&rule)
}

// xmbLuminousLine is the crossing line: a white core over two soft passes.
func (h *HomeLayout) xmbLuminousLine(renderer *sdl.Renderer, y int32) {
	if renderer == nil {
		return
	}
	l, r := scaleX(48, h.Width), h.Width-scaleX(48, h.Width)
	setDrawColor(renderer, WithAlpha(ColorInfo, 46))
	_ = renderer.DrawLine(l, y-1, r, y-1)
	_ = renderer.DrawLine(l, y+1, r, y+1)
	setDrawColor(renderer, WithAlpha(ColorTextPrimary(), 120))
	_ = renderer.DrawLine(l, y, r, y)
	setDrawColor(renderer, WithAlpha(sdl.Color{R: 255, G: 255, B: 255, A: 255}, 210))
	_ = renderer.DrawLine(scaleX(180, h.Width), y, h.Width-scaleX(180, h.Width), y)
}

// xmbPreview is the selected item's oversized ghost on the right of the bar,
// the way the XMB shows the item's graphic behind its name.
func (h *HomeLayout) xmbPreview(renderer *sdl.Renderer, fonts HomeFonts, cx, cy, side float64) {
	i := h.dyn.carIdx
	if renderer == nil || i < 0 || i >= len(h.dyn.tiles) {
		return
	}
	item := h.Items[h.dyn.tiles[i].ID]
	icon := item.Icon
	if icon == "" {
		icon = "apps"
	}
	drawHomeGlyphTinted(renderer, icon, h.retroSquare(cx, cy, side), WithAlpha(ColorTextPrimary(), 24))
}

// pspFloorGlow lights the floor under the PSP crossbar.
func (h *HomeLayout) pspFloorGlow(renderer *sdl.Renderer) {
	if renderer == nil {
		return
	}
	homeGlowBlob(renderer, ScaleHomeRect(sdl.Rect{X: 240, Y: 300, W: 800, H: 90}, h.Width, h.Height), ColorInfo, 22)
}

// pspLabelPlate is the soft plate behind the selected crossbar label.
func (h *HomeLayout) pspLabelPlate(renderer *sdl.Renderer, label string, font *ttf.Font, cx, y int32) {
	if renderer == nil || font == nil || label == "" {
		return
	}
	w, _ := measureText(font, label)
	padX := scaleX(14, h.Width)
	padY := scaleY(4, h.Height)
	plate := sdl.Rect{X: cx - w/2 - padX, Y: y - padY, W: w + 2*padX, H: int32(font.Height()) + 2*padY}
	if plate.W <= 0 || plate.H <= 0 {
		return
	}
	radius := plate.H / 2
	fillRoundedRect(renderer, plate.X, plate.Y, plate.W, plate.H, radius, WithAlpha(ColorSurfaceRaised, 120))
	strokeRoundedRect(renderer, plate.X, plate.Y, plate.W, plate.H, radius, 1, WithAlpha(ColorAccent, 90))
}

// ── PS4 ───────────────────────────────────────────────────────────────────

// ps4Splash is the selected item's oversized ghost behind the shelf, the dim
// key art the console's Home shows behind the row.
func (h *HomeLayout) ps4Splash(renderer *sdl.Renderer, cx, cy, side float64) {
	i := h.dyn.carIdx
	if renderer == nil || i < 0 || i >= len(h.dyn.tiles) {
		return
	}
	item := h.Items[h.dyn.tiles[i].ID]
	icon := item.Icon
	if icon == "" {
		icon = "apps"
	}
	drawHomeGlyphTinted(renderer, icon, h.retroSquare(cx, cy, side), WithAlpha(ColorTextPrimary(), 20))
}
