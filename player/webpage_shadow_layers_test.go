package main

// webpage_shadow_layers_test.go — a box-shadow list is painted layer by
// layer, as a browser paints it. Frameworks ship two or three outer layers
// (Tailwind's shadow-lg is two); the reader used to keep only the first, so
// every card and menu sat a little shallower than the page's own design.
//
// The fixtures find the card's painted box by its colour rather than through
// a text run: a box with a fixed height keeps its words in the block's own
// rows, and what this file is about is the box's shadow, not its type.

import (
	"image/color"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func headlessDarkInk(c color.NRGBA) bool {
	return c.R < 245 || c.G < 245 || c.B < 245
}

// TestBoxShadowPaintsEveryOuterLayer renders a card whose two shadows sit on
// opposite sides: each must reach the paper, and the first layer in CSS order
// must stay the one the scalar fields describe.
func TestBoxShadowPaintsEveryOuterLayer(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		.card{width:220px;height:90px;margin:140px auto;background:#eef2ff;
			box-shadow:60px 0 0 rgba(0,0,0,.35), -60px 0 0 rgba(0,0,0,.35)}
	</style><div class="card">Card words</div>`
	doc, layout := h.load("shadow-layers", html)
	style, ok := headlessStyledBlock(doc)
	if !ok {
		t.Fatalf("no block kept a box-shadow (blocks=%d)", len(doc.Blocks))
	}
	if style.BoxShadowCount != 2 {
		t.Fatalf("kept %d shadow layers, want 2", style.BoxShadowCount)
	}
	if style.BoxShadowX != 60 || style.BoxShadows[1].X != -60 {
		t.Fatalf("layers are not in CSS order: first=%v second=%v", style.BoxShadows[0], style.BoxShadows[1])
	}
	card, ok := headlessPaintedBox(layout, 0xee, 0xf2, 0xff)
	if !ok {
		t.Fatalf("the card's painted box is missing; backgrounds=%v", layout.Backgrounds)
	}
	raster := h.rasterize("shadow-layers")
	left := sdl.Rect{X: card.X - 55, Y: card.Y + 20, W: 40, H: card.H - 40}
	right := sdl.Rect{X: card.X + card.W + 15, Y: card.Y + 20, W: 40, H: card.H - 40}
	if matched, total := countPixels(raster, left, headlessDarkInk); total == 0 || matched*20 < total {
		t.Fatalf("the left shadow layer did not paint: %d/%d dark pixels in %+v", matched, total, left)
	}
	if matched, total := countPixels(raster, right, headlessDarkInk); total == 0 || matched*20 < total {
		t.Fatalf("the right shadow layer did not paint: %d/%d dark pixels in %+v", matched, total, right)
	}
}

// TestInsetBoxShadowPaintsInsideTheBox drives the other half: an inset layer
// is the shadow the box casts on its own inside edge (the wells, pressed
// buttons and inner glows of real pages). It must darken the band under the
// box's top edge, fade away from that edge, and leave the page around the box
// alone — it is not an outer shadow.
func TestInsetBoxShadowPaintsInsideTheBox(t *testing.T) {
	h := newHeadlessBrowser(t)
	// The shadow sits on the bottom edge, so the panel's one line of words at
	// the top is nowhere near the bands this test samples.
	html := `<style>
		body{margin:0;font-size:16px}
		.panel{width:220px;height:160px;margin:100px auto;background:#f5f5f5;
			box-shadow: inset 0 -8px 8px rgba(0,0,0,.65)}
	</style><div class="panel">Panel words</div>`
	doc, layout := h.load("shadow-inset", html)
	var style webStyle
	ok := false
	for _, block := range doc.Blocks {
		if block.Style.BoxInsetShadowCount > 0 {
			style, ok = block.Style, true
			break
		}
	}
	if !ok {
		t.Fatalf("no block kept the inset box-shadow (blocks=%d)", len(doc.Blocks))
	}
	if style.BoxInsetShadowCount != 1 {
		t.Fatalf("kept %d inset layers, want 1", style.BoxInsetShadowCount)
	}
	if style.BoxShadowCount != 0 || style.HasBoxShadow {
		t.Fatalf("an inset-only shadow was read as an outer one: count=%d", style.BoxShadowCount)
	}
	inset := 0
	for _, bg := range layout.Backgrounds {
		if bg.InsetShadow {
			inset++
		}
	}
	if inset != 1 {
		t.Fatalf("painted %d inset shadows, want 1", inset)
	}
	panel, ok := headlessPaintedBox(layout, 0xf5, 0xf5, 0xf5)
	if !ok {
		t.Fatalf("the panel's painted box is missing; backgrounds=%v", layout.Backgrounds)
	}
	raster := h.rasterize("shadow-inset")
	// Just above the bottom edge, inside the panel: the shadow's darkest part.
	edge := sdl.Rect{X: panel.X + 30, Y: panel.Y + panel.H - 6, W: panel.W - 60, H: 5}
	if matched, total := countPixels(raster, edge, headlessDarkInk); total == 0 || matched*4 < total {
		t.Fatalf("the inset shadow did not darken the bottom edge: %d/%d dark pixels in %+v", matched, total, edge)
	}
	// The middle of the panel is past the shadow's reach.
	middle := sdl.Rect{X: panel.X + 30, Y: panel.Y + panel.H/2, W: panel.W - 60, H: 10}
	if matched, total := countPixels(raster, middle, headlessDarkInk); total > 0 && matched*10 > total {
		t.Fatalf("the inset shadow reached the middle of its box: %d/%d dark pixels", matched, total)
	}
	// Nothing outside the box: an inset shadow never lifts the box.
	outside := sdl.Rect{X: panel.X - 30, Y: panel.Y + 10, W: 20, H: panel.H - 20}
	if matched, total := countPixels(raster, outside, headlessDarkInk); total > 0 && matched*10 > total {
		t.Fatalf("the inset shadow painted outside its box: %d/%d dark pixels", matched, total)
	}
}
