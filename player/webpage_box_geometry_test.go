package main

// webpage_box_geometry_test.go — Chrome's box model in the reader.
//
// Two rules the engine has to get right, read from the geometry it lays out and
// from the pixels it paints:
//
//   - Content-box sizing is the default: a `width:40px; border:4px` box takes
//     48 CSS px, because the border is drawn outside the declared width.
//   - An explicit height is the box's own: a `height:30px` box paints 30 CSS px
//     tall instead of being rounded up to the nearest whole text row.
//
// Both are checked at every zoom step the reader offers, on a float, on a block
// in the flow and on a borderless box, because the row grid and the border pass
// are shared.

import (
	"fmt"
	"image"
	"image/color"

	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// geometryHTML is a float and an in-flow block, each 40x30 CSS px of content
// with a 4px border — Chrome gives each a 48x38 CSS px border box — plus a
// borderless box whose own height is the 30 CSS px it declares. The lead line
// keeps the boxes off the page's top edge, where a border drawn outside the
// content would be cut off by the canvas rather than by the page.
const geometryHTML = `<style>
	body{margin:0;font-size:16px;background:#ffffff}
	.lead{margin:0;color:#000}
	.fl{float:left;width:40px;height:30px;border:4px solid #003366;background:#99ccff;color:#000}
	.blk{width:40px;height:30px;border:4px solid #b91c1c;background:#ffd1d1;color:#000}
	.tall{width:40px;height:30px;background:#c7f0c7;color:#000}
	.after{clear:both;height:4px}
</style>
<p class="lead">Lead</p>
<div class="fl">F</div>
<div class="blk">B</div>
<div class="tall">T</div>
<div class="after"></div>`

// TestChromeBoxGeometryIsContentBox proves the two Chrome rules from the
// engine's own output, at every zoom step the reader supports.
func TestChromeBoxGeometryIsContentBox(t *testing.T) {
	for i := range browserZoomSteps {
		i := i
		t.Run(fmt.Sprintf("zoom-%d", i), func(t *testing.T) {
			h := newHeadlessBrowser(t)
			oldZoom := browserZoomIndex
			browserZoomIndex = i
			t.Cleanup(func() { browserZoomIndex = oldZoom })

			name := fmt.Sprintf("box-geometry-%d", i)
			_, layout := h.load(name, geometryHTML)
			// Layout pixels per CSS pixel: the body size the page is measured
			// at, times the reader's own zoom step.
			scale := h.cssScale() * browserZoomScale()
			if scale <= 0 {
				t.Fatalf("no scale for zoom step %d", i)
			}
			// One layout pixel of slack per measured value: each edge is
			// rounded to a whole pixel on its own.
			within := 2.0

			// The float's layer box is the border box Chrome gives it.
			_, layer := h.floatTextRect(layout, "F")
			if layer < 0 || layer >= len(layout.Floats) {
				t.Fatalf("the float has no layer (layer=%d of %d)", layer, len(layout.Floats))
			}
			f := layout.Floats[layer]
			if !near(float64(f.W), 48*scale, within) {
				t.Fatalf("float border box is %d layout px (%.2f CSS), want 48 CSS (40 content + 2x4 border)", f.W, float64(f.W)/scale)
			}
			if !near(float64(f.H), 38*scale, within) {
				t.Fatalf("float border box is %d layout px (%.2f CSS), want 38 CSS (30 content + 2x4 border)", f.H, float64(f.H)/scale)
			}

			// The block in the flow: its border is one stroke rect on the
			// border box, at the page level, starting where the float ends.
			found := false
			for _, r := range layout.Rects {
				if !r.Stroke || r.Color.R != 0xb9 || r.Color.G != 0x1c || r.Color.B != 0x1c {
					continue
				}
				found = true
				if !near(float64(r.Rect.W), 48*scale, within) {
					t.Fatalf("block border box is %d layout px (%.2f CSS), want 48 CSS", r.Rect.W, float64(r.Rect.W)/scale)
				}
				if !near(float64(r.Rect.H), 38*scale, within) {
					t.Fatalf("block border box is %d layout px (%.2f CSS), want 38 CSS", r.Rect.H, float64(r.Rect.H)/scale)
				}
			}
			if !found {
				t.Fatalf("the block's border was not laid out")
			}

			img := h.rasterize(name)

			// The painted pixels agree with the rects: the stroke's bounding box
			// is the border box, so the border sits outside the 40px of content,
			// and it is drawn at its declared 4 CSS px.
			for _, c := range []struct {
				name string
				rgb  color.NRGBA
			}{
				{"float", color.NRGBA{R: 0x00, G: 0x33, B: 0x66, A: 255}},
				{"block", color.NRGBA{R: 0xb9, G: 0x1c, B: 0x1c, A: 255}},
			} {
				box, ok := inlineColorBox(img, c.rgb, 6)
				if !ok {
					t.Fatalf("%s: nothing was painted in the border colour", c.name)
				}
				if !near(float64(box.W), 48*scale, within) {
					t.Fatalf("%s border painted %d layout px (%.2f CSS) wide, want 48 CSS (box %+v)", c.name, box.W, float64(box.W)/scale, box)
				}
				if !near(float64(box.H), 38*scale, within) {
					t.Fatalf("%s border painted %d layout px (%.2f CSS) tall, want 38 CSS (box %+v)", c.name, box.H, float64(box.H)/scale, box)
				}
				thick := ringThickness(img, box, c.rgb)
				if !near(float64(thick), 4*scale, within) {
					t.Fatalf("%s border is %d layout px (%.2f CSS) thick, want 4 CSS", c.name, thick, float64(thick)/scale)
				}
				if !near(float64(box.W-2*thick), 40*scale, within) {
					t.Fatalf("%s content box is %d layout px (%.2f CSS) wide, want 40 CSS", c.name, box.W-2*thick, float64(box.W-2*thick)/scale)
				}
				if !near(float64(box.H-2*thick), 30*scale, within) {
					t.Fatalf("%s content box is %d layout px (%.2f CSS) tall, want 30 CSS", c.name, box.H-2*thick, float64(box.H-2*thick)/scale)
				}
			}

			// The borderless box paints exactly the height it declares — 30 CSS
			// px, not the whole text row the flow rounds it up to.
			tall, ok := inlineColorBox(img, color.NRGBA{R: 0xc7, G: 0xf0, B: 0xc7, A: 255}, 6)
			if !ok {
				t.Fatalf("the declared-height box was not painted")
			}
			if !near(float64(tall.W), 40*scale, within) {
				t.Fatalf("declared-height box is %d layout px (%.2f CSS) wide, want 40 CSS", tall.W, float64(tall.W)/scale)
			}
			if !near(float64(tall.H), 30*scale, within) {
				t.Fatalf("declared-height box painted %d layout px (%.2f CSS) tall, want 30 CSS, not a whole text row", tall.H, float64(tall.H)/scale)
			}
		})
	}
}

// verticalHTML opens the page with a padded, bordered card: the first thing in
// the flow, so its top border and padding have to live inside the page rather
// than hang above its edge. The card has no margin, so the block after it must
// start exactly at the card's border box foot.
const verticalHTML = `<style>
	body{margin:0;font-size:16px;background:#ffffff}
	.card{margin:0;padding-top:12px;padding-bottom:10px;border-top:4px solid #1d4ed8;border-bottom:3px solid #1d4ed8;background:#dbeafe;color:#000}
	.next{margin:0;padding:0;background:#fee2e2;color:#000}
</style>
<div class="card">Card</div>
<div class="next">Next</div>`

// TestChromeVerticalFlowUsesTheBorderBox proves Chrome's vertical flow from the
// engine's own output at every zoom step: a block that opens the page starts at
// the page's edge with its top border and padding visible inside it, and the
// block after it starts at that box's foot (its whole border box), not at the
// nearest text row below the last line. Every measurement is a run of painted
// pixels down the middle of the card, so the check reads the frame itself.
func TestChromeVerticalFlowUsesTheBorderBox(t *testing.T) {
	const (
		borderTop = 4.0  // CSS px
		padTop    = 12.0 // CSS px
		padBot    = 10.0 // CSS px
		borderBot = 3.0  // CSS px
	)
	borderInk := color.NRGBA{R: 0x1d, G: 0x4e, B: 0xd8, A: 255}
	fillInk := color.NRGBA{R: 0xdb, G: 0xea, B: 0xfe, A: 255}
	nextInk := color.NRGBA{R: 0xfe, G: 0xe2, B: 0xe2, A: 255}
	for i := range browserZoomSteps {
		i := i
		t.Run(fmt.Sprintf("zoom-%d", i), func(t *testing.T) {
			h := newHeadlessBrowser(t)
			oldZoom := browserZoomIndex
			browserZoomIndex = i
			t.Cleanup(func() { browserZoomIndex = oldZoom })

			name := fmt.Sprintf("vertical-flow-%d", i)
			_, layout := h.load(name, verticalHTML)
			scale := h.cssScale() * browserZoomScale()
			if scale <= 0 {
				t.Fatalf("no scale for zoom step %d", i)
			}
			within := 2.0

			img := h.rasterize(name)
			x := int32(img.Bounds().Dx()) / 2
			// The card's top border starts at the page's own edge (y 0) and runs
			// 4 CSS px down: the page's first box no longer hangs its border
			// above the page, where the canvas cut it off.
			topThick := colourRun(img, x, 0, borderInk, 6)
			if !near(float64(topThick), borderTop*scale, within) {
				t.Fatalf("the card's top border paints %d layout px (%.2f CSS) at the page's edge, want %.0f CSS: it is missing or cut off above the page",
					topThick, float64(topThick)/scale, borderTop)
			}
			// The fill begins at the border's inner edge and runs through the
			// whole 12 CSS px of padding before the text row and the 10 px below
			// it: both insets are inside the page.
			fillH := colourRun(img, x, topThick, fillInk, 6)
			if want := (padTop+padBot)*scale + float64(layout.RowH); !near(float64(fillH), want, within) {
				t.Fatalf("the card's fill is %d layout px (%.2f CSS) tall, want %.0f CSS of padding plus one %d px row (%.0f CSS total)",
					fillH, float64(fillH)/scale, padTop+padBot, layout.RowH, want/scale)
			}
			// The text sits below border and padding: 16 CSS px into the page.
			textTop := headlessRowY(layout, "Card")
			if !near(float64(textTop), (borderTop+padTop)*scale, 6) {
				t.Fatalf("the card's text row starts at y=%d (%.2f CSS), want %.0f CSS (4 border + 12 padding)",
					textTop, float64(textTop)/scale, borderTop+padTop)
			}
			// The bottom border is 3 CSS px, its own declared width.
			botThick := colourRun(img, x, topThick+fillH, borderInk, 6)
			if !near(float64(botThick), borderBot*scale, within) {
				t.Fatalf("the card's bottom border paints %d layout px (%.2f CSS), want %.0f CSS",
					botThick, float64(botThick)/scale, borderBot)
			}
			// The next block starts at the card's border box foot, and its text
			// row is its own box top: the flow advanced by the whole border box,
			// padding and borders included, not to the next text row.
			foot := topThick + fillH + botThick
			if run := colourRun(img, x, foot, nextInk, 6); run <= 0 {
				t.Fatalf("the block after the card does not start at the card's border box foot (y=%d, %.2f CSS)", foot, float64(foot)/scale)
			}
			nextTextTop := headlessRowY(layout, "Next")
			if !near(float64(nextTextTop), float64(foot), within) {
				t.Fatalf("the next block's text row starts at y=%d (%.2f CSS), want the card's border box foot at y=%d",
					nextTextTop, float64(nextTextTop)/scale, foot)
			}
		})
	}
}

// colourRun counts the rows of one column from y down that are c, within
// tolerance per channel.
func colourRun(img *image.NRGBA, x, y int32, c color.NRGBA, tolerance int) int32 {
	n := int32(0)
	for y+n < int32(img.Bounds().Dy()) {
		px := img.NRGBAAt(int(x), int(y+n))
		if abs(int(px.R)-int(c.R)) > tolerance || abs(int(px.G)-int(c.G)) > tolerance || abs(int(px.B)-int(c.B)) > tolerance {
			break
		}
		n++
	}
	return n
}

// headlessRowY is the layout-local Y of the row a block's text starts on.
func headlessRowY(layout *webLayout, text string) int32 {
	if layout == nil {
		return -1
	}
	for _, row := range layout.Rows {
		for _, run := range row.Runs {
			if strings.HasPrefix(run.Text, text) {
				return row.Y
			}
		}
	}
	return -1
}

// near reports whether got is within tolerance of want.
func near(got, want, tolerance float64) bool {
	d := got - want
	return d >= -tolerance && d <= tolerance
}

// ringThickness is how far the border colour runs inward from the ring's top
// edge, down the middle of its width.
func ringThickness(img *image.NRGBA, box sdl.Rect, rgb color.NRGBA) int32 {
	x := box.X + box.W/2
	thick := int32(0)
	for y := box.Y; y < box.Y+box.H; y++ {
		px := img.NRGBAAt(int(x), int(y))
		if abs(int(px.R)-int(rgb.R)) > 6 || abs(int(px.G)-int(rgb.G)) > 6 || abs(int(px.B)-int(rgb.B)) > 6 {
			break
		}
		thick++
	}
	return thick
}
