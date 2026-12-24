package main

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestBrowserHeadlessSizedEmptyBoxTakesItsPlace proves that an empty in-flow
// element the page sized still occupies its own box: a spacer bar, a skeleton
// plate, a 40px rule. The element carries no text, so before boxSpacer it
// generated no block at all — its background was never painted and the
// paragraph after it started at its top. Chrome draws the plate and pushes the
// paragraph below it, and this test pins both halves: a 200×100 CSS box paints
// its rectangle, and "AFTER" starts under it.
func TestBrowserHeadlessSizedEmptyBoxTakesItsPlace(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px;line-height:1.5;color:#111}
		.plate{width:200px;height:100px;background:#c81e1e}
	</style>
	<div class="plate"></div>
	<p>AFTER</p>`
	doc, layout := h.load("sized-empty-box", html)
	img := h.rasterize("sized-empty-box")

	want := sdl.Color{R: 200, G: 30, B: 30, A: 255}
	plate := headlessBoxRect(doc, layout, want)
	if plate.W == 0 || plate.H == 0 {
		t.Fatalf("the empty 200x100 plate painted no box (expected a %v fill)", want)
	}
	// The page's 16px base is 1.5 device pixels at this size.
	if plate.W < 295 || plate.W > 305 {
		t.Fatalf("plate width = %d px, want 200 CSS px (about 300)", plate.W)
	}
	if plate.H < 145 || plate.H > 155 {
		t.Fatalf("plate height = %d px, want 100 CSS px (about 150)", plate.H)
	}
	if plate.X < 6 || plate.X > 7 {
		t.Fatalf("plate starts at x=%d, want the page's left edge at 7", plate.X)
	}
	h.requireFill(img, plate, want, 0.8, "sized empty plate")

	_, row, ok := headlessFindRun(layout, "AFTER")
	if !ok {
		t.Fatalf("the paragraph after the plate did not lay out: %v", headlessRunTexts(layout))
	}
	if row.Y < plate.Y+plate.H {
		t.Fatalf("AFTER starts at y=%d, on top of the plate that ends at y=%d", row.Y, plate.Y+plate.H)
	}
}

// TestBrowserHeadlessAspectFrameReservesItsRatio proves that a wrapper sized by
// `aspect-ratio` reserves the height the ratio gives it, both in the box it
// paints and in the flow after it. The frame holds one short paragraph, so its
// children ask for one line; a browser still gives the frame 200×100 CSS px
// (2:1 at 200 px wide) and starts the next card under it.
func TestBrowserHeadlessAspectFrameReservesItsRatio(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px;line-height:1.5;color:#111}
		.tile{width:200px;aspect-ratio:2/1;background:#1e40af}
	</style>
	<div class="tile"><p>one line</p></div>
	<p>AFTER</p>`
	doc, layout := h.load("aspect-frame", html)
	img := h.rasterize("aspect-frame")

	want := sdl.Color{R: 30, G: 64, B: 175, A: 255}
	tile := headlessBoxRect(doc, layout, want)
	if tile.W == 0 || tile.H == 0 {
		t.Fatalf("the 2:1 frame painted no box (expected a %v fill)", want)
	}
	if tile.W < 295 || tile.W > 305 {
		t.Fatalf("frame width = %d px, want 200 CSS px (about 300)", tile.W)
	}
	if tile.H < 145 || tile.H > 155 {
		t.Fatalf("frame height = %d px, want 200/2 = 100 CSS px (about 150), got %d", tile.H, tile.H)
	}
	h.requireFill(img, tile, want, 0.8, "aspect frame")

	_, row, ok := headlessFindRun(layout, "AFTER")
	if !ok {
		t.Fatalf("the paragraph after the frame did not lay out: %v", headlessRunTexts(layout))
	}
	if row.Y < tile.Y+tile.H {
		t.Fatalf("AFTER starts at y=%d, on top of the frame that ends at y=%d", row.Y, tile.Y+tile.H)
	}
}

// TestBrowserHeadlessAspectBoxIsTallerThanItsText pins a tall ratio: a 1:2
// frame 200 CSS px wide is 400 CSS px tall (600 device px), and the paragraph
// inside it asks for one line. The frame keeps the ratio height and the flow
// after it starts below that height, not below the line.
func TestBrowserHeadlessAspectBoxIsTallerThanItsText(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px;line-height:1.5;color:#111}
		.portrait{width:200px;aspect-ratio:1/2;background:#166534}
	</style>
	<div class="portrait"><p>one line</p></div>
	<p>AFTER</p>`
	doc, layout := h.load("aspect-portrait", html)

	want := sdl.Color{R: 22, G: 101, B: 52, A: 255}
	frame := headlessBoxRect(doc, layout, want)
	if frame.W == 0 || frame.H == 0 {
		t.Fatalf("the 1:2 frame painted no box (expected a %v fill)", want)
	}
	if frame.H < 590 || frame.H > 610 {
		t.Fatalf("frame height = %d px, want 400 CSS px at a 200 px width (about 600)", frame.H)
	}
	_, row, ok := headlessFindRun(layout, "AFTER")
	if !ok {
		t.Fatalf("the paragraph after the frame did not lay out: %v", headlessRunTexts(layout))
	}
	if row.Y < frame.Y+frame.H {
		t.Fatalf("AFTER starts at y=%d, on top of the 1:2 frame that ends at y=%d", row.Y, frame.Y+frame.H)
	}
}

// TestBrowserHeadlessEmptyBoxWithoutSizeStaysATightNoOp guards the other side
// of boxSpacer: an empty element with no size of its own is nothing but its
// padding, and the old clearfix `<div style="clear:both"></div>` must not open a
// line of its own and push the page down.
func TestBrowserHeadlessEmptyBoxWithoutSizeStaysATightNoOp(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0;font-size:16px;line-height:1.5;color:#111}</style>
	<div style="clear:both"></div>
	<p>AFTER</p>`
	_, layout := h.load("empty-no-size", html)
	_, row, ok := headlessFindRun(layout, "AFTER")
	if !ok {
		t.Fatalf("the paragraph did not lay out: %v", headlessRunTexts(layout))
	}
	if row.Y != 0 {
		t.Fatalf("AFTER starts at y=%d, want 0: an empty unsized div must not open a line", row.Y)
	}
}

// TestBrowserHeadlessPortraitImageCap pins both sides of the portrait height
// cap: a tall picture with no CSS frame is cut to the page-width cap and keeps
// its shape, and a lone picture with its own CSS aspect-ratio is cut the same
// way (not left to add hundreds of rows). A picture inside a fixed-width
// aspect-ratio frame keeps its frame's height; the Explore card test covers
// that case (TestWebSideScrollerCardsKeepBoxWidthAndCaption).
func TestBrowserHeadlessPortraitImageCap(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}</style>
	<img width="300" height="900" src="a.jpg" alt="natural">
	<img style="width:400px;aspect-ratio:1/10" src="b.jpg" alt="aspect">`
	_, layout := h.load("portrait-cap", html)
	if len(layout.Images) != 2 {
		t.Fatalf("want 2 image boxes, got %d: %+v", len(layout.Images), layout.Images)
	}
	natural, cssAspect := layout.Images[0].Rect, layout.Images[1].Rect
	if natural.H > 1500 || natural.W > 500 {
		t.Errorf("natural 300x900 picture was not capped: %+v", natural)
	}
	if natural.H < 900 || natural.W < 280 {
		t.Errorf("natural 300x900 picture was capped too far: %+v", natural)
	}
	if ratio := float64(natural.W) / float64(natural.H); ratio < 0.3 || ratio > 0.37 {
		t.Errorf("capped natural picture lost its 1:3 shape: %+v", natural)
	}
	if cssAspect.H > 1500 {
		t.Errorf("lone 1:10 CSS aspect-ratio picture was not capped: %+v", cssAspect)
	}
	if cssAspect.H < 900 || cssAspect.W < 100 {
		t.Errorf("lone 1:10 CSS aspect-ratio picture was capped too far: %+v", cssAspect)
	}
	if ratio := float64(cssAspect.W) / float64(cssAspect.H); ratio < 0.085 || ratio > 0.115 {
		t.Errorf("capped CSS aspect-ratio picture lost its 1:10 shape: %+v", cssAspect)
	}
}

// headlessBoxRect returns the painted rectangle of the first box whose own
// style background is want, or a zero rect when no such box painted.
func headlessBoxRect(doc *webDocument, layout *webLayout, want sdl.Color) sdl.Rect {
	for _, bg := range layout.Backgrounds {
		info, ok := doc.Boxes[bg.BoxID]
		if !ok || !info.style.HasBg {
			continue
		}
		c := info.style.Background
		if c.R == want.R && c.G == want.G && c.B == want.B {
			return bg.Rect
		}
	}
	return sdl.Rect{}
}
