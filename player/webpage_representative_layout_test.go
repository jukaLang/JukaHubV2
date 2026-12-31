package main

import (
	"testing"
)

// TestWebRepresentativePageLayout lays out one page that exercises every
// supported element category (text, image, block, inline, positioned, flex)
// and asserts each element's computed rectangle against the CSS-derived
// geometry. Font-metric-dependent positions (row indices, text X) are checked
// with the tolerances noted inline; box/image dimensions come from CSS
// width/height and scale with the reader's base size.
func TestWebRepresentativePageLayout(t *testing.T) {
	legibleTestInitFonts(t)
	h := newHeadlessBrowser(t)
	html := `<style>
		.row { display: flex; gap: 8px; }
		.card { flex: 0 0 100px; padding: 4px; }
	</style>
	<p>Bodytext</p>
	<span>inlinea</span> <span>inlineb</span>
	<img src="` + headlessPhoto + `" alt="hero" width="40" height="30">
	<div style="position:relative;height:60px"><img src="` + headlessPhoto + `" alt="pos" style="position:absolute;top:5px;left:10px;width:20px;height:15px"></div>
	<div class="row"><div class="card">Card1</div><div class="card">Card2</div></div>`

	doc, layout := h.load("representative", html)
	if layout == nil {
		t.Fatal("no layout")
	}

	// --- Text block: own row, X at the 6px content gutter. ---
	textRow, textX := webTestTextPosition(t, layout, "Bodytext")
	if textRow != 0 {
		t.Fatalf("body text row = %d, want 0", textRow)
	}
	if textX != 6 {
		t.Fatalf("body text X = %d, want 6", textX)
	}

	// --- Image: CSS 40x30 scaled by the reader's 1.5x base size. ---
	if len(layout.Images) < 1 {
		t.Fatal("no in-flow image in layout")
	}
	img := layout.Images[0]
	// 40*1.5=60, 30*1.5=45 (rounded).
	if img.Rect.W != 60 {
		t.Fatalf("image width = %d, want 60", img.Rect.W)
	}
	if img.Rect.H != 45 {
		t.Fatalf("image height = %d, want 45", img.Rect.H)
	}

	// --- Inline spans: same row, ordered, separated by the space. ---
	iaRow, iaX := webTestTextPosition(t, layout, "inlinea")
	ibRow, ibX := webTestTextPosition(t, layout, "inlineb")
	if iaRow != ibRow {
		t.Fatalf("inline spans not on same row: %d vs %d", iaRow, ibRow)
	}
	if !(iaX < ibX) {
		t.Fatalf("inline spans not ordered: %d vs %d", iaX, ibX)
	}

	// --- Positioned element: becomes a float carrying its image. ---
	if len(layout.Floats) == 0 {
		t.Fatal("positioned element did not produce a float")
	}
	foundPos := false
	for _, f := range layout.Floats {
		if len(f.Images) == 0 {
			continue
		}
		im := f.Images[0]
		// 20*1.5=30, 15*1.5=22 (rounded to 23 by the renderer).
		if im.Rect.W < 28 || im.Rect.W > 32 {
			t.Fatalf("positioned image width = %d, want ~30", im.Rect.W)
		}
		if im.Rect.H < 20 || im.Rect.H > 26 {
			t.Fatalf("positioned image height = %d, want ~23", im.Rect.H)
		}
		// float origin reflects the 10px/5px insets (scaled).
		if f.X < 18 || f.X > 24 {
			t.Fatalf("positioned float X = %d, want ~21", f.X)
		}
		foundPos = true
	}
	if !foundPos {
		t.Fatal("positioned float did not carry its image")
	}

	// --- Flex cards: same row, ordered left-to-right with the 8px gap. ---
	c1Row, c1X := webTestTextPosition(t, layout, "Card1")
	c2Row, c2X := webTestTextPosition(t, layout, "Card2")
	if c1Row != c2Row {
		t.Fatalf("flex cards not on same row: %d vs %d", c1Row, c2Row)
	}
	if !(c1X < c2X) {
		t.Fatalf("flex cards not ordered: %d vs %d", c1X, c2X)
	}
	// Gap between the two card text origins is roughly the 100px basis
	// (scaled 150) plus padding/gap; require a meaningful separation.
	if c2X-c1X < 120 {
		t.Fatalf("flex cards too close: gap = %d", c2X-c1X)
	}

	if len(doc.Blocks) == 0 {
		t.Fatal("no blocks")
	}
}
