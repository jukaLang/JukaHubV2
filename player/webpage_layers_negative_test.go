package main

// A negative z-index child of a stacking context paints after that context's
// own surface and before the flow content inside it (CSS 2.1 Appendix E,
// step 4). The reader used to paint every such child in a page-wide pass after
// the flow's backgrounds, so the child covered an in-flow sibling's background
// that a browser paints over it. A positioned box with a z-index that stays in
// the flow (a relative card) owns no layer of its own, which is the shape
// these fixtures use.

import (
	"image/color"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestBrowserHeadlessNegativeLayerStaysUnderFlowBackground paints a red
// z-index: -1 layer over the whole context and a smaller blue in-flow sibling
// over it. The blue background paints after the negative layer, so the shared
// area is blue; the rest of the red layer stays visible on the context's own
// white surface.
func TestBrowserHeadlessNegativeLayerStaysUnderFlowBackground(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.ctx{position:relative;z-index:0;width:200px;height:160px;background:#ffffff}
		.neg{position:absolute;left:0;top:0;width:100px;height:100px;background:#ff0000;z-index:-1}
		.flow{width:50px;height:50px;background:#0000ff}
	</style>
	<div class="ctx"><div class="neg"></div><div class="flow"></div></div>`
	_, layout := h.load("negative-under-flow-background", html)
	marked := false
	for i := range layout.Floats {
		if f := &layout.Floats[i]; f.FlowNegative && f.ContextBox != 0 {
			marked = true
		}
	}
	if !marked {
		t.Fatal("the negative layer was not marked for the flow's surface pass")
	}
	img := h.rasterize("negative-under-flow-background")
	if px := headlessPixelAt(img, 30, 30); px.B < 200 || px.R > 60 {
		t.Fatalf("the in-flow blue background painted %+v, want blue over the negative red layer", px)
	}
	if px := headlessPixelAt(img, 80, 80); px.R < 200 || px.B > 60 {
		t.Fatalf("the negative layer painted %+v where no flow surface covers it, want red", px)
	}
}

// TestBrowserHeadlessNegativeLayerStaysUnderDescendantBackground puts the
// sibling surface inside a wrapper: a descendant's background still paints
// after the context's negative layer (CSS paints all in-flow blocks after
// step 4), so the green wrapper covers the red layer.
func TestBrowserHeadlessNegativeLayerStaysUnderDescendantBackground(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.ctx{position:relative;z-index:0;width:200px;height:160px;background:#ffffff}
		.neg{position:absolute;left:0;top:0;width:100px;height:100px;background:#ff0000;z-index:-1}
		.wrap{width:60px;height:60px;background:#00aa00}
	</style>
	<div class="ctx"><div class="neg"></div><div class="wrap"><span>inner</span></div></div>`
	h.load("negative-under-descendant-background", html)
	img := h.rasterize("negative-under-descendant-background")
	if px := headlessPixelAt(img, 30, 30); px.G < 120 || px.R > 60 {
		t.Fatalf("the descendant surface painted %+v, want green over the negative red layer", px)
	}
}

// TestBrowserHeadlessNegativeLayerUnderFlowBackgroundWithoutSurface covers a
// context that paints no background of its own: the child still belongs before
// the next flow surface, so the blue sibling covers the red layer. The context
// used to be skipped because it had no surface to insert the child after.
func TestBrowserHeadlessNegativeLayerUnderFlowBackgroundWithoutSurface(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.ctx{position:relative;z-index:0;width:200px;height:160px}
		.neg{position:absolute;left:0;top:0;width:100px;height:100px;background:#ff0000;z-index:-1}
		.flow{width:50px;height:50px;background:#0000ff}
	</style>
	<div class="ctx"><div class="neg"></div><div class="flow"></div></div>`
	h.load("negative-under-flow-background-no-surface", html)
	img := h.rasterize("negative-under-flow-background-no-surface")
	if px := headlessPixelAt(img, 30, 30); px.B < 200 || px.R > 60 {
		t.Fatalf("the in-flow blue background painted %+v, want blue over the negative red layer", px)
	}
	if px := headlessPixelAt(img, 80, 80); px.R < 200 || px.B > 60 {
		t.Fatalf("the negative layer painted %+v where no flow surface covers it, want red", px)
	}
}

// TestBrowserHeadlessNegativeLayersKeepTheirZOrder paints two negative layers
// of one flow context and a later in-flow surface. The layers paint in z
// order after the context's surface (blue -1 over red -2), and the green
// sibling paints over both.
func TestBrowserHeadlessNegativeLayersKeepTheirZOrder(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.ctx{position:relative;z-index:0;width:220px;height:180px;background:#ffffff}
		.low{position:absolute;left:0;top:0;width:100px;height:100px;background:#ff0000;z-index:-2}
		.high{position:absolute;left:0;top:0;width:60px;height:60px;background:#0000ff;z-index:-1}
		.flow{width:50px;height:50px;background:#00aa00}
	</style>
	<div class="ctx"><div class="low"></div><div class="high"></div><div class="flow"></div></div>`
	h.load("negative-layers-z-order", html)
	img := h.rasterize("negative-layers-z-order")
	if px := headlessPixelAt(img, 80, 80); px.B < 200 || px.R > 60 {
		t.Fatalf("the blue -1 layer painted %+v, want blue over the red -2 layer", px)
	}
	if px := headlessPixelAt(img, 40, 40); px.G < 120 || px.B > 60 {
		t.Fatalf("the in-flow surface painted %+v, want green over both negative layers", px)
	}
	if px := headlessPixelAt(img, 110, 110); px.R < 200 || px.B > 60 {
		t.Fatalf("the red -2 layer painted %+v, want red where the other layers do not cover it", px)
	}
}

// TestBrowserHeadlessNestedFlowContextsKeepTheirNegativeLayers puts a flow
// context inside another. The outer red layer paints under the inner green
// surface, and the inner blue layer paints over that surface, so each context
// keeps its own negative child at its own place.
func TestBrowserHeadlessNestedFlowContextsKeepTheirNegativeLayers(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.outer{position:relative;z-index:0;width:200px;height:180px;background:#ffffff}
		.outer .neg{position:absolute;left:0;top:0;width:100px;height:100px;background:#ff0000;z-index:-1}
		.inner{position:relative;z-index:0;width:60px;height:60px;background:#00aa00}
		.inner .neg{position:absolute;left:0;top:0;width:30px;height:30px;background:#0000ff;z-index:-1}
	</style>
	<div class="outer"><div class="neg"></div><div class="inner"><div class="neg"></div></div></div>`
	h.load("negative-nested-flow-contexts", html)
	img := h.rasterize("negative-nested-flow-contexts")
	if px := headlessPixelAt(img, 20, 20); px.B < 200 || px.R > 60 {
		t.Fatalf("the inner context's blue layer painted %+v, want blue over the inner green surface", px)
	}
	if px := headlessPixelAt(img, 70, 70); px.G < 120 || px.B > 60 {
		t.Fatalf("the inner context surface painted %+v, want green over the outer red layer", px)
	}
	if px := headlessPixelAt(img, 120, 120); px.R < 200 || px.B > 60 {
		t.Fatalf("the outer context's red layer painted %+v where the inner context does not cover it, want red", px)
	}
}

// TestBrowserHeadlessNegativeLayerPaintsOverItsContextBorder checks the whole
// surface rule: the context's background and border paint before its negative
// child, so the red layer covers the black border where it overlaps it, the
// border still shows where the layer does not reach, and the later blue sibling
// paints over the red layer.
func TestBrowserHeadlessNegativeLayerPaintsOverItsContextBorder(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.ctx{position:relative;z-index:0;width:100px;height:100px;padding-top:40px;background:#ffffff;border-right:10px solid #000000}
		.neg{position:absolute;left:0;top:0;width:120px;height:70px;background:#ff0000;z-index:-1}
		.flow{width:200px;height:20px;background:#0000ff}
	</style>
	<div class="ctx"><div class="neg"></div><div class="flow"></div></div>`
	_, layout := h.load("negative-over-context-border", html)
	moved := false
	for i := range layout.Rects {
		if layout.Rects[i].FlowBorder {
			moved = true
		}
	}
	if !moved {
		t.Fatal("the context border was not moved into the flow's surface pass")
	}
	img := h.rasterize("negative-over-context-border")
	if px := headlessPixelAt(img, 148, 15); px.R < 200 || px.G > 60 || px.B > 60 {
		t.Fatalf("the negative layer painted %+v over the context border, want red", px)
	}
	if px := headlessPixelAt(img, 148, 135); px.R > 60 || px.G > 60 || px.B > 60 {
		t.Fatalf("the context border painted %+v where the negative layer does not reach, want black", px)
	}
	if px := headlessPixelAt(img, 75, 82); px.B < 200 || px.R > 60 {
		t.Fatalf("the in-flow blue background painted %+v, want blue over the negative layer", px)
	}
}

// TestBrowserHeadlessNegativeLayerPaintsOverBorderWithoutBackground covers
// the same border rule when the context has no background. Its only surface is
// the border, so the border must paint before the negative child and before
// the next in-flow surface.
func TestBrowserHeadlessNegativeLayerPaintsOverBorderWithoutBackground(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.ctx{position:relative;z-index:0;width:100px;height:100px;padding-top:40px;border-right:10px solid #000000}
		.neg{position:absolute;left:0;top:0;width:120px;height:70px;background:#ff0000;z-index:-1}
		.flow{width:200px;height:20px;background:#0000ff}
	</style>
	<div class="ctx"><div class="neg"></div><div class="flow"></div></div>`
	_, layout := h.load("negative-over-border-no-surface", html)
	moved := false
	for i := range layout.Rects {
		if layout.Rects[i].FlowBorder {
			moved = true
		}
	}
	if !moved {
		t.Fatal("the border-only context border was not moved into the flow's surface pass")
	}
	img := h.rasterize("negative-over-border-no-surface")
	if px := headlessPixelAt(img, 148, 15); px.R < 200 || px.G > 60 || px.B > 60 {
		t.Fatalf("the negative layer painted %+v over the context border, want red", px)
	}
	if px := headlessPixelAt(img, 148, 135); px.R > 60 || px.G > 60 || px.B > 60 {
		t.Fatalf("the context border painted %+v where the negative layer does not reach, want black", px)
	}
	if px := headlessPixelAt(img, 75, 82); px.B < 200 || px.R > 60 {
		t.Fatalf("the in-flow blue background painted %+v, want blue over the negative layer", px)
	}
}

// TestBrowserHeadlessTwoFlowContextsKeepTheirOwnInsertion puts two border-only
// contexts at one surface point: their borders and negative layers must stay
// in tree order, so the second border paints over the first context's red
// layer and the second green layer paints over the red one.
func TestBrowserHeadlessTwoFlowContextsKeepTheirOwnInsertion(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.ctx{position:relative;z-index:0;width:100px;height:40px;border-right:10px solid #000000}
		.b{margin-top:-20px}
		.neg{position:absolute;left:0;top:0;width:120px;height:40px;background:#ff0000;z-index:-1}
		.a .neg{height:200px}
		.b .bneg{width:80px;background:#00aa00}
		.flow{width:200px;height:20px;background:#0000ff}
	</style>
	<div class="ctx a"><div class="neg"></div></div>
	<div class="ctx b"><div class="neg bneg"></div></div>
	<div class="flow"></div>`
	_, layout := h.load("negative-two-flow-contexts", html)
	moved := 0
	for i := range layout.Rects {
		if layout.Rects[i].FlowBorder {
			moved++
		}
	}
	if moved != 2 {
		t.Fatalf("moved %d context borders, want both", moved)
	}
	img := h.rasterize("negative-two-flow-contexts")
	if px := headlessPixelAt(img, 148, 15); px.R < 200 || px.G > 60 || px.B > 60 {
		t.Fatalf("the first negative layer painted %+v over its context border, want red", px)
	}
	if px := headlessPixelAt(img, 148, 100); px.R > 60 || px.G > 60 || px.B > 60 {
		t.Fatalf("the second context border painted %+v over the first negative layer, want black", px)
	}
	if px := headlessPixelAt(img, 75, 100); px.G < 120 || px.R > 60 {
		t.Fatalf("the second negative layer painted %+v over the first, want green", px)
	}
	if px := headlessPixelAt(img, 75, 160); px.B < 200 || px.R > 60 {
		t.Fatalf("the in-flow blue background painted %+v, want blue over the negative layers", px)
	}
}

// TestBrowserHeadlessNegativeLayerInsidePositionedLayer puts a flow context
// with a negative child inside an absolutely positioned layer. The layer paints
// green, the context white with a black right border, the red negative layer
// covers that border, and the blue in-flow sibling paints over the red layer.
// The surface grouping must use the layer's own paint lists: the page-level
// linker cannot see the context's background inside the layer.
func TestBrowserHeadlessNegativeLayerInsidePositionedLayer(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff;font-size:20px}
		.wrap{position:absolute;left:20px;top:20px;width:300px;height:260px;background:#00aa00;color:#ffffff}
		.ctx{position:relative;z-index:0;width:200px;height:160px;background:#ffffff;border-right:10px solid #000000}
		.neg{position:absolute;left:100px;top:100px;width:300px;height:250px;background:#ff0000;z-index:-1}
		.flow{width:250px;height:40px;background:#0000ff}
	</style>
	<div class="wrap"><div class="ctx">CTX<div class="neg"></div><div class="flow">FLOW</div></div></div>`
	_, layout := h.load("negative-inside-positioned-layer", html)
	layer, child, attached := -1, -1, 0
	for i := range layout.Floats {
		f := &layout.Floats[i]
		if f.FlowNegative {
			child = i
			if f.ParentLayer > 0 {
				layer = -1
				for j := range layout.Floats {
					if layout.Floats[j].Layer == f.ParentLayer && !layout.Floats[j].FlowNegative {
						layer = j
					}
				}
			}
		}
	}
	if child < 0 || layer < 0 {
		t.Fatalf("negative child (found %d) or its positioned layer (found %d) missing", child, layer)
	}
	owned := &layout.Floats[layer]
	img := h.rasterize("negative-inside-positioned-layer")
	if px := headlessPixelAt(img, 400, 50); px.G < 120 || px.R > 60 || px.B > 60 {
		t.Fatalf("the positioned layer painted %+v, want green outside the context surface", px)
	}
	if px := headlessPixelAt(img, 334, 80); px.R > 60 || px.G > 60 || px.B > 60 {
		t.Fatalf("the context border inside the layer painted %+v, want black", px)
	}
	if px := headlessPixelAt(img, 86, 250); px.R < 200 || px.G < 200 || px.B < 200 {
		t.Fatalf("the context background inside the layer painted %+v, want white", px)
	}
	if px := headlessPixelAt(img, 200, 200); px.R < 200 || px.G > 60 || px.B > 60 {
		t.Fatalf("the negative layer painted %+v, want red", px)
	}
	if px := headlessPixelAt(img, 323, 200); px.R < 200 || px.G > 60 || px.B > 60 {
		t.Fatalf("the negative layer painted %+v over the context border, want red", px)
	}
	if px := headlessPixelAt(img, 200, 300); px.B < 200 || px.R > 60 {
		t.Fatalf("the in-flow sibling painted %+v, want blue over the negative layer", px)
	}
	if px := headlessPixelAt(img, 330, 300); px.B < 200 || px.R > 60 {
		t.Fatalf("the in-flow sibling painted %+v over the border and negative layer, want blue", px)
	}
	for _, list := range owned.FlowBefore {
		attached += len(list)
	}
	for _, list := range owned.FlowAfter {
		attached += len(list)
	}
	attached += len(owned.FlowEnd)
	if attached == 0 {
		t.Fatal("the layer did not receive the context's border and negative child insertion")
	}
	moved := false
	for i := range owned.Rects {
		if owned.Rects[i].FlowBorder {
			moved = true
		}
	}
	if !moved {
		t.Fatal("the context border inside the layer was not moved into its surface pass")
	}
}

// TestBrowserHeadlessLayerOwnedSurfaceStaysOffThePage puts a surface in a
// transparent positioned layer. The layer paints its context, but the page
// must not paint a second copy at the flow's coordinates outside the layer.
func TestBrowserHeadlessLayerOwnedSurfaceStaysOffThePage(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.wrap{position:absolute;left:20px;top:20px;width:300px;height:200px}
		.ctx{position:relative;z-index:0;width:200px;height:160px;background:#00ff00;border-right:10px solid #000000}
		.neg{position:absolute;left:100px;top:100px;width:300px;height:100px;background:#ff0000;z-index:-1}
	</style>
	<div class="wrap"><div class="ctx">CTX<div class="neg"></div></div></div>`
	_, layout := h.load("layer-owned-surface", html)
	marked := 0
	for i := range layout.Backgrounds {
		if layout.Backgrounds[i].InLayer {
			marked++
		}
	}
	if marked == 0 {
		t.Fatal("the layer-owned page backgrounds were not marked for suppression")
	}
	img := h.rasterize("layer-owned-surface")
	if px := headlessPixelAt(img, 20, 50); px.R < 200 || px.G < 200 || px.B < 200 {
		t.Fatalf("the page painted %+v outside the transparent layer, want paper", px)
	}
	if px := headlessPixelAt(img, 50, 50); px.G < 150 || px.R > 80 || px.B > 80 {
		t.Fatalf("the layer surface painted %+v, want green", px)
	}
	if px := headlessPixelAt(img, 334, 80); px.R > 60 || px.G > 60 || px.B > 60 {
		t.Fatalf("the context border painted %+v, want black", px)
	}
	if px := headlessPixelAt(img, 323, 200); px.R < 200 || px.G > 60 || px.B > 60 {
		t.Fatalf("the negative child painted %+v, want red", px)
	}
}

// headlessPositiveLayer is the one float a fixture draws with a positive
// z-index inside host: the badge the fixtures paint blue. host itself has a
// positive z-index as well, so the badge is the one that names it.
func headlessPositiveLayer(t *testing.T, layout *webLayout, host *webFloat) (*webFloat, int) {
	t.Helper()
	for i := range layout.Floats {
		f := &layout.Floats[i]
		if f != host && f.Z > 0 && (host == nil || f.Key.hasPrefix(host.Key)) {
			return f, i
		}
	}
	t.Fatal("the fixture has no positive layer inside the bar")
	return nil, -1
}

// headlessPositiveRect maps the badge's blue surface to screen coordinates
// inside the pinned bar that paints it.
func headlessPositiveRect(host, badge *webFloat, top int32, view sdl.Rect) sdl.Rect {
	for _, b := range badge.Backgrounds {
		if b.Color.B > 200 && b.Color.R < 60 && b.Color.G < 60 {
			return sdl.Rect{
				X: view.X + badge.X + b.Rect.X,
				Y: top + (badge.Y - host.Y) + b.Rect.Y,
				W: b.Rect.W,
				H: b.Rect.H,
			}
		}
	}
	return sdl.Rect{}
}

// TestBrowserHeadlessPositiveLayerKeepsTheBarsTextOnTop puts a blue z-index:2
// badge inside a z-index:-1 layer, two flow contexts down in a fixed bar, and
// writes the bar's words in the bar's own flow. CSS paints a stacking
// context as one unit, so the negative layer's whole subtree (the badge with
// it) paints before the bar's words: the words stay readable on the badge.
// The reader used to give every child of a pinned bar the bar's own stacking
// key, which dropped the chain the link pass needs and painted the badge over
// the words.
func TestBrowserHeadlessPositiveLayerKeepsTheBarsTextOnTop(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff;font:20px/30px sans-serif}
		.bar{position:fixed;left:0;top:0;width:400px;height:100px;background:#00aa00;padding-left:10px;z-index:10}
		.barctx{position:relative;z-index:0;width:380px;height:80px}
		.neg{position:absolute;left:0;top:0;width:360px;height:70px;background:#ff0000;z-index:-1}
		.ctx{position:relative;z-index:0;left:0;top:0;width:320px;height:60px}
		.badge{position:absolute;left:0;top:0;width:100px;height:50px;background:#0000ff;z-index:2}
		.pad{height:3000px;background:#ffffff}
	</style>
	<div class="bar"><div class="barctx">BAR<div class="neg"><div class="ctx"><div class="badge"></div></div></div></div></div><div class="pad"></div>`
	scrollRows := 20
	doc, layout := h.load("positive-in-pinned-bar", html)
	h.paintPage(doc, layout, scrollRows)
	img := h.rasterize("positive-in-pinned-bar")

	glow, _ := headlessNegativeLayer(t, layout)
	host, top, pinned := headlessNegativeHost(h, layout, glow, scrollRows)
	if host == nil || !pinned {
		t.Fatal("the fixed bar does not paint its negative layer on screen")
	}
	badge, _ := headlessPositiveLayer(t, layout, host)
	if stayed := badge.Key.hasPrefix(host.Key); !stayed {
		t.Fatalf("the badge lost the bar's stacking chain: badge %v, bar %v", badge.Key, host.Key)
	}
	if !badge.Nested || badge.FlowNegative {
		t.Fatalf("the badge is not painted inside the negative layer's pass: nested=%v flowNegative=%v phase=%d",
			badge.Nested, badge.FlowNegative, badge.Phase)
	}

	badgeRect := headlessPositiveRect(host, badge, top, h.pageRect())
	if badgeRect != (sdl.Rect{}) {
		if blue := headlessPixelsInRect(img, badgeRect, headlessNegativeBlue); blue == 0 {
			t.Fatalf("the badge does not paint at %+v", badgeRect)
		}
		if red := headlessPixelsInRect(img, badgeRect, headlessNegativeRed); red != 0 {
			t.Fatalf("the negative layer shows through the badge: %d red pixels in %+v", red, badgeRect)
		}
	}
	band := headlessBarWordBand(h.pageRect(), host, top)
	if dark := headlessPixelsInRect(img, band, headlessNegativeDark); dark == 0 {
		t.Fatalf("the fixed bar's words do not paint over the badge in %+v (badge %+v)", band, badgeRect)
	}
}

// TestBrowserHeadlessPositiveLayerSitsUnderAHigherLabel is the control for the
// test above: the same badge, but the bar's words are in a z-index:5 context.
// CSS paints that context after the negative layer that holds the badge, so
// the words cover the badge. A renderer that only flattens the badge onto the
// bar would pass the first test and fail this one.
func TestBrowserHeadlessPositiveLayerSitsUnderAHigherLabel(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff;font:20px/30px sans-serif}
		.bar{position:fixed;left:0;top:0;width:400px;height:100px;background:#00aa00;padding-left:10px;z-index:10}
		.barctx{position:relative;z-index:0;width:380px;height:80px}
		.label{position:relative;z-index:5;width:300px;height:40px;background:#00aa00}
		.neg{position:absolute;left:0;top:0;width:360px;height:70px;background:#ff0000;z-index:-1}
		.ctx{position:relative;z-index:0;left:0;top:0;width:320px;height:60px}
		.badge{position:absolute;left:0;top:0;width:100px;height:50px;background:#0000ff;z-index:2}
		.pad{height:3000px;background:#ffffff}
	</style>
	<div class="bar"><div class="barctx"><div class="label">BAR</div><div class="neg"><div class="ctx"><div class="badge"></div></div></div></div></div><div class="pad"></div>`
	scrollRows := 20
	doc, layout := h.load("positive-under-higher-label", html)
	h.paintPage(doc, layout, scrollRows)
	img := h.rasterize("positive-under-higher-label")

	glow, _ := headlessNegativeLayer(t, layout)
	host, top, pinned := headlessNegativeHost(h, layout, glow, scrollRows)
	if host == nil || !pinned {
		t.Fatal("the fixed bar does not paint its negative layer on screen")
	}
	badge, _ := headlessPositiveLayer(t, layout, host)
	if stayed := badge.Key.hasPrefix(host.Key); !stayed {
		t.Fatalf("the badge lost the bar's stacking chain: badge %v, bar %v", badge.Key, host.Key)
	}
	badgeRect := headlessPositiveRect(host, badge, top, h.pageRect())
	if badgeRect == (sdl.Rect{}) {
		t.Fatal("the badge has no blue surface to check")
	}
	if dark := headlessPixelsInRect(img, badgeRect, headlessNegativeDark); dark == 0 {
		t.Fatalf("the z-index:5 label does not paint over the z-index:2 badge in %+v", badgeRect)
	}
	if blue := headlessPixelsInRect(img, badgeRect, headlessNegativeBlue); blue != 0 {
		t.Fatalf("the badge still shows under the higher label: %d blue pixels in %+v", blue, badgeRect)
	}
}

// TestBrowserHeadlessPositiveLayerInPinnedStickyBar is the sticky copy of the
// rule above. The badge must move with the pinned bar, stay under its words,
// and not be copied flat into the bar: a second copy would paint it at the
// bar's place without the negative layer's order.
func TestBrowserHeadlessPositiveLayerInPinnedStickyBar(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff;font:20px/30px sans-serif}
		.pre{height:600px;background:#eeeeee}
		.bar{position:sticky;top:0;left:0;width:400px;height:100px;background:#00aa00;padding-left:10px;z-index:10}
		.barctx{position:relative;z-index:0;width:380px;height:80px}
		.neg{position:absolute;left:0;top:0;width:360px;height:70px;background:#ff0000;z-index:-1}
		.ctx{position:relative;z-index:0;left:0;top:0;width:320px;height:60px}
		.badge{position:absolute;left:0;top:0;width:100px;height:50px;background:#0000ff;z-index:2}
		.pad{height:2000px;background:#ffffff}
	</style>
	<div class="pre"></div><div class="bar"><div class="barctx">BAR<div class="neg"><div class="ctx"><div class="badge"></div></div></div></div></div><div class="pad"></div>`
	doc, layout := h.load("positive-in-pinned-sticky-bar", html)
	glow, _ := headlessNegativeLayer(t, layout)
	if glow.StickyIndex <= 0 {
		t.Fatalf("the negative layer is not carried by the sticky copy: sticky=%d", glow.StickyIndex)
	}
	sticky := &layout.Stickies[glow.StickyIndex-1]
	scrollRows := int(sticky.Y/layout.RowH) + 5
	host, top, pinned := headlessNegativeHost(h, layout, glow, scrollRows)
	if host == nil || !pinned {
		t.Fatalf("the sticky bar is not pinned at row %d (bar page Y %d)", scrollRows, sticky.Y)
	}
	badge, _ := headlessPositiveLayer(t, layout, host)
	if !badge.Nested || badge.FlowNegative {
		t.Fatalf("the badge is not painted inside the negative layer's pass: nested=%v flowNegative=%v phase=%d",
			badge.Nested, badge.FlowNegative, badge.Phase)
	}
	if !badge.Key.hasPrefix(host.Key) {
		t.Fatalf("the badge lost the bar's stacking chain: badge %v, bar %v", badge.Key, host.Key)
	}
	for _, bg := range host.Backgrounds {
		if bg.Color.B > 200 && bg.Color.R < 60 && bg.Color.G < 60 {
			t.Fatalf("the badge is copied flat into the sticky bar at %+v", bg.Rect)
		}
	}
	h.paintPage(doc, layout, scrollRows)
	img := h.rasterize("positive-in-pinned-sticky-bar")
	badgeRect := headlessPositiveRect(host, badge, top, h.pageRect())
	if headlessPixelsInRect(img, badgeRect, headlessNegativeBlue) == 0 {
		t.Fatalf("the badge does not paint in the pinned sticky bar (%+v)", badgeRect)
	}
	if headlessPixelsInRect(img, headlessBarWordBand(h.pageRect(), host, top), headlessNegativeDark) == 0 {
		t.Fatal("the sticky bar's words do not paint over the badge")
	}
	view := h.pageRect()
	barBottom := top
	for _, bg := range host.Backgrounds {
		if bg.Color.G > 120 && bg.Color.R < 60 && bg.Color.B < 60 {
			barBottom = max(barBottom, top+bg.Rect.Y+bg.Rect.H)
		}
	}
	below := sdl.Rect{X: view.X, Y: barBottom, W: view.W, H: max(view.Y+view.H-barBottom, 0)}
	if red := headlessPixelsInRect(img, below, headlessNegativeRed); red != 0 {
		t.Fatalf("the sticky bar's negative layer paints below the pinned bar (%d red pixels in %+v)", red, below)
	}
	if blue := headlessPixelsInRect(img, below, headlessNegativeBlue); blue != 0 {
		t.Fatalf("the badge paints below the pinned bar (%d blue pixels in %+v)", blue, below)
	}
}

// headlessNegativeLayer is the one float a fixture draws with a negative
// z-index.
func headlessNegativeLayer(t *testing.T, layout *webLayout) (*webFloat, int) {
	t.Helper()
	for i := range layout.Floats {
		if layout.Floats[i].Z < 0 {
			return &layout.Floats[i], i
		}
	}
	t.Fatal("the fixture has no negative layer")
	return nil, -1
}

// headlessNegativeHost is the pinned bar that paints child on screen: the
// sticky copy the link pass attached it to, or the fixed bar layer above it.
func headlessNegativeHost(h *headlessBrowser, layout *webLayout, child *webFloat, scrollRows int) (*webFloat, int32, bool) {
	if child == nil {
		return nil, 0, false
	}
	view := h.pageRect()
	offset := int32(scrollRows) * layout.RowH
	if child.StickyIndex > 0 && child.StickyIndex <= len(layout.Stickies) {
		host := &layout.Stickies[child.StickyIndex-1]
		top, pinned := webStickyPinnedTop(host, view, offset)
		return host, top, pinned
	}
	for i := range layout.Floats {
		f := &layout.Floats[i]
		if f.Pin != webPinNone && f.Layer != 0 && f.Layer == child.ParentLayer {
			return f, webLayerTop(f, view, offset), true
		}
	}
	return nil, 0, false
}

// headlessRedBackground is the child's red surface, the one the fixtures
// paint with `background:#ff0000`.
func headlessRedBackground(child *webFloat) webBackgroundPaint {
	for _, b := range child.Backgrounds {
		if b.Color.R > 200 && b.Color.G < 60 && b.Color.B < 60 {
			return b
		}
	}
	return webBackgroundPaint{}
}

// headlessNegativePageRect maps a child's red surface to screen coordinates at
// its page place, with the page scrolled offset rows.
func headlessNegativePageRect(child *webFloat, view sdl.Rect, offset int32) sdl.Rect {
	bg := headlessRedBackground(child)
	return sdl.Rect{
		X: view.X + child.X + bg.Rect.X,
		Y: view.Y + child.Y + bg.Rect.Y - offset,
		W: bg.Rect.W,
		H: bg.Rect.H,
	}
}

// headlessNegativeRect maps a child's red surface to screen coordinates: the
// bar's top plus the child's place inside the bar.
func headlessNegativeRect(host, child *webFloat, top int32, view sdl.Rect) sdl.Rect {
	bg := headlessRedBackground(child)
	return sdl.Rect{
		X: view.X + child.X + bg.Rect.X,
		Y: top + (child.Y - host.Y) + bg.Rect.Y,
		W: bg.Rect.W,
		H: bg.Rect.H,
	}
}

// headlessHostBorder maps the bar's own border to screen coordinates.
func headlessHostBorder(host *webFloat, top int32, view sdl.Rect) (sdl.Rect, bool) {
	for i := range host.Rects {
		r := &host.Rects[i]
		if r.IsBorder && r.BoxID == host.Root {
			return sdl.Rect{X: view.X + host.X + r.Rect.X, Y: top + r.Rect.Y, W: r.Rect.W, H: r.Rect.H}, true
		}
	}
	return sdl.Rect{}, false
}

// headlessBarWordBand is the top-left part of the bar where its first words
// paint, derived from the bar's own rectangle.
func headlessBarWordBand(view sdl.Rect, host *webFloat, top int32) sdl.Rect {
	return sdl.Rect{X: view.X + host.X + 8, Y: top + 4, W: min(160, host.W-16), H: min(30, host.H-8)}
}

// headlessChildSurfaceBand is the strip of the bar just below the child, where
// its own colour must still paint.
func headlessChildSurfaceBand(child sdl.Rect) sdl.Rect {
	return sdl.Rect{X: child.X + 20, Y: child.Y + child.H + 3, W: min(60, child.W-20), H: 8}
}

func headlessNegativeDark(c color.NRGBA) bool  { return c.R < 100 && c.G < 100 && c.B < 100 }
func headlessNegativeRed(c color.NRGBA) bool   { return c.R > 200 && c.G < 60 && c.B < 60 }
func headlessNegativeWhite(c color.NRGBA) bool { return c.R > 200 && c.G > 200 && c.B > 200 }
func headlessNegativeGreen(c color.NRGBA) bool { return c.G > 120 && c.R < 60 && c.B < 60 }
func headlessNegativeBlue(c color.NRGBA) bool  { return c.B > 200 && c.R < 60 && c.G < 60 }

// TestBrowserHeadlessNegativeLayerStaysUnderFixedBarText puts a negative
// layer in a flow context inside a fixed bar. The bar is a stacking context,
// so CSS paints its background and border, then the negative layer, then its
// words. The reader gave every child of a pinned bar the bar's own key, so the
// red layer painted after the bar's text and covered it. The layer must stay
// with the bar on screen as well.
func TestBrowserHeadlessNegativeLayerStaysUnderFixedBarText(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff;font:20px/30px sans-serif}
		.bar{position:fixed;left:0;top:0;width:400px;height:80px;background:#ffffff;border-right:10px solid #0000ff;padding-left:10px;z-index:10}
		.ctx{position:relative;z-index:0;width:380px;height:70px}
		.neg{position:absolute;left:0;top:0;width:900px;height:60px;background:#ff0000;z-index:-1}
		.pad{height:3000px;background:#ffffff}
	</style>
	<div class="bar"><div class="ctx">BAR<div class="neg"></div></div></div><div class="pad"></div>`
	doc, layout := h.load("negative-under-fixed-bar-text", html)
	// The bar is pinned, so the layer has to stay at the bar's place after the
	// page scrolls: at its page place it would be above the screen.
	scrollRows := 20
	h.paintPage(doc, layout, scrollRows)
	img := h.rasterize("negative-under-fixed-bar-text-scrolled")
	child, _ := headlessNegativeLayer(t, layout)
	if !child.FlowNegative || child.ParentLayer == 0 {
		t.Fatalf("the fixed bar's context child is not attached to its layer: flowNegative=%v parent=%d", child.FlowNegative, child.ParentLayer)
	}
	host, top, pinned := headlessNegativeHost(h, layout, child, scrollRows)
	if host == nil || !pinned {
		t.Fatal("the fixed bar does not paint its negative child on screen")
	}
	childRect := headlessNegativeRect(host, child, top, h.pageRect())
	border, ok := headlessHostBorder(host, top, h.pageRect())
	if !ok {
		t.Fatal("the fixed bar has no own border to check")
	}
	if headlessPixelsInRect(img, headlessBarWordBand(h.pageRect(), host, top), headlessNegativeDark) == 0 {
		t.Fatal("the fixed bar's words do not paint over its negative layer")
	}
	// The bar's background and border paint first, then the child over
	// them, then the words. The border still shows where the child ends.
	bx, by := border.X+border.W/2, childRect.Y+childRect.H/2
	if bx < childRect.X || bx >= childRect.X+childRect.W || by < border.Y || by >= border.Y+border.H {
		t.Fatalf("the negative layer does not reach the fixed bar's border (child %+v, border %+v)", childRect, border)
	}
	if px := headlessPixelAt(img, bx, by); !headlessNegativeRed(px) {
		t.Fatalf("the negative layer does not paint over the fixed bar's border at %d,%d: %+v (border %+v)", bx, by, px, border)
	}
	under := childRect.Y + childRect.H + 3
	if under < border.Y+border.H {
		if px := headlessPixelAt(img, bx, under); !headlessNegativeBlue(px) {
			t.Fatalf("the fixed bar's border does not show below its negative layer at %d,%d: %+v (border %+v)", bx, under, px, border)
		}
	}
	if headlessPixelsInRect(img, headlessChildSurfaceBand(childRect), headlessNegativeWhite) == 0 {
		t.Fatalf("the fixed bar's surface does not paint under its negative layer below %+v", childRect)
	}
}

// TestBrowserHeadlessNegativeChildStaysInsideFixedBar covers the direct shape:
// a z-index: -1 child of the fixed bar itself. Its key stays one level below
// the bar's, so the bar paints it after its background and border and before
// its words, as CSS stacks a negative context.
func TestBrowserHeadlessNegativeChildStaysInsideFixedBar(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff;font:20px/30px sans-serif}
		.bar{position:fixed;left:0;top:0;width:400px;height:80px;background:#00aa00;border-right:10px solid #0000ff;padding-left:10px;z-index:10}
		.neg{position:absolute;left:0;top:0;width:900px;height:60px;background:#ff0000;z-index:-1}
		.pad{height:3000px;background:#ffffff}
	</style>
	<div class="bar">BAR<div class="neg"></div></div><div class="pad"></div>`
	doc, layout := h.load("negative-child-in-fixed-bar", html)
	scrollRows := 20
	h.paintPage(doc, layout, scrollRows)
	img := h.rasterize("negative-child-in-fixed-bar")
	child, _ := headlessNegativeLayer(t, layout)
	if !child.Nested || child.ParentLayer == 0 {
		t.Fatalf("the negative child of the fixed bar is not painted inside it: nested=%v parent=%d", child.Nested, child.ParentLayer)
	}
	host, top, pinned := headlessNegativeHost(h, layout, child, scrollRows)
	if host == nil || !pinned {
		t.Fatal("the fixed bar does not paint its negative child on screen")
	}
	childRect := headlessNegativeRect(host, child, top, h.pageRect())
	border, ok := headlessHostBorder(host, top, h.pageRect())
	if !ok {
		t.Fatal("the fixed bar has no own border to check")
	}
	if headlessPixelsInRect(img, headlessBarWordBand(h.pageRect(), host, top), headlessNegativeDark) == 0 {
		t.Fatal("the fixed bar's words do not paint over its negative child")
	}
	bx, by := border.X+border.W/2, childRect.Y+childRect.H/2
	if bx < childRect.X || bx >= childRect.X+childRect.W || by < border.Y || by >= border.Y+border.H {
		t.Fatalf("the negative child does not reach the fixed bar's border (child %+v, border %+v)", childRect, border)
	}
	if px := headlessPixelAt(img, bx, by); !headlessNegativeRed(px) {
		t.Fatalf("the negative child does not paint over the fixed bar's border at %d,%d: %+v (border %+v)", bx, by, px, border)
	}
	under := childRect.Y + childRect.H + 3
	if under < border.Y+border.H {
		if px := headlessPixelAt(img, bx, under); !headlessNegativeBlue(px) {
			t.Fatalf("the fixed bar's border does not show below its negative child at %d,%d: %+v (border %+v)", bx, under, px, border)
		}
	}
	if headlessPixelsInRect(img, headlessChildSurfaceBand(childRect), headlessNegativeGreen) == 0 {
		t.Fatalf("the fixed bar's green surface does not paint under its negative child below %+v", childRect)
	}
}

// TestBrowserHeadlessNegativeLayerStaysUnderStickyBarText puts a negative
// layer in a flow context inside a sticky bar and scrolls it into its pinned
// place. The bar's copied paint lists used to include the red layer, so the
// bar's own border painted over it; the copy now leaves the layer out and the
// link pass attaches it to the copy's surface pass: background and border,
// then the layer, then the words, all at the bar's pinned place.
func TestBrowserHeadlessNegativeLayerStaysUnderStickyBarText(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff;font:20px/30px sans-serif}
		.pre{height:600px;background:#eeeeee}
		.bar{position:sticky;top:0;left:0;width:400px;height:100px;background:#ffffff;border-right:10px solid #000000;padding-left:10px;z-index:10}
		.ctx{position:relative;z-index:0;width:380px;height:90px}
		.neg{position:absolute;left:0;top:0;width:900px;height:60px;background:#ff0000;z-index:-1}
		.pad{height:2000px;background:#ffffff}
	</style>
	<div class="pre"></div><div class="bar"><div class="ctx">BAR<div class="neg"></div></div></div><div class="pad"></div>`
	doc, layout := h.load("negative-under-sticky-bar-text", html)
	child, _ := headlessNegativeLayer(t, layout)
	if child.StickyIndex <= 0 || !child.FlowNegative {
		t.Fatalf("the sticky bar's negative layer is not in its copy's surface pass: sticky=%d flowNegative=%v", child.StickyIndex, child.FlowNegative)
	}
	sticky := &layout.Stickies[child.StickyIndex-1]
	scrollRows := int(sticky.Y/layout.RowH) + 5
	h.paintPage(doc, layout, scrollRows)
	img := h.rasterize("negative-under-sticky-bar-text-scrolled")
	host, top, pinned := headlessNegativeHost(h, layout, child, scrollRows)
	if host == nil || !pinned {
		t.Fatalf("the sticky bar is not pinned at row %d (bar page Y %d)", scrollRows, sticky.Y)
	}
	childRect := headlessNegativeRect(host, child, top, h.pageRect())
	border, ok := headlessHostBorder(host, top, h.pageRect())
	if !ok {
		t.Fatal("the sticky copy has no own border to check")
	}
	if headlessPixelsInRect(img, headlessBarWordBand(h.pageRect(), host, top), headlessNegativeDark) == 0 {
		t.Fatal("the sticky bar's words do not paint over its negative layer")
	}
	// A point on the bar's border that the child covers: the child paints
	// over it, so the border is under the negative layer inside the pinned
	// copy.
	bx, by := border.X+border.W/2, childRect.Y+childRect.H/2
	if bx < childRect.X || bx >= childRect.X+childRect.W || by < border.Y || by >= border.Y+border.H {
		t.Fatalf("the negative layer does not reach the bar's border (child %+v, border %+v)", childRect, border)
	}
	if px := headlessPixelAt(img, bx, by); !headlessNegativeRed(px) {
		t.Fatalf("the negative layer does not paint over the sticky bar's border at %d,%d: %+v (border %+v)", bx, by, px, border)
	}
	if headlessPixelsInRect(img, headlessChildSurfaceBand(childRect), headlessNegativeWhite) == 0 {
		t.Fatalf("the sticky bar's surface does not paint under its negative layer below %+v", childRect)
	}
}

// TestBrowserHeadlessNegativeChildStaysInsideStickyBar covers the direct shape
// for a sticky bar: the child's key stays below the bar's, the copy leaves it
// out of its flat lists, and the link pass attaches it where the bar's own
// surface is painted, so it stays pinned across the scroll.
func TestBrowserHeadlessNegativeChildStaysInsideStickyBar(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff;font:20px/30px sans-serif}
		.pre{height:600px;background:#eeeeee}
		.bar{position:sticky;top:0;left:0;width:400px;height:100px;background:#00aa00;border-right:10px solid #000000;padding-left:10px;z-index:10}
		.neg{position:absolute;left:0;top:0;width:900px;height:60px;background:#ff0000;z-index:-1}
		.pad{height:2000px;background:#ffffff}
	</style>
	<div class="pre"></div><div class="bar">BAR<div class="neg"></div></div><div class="pad"></div>`
	doc, layout := h.load("negative-child-in-sticky-bar", html)
	child, _ := headlessNegativeLayer(t, layout)
	if child.StickyIndex <= 0 || !child.FlowNegative {
		t.Fatalf("the sticky bar's negative child is not in its copy's surface pass: sticky=%d flowNegative=%v", child.StickyIndex, child.FlowNegative)
	}
	sticky := &layout.Stickies[child.StickyIndex-1]
	scrollRows := int(sticky.Y/layout.RowH) + 5
	h.paintPage(doc, layout, scrollRows)
	img := h.rasterize("negative-child-in-sticky-bar-scrolled")
	host, top, pinned := headlessNegativeHost(h, layout, child, scrollRows)
	if host == nil || !pinned {
		t.Fatalf("the sticky bar is not pinned at row %d (bar page Y %d)", scrollRows, sticky.Y)
	}
	childRect := headlessNegativeRect(host, child, top, h.pageRect())
	border, ok := headlessHostBorder(host, top, h.pageRect())
	if !ok {
		t.Fatal("the sticky copy has no own border to check")
	}
	if headlessPixelsInRect(img, headlessBarWordBand(h.pageRect(), host, top), headlessNegativeDark) == 0 {
		t.Fatal("the sticky bar's words do not paint over its negative child")
	}
	bx, by := border.X+border.W/2, childRect.Y+childRect.H/2
	if bx < childRect.X || bx >= childRect.X+childRect.W || by < border.Y || by >= border.Y+border.H {
		t.Fatalf("the negative child does not reach the bar's border (child %+v, border %+v)", childRect, border)
	}
	if px := headlessPixelAt(img, bx, by); !headlessNegativeRed(px) {
		t.Fatalf("the negative child does not paint over the sticky bar's border at %d,%d: %+v (border %+v)", bx, by, px, border)
	}
	if headlessPixelsInRect(img, headlessChildSurfaceBand(childRect), headlessNegativeGreen) == 0 {
		t.Fatalf("the sticky bar's green surface does not paint under its negative child below %+v", childRect)
	}
}

// TestBrowserHeadlessNegativeLayerInsideStickyBarLayer puts a positioned layer
// inside a sticky bar and a negative child inside that layer. Before the bar
// pins, the layer is drawn at its flow place and must paint the child there;
// when the bar pins, the layer is flat-copied into the copy, so the child needs
// its own insertion. The nested pass used to skip every layer with a sticky
// index, so the child vanished until the bar pinned.
func TestBrowserHeadlessNegativeLayerInsideStickyBarLayer(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff;font:20px/30px sans-serif}
		.pre{height:600px;background:#eeeeee}
		.bar{position:sticky;top:0;left:0;width:400px;height:100px;background:#ffffff;border-right:10px solid #000000;padding-left:10px;z-index:10}
		.layer{position:absolute;left:0;top:0;width:380px;height:80px;background:#00aa00;z-index:1}
		.neg{position:absolute;left:0;top:0;width:300px;height:50px;background:#ff0000;z-index:-1}
		.pad{height:2000px;background:#ffffff}
	</style>
	<div class="pre"></div><div class="bar">BAR<div class="layer"><div class="neg"></div></div></div><div class="pad"></div>`
	doc, layout := h.load("negative-layer-in-sticky-bar-layer", html)
	child, _ := headlessNegativeLayer(t, layout)
	if child.StickyIndex <= 0 || !child.Nested {
		t.Fatalf("the layer's negative child is not nested in the sticky bar: sticky=%d nested=%v", child.StickyIndex, child.Nested)
	}
	var layer *webFloat
	for i := range layout.Floats {
		f := &layout.Floats[i]
		if f != child && f.Z > 0 && f.Key.n+1 == child.Key.n && child.Key.hasPrefix(f.Key) {
			layer = f
		}
	}
	if layer == nil || layer.StickyIndex <= 0 {
		t.Fatalf("the positioned layer above the child is missing or not in the sticky copy: %+v", layer)
	}
	view := h.pageRect()
	// The bar is at its flow place, so the layer and its child are too.
	h.paintPage(doc, layout, 0)
	img := h.rasterize("negative-layer-in-sticky-bar-layer-unpinned")
	pageRect := headlessNegativePageRect(child, view, 0)
	if px := headlessPixelAt(img, pageRect.X+pageRect.W/2, pageRect.Y+pageRect.H/2); !headlessNegativeRed(px) {
		t.Fatalf("the negative child is not painted with its layer at the bar's flow place: %+v (rect %+v)", px, pageRect)
	}
	// Once the bar pins, the copy paints the child at the bar's screen place.
	sticky := &layout.Stickies[child.StickyIndex-1]
	scrollRows := int(sticky.Y/layout.RowH) + 5
	h.paintPage(doc, layout, scrollRows)
	img = h.rasterize("negative-layer-in-sticky-bar-layer-pinned")
	host, top, pinned := headlessNegativeHost(h, layout, child, scrollRows)
	if host == nil || !pinned {
		t.Fatalf("the sticky bar is not pinned at row %d (bar page Y %d)", scrollRows, sticky.Y)
	}
	childRect := headlessNegativeRect(host, child, top, view)
	if px := headlessPixelAt(img, childRect.X+childRect.W/2, childRect.Y+childRect.H/2); !headlessNegativeRed(px) {
		t.Fatalf("the negative child is not painted in the pinned bar: %+v (rect %+v)", px, childRect)
	}
	if headlessPixelsInRect(img, headlessBarWordBand(view, host, top), headlessNegativeDark) == 0 {
		t.Fatal("the sticky bar's words do not paint over the layer's negative child")
	}
}

// TestBrowserHeadlessPositiveChildOfNegativeLayerInFixedBar guards the other
// side of the rule: a z-index: 2 box inside the bar's negative layer stays
// painted inside the pinned bar, not in the page pass at its old page place.
func TestBrowserHeadlessPositiveChildOfNegativeLayerInFixedBar(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff;font:20px/30px sans-serif}
		.bar{position:fixed;left:0;top:0;width:400px;height:80px;background:#00aa00;border-right:10px solid #000000;padding-left:10px;z-index:10}
		.glow{position:absolute;left:0;top:0;width:300px;height:60px;background:#ff0000;z-index:-1}
		.badge{position:absolute;left:20px;top:20px;width:60px;height:40px;background:#0000ff;z-index:2}
		.pad{height:3000px;background:#ffffff}
	</style>
	<div class="bar">BAR<div class="glow"><div class="badge"></div></div></div><div class="pad"></div>`
	doc, layout := h.load("positive-child-of-negative-fixed-bar", html)
	scrollRows := 20
	h.paintPage(doc, layout, scrollRows)
	img := h.rasterize("positive-child-of-negative-fixed-bar")
	glow, _ := headlessNegativeLayer(t, layout)
	var badge *webFloat
	for i := range layout.Floats {
		if layout.Floats[i].Z == 2 {
			badge = &layout.Floats[i]
		}
	}
	if badge == nil {
		t.Fatal("the fixture has no positive badge layer")
	}
	host, top, pinned := headlessNegativeHost(h, layout, glow, scrollRows)
	if host == nil || !pinned {
		t.Fatal("the fixed bar does not paint the negative layer on screen")
	}
	view := h.pageRect()
	glowRect := headlessNegativeRect(host, glow, top, view)
	if headlessPixelsInRect(img, glowRect, headlessNegativeRed) == 0 {
		t.Fatalf("the negative layer does not paint inside the fixed bar (%+v)", glowRect)
	}
	bg := badge.Backgrounds[0]
	badgeRect := sdl.Rect{
		X: view.X + badge.X + bg.Rect.X,
		Y: top + (badge.Y - host.Y) + bg.Rect.Y,
		W: bg.Rect.W,
		H: bg.Rect.H,
	}
	if headlessPixelsInRect(img, badgeRect, headlessNegativeBlue) == 0 {
		t.Fatalf("the positive badge does not paint inside the pinned bar (%+v)", badgeRect)
	}
}

// TestBrowserHeadlessNegativeLayerStaysOverItsContextSurface is the other
// half of the rule: the context's own background paints before the negative
// layer, so a context with no in-flow sibling shows the red layer above its
// white surface.
func TestBrowserHeadlessNegativeLayerStaysOverItsContextSurface(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.ctx{position:relative;z-index:0;width:200px;height:160px;background:#ffffff}
		.neg{position:absolute;left:10px;top:10px;width:100px;height:100px;background:#ff0000;z-index:-1}
	</style>
	<div class="ctx"><div class="neg"></div></div>`
	h.load("negative-over-context-surface", html)
	img := h.rasterize("negative-over-context-surface")
	if px := headlessPixelAt(img, 30, 30); px.R < 200 || px.B > 60 {
		t.Fatalf("the negative layer painted %+v over its context's white surface, want red", px)
	}
	if px := headlessPixelAt(img, 260, 220); px.R < 200 || px.G < 200 || px.B < 200 {
		t.Fatalf("the context's own surface painted %+v outside the negative layer, want white", px)
	}
}
