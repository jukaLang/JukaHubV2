package main

// themewiimenu.go — the Wii Style's Home composition.
//
// The console's menu is a row of channel panels standing on a pale, lit page:
// each channel is a white rounded panel carrying its icon on a tinted plate
// and its name under it, the selected one wears the console's blue frame with
// a glow behind it, and the row slides along a fixed track whose hairline
// underneath shows where in the list it is. The heading names the page on the
// track's own margin. No console marks or artwork — the composition, the
// palette's blues and the theme's own tiles are the whole of it.

import (
	"github.com/veandco/go-sdl2/sdl"
)

// homeCarouselWii is the preset's carousel style; normalizeCarouselStyle
// accepts "wii" and the "nintendo" alias.
const homeCarouselWii = "wii"

// The channel track in 1280x720 design units: five slots, the focused
// channel in the middle of them, clamped to the ends of the list so the row
// never runs past it. The gap is wider than the focus ring stands off a card,
// so the ring never reaches its neighbour.
const (
	homeWiiChannelW   = 216.0
	homeWiiChannelH   = 172.0
	homeWiiChannelGap = 28.0
	homeWiiChannelY   = 232.0
	homeWiiTrackSlots = 5
	homeWiiTrackX     = 44.0
	// The line under the row: the focused channel's description, then the
	// track that shows the row's place in the list.
	homeWiiDetailY = 444.0
	homeWiiScrollY = 508.0
)

// wiiRowStart is the first channel on screen: the focused one in the middle
// of the track, pulled back to the ends of a short list.
func wiiRowStart(n, focus int) int {
	if n <= homeWiiTrackSlots {
		return 0
	}
	start := focus - homeWiiTrackSlots/2
	if start < 0 {
		start = 0
	}
	if last := n - homeWiiTrackSlots; start > last {
		start = last
	}
	return start
}

// wiiTileRect is channel i's slot on the canvas; false when it is not on the
// track. A channel that would hang over an edge is left off the track rather
// than clipped, so the row always shows whole panels.
func (h *HomeLayout) wiiTileRect(i int) (sdl.Rect, bool) {
	if h == nil {
		return sdl.Rect{}, false
	}
	n := len(h.dyn.tiles)
	if i < 0 || i >= n {
		return sdl.Rect{}, false
	}
	slot := i - wiiRowStart(n, h.dyn.carIdx)
	if slot < 0 || slot >= homeWiiTrackSlots {
		return sdl.Rect{}, false
	}
	// A short list centres its run instead of hanging off the left edge.
	shown := min(n, homeWiiTrackSlots)
	trackW := float64(shown)*(homeWiiChannelW+homeWiiChannelGap) - homeWiiChannelGap
	x := (float64(HomeBaseWidth) - trackW) / 2
	x += float64(slot) * (homeWiiChannelW + homeWiiChannelGap)
	r := h.carDesignRect(x, homeWiiChannelY, homeWiiChannelW, homeWiiChannelH)
	if r.X < 0 || r.Y < 0 || r.X+r.W > h.Width || r.Y+r.H > h.Height {
		return sdl.Rect{}, false
	}
	return r, true
}

// wiiStepFrom walks the channel row: Left and Right step along it, Up and
// Down leave the body for the header and the footer, and either end of the
// list keeps the focus, the way the console's own row does.
func (h *HomeLayout) wiiStepFrom(cur HomeFocusID, i int, direction FocusDirection) (HomeFocusID, bool) {
	n := len(h.dyn.tiles)
	if n == 0 {
		return cur, true
	}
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
}

// wiiBackdrop is the menu's page: the theme's bloom lighting the top of it,
// a pale second bloom along the bottom, and two soft glows so the track of
// channels stands on a lit surface rather than a flat colour.
func (h *HomeLayout) wiiBackdrop(renderer *sdl.Renderer) {
	if renderer == nil || h.Height <= 0 {
		return
	}
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	bloom, bloom2 := themeBackdropBlooms(nil)
	page := sdl.Rect{X: 0, Y: 0, W: h.Width, H: h.Height}
	homeWash(renderer, page, bloom, 44, 0)
	homeWash(renderer, page, bloom2, 0, 76)
	homeGlowBlob(renderer, ScaleHomeRect(sdl.Rect{X: 320, Y: 100, W: 900, H: 470}, h.Width, h.Height), bloom, 40)
	homeGlowBlob(renderer, ScaleHomeRect(sdl.Rect{X: -80, Y: 330, W: 800, H: 430}, h.Width, h.Height), bloom2, 54)
}

// wiiRender draws the channels, the line under the row and the scroll track.
func (h *HomeLayout) wiiRender(renderer *sdl.Renderer, fonts HomeFonts, data HomeViewData, focused HomeFocusID) {
	if renderer == nil {
		return
	}
	h.wiiBackdrop(renderer)
	for _, t := range h.dyn.tiles {
		item := h.Items[t.ID]
		if item.Rect.W <= 0 || item.Rect.H <= 0 {
			continue
		}
		r := item.Rect
		if data.Pressed == t.ID {
			r.Y += homePressOffset(data.PressDepth, h.Height)
		}
		h.wiiDrawChannel(renderer, fonts, t, item, r, t.ID == focused)
	}
	h.wiiDrawDetail(renderer, fonts, focused)
	h.wiiDrawScroll(renderer)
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

// wiiDrawChannel paints one channel panel: its face and hairline, the icon on
// a tinted plate and the channel's name under it, then the focus treatment —
// the glow behind the selected panel and the blue frame standing off it.
func (h *HomeLayout) wiiDrawChannel(renderer *sdl.Renderer, fonts HomeFonts, t homeDynTile, item HomeItem, r sdl.Rect, selected bool) {
	base := item.Rect
	if selected {
		drawHomeFocusGlow(renderer, r)
	}
	face := WithAlpha(ColorSurfaceRaised, 236)
	if selected {
		face = ColorSurfaceRaised
	}
	fillRoundedRectAt(renderer, base, r, homeTileRadius, face)
	strokeRoundedRectAt(renderer, base, r, homeTileRadius, 1, ColorBorderDefault)
	if selected {
		drawHomeFocusRing(renderer, base, r, homeTileRadius)
	}

	// The icon on its plate, centred in the panel's upper half.
	icon := item.Icon
	if icon == "" {
		icon = "apps"
	}
	plate := WithAlpha(ColorIconSurface, 235)
	if t.Dim {
		plate = WithAlpha(ColorSurfaceAlt, 215)
	}
	side := min32(scaleX(78, h.Width), scaleY(78, h.Height))
	plateRect := sdl.Rect{
		X: r.X + (r.W-side)/2,
		Y: r.Y + scaleY(24, h.Height),
		W: side,
		H: side,
	}
	fillRoundedRect(renderer, plateRect.X, plateRect.Y, plateRect.W, plateRect.H, max32(4, side*homeTileRadius/64), plate)
	ink := mobileIconInk(plate)
	if t.Dim {
		ink = ColorTextTertiary()
	}
	drawHomeGlyphTinted(renderer, icon, plateRect, ink)

	// The channel's name under the icon.
	nameInk := ColorTextPrimary()
	if t.Dim {
		nameInk = ColorTextTertiary()
	}
	f := fonts.Card
	if f == nil {
		f = fonts.Tile
	}
	if f != nil && item.Title != "" {
		label := ellipsize(f, item.Title, r.W-scaleX(24, h.Width))
		w, _ := measureText(f, label)
		y := r.Y + scaleY(126, h.Height)
		drawText(renderer, f, label, r.X+(r.W-w)/2, y, nameInk, textAlignLeft)
	}
}

// wiiDrawDetail is the line the console shows for the channel on the pointer:
// its description, centred under the row.
func (h *HomeLayout) wiiDrawDetail(renderer *sdl.Renderer, fonts HomeFonts, focused HomeFocusID) {
	if renderer == nil || fonts.Helper == nil || focused == "" {
		return
	}
	item, ok := h.Items[focused]
	if !ok || item.Subtitle == "" {
		return
	}
	maxW := h.Width - scaleX(160, h.Width)
	label := ellipsize(fonts.Helper, item.Subtitle, maxW)
	w, _ := measureText(fonts.Helper, label)
	drawText(renderer, fonts.Helper, label, (h.Width-w)/2, scaleY(homeWiiDetailY, h.Height), ColorTextSecondary(), textAlignLeft)
}

// wiiDrawScroll is the row's place in the channel list: a hairline track with
// a thumb as wide as the visible run, so a long list reads as scrollable and
// a short one says nothing at all.
func (h *HomeLayout) wiiDrawScroll(renderer *sdl.Renderer) {
	n := len(h.dyn.tiles)
	if renderer == nil || n <= homeWiiTrackSlots {
		return
	}
	x := scaleX(int32(homeWiiTrackX), h.Width)
	w := h.Width - 2*x
	y := scaleY(int32(homeWiiScrollY), h.Height)
	th := max32(3, scaleY(4, h.Height))
	if w <= th || th <= 0 {
		return
	}
	fillRoundedRect(renderer, x, y, w, th, th/2, WithAlpha(ColorTextPrimary(), 46))
	thumb := int32(float64(w) * float64(homeWiiTrackSlots) / float64(n))
	if min := scaleX(48, h.Width); thumb < min {
		thumb = min
	}
	if thumb > w {
		thumb = w
	}
	start := wiiRowStart(n, h.dyn.carIdx)
	tx := x + int32(float64(w-thumb)*float64(start)/float64(n-homeWiiTrackSlots))
	fillRoundedRect(renderer, tx, y, thumb, th, th/2, homeFocusRingColor())
}

// wiiDrawHeading heads the page with its name, on the track's own left
// margin so it lines up with the first channel and the scroll hairline. The
// system bar above it keeps the time and the corner buttons, so the page does
// not repeat them.
func (h *HomeLayout) wiiDrawHeading(renderer *sdl.Renderer, fonts HomeFonts) {
	if renderer == nil || fonts.Greeting == nil {
		return
	}
	drawText(renderer, fonts.Greeting, "Channels", scaleX(int32(homeWiiTrackX), h.Width), scaleY(homeGreetingY, h.Height), ColorTextPrimary(), textAlignLeft)
}

// drawWiiHomeSketch previews the channel row on a theme card: a lit page, the
// heading at the top left, panels along a track with the focused one ringed,
// and the scroll hairline under them.
func drawWiiHomeSketch(renderer *sdl.Renderer, x, y, w, h int32, ink, accent sdl.Color) bool {
	if renderer == nil || w <= 8 || h <= 8 {
		return false
	}
	soft := WithAlpha(ink, 64)
	fillRoundedRect(renderer, x, y, w, h, 3, WithAlpha(ink, 24))
	// The heading, on the track's own margin.
	fillRoundedRect(renderer, x+w/16, y+h/9, max32(6, w/5), max32(3, h/14), 2, WithAlpha(ink, 110))
	// The channel track.
	tiles := int32(4)
	tw := max32(4, (w-w/8-(tiles-1)*w/40)/tiles)
	th := max32(6, h*52/100)
	ty := y + h*26/100
	cx := x + w/16
	for i := int32(0); i < tiles; i++ {
		face := soft
		if i == 1 {
			face = WithAlpha(ink, 120)
		}
		fillRoundedRect(renderer, cx, ty, tw, th, 3, face)
		if i == 1 {
			strokeRoundedRect(renderer, cx-2, ty-2, tw+4, th+4, 4, 2, accent)
		}
		// The channel's icon plate.
		side := max32(3, tw/3)
		fillRoundedRect(renderer, cx+(tw-side)/2, ty+max32(2, th/7), side, side, 2, WithAlpha(ink, 44))
		cx += tw + w/40
	}
	// The scroll hairline and its thumb.
	sy := y + h*84/100
	fillRoundedRect(renderer, x+w/8, sy, w*3/4, 2, 1, soft)
	fillRoundedRect(renderer, x+w/8, sy, w/6, 2, 1, accent)
	return true
}
