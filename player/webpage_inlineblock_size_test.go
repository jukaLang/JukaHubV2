package main

// webpage_inlineblock_size_test.go — an inline-block box with a width or height
// of its own is that size, as CSS sizes it.
//
// `display:inline-block; width:32px; height:32px` is how real pages draw an icon
// tile, an avatar, a social button, a 120px nav pill and Tailwind's `w-8 h-8`
// box. The reader sized every inline-block by its content and dropped `height`
// outside form controls, so a sized tile collapsed to the width of the letters
// inside it, sat short, and pushed everything after it left. These fixtures
// assert the painted box (pixels) and the chip geometry (layout) for the
// declared width, height, alignment, box-sizing and percentage forms, and that
// a box without a width still hugs its label.

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// cssScale is how many layout pixels one CSS pixel is on this reader: the body
// font is 24 layout pixels, and a 16px page font is one CSS em.
func (h *headlessBrowser) cssScale() float64 {
	return webBaseFontSize(h.config, h.elem.Font) / 16
}

// cssPx is a CSS length in the layout pixels of this reader.
func (h *headlessBrowser) cssPx(css float64) int32 {
	return int32(math.Round(css * h.cssScale()))
}

// inlineChipWidth is the painted width of a run's inline box in layout pixels:
// its words plus the chip room before and after them.
func inlineChipWidth(run webRunPos) int32 {
	if run.Font == nil {
		return 0
	}
	w, _, err := run.Font.SizeUTF8(run.Text)
	if err != nil {
		return 0
	}
	return int32(w) + run.ChipLead + run.ChipTrail
}

// inlineColorBox is the bounding box of every pixel within tolerance of c, in
// page coordinates. A chip's surface is the only thing painted in that colour,
// so the box is the box the reader drew.
func inlineColorBox(img *image.NRGBA, c color.NRGBA, tolerance int) (sdl.Rect, bool) {
	b := img.Bounds()
	return inlineColorBoxIn(img, sdl.Rect{X: int32(b.Min.X), Y: int32(b.Min.Y), W: int32(b.Dx()), H: int32(b.Dy())}, c, tolerance)
}

// inlineColorBoxIn is inlineColorBox inside one region. A page can paint the
// same blend twice — a translucent fill and an antialiased glyph's soft edge
// can come out to the same colour — so a caller that knows the box it means
// reads only that box.
func inlineColorBoxIn(img *image.NRGBA, within sdl.Rect, c color.NRGBA, tolerance int) (sdl.Rect, bool) {
	minX, minY := int32(1<<30-1), int32(1<<30-1)
	maxX, maxY := int32(-1), int32(-1)
	b := img.Bounds()
	x0, y0 := max(int(within.X), b.Min.X), max(int(within.Y), b.Min.Y)
	x1, y1 := min(int(within.X+within.W), b.Max.X), min(int(within.Y+within.H), b.Max.Y)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			px := img.NRGBAAt(x, y)
			if abs(int(px.R)-int(c.R)) > tolerance || abs(int(px.G)-int(c.G)) > tolerance || abs(int(px.B)-int(c.B)) > tolerance {
				continue
			}
			xi, yi := int32(x), int32(y)
			minX, minY = min(minX, xi), min(minY, yi)
			maxX, maxY = max(maxX, xi), max(maxY, yi)
		}
	}
	if maxX < minX || maxY < minY {
		return sdl.Rect{}, false
	}
	return sdl.Rect{X: minX, Y: minY, W: maxX - minX + 1, H: maxY - minY + 1}, true
}

// TestInlineBlockDeclaredSizeSizesTheBox renders an 80x40 tile whose label is
// two letters: the painted surface must be the declared 80x40 (not the label's
// width), the label must sit in the middle of it, and the text after the box
// must start at its right edge.
func TestInlineBlockDeclaredSizeSizesTheBox(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		.tile{display:inline-block;width:80px;height:40px;background:#2b6cb0;color:#fff;text-align:center}
	</style><div><span class="tile">AB</span><span class="tail">tail</span></div>`
	_, layout := h.load("inline-block-size", html)

	label := headlessPlacedRuns(layout, "AB")
	if len(label) == 0 {
		t.Fatalf("the tile's label was not laid out")
	}
	tile := label[0]
	if tile.Chip == nil {
		t.Fatalf("the tile painted no inline box")
	}
	boxW, boxH := h.cssPx(80), h.cssPx(40)
	if got := inlineChipWidth(tile.webRunPos); got < boxW-3 || got > boxW+3 {
		t.Fatalf("declared width 80px laid the tile %dpx wide, want %d", got, boxW)
	}
	// The declared height is the box's, so the pads round the label out to it.
	if got := tile.Chip.padT + tile.Chip.padB + int32(tile.Font.Height()); got < boxH-5 || got > boxH+5 {
		t.Fatalf("declared height 40px made the box %dpx tall, want %d", got, boxH)
	}

	// The label is centred in the box, not pushed to its left edge.
	runW, _, err := tile.Font.SizeUTF8(tile.Text)
	if err != nil {
		t.Fatalf("measure the label: %v", err)
	}
	left := tile.X - tile.ChipLead
	boxCentre := left + boxW/2
	labelCentre := tile.X + int32(runW)/2
	if d := abs64(int64(labelCentre - boxCentre)); d > 5 {
		t.Fatalf("text-align:center left the label %dpx off the box centre (label %d, box %d)", d, labelCentre, boxCentre)
	}

	// What follows starts where the box ends, not where the label did.
	tail := headlessPlacedRuns(layout, "tail")
	if len(tail) == 0 {
		t.Fatalf("the run after the tile was dropped")
	}
	right := left + boxW
	if d := abs64(int64(tail[0].X - (right + tail[0].SpaceBefore))); d > 3 {
		t.Fatalf("the text after an 80px tile started %dpx away from its right edge %d", d, right)
	}

	// And the surface is really painted at that size.
	raster := h.rasterize("inline-block-size")
	box, ok := inlineColorBox(raster, color.NRGBA{R: 0x2b, G: 0x6c, B: 0xb0, A: 255}, 8)
	if !ok {
		t.Fatalf("the tile's background was not painted")
	}
	if box.W < boxW-3 || box.W > boxW+3 {
		t.Fatalf("the painted tile is %dpx wide, want %d", box.W, boxW)
	}
	if box.H < boxH-5 || box.H > boxH+5 {
		t.Fatalf("the painted tile is %dpx tall, want %d", box.H, boxH)
	}
}

// TestInlineBlockButtonInWrappingRow is the Wikipedia search row: a 73%
// inline-block field beside a 56px nowrap icon button whose label is one
// narrow glyph. The field takes 73% of the row (not 73% of its own width),
// and the button keeps its declared box instead of being dropped at the
// line's nowrap edge.
func TestInlineBlockButtonInWrappingRow(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		.search{width:600px;margin:0 auto;text-align:center}
		.field{display:inline-block;width:73%;background:#c8c8c8;color:#000;text-align:left}
		.go{display:inline-block;box-sizing:border-box;width:56px;height:44px;padding:0 16px;border:1px solid #3366cc;background:#3366cc;color:#fff;white-space:nowrap;text-align:center;font-size:16px;line-height:1}
	</style><div class="search"><div class="field">Tap</div><button class="go">x</button></div>`
	_, layout := h.load("inline-block-flex-button", html)

	button := headlessPlacedRuns(layout, "x")
	if len(button) == 0 {
		t.Fatalf("the sized button in the inline-block row was not laid out")
	}
	if button[0].Chip == nil {
		t.Fatalf("the sized button painted no inline box")
	}
	boxW, boxH := h.cssPx(56), h.cssPx(44)
	if got := inlineChipWidth(button[0].webRunPos); got < boxW-4 || got > boxW+4 {
		t.Fatalf("the 56px button laid out %dpx wide, want %d", got, boxW)
	}

	raster := h.rasterize("inline-block-flex-button")
	fieldBox, ok := inlineColorBox(raster, color.NRGBA{R: 0xc8, G: 0xc8, B: 0xc8, A: 255}, 6)
	if !ok {
		t.Fatalf("the 73%% field's background was not painted")
	}
	wantField := h.cssPx(600 * 0.73)
	if fieldBox.W < wantField-6 || fieldBox.W > wantField+6 {
		t.Fatalf("the 73%% field painted %dpx wide, want %d (73%% of its row, not 73%% of itself)", fieldBox.W, wantField)
	}
	buttonBox, ok := inlineColorBox(raster, color.NRGBA{R: 0x33, G: 0x66, B: 0xcc, A: 255}, 8)
	if !ok {
		t.Fatalf("the button's background was not painted")
	}
	if buttonBox.W < boxW-4 || buttonBox.W > boxW+4 {
		t.Fatalf("the painted button is %dpx wide, want %d", buttonBox.W, boxW)
	}
	if buttonBox.H < boxH-6 || buttonBox.H > boxH+6 {
		t.Fatalf("the painted button is %dpx tall, want %d", buttonBox.H, boxH)
	}
	if buttonBox.X < fieldBox.X+fieldBox.W-2 {
		t.Fatalf("the button (x=%d) overlaps the field ending at %d", buttonBox.X, fieldBox.X+fieldBox.W)
	}
}

// TestInlineBlockSizingForms covers the other ways a page states an inline
// box's width: box-sizing, padding, a percentage, min-width and max-width. A
// box without any of them still hugs its label.
func TestInlineBlockSizingForms(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		div{margin:0 0 8px 0}
		.pad{display:inline-block;width:60px;padding:0 10px;background:#2f855a;color:#fff}
		.bb{display:inline-block;box-sizing:border-box;width:80px;padding:0 10px;background:#dd6b20;color:#fff}
		.half{display:inline-block;width:50%;background:#805ad5;color:#fff}
		.min{display:inline-block;min-width:140px;background:#4a5568;color:#fff}
		.max{display:inline-block;width:400px;max-width:120px;background:#b7791f;color:#fff}
		.hug{display:inline-block;background:#c53030;color:#fff}
	</style>
	<div><span class="pad">a</span></div>
	<div><span class="bb">b</span></div>
	<div><span class="half">c</span></div>
	<div><span class="min">d</span></div>
	<div><span class="max">e</span></div>
	<div><span class="hug">f</span></div>`
	_, layout := h.load("inline-block-forms", html)

	each := func(text string) webRunPos {
		t.Helper()
		runs := headlessPlacedRuns(layout, text)
		if len(runs) == 0 {
			t.Fatalf("the %q box was not laid out", text)
		}
		if runs[0].Chip == nil {
			t.Fatalf("the %q box painted no inline box", text)
		}
		return runs[0].webRunPos
	}
	near := func(got, want int32, label string) {
		t.Helper()
		if d := abs64(int64(got - want)); d > 4 {
			t.Fatalf("%s: laid out %dpx wide, want %d", label, got, want)
		}
	}

	// content-box: the declared 60px is the content, and the 10px padding
	// either side stands outside it.
	near(inlineChipWidth(each("a")), h.cssPx(80), "width:60px with 10px padding (content-box)")
	// border-box: the declared 80px already holds that padding.
	near(inlineChipWidth(each("b")), h.cssPx(80), "width:80px with 10px padding (border-box)")

	half := each("c")
	near(inlineChipWidth(half), half.BoxWidth/2, "width:50%")

	near(inlineChipWidth(each("d")), h.cssPx(140), "min-width:140px")
	// The 400px width is capped by the 120px maximum.
	if got := inlineChipWidth(each("e")); got > h.cssPx(120)+4 {
		t.Fatalf("max-width:120px let the box grow to %dpx", got)
	}

	// The control: no width of its own, so the box is the label and nothing more.
	hug := each("f")
	hugLabel, _, err := hug.Font.SizeUTF8(hug.Text)
	if err != nil {
		t.Fatalf("measure the label: %v", err)
	}
	if got := inlineChipWidth(hug); got > int32(hugLabel)+8 {
		t.Fatalf("a box with no declared width grew to %dpx round a %dpx label", got, hugLabel)
	}
}
