package main

// webpage_layers_nested_effects_test.go covers the paint of a positioned layer
// that sits inside another positioned layer — a badge on a card, a dropdown in
// a header, an overlay over a hero. Its own boxes must use the page's CSS px
// scale, and its own filter, clip-path, mask, opacity and transform must draw
// exactly as they do on a top-level layer of the same style.
//
// Two defects used to break that. The layer's sub-layout was created without
// the page's BaseSize (`&webLayout{RowH: l.rowH}`), so webLayerOwnPaint drew
// its own background and border at scale 1 instead of baseSize/16 (a 160 CSS px
// box painted 160 px wide at a 24 px base, while the layer itself was 240 px).
// And the group-surface pass looked the element's style up by the float's Root,
// which a nested layer adopts from its parent, so the nested layer's own
// filter, clip-path, mask and opacity were never found and its surface was
// never made.

import (
	"testing"
)

func TestBrowserHeadlessNestedLayerOwnPaintUsesPageScale(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0;background:#ffffff}` +
		`.p{position:absolute;left:0;top:0;width:300px;height:300px}` +
		`.c{position:absolute;left:40px;top:40px;width:160px;height:160px;background:#0000ff}` +
		`</style><div class="p"><div class="c"></div></div>`
	doc, layout := h.load("nested-layer-scale", html)
	img := h.rasterize("nested-layer-scale")
	scale := webCssPixelScale(layout)
	if scale <= 1 {
		t.Fatalf("the fixture needs a text scale above 1 to measure the defect: scale=%v base=%v", scale, layout.BaseSize)
	}
	var child *webFloat
	for i := range layout.Floats {
		f := &layout.Floats[i]
		if f.Layer > 1 && f.Layer <= len(doc.Layers) && doc.Layers[f.Layer-1].style.Width == 160 {
			child = f
		}
	}
	if child == nil {
		t.Fatalf("the nested positioned box drew no layer (floats=%d)", len(layout.Floats))
	}
	want := int32(160*scale + 0.5)
	if child.W != want {
		t.Fatalf("nested layer width = %d, want %d (160 CSS px at scale %v)", child.W, want, scale)
	}
	if child.Box.W != want || child.Box.H != want {
		t.Fatalf("nested layer's own box = %+v, want %dx%d: its background was laid at scale 1, not the page's scale", child.Box, want, want)
	}
	// The right half of the box, beyond the unscaled 160 px, must carry the
	// blue fill.
	x := int32(7) + child.X + child.W*9/10
	y := child.Y + child.H/2
	if px := headlessPixelAt(img, x, y); px.R > 40 || px.B < 200 {
		t.Fatalf("the nested layer's right part painted %+v at (%d,%d), want its blue fill (box %+v)", px, x, y, child.Box)
	}
	// The bottom part, beyond the unscaled height, carries the blue fill too.
	by := child.Y + child.H*9/10
	bx := int32(7) + child.X + child.W/2
	if px := headlessPixelAt(img, bx, by); px.R > 40 || px.B < 200 {
		t.Fatalf("the nested layer's bottom part painted %+v at (%d,%d), want its blue fill (box %+v)", px, bx, by, child.Box)
	}
}

func TestBrowserHeadlessNestedLayerEffectsMatchTopLevel(t *testing.T) {
	type check struct {
		name string
		css  string
		pt   [2]float64 // fraction of the child's box to sample
		ok   func(r, g, b uint8) bool
	}
	cases := []check{
		{"filter invert", `filter:invert(1)`, [2]float64{0.5, 0.5}, func(r, g, b uint8) bool { return r > 200 && g > 200 && b < 60 }},
		{"clip-path", `clip-path:inset(0 0 0 50%)`, [2]float64{0.1, 0.5}, func(r, g, b uint8) bool { return r > 235 && g > 235 && b > 235 }},
		{"clip-path visible side", `clip-path:inset(0 0 0 50%)`, [2]float64{0.9, 0.5}, func(r, g, b uint8) bool { return r < 40 && b > 200 }},
		{"mask", `-webkit-mask-image:linear-gradient(to right, transparent 0%, #000 100%)`, [2]float64{0.1, 0.5}, func(r, g, b uint8) bool { return r > 180 && r < 250 && b > 230 }},
		{"scale", `transform:scale(0.5)`, [2]float64{0.5, 0.5}, func(r, g, b uint8) bool { return r < 40 && b > 200 }},
		{"scale corner", `transform:scale(0.5)`, [2]float64{0.1, 0.1}, func(r, g, b uint8) bool { return r > 235 && g > 235 && b > 235 }},
		{"opacity", `opacity:0.5`, [2]float64{0.5, 0.5}, func(r, g, b uint8) bool { return r > 100 && r < 160 && b > 230 }},
	}
	for _, tc := range cases {
		// Top-level control and nested copy, drawn through the same path.
		sample := func(tag string, nested bool) (uint8, uint8, uint8) {
			h := newHeadlessBrowser(t)
			p, q := "", ""
			if nested {
				p, q = `<div class="p">`, `</div>`
			}
			html := `<style>body{margin:0;background:#ffffff}` +
				`.p{position:absolute;left:0;top:0;width:300px;height:300px}` +
				`.c{position:absolute;left:40px;top:40px;width:160px;height:160px;background:#0000ff;` + tc.css + `}` +
				`</style>` + p + `<div class="c"></div>` + q
			doc, layout := h.load(tag, html)
			img := h.rasterize(tag)
			var child *webFloat
			for i := range layout.Floats {
				f := &layout.Floats[i]
				if f.Layer > 0 && f.Layer <= len(doc.Layers) && doc.Layers[f.Layer-1].style.Width == 160 {
					child = f
				}
			}
			if child == nil {
				t.Fatalf("%s: the positioned box drew no layer", tag)
			}
			x := int32(7) + child.X + int32(tc.pt[0]*float64(child.W))
			y := child.Y + int32(tc.pt[1]*float64(child.H))
			px := headlessPixelAt(img, x, y)
			return px.R, px.G, px.B
		}
		tr, tg, tb := sample("top-"+tc.name, false)
		nr, ng, nb := sample("nested-"+tc.name, true)
		if !tc.ok(nr, ng, nb) {
			t.Fatalf("%s nested layer painted (%d,%d,%d), the effect was not applied as on a top-level layer (%d,%d,%d)", tc.name, nr, ng, nb, tr, tg, tb)
		}
		if absDiff(tr, nr) > 6 || absDiff(tg, ng) > 6 || absDiff(tb, nb) > 6 {
			t.Fatalf("%s nested layer painted (%d,%d,%d), top-level layer painted (%d,%d,%d): they must match", tc.name, nr, ng, nb, tr, tg, tb)
		}
	}
}

func absDiff(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}
