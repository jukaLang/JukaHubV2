package main

// A positioned box with no size of its own — `inset: 0`, or all four edges —
// takes that size from its containing block. That is the shape of a hero's
// scrim, a darkened overlay over a photo, a coloured cover on a card: a box
// with paint and no text at all. The layer engine resolved the box's place for
// such a layer, but its own-paint pass asked the style for a width and a
// height, found zeros, and returned, so the overlay never painted and a
// caption sat on an undarkened picture. These tests read the pixels the
// headless render produced, not only the layout lists.

import (
	"image"
	"image/color"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// insetOverlayRect finds the painted surface of the overlay in page
// coordinates: the largest background fill of the wanted colour, from the page
// or from any layer (a layer's paint is in its own coordinates).
func insetOverlayRect(layout *webLayout, want sdl.Color) (sdl.Rect, bool) {
	var best sdl.Rect
	found := false
	consider := func(r webRect, dx, dy int32) {
		if !r.BackgroundFill || !headlessNear(headlessColor(r.Color), want, 10) {
			return
		}
		rect := sdl.Rect{X: r.Rect.X + dx, Y: r.Rect.Y + dy, W: r.Rect.W, H: r.Rect.H}
		if !found || rect.W*rect.H > best.W*best.H {
			best, found = rect, true
		}
	}
	for _, r := range layout.Rects {
		consider(r, 0, 0)
	}
	for i := range layout.Floats {
		f := &layout.Floats[i]
		for _, r := range f.Rects {
			consider(r, f.X, f.Y)
		}
	}
	return best, found
}

func headlessColor(c sdl.Color) color.NRGBA {
	return color.NRGBA{R: c.R, G: c.G, B: c.B, A: c.A}
}

// requirePagePixel samples one pixel at a layout point. The page painter draws
// the layout at h.pageRect().X, so the sample adds that gutter.
func (h *headlessBrowser) requirePagePixel(img *image.NRGBA, x, y int32, want sdl.Color, tolerance int, label string) {
	h.t.Helper()
	sx := x + h.pageRect().X
	if got := headlessPixelAt(img, sx, y); !headlessNear(got, want, tolerance) {
		h.t.Fatalf("%s: got %v at (%d,%d), want %v", label, got, sx, y, want)
	}
}

// requireNoPagePixel checks that a colour did not paint at a layout point.
func (h *headlessBrowser) requireNoPagePixel(img *image.NRGBA, x, y int32, unwanted sdl.Color, tolerance int, label string) {
	h.t.Helper()
	sx := x + h.pageRect().X
	if got := headlessPixelAt(img, sx, y); headlessNear(got, unwanted, tolerance) {
		h.t.Fatalf("%s: %v painted at (%d,%d)", label, got, sx, y)
	}
}

func TestBrowserHeadlessInsetOverlayPaintsItsSurface(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout := h.load("inset-overlay", `<!doctype html><html><body style="margin:0;background:#ffffff">`+
		`<div style="position:relative;height:300px;background:#ffffff">`+
		`<div id="scrim" style="position:absolute;inset:0;background:#c80000;border:6px solid #0000c8"></div>`+
		`</div><p style="margin:0">After the hero</p></body></html>`)

	red := sdl.Color{R: 0xc8, G: 0, B: 0, A: 255}
	scrim, ok := insetOverlayRect(layout, red)
	if !ok {
		t.Fatalf("the inset overlay painted no surface: rows=%d floats=%d rects=%d", len(layout.Rows), len(layout.Floats), len(layout.Rects))
	}
	if scrim.W < headlessBrowserWidth-40 || scrim.H < 440 {
		t.Fatalf("the inset overlay did not fill its containing block: %+v", scrim)
	}
	if after := h.textRect(layout, "After"); after.Y < scrim.Y+scrim.H {
		t.Fatalf("the paragraph after the hero sits inside it: hero=%+v after=%+v", scrim, after)
	}

	img := h.rasterize("inset-overlay")
	h.requirePagePixel(img, scrim.X+24, scrim.Y+24, red, 12, "overlay top")
	h.requirePagePixel(img, scrim.X+scrim.W/2, scrim.Y+scrim.H/2, red, 12, "overlay middle")
	h.requirePagePixel(img, scrim.X+24, scrim.Y+scrim.H-24, red, 12, "overlay bottom")

	// The overlay's own border rides the containing block's edge on all four
	// sides: nothing else checks that the layer's edges are drawn at the
	// height the insets give it.
	blue := sdl.Color{R: 0, G: 0, B: 0xc8, A: 255}
	h.requirePagePixel(img, scrim.X+2, scrim.Y+scrim.H/2, blue, 24, "overlay left border")
	h.requirePagePixel(img, scrim.X+scrim.W/2, scrim.Y+2, blue, 24, "overlay top border")
	h.requirePagePixel(img, scrim.X+scrim.W-2, scrim.Y+scrim.H/2, blue, 24, "overlay right border")
	h.requirePagePixel(img, scrim.X+scrim.W/2, scrim.Y+scrim.H-2, blue, 24, "overlay bottom border")
}

// A gradient-only scrim is the same shape with no flat colour behind it: a
// hero's darkening ramp at the foot of a photo. Its layer must carry the ramp,
// not nothing, or white caption text sits on a bright picture.
func TestBrowserHeadlessInsetGradientScrimPaints(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout := h.load("inset-gradient", `<!doctype html><html><body style="margin:0;background:#ffffff">`+
		`<div style="position:relative;height:300px;background:#ffffff">`+
		`<div id="scrim" style="position:absolute;inset:0;background-image:linear-gradient(#ffffff,#000000)"></div>`+
		`</div></body></html>`)

	var ramp sdl.Rect
	for i := range layout.Floats {
		f := &layout.Floats[i]
		for _, bg := range f.Backgrounds {
			if bg.HasGradient && bg.Rect.H*2 >= 440 {
				ramp = sdl.Rect{X: f.X + bg.Rect.X, Y: f.Y + bg.Rect.Y, W: bg.Rect.W, H: bg.Rect.H}
			}
		}
	}
	if ramp.W <= 0 || ramp.H <= 0 {
		t.Fatalf("the inset gradient scrim painted no ramp: floats=%d rects=%d", len(layout.Floats), len(layout.Rects))
	}
	img := h.rasterize("inset-gradient")
	top := headlessPixelAt(img, ramp.X+ramp.W/2+h.pageRect().X, ramp.Y+12)
	foot := headlessPixelAt(img, ramp.X+ramp.W/2+h.pageRect().X, ramp.Y+ramp.H-12)
	if top.R < 200 || foot.R > 80 || top.R <= foot.R {
		t.Fatalf("the scrim is not a ramp from light to dark: top=%v foot=%v", top, foot)
	}
}

// A `position:fixed; inset:0` overlay inside a transformed box is held by that
// box, not by the screen (CSS: such an ancestor is its containing block). It is
// the same inset-sized overlay one branch over. The ancestor holds only the
// overlay, so no text measures a rectangle for it; the group's own box is the
// anchor.
func TestBrowserHeadlessContainedFixedInsetOverlayPaints(t *testing.T) {
	h := newHeadlessBrowser(t)
	doc, layout := h.load("fixed-inset", `<!doctype html><html><body style="margin:0;background:#ffffff">`+
		`<div style="height:120px;background:#e0e0e0"></div>`+
		`<div style="padding-left:100px">`+
		`<div style="transform:translateZ(0);height:300px;background:#ffffff">`+
		`<div id="cover" style="position:fixed;inset:0;background:#c80040"></div>`+
		`</div></div><p style="margin:0">After the hero</p></body></html>`)

	// The fallback that holds the overlay runs only for a style the reader marks
	// as a containing block. Pin that form: if the reader stops honouring
	// transform:translateZ(0), this test must fail here, not pass by accident.
	wrappers := 0
	for _, b := range doc.Boxes {
		if b.style.ContainsBlock && b.style.Height == 300 {
			wrappers++
		}
	}
	if wrappers == 0 {
		t.Fatalf("the reader did not treat transform:translateZ(0) as the containing block of a 300px box: boxes=%d", len(doc.Boxes))
	}

	coverColor := sdl.Color{R: 0xc8, G: 0, B: 0x40, A: 255}
	cover, ok := insetOverlayRect(layout, coverColor)
	if !ok {
		t.Fatalf("the contained fixed overlay painted no surface: floats=%d rects=%d", len(layout.Floats), len(layout.Rects))
	}
	// The 120px band above puts the ancestor's box at y=180 in device pixels
	// (the page's 1.5 text scale): the overlay must follow it there instead of
	// anchoring to the screen at y=0.
	if cover.X < 140 || cover.Y < 170 {
		t.Fatalf("the contained fixed overlay did not follow its ancestor: %+v", cover)
	}
	if cover.W < 300 || cover.H < 440 {
		t.Fatalf("the contained fixed overlay did not fill its ancestor: %+v", cover)
	}
	if after := h.textRect(layout, "After"); after.Y < cover.Y+cover.H {
		t.Fatalf("the paragraph after the hero sits inside it: hero=%+v after=%+v", cover, after)
	}

	img := h.rasterize("fixed-inset")
	h.requirePagePixel(img, cover.X+cover.W/2, cover.Y+cover.H/2, coverColor, 12, "contained fixed overlay middle")
	h.requirePagePixel(img, cover.X+cover.W/2, cover.Y+cover.H-12, coverColor, 12, "contained fixed overlay foot")
	h.requireNoPagePixel(img, cover.X+16, cover.Y-20, coverColor, 12, "above the overlay")
}

func TestBrowserHeadlessInsetOverlayStaysInItsCard(t *testing.T) {
	h := newHeadlessBrowser(t)
	// A card 100px from the left and below a 120px band: the overlay must fill
	// that card and nothing else. A layer owned by the page's corner would paint
	// the green band across the whole width at y=0.
	_, layout := h.load("inset-card", `<!doctype html><html><body style="margin:0;background:#ffffff">`+
		`<div style="height:120px;background:#e0e0e0"></div>`+
		`<div style="position:relative;width:400px;height:200px;margin-left:100px;background:#ffffff">`+
		`<div id="cover" style="position:absolute;top:0;right:0;bottom:0;left:0;background:#00a000"></div>`+
		`</div><p style="margin:0">Below the card</p></body></html>`)

	green := sdl.Color{R: 0, G: 0xa0, B: 0, A: 255}
	cover, ok := insetOverlayRect(layout, green)
	if !ok {
		t.Fatalf("the card's inset cover painted no surface: floats=%d rects=%d", len(layout.Floats), len(layout.Rects))
	}
	// The card's own white surface is the box the cover has to fill: the white
	// rect that contains the cover.
	var card sdl.Rect
	for _, r := range layout.Rects {
		if !r.BackgroundFill || !headlessNear(headlessColor(r.Color), sdl.Color{R: 255, G: 255, B: 255, A: 255}, 4) {
			continue
		}
		if r.Rect.X <= cover.X && r.Rect.Y <= cover.Y && r.Rect.X+r.Rect.W >= cover.X+cover.W && r.Rect.Y+r.Rect.H >= cover.Y+cover.H {
			card = r.Rect
		}
	}
	if card.W <= 0 || cover.W != card.W || cover.H != card.H || cover.X != card.X || cover.Y != card.Y {
		t.Fatalf("the cover does not fill its card: cover=%+v card=%+v", cover, card)
	}

	img := h.rasterize("inset-card")
	h.requirePagePixel(img, cover.X+16, cover.Y+16, green, 12, "cover at its card's corner")
	h.requireNoPagePixel(img, cover.X+16, cover.Y-20, green, 12, "cover above its card")
	h.requireNoPagePixel(img, cover.X+cover.W+40, cover.Y+16, green, 12, "cover past its card's right edge")
	h.requireNoPagePixel(img, cover.X+cover.W/2, cover.Y+cover.H+30, green, 12, "cover below its card")
}
