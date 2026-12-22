package main

// themeconsoleclassic.go — the remaining console styles' Home compositions.
//
// Every console style composes Home in its own shape instead of borrowing a
// generic layout. The nine here are the SNES, Nintendo 64, GameCube, Xbox,
// Xbox One, Xbox 360, Mega Drive, Dreamcast and Atari 2600:
//
//   - Nintendo 64 Style: three wide panels in a row, each with the four
//     status colours along its top edge, its icon on a plate and its name
//     under the icon.
//   - Dreamcast Style: five square tiles in a row under an orange glow, the
//     selected tile ringed and named below the row.
//   - Atari 2600 Style: four wide panels standing on a wood-toned shelf, each
//     an icon and its name beside an amber switch stripe.
//   - Mega Drive Style: four tall cartridge spines in a row, numbered at the
//     top, an accent band over the name at the bottom.
//   - Super Nintendo Style: a paged four-by-two grid of bevelled panels with
//     a small accent strip, an icon and two lines of text.
//   - GameCube Style: a paged three-by-two grid of square tiles with an inner
//     display plate holding the icon and the name under it.
//   - Xbox One Style: a paged Metro grid, two columns by three rows of flat
//     wide tiles.
//   - Xbox 360 Style: a paged two-by-two grid of white panels with a green
//     guide line along each panel's bottom edge.
//   - Xbox Style: one large featured tile on the left and a compact three-by-
//     two grid of small tiles beside it.
//
// The geometry follows the Home layout design: positions in 1280x720 design
// units scaled to the canvas, every tile inside the body's safe area
// (y 148..650 design units), one focus treatment (glow and ring in the
// theme's own ring colours), and the same tile actions and edit mode as any
// other Home. No console marks or artwork.

import (
	"strconv"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// The console styles that draw their own composition (themeconsoleclassic.go).
const (
	homeCarouselSNES      = "snes"
	homeCarouselN64       = "n64"
	homeCarouselGameCube  = "gamecube"
	homeCarouselMegaDrive = "megadrive"
	homeCarouselXbox      = "xbox"
	homeCarouselXboxOne   = "xboxone"
	homeCarouselXbox360   = "xbox360"
	homeCarouselDreamcast = "dreamcast"
	homeCarouselAtari     = "atari2600"
)

// How a console style arranges its tiles.
const (
	// consoleLayoutRow: a clamped row of equal panels on a track, the
	// focused tile in the middle of the track's slots.
	consoleLayoutRow = iota
	// consoleLayoutGrid: a paged grid of columns by rows.
	consoleLayoutGrid
	// consoleLayoutFeature: one large tile on the left and a grid of small
	// tiles on the right.
	consoleLayoutFeature
)

// consoleHomeSpec is one console style's composition in 1280x720 design
// units. Row styles use slots and gapX; grid styles use cols, rows, gapX and
// gapY; the feature style uses cols/rows for its small grid and w/h for the
// featured tile.
type consoleHomeSpec struct {
	mode     int
	cols     int
	rows     int
	slots    int
	w, h     float64
	gapX     float64
	gapY     float64
	y        float64
	heading  string
	// wood marks the Atari shelf line and dots the page indicator (0 none).
	wood bool
}

// consoleHomeSpecs are the compositions, keyed by carousel style.
var consoleHomeSpecs = map[string]consoleHomeSpec{
	homeCarouselN64:       {mode: consoleLayoutRow, slots: 3, w: 300, h: 212, gapX: 28, y: 250, heading: "Nintendo 64"},
	homeCarouselMegaDrive: {mode: consoleLayoutRow, slots: 4, w: 196, h: 292, gapX: 24, y: 188, heading: "Mega Drive"},
	homeCarouselDreamcast: {mode: consoleLayoutRow, slots: 5, w: 164, h: 164, gapX: 22, y: 262, heading: "Dreamcast"},
	homeCarouselAtari:     {mode: consoleLayoutRow, slots: 4, w: 252, h: 140, gapX: 20, y: 252, heading: "Atari 2600", wood: true},
	homeCarouselSNES:      {mode: consoleLayoutGrid, cols: 4, rows: 2, w: 240, h: 150, gapX: 22, gapY: 22, y: 226, heading: "Super Nintendo"},
	homeCarouselGameCube:  {mode: consoleLayoutGrid, cols: 3, rows: 2, w: 176, h: 176, gapX: 30, gapY: 30, y: 186, heading: "GameCube"},
	homeCarouselXboxOne:   {mode: consoleLayoutGrid, cols: 2, rows: 3, w: 480, h: 104, gapX: 20, gapY: 18, y: 196, heading: "Xbox One"},
	homeCarouselXbox360:   {mode: consoleLayoutGrid, cols: 2, rows: 2, w: 420, h: 176, gapX: 24, gapY: 22, y: 230, heading: "Xbox 360"},
	homeCarouselXbox:      {mode: consoleLayoutFeature, cols: 3, rows: 2, w: 500, h: 320, gapX: 18, gapY: 18, y: 176, heading: "Xbox"},
}

// The featured layout's small tile grid: on the right of the big tile.
const (
	consoleFeatureX    = 140.0
	consoleFeatureSide = 140.0
	consoleFeatureGrid = 700.0
	consoleFeatureGap  = 10.0
)

// consoleClassicStyle reports a style drawn by this file.
func consoleClassicStyle(style string) bool {
	_, ok := consoleHomeSpecs[style]
	return ok
}

// consoleClassicHeading is the style's page heading, if it has one.
func consoleClassicHeading(style string) (string, bool) {
	spec, ok := consoleHomeSpecs[style]
	if !ok {
		return "", false
	}
	return spec.heading, true
}

// consoleClassicPerPage is how many tiles one page holds: zero for a row.
func consoleClassicPerPage(spec consoleHomeSpec) int {
	switch spec.mode {
	case consoleLayoutGrid:
		return spec.cols * spec.rows
	case consoleLayoutFeature:
		return 1 + spec.cols*spec.rows
	}
	return 0
}

// consoleClassicTileRect is tile i's rect on the canvas for the active
// console style; false when the tile is off the row or on another page.
func (h *HomeLayout) consoleClassicTileRect(i int) (sdl.Rect, bool) {
	spec, ok := consoleHomeSpecs[homeConsoleLook.carousel]
	if !ok || h == nil {
		return sdl.Rect{}, false
	}
	n := len(h.dyn.tiles)
	if i < 0 || i >= n {
		return sdl.Rect{}, false
	}
	focus := h.dyn.carIdx
	if focus < 0 || focus >= n {
		focus = 0
	}
	switch spec.mode {
	case consoleLayoutRow:
		shown := min(n, spec.slots)
		start := 0
		if n > spec.slots {
			start = max(0, min(focus-spec.slots/2, n-spec.slots))
		}
		slot := i - start
		if slot < 0 || slot >= shown {
			return sdl.Rect{}, false
		}
		total := float64(shown)*spec.w + float64(shown-1)*spec.gapX
		x := (float64(HomeBaseWidth)-total)/2 + float64(slot)*(spec.w+spec.gapX)
		return h.carDesignRect(x, spec.y, spec.w, spec.h), true
	case consoleLayoutGrid:
		per := spec.cols * spec.rows
		if i/per != focus/per {
			return sdl.Rect{}, false
		}
		slot := i % per
		col, row := slot%spec.cols, slot/spec.cols
		total := float64(spec.cols)*spec.w + float64(spec.cols-1)*spec.gapX
		x := (float64(HomeBaseWidth)-total)/2 + float64(col)*(spec.w+spec.gapX)
		y := spec.y + float64(row)*(spec.h+spec.gapY)
		return h.carDesignRect(x, y, spec.w, spec.h), true
	case consoleLayoutFeature:
		per := 1 + spec.cols*spec.rows
		if i/per != focus/per {
			return sdl.Rect{}, false
		}
		slot := i % per
		if slot == 0 {
			return h.carDesignRect(consoleFeatureX, spec.y, spec.w, spec.h), true
		}
		col, row := (slot-1)%spec.cols, (slot-1)/spec.cols
		x := consoleFeatureGrid + float64(col)*(consoleFeatureSide+spec.gapX)
		y := spec.y + consoleFeatureGap + float64(row)*(consoleFeatureSide+spec.gapY)
		return h.carDesignRect(x, y, consoleFeatureSide, consoleFeatureSide), true
	}
	return sdl.Rect{}, false
}

// consoleClassicStepFrom walks the style's tiles: rows step left and right
// and hold at the ends; grids step by their columns and rows, change page
// past their last tile and leave the body at the top and bottom edges; the
// featured layout steps left and right through the list and leaves Up and
// Down for the header and footer.
func (h *HomeLayout) consoleClassicStepFrom(cur HomeFocusID, i int, direction FocusDirection) (HomeFocusID, bool) {
	spec, ok := consoleHomeSpecs[homeConsoleLook.carousel]
	n := len(h.dyn.tiles)
	if !ok || n == 0 || i < 0 || i >= n {
		return cur, true
	}
	switch spec.mode {
	case consoleLayoutRow:
		switch direction {
		case FocusLeft:
			if i > 0 {
				return h.dyn.tiles[i-1].ID, true
			}
		case FocusRight:
			if i+1 < n {
				return h.dyn.tiles[i+1].ID, true
			}
		case FocusUp, FocusDown:
			return "", false
		}
		return cur, true
	case consoleLayoutFeature:
		switch direction {
		case FocusLeft:
			if i > 0 {
				return h.dyn.tiles[i-1].ID, true
			}
		case FocusRight:
			if i+1 < n {
				return h.dyn.tiles[i+1].ID, true
			}
		case FocusUp, FocusDown:
			return "", false
		}
		return cur, true
	case consoleLayoutGrid:
		per := spec.cols * spec.rows
		page := i / per
		slot := i % per
		col, row := slot%spec.cols, slot/spec.cols
		inPage := min(per, n-page*per)
		lastRow := (inPage - 1) / spec.cols
		switch direction {
		case FocusLeft:
			if col > 0 || (i > 0 && (i-1)/per == page) {
				return h.dyn.tiles[i-1].ID, true
			}
			if slot == 0 && page > 0 {
				return h.dyn.tiles[i-1].ID, true
			}
		case FocusRight:
			if i+1 < n && (i+1)/per == page && (col+1 < spec.cols || row < lastRow) {
				return h.dyn.tiles[i+1].ID, true
			}
			if i+1 < n && (i+1)%per == 0 {
				return h.dyn.tiles[i+1].ID, true
			}
		case FocusUp:
			if row > 0 {
				return h.dyn.tiles[i-spec.cols].ID, true
			}
			return "", false
		case FocusDown:
			if row < lastRow && i+spec.cols < n && (i+spec.cols)/per == page {
				return h.dyn.tiles[i+spec.cols].ID, true
			}
			return "", false
		}
		return cur, true
	}
	return cur, true
}

// consoleClassicIcon is the tile's glyph, with the app glyph as fallback.
func consoleClassicIcon(item HomeItem) string {
	if item.Icon != "" {
		return item.Icon
	}
	return "apps"
}

// consoleClassicCentered writes one centred line, ellipsised to maxW.
func consoleClassicCentered(renderer *sdl.Renderer, f *ttf.Font, text string, cx, y, maxW int32, ink sdl.Color) {
	if renderer == nil || f == nil || text == "" || maxW <= 0 {
		return
	}
	label := ellipsize(f, text, maxW)
	w, _ := measureText(f, label)
	drawText(renderer, f, label, cx-w/2, y, ink, textAlignLeft)
}

// consoleClassicLeft writes one left-aligned line, ellipsised to maxW.
func consoleClassicLeft(renderer *sdl.Renderer, f *ttf.Font, text string, x, y, maxW int32, ink sdl.Color) {
	if renderer == nil || f == nil || text == "" || maxW <= 0 {
		return
	}
	drawText(renderer, f, ellipsize(f, text, maxW), x, y, ink, textAlignLeft)
}

// consoleClassicBackdrop is each style's own light: the palette's two blooms
// washed down the page, with one soft glow (or the Atari shelf) that belongs
// to the composition.
func (h *HomeLayout) consoleClassicBackdrop(renderer *sdl.Renderer, spec consoleHomeSpec, style string) {
	if renderer == nil || h.Height <= 0 {
		return
	}
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	bloom, bloom2 := themeBackdropBlooms(nil)
	page := sdl.Rect{X: 0, Y: 0, W: h.Width, H: h.Height}
	homeWash(renderer, page, bloom, 40, 0)
	homeWash(renderer, page, bloom2, 0, 60)
	rect := func(x, y, w, hh float64) sdl.Rect {
		return ScaleHomeRect(sdl.Rect{X: int32(x), Y: int32(y), W: int32(w), H: int32(hh)}, h.Width, h.Height)
	}
	switch style {
	case homeCarouselGameCube:
		homeGlowBlob(renderer, rect(260, 150, 760, 440), ColorAccent, 46)
	case homeCarouselDreamcast:
		homeGlowBlob(renderer, rect(130, 290, 1020, 280), ColorAccent, 48)
	case homeCarouselXbox:
		homeGlowBlob(renderer, rect(80, 140, 640, 420), ColorAccent, 42)
	case homeCarouselXboxOne:
		homeGlowBlob(renderer, rect(120, 130, 1040, 460), ColorAccent, 34)
	case homeCarouselXbox360:
		homeGlowBlob(renderer, rect(180, 200, 920, 430), ColorAccent, 32)
	case homeCarouselAtari:
		// The shelf the row of panels stands on.
		shelf := scaleHomeShelf(h)
		fillRoundedRect(renderer, shelf.X, shelf.Y, shelf.W, shelf.H, shelf.H/2, WithAlpha(ColorSurfaceRaised, 235))
		strokeRoundedRect(renderer, shelf.X, shelf.Y, shelf.W, shelf.H, shelf.H/2, 1, ColorBorderDefault)
	}
}

// scaleHomeShelf is the Atari shelf bar in canvas pixels, under the tiles.
func scaleHomeShelf(h *HomeLayout) sdl.Rect {
	x := scaleX(86, h.Width)
	w := h.Width - 2*x
	y := scaleY(406, h.Height)
	th := max32(8, scaleY(14, h.Height))
	return sdl.Rect{X: x, Y: y, W: w, H: th}
}

// consoleClassicRender draws the body for the active console style.
func (h *HomeLayout) consoleClassicRender(renderer *sdl.Renderer, fonts HomeFonts, data HomeViewData, focused HomeFocusID) {
	style := homeConsoleLook.carousel
	spec, ok := consoleHomeSpecs[style]
	if renderer == nil || !ok || !h.retroActive() {
		return
	}
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	h.consoleClassicBackdrop(renderer, spec, style)
	focusIdx := -1
	for i, t := range h.dyn.tiles {
		item := h.Items[t.ID]
		if item.Rect.W <= 0 || item.Rect.H <= 0 {
			continue
		}
		if t.ID == focused {
			focusIdx = i
			continue
		}
		h.consoleClassicPaint(renderer, fonts, spec, style, i, t, item, data, focused)
	}
	if focusIdx >= 0 {
		t := h.dyn.tiles[focusIdx]
		h.consoleClassicPaint(renderer, fonts, spec, style, focusIdx, t, h.Items[t.ID], data, focused)
	}
	h.consoleClassicChrome(renderer, fonts, spec, style, len(h.dyn.tiles))
	if homeEdit.open {
		for _, t := range h.dyn.tiles {
			item := h.Items[t.ID]
			if t.Kind == homeTileAdd || item.Rect.W <= 0 {
				continue
			}
			h.drawEditBadges(renderer, fonts, t, item.Rect, false)
		}
	}
}

// consoleClassicPaint paints one tile, pressed or not.
func (h *HomeLayout) consoleClassicPaint(renderer *sdl.Renderer, fonts HomeFonts, spec consoleHomeSpec, style string, idx int, t homeDynTile, item HomeItem, data HomeViewData, focused HomeFocusID) {
	if item.Rect.W <= 0 || item.Rect.H <= 0 {
		return
	}
	r := item.Rect
	if data.Pressed == t.ID {
		r.Y += homePressOffset(data.PressDepth, h.Height)
	}
	h.consoleClassicTile(renderer, fonts, spec, style, idx, t, item, r, t.ID == focused)
}

// consoleClassicTile paints one tile in the style's own shape. selected is
// whether it wears the focus treatment.
func (h *HomeLayout) consoleClassicTile(renderer *sdl.Renderer, fonts HomeFonts, spec consoleHomeSpec, style string, idx int, t homeDynTile, item HomeItem, r sdl.Rect, selected bool) {
	if renderer == nil || r.W <= 0 || r.H <= 0 {
		return
	}
	base := item.Rect
	icon := consoleClassicIcon(item)
	radius := homeTileRadius
	ink := ColorTextPrimary()
	subInk := ColorTextSecondary()
	if t.Dim {
		ink = ColorTextTertiary()
		subInk = ColorTextTertiary()
	}
	pad := scaleX(18, h.Width)
	switch style {
	case homeCarouselN64:
		face := WithAlpha(ColorSurfaceRaised, 232)
		if selected {
			face = ColorSurfaceRaised
		}
		fillRoundedRectAt(renderer, base, r, radius, face)
		strokeRoundedRectAt(renderer, base, r, radius, 1, ColorBorderDefault)
		if selected {
			drawHomeFocusGlow(renderer, r)
			drawHomeFocusRing(renderer, base, r, radius)
		}
		// The console's four colours as a small status strip along the top.
		dots := [...]sdl.Color{ColorInfo, ColorDanger, ColorSuccess, ColorWarning}
		dot := max32(4, scaleX(10, h.Width))
		x := r.X + pad
		y := r.Y + scaleY(16, h.Height)
		for _, c := range dots {
			fillRoundedRect(renderer, x, y, dot, dot, dot/3, c)
			x += dot + scaleX(6, h.Width)
		}
		side := min32(r.W*42/100, r.H*44/100)
		plate := sdl.Rect{X: r.X + (r.W-side)/2, Y: r.Y + scaleY(48, h.Height), W: side, H: side}
		fillRoundedRect(renderer, plate.X, plate.Y, plate.W, plate.H, min32(homeIconRadius, max32(2, side/3)), WithAlpha(ColorIconSurface, 230))
		drawHomeGlyphTinted(renderer, icon, insetRect(plate, side/4), ink)
		f := fonts.Card
		if f == nil {
			f = fonts.Tile
		}
		consoleClassicCentered(renderer, f, item.Title, r.X+r.W/2, r.Y+scaleY(124, h.Height), r.W-scaleX(24, h.Width), ink)
	case homeCarouselMegaDrive:
		face := WithAlpha(ColorSurfaceRaised, 238)
		if selected {
			face = ColorSurfaceRaised
		}
		fillRoundedRectAt(renderer, base, r, radius, face)
		strokeRoundedRectAt(renderer, base, r, radius, 1, ColorBorderDefault)
		if selected {
			drawHomeFocusGlow(renderer, r)
			drawHomeFocusRing(renderer, base, r, radius)
		}
		if fonts.Meta != nil {
			num := strconv.Itoa(idx + 1)
			if len(num) < 2 {
				num = "0" + num
			}
			drawText(renderer, fonts.Meta, num, r.X+scaleX(16, h.Width), r.Y+scaleY(14, h.Height), ColorTextTertiary(), textAlignLeft)
		}
		bar := sdl.Rect{X: r.X + pad, Y: r.Y + scaleY(46, h.Height), W: r.W - 2*pad, H: max32(2, scaleY(4, h.Height))}
		fillRoundedRect(renderer, bar.X, bar.Y, bar.W, bar.H, bar.H/2, ColorAccent)
		side := min32(r.W*52/100, r.H*36/100)
		plate := sdl.Rect{X: r.X + (r.W-side)/2, Y: r.Y + scaleY(86, h.Height), W: side, H: side}
		drawHomeGlyphTinted(renderer, icon, insetRect(plate, side/4), ink)
		ruleY := r.Y + r.H - scaleY(86, h.Height)
		fillRoundedRect(renderer, r.X+pad, ruleY, r.W-2*pad, max32(1, scaleY(2, h.Height)), 1, WithAlpha(ColorTextPrimary(), 34))
		consoleClassicCentered(renderer, fonts.Card, item.Title, r.X+r.W/2, ruleY+scaleY(14, h.Height), r.W-scaleX(24, h.Width), ink)
	case homeCarouselDreamcast:
		face := WithAlpha(ColorSurfaceRaised, 246)
		fillRoundedRectAt(renderer, base, r, radius, face)
		strokeRoundedRectAt(renderer, base, r, radius, 1, ColorBorderDefault)
		if selected {
			drawHomeFocusGlow(renderer, r)
			drawHomeFocusRing(renderer, base, r, radius)
		}
		side := min32(r.W*54/100, r.H*54/100)
		drawHomeGlyphTinted(renderer, icon, sdl.Rect{X: r.X + (r.W-side)/2, Y: r.Y + (r.H-side)/2, W: side, H: side}, ink)
		f := fonts.Meta
		if selected {
			f = fonts.Card
		}
		consoleClassicCentered(renderer, f, item.Title, r.X+r.W/2, r.Y+r.H+scaleY(10, h.Height), r.W+scaleX(16, h.Width), ink)
	case homeCarouselAtari:
		face := WithAlpha(ColorSurfaceRaised, 242)
		if selected {
			face = ColorSurfaceRaised
		}
		fillRoundedRectAt(renderer, base, r, radius, face)
		strokeRoundedRectAt(renderer, base, r, radius, 2, ColorBorderDefault)
		if selected {
			drawHomeFocusGlow(renderer, r)
			drawHomeFocusRing(renderer, base, r, radius)
		}
		stripeW := max32(4, scaleX(8, h.Width))
		fillRoundedRect(renderer, r.X+scaleX(14, h.Width), r.Y+scaleY(16, h.Height), stripeW, r.H-scaleY(32, h.Height), stripeW/2, ColorAccent)
		side := min32(r.H*46/100, r.W*30/100)
		gx := r.X + scaleX(34, h.Width)
		drawHomeGlyphTinted(renderer, icon, sdl.Rect{X: gx, Y: r.Y + (r.H-side)/2, W: side, H: side}, ink)
		tx := gx + side + scaleX(14, h.Width)
		maxW := r.X + r.W - tx - scaleX(12, h.Width)
		consoleClassicLeft(renderer, fonts.Card, item.Title, tx, r.Y+scaleY(30, h.Height), maxW, ink)
		consoleClassicLeft(renderer, fonts.Meta, item.Subtitle, tx, r.Y+scaleY(62, h.Height), maxW, subInk)
	case homeCarouselSNES:
		face := WithAlpha(ColorSurfaceRaised, 240)
		if selected {
			face = ColorSurfaceRaised
		}
		fillRoundedRectAt(renderer, base, r, radius, face)
		strokeRoundedRectAt(renderer, base, r, radius, 1, ColorBorderDefault)
		bevel := insetRect(r, max32(2, scaleX(3, h.Width)))
		strokeRoundedRect(renderer, bevel.X, bevel.Y, bevel.W, bevel.H, max32(2, radius-1), 1, WithAlpha(ColorTextPrimary(), 26))
		if selected {
			drawHomeFocusGlow(renderer, r)
			drawHomeFocusRing(renderer, base, r, radius)
		}
		fillRoundedRect(renderer, r.X+scaleX(16, h.Width), r.Y+scaleY(14, h.Height), max32(12, r.W*26/100), max32(3, scaleY(4, h.Height)), 2, ColorAccent)
		side := min32(r.H*42/100, scaleY(48, h.Height))
		gx := r.X + pad
		gy := r.Y + (r.H-side)/2 + scaleY(4, h.Height)
		drawHomeGlyphTinted(renderer, icon, sdl.Rect{X: gx, Y: gy, W: side, H: side}, ink)
		tx := gx + side + scaleX(14, h.Width)
		maxW := r.X + r.W - tx - scaleX(14, h.Width)
		consoleClassicLeft(renderer, fonts.Card, item.Title, tx, r.Y+scaleY(30, h.Height), maxW, ink)
		consoleClassicLeft(renderer, fonts.Meta, item.Subtitle, tx, r.Y+scaleY(62, h.Height), maxW, subInk)
	case homeCarouselGameCube:
		face := WithAlpha(ColorSurfaceRaised, 238)
		if selected {
			face = ColorSurfaceRaised
		}
		fillRoundedRectAt(renderer, base, r, radius, face)
		strokeRoundedRectAt(renderer, base, r, radius, 1, ColorBorderDefault)
		if selected {
			drawHomeFocusGlow(renderer, r)
			drawHomeFocusRing(renderer, base, r, radius)
		}
		plate := insetRect(r, scaleX(14, h.Width))
		plateH := plate.H * 64 / 100
		fillRoundedRect(renderer, plate.X, plate.Y, plate.W, plateH, max32(3, radius-2), WithAlpha(ColorSurfaceAlt, 210))
		side := min32(plate.W*40/100, plateH*56/100)
		drawHomeGlyphTinted(renderer, icon, sdl.Rect{X: plate.X + (plate.W-side)/2, Y: plate.Y + (plateH-side)/2, W: side, H: side}, ink)
		consoleClassicCentered(renderer, fonts.Card, item.Title, r.X+r.W/2, plate.Y+plateH+scaleY(12, h.Height), r.W-scaleX(16, h.Width), ink)
	case homeCarouselXboxOne:
		face := WithAlpha(ColorSurfaceRaised, 236)
		if selected {
			face = ColorSurfaceRaised
		}
		fillRoundedRectAt(renderer, base, r, radius, face)
		strokeRoundedRectAt(renderer, base, r, radius, 1, ColorBorderDefault)
		if selected {
			drawHomeFocusGlow(renderer, r)
			drawHomeFocusRing(renderer, base, r, radius)
		}
		side := min32(r.H*44/100, scaleY(40, h.Height))
		gx := r.X + scaleX(22, h.Width)
		drawHomeGlyphTinted(renderer, icon, sdl.Rect{X: gx, Y: r.Y + (r.H-side)/2, W: side, H: side}, ink)
		tx := gx + side + scaleX(18, h.Width)
		maxW := r.X + r.W - tx - pad
		consoleClassicLeft(renderer, fonts.Card, item.Title, tx, r.Y+scaleY(22, h.Height), maxW, ink)
		consoleClassicLeft(renderer, fonts.Meta, item.Subtitle, tx, r.Y+scaleY(52, h.Height), maxW, subInk)
	case homeCarouselXbox360:
		fillRoundedRectAt(renderer, base, r, radius, ColorSurfaceRaised)
		strokeRoundedRectAt(renderer, base, r, radius, 1, ColorBorderDefault)
		if selected {
			drawHomeFocusGlow(renderer, r)
			drawHomeFocusRing(renderer, base, r, radius)
		}
		fillRoundedRect(renderer, r.X+pad, r.Y+r.H-scaleY(14, h.Height), r.W-2*pad, max32(2, scaleY(4, h.Height)), 2, WithAlpha(ColorInfo, 180))
		side := min32(r.H*42/100, scaleY(52, h.Height))
		gx := r.X + scaleX(22, h.Width)
		plate := sdl.Rect{X: gx, Y: r.Y + (r.H-side)/2, W: side, H: side}
		fillRoundedRect(renderer, plate.X, plate.Y, plate.W, plate.H, min32(homeIconRadius, max32(2, side/3)), WithAlpha(ColorIconSurface, 220))
		drawHomeGlyphTinted(renderer, icon, insetRect(plate, side/4), ink)
		tx := gx + side + scaleX(20, h.Width)
		maxW := r.X + r.W - tx - scaleX(22, h.Width)
		consoleClassicLeft(renderer, fonts.Card, item.Title, tx, r.Y+scaleY(34, h.Height), maxW, ink)
		consoleClassicLeft(renderer, fonts.Meta, item.Subtitle, tx, r.Y+scaleY(74, h.Height), maxW, subInk)
	case homeCarouselXbox:
		per := 1 + spec.cols*spec.rows
		if idx%per == 0 {
			// The featured tile: large icon plate on the left, name and line
			// to its right.
			fillRoundedGradient(renderer, r, radius, WithAlpha(ColorSurfaceRaised, 244), WithAlpha(ColorSurfaceAlt, 236), false)
			strokeRoundedRectAt(renderer, base, r, radius, 1, ColorBorderDefault)
			if selected {
				drawHomeFocusGlow(renderer, r)
				drawHomeFocusRing(renderer, base, r, radius)
			}
			side := min32(r.H*40/100, scaleY(128, h.Height))
			gx := r.X + scaleX(36, h.Width)
			plate := sdl.Rect{X: gx, Y: r.Y + scaleY(48, h.Height), W: side, H: side}
			fillRoundedRect(renderer, plate.X, plate.Y, plate.W, plate.H, min32(homeIconRadius, max32(2, side/3)), WithAlpha(ColorIconSurface, 230))
			drawHomeGlyphTinted(renderer, icon, insetRect(plate, side/4), ink)
			tx := gx + side + scaleX(28, h.Width)
			maxW := r.X + r.W - tx - scaleX(28, h.Width)
			consoleClassicLeft(renderer, fonts.Greeting, item.Title, tx, r.Y+scaleY(120, h.Height), maxW, ink)
			consoleClassicLeft(renderer, fonts.Helper, item.Subtitle, tx, r.Y+scaleY(162, h.Height), maxW, subInk)
			return
		}
		face := WithAlpha(ColorSurfaceRaised, 238)
		if selected {
			face = ColorSurfaceRaised
		}
		fillRoundedRectAt(renderer, base, r, radius, face)
		strokeRoundedRectAt(renderer, base, r, radius, 1, ColorBorderDefault)
		if selected {
			drawHomeFocusGlow(renderer, r)
			drawHomeFocusRing(renderer, base, r, radius)
		}
		side := min32(r.W*44/100, scaleY(48, h.Height))
		drawHomeGlyphTinted(renderer, icon, sdl.Rect{X: r.X + (r.W-side)/2, Y: r.Y + scaleY(24, h.Height), W: side, H: side}, ink)
		consoleClassicCentered(renderer, fonts.Card, item.Title, r.X+r.W/2, r.Y+scaleY(88, h.Height), r.W-scaleX(12, h.Width), ink)
	}
}

// consoleClassicChrome draws the page indicator: dots under a paged grid or
// featured layout, the Xbox One page counter, and the place counter under a
// row.
func (h *HomeLayout) consoleClassicChrome(renderer *sdl.Renderer, fonts HomeFonts, spec consoleHomeSpec, style string, n int) {
	if renderer == nil || n == 0 {
		return
	}
	per := consoleClassicPerPage(spec)
	if per <= 0 {
		if fonts.Small != nil && n > 1 {
			counter := strconv.Itoa(h.dyn.carIdx+1) + " / " + strconv.Itoa(n)
			drawText(renderer, fonts.Small, counter, h.Width/2, scaleY(606, h.Height), ColorTextTertiary(), textAlignCenter)
		}
		return
	}
	pages := max(1, (n+per-1)/per)
	if pages > 1 || style == homeCarouselGameCube || style == homeCarouselXboxOne {
		dot := max32(4, scaleX(8, h.Width))
		gap := max32(4, scaleX(12, h.Width))
		total := int32(pages)*dot + int32(pages-1)*gap
		x := (h.Width - total) / 2
		y := scaleY(616, h.Height)
		active := h.dyn.carIdx / per
		for p := 0; p < pages; p++ {
			c := WithAlpha(ColorTextPrimary(), 60)
			if p == active {
				c = homeFocusRingColor()
			}
			fillRoundedRect(renderer, x+int32(p)*(dot+gap), y, dot, dot, dot/2, c)
		}
	}
	if style == homeCarouselXboxOne && fonts.Small != nil && pages > 1 {
		counter := strconv.Itoa(h.dyn.carIdx/per+1) + " / " + strconv.Itoa(pages)
		drawText(renderer, fonts.Small, counter, h.Width-scaleX(72, h.Width), scaleY(602, h.Height), ColorTextTertiary(), textAlignRight)
	}
}

// drawConsoleClassicSketch previews each console's own composition on a
// theme card.
func drawConsoleClassicSketch(renderer *sdl.Renderer, style string, x, y, w, h int32, ink, accent sdl.Color) bool {
	if _, ok := consoleHomeSpecs[style]; renderer == nil || !ok || w <= 8 || h <= 8 {
		return false
	}
	soft := WithAlpha(ink, 84)
	panel := func(px, py, pw, ph, radius int32, face sdl.Color, ringed bool) {
		if pw <= 0 || ph <= 0 {
			return
		}
		fillRoundedRect(renderer, px, py, pw, ph, radius, face)
		if ringed {
			strokeRoundedRect(renderer, px-2, py-2, pw+4, ph+4, radius+1, 2, accent)
		}
	}
	switch style {
	case homeCarouselN64:
		// Three wide panels in a row, the middle one ringed.
		pw := w * 27 / 100
		ph := h * 50 / 100
		gap := (w - 3*pw) / 4
		top := y + (h-ph)/2
		for i := int32(0); i < 3; i++ {
			panel(x+gap+int32(i)*(pw+gap), top, pw, ph, 3, soft, i == 1)
			fillRoundedRect(renderer, x+gap+int32(i)*(pw+gap)+pw/5, top+ph/4, ph/3, ph/3, 2, WithAlpha(ink, 45))
		}
	case homeCarouselMegaDrive:
		// Four tall cartridge spines, the second one ringed.
		pw := w * 17 / 100
		ph := h * 66 / 100
		gap := (w - 4*pw) / 5
		top := y + (h-ph)/2
		for i := int32(0); i < 4; i++ {
			cx := x + gap + int32(i)*(pw+gap)
			panel(cx, top, pw, ph, 2, soft, i == 1)
			fillRoundedRect(renderer, cx+2, top+2, pw-4, max32(2, h/28), 1, accent)
			fillRoundedRect(renderer, cx+pw/4, top+ph/3, pw/2, ph/4, 2, WithAlpha(ink, 45))
		}
	case homeCarouselDreamcast:
		// Five small squares in a row with dots under them.
		side := h * 34 / 100
		gap := (w - 5*side) / 6
		top := y + h*30/100
		for i := int32(0); i < 5; i++ {
			panel(x+gap+int32(i)*(side+gap), top, side, side, 3, soft, i == 2)
		}
		for i := int32(0); i < 3; i++ {
			fillRoundedRect(renderer, x+w/2-side/6+int32(i)*side/2, top+side+h/10, max32(2, side/8), max32(2, side/8), 1, WithAlpha(ink, 60))
		}
	case homeCarouselAtari:
		// Four wide panels standing on a shelf.
		pw := w * 20 / 100
		ph := h * 30 / 100
		gap := (w - 4*pw) / 5
		top := y + h/4
		for i := int32(0); i < 4; i++ {
			panel(x+gap+int32(i)*(pw+gap), top, pw, ph, 1, soft, i == 1)
			fillRoundedRect(renderer, x+gap+int32(i)*(pw+gap)+2, top+2, max32(2, pw/12), ph-4, 1, accent)
		}
		fillRoundedRect(renderer, x+w/14, top+ph+h/14, w-w/7, max32(2, h/18), 1, WithAlpha(ink, 70))
	case homeCarouselSNES:
		// A four-by-two grid of bevelled panels.
		cols := int32(4)
		pw := (w - w/8 - (cols-1)*w/40) / cols
		ph := h * 28 / 100
		for r := int32(0); r < 2; r++ {
			for c := int32(0); c < cols; c++ {
				px := x + w/16 + c*(pw+w/40)
				py := y + h/7 + r*(ph+h/16)
				panel(px, py, pw, ph, 2, soft, r == 0 && c == 1)
				fillRoundedRect(renderer, px+2, py+2, pw/3, max32(2, h/40), 1, accent)
			}
		}
	case homeCarouselGameCube:
		// A three-by-two grid of squares with an inner plate.
		cols := int32(3)
		side := min32((w-w/8-(cols-1)*w/24)/cols, h*32/100)
		gap := (w - cols*side) / (cols + 1)
		for r := int32(0); r < 2; r++ {
			for c := int32(0); c < cols; c++ {
				px := x + gap + c*(side+gap)
				py := y + h/8 + r*(side+h/18)
				panel(px, py, side, side, 3, soft, r == 0 && c == 1)
				fillRoundedRect(renderer, px+side/5, py+side/5, side*3/5, side*2/5, 2, WithAlpha(ink, 45))
			}
		}
	case homeCarouselXboxOne:
		// Two columns by three rows of flat wide tiles.
		pw := w * 38 / 100
		ph := h * 17 / 100
		gapX := w / 40
		for r := int32(0); r < 3; r++ {
			for c := int32(0); c < 2; c++ {
				panel(x+w/14+c*(pw+gapX), y+h/7+r*(ph+h/24), pw, ph, 1, soft, r == 0 && c == 0)
			}
		}
	case homeCarouselXbox360:
		// Two large white panels.
		pw := w * 36 / 100
		ph := h * 28 / 100
		for r := int32(0); r < 2; r++ {
			for c := int32(0); c < 2; c++ {
				px := x + w/9 + c*(pw+w/14)
				py := y + h/7 + r*(ph+h/16)
				panel(px, py, pw, ph, 3, soft, r == 0 && c == 0)
				fillRoundedRect(renderer, px+3, py+ph-max32(2, h/32), pw-6, max32(2, h/32), 1, accent)
			}
		}
	case homeCarouselXbox:
		// The featured tile on the left and a small grid on the right.
		big := h * 52 / 100
		panel(x+w/14, y+(h-big)/2, big, big, 3, soft, true)
		side := big / 3
		gx := x + w/14 + big + w/14
		for r := int32(0); r < 2; r++ {
			for c := int32(0); c < 3; c++ {
				panel(gx+c*(side+side/4), y+(h-big)/2+r*(side+side/4), side, side, 2, WithAlpha(ink, 60), false)
			}
		}
	}
	return true
}
