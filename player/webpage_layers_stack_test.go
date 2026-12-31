package main

// webpage_layers_stack_test.go covers the stacking key itself and the shapes a
// page leans on it for: a chain of nested stacking contexts, a positioned box
// that opens a layer inside another positioned box (with or without a context
// between them), and a negative-z layer under each kind of parent.
//
// The key used to keep only the outermost and the innermost context, so two
// layers that differed in a middle context were ordered by the innermost one
// and painted the wrong way round. A layer inside a layer also took its
// parent's key, so a `z-index: 10` badge inside a `z-index: auto` card lost
// to a `z-index: 5` panel beside the card, where a browser paints it over.

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// webTestStackKey builds a key from its levels, outermost first, the element
// itself last.
func webTestStackKey(levels ...webStackLevel) webStackKey {
	var k webStackKey
	k.n = len(levels)
	copy(k.levels[:], levels)
	return k
}

// TestWebStackKeyOrdersByTheContextThatDiffers covers the comparator: layers
// under the same outer context are decided by the innermost context they
// differ in, however deeply it sits, and a child key paints after its
// stacking context unless it is negative.
func TestWebStackKeyOrdersByTheContextThatDiffers(t *testing.T) {
	// Two chains under one outer context. The middle contexts differ (1 and
	// 2) and the innermost ones point the other way (9 and 0): CSS decides
	// on the middle context, so the first chain paints first.
	first := webTestStackKey(
		webStackLevel{z: 1, order: 2},
		webStackLevel{z: 1, order: 3},
		webStackLevel{z: 9, order: 4},
		webStackLevel{z: 0, order: 5},
	)
	second := webTestStackKey(
		webStackLevel{z: 1, order: 2},
		webStackLevel{z: 2, order: 6},
		webStackLevel{z: 0, order: 7},
		webStackLevel{z: 0, order: 8},
	)
	if !first.less(second) || second.less(first) {
		t.Fatalf("layers under contexts 1 and 2 are ordered by their innermost contexts: first.less(second)=%v second.less(first)=%v",
			first.less(second), second.less(first))
	}

	// A child key starts with its stacking context's key: a negative child
	// paints before the context, a non-negative one after it.
	context := webTestStackKey(webStackLevel{z: 3, order: 10})
	positive := webTestStackKey(webStackLevel{z: 3, order: 10}, webStackLevel{z: 0, order: 11})
	negative := webTestStackKey(webStackLevel{z: 3, order: 10}, webStackLevel{z: -1, order: 12})
	if !context.less(positive) || positive.less(context) {
		t.Fatalf("a positive child is not painted after its stacking context: context.less(child)=%v child.less(context)=%v",
			context.less(positive), positive.less(context))
	}
	if !negative.less(context) || context.less(negative) {
		t.Fatalf("a negative child is not painted before its stacking context: child.less(context)=%v context.less(child)=%v",
			negative.less(context), context.less(negative))
	}
	if !positive.hasPrefix(context) || !negative.hasPrefix(context) {
		t.Fatalf("a child key does not report its stacking context as a prefix: positive=%v negative=%v",
			positive.hasPrefix(context), negative.hasPrefix(context))
	}
	if context.hasPrefix(positive) || positive.hasPrefix(positive) {
		t.Fatalf("hasPrefix accepted its own key or a parent as a descendant")
	}
}

// headlessFloatRect is a float's box on the page, from its own measured size.
func headlessFloatRect(layout *webLayout, f webFloat) sdl.Rect {
	h := f.H
	if h <= 0 {
		h = int32(len(f.Rows)) * layout.RowH
	}
	return sdl.Rect{X: f.X, Y: f.Y, W: f.W, H: h}
}

// headlessFloatFillRect is the part of the page a layer actually paints with
// its own boxes: the union of its backgrounds and its border-box fills, in page
// coordinates. headlessFloatRect is wider than this — H reaches through the
// subtree to the last row's descenders — so a point taken from it can sit below
// the box and belong to a neighbour (z-order decides nothing there).
func headlessFloatFillRect(f webFloat) (sdl.Rect, bool) {
	var out sdl.Rect
	have := false
	add := func(r sdl.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		if !have {
			out, have = r, true
			return
		}
		right, bottom := max(out.X+out.W, r.X+r.W), max(out.Y+out.H, r.Y+r.H)
		out.X, out.Y = min(out.X, r.X), min(out.Y, r.Y)
		out.W, out.H = right-out.X, bottom-out.Y
	}
	for _, bg := range f.Backgrounds {
		add(sdl.Rect{X: f.X + bg.Rect.X, Y: f.Y + bg.Rect.Y, W: bg.Rect.W, H: bg.Rect.H})
	}
	for _, r := range f.Rects {
		if r.Stroke {
			continue
		}
		add(sdl.Rect{X: f.X + r.Rect.X, Y: f.Y + r.Rect.Y, W: r.Rect.W, H: r.Rect.H})
	}
	return out, have
}

// headlessLayerIndexWithText finds the one layer that paints text and its
// place in the float list. The list is sorted by stacking key, and the paint
// pass walks it in that order, so the index is the layer's paint order.
func headlessLayerIndexWithText(t *testing.T, layout *webLayout, text string) (int, sdl.Rect) {
	t.Helper()
	for i, f := range layout.Floats {
		for _, row := range f.Rows {
			for _, run := range row.Runs {
				if run.Font != nil && strings.Contains(run.Text, text) {
					return i, headlessFloatRect(layout, f)
				}
			}
		}
	}
	var got []string
	for _, f := range layout.Floats {
		got = append(got, fmt.Sprintf("%+v phase=%d key=%v", headlessFloatRect(layout, f), f.Phase, f.Key))
	}
	t.Fatalf("no layer paints %q: floats=%d %v", text, len(layout.Floats), got)
	return -1, sdl.Rect{}
}

// headlessOverlapCenter is the middle of two boxes' shared area, or ok=false
// when they do not overlap.
func headlessOverlapCenter(a, b sdl.Rect) (x, y int32, ok bool) {
	left, top := max(a.X, b.X), max(a.Y, b.Y)
	right, bottom := min(a.X+a.W, b.X+b.W), min(a.Y+a.H, b.Y+b.H)
	if right <= left || bottom <= top {
		return 0, 0, false
	}
	return (left + right) / 2, (top + bottom) / 2, true
}

// headlessPhaseRank orders the paint passes drawWebPageContent runs: layers
// with a negative z-index, then negative layers inside a stacking context,
// then floats, then the positioned layers and pinned bars. The float list is
// sorted by stacking key, and its phase field groups the passes — it is not
// itself the paint order, so a test that compares two floats' places in the
// list has to compare the pass first.
func headlessPhaseRank(phase uint8) int {
	switch phase {
	case webLayerUnder:
		return 0
	case webLayerUnderText:
		return 1
	case webLayerFloat:
		return 2
	}
	return 3 // webLayerAbove
}

// headlessPaintsBefore reports whether the float at index i is painted before
// the one at index j: by paint pass, then by place in the list, which is the
// stacking-key order inside one pass.
func headlessPaintsBefore(layout *webLayout, i, j int) bool {
	ri, rj := headlessPhaseRank(layout.Floats[i].Phase), headlessPhaseRank(layout.Floats[j].Phase)
	if ri != rj {
		return ri < rj
	}
	return i < j
}

// headlessRedPixels counts the red badge's pixels in a raster: the fixtures
// paint it #ff0000, so a layer drawn under an opaque white surface leaves
// none and one drawn over the surface leaves thousands.
func headlessRedPixels(img *image.NRGBA) int {
	if img == nil {
		return 0
	}
	count := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.NRGBAAt(x, y)
			if c.R > 200 && c.G < 60 && c.B < 60 {
				count++
			}
		}
	}
	return count
}

// headlessRedInRect counts the red badge's pixels inside a float's page box,
// mapped to the raster by the 7px gutter drawWebDocument leaves on the page.
func headlessPixelsInRect(img *image.NRGBA, r sdl.Rect, match func(color.NRGBA) bool) int {
	if img == nil || r.W <= 0 || r.H <= 0 {
		return 0
	}
	b := img.Bounds()
	count := 0
	for y := max(r.Y, 0); y < r.Y+r.H && int(y) < b.Dy(); y++ {
		for x := max(r.X, 0); x < r.X+r.W && int(x) < b.Dx(); x++ {
			if match(img.NRGBAAt(int(x), int(y))) {
				count++
			}
		}
	}
	return count
}

func headlessRedInRect(img *image.NRGBA, r sdl.Rect) int {
	if img == nil {
		return 0
	}
	count := 0
	b := img.Bounds()
	for y := max(r.Y, 0); y < r.Y+r.H && int(y) < b.Dy(); y++ {
		for x := max(r.X+7, 0); x < r.X+r.W+7 && int(x) < b.Dx(); x++ {
			c := img.NRGBAAt(int(x), int(y))
			if c.R > 200 && c.G < 60 && c.B < 60 {
				count++
			}
		}
	}
	return count
}

// TestBrowserHeadlessStackingUsesMiddleContext renders two overlapping layers
// under chains of three stacking contexts. The chains' middle contexts
// (z-index 1 and 2) decide the order; the innermost contexts (z-index 9 and
// 0) must not. Ordered by the innermost context, the wrong layer paints last
// and the page shows the first chain's red instead of the second chain's
// blue.
func TestBrowserHeadlessStackingUsesMiddleContext(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0}
		.a{position:relative;z-index:1;width:300px;height:150px}
		.b1{position:relative;z-index:1;height:0}
		.b2{position:relative;z-index:2;height:0}
		.c1{position:relative;z-index:9;height:0}
		.c2{position:relative;z-index:0;height:0}
		.l1{position:absolute;left:0;top:0;width:200px;height:100px;background:#ff0000}
		.l2{position:absolute;left:0;top:0;width:200px;height:100px;background:#0000ff}
	</style>
	<div class="a">
		<div class="b1"><div class="c1"><div class="l1">Red</div></div></div>
		<div class="b2"><div class="c2"><div class="l2">Blue</div></div></div>
	</div>`
	_, layout := h.load("stack-middle-context", html)
	h.rasterize("stack-middle-context")

	red, redBox := headlessLayerIndexWithText(t, layout, "Red")
	blue, blueBox := headlessLayerIndexWithText(t, layout, "Blue")
	if _, _, ok := headlessOverlapCenter(redBox, blueBox); !ok {
		t.Fatalf("the layers do not overlap, so their order decides nothing: red=%+v blue=%+v", redBox, blueBox)
	}
	if !headlessPaintsBefore(layout, red, blue) {
		t.Fatalf("the layer under the z-index 2 context is not painted after the layer under the z-index 1 context: red index %d, blue index %d (floats=%d)",
			red, blue, len(layout.Floats))
	}
}

// TestBrowserHeadlessNestedLayerKeepsOwnZIndex renders a `z-index: 10` badge
// inside an absolutely positioned card at `z-index: auto`, under a
// `z-index: 5` panel that is the card's sibling. CSS paints the badge over
// the panel: the card is no stacking context, so the badge competes at page
// level. Painted with its card's key it went under the panel, and the panel's
// blue covered the badge.
func TestBrowserHeadlessNestedLayerKeepsOwnZIndex(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0}
		.card{position:absolute;left:20px;top:20px;width:200px;height:100px;background:#ffffff}
		.badge{position:absolute;left:20px;top:20px;width:80px;height:60px;background:#ff0000;z-index:10}
		.panel{position:absolute;left:30px;top:25px;width:100px;height:60px;background:#0000ff;z-index:5}
	</style>
	<div class="card"><div class="badge">Badge</div></div>
	<div class="panel">Panel</div>`
	_, layout := h.load("nested-layer-z", html)
	h.rasterize("nested-layer-z")

	panel, panelBox := headlessLayerIndexWithText(t, layout, "Panel")
	badge, badgeBox := headlessLayerIndexWithText(t, layout, "Badge")
	if _, _, ok := headlessOverlapCenter(badgeBox, panelBox); !ok {
		t.Fatalf("the badge and the panel do not overlap, so their order decides nothing: badge=%+v panel=%+v", badgeBox, panelBox)
	}
	if !headlessPaintsBefore(layout, panel, badge) {
		t.Fatalf("the z-index 10 badge inside the card is painted under the z-index 5 panel: badge index %d, panel index %d (floats=%d)",
			badge, panel, len(layout.Floats))
	}
}

// TestBrowserHeadlessNestedLayerStaysInsideItsContext renders a `z-index:
// 9999` badge inside a `z-index: 1` card beside a `z-index: 2` header. CSS
// keeps the badge inside its card's stacking context, so the header paints
// over it however large the badge's own z-index is. The badge keeps its own
// key here (a positive one), which only the context in its chain can hold
// back: the key has to carry the whole chain, not just its own z-index.
func TestBrowserHeadlessNestedLayerStaysInsideItsContext(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0}
		.card{position:absolute;left:20px;top:20px;width:300px;height:220px;background:#ffffff;z-index:1}
		.badge{position:absolute;left:10px;top:10px;width:160px;height:120px;background:#ff0000;z-index:9999}
		.header{position:absolute;left:30px;top:30px;width:240px;height:140px;background:#0000ff;z-index:2}
	</style>
	<div class="card">Card<div class="badge">Badge</div></div>
	<div class="header">Header</div>`
	_, layout := h.load("nested-layer-context", html)
	h.rasterize("nested-layer-context")

	card, _ := headlessLayerIndexWithText(t, layout, "Card")
	badge, badgeBox := headlessLayerIndexWithText(t, layout, "Badge")
	header, headerBox := headlessLayerIndexWithText(t, layout, "Header")
	if _, _, ok := headlessOverlapCenter(badgeBox, headerBox); !ok {
		t.Fatalf("the badge and the header do not overlap, so their order decides nothing: badge=%+v header=%+v", badgeBox, headerBox)
	}
	if !(headlessPaintsBefore(layout, card, badge) && headlessPaintsBefore(layout, badge, header)) {
		t.Fatalf("a z-index 9999 badge inside a z-index 1 card must stay inside that context, under the z-index 2 header: card index %d, badge index %d, header index %d (floats=%d)",
			card, badge, header, len(layout.Floats))
	}
}

// TestBrowserHeadlessNegativeNestedLayerPaintsWithItsContext renders a negative
// z-index layer inside a z-index: 1 card. Chrome paints the card as one unit:
// its surface, then the layer, then the card's text — so the badge paints over
// the card's colour and inside the card's layer, not as a page-level layer of
// its own (webFloat.Nested, webPaintNestedLayers).
func TestBrowserHeadlessNegativeNestedLayerPaintsWithItsContext(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0}
		.card{position:absolute;left:20px;top:20px;width:300px;height:220px;background:#ffffff;z-index:1}
		.badge{position:absolute;left:10px;top:10px;width:160px;height:120px;background:#ff0000;z-index:-1}
	</style>
	<div class="card">Card<div class="badge">Badge</div></div>`
	_, layout := h.load("nested-layer-negative-context", html)
	img := h.rasterize("nested-layer-negative-context")

	card, cardBox := headlessLayerIndexWithText(t, layout, "Card")
	badge, badgeBox := headlessLayerIndexWithText(t, layout, "Badge")
	if _, _, ok := headlessOverlapCenter(cardBox, badgeBox); !ok {
		t.Fatalf("the card and the badge do not overlap, so their order decides nothing: card=%+v badge=%+v", cardBox, badgeBox)
	}
	if red := headlessRedInRect(img, badgeBox); red == 0 {
		t.Fatalf("a negative-z layer inside a stacking context is not painted over the context's surface: no red pixel inside its box (card index %d, badge index %d)", card, badge)
	}
	if !layout.Floats[badge].Nested {
		t.Fatalf("the negative-z layer is not painted inside its context (card index %d, floats=%d)",
			card, len(layout.Floats))
	}
}

// TestBrowserHeadlessNegativeNestedLayerUnderItsBox renders the same negative
// badge inside an absolutely positioned card with no z-index of its own. The
// card starts no stacking context, so the badge competes at page level and
// paints before the card, as CSS puts a negative-z layer under the flow's
// content — its own key has to survive the merge for that.
func TestBrowserHeadlessNegativeNestedLayerUnderItsBox(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0}
		.card{position:absolute;left:20px;top:20px;width:300px;height:220px;background:#ffffff}
		.badge{position:absolute;left:10px;top:10px;width:160px;height:120px;background:#ff0000;z-index:-1}
	</style>
	<div class="card">Card<div class="badge">Badge</div></div>`
	_, layout := h.load("nested-layer-negative-box", html)
	img := h.rasterize("nested-layer-negative-box")

	card, cardBox := headlessLayerIndexWithText(t, layout, "Card")
	badge, badgeBox := headlessLayerIndexWithText(t, layout, "Badge")
	if _, _, ok := headlessOverlapCenter(cardBox, badgeBox); !ok {
		t.Fatalf("the card and the badge do not overlap, so their order decides nothing: card=%+v badge=%+v", cardBox, badgeBox)
	}
	if red := headlessRedPixels(img); red != 0 {
		t.Fatalf("a negative-z layer under a positioned box with no z-index shows through its box: %d red pixels", red)
	}
	if !headlessPaintsBefore(layout, badge, card) {
		t.Fatalf("a negative-z layer inside a positioned box with no z-index is not painted before the box: badge index %d, card index %d (floats=%d)",
			badge, card, len(layout.Floats))
	}
}

// TestBrowserHeadlessPositiveLayerStaysInItsNegativePanel renders a z-index: 2
// red child inside a z-index: -1 panel that sits in a transformed context, with
// page text painted after the panel. The panel's negative pass owns its whole
// subtree: the child paints with the panel — over its surface, under the text
// — instead of escaping to the top pass over the text.
func TestBrowserHeadlessPositiveLayerStaysInItsNegativePanel(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0}
		.scene{transform:translateY(0)}
		.panel{position:absolute;left:40px;top:40px;width:420px;height:260px;background:#ffffff;z-index:-1}
		.badge{position:absolute;left:20px;top:20px;width:200px;height:150px;background:#ff0000;z-index:2}
		p{margin:0;padding-top:90px;font-size:30px}
	</style>
	<div class="scene">Scene<div class="panel">Panel<div class="badge">Red</div></div></div>
	<p>Page text over the panel</p>`
	_, layout := h.load("nested-layer-negative-parent", html)
	img := h.rasterize("nested-layer-negative-parent")

	panel, panelBox := headlessLayerIndexWithText(t, layout, "Panel")
	badge, badgeBox := headlessLayerIndexWithText(t, layout, "Red")
	if _, _, ok := headlessOverlapCenter(panelBox, badgeBox); !ok {
		t.Fatalf("the panel and the badge do not overlap, so their order decides nothing: panel=%+v badge=%+v", panelBox, badgeBox)
	}
	if got := layout.Floats[panel].Phase; got != webLayerUnderText {
		t.Fatalf("the panel is not a negative layer inside a context: phase %d, want UnderText (floats=%d)", got, len(layout.Floats))
	}
	if !headlessPaintsBefore(layout, panel, badge) {
		t.Fatalf("the badge is painted before its panel: badge index %d, panel index %d (floats=%d)",
			badge, panel, len(layout.Floats))
	}
	if got, want := layout.Floats[badge].Phase, layout.Floats[panel].Phase; got != want {
		t.Fatalf("a positive layer inside a negative panel left its pass: badge phase %d, panel phase %d (floats=%d)",
			got, want, len(layout.Floats))
	}
	if red := headlessRedInRect(img, badgeBox); red == 0 {
		t.Fatalf("the badge is not painted over its panel's surface: no red pixel inside its box")
	}
}

// TestBrowserHeadlessSiblingLayersInNegativePanelKeepTheirZIndex renders two
// overlapping positive children of a z-index: -1 panel, the higher z-index
// declared first. Both join the panel's pass, but their keys keep their own
// z-index, so the higher child still paints on top — z-index decides, not
// document order.
func TestBrowserHeadlessSiblingLayersInNegativePanelKeepTheirZIndex(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0}
		.scene{transform:translateY(0)}
		.panel{position:absolute;left:40px;top:40px;width:420px;height:280px;background:#ffffff;z-index:-1}
		.high{position:absolute;left:20px;top:20px;width:220px;height:160px;background:#ff0000;z-index:5}
		.low{position:absolute;left:60px;top:60px;width:220px;height:160px;background:#0000ff;z-index:1}
		p{margin:0;padding-top:100px;font-size:30px}
	</style>
	<div class="scene">Scene<div class="panel">Panel<div class="high">High</div><div class="low">Low</div></div></div>
	<p>Page text over the panel</p>`
	_, layout := h.load("nested-layer-sibling-z", html)
	img := h.rasterize("nested-layer-sibling-z")

	panel, _ := headlessLayerIndexWithText(t, layout, "Panel")
	high, _ := headlessLayerIndexWithText(t, layout, "High")
	low, _ := headlessLayerIndexWithText(t, layout, "Low")
	// The overlap is taken from the boxes the two layers paint, not from
	// their subtree reach: a point below the higher box belongs to the lower
	// one in a browser too, so z-order decides nothing there.
	highFill, okHigh := headlessFloatFillRect(layout.Floats[high])
	lowFill, okLow := headlessFloatFillRect(layout.Floats[low])
	if !okHigh || !okLow {
		t.Fatalf("a child paints no box of its own: high=%v low=%v", okHigh, okLow)
	}
	if _, _, ok := headlessOverlapCenter(highFill, lowFill); !ok {
		t.Fatalf("the two children do not overlap, so their order decides nothing: high=%+v low=%+v", highFill, lowFill)
	}
	overlap := sdl.Rect{
		X: max(highFill.X, lowFill.X),
		Y: max(highFill.Y, lowFill.Y),
		W: min(highFill.X+highFill.W, lowFill.X+lowFill.W) - max(highFill.X, lowFill.X),
		H: min(highFill.Y+highFill.H, lowFill.Y+lowFill.H) - max(highFill.Y, lowFill.Y),
	}
	if overlap.W < 24 || overlap.H < 24 {
		t.Fatalf("the overlap is too small to read an order from: %+v (high=%+v low=%+v)", overlap, highFill, lowFill)
	}
	for _, i := range []int{high, low} {
		if got, want := layout.Floats[i].Phase, layout.Floats[panel].Phase; got != want {
			t.Fatalf("a positive child of the negative panel left its pass: child phase %d, panel phase %d", got, want)
		}
	}
	if !headlessPaintsBefore(layout, low, high) {
		t.Fatalf("the z-index 5 child does not paint over the z-index 1 one: high index %d, low index %d (floats=%d)",
			high, low, len(layout.Floats))
	}
	isRed := func(c color.NRGBA) bool { return c.R > 200 && c.G < 60 && c.B < 60 }
	isBlue := func(c color.NRGBA) bool { return c.B > 200 && c.R < 60 && c.G < 60 }
	area := int(overlap.W * overlap.H)
	if red := headlessPixelsInRect(img, overlap, isRed); red < area/3 {
		t.Fatalf("the z-index 5 child does not cover the shared area: only %d of %d pixels are red (overlap %+v)",
			red, area, overlap)
	}
	if blue := headlessPixelsInRect(img, overlap, isBlue); blue != 0 {
		t.Fatalf("the z-index 1 child shows through the z-index 5 one: %d blue pixels in the shared area %+v",
			blue, overlap)
	}
}

// TestBrowserHeadlessNegativeChildStacksInsideItsContext renders a `z-index: -1`
// box inside a `position: absolute; z-index: 0` panel that overlaps page text
// before it. CSS paints a stacking context as one unit: the panel's background,
// then its negative children, then its own content — so the red box covers the
// "First" line (which the panel is painted over), the panel's own words stay on
// top of it, and the page's text pass never draws back over it.
func TestBrowserHeadlessNegativeChildStacksInsideItsContext(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font:30px/40px sans-serif}
		.first{background:#00ff00;height:160px;padding-left:240px}
		.panel{position:absolute;left:0;top:40px;width:500px;height:300px;background:#ffffff;z-index:0}
		.neg{position:absolute;left:0;top:0;width:420px;height:220px;background:#ff0000;z-index:-1}
	</style>
	<div class="first">First</div>
	<div class="panel">Panel<div class="neg">Neg</div></div>`
	_, layout := h.load("nested-layer-negative-in-context", html)
	img := h.rasterize("nested-layer-negative-in-context")

	_, panelBox := headlessLayerIndexWithText(t, layout, "Panel")
	neg, negBox := headlessLayerIndexWithText(t, layout, "Neg")
	if !layout.Floats[neg].Nested {
		t.Fatalf("the negative child is not painted inside its context (floats=%d)", len(layout.Floats))
	}
	if c := headlessPixelAt(img, negBox.X+40, negBox.Y+40); !headlessNear(c, sdl.Color{R: 255, A: 255}, 24) {
		t.Fatalf("the negative child does not paint over its context's background: pixel %d,%d is %v, want red",
			negBox.X+40, negBox.Y+40, c)
	}
	// The line before the panel is under the whole context: no glyph of it may
	// show through the red box.
	band := sdl.Rect{X: 400, Y: negBox.Y + 30, W: 180, H: 60}
	if area := int(band.W * band.H); area > 0 {
		dark := headlessPixelsInRect(img, band, func(c color.NRGBA) bool { return c.R < 100 && c.G < 100 && c.B < 100 })
		if dark > 0 {
			t.Fatalf("%d pixels of the line before the context show through its negative child (band %+v)", dark, band)
		}
	}
	// The panel's own words are painted after its negative child.
	words := sdl.Rect{X: negBox.X + 6, Y: negBox.Y + 6, W: 200, H: 80}
	dark := headlessPixelsInRect(img, words, func(c color.NRGBA) bool { return c.R < 100 && c.G < 100 && c.B < 100 })
	if dark == 0 {
		t.Fatalf("the panel's own text is not painted over its negative child (band %+v, panel %+v)", words, panelBox)
	}
}

// webpage_layers_group_test.go covers the stacking contexts a page creates with
// properties that are not positioning: a transform, isolation, opacity, a
// filter, will-change, contain, and the z-index of a flex item. Chrome paints
// such an element and everything in it as one unit where it sits in the flow —
// its own surface, then its negative layers, then its content — and nothing of
// the page slips between those parts. The reader paints the whole context as one
// layer in the flow's own pass (webLayerInFlow), its negative children nested
// inside it (webFloat.Nested).

func groupDark(c color.NRGBA) bool { return c.R < 100 && c.G < 100 && c.B < 100 }
func groupWhite(c color.NRGBA) bool {
	return c.R > 200 && c.G > 200 && c.B > 200
}
func groupRed(c color.NRGBA) bool  { return c.R > 200 && c.G < 60 && c.B < 60 }
func groupBlue(c color.NRGBA) bool { return c.B > 200 && c.R < 60 && c.G < 60 }
func groupGreen(c color.NRGBA) bool {
	return c.G > 200 && c.R < 60 && c.B < 60
}

// groupLayer returns the index of the one flow group layer (a context that is
// not positioned) and of its nested negative child, or -1 for each.
func groupLayer(t *testing.T, layout *webLayout) (group, neg int) {
	t.Helper()
	group, neg = -1, -1
	for i := range layout.Floats {
		f := &layout.Floats[i]
		if f.Phase == webLayerAbove && f.Z == 0 && !f.Nested && f.Root != 0 && group < 0 {
			group = i
		}
		if f.Nested && f.Z < 0 && neg < 0 {
			neg = i
		}
	}
	return group, neg
}

// TestBrowserHeadlessTransformGroupIsOneUnit renders a transformed group whose
// negative child reaches over the line before it. CSS paints the group as one
// unit — surface, then its negative layers, then its content — so the line
// before it goes under the whole group, the red child sits over the group's own
// white surface, and the group's words sit over the red child.
func TestBrowserHeadlessTransformGroupIsOneUnit(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font:30px/40px sans-serif}
		.before{background:#00ff00;height:200px;padding:100px 0 0 30px}
		.group{transform:translateY(-250px);background:#ffffff;width:500px;height:260px;padding-left:10px}
		.neg{position:absolute;left:0;top:0;width:460px;height:160px;background:#ff0000;z-index:-1}
	</style>
	<p class="before">BEFORE TEXT</p>
	<div class="group">Group text<div class="neg">Neg</div></div>`
	_, layout := h.load("group-transform-unit", html)
	img := h.rasterize("group-transform-unit")

	group, neg := groupLayer(t, layout)
	if group < 0 || neg < 0 {
		t.Fatalf("the transformed group and its negative child are not one layer and its nested layer (floats=%d)", len(layout.Floats))
	}
	if !layout.Floats[neg].Key.hasPrefix(layout.Floats[group].Key) {
		t.Fatalf("the negative child's key %v is not inside the group's %v",
			layout.Floats[neg].Key.levels[:layout.Floats[neg].Key.n], layout.Floats[group].Key.levels[:layout.Floats[group].Key.n])
	}
	// The line before the group is under the whole group: none of its ink may
	// show where the group covers it.
	beforeBand := sdl.Rect{X: 40, Y: 150, W: 600, H: 50}
	if dark := headlessPixelsInRect(img, beforeBand, groupDark); dark > 0 {
		t.Fatalf("%d pixels of the line before the group show through it (band %+v)", dark, beforeBand)
	}
	if red := headlessPixelsInRect(img, beforeBand, groupRed); red == 0 {
		t.Fatalf("the negative child does not paint inside its group over the band %+v", beforeBand)
	}
	// The group's own words are inside the red child's box and paint over it.
	words := sdl.Rect{X: 12, Y: 100, W: 240, H: 38}
	if red := headlessPixelsInRect(img, words, groupRed); red == 0 {
		t.Fatalf("the red child is not under the group's words (band %+v)", words)
	}
	if dark := headlessPixelsInRect(img, words, groupDark); dark == 0 {
		t.Fatalf("the group's own words are not painted over its negative child (band %+v)", words)
	}
}

// TestBrowserHeadlessGroupKeepsPrecedingInlineTextOut renders the same group
// with the preceding line's ink measured from a page without the group: every
// pixel that line drew must be covered by the group, because the line's pass
// runs before the group's and nothing of the page may slip between the group's
// own parts.
func TestBrowserHeadlessGroupKeepsPrecedingInlineTextOut(t *testing.T) {
	style := `<style>
		body{margin:0;font:30px/40px sans-serif}
		.before{background:#00ff00;height:200px;padding:100px 0 0 30px}
		%[1]s
	</style>`
	line := `<p class="before">BEFORE TEXT</p>`
	control := newHeadlessBrowser(t)
	_, controlLayout := control.load("group-inline-text-control", fmt.Sprintf(style, "")+line)
	controlImg := control.rasterize("group-inline-text-control")
	if len(controlLayout.Rows) == 0 {
		t.Fatal("the control page laid out no rows")
	}

	grouped := newHeadlessBrowser(t)
	html := fmt.Sprintf(style, `.group{transform:translateY(-250px);background:#ffffff;width:500px;height:260px;padding-left:10px}
		.neg{position:absolute;left:0;top:0;width:460px;height:160px;background:#ff0000;z-index:-1}`) +
		line + `<div class="group">Group text<div class="neg">Neg</div></div>`
	_, layout := grouped.load("group-inline-text", html)
	img := grouped.rasterize("group-inline-text")
	if group, neg := groupLayer(t, layout); group < 0 || neg < 0 {
		t.Fatalf("the group is not one layer with a nested negative child (floats=%d)", len(layout.Floats))
	}

	// Where the line's ink is, from the page without the group.
	band := sdl.Rect{X: 20, Y: 130, W: 640, H: 80}
	ink := 0
	for y := int(band.Y); y < int(band.Y+band.H); y++ {
		for x := int(band.X); x < int(band.X+band.W); x++ {
			if groupDark(headlessPixelAt(controlImg, int32(x), int32(y))) {
				ink++
				if !groupRed(headlessPixelAt(img, int32(x), int32(y))) && !headlessNear(headlessPixelAt(img, int32(x), int32(y)), sdl.Color{R: 255, G: 255, B: 255, A: 255}, 24) {
					t.Fatalf("the line before the group shows through it at %d,%d: %v", x, y, headlessPixelAt(img, int32(x), int32(y)))
				}
			}
		}
	}
	if ink < 50 {
		t.Fatalf("the control page drew only %d ink pixels for the line, so the check proves nothing", ink)
	}
}

// TestBrowserHeadlessIsolateGroupPaintsOverPrecedingFloat renders an isolated
// group after a float that reaches under it. The group is one unit: over the
// float, and its child with it. Without the group the flow's surfaces paint
// before the floats and the float covers them.
func TestBrowserHeadlessIsolateGroupPaintsOverPrecedingFloat(t *testing.T) {
	mk := func(isolation string) string {
		return fmt.Sprintf(`<style>
			body{margin:0;font:28px/40px sans-serif}
			.float{float:left;width:220px;height:400px;background:#0000ff}
			.group{%sisolation:%s;background:#ffffff;width:400px;height:200px}
			.kid{background:#00ff00;height:80px;width:300px}
		</style>
		<div class="float">F</div>
		<div class="group">Group<div class="kid">Child</div></div>`, "", isolation)
	}
	band := sdl.Rect{X: 10, Y: 340, W: 250, H: 60}

	plain := newHeadlessBrowser(t)
	_, plainLayout := plain.load("group-isolate-plain", mk("auto"))
	plainImg := plain.rasterize("group-isolate-plain")
	if blue := headlessPixelsInRect(plainImg, band, groupBlue); blue == 0 {
		t.Fatalf("the float does not cover the flow's surface over %+v without a group (floats=%d)", band, len(plainLayout.Floats))
	}

	grouped := newHeadlessBrowser(t)
	_, layout := grouped.load("group-isolate", mk("isolate"))
	img := grouped.rasterize("group-isolate")
	if group, _ := groupLayer(t, layout); group < 0 {
		t.Fatalf("the isolated group is not a layer of the flow (floats=%d)", len(layout.Floats))
	}
	if blue := headlessPixelsInRect(img, band, groupBlue); blue > 0 {
		t.Fatalf("the float shows through the isolated group: %d blue pixels over %+v", blue, band)
	}
	if green := headlessPixelsInRect(img, band, groupGreen); green == 0 {
		t.Fatalf("the isolated group's child does not paint over the float (band %+v)", band)
	}
}

// TestBrowserHeadlessFlexItemZIndexStaysInItsGroup renders a z-index: 5 flex
// item inside an in-flow group, with a positioned panel declared before the
// group. The item's z-index orders it among its own group's layers only: the
// panel is a positioned layer and paints over the whole group, so the item never
// escapes it.
func TestBrowserHeadlessFlexItemZIndexStaysInItsGroup(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font:28px/40px sans-serif}
		.panel{position:absolute;left:300px;top:340px;width:300px;height:160px;background:#0000ff;z-index:1}
		.group{transform:translateY(0);background:#ffffff;width:600px;height:220px}
		.flex{display:flex}
		.item{z-index:5;background:#00ff00;width:300px;height:150px}
		.sib{background:#ff0000;width:300px;height:150px}
	</style>
	<div class="panel">Panel</div>
	<div class="group">Group<div class="flex"><div class="item">Item</div><div class="sib">Sib</div></div></div>`
	_, layout := h.load("group-flex-item-z", html)
	img := h.rasterize("group-flex-item-z")
	if group, _ := groupLayer(t, layout); group < 0 {
		t.Fatalf("the transformed group is not a layer of the flow (floats=%d)", len(layout.Floats))
	}

	// The panel is a positioned layer: over the in-flow group and its items.
	band := sdl.Rect{X: 480, Y: 520, W: 200, H: 60}
	if blue := headlessPixelsInRect(img, band, groupBlue); blue == 0 {
		t.Fatalf("the positioned panel does not paint over the group (band %+v)", band)
	}
	if green := headlessPixelsInRect(img, band, groupGreen); green > 0 {
		t.Fatalf("the z-index: 5 flex item escaped its group and painted over the panel: %d green pixels", green)
	}

	// Inside the group the item's z-index still decides: it is painted over its
	// sibling where the two meet.
	itemBox := sdl.Rect{X: 10, Y: 380, W: 200, H: 60}
	if green := headlessPixelsInRect(img, itemBox, groupGreen); green == 0 {
		t.Fatalf("the flex item is not painted in its group (band %+v, floats=%d)", itemBox, len(layout.Floats))
	}
}

// TestBrowserHeadlessEqualZIndexKeepsTreeOrder renders the same page twice: an
// absolutely positioned sibling with z-index 0 and a transform group (also
// z-index 0, since the property is auto) that overlaps it, with the sibling
// written before the group in one document and after it in the other. CSS
// paints the two in tree order, so the later one wins the overlap. The flow's
// own words must not move between the two documents: the sibling is out of
// flow, so the group and the trailing line keep their places.
func TestBrowserHeadlessEqualZIndexKeepsTreeOrder(t *testing.T) {
	page := func(siblingFirst bool) string {
		sibling := `<div class="sib">SIB</div>`
		group := `<div class="group">Group</div>`
		body := group + sibling
		if siblingFirst {
			body = sibling + group
		}
		return `<style>
			body{margin:0;font:20px/30px sans-serif}
			.sib{position:absolute;left:10px;top:10px;width:200px;height:120px;background:#0000ff;color:#fff;z-index:0}
			.group{transform:translateY(0);margin-top:10px;background:#ffffff;width:280px;height:120px}
		</style>` + body + `<p class="tail">Tail words</p>`
	}
	type render struct {
		img    *image.NRGBA
		layout *webLayout
		over   sdl.Rect
	}
	draw := func(name string, siblingFirst bool) render {
		h := newHeadlessBrowser(t)
		_, layout := h.load(name, page(siblingFirst))
		img := h.rasterize(name)
		var sib, group sdl.Rect
		for i := range layout.Floats {
			f := layout.Floats[i]
			if f.Group {
				group, _ = headlessFloatFillRect(f)
			} else if sib.W == 0 {
				sib, _ = headlessFloatFillRect(f)
			}
		}
		if sib.W <= 0 || group.W <= 0 {
			t.Fatalf("%s: the sibling and the group are not two layers (sibling=%+v group=%+v floats=%d)",
				name, sib, group, len(layout.Floats))
		}
		// The overlap of their painted boxes, inset so a border or a corner
		// radius cannot decide the pixel.
		left, top := max(sib.X, group.X), max(sib.Y, group.Y)
		right, bottom := min(sib.X+sib.W, group.X+group.W), min(sib.Y+sib.H, group.Y+group.H)
		if right-left < 40 || bottom-top < 40 {
			t.Fatalf("%s: fixture does not overlap the two layers: sibling=%+v group=%+v", name, sib, group)
		}
		over := sdl.Rect{X: left + 4, Y: top + 4, W: right - left - 8, H: bottom - top - 8}
		return render{img: img, layout: layout, over: over}
	}

	siblingFirst := draw("group-equal-z-sibling-first", true)
	groupFirst := draw("group-equal-z-group-first", false)

	// Declared first, the sibling is painted first: the group covers it.
	if blue := headlessPixelsInRect(siblingFirst.img, siblingFirst.over, groupBlue); blue > 0 {
		t.Fatalf("the group declared after its sibling did not paint over it: %d blue pixels in %+v",
			blue, siblingFirst.over)
	}
	if painted := headlessPixelsInRect(siblingFirst.img, siblingFirst.over, groupWhite); painted == 0 {
		t.Fatalf("nothing of the group painted over its earlier sibling in %+v", siblingFirst.over)
	}
	// Declared after, the sibling paints over the group.
	if blue := headlessPixelsInRect(groupFirst.img, groupFirst.over, groupBlue); blue == 0 {
		t.Fatalf("the sibling declared after the group did not paint over it (band %+v)", groupFirst.over)
	}

	// The flow keeps its place in both documents: the group's own words and
	// the trailing line are laid out the same, so equal-z ordering never moved
	// the text.
	placed := func(r render) (tail, words sdl.Rect) {
		tail, ok := headlessTextRect(r.layout, "Tail")
		if !ok {
			t.Fatalf("the trailing line is not in the flow: runs=%v", headlessRunTexts(r.layout))
		}
		words, ok = headlessTextRect(r.layout, "Group")
		if !ok {
			t.Fatalf("the group's own words are missing: runs=%v", headlessRunTexts(r.layout))
		}
		return tail, words
	}
	tailFirst, wordsFirst := placed(siblingFirst)
	tailSecond, wordsSecond := placed(groupFirst)
	if tailFirst != tailSecond {
		t.Fatalf("the trailing line moved between the two documents: %+v and %+v", tailFirst, tailSecond)
	}
	if wordsFirst != wordsSecond {
		t.Fatalf("the group's words moved between the two documents: %+v and %+v", wordsFirst, wordsSecond)
	}
	if siblingFirst.layout.Height != groupFirst.layout.Height {
		t.Fatalf("the two documents have different page heights: %d and %d",
			siblingFirst.layout.Height, groupFirst.layout.Height)
	}
}

// TestBrowserHeadlessRotatePaintsItsFootprint renders a rotated opaque box over
// the flow. The box is a stacking context (a transform makes one), so its
// layer is composited through the parsed 2D matrix: the pixels cover the
// rotated footprint — reaching past the box's own right edge at mid height —
// and the corner the rotation carries away is empty, while the flow lines
// above and below keep the place they have without the transform.
func TestBrowserHeadlessRotatePaintsItsFootprint(t *testing.T) {
	page := func(transform string) string {
		return `<style>
			body{margin:0;font:20px/30px sans-serif}
			.box{width:200px;height:120px;background:#ff0000;color:#fff;margin:30px;` + transform + `}
		</style>
		<p class="lead">Lead line</p>
		<div class="box">Box</div>
		<p class="tail">Tail line</p>`
	}
	h := newHeadlessBrowser(t)
	_, layout := h.load("group-rotate", page("transform:rotate(35deg)"))
	img := h.rasterize("group-rotate")
	box := h.boxAround(layout, "Box")
	cx, cy := box.X+box.W/2, box.Y+box.H/2

	// Past the box's own right edge at mid height, only the rotation reaches.
	footprint := sdl.Rect{X: cx + box.W/2 + 8, Y: cy - 6, W: 10, H: 12}
	if red := headlessPixelsInRect(img, footprint, groupRed); red == 0 {
		t.Fatalf("the rotated box does not paint past its own right edge (band %+v, box %+v)", footprint, box)
	}
	// The top-right corner of the unterminated box is carried away by the
	// rotation: a browser leaves the page's background there.
	corner := sdl.Rect{X: box.X + box.W - 24, Y: box.Y + 8, W: 16, H: 16}
	if red := headlessPixelsInRect(img, corner, groupRed); red > 0 {
		t.Fatalf("the rotated box still fills its untransformed top-right corner (%d red pixels in %+v)", red, corner)
	}
	// The flow is not moved by a transform.
	control := newHeadlessBrowser(t)
	_, plain := control.load("group-rotate-control", page(""))
	tail := h.textRect(layout, "Tail")
	plainTail := control.textRect(plain, "Tail")
	if tail != plainTail {
		t.Fatalf("the flow line below the rotated box moved: %+v with the transform, %+v without", tail, plainTail)
	}
	lead := h.textRect(layout, "Lead")
	plainLead := control.textRect(plain, "Lead")
	if lead != plainLead {
		t.Fatalf("the flow line above the rotated box moved: %+v with the transform, %+v without", lead, plainLead)
	}
}

// TestBrowserHeadlessScalePaintsItsFootprint renders a scaled opaque box. The
// scaled surface reaches past the box's own edges, and stops where the scaled
// box ends, so it is a scale rather than a bigger fill; the flow stays put.
func TestBrowserHeadlessScalePaintsItsFootprint(t *testing.T) {
	page := func(transform string) string {
		return `<style>
			body{margin:0;font:20px/30px sans-serif}
			.box{width:200px;height:120px;background:#ff0000;color:#fff;margin:30px;` + transform + `}
		</style>
		<p class="lead">Lead line</p>
		<div class="box">Box</div>
		<p class="tail">Tail line</p>`
	}
	h := newHeadlessBrowser(t)
	_, layout := h.load("group-scale", page("transform:scale(1.6)"))
	img := h.rasterize("group-scale")
	box := h.boxAround(layout, "Box")
	cx, cy := box.X+box.W/2, box.Y+box.H/2
	halfW := box.W / 2

	// Inside the scaled surface, outside the box as laid out.
	grown := sdl.Rect{X: cx + halfW + 10, Y: cy - 6, W: 20, H: 12}
	if halfW+10 >= box.W/2*16/10 {
		t.Fatalf("fixture too small to test the scale: box %+v", box)
	}
	if red := headlessPixelsInRect(img, grown, groupRed); red == 0 {
		t.Fatalf("the scaled box does not paint past its own right edge (band %+v, box %+v)", grown, box)
	}
	// Past the scaled edge the page shows through again.
	beyond := sdl.Rect{X: cx + halfW*16/10 + 20, Y: cy - 6, W: 20, H: 12}
	if red := headlessPixelsInRect(img, beyond, groupRed); red > 0 {
		t.Fatalf("the scaled box paints past its scaled edge (%d red pixels in %+v)", red, beyond)
	}
	control := newHeadlessBrowser(t)
	_, plain := control.load("group-scale-control", page(""))
	tail := h.textRect(layout, "Tail")
	if plainTail := control.textRect(plain, "Tail"); tail != plainTail {
		t.Fatalf("the flow line below the scaled box moved: %+v with the transform, %+v without", tail, plainTail)
	}
}

// quadPoint is a point of a fixture's analytic footprint, in device pixels.
type quadPoint struct{ X, Y float64 }

// testQuad returns the four corners of a box of the given size about centre
// (cx, cy) turned by angle radians, in the order top-left, top-right,
// bottom-right, bottom-left — what Chrome paints for a transform on that box.
func testQuad(cx, cy, halfW, halfH, angle float64) [4]quadPoint {
	cos, sin := math.Cos(angle), math.Sin(angle)
	local := [4]quadPoint{{-halfW, -halfH}, {halfW, -halfH}, {halfW, halfH}, {-halfW, halfH}}
	var out [4]quadPoint
	for i, p := range local {
		out[i] = quadPoint{X: cx + p.X*cos - p.Y*sin, Y: cy + p.X*sin + p.Y*cos}
	}
	return out
}

// testTurn turns a point about a centre, the way a transform on an ancestor
// moves everything inside it.
func testTurn(angle, cx, cy float64, p quadPoint) quadPoint {
	cos, sin := math.Cos(angle), math.Sin(angle)
	dx, dy := p.X-cx, p.Y-cy
	return quadPoint{X: cx + dx*cos - dy*sin, Y: cy + dx*sin + dy*cos}
}

// testQuadHolds reports whether p is inside the convex quad, with a margin of
// inset pixels so an edge pixel's antialiasing cannot decide a test.
func testQuadHolds(quad [4]quadPoint, p quadPoint, inset float64) bool {
	cx, cy := 0.0, 0.0
	for _, c := range quad {
		cx += c.X / 4
		cy += c.Y / 4
	}
	// Pull the point toward the centre: inside means the same distance inward
	// from every edge, which is enough for sampling a shape's middle.
	len := math.Hypot(p.X-cx, p.Y-cy)
	if len <= inset {
		return true
	}
	q := quadPoint{X: p.X - (p.X-cx)*inset/len, Y: p.Y - (p.Y-cy)*inset/len}
	sign := 0.0
	for i := 0; i < 4; i++ {
		a, b := quad[i], quad[(i+1)%4]
		cross := (b.X-a.X)*(q.Y-a.Y) - (b.Y-a.Y)*(q.X-a.X)
		if cross == 0 {
			continue
		}
		if sign == 0 {
			sign = cross
			continue
		}
		if (cross > 0) != (sign > 0) {
			return false
		}
	}
	return true
}

// findQuadSample searches the page for a pixel inside want but outside other,
// which is what proves a shape painted as one footprint and not the other.
func findQuadSample(want, other [4]quadPoint, img *image.NRGBA) (quadPoint, bool) {
	var centre quadPoint
	for _, c := range want {
		centre.X += c.X / 4
		centre.Y += c.Y / 4
	}
	for r := 0.0; r < 1; r += 0.08 {
		for _, c := range want {
			p := quadPoint{X: centre.X + (c.X-centre.X)*r, Y: centre.Y + (c.Y-centre.Y)*r}
			if !testQuadHolds(want, p, 3) || testQuadHolds(other, p, 3) {
				continue
			}
			if int(p.X) < 0 || int(p.Y) < 0 || int(p.X) >= img.Rect.Dx() || int(p.Y) >= img.Rect.Dy() {
				continue
			}
			return p, true
		}
	}
	return quadPoint{}, false
}

// nestedTransformBoxes returns the outer and the inner box a nested-transform
// fixture laid out, in device pixels, read from the layer the outer element
// makes and from the inner box's own layer. These are layout's numbers; the
// paint pass is what the test checks. The inner one comes from the page *with*
// the transforms, because a transformed element is a containing block for an
// absolutely positioned child, so the child's own place is that page's.
func nestedTransformBoxes(t *testing.T, layout *webLayout) (sdl.Rect, sdl.Rect) {
	t.Helper()
	outer, inner := sdl.Rect{}, sdl.Rect{}
	for i := range layout.Floats {
		f := &layout.Floats[i]
		if len(f.Backgrounds) == 0 {
			continue
		}
		bg := f.Backgrounds[0].Rect
		box := sdl.Rect{X: f.X + bg.X, Y: f.Y + bg.Y, W: bg.W, H: bg.H}
		if f.Group {
			outer = box
		} else {
			inner = box
		}
	}
	if outer.W == 0 || inner.W == 0 {
		t.Fatalf("fixture did not lay the boxes out as layers: outer %+v inner %+v", outer, inner)
	}
	return outer, inner
}

// TestBrowserHeadlessNestedRotateComposesTransforms renders a rotated opaque
// square inside a rotated ancestor. CSS nests transforms: the square's own 25°
// applies about its own centre and the ancestor's 20° about the ancestor's
// centre, so the square lands on the composed footprint. The test derives both
// footprints analytically from the untransformed layout and proves the pixels
// follow the composed one and not the own-matrix one, with the flow text
// unmoved.
func TestBrowserHeadlessNestedRotateComposesTransforms(t *testing.T) {
	page := func(outer, inner string) string {
		return `<style>
			body{margin:0;font:20px/30px sans-serif}
			.outer{width:240px;height:180px;background:#404040;margin:0 0 0 40px;` + outer + `}
			.inner{position:absolute;left:70px;top:60px;width:100px;height:100px;background:#ff0000;color:#fff;` + inner + `}
		</style>
		<p>Lead line</p>
		<div class="outer">Outer<div class="inner">In</div></div>
		<p>Tail line</p>`
	}
	h := newHeadlessBrowser(t)
	_, layout := h.load("nested-rotate", page("transform:rotate(20deg)", "transform:rotate(25deg)"))
	img := h.rasterize("nested-rotate")
	outerBox, innerBox := nestedTransformBoxes(t, layout)
	pcx, pcy := float64(outerBox.X+outerBox.W/2), float64(outerBox.Y+outerBox.H/2)
	ccx, ccy := float64(innerBox.X+innerBox.W/2), float64(innerBox.Y+innerBox.H/2)
	halfW, halfH := float64(innerBox.W)/2, float64(innerBox.H)/2
	const outerAngle = 20 * math.Pi / 180
	const innerAngle = 25 * math.Pi / 180
	ownQuad := testQuad(ccx, ccy, halfW, halfH, innerAngle)
	var composedQuad [4]quadPoint
	for i, c := range ownQuad {
		composedQuad[i] = testTurn(outerAngle, pcx, pcy, c)
	}

	composedOnly, ok := findQuadSample(composedQuad, ownQuad, img)
	if !ok {
		t.Fatalf("no pixel separates the composed footprint from the own-matrix one: composed %v own %v", composedQuad, ownQuad)
	}
	if c := headlessPixelAt(img, int32(composedOnly.X), int32(composedOnly.Y)); !groupRed(c) {
		t.Fatalf("the composed footprint is not painted at (%.0f,%.0f): %+v", composedOnly.X, composedOnly.Y, c)
	}
	ownOnly, ok := findQuadSample(ownQuad, composedQuad, img)
	if !ok {
		t.Fatalf("the footprints coincide; this fixture cannot prove composition: composed %v own %v", composedQuad, ownQuad)
	}
	if c := headlessPixelAt(img, int32(ownOnly.X), int32(ownOnly.Y)); groupRed(c) {
		t.Fatalf("the inner box still paints where its own matrix alone would put it, at (%.0f,%.0f)", ownOnly.X, ownOnly.Y)
	}
	control := newHeadlessBrowser(t)
	_, controlLayout := control.load("nested-rotate-control", page("", ""))
	control.rasterize("nested-rotate-control")
	for _, word := range []string{"Lead", "Tail"} {
		if got, want := h.textRect(layout, word), control.textRect(controlLayout, word); got != want {
			t.Fatalf("the flow word %q moved: %+v with the transforms, %+v without", word, got, want)
		}
	}
}

// TestBrowserHeadlessNestedScaleComposesTransforms renders a scaled opaque box
// inside a scaled ancestor. The composed footprint is the product of both
// scales, about both boxes' centres, so the inner box paints neither at the
// size nor in the place its own matrix alone gives it.
func TestBrowserHeadlessNestedScaleComposesTransforms(t *testing.T) {
	page := func(outer, inner string) string {
		return `<style>
			body{margin:0;font:20px/30px sans-serif}
			.outer{width:240px;height:180px;background:#404040;margin:0 0 0 40px;` + outer + `}
			.inner{position:absolute;left:70px;top:60px;width:100px;height:100px;background:#ff0000;color:#fff;` + inner + `}
		</style>
		<p>Lead line</p>
		<div class="outer">Outer<div class="inner">In</div></div>
		<p>Tail line</p>`
	}
	const outerScale, innerScale = 1.5, 0.5
	h := newHeadlessBrowser(t)
	_, layout := h.load("nested-scale", page("transform:scale(1.5)", "transform:scale(0.5)"))
	img := h.rasterize("nested-scale")
	outerBox, innerBox := nestedTransformBoxes(t, layout)
	pcx, pcy := float64(outerBox.X+outerBox.W/2), float64(outerBox.Y+outerBox.H/2)
	ccx, ccy := float64(innerBox.X+innerBox.W/2), float64(innerBox.Y+innerBox.H/2)
	composedCx := pcx + (ccx-pcx)*outerScale
	composedCy := pcy + (ccy-pcy)*outerScale
	ownQuad := testQuad(ccx, ccy, float64(innerBox.W)/2*innerScale, float64(innerBox.H)/2*innerScale, 0)
	composedQuad := testQuad(composedCx, composedCy,
		float64(innerBox.W)/2*innerScale*outerScale, float64(innerBox.H)/2*innerScale*outerScale, 0)

	composedOnly, ok := findQuadSample(composedQuad, ownQuad, img)
	if !ok {
		t.Fatalf("no pixel separates the composed footprint from the own-matrix one: composed %v own %v", composedQuad, ownQuad)
	}
	if c := headlessPixelAt(img, int32(composedOnly.X), int32(composedOnly.Y)); !groupRed(c) {
		t.Fatalf("the composed footprint is not painted at (%.0f,%.0f): %+v", composedOnly.X, composedOnly.Y, c)
	}
	if ownOnly, ok := findQuadSample(ownQuad, composedQuad, img); ok {
		if c := headlessPixelAt(img, int32(ownOnly.X), int32(ownOnly.Y)); groupRed(c) {
			t.Fatalf("the inner box still paints where its own matrix alone would put it, at (%.0f,%.0f)", ownOnly.X, ownOnly.Y)
		}
	}
	control := newHeadlessBrowser(t)
	_, controlLayout := control.load("nested-scale-control", page("", ""))
	control.rasterize("nested-scale-control")
	for _, word := range []string{"Lead", "Tail"} {
		if got, want := h.textRect(layout, word), control.textRect(controlLayout, word); got != want {
			t.Fatalf("the flow word %q moved: %+v with the transforms, %+v without", word, got, want)
		}
	}
}

// TestBrowserHeadlessNestedNegativeZComposesTransforms renders a rotated box
// with a negative z-index inside a rotated ancestor. The child is painted
// inside its ancestor's surface, which already carries the ancestor's
// transform, so only its own matrix is left to apply — and it must be applied:
// the child lands on the composed footprint, not at the place its own matrix
// alone would give it.
func TestBrowserHeadlessNestedNegativeZComposesTransforms(t *testing.T) {
	page := func(outer, inner string) string {
		return `<style>
			body{margin:0;font:20px/30px sans-serif}
			.outer{width:240px;height:180px;background:#404040;margin:0 0 0 40px;` + outer + `}
			.inner{position:absolute;left:70px;top:60px;width:100px;height:100px;background:#ff0000;color:#fff;` + inner + `}
		</style>
		<p>Lead line</p>
		<div class="outer">Outer<div class="inner">In</div></div>
		<p>Tail line</p>`
	}
	h := newHeadlessBrowser(t)
	_, layout := h.load("nested-negz-rotate", page("transform:rotate(20deg)", "transform:rotate(25deg);z-index:-1"))
	img := h.rasterize("nested-negz-rotate")
	outerBox, innerBox := nestedTransformBoxes(t, layout)
	pcx, pcy := float64(outerBox.X+outerBox.W/2), float64(outerBox.Y+outerBox.H/2)
	ccx, ccy := float64(innerBox.X+innerBox.W/2), float64(innerBox.Y+innerBox.H/2)
	const outerAngle = 20 * math.Pi / 180
	const innerAngle = 25 * math.Pi / 180
	ownQuad := testQuad(ccx, ccy, float64(innerBox.W)/2, float64(innerBox.H)/2, innerAngle)
	var composedQuad [4]quadPoint
	for i, c := range ownQuad {
		composedQuad[i] = testTurn(outerAngle, pcx, pcy, c)
	}

	composedOnly, ok := findQuadSample(composedQuad, ownQuad, img)
	if !ok {
		t.Fatalf("no pixel separates the composed footprint from the own-matrix one: composed %v own %v", composedQuad, ownQuad)
	}
	if c := headlessPixelAt(img, int32(composedOnly.X), int32(composedOnly.Y)); !groupRed(c) {
		t.Fatalf("the negative-layer box is not painted at its composed footprint (%.0f,%.0f): %+v", composedOnly.X, composedOnly.Y, c)
	}
	composedRed := 0
	for _, corner := range composedQuad {
		p := quadPoint{X: ccx + (corner.X-ccx)*0.85, Y: ccy + (corner.Y-ccy)*0.85}
		if px := headlessPixelAt(img, int32(p.X), int32(p.Y)); groupRed(px) {
			composedRed++
		}
	}
	if composedRed < 3 {
		t.Fatalf("only %d of the 4 composed corners of %v are painted", composedRed, composedQuad)
	}
	ownOnly, ok := findQuadSample(ownQuad, composedQuad, img)
	if !ok {
		t.Fatalf("the footprints coincide; this fixture cannot prove composition: composed %v own %v", composedQuad, ownQuad)
	}
	if c := headlessPixelAt(img, int32(ownOnly.X), int32(ownOnly.Y)); groupRed(c) {
		t.Fatalf("the negative-layer box still paints where its own matrix alone would put it, at (%.0f,%.0f)", ownOnly.X, ownOnly.Y)
	}
	// The shape the old path gave: the box's own rotation dropped, so only the
	// ancestor's surface turned it. Its corners are where that wrong footprint
	// is most unlike the composed one, so the ink must not be there.
	droppedQuad := testQuad(ccx, ccy, float64(innerBox.W)/2, float64(innerBox.H)/2, 0)
	droppedRed := 0
	for i, c := range droppedQuad {
		droppedQuad[i] = testTurn(outerAngle, pcx, pcy, c)
		p := quadPoint{X: ccx + (droppedQuad[i].X-ccx)*0.85*0.999, Y: ccy + (droppedQuad[i].Y-ccy)*0.85*0.999}
		if px := headlessPixelAt(img, int32(p.X), int32(p.Y)); groupRed(px) {
			droppedRed++
		}
	}
	if droppedRed > 1 {
		t.Fatalf("the negative-layer box paints where dropping its own rotation would put it (%d of 4 corners of %v are red)", droppedRed, droppedQuad)
	}
	control := newHeadlessBrowser(t)
	_, controlLayout := control.load("nested-negz-control", page("", ""))
	control.rasterize("nested-negz-control")
	for _, word := range []string{"Lead", "Tail"} {
		if got, want := h.textRect(layout, word), control.textRect(controlLayout, word); got != want {
			t.Fatalf("the flow word %q moved: %+v with the transforms, %+v without", word, got, want)
		}
	}
}

// TestBrowserHeadlessOpacityGroupComposesTransforms renders a rotated box
// inside a translucent, rotated ancestor: the ancestor's surface is composited
// once at its alpha *and* through its matrix, and the member inside it lands on
// the composed footprint of the two rotations. The box's colour is its red
// blended with the ancestor's own surface at 0.8.
func TestBrowserHeadlessOpacityGroupComposesTransforms(t *testing.T) {
	page := func(outer, inner string) string {
		return `<style>
			body{margin:0;font:20px/30px sans-serif}
			.outer{width:240px;height:180px;background:#404040;margin:0 0 0 40px;` + outer + `}
			.inner{position:absolute;left:70px;top:60px;width:100px;height:100px;background:#ff0000;color:#fff;` + inner + `}
		</style>
		<p>Lead line</p>
		<div class="outer">Outer<div class="inner">In</div></div>
		<p>Tail line</p>`
	}
	h := newHeadlessBrowser(t)
	_, layout := h.load("nested-opacity-rotate", page("opacity:0.8;transform:rotate(20deg)", "transform:rotate(25deg)"))
	img := h.rasterize("nested-opacity-rotate")
	outerBox, innerBox := nestedTransformBoxes(t, layout)
	pcx, pcy := float64(outerBox.X+outerBox.W/2), float64(outerBox.Y+outerBox.H/2)
	ccx, ccy := float64(innerBox.X+innerBox.W/2), float64(innerBox.Y+innerBox.H/2)
	const outerAngle = 20 * math.Pi / 180
	const innerAngle = 25 * math.Pi / 180
	ownQuad := testQuad(ccx, ccy, float64(innerBox.W)/2, float64(innerBox.H)/2, innerAngle)
	var composedQuad [4]quadPoint
	for i, c := range ownQuad {
		composedQuad[i] = testTurn(outerAngle, pcx, pcy, c)
	}

	composedOnly, ok := findQuadSample(composedQuad, ownQuad, img)
	if !ok {
		t.Fatalf("no pixel separates the composed footprint from the own-matrix one: composed %v own %v", composedQuad, ownQuad)
	}
	c := headlessPixelAt(img, int32(composedOnly.X), int32(composedOnly.Y))
	if c.R < 150 || c.G > 120 || c.B > 120 {
		t.Fatalf("the faded box is not painted at its composed footprint (%.0f,%.0f): %+v", composedOnly.X, composedOnly.Y, c)
	}
	ownOnly, ok := findQuadSample(ownQuad, composedQuad, img)
	if !ok {
		t.Fatalf("the footprints coincide; this fixture cannot prove composition: composed %v own %v", composedQuad, ownQuad)
	}
	if c := headlessPixelAt(img, int32(ownOnly.X), int32(ownOnly.Y)); c.R > 150 && c.G < 120 && c.B < 120 {
		t.Fatalf("the faded box still paints where its own matrix alone would put it, at (%.0f,%.0f)", ownOnly.X, ownOnly.Y)
	}
	control := newHeadlessBrowser(t)
	_, controlLayout := control.load("nested-opacity-control", page("", ""))
	control.rasterize("nested-opacity-control")
	for _, word := range []string{"Lead", "Tail"} {
		if got, want := h.textRect(layout, word), control.textRect(controlLayout, word); got != want {
			t.Fatalf("the flow word %q moved: %+v with the transforms, %+v without", word, got, want)
		}
	}
}

// overflowFixture lays out a rotated ancestor holding a rotated, negative
// z-index box that reaches past the ancestor's own box. The box is painted
// inside the ancestor's surface, so the surface's bounds — not the page — are
// what could cut it. overflow is the ancestor's `overflow` declaration; CSS
// clips the box to the ancestor's padding box only when it clips at all.
func overflowFixture(overflow string) string {
	return `<style>
		body{margin:0;font:20px/30px sans-serif}
		.outer{width:240px;height:180px;background:#404040;margin:0 0 0 40px;transform:rotate(20deg);` + overflow + `}
		.inner{position:absolute;left:170px;top:60px;width:100px;height:100px;background:#ff0000;z-index:-1;transform:rotate(25deg)}
		</style>
		<p>Lead line</p>
		<div class="outer">Outer<div class="inner">In</div></div>
		<p>Tail line</p>`
}

// overflowSample is a point of the inner box's composed footprint that lies
// outside the ancestor's own rotated box: the ink a browser shows when nothing
// clips it, and the ink a clipping ancestor hides.
func overflowSample(t *testing.T, img *image.NRGBA, outerBox, innerBox sdl.Rect) quadPoint {
	t.Helper()
	pcx, pcy := float64(outerBox.X+outerBox.W/2), float64(outerBox.Y+outerBox.H/2)
	ccx, ccy := float64(innerBox.X+innerBox.W/2), float64(innerBox.Y+innerBox.H/2)
	const outerAngle = 20 * math.Pi / 180
	const innerAngle = 25 * math.Pi / 180
	outerQuad := testQuad(pcx, pcy, float64(outerBox.W)/2, float64(outerBox.H)/2, outerAngle)
	ownQuad := testQuad(ccx, ccy, float64(innerBox.W)/2, float64(innerBox.H)/2, innerAngle)
	var composedQuad [4]quadPoint
	var centre quadPoint
	for i, c := range ownQuad {
		composedQuad[i] = testTurn(outerAngle, pcx, pcy, c)
		centre.X += composedQuad[i].X / 4
		centre.Y += composedQuad[i].Y / 4
	}
	// A pixel that only the box's composed footprint covers: outside the
	// ancestor's own box, so nothing else can paint it, and outside the box's
	// own-matrix footprint, so only the composed paint can put ink there.
	for _, c := range composedQuad {
		for f := 1.0; f >= 0.3; f -= 0.05 {
			p := quadPoint{X: centre.X + (c.X-centre.X)*f, Y: centre.Y + (c.Y-centre.Y)*f}
			if !testQuadHolds(composedQuad, p, 4) || testQuadHolds(outerQuad, p, 6) || testQuadHolds(ownQuad, p, 6) {
				continue
			}
			if int(p.X) < 0 || int(p.Y) < 0 || int(p.X) >= img.Rect.Dx() || int(p.Y) >= img.Rect.Dy() {
				continue
			}
			return p
		}
	}
	t.Fatalf("no pixel separates the box's composed, overflowing footprint from both its own footprint and its ancestor's box: composed %v own %v ancestor %v", composedQuad, ownQuad, outerQuad)
	return quadPoint{}
}

// TestBrowserHeadlessOverflowingNestedBoxPaintsPastAncestor renders a rotated
// box inside a rotated, translucent-free ancestor with default `overflow`
// (`visible`). The box reaches past the ancestor's own box, and CSS does not
// clip it: a browser paints its whole composed footprint, so the surface the
// ancestor's transform needs must carry the overflow instead of cutting it at
// the ancestor's edge.
func TestBrowserHeadlessOverflowingNestedBoxPaintsPastAncestor(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout := h.load("nested-overflow-visible", overflowFixture(""))
	img := h.rasterize("nested-overflow-visible")
	outerBox, innerBox := nestedTransformBoxes(t, layout)
	sample := overflowSample(t, img, outerBox, innerBox)
	if c := headlessPixelAt(img, int32(sample.X), int32(sample.Y)); !groupRed(c) {
		t.Fatalf("the overflowing box is not painted outside its ancestor's box at (%.0f,%.0f): %+v (ancestor %+v)", sample.X, sample.Y, c, outerBox)
	}
}

// TestBrowserHeadlessClippedNestedBoxStopsAtAncestor renders the same fixture
// with `overflow:hidden` on the ancestor. Now CSS clips the box to the
// ancestor's padding box, so the point that the visible case paints is the
// ancestor's own colour: the overflow the surfaces carry must not defeat a
// real clip.
func TestBrowserHeadlessClippedNestedBoxStopsAtAncestor(t *testing.T) {
	visible := newHeadlessBrowser(t)
	_, visibleLayout := visible.load("nested-overflow-visible-control", overflowFixture(""))
	visibleImg := visible.rasterize("nested-overflow-visible-control")
	outerBox, innerBox := nestedTransformBoxes(t, visibleLayout)
	sample := overflowSample(t, visibleImg, outerBox, innerBox)

	h := newHeadlessBrowser(t)
	_, layout := h.load("nested-overflow-hidden", overflowFixture("overflow:hidden"))
	img := h.rasterize("nested-overflow-hidden")
	clippedOuter, _ := nestedTransformBoxes(t, layout)
	if clippedOuter != outerBox {
		t.Fatalf("the clipping fixture laid the ancestor out differently: %+v with overflow:hidden, %+v with visible", clippedOuter, outerBox)
	}
	if c := headlessPixelAt(img, int32(sample.X), int32(sample.Y)); groupRed(c) {
		t.Fatalf("the box is painted outside its clipping ancestor at (%.0f,%.0f): %+v (ancestor %+v)", sample.X, sample.Y, c, outerBox)
	}
}

// TestBrowserHeadlessRelativeSiblingsKeepZIndex renders two overlapping
// relatively positioned siblings with no other layers on the page: the earlier
// one has the higher z-index, so CSS paints it over the later one even though
// it comes first in the flow. A lifted element's own surface must cover the
// later sibling's text too, not stop at it.
func TestBrowserHeadlessRelativeSiblingsKeepZIndex(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font:16px/24px sans-serif}
		.early{position:relative;z-index:2;width:240px;height:120px;background:#ff0000}
		.late{position:relative;z-index:1;top:-60px;width:240px;height:120px;background:#0000ff;color:#fff}
	</style>
	<div class="early">Early</div><div class="late">Late</div>`
	_, layout := h.load("relative-siblings-z", html)
	img := h.rasterize("relative-siblings-z")
	var red, blue sdl.Rect
	for _, bg := range layout.Backgrounds {
		if bg.Color.R > 200 && bg.Color.B < 40 {
			red = bg.Rect
		} else if bg.Color.B > 200 && bg.Color.R < 40 {
			blue = bg.Rect
		}
	}
	if red.W <= 0 || blue.W <= 0 {
		t.Fatalf("fixture laid out no red and blue backgrounds: red=%+v blue=%+v", red, blue)
	}
	top := max(red.Y, blue.Y)
	bottom := min(red.Y+red.H, blue.Y+blue.H)
	if bottom-top < 8 {
		t.Fatalf("fixture has no overlapping band: red=%+v blue=%+v", red, blue)
	}
	x := red.X + red.W - 40
	if c := headlessPixelAt(img, x, top+(bottom-top)/2); !headlessNear(c, sdl.Color{R: 255, A: 255}, 24) {
		t.Fatalf("the earlier z-index:2 sibling does not paint over the later z-index:1 sibling at its overlap: %+v (floats=%d)", c, len(layout.Floats))
	}
	if c := headlessPixelAt(img, x, blue.Y+blue.H-40); !headlessNear(c, sdl.Color{B: 255, A: 255}, 24) {
		t.Fatalf("the later sibling's own area below the overlap is not blue: %+v", c)
	}
}

// TestBrowserHeadlessStaticGridItemKeepsZIndex renders two grid items in the
// same cell. Neither is positioned, but each has a z-index, which makes a
// flex/grid item a stacking context in CSS. The earlier z-index:2 item must
// paint over the later z-index:1 item across their shared cell.
func TestBrowserHeadlessStaticGridItemKeepsZIndex(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font:16px/24px sans-serif}
		.grid{display:grid;grid-template-columns:240px;grid-template-rows:120px}
		.front{grid-area:1/1/2/2;z-index:2;background:#ff0000}
		.back{grid-area:1/1/2/2;z-index:1;background:#0000ff;color:#fff}
	</style>
	<div class="grid"><div class="front">Front</div><div class="back">Back</div></div>`
	_, layout := h.load("static-grid-item-z", html)
	img := h.rasterize("static-grid-item-z")
	var red, blue sdl.Rect
	for _, bg := range layout.Backgrounds {
		if bg.Color.R > 200 && bg.Color.B < 40 {
			red = bg.Rect
		} else if bg.Color.B > 200 && bg.Color.R < 40 {
			blue = bg.Rect
		}
	}
	if red.W <= 0 || blue.W <= 0 {
		t.Fatalf("fixture laid out no red and blue grid backgrounds: red=%+v blue=%+v", red, blue)
	}
	left, right := max(red.X, blue.X), min(red.X+red.W, blue.X+blue.W)
	top, bottom := max(red.Y, blue.Y), min(red.Y+red.H, blue.Y+blue.H)
	if right-left < 40 || bottom-top < 40 {
		t.Fatalf("fixture grid items do not share a cell: red=%+v blue=%+v", red, blue)
	}
	x, y := left+(right-left)/2, top+(bottom-top)/2
	if c := headlessPixelAt(img, x, y); !headlessNear(c, sdl.Color{R: 255, A: 255}, 24) {
		t.Fatalf("the earlier z-index:2 grid item does not paint over the later z-index:1 item at the shared cell: %+v (floats=%d)", c, len(layout.Floats))
	}
}
