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

// TestBrowserHeadlessNegativeNestedLayerPaintsWithItsContext pins the reader's
// approximation for a negative z-index layer inside a stacking context: the
// context is painted as one unit — its surface and its text are one float — so
// the layer goes with it, after the context's own paint. Chrome would put it
// above that surface and below the text, which a single float cannot express;
// the point of the test is that the merge follows the context's key
// (webFloat.adoptChildKey) rather than lifting the layer out of it.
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
	if !headlessPaintsBefore(layout, card, badge) {
		t.Fatalf("a negative-z layer inside a stacking context is painted before the context instead of with it: badge index %d, card index %d (floats=%d)",
			badge, card, len(layout.Floats))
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
	high, highBox := headlessLayerIndexWithText(t, layout, "High")
	low, lowBox := headlessLayerIndexWithText(t, layout, "Low")
	x, _, ok := headlessOverlapCenter(highBox, lowBox)
	bottom := min(highBox.Y+highBox.H, lowBox.Y+lowBox.H)
	if !ok || bottom-12 <= max(highBox.Y, lowBox.Y) {
		t.Fatalf("the two children do not overlap, so their order decides nothing: high=%+v low=%+v", highBox, lowBox)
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
	if c := headlessPixelAt(img, x+7, bottom-12); !headlessNear(c, sdl.Color{R: 255, A: 255}, 24) {
		t.Fatalf("the z-index 5 child is not on top where the two overlap: pixel %d,%d is %v, want red", x+7, bottom-12, c)
	}
}
