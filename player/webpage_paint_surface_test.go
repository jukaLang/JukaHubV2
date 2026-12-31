package main

import (
	"image"
	"image/color"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// pageOriginX is where the headless page's left edge sits on the surface:
// paintPage draws the page rect at X 7, while layout rects are page-local.
const pageOriginX = 7

// TestOpacityGroupFadesBoxSurfaces renders one known backdrop — a table cell
// filled #ffcc00 — and paints a chip on it three ways: opaque (the control),
// inside one `opacity:.5` group and inside two nested groups. The painted
// pixels must be the real blends over the cell (not over the white paper) and
// the nested group must multiply, while an opaque neighbour keeps its own
// colour. A block box's own fill and a border stroke fade the same way, with
// the label ink still fading toward the box's fill as it always has.
func TestOpacityGroupFadesBoxSurfaces(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		table{border-collapse:collapse}
		td{padding:10px;background:#ffcc00}
		.fade{opacity:.5}
		.nested{opacity:.5}
		.pill{display:inline-block;width:60px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;background:#003366;color:#fde68a}
		.ruled{float:left;width:40px;height:30px;border:4px solid #1a202c;color:#000000}
		.fl{float:left;width:120px;height:40px;background:#003366;color:#ffffff}
		.solid{float:left;width:120px;height:40px;background:#1f4e79;color:#ffffff}
	</style>
	<table><tr><td>
	<span class="pill">aa</span>
	<div class="fade"><span class="pill">aa</span></div>
	<div class="fade"><div class="nested"><span class="pill">aa</span></div></div>
	</td></tr></table>
	<div class="fade"><div class="ruled">B</div></div>
	<div class="fade"><div class="fl">F</div></div>
	<div class="solid">S</div>`
	doc, layout := h.load("paint-opacity-surfaces", html)
	if doc == nil || len(layout.Rows) == 0 {
		t.Fatalf("the page laid out no rows")
	}

	img := h.rasterize("paint-opacity-surfaces")
	cell, ok := inlineColorBox(img, color.NRGBA{R: 0xff, G: 0xcc, B: 0x00, A: 255}, 6)
	if !ok {
		t.Fatalf("the cell backdrop was not painted")
	}
	if cell.W < h.cssPx(120) {
		t.Fatalf("the cell backdrop painted %dpx wide, want at least %dpx", cell.W, h.cssPx(120))
	}

	// #003366 over #ffcc00: opaque, half and a quarter.
	full := sdl.Color{R: 0x00, G: 0x33, B: 0x66, A: 255}
	half := sdl.Color{R: 0x7f, G: 0x7f, B: 0x33, A: 255}
	quarter := sdl.Color{R: 0xbf, G: 0xa6, B: 0x1a, A: 255}
	requireBlend(t, img, cell, full, 3, "opaque chip")
	requireBlend(t, img, cell, half, 6, "chip in opacity:.5")
	requireBlend(t, img, cell, quarter, 6, "chip in nested opacity")

	// A border stroke is a surface too: #1a202c at half over the paper. The
	// stroke is a ring on the float's own box — a border is not a filled box,
	// in Chrome or here — so the check reads the ring's corner and requires
	// the box's middle to still be the paper the float is drawn on.
	_, ruledLayer := h.floatTextRect(layout, "B")
	if ruledLayer < 0 || ruledLayer >= len(layout.Floats) {
		t.Fatalf("the bordered float has no layer (layer=%d of %d)", ruledLayer, len(layout.Floats))
	}
	ruled := layout.Floats[ruledLayer]
	ruleBox := sdl.Rect{X: ruled.X + pageOriginX, Y: ruled.Y, W: ruled.W, H: ruled.H}
	rule := sdl.Color{R: 0x8c, G: 0x8f, B: 0x95, A: 255}
	ring, ok := inlineColorBox(img, color.NRGBA{R: rule.R, G: rule.G, B: rule.B, A: 255}, 8)
	if !ok {
		t.Fatalf("border in opacity:.5: no faded stroke was painted")
	}
	requireEdges(t, ruleBox, ring, "border in opacity:.5")
	checkPixel(t, img, sdl.Rect{X: ring.X + 1, Y: ring.Y + 1, W: 1, H: 1}, rule, 8, "border in opacity:.5")
	if mid := headlessPixelAt(img, ring.X+ring.W/2, ring.Y+ring.H/2); !headlessNear(mid, sdl.Color{R: 0xff, G: 0xff, B: 0xff, A: 255}, 8) {
		t.Fatalf("border in opacity:.5 filled its box: the middle of %+v is (%d,%d,%d), want the paper", ring, mid.R, mid.G, mid.B)
	}

	// A block box's own fill fades over the paper: #003366 at half is
	// (128,153,178), and its opaque twin is the exact colour the page asked
	// for, so the alpha is the group's and not a blanket fade.
	// The fill is read inside the float's own box: the solid float's white
	// "S" antialiases to the same blend as a translucent #003366 over the
	// paper, so a page-wide search would take in that glyph's edge and call
	// the fill wider than the float.
	_, floatLayer := h.floatTextRect(layout, "F")
	if floatLayer < 0 || floatLayer >= len(layout.Floats) {
		t.Fatalf("the translucent float has no layer (layer=%d of %d)", floatLayer, len(layout.Floats))
	}
	ff := layout.Floats[floatLayer]
	fillRegion := sdl.Rect{X: ff.X + pageOriginX, Y: ff.Y, W: ff.W, H: ff.H}
	floated, ok := inlineColorBoxIn(img, fillRegion, color.NRGBA{R: 0x80, G: 0x99, B: 0xb2, A: 255}, 6)
	if !ok {
		t.Fatalf("the translucent float's own fill was not painted at half over the paper")
	}
	if floated.W < h.cssPx(120)-2 || floated.W > h.cssPx(120)+2 {
		t.Fatalf("the translucent float's fill is %dpx wide, want %d", floated.W, h.cssPx(120))
	}
	solid, ok := inlineColorBox(img, color.NRGBA{R: 0x1f, G: 0x4e, B: 0x79, A: 255}, 3)
	if !ok {
		t.Fatalf("the opaque float's fill was not painted at its own colour")
	}
	checkPixel(t, img, solid, sdl.Color{R: 0x1f, G: 0x4e, B: 0x79, A: 255}, 3, "opaque float")

	// The label ink inside a translucent chip still fades, and stays inside
	// the chip's edge.
	ink, ok := inlineColorBox(img, color.NRGBA{R: 0x7c, G: 0x8c, B: 0x4f, A: 255}, 8)
	if !ok {
		t.Fatalf("the translucent chip's label ink did not fade toward its fill")
	}
	if ink.X < cell.X || ink.X+ink.W > cell.X+cell.W+1 {
		t.Fatalf("the faded ink %+v is not over the cell %+v", ink, cell)
	}
}

// requireBlend reads the middle of the first painted run of want inside the
// backdrop and requires the pixel there to be that blend. The bbox proves the
// blend was painted, and the middle pixel proves what it is.
func requireBlend(t *testing.T, img *image.NRGBA, within sdl.Rect, want sdl.Color, tolerance int, label string) sdl.Rect {
	t.Helper()
	box, ok := inlineColorBox(img, color.NRGBA{R: want.R, G: want.G, B: want.B, A: 255}, tolerance)
	if !ok {
		t.Fatalf("%s: no pixels of (%d,%d,%d) were painted", label, want.R, want.G, want.B)
	}
	if box.X < within.X-2 || box.X+box.W > within.X+within.W+2 {
		t.Fatalf("%s painted %+v, outside its backdrop %+v", label, box, within)
	}
	checkPixel(t, img, box, want, tolerance, label)
	return box
}

// checkPixel requires the middle of a painted box to be a given colour.
func checkPixel(t *testing.T, img *image.NRGBA, r sdl.Rect, want sdl.Color, tolerance int, label string) {
	t.Helper()
	got := headlessPixelAt(img, r.X+r.W/2, r.Y+r.H/2)
	if !headlessNear(got, want, tolerance) {
		t.Fatalf("%s painted (%d,%d,%d) at the middle of %+v, want (%d,%d,%d)", label, got.R, got.G, got.B, r, want.R, want.G, want.B)
	}
}

// TestFloatSurfaceMatchesItsBox: a float paints its background and border on
// its layout box, all four edges within a pixel, with a radius and a declared
// width — while an identical static box keeps the wider surface the reader has
// always drawn for a box in the flow.
func TestFloatSurfaceMatchesItsBox(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		.fl{float:left;width:110px;height:50px;background:#4a5568;border:3px solid #1a202c;border-radius:8px;color:#ffffff}
		.plain{width:110px;height:50px;background:#805ad5;border:3px solid #2f855a;border-radius:8px;color:#ffffff}
	</style>
	<div class="fl">F</div>
	<div class="plain">S</div>`
	_, layout := h.load("paint-float-surface", html)

	_, layer := h.floatTextRect(layout, "F")
	if layer < 0 || layer >= len(layout.Floats) {
		t.Fatalf("the float has no layer (layer=%d of %d)", layer, len(layout.Floats))
	}
	f := layout.Floats[layer]
	if f.W <= 0 || f.H <= 0 {
		t.Fatalf("the float has no layout box: %+v", sdl.Rect{X: f.X, Y: f.Y, W: f.W, H: f.H})
	}

	img := h.rasterize("paint-float-surface")
	// The float's own fill and its border ring both land on the layout box.
	box := sdl.Rect{X: f.X + pageOriginX, Y: f.Y, W: f.W, H: f.H}
	// The ring is the float's outer edge, so its painted bbox is the layout box.
	ring, ok := inlineColorBox(img, color.NRGBA{R: 0x1a, G: 0x20, B: 0x2c, A: 255}, 4)
	if !ok {
		t.Fatalf("the float's border was not painted")
	}
	requireEdges(t, box, ring, "float border ring")
	// The fill starts at the inner edge of that border and ends at the box's,
	// so it is the layout box inset by the border on every side.
	fill, ok := inlineColorBox(img, color.NRGBA{R: 0x4a, G: 0x55, B: 0x68, A: 255}, 4)
	if !ok {
		t.Fatalf("the float's background was not painted")
	}
	for _, c := range []struct {
		name    string
		inset   int32
		want    int32
		topEdge bool
	}{
		{"left", fill.X - box.X, 1, true},
		{"top", fill.Y - box.Y, 1, true},
		{"right", box.X + box.W - (fill.X + fill.W), 1, true},
		{"bottom", box.Y + box.H - (fill.Y + fill.H), 1, true},
	} {
		if c.inset < 1 || c.inset > 7 {
			t.Fatalf("float background: %s is %dpx inside the layout box (%+v vs %+v)", c.name, c.inset, fill, box)
		}
	}
	if fill.X < ring.X || fill.Y < ring.Y || fill.X+fill.W > ring.X+ring.W || fill.Y+fill.H > ring.Y+ring.H {
		t.Fatalf("the float's fill %+v is not inside its border ring %+v", fill, ring)
	}

	// The control: a static box is Chrome's content box too — 110px of content
	// with a 3px border drawn outside it, so its border box is 116 CSS px.
	static, ok := inlineColorBox(img, color.NRGBA{R: 0x2f, G: 0x85, B: 0x5a, A: 255}, 4)
	if !ok {
		t.Fatalf("the static control box's border was not painted")
	}
	if want := h.cssPx(110) + 2*h.cssPx(3); abs64(int64(static.W-want)) > 2 {
		t.Fatalf("the static control's border box is %dpx wide, want %dpx (110px of content + 2x3px border): static boxes changed", static.W, want)
	}
	if ring.W < static.W-2 || ring.W > static.W+2 {
		t.Fatalf("the float's border box is %dpx wide, the static control's %dpx: the float surface no longer matches the box the reader draws", ring.W, static.W)
	}
}

// requireEdges holds a painted rect to a layout box on all four edges.
func requireEdges(t *testing.T, box, painted sdl.Rect, label string) {
	t.Helper()
	for _, c := range []struct {
		name string
		got  int32
		want int32
	}{
		{"left", painted.X, box.X},
		{"top", painted.Y, box.Y},
		{"right", painted.X + painted.W, box.X + box.W},
		{"bottom", painted.Y + painted.H, box.Y + box.H},
	} {
		if d := c.got - c.want; d < -1 || d > 1 {
			t.Fatalf("%s: %s edge at %d, layout box at %d (%+v vs %+v)", label, c.name, c.got, c.want, painted, box)
		}
	}
}
