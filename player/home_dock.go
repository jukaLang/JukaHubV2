package main

// home_dock.go — the Content dock Home arrangement (ROADMAP_LOG.md, H10).
//
// Ten equal-weight tiles put system plumbing beside the things the handheld
// is picked up for. This arrangement answers that: Continue, Media and Games
// lead at the top, the content row (Favorites, Browser, Chat, Files) sits
// under them, and Packages, Apps, Tools and Settings move into a quieter
// system dock of compact pills along the bottom. It is a choice in
// Settings → Home layout and Edit Home's strip, not the default: Tabs and
// the other layouts keep their own compositions.

import "github.com/veandco/go-sdl2/sdl"

// homeArrangementDock is the Content dock arrangement's stored value.
const homeArrangementDock = "dock"

// homeDockItems are the system destinations that live in the quiet dock.
var homeDockItems = [...]HomeFocusID{
	HomeFocusPackages, HomeFocusApps, HomeFocusTools, HomeFocusSettings,
}

// homeDockItem reports whether id belongs in the quiet system dock.
func homeDockItem(id HomeFocusID) bool {
	for _, d := range homeDockItems {
		if d == id {
			return true
		}
	}
	return false
}

// dockArrangement reports whether the layout is showing the Content dock.
func (h *HomeLayout) dockArrangement() bool {
	return h != nil && normalizeHomeArrangement(h.Arrangement) == homeArrangementDock
}

// homeDockRects lays the Content dock composition out in the 1280x720 design
// space: Continue stands two rows tall on the left with Media and Games
// stacked beside it, a four-card content row runs underneath, and the system
// dock is a row of compact pills below that, clear of the footer band.
func homeDockRects(width, height int32) map[HomeFocusID]sdl.Rect {
	if width <= 0 || height <= 0 {
		return nil
	}
	const (
		margin = int32(32)
		gap    = int32(16)
		leadW  = int32(480)
		heroH  = int32(288)
	)
	bodyW := width - 2*margin
	sideX := margin + leadW + gap
	sideW := width - margin - sideX
	if bodyW <= 0 || sideW <= 0 {
		return nil
	}
	sideH := (heroH - gap) / 2
	contentY := 160 + heroH + gap
	contentH := int32(128)
	dockY := contentY + contentH + gap
	dockH := int32(48)
	// Keep the dock clear of the footer band when the canvas is shorter than
	// the design height: the footer is 48 design pixels at the bottom.
	if limit := height - HomeFooterH - gap; dockY+dockH > limit {
		dockY = limit - dockH
	}
	rects := map[HomeFocusID]sdl.Rect{
		HomeFocusContinue: {X: margin, Y: 160, W: leadW, H: heroH},
		HomeFocusMedia:    {X: sideX, Y: 160, W: sideW, H: sideH},
		HomeFocusEmulator: {X: sideX, Y: 160 + sideH + gap, W: sideW, H: sideH},
	}
	// Content row: the four content destinations, equal cards across the body.
	content := []HomeFocusID{HomeFocusFavorites, HomeFocusBrowser, HomeFocusChat, HomeFocusFiles}
	contentGap := int32(12)
	contentW := (bodyW - int32(len(content)-1)*contentGap) / int32(len(content))
	for i, id := range content {
		rects[id] = sdl.Rect{X: margin + int32(i)*(contentW+contentGap), Y: contentY, W: contentW, H: contentH}
	}
	// System dock: compact pills in one quiet row.
	dockGap := int32(12)
	dockW := (bodyW - int32(len(homeDockItems)-1)*dockGap) / int32(len(homeDockItems))
	for i, id := range homeDockItems {
		rects[id] = sdl.Rect{X: margin + int32(i)*(dockW+dockGap), Y: dockY, W: dockW, H: dockH}
	}
	return rects
}

// drawDockCard paints one system-dock pill: a low, quiet glass chip with a
// small glyph and its label on one line, in muted ink until focus lands on
// it. Focus still uses the shared glow, ring and accent-lit glyph so the
// D-pad never loses the cursor on the dock.
func (h *HomeLayout) drawDockCard(renderer *sdl.Renderer, fonts HomeFonts, item HomeItem, focused, pressed bool, pressDepth, lift float64) {
	if renderer == nil {
		return
	}
	rect := scaleHomeCard(item.Rect, lift)
	draw := rect
	draw.Y += homePressOffset(pressDepth, h.Height)
	if focused {
		drawHomeFocusGlow(renderer, draw)
	}
	radius := min32(homeTileRadius, draw.H/2)
	fill, edge := homeGlass(glassOpacityA(7)), themeChromeEdgeInk(12)
	if focused {
		fill, edge = homeCardFillFocus(), homeCardEdgeFocus()
	}
	if pressed {
		fill = homeGlass(glassOpacityA(20))
	}
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	fillRoundedRectAt(renderer, rect, draw, radius, fill)
	strokeRoundedRectAt(renderer, rect, draw, radius, 1, edge)
	if focused {
		drawHomeFocusRing(renderer, rect, draw, radius)
	}
	pad := scaleX(18, h.Width)
	glyphSize := min32(scaleX(24, h.Width), draw.H-scaleY(20, h.Height))
	if glyphSize < 14 {
		return
	}
	glyph := sdl.Rect{
		X: draw.X + pad,
		Y: draw.Y + (draw.H-glyphSize)/2,
		W: glyphSize, H: glyphSize,
	}
	ink := ColorTextSecondary()
	if focused {
		ink = ColorAccent
	}
	drawHomeGlyphTinted(renderer, item.Icon, glyph, ink)
	labelFont := fonts.Meta
	if labelFont == nil {
		labelFont = fonts.Tile
	}
	if labelFont == nil {
		labelFont = fonts.Card
	}
	if labelFont == nil {
		return
	}
	textX := glyph.X + glyph.W + scaleX(12, h.Width)
	textW := draw.X + draw.W - pad - textX
	if textW < 24 {
		return
	}
	label := ellipsize(labelFont, item.Title, textW)
	labelInk := ColorTextSecondary()
	if focused {
		labelInk = ColorTextPrimary()
	}
	drawText(renderer, labelFont, label, textX, draw.Y+(draw.H-int32(labelFont.Height()))/2, labelInk, textAlignLeft)
}
