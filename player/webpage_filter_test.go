package main

import (
	"image"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestBrowserHeadlessFilterGrayscale verifies that a CSS `filter` is applied to
// an element's group surface: a green box with `filter: grayscale(1)` paints as
// a grey box rather than green.
func TestBrowserHeadlessFilterGrayscale(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		.wrap{width:120px;height:120px;background:#ff0000}
		.box{width:120px;height:120px;background:#00ff00;filter:grayscale(1)}
	</style>
	<div class="wrap"><div class="box">.</div></div>`
	_, _ = h.load("filtergray", html)
	raster := h.rasterize("filtergray")
	px := headlessPixelAt(raster, 60, 60)
	if !(px.R > 150 && px.G > 150 && px.B > 150 && px.R < 210 && px.G < 210 && px.B < 210) {
		t.Fatalf("grayscale filter was not applied: pixel=%v", px)
	}
}

// headlessGreenBoxRect is the raster rect of the fixture's green box (found by
// its green-dominant pixels), so drop-shadow samples are taken relative to the
// box whatever margins the page has.
func headlessGreenBoxRect(t *testing.T, raster *image.NRGBA) sdl.Rect {
	t.Helper()
	b := raster.Bounds()
	minX, minY := b.Max.X, b.Max.Y
	maxX, maxY := -1, -1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := raster.NRGBAAt(x, y)
			if int(c.G) > int(c.R)+60 && int(c.G) > int(c.B)+60 {
				minX, minY = min(minX, x), min(minY, y)
				maxX, maxY = max(maxX, x), max(maxY, y)
			}
		}
	}
	if maxX < 0 {
		t.Fatalf("no green box pixels found in the raster")
	}
	return sdl.Rect{X: int32(minX), Y: int32(minY), W: int32(maxX - minX + 1), H: int32(maxY - minY + 1)}
}

// TestBrowserHeadlessFilterDropShadowPaintsOutsideTheBox verifies that
// `filter: drop-shadow()` paints the element's silhouette in the shadow colour
// at its offset, outside the element's own box: the shifted copy is red at the
// offset, the box itself stays green, and the rest of the page is paper. A
// shadow cut at the element's edge (the surface was the box's size) would leave
// the offset pixel white.
func TestBrowserHeadlessFilterDropShadowPaintsOutsideTheBox(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		.box{width:80px;height:80px;background:#00ff00;filter:drop-shadow(40px 30px 0 #ff0000)}
	</style>
	<div class="box">.</div>`
	_, _ = h.load("filtershadow", html)
	raster := h.rasterize("filtershadow")
	box := headlessGreenBoxRect(t, raster)
	ox, oy := box.X, box.Y

	inside := headlessPixelAt(raster, ox+40, oy+40)
	if inside.G < 200 || inside.R > 60 || inside.B > 60 {
		t.Fatalf("the box itself is not green: %v (box=%+v)", inside, box)
	}
	shadow := headlessPixelAt(raster, ox+box.W+20, oy+60)
	if shadow.R < 200 || shadow.G > 60 || shadow.B > 60 {
		t.Fatalf("drop-shadow at the offset is not red: %v (box=%+v)", shadow, box)
	}
	paper := headlessPixelAt(raster, ox+box.W+70, oy+60)
	if paper.R < 240 || paper.G < 240 || paper.B < 240 {
		t.Fatalf("paper past the shadow is not white: %v", paper)
	}
}

// TestBrowserHeadlessFilterDropShadowDefaultColourAndBlur verifies the two
// remaining parts of drop-shadow(): a shadow with no colour takes the
// element's text colour (blue), and its blur radius softens the silhouette's
// edge instead of leaving a hard rectangle.
func TestBrowserHeadlessFilterDropShadowDefaultColourAndBlur(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		.box{width:80px;height:80px;background:#00ff00;color:#0000ff;filter:drop-shadow(0 20px 6px)}
	</style>
	<div class="box">.</div>`
	_, _ = h.load("filtershadowblur", html)
	raster := h.rasterize("filtershadowblur")
	box := headlessGreenBoxRect(t, raster)
	ox, oy := box.X, box.Y

	// The fixture's 80 CSS px box is 120 device px at the page's 1.5 pixel
	// scale, so the shadow's 20 CSS px drop is 30 device px: its silhouette
	// spans oy+30 .. oy+box.H+30. Inside that band it is blue.
	core := headlessPixelAt(raster, ox+box.W/2, oy+box.H+10)
	if core.B < 180 || core.B < core.R+40 || core.B < core.G+40 {
		t.Fatalf("default-colour drop-shadow is not blue: %v (box=%+v)", core, box)
	}
	// Just past the shifted bottom edge: the blur leaves a partial alpha
	// (neither the transparent white nor the full shadow colour).
	edge := headlessPixelAt(raster, ox+box.W/2, oy+box.H+35)
	if edge.R <= core.R || edge.R >= 250 {
		t.Fatalf("blurred shadow edge is not softened: edge=%v core=%v", edge, core)
	}
}

// TestBrowserHeadlessFilterDropShadowUnderOpacityGroup verifies that a
// drop-shadow() on an element whose opacity makes it an isolated group still
// paints past the box, at the group's alpha.
func TestBrowserHeadlessFilterDropShadowUnderOpacityGroup(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		.box{width:80px;height:80px;background:#00ff00;opacity:0.5;filter:drop-shadow(40px 0 0 #0000ff)}
	</style>
	<div class="box">.</div>`
	_, _ = h.load("filtershadowopacity", html)
	raster := h.rasterize("filtershadowopacity")
	box := headlessGreenBoxRect(t, raster)
	ox, oy := box.X, box.Y

	shadow := headlessPixelAt(raster, ox+box.W+20, oy+40)
	if shadow.B < 200 || shadow.R < 90 || shadow.R > 180 || shadow.G > 180 {
		t.Fatalf("shadow at the offset is not half-transparent blue: %v (box=%+v)", shadow, box)
	}
}
