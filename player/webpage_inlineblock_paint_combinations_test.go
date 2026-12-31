package main

// webpage_inlineblock_paint_combinations_test.go — a sized inline box keeps its
// declared outer width when it is painted through the shared chip path inside
// the features pages combine it with.
//
// The declared-width work sized boxes in an ordinary line. These fixtures put
// the same box where real pages put a truncated pill or badge: a rounded box, a
// translucent group, a stack of overlapping layers, beside a float, in a pinned
// bar and in a table cell. Each one asserts the box's declared outer geometry,
// that the clipped label stays inside it, where the following inline content
// starts, and that the surrounding feature's own geometry survives — with a
// control whose label fits so the trimming cannot leak.

import (
	"image/color"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// placedLayerRun is a placed run with the page coordinates it paints at: the
// flow, or the float, positioned layer or pinned copy that holds it.
type placedLayerRun struct {
	run   webRunPos
	x, y  int32
	layer int // -1 for the flow, else the index in layout.Floats
}

// placedRunsWith is every run whose text starts with prefix, in the flow and
// then in each layer, in paint order.
func placedRunsWith(layout *webLayout, prefix string) []placedLayerRun {
	var runs []placedLayerRun
	match := func(run webRunPos) bool {
		return run.Font != nil && strings.HasPrefix(run.Text, prefix)
	}
	for _, row := range layout.Rows {
		for _, run := range row.Runs {
			if match(run) {
				runs = append(runs, placedLayerRun{run: run, x: run.X, y: row.Y, layer: -1})
			}
		}
	}
	for i, f := range layout.Floats {
		for _, row := range f.Rows {
			for _, run := range row.Runs {
				if match(run) {
					runs = append(runs, placedLayerRun{run: run, x: f.X + run.X, y: f.Y + row.Y, layer: i})
				}
			}
		}
	}
	return runs
}

// placedRunWith is the first of placedRunsWith.
func placedRunWith(layout *webLayout, prefix string) (placedLayerRun, bool) {
	runs := placedRunsWith(layout, prefix)
	if len(runs) == 0 {
		return placedLayerRun{}, false
	}
	return runs[0], true
}

// placedRunInLayer is the first run of prefix painted from one layer or, with
// layer -1, from the flow.
func placedRunInLayer(layout *webLayout, layer int, prefix string) (placedLayerRun, bool) {
	for _, run := range placedRunsWith(layout, prefix) {
		if run.layer == layer {
			return run, true
		}
	}
	return placedLayerRun{}, false
}

// declaredBoxRight is the page x of a sized box's declared right edge.
func declaredBoxRight(p placedLayerRun, boxW int32) int32 {
	return p.x - p.run.ChipLead + boxW
}

// requireDeclaredBox checks the parts of the declared-width contract a fixture
// can see in the layout: the box is its declared width, its label fits inside
// it, and the run after it starts at its declared edge.
func requireDeclaredBox(t *testing.T, layout *webLayout, prefix, after string, boxW int32, label string) placedLayerRun {
	t.Helper()
	box, ok := placedRunWith(layout, prefix)
	if !ok {
		t.Fatalf("%s: the box's label was not placed", label)
	}
	if box.run.Chip == nil {
		t.Fatalf("%s: the box painted no inline box", label)
	}
	if got := inlineChipWidth(box.run); got < boxW-3 || got > boxW+3 {
		t.Fatalf("%s: the box laid out %dpx wide, want %d", label, got, boxW)
	}
	if got := inlineTextWidth(box.run); got > boxW-2 {
		t.Fatalf("%s: the label is %dpx wide in a %dpx box", label, got, boxW)
	}
	next, ok := placedRunWith(layout, after)
	if !ok {
		t.Fatalf("%s: the run after the box was dropped", label)
	}
	if d := abs64(int64(next.x - next.run.SpaceBefore - declaredBoxRight(box, boxW))); d > 3 {
		t.Fatalf("%s: the text after the box started %dpx from its declared edge", label, d)
	}
	return box
}

// TestSizedInlineBoxWithRadiusKeepsItsDeclaredWidth: a rounded, clipping box
// whose label is trimmed is still its declared width, and the radius rounds the
// painted corners without moving the box or the text after it.
func TestSizedInlineBoxWithRadiusKeepsItsDeclaredWidth(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		div{margin:0 0 12px 0}
		.pill{display:inline-block;width:60px;border-radius:12px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;background:#2b6cb0;color:#fde68a}
		.ok{background:#2f855a}
		.sq{border-radius:0;background:#805ad5}
		.auto{width:auto;background:#dd6b20}
	</style>
	<div><span class="pill">overflowing</span><span>r1</span></div>
	<div><span class="pill ok">ok</span><span>r2</span></div>
	<div><span class="pill sq">overflowing</span><span>r3</span></div>
	<div><span class="pill auto">unbounded</span><span>r4</span></div>`
	_, layout := h.load("inline-block-radius", html)
	boxW := h.cssPx(60)

	box := requireDeclaredBox(t, layout, "overfl", "r1", boxW, "rounded pill")
	if !strings.HasSuffix(strings.TrimSpace(box.run.Text), "…") {
		t.Fatalf("text-overflow:ellipsis placed %q, which has no ellipsis", box.run.Text)
	}
	// The control: a label that fits keeps every letter and the same box width.
	fits := requireDeclaredBox(t, layout, "ok", "r2", boxW, "rounded pill control")
	if fits.run.Text != "ok" {
		t.Fatalf("a fitting label was trimmed to %q", fits.run.Text)
	}

	img := h.rasterize("inline-block-radius")
	painted, ok := inlineColorBox(img, color.NRGBA{R: 0x2b, G: 0x6c, B: 0xb0, A: 255}, 8)
	if !ok {
		t.Fatalf("the pill's background was not painted")
	}
	if painted.W < boxW-3 || painted.W > boxW+3 {
		t.Fatalf("the painted pill is %dpx wide, want %d", painted.W, boxW)
	}
	want := sdl.Color{R: 0x2b, G: 0x6c, B: 0xb0, A: 255}
	if headlessNear(headlessPixelAt(img, painted.X+1, painted.Y+1), want, 24) {
		t.Fatalf("border-radius did not round the pill's top-left corner")
	}
	// The same box with square corners is the control: the radius cuts the
	// corners of the painted shape without shortening either box.
	squared, ok := inlineColorBox(img, color.NRGBA{R: 0x80, G: 0x5a, B: 0xd5, A: 255}, 8)
	if !ok {
		t.Fatalf("the square-cornered control pill was not painted")
	}
	if squared.W < boxW-3 || squared.W > boxW+3 {
		t.Fatalf("the square control is %dpx wide, want %d", squared.W, boxW)
	}
	roundedCount, _ := countPixels(img, painted, func(c color.NRGBA) bool { return headlessNear(c, want, 24) })
	squareCount, _ := countPixels(img, squared, func(c color.NRGBA) bool {
		return headlessNear(c, sdl.Color{R: 0x80, G: 0x5a, B: 0xd5, A: 255}, 24)
	})
	if roundedCount >= squareCount {
		t.Fatalf("border-radius cut no corners: %d rounded vs %d square fill pixels", roundedCount, squareCount)
	}
	if roundedCount < squareCount*9/10 {
		t.Fatalf("the radius ate the pill: %d rounded vs %d square fill pixels", roundedCount, squareCount)
	}
	// Unchanged control: a box with no declared width stays as wide as its
	// label, so the sizing path leaves auto-width boxes alone.
	autoBox, ok := placedRunWith(layout, "unbounded")
	if !ok {
		t.Fatalf("the auto-width control box was not placed")
	}
	autoW := inlineChipWidth(autoBox.run)
	if autoW <= boxW+4 {
		t.Fatalf("the auto-width box is %dpx wide, not as wide as its label (declared box is %dpx)", autoW, boxW)
	}
	autoNext, ok := placedRunWith(layout, "r4")
	if !ok {
		t.Fatalf("the text after the auto-width box was dropped")
	}
	if d := abs64(int64(autoNext.x - autoNext.run.SpaceBefore - declaredBoxRight(autoBox, autoW))); d > 3 {
		t.Fatalf("the text after the auto-width box started %dpx from its edge", d)
	}
	auto, ok := inlineColorBox(img, color.NRGBA{R: 0xdd, G: 0x6b, B: 0x20, A: 255}, 8)
	if !ok {
		t.Fatalf("the auto-width control box was not painted")
	}
	if auto.W < autoW-4 || auto.W > autoW+4 {
		t.Fatalf("the painted auto-width box is %dpx wide, its label is %dpx", auto.W, autoW)
	}
	// The trimmed label's ink stays inside the pill on its own row (the control
	// boxes below have labels of their own).
	inkRight := int32(-1)
	for y := painted.Y; y < painted.Y+painted.H; y++ {
		for x := int32(0); x < int32(img.Bounds().Dx()); x++ {
			if x > inkRight && headlessNear(headlessPixelAt(img, x, y), sdl.Color{R: 0xfd, G: 0xe6, B: 0x8a, A: 255}, 24) {
				inkRight = x
			}
		}
	}
	if inkRight < 0 {
		t.Fatalf("the rounded pill's label was not painted")
	}
	if inkRight > painted.X+painted.W {
		t.Fatalf("the trimmed label's ink ends at %d, past the %dpx pill", inkRight, painted.X+painted.W)
	}
}

// TestSizedInlineBoxInsideOpacityKeepsItsDeclaredWidth: the box keeps its
// declared outer width and its clipping inside a translucent group, and the
// group's fade is what the paint shows.
func TestSizedInlineBoxInsideOpacityKeepsItsDeclaredWidth(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		.fade{opacity:.5}
		.pill{display:inline-block;width:60px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;background:#2b6cb0;color:#fde68a}
	</style>
	<div class="fade"><span class="pill">overflowing</span><span>o1</span></div>`
	_, layout := h.load("inline-block-opacity", html)
	boxW := h.cssPx(60)

	box := requireDeclaredBox(t, layout, "overfl", "o1", boxW, "translucent pill")
	if !strings.HasSuffix(strings.TrimSpace(box.run.Text), "…") {
		t.Fatalf("the translucent pill's label was not trimmed: %q", box.run.Text)
	}

	img := h.rasterize("inline-block-opacity")
	// The reader has no compositing layer: group opacity reaches the label ink,
	// which it blends toward the box's own fill, while the fill itself keeps the
	// authored colour. Either surface proves the painted box keeps its geometry.
	painted, ok := inlineColorBox(img, color.NRGBA{R: 0x2b, G: 0x6c, B: 0xb0, A: 255}, 8)
	if !ok {
		painted, ok = inlineColorBox(img, color.NRGBA{R: 0x95, G: 0xb5, B: 0xd7, A: 255}, 12)
	}
	if !ok {
		t.Fatalf("the translucent pill's surface was not painted")
	}
	if painted.W < boxW-3 || painted.W > boxW+3 {
		t.Fatalf("the translucently painted pill is %dpx wide, want %d", painted.W, boxW)
	}
	// Its label is painted, faded toward the fill or not, inside that surface.
	faded, total := countPixels(img, painted, func(c color.NRGBA) bool {
		return headlessNear(c, sdl.Color{R: 0x94, G: 0xa9, B: 0x9d, A: 255}, 14) ||
			headlessNear(c, sdl.Color{R: 0xfd, G: 0xe6, B: 0x8a, A: 255}, 24)
	})
	if faded < 3 {
		t.Fatalf("the translucent pill's label was not painted inside it (%d of %d pixels are ink)", faded, total)
	}
}

// TestSizedInlineBoxesInStackingOrderKeepTheirDeclaredWidth: two sized boxes in
// overlapping positioned layers each keep their own declared width, each keeps
// its following text at its own edge, and the later one paints on top.
func TestSizedInlineBoxesInStackingOrderKeepTheirDeclaredWidth(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		.stack{position:relative;height:80px}
		.under{position:absolute;left:0;top:0;z-index:1}
		.over{position:absolute;left:30px;top:10px;z-index:2}
		.pill{display:inline-block;width:70px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;background:#2b6cb0;color:#fde68a}
		.over .pill{width:40px;background:#c53030;color:#ffffff}
	</style>
	<div class="stack"><div class="under"><span class="pill">overflowing</span>u1</div><div class="over"><span class="pill">overflowing</span>u2</div></div>`
	_, layout := h.load("inline-block-stacking", html)
	underW, overW := h.cssPx(70), h.cssPx(40)

	for _, c := range []struct {
		after string
		want  int32
		label string
	}{{"u1", underW, "lower layered box"}, {"u2", overW, "upper layered box"}} {
		next, ok := placedRunWith(layout, c.after)
		if !ok {
			t.Fatalf("%s: the text after the box was dropped", c.label)
		}
		box, ok := placedRunInLayer(layout, next.layer, "o")
		if !ok {
			t.Fatalf("%s: the box's label was not placed in its layer", c.label)
		}
		if box.run.Chip == nil {
			t.Fatalf("%s: the box painted no inline box", c.label)
		}
		if got := inlineChipWidth(box.run); got < c.want-3 || got > c.want+3 {
			t.Fatalf("%s: the box laid out %dpx wide, want %d", c.label, got, c.want)
		}
		if !strings.HasSuffix(strings.TrimSpace(box.run.Text), "…") {
			t.Fatalf("%s: the label was not trimmed: %q", c.label, box.run.Text)
		}
		if d := abs64(int64(next.x - next.run.SpaceBefore - declaredBoxRight(box, c.want))); d > 3 {
			t.Fatalf("%s: the text after the box started %dpx from its declared edge", c.label, d)
		}
	}

	img := h.rasterize("inline-block-stacking")
	upper, ok := inlineColorBox(img, color.NRGBA{R: 0xc5, G: 0x30, B: 0x30, A: 255}, 8)
	if !ok {
		t.Fatalf("the upper box's background was not painted")
	}
	if upper.W < overW-3 || upper.W > overW+3 {
		t.Fatalf("the painted upper box is %dpx wide, want %d", upper.W, overW)
	}
	lower, ok := inlineColorBox(img, color.NRGBA{R: 0x2b, G: 0x6c, B: 0xb0, A: 255}, 8)
	if !ok {
		t.Fatalf("the lower box's background was not painted")
	}
	if lower.W < underW-3 || lower.W > underW+3 {
		t.Fatalf("the painted lower box is %dpx wide, want %d", lower.W, underW)
	}
	// Where they overlap the upper box wins.
	if !headlessNear(headlessPixelAt(img, upper.X+upper.W/2, upper.Y+upper.H/2), sdl.Color{R: 0xc5, G: 0x30, B: 0x30, A: 255}, 24) {
		t.Fatalf("the stacked upper box did not paint over the lower one at its centre")
	}
}

// TestSizedInlineBoxBesideFloatKeepsItsDeclaredWidth: a float narrows the line,
// and the sized box still begins after it, is its declared width and clips its
// own label.
func TestSizedInlineBoxBesideFloatKeepsItsDeclaredWidth(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		.fl{float:left;width:110px;height:50px;background:#4a5568;color:#ffffff}
		.pill{display:inline-block;width:60px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;background:#2b6cb0;color:#fde68a}
	</style>
	<div class="fl">F</div><div><span class="pill">overflowing</span><span>f1</span></div>`
	_, layout := h.load("inline-block-float", html)
	boxW := h.cssPx(60)

	box := requireDeclaredBox(t, layout, "overfl", "f1", boxW, "pill beside a float")
	// The float's own layout box, not its painted background (which the reader
	// bleeds a few pixels past the box): the box starts at the float's edge.
	floating := sdl.Rect{}
	for _, f := range layout.Floats {
		for _, row := range f.Rows {
			for _, run := range row.Runs {
				if run.Text == "F" {
					floating = sdl.Rect{X: f.X, Y: f.Y, W: f.W, H: f.H}
				}
			}
		}
	}
	if floating.W <= 0 {
		t.Fatalf("the float has no layout box")
	}
	if start := box.x - box.run.ChipLead; start < floating.X+floating.W {
		t.Fatalf("the pill starts at %d, inside the float ending at %d", start, floating.X+floating.W)
	}
	if !strings.HasSuffix(strings.TrimSpace(box.run.Text), "…") {
		t.Fatalf("the pill beside a float was not trimmed: %q", box.run.Text)
	}

	img := h.rasterize("inline-block-float")
	painted, ok := inlineColorBox(img, color.NRGBA{R: 0x2b, G: 0x6c, B: 0xb0, A: 255}, 8)
	if !ok {
		t.Fatalf("the pill's background was not painted")
	}
	if painted.W < boxW-3 || painted.W > boxW+3 {
		t.Fatalf("the painted pill beside a float is %dpx wide, want %d", painted.W, boxW)
	}
	grey, ok := inlineColorBox(img, color.NRGBA{R: 0x4a, G: 0x55, B: 0x68, A: 255}, 8)
	if !ok {
		t.Fatalf("the float's background was not painted")
	}
	if grey.W < h.cssPx(104) {
		t.Fatalf("the float was squeezed to %dpx by the sized box", grey.W)
	}
	if painted.X < grey.X+grey.W-h.cssPx(20) {
		t.Fatalf("the pill's paint starts at %d, well inside the float ending at %d", painted.X, grey.X+grey.W)
	}
}

// TestSizedInlineBoxInPinnedLayerKeepsItsDeclaredWidth: in a fixed bar the box
// keeps its declared width and its clip at the top of the view and after
// scrolling, so the declared-width logic does not disturb the pinned layer.
func TestSizedInlineBoxInPinnedLayerKeepsItsDeclaredWidth(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		.bar{position:fixed;top:0;left:0;right:0;padding:6px;background:#1a202c;color:#ffffff}
		.pill{display:inline-block;width:60px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;background:#2b6cb0;color:#fde68a}
		.spacer{height:1200px}
	</style>
	<div class="bar"><span class="pill">overflowing</span><span>p1</span></div>
	<div class="spacer">tall</div>`
	doc, layout := h.load("inline-block-pinned", html)
	boxW := h.cssPx(60)

	box := requireDeclaredBox(t, layout, "overfl", "p1", boxW, "pill in a pinned bar")
	if box.layer < 0 {
		t.Fatalf("the fixed bar's box was laid out in the flow, not in the pinned layer")
	}
	if layout.Floats[box.layer].Pin == 0 {
		t.Fatalf("the fixed bar's layer is not pinned")
	}

	img := h.rasterize("inline-block-pinned")
	painted, ok := inlineColorBox(img, color.NRGBA{R: 0x2b, G: 0x6c, B: 0xb0, A: 255}, 8)
	if !ok {
		t.Fatalf("the pinned pill's background was not painted")
	}
	if painted.W < boxW-3 || painted.W > boxW+3 {
		t.Fatalf("the painted pinned pill is %dpx wide, want %d", painted.W, boxW)
	}

	// Scrolled, the bar is still at the top with the same declared-width box.
	h.paintPage(doc, layout, 20)
	scrolled := h.rasterize("inline-block-pinned-scrolled")
	after, ok := inlineColorBox(scrolled, color.NRGBA{R: 0x2b, G: 0x6c, B: 0xb0, A: 255}, 8)
	if !ok {
		t.Fatalf("the pinned pill vanished once the page scrolled")
	}
	if after.W < boxW-3 || after.W > boxW+3 {
		t.Fatalf("the scrolled pinned pill is %dpx wide, want %d", after.W, boxW)
	}
	if after.Y > painted.Y+8 {
		t.Fatalf("the pinned pill moved to y=%d after scrolling (was y=%d)", after.Y, painted.Y)
	}
}

// TestSizedInlineBoxInTableCellKeepsItsDeclaredWidth: a sized box inside a
// table cell keeps its declared width and its clip, and the cell keeps its own
// width.
func TestSizedInlineBoxInTableCellKeepsItsDeclaredWidth(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		table{border-collapse:collapse}
		td{padding:8px;background:#edf2f7}
		.pill{display:inline-block;width:60px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;background:#2b6cb0;color:#fde68a}
	</style>
	<table><tr><td><span class="pill">overflowing</span><span>c1</span></td></tr></table>`
	_, layout := h.load("inline-block-cell", html)
	boxW := h.cssPx(60)

	box := requireDeclaredBox(t, layout, "overfl", "c1", boxW, "pill in a table cell")
	if !strings.HasSuffix(strings.TrimSpace(box.run.Text), "…") {
		t.Fatalf("the pill in the cell was not trimmed: %q", box.run.Text)
	}

	img := h.rasterize("inline-block-cell")
	painted, ok := inlineColorBox(img, color.NRGBA{R: 0x2b, G: 0x6c, B: 0xb0, A: 255}, 8)
	if !ok {
		t.Fatalf("the cell's pill was not painted")
	}
	if painted.W < boxW-3 || painted.W > boxW+3 {
		t.Fatalf("the painted pill in the cell is %dpx wide, want %d", painted.W, boxW)
	}
	cell, ok := inlineColorBox(img, color.NRGBA{R: 0xed, G: 0xf2, B: 0xf7, A: 255}, 6)
	if !ok {
		t.Fatalf("the cell's background was not painted")
	}
	if painted.X < cell.X-1 || painted.X+painted.W > cell.X+cell.W+1 {
		t.Fatalf("the pill (%d..%d) is not inside its cell (%d..%d)", painted.X, painted.X+painted.W, cell.X, cell.X+cell.W)
	}
}
