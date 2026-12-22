package main

// themeplatformhome.go — the phone and PS4 home compositions.
//
// The iOS and Android styles lay the Carousel's tile list out as a phone home
// screen: an app grid with a paged set of icons, a dock along the bottom and a
// home indicator. iOS draws squircles, page dots and a frosted dock; Android
// draws Material circles, an at-a-glance card and a gesture pill. The first
// few tiles of the list are the dock (four on iOS, five on Android) and the
// rest are paged through the grid, so every tile stays reachable from the
// D-pad and every tile keeps the activation it has on the dashboard.
//
// The PS4 style keeps the shelf's row — the focused tile large at the left,
// the rest small beside it — but draws its own deep-blue light and the
// console's information strip under the row, so it no longer reads as the
// generic shelf. Its geometry is still homeShelfGeom, shared with "shelf".

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	homeCarouselPS4     = "ps4"
	homeCarouselIOS     = "ios"
	homeCarouselAndroid = "android"
)

// homeMobile holds the page the grid last showed while a dock tile had the
// focus, so stepping down to the dock and back up returns to the same page.
var homeMobile struct {
	page int
}

// homeMobileSpec is one phone launcher's design sheet (1280x720 units): the
// grid's columns and cell, the dock, where the page dots sit.
type homeMobileSpec struct {
	style      string
	cols       int
	cellW      float64
	icon       float64
	rowPitch   float64
	gridTop    float64
	dockCount  int
	dockIcon   float64
	dockPitch  float64
	dockTop    float64
	pageDotsY  float64
	labelSpace float64
}

const homeMobileRows = 3

func homeMobileSpecFor(style string) homeMobileSpec {
	if style == homeCarouselAndroid {
		return homeMobileSpec{
			style: homeCarouselAndroid, cols: 5, cellW: 224, icon: 80,
			rowPitch: 116, gridTop: 176, dockCount: 5, dockIcon: 54,
			dockPitch: 210, dockTop: 570, pageDotsY: 518, labelSpace: 18,
		}
	}
	return homeMobileSpec{
		style: homeCarouselIOS, cols: 4, cellW: 270, icon: 96,
		rowPitch: 120, gridTop: 176, dockCount: 4, dockIcon: 56,
		dockPitch: 238, dockTop: 570, pageDotsY: 544, labelSpace: 18,
	}
}

func homeMobileStyle(style string) bool {
	return style == homeCarouselIOS || style == homeCarouselAndroid
}

func homePlatformStyle(style string) bool {
	return homeMobileStyle(style) || style == homeCarouselPS4
}

// mobilePerPage is the grid's capacity on one page (the dock is separate).
func (s homeMobileSpec) perPage() int { return s.cols * homeMobileRows }

// mobileDockN is how many tiles the dock takes: its fixed capacity, or the
// whole list when it is shorter.
func (s homeMobileSpec) dockN(n int) int {
	return min(s.dockCount, max(0, n))
}

// mobilePages is the number of grid pages, at least one so the dots can show.
func (s homeMobileSpec) pages(n int) int {
	d := s.dockN(n)
	if n <= d {
		return 1
	}
	return (n - d + s.perPage() - 1) / s.perPage()
}

// mobilePix scales a design-unit length to the canvas as a square, as the
// PSP's icons do: a phone icon is round (or a squircle), not an ellipse.
func (h *HomeLayout) mobilePix(v float64) int32 {
	sx := float64(h.Width) / float64(HomeBaseWidth)
	sy := float64(h.Height) / float64(HomeBaseHeight)
	return int32(math.Round(v * math.Min(sx, sy)))
}

// mobilePageFor returns tile i's grid page; dock tiles report page 0, which
// is only used by callers that do not know they are dock tiles.
func (s homeMobileSpec) pageFor(i, n int) int {
	d := s.dockN(n)
	if i < d {
		return 0
	}
	return (i - d) / s.perPage()
}

// mobileCurrentPage is the page drawn now: the focused grid tile's, or the
// page kept while the dock has the focus.
func (h *HomeLayout) mobileCurrentPage(spec homeMobileSpec) int {
	n := len(h.dyn.tiles)
	pages := spec.pages(n)
	if pages <= 1 {
		return 0
	}
	if h.dyn.carIdx >= spec.dockN(n) {
		homeMobile.page = spec.pageFor(h.dyn.carIdx, n)
	}
	if homeMobile.page < 0 {
		homeMobile.page = 0
	}
	if homeMobile.page >= pages {
		homeMobile.page = pages - 1
	}
	return homeMobile.page
}

// mobileDockRect is dock slot i's rect on the canvas: the icon square, since
// the dock has no labels.
func (h *HomeLayout) mobileDockRect(i, d int, spec homeMobileSpec) sdl.Rect {
	total := float64(d-1)*spec.dockPitch + spec.dockIcon
	x := (float64(HomeBaseWidth) - total) / 2
	y := spec.dockTop
	pix := h.mobilePix(spec.dockIcon)
	cx := h.carDesignRect(x+float64(i)*spec.dockPitch+spec.dockIcon/2, y+spec.dockIcon/2, 0, 0)
	return sdl.Rect{X: cx.X - pix/2, Y: cx.Y - pix/2, W: pix, H: pix}
}

// mobileGridRect is grid slot local's cell on the canvas. The cell includes
// the label; the icon square is centred in its top.
func (h *HomeLayout) mobileGridRect(local int, spec homeMobileSpec) sdl.Rect {
	left := (float64(HomeBaseWidth) - float64(spec.cols)*spec.cellW) / 2
	row, col := local/spec.cols, local%spec.cols
	x := left + float64(col)*spec.cellW
	y := spec.gridTop + float64(row)*spec.rowPitch
	return h.carDesignRect(x, y, spec.cellW, spec.icon+spec.labelSpace)
}

// mobileTileRect is tile i's hit and drawn rect in the phone styles: a dock
// slot always, a grid cell only on the page the focus is on.
func (h *HomeLayout) mobileTileRect(i int) (sdl.Rect, bool) {
	n := len(h.dyn.tiles)
	if i < 0 || i >= n {
		return sdl.Rect{}, false
	}
	spec := homeMobileSpecFor(homeConsoleLook.carousel)
	d := spec.dockN(n)
	if i < d {
		return h.mobileDockRect(i, d, spec), true
	}
	start := d + h.mobileCurrentPage(spec)*spec.perPage()
	local := i - start
	if local < 0 || local >= spec.perPage() {
		return sdl.Rect{}, false
	}
	return h.mobileGridRect(local, spec), true
}

// mobileDockColumn maps a dock slot onto the nearest grid column.
func mobileDockColumn(i, d, cols int) int {
	if d <= 1 || cols <= 1 {
		return 0
	}
	return int(math.Round(float64(i) * float64(cols-1) / float64(d-1)))
}

// mobileLastRowTile is the tile on page p's last occupied row nearest column
// col; the tile above a dock slot. "" when the page has no grid tiles.
func (h *HomeLayout) mobileLastRowTile(p, col int, spec homeMobileSpec) HomeFocusID {
	n := len(h.dyn.tiles)
	d := spec.dockN(n)
	start := d + p*spec.perPage()
	if start >= n {
		return ""
	}
	end := min(start+spec.perPage(), n)
	lastRow := start + ((end-1-start)/spec.cols)*spec.cols
	width := end - lastRow
	if width <= 0 {
		return ""
	}
	col = min(max(col, 0), width-1)
	return h.dyn.tiles[lastRow+col].ID
}

// mobileDockBelow is the dock slot under grid column col on the current page,
// or the last slot when the dock is shorter than the row.
func (h *HomeLayout) mobileDockBelow(col int, spec homeMobileSpec) HomeFocusID {
	n := len(h.dyn.tiles)
	d := spec.dockN(n)
	if d == 0 {
		return ""
	}
	slot := 0
	if d > 1 {
		slot = int(math.Round(float64(col) * float64(d-1) / float64(max(1, spec.cols-1))))
	}
	slot = min(max(slot, 0), d-1)
	return h.dyn.tiles[slot].ID
}

// mobileStepFrom walks the phone home screens. Left and Right move within a
// row, and at a page's edge they page like a swipe; Up and Down walk columns,
// Down reaching the dock and Up the header band. ok=false leaves the body.
func (h *HomeLayout) mobileStepFrom(cur HomeFocusID, i int, direction FocusDirection) (HomeFocusID, bool) {
	n := len(h.dyn.tiles)
	if n == 0 {
		return cur, true
	}
	spec := homeMobileSpecFor(homeConsoleLook.carousel)
	d := spec.dockN(n)
	per := spec.perPage()

	if i < d {
		switch direction {
		case FocusLeft:
			if d > 1 {
				return h.dyn.tiles[(i-1+d)%d].ID, true
			}
			return cur, true
		case FocusRight:
			if d > 1 {
				return h.dyn.tiles[(i+1)%d].ID, true
			}
			return cur, true
		case FocusUp:
			page := h.mobileCurrentPage(spec)
			if tile := h.mobileLastRowTile(page, mobileDockColumn(i, d, spec.cols), spec); tile != "" {
				return tile, true
			}
			return "", false
		case FocusDown:
			return "", false
		}
		return cur, true
	}

	page := spec.pageFor(i, n)
	start := d + page*per
	local := i - start
	row, col := local/spec.cols, local%spec.cols
	end := min(start+per, n)

	switch direction {
	case FocusLeft:
		if i > start {
			return h.dyn.tiles[i-1].ID, true
		}
		if start > d {
			// The first tile of a page pages back to the previous page's last.
			return h.dyn.tiles[start-1].ID, true
		}
		return cur, true
	case FocusRight:
		if i+1 < end {
			return h.dyn.tiles[i+1].ID, true
		}
		if end < n {
			return h.dyn.tiles[end].ID, true
		}
		return cur, true
	case FocusUp:
		if row > 0 {
			return h.dyn.tiles[i-spec.cols].ID, true
		}
		return "", false
	case FocusDown:
		if i+spec.cols < end {
			return h.dyn.tiles[i+spec.cols].ID, true
		}
		if tile := h.mobileDockBelow(col, spec); tile != "" {
			return tile, true
		}
		return "", false
	}
	return cur, true
}

// ── Drawing ───────────────────────────────────────────────────────────────

// homeMobileIconRadius turns the preset's tile radius into the icon's own
// corner: iOS reads it as a percentage of the icon (a squircle), Android as a
// fraction of the circle's radius (0..32 maps to a rounded square..circle).
func homeMobileIconRadius(style string, icon int32) int32 {
	r := homeTileRadius
	if r <= 0 {
		r = 20
	}
	if style == homeCarouselAndroid {
		return max32(2, min32(icon/2, icon*r/64))
	}
	return max32(2, icon*min32(r, 40)/100)
}

// mobileIconInk is the glyph colour on an app icon: the contrasting ink for
// the icon's own colour.
func mobileIconInk(bg sdl.Color) sdl.Color {
	return contrastText(bg)
}

// mobileIconFill is the colour behind an app icon, cycling the palette's
// status colours so the grid reads as a home screen rather than a list of
// identical cards. A missing app keeps the raised surface.
func mobileIconFill(i int, dim bool) sdl.Color {
	if dim {
		return WithAlpha(ColorSurfaceRaised, 210)
	}
	colours := [...]sdl.Color{ColorInfo, ColorSuccess, ColorWarning, ColorDanger, ColorAccent}
	return colours[i%len(colours)]
}

func (h *HomeLayout) mobilePaintTile(renderer *sdl.Renderer, fonts HomeFonts, data HomeViewData, i int, t homeDynTile, item HomeItem, spec homeMobileSpec, selected bool, lift float64) {
	if renderer == nil || item.Rect.W <= 0 {
		return
	}
	n := len(h.dyn.tiles)
	dock := i < spec.dockN(n)
	cell := item.Rect
	pix := h.mobilePix(spec.icon)
	if dock {
		pix = cell.W
	}
	icon := sdl.Rect{X: cell.X + (cell.W-pix)/2, Y: cell.Y, W: pix, H: pix}
	pressed := data.Pressed == t.ID
	depth := 0.0
	if pressed {
		depth = data.PressDepth
	}
	draw := scaleHomeCard(icon, 0)
	if selected && h.Motion {
		draw = scaleHomeCard(icon, lift)
	}
	draw.Y += homePressOffset(depth, h.Height)
	if selected {
		drawHomeFocusGlow(renderer, draw)
	}
	radius := homeMobileIconRadius(spec.style, icon.W)
	bg := mobileIconFill(i, t.Dim)
	fillRoundedRectAt(renderer, icon, draw, radius, bg)
	if spec.style == homeCarouselIOS {
		// The faint top glass line iOS icons carry.
		line := sdl.Rect{X: draw.X + radius/2, Y: draw.Y + max32(1, draw.H/40), W: draw.W - radius, H: max32(1, draw.H/80)}
		fillRoundedRect(renderer, line.X, line.Y, line.W, line.H, line.H/2, WithAlpha(sdl.Color{R: 255, G: 255, B: 255, A: 255}, 48))
	}
	glyph := item.Icon
	if glyph == "" {
		glyph = "apps"
	}
	g := draw.W * 52 / 100
	drawHomeGlyphTinted(renderer, glyph, sdl.Rect{X: draw.X + (draw.W-g)/2, Y: draw.Y + (draw.H-g)/2, W: g, H: g}, mobileIconInk(bg))
	if selected {
		drawHomeFocusRing(renderer, icon, draw, radius)
	}
	if !dock && fonts.Meta != nil {
		maxW := cell.W - scaleX(8, h.Width)
		label := ellipsize(fonts.Meta, item.Title, maxW)
		y := cell.Y + icon.H + scaleY(3, h.Height)
		ink := ColorTextPrimary()
		if t.Dim {
			ink = ColorTextTertiary()
		}
		drawText(renderer, fonts.Meta, label, cell.X+cell.W/2, y, ink, textAlignCenter)
	}
	if homeEdit.open && t.Kind != homeTileAdd {
		h.drawEditBadges(renderer, fonts, t, cell, false)
	}
}

func (h *HomeLayout) mobileDrawDock(renderer *sdl.Renderer, spec homeMobileSpec, n int) {
	d := spec.dockN(n)
	if d == 0 {
		return
	}
	// The shelf hugs its icons rather than the whole canvas, the way a phone
	// dock does; the icons themselves stay where mobileDockRect puts them.
	const pad = 44.0
	icons := float64(d-1)*spec.dockPitch + spec.dockIcon
	width := icons + pad*2
	bar := h.carDesignRect(
		(float64(HomeBaseWidth)-width)/2, spec.dockTop-12,
		width, spec.dockIcon+24,
	)
	alpha := uint8(96)
	if spec.style == homeCarouselAndroid {
		alpha = 120
	}
	// Frosted glass, not a grey bar: the surface is lighter where the page's
	// light lands on it at the top and settles to the plain fill at the bottom.
	top := alpha + 62
	if top > 255 {
		top = 255
	}
	fillRoundedGradient(renderer, bar, bar.H/3, WithAlpha(ColorSurfaceRaised, top), WithAlpha(ColorSurfaceRaised, alpha), false)
	strokeRoundedRect(renderer, bar.X, bar.Y, bar.W, bar.H, bar.H/3, 1, WithAlpha(ColorTextPrimary(), 24))
}

func (h *HomeLayout) mobileDrawPageDots(renderer *sdl.Renderer, fonts HomeFonts, spec homeMobileSpec, n int) {
	pages := spec.pages(n)
	if pages < 2 {
		return
	}
	page := h.mobileCurrentPage(spec)
	y := scaleY(int32(spec.pageDotsY), h.Height)
	if pages > 10 {
		if fonts.Small == nil {
			return
		}
		text := strconv.Itoa(page+1) + " / " + strconv.Itoa(pages)
		drawText(renderer, fonts.Small, text, h.Width/2, y, ColorTextSecondary(), textAlignCenter)
		return
	}
	const gap = 14.0
	total := float64(pages-1) * gap
	x := (float64(HomeBaseWidth) - total) / 2
	for p := 0; p < pages; p++ {
		cx := h.carDesignRect(x+float64(p)*gap, spec.pageDotsY, 0, 0).X
		if p == page {
			fillRoundedRect(renderer, cx-scaleX(6, h.Width), y-scaleY(2, h.Height), scaleX(12, h.Width), scaleY(4, h.Height), scaleY(2, h.Height), ColorTextPrimary())
			continue
		}
		r := max32(2, scaleX(2, h.Width))
		fillCircle(renderer, cx, y, r, WithAlpha(ColorTextPrimary(), 70))
	}
}

func (h *HomeLayout) mobileDrawHomeIndicator(renderer *sdl.Renderer, spec homeMobileSpec) {
	w := scaleX(220, h.Width)
	hh := max32(3, scaleY(5, h.Height))
	x := (h.Width - w) / 2
	// In the strip between the dock and the footer, not over either.
	y := scaleY(642, h.Height)
	fillRoundedRect(renderer, x, y, w, hh, hh/2, WithAlpha(ColorTextPrimary(), 130))
}

// mobileBackdrop is the surface the phone styles stand on: a wash of the
// theme's own colour down the page and two soft blooms, so the grid reads over
// a lit wallpaper instead of the flat canvas. Android pulls the accent into
// the page the way Material You pulls a wallpaper's colour into its surfaces;
// iOS lights it from the top with the theme's bloom pair, the way its own
// wallpaper glows behind the glass. Both reach zero before the dock, so the
// dock and the footer keep the palette's own contrast.
func (h *HomeLayout) mobileBackdrop(renderer *sdl.Renderer, spec homeMobileSpec) {
	if renderer == nil || h.Height <= 0 {
		return
	}
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	page := sdl.Rect{X: 0, Y: 0, W: h.Width, H: h.Height}
	bloom, bloom2 := themeBackdropBlooms(nil)
	switch spec.style {
	case homeCarouselAndroid:
		homeWash(renderer, page, ColorAccent, 74, 4)
		homeGlowBlob(renderer, ScaleHomeRect(sdl.Rect{X: 40, Y: 20, W: 840, H: 470}, h.Width, h.Height), ColorInfo, 40)
		homeGlowBlob(renderer, ScaleHomeRect(sdl.Rect{X: 540, Y: 300, W: 780, H: 450}, h.Width, h.Height), bloom2, 46)
	default:
		homeWash(renderer, page, bloom, 68, 4)
		homeGlowBlob(renderer, ScaleHomeRect(sdl.Rect{X: 220, Y: -60, W: 940, H: 480}, h.Width, h.Height), bloom2, 54)
		homeGlowBlob(renderer, ScaleHomeRect(sdl.Rect{X: -100, Y: 330, W: 760, H: 440}, h.Width, h.Height), ColorAccent, 38)
	}
}

// mobileRender draws the phone home screens: the wallpaper's light, the dock
// shelf, the app grid with its labels, the page dots and the home indicator.
func (h *HomeLayout) mobileRender(renderer *sdl.Renderer, fonts HomeFonts, data HomeViewData, focused HomeFocusID, lift float64) {
	n := len(h.dyn.tiles)
	if renderer == nil || n == 0 {
		return
	}
	spec := homeMobileSpecFor(homeConsoleLook.carousel)
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	h.mobileBackdrop(renderer, spec)
	h.mobileDrawDock(renderer, spec, n)
	for i, t := range h.dyn.tiles {
		item := h.Items[t.ID]
		if item.Rect.W <= 0 {
			continue
		}
		h.mobilePaintTile(renderer, fonts, data, i, t, item, spec, t.ID == focused, lift)
	}
	h.mobileDrawPageDots(renderer, fonts, spec, n)
	h.mobileDrawHomeIndicator(renderer, spec)
}

// platformDrawHeading replaces the JukaHub greeting on the platform styles:
// iOS leaves the status bar and the search pill to speak for themselves,
// Android gets an at-a-glance card, and the PS4 a quiet HOME label.
func (h *HomeLayout) platformDrawHeading(renderer *sdl.Renderer, fonts HomeFonts, data HomeViewData) bool {
	if h == nil || renderer == nil || !h.dynCarousel() {
		return false
	}
	switch homeConsoleLook.carousel {
	case homeCarouselIOS:
		return true
	case homeCarouselAndroid:
		// The at-a-glance widget: a Material card with the greeting on the
		// left and the day's date and time closing it on the right, the way
		// the launcher heads its home screen.
		card := ScaleHomeRect(sdl.Rect{X: 32, Y: 56, W: 760, H: 60}, h.Width, h.Height)
		if card.W <= 0 || card.H <= 0 {
			return true
		}
		radius := min32(card.H/2, scaleX(20, h.Width))
		fillRoundedGradient(renderer, card, radius, WithAlpha(ColorSurfaceRaised, 178), WithAlpha(ColorSurfaceRaised, 118), false)
		strokeRoundedRect(renderer, card.X, card.Y, card.W, card.H, radius, 1, WithAlpha(ColorTextPrimary(), 24))
		iconSide := card.H * 46 / 100
		icon := sdl.Rect{X: card.X + card.H/3, Y: card.Y + (card.H-iconSide)/2, W: iconSide, H: iconSide}
		drawHomeGlyphTinted(renderer, "sun", icon, ColorWarning)
		text := strings.TrimSpace(data.Greeting)
		if text == "" {
			text = "At a glance"
		}
		edge := card.X + card.W - scaleX(18, h.Width)
		clockW := int32(0)
		if fonts.Small != nil {
			clock := time.Now().Format("Mon 2 Jan  15:04")
			drawText(renderer, fonts.Small, clock, edge, card.Y+(card.H-int32(fonts.Small.Height()))/2, ColorTextSecondary(), textAlignRight)
			clockW, _ = measureText(fonts.Small, clock)
			clockW += scaleX(28, h.Width)
		}
		if fonts.Card != nil {
			x := icon.X + icon.W + scaleX(12, h.Width)
			maxW := edge - x - clockW
			if maxW > 0 {
				drawText(renderer, fonts.Card, ellipsize(fonts.Card, text, maxW), x, card.Y+(card.H-int32(fonts.Card.Height()))/2, ColorTextPrimary(), textAlignLeft)
			}
		}
		return true
	case homeCarouselPS4:
		if fonts.Small != nil {
			drawText(renderer, fonts.Small, "HOME", scaleX(88, h.Width), scaleY(homeGreetingY, h.Height), ColorTextSecondary(), textAlignLeft)
		}
		return true
	}
	return false
}

// ── PS4 ───────────────────────────────────────────────────────────────────

// ps4Backdrop is the PS4 shelf's own light: a blue bloom behind the row and
// the console's hairline above the information strip.
func (h *HomeLayout) ps4Backdrop(renderer *sdl.Renderer) {
	if renderer == nil {
		return
	}
	homeGlowBlob(renderer, ScaleHomeRect(sdl.Rect{X: 30, Y: 140, W: 940, H: 400}, h.Width, h.Height), ColorInfo, 54)
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	setDrawColor(renderer, WithAlpha(ColorTextPrimary(), 32))
	y := scaleY(548, h.Height)
	_ = renderer.DrawLine(scaleX(88, h.Width), y, h.Width-scaleX(88, h.Width), y)
}

// ps4DrawInfo is the information strip under the shelf: the focused tile's
// name and line, with its place in the row, on a flat dark panel and a blue
// edge — the console's "what is selected" bar.
func (h *HomeLayout) ps4DrawInfo(renderer *sdl.Renderer, fonts HomeFonts) {
	n := len(h.dyn.tiles)
	i := h.dyn.carIdx
	if renderer == nil || i < 0 || i >= n {
		return
	}
	item := h.Items[h.dyn.tiles[i].ID]
	panel := ScaleHomeRect(sdl.Rect{X: 88, Y: 566, W: 1104, H: 68}, h.Width, h.Height)
	if panel.W <= 0 || panel.H <= 0 {
		return
	}
	fillRoundedRect(renderer, panel.X, panel.Y, panel.W, panel.H, scaleX(6, h.Width), WithAlpha(ColorSurfaceRaised, 150))
	edge := max32(3, scaleX(4, h.Width))
	fillRoundedRect(renderer, panel.X, panel.Y+scaleY(10, h.Height), edge, panel.H-scaleY(20, h.Height), edge/2, homeFocusRingColor())
	if fonts.Greeting != nil {
		maxW := panel.W - scaleX(260, h.Width)
		drawText(renderer, fonts.Greeting, ellipsize(fonts.Greeting, item.Title, maxW),
			panel.X+scaleX(26, h.Width), panel.Y+scaleY(8, h.Height), ColorTextPrimary(), textAlignLeft)
	}
	if fonts.Helper != nil && item.Subtitle != "" {
		maxW := panel.W - scaleX(260, h.Width)
		drawText(renderer, fonts.Helper, ellipsize(fonts.Helper, item.Subtitle, maxW),
			panel.X+scaleX(26, h.Width), panel.Y+scaleY(39, h.Height), ColorTextSecondary(), textAlignLeft)
	}
	if fonts.Small != nil {
		counter := strconv.Itoa(i+1) + " / " + strconv.Itoa(n)
		drawText(renderer, fonts.Small, counter, panel.X+panel.W-scaleX(86, h.Width), panel.Y+(panel.H-int32(fonts.Small.Height()))/2, ColorTextTertiary(), textAlignLeft)
	}
}

// ── Sketches ──────────────────────────────────────────────────────────────

// drawPlatformHomeSketch previews the phone grids and the PS4 shelf on a
// theme card instead of the generic Carousel.
func drawPlatformHomeSketch(renderer *sdl.Renderer, style string, x, y, w, h int32, ink, accent sdl.Color) bool {
	if renderer == nil || w <= 8 || h <= 8 || !homePlatformStyle(style) {
		return false
	}
	soft := WithAlpha(ink, 80)
	switch style {
	case homeCarouselIOS, homeCarouselAndroid:
		cols := int32(4)
		if style == homeCarouselAndroid {
			cols = 5
		}
		rows := int32(3)
		cell := min32(w/6, h/5)
		gap := max(2, cell/5)
		left := x + (w-cols*cell-(cols-1)*gap)/2
		top := y + h/8
		for r := int32(0); r < rows; r++ {
			for c := int32(0); c < cols; c++ {
				ix := left + c*(cell+gap)
				iy := top + r*(cell+gap)
				radius := max32(2, cell/4)
				if style == homeCarouselAndroid {
					radius = cell / 2
				}
				fillRoundedRect(renderer, ix, iy, cell, cell, radius, soft)
				if r == 0 && c == 1 {
					strokeRoundedRect(renderer, ix-2, iy-2, cell+4, cell+4, radius+2, 2, accent)
				}
			}
		}
		dockY := y + h*76/100
		dockW := w * 64 / 100
		dockX := x + (w-dockW)/2
		fillRoundedRect(renderer, dockX, dockY, dockW, h/9, h/18, WithAlpha(ink, 45))
		for i := int32(0); i < cols; i++ {
			d := h / 10
			dx := dockX + gap + i*(dockW-gap)/cols
			fillRoundedRect(renderer, dx, dockY+(h/9-d)/2, d, d, d/3, soft)
		}
		if style == homeCarouselAndroid {
			pill := h / 32
			fillRoundedRect(renderer, x+w/2-w/12, y+h*92/100, w/6, max32(2, pill), pill/2, WithAlpha(ink, 130))
		}
	case homeCarouselPS4:
		big := h * 48 / 100
		small := big * 6 / 10
		gap := max(2, w/40)
		x0, y0 := x+w/10, y+h/8
		fillRoundedRect(renderer, x0, y0, big, big, 3, soft)
		strokeRoundedRect(renderer, x0-2, y0-2, big+4, big+4, 4, 2, accent)
		for sx := x0 + big + gap; sx+small <= x+w*9/10; sx += small + gap {
			fillRoundedRect(renderer, sx, y0, small, small, 3, soft)
		}
		barY := y + h*80/100
		fillRoundedRect(renderer, x+w/10, barY, w*8/10, h/9, 2, WithAlpha(ink, 55))
		fillRoundedRect(renderer, x+w/10, barY+2, max32(2, w/90), h/9-4, 1, accent)
		fillRoundedRect(renderer, x+w/8, barY+h/30, w/3, max32(2, h/32), 1, ink)
	}
	return true
}
