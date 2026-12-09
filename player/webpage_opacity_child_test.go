package main

import (
	"testing"
)

// A layer inside an opacity group fades with the group. The group pass looked
// its group up by the float's Root, and layoutLayer gives every nested layer
// its parent float's Root (pinning and hit-testing follow the card), so a
// positioned or translated child was never collected into the group and
// painted at full opacity over the page — a solid badge on a translucent card.
// The pass now reads the group from the float's own layer (webLayerRootBox).
func TestBrowserHeadlessOpacityGroupFadesNestedLayer(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.group{width:200px;height:60px;padding:10px;background:#ff0000;opacity:0.5}
		.child{position:absolute;top:20px;left:20px;width:60px;height:40px;background:#0000ff}
	</style>
	<div class="group">Group label<div class="child">Child</div></div>`
	_, layout := h.load("opacity-nested-layer", html)
	raster := h.rasterize("opacity-nested-layer")

	// The child's layer is the float whose own surface is the blue box.
	var child *webFloat
	for i := range layout.Floats {
		f := &layout.Floats[i]
		for _, bg := range f.Backgrounds {
			if bg.Color.B > 200 && bg.Color.R < 80 {
				child = f
			}
		}
	}
	if child == nil {
		t.Fatalf("the positioned child drew no layer: floats=%+v", layout.Floats)
	}
	if child.GroupOf == 0 {
		t.Fatalf("the child layer is not collected into its opacity group (GroupOf=0): %+v", *child)
	}
	px := headlessPixelAt(raster, child.X+child.W/2, child.Y+child.H/2)
	// Blue at the group's alpha over white paper: (127,127,255), not (0,0,255).
	if px.R < 100 || px.R > 160 || px.G < 100 || px.G > 160 || px.B < 230 {
		t.Fatalf("the child of the opacity group painted at %+v, want the group's fade (~127,127,255)", px)
	}
}

// The control keeps the child outside any opacity group: it stays its own,
// fully opaque colour, so the test above measures the group and not the
// child's own paint.
func TestBrowserHeadlessPositionedChildOutsideGroupStaysOpaque(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.group{width:200px;height:60px;padding:10px;background:#ff0000}
		.child{position:absolute;top:20px;left:20px;width:60px;height:40px;background:#0000ff}
	</style>
	<div class="group">Group label<div class="child">Child</div></div>`
	_, layout := h.load("opaque-nested-layer", html)
	raster := h.rasterize("opaque-nested-layer")
	var child *webFloat
	for i := range layout.Floats {
		f := &layout.Floats[i]
		for _, bg := range f.Backgrounds {
			if bg.Color.B > 200 && bg.Color.R < 80 {
				child = f
			}
		}
	}
	if child == nil {
		t.Fatalf("the positioned child drew no layer: floats=%+v", layout.Floats)
	}
	px := headlessPixelAt(raster, child.X+child.W/2, child.Y+child.H/2)
	if px.R > 40 || px.G > 40 || px.B < 230 {
		t.Fatalf("a child outside any opacity group painted at %+v, want (0,0,255)", px)
	}
}
