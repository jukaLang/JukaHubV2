package main

import "testing"

// A positioned box that holds only positioned children has no in-flow content
// of its own, so the parser emitted no block for it and its background and
// border were never painted: the page showed through a `position:relative`
// card that wrapped an absolutely positioned child. layerSpacer now keeps the
// container's line (and its surface) for that shape. These probes read pixels
// from the headless render, so the fix is measured and not assumed.
//
// CSS paints such a container in this order (2.1 Appendix E): its own surface,
// then its negative z-index children (in the nearest stacking context), then its
// in-flow content, then z-index 0/auto positioned children, then positive ones.
// The container here starts no stacking context, so its negative child lands in
// the page's context: under the container's own background.

func TestBrowserHeadlessPositionedContainerWithOnlyLayersPaintsItsSurface(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.a{position:relative;width:160px;height:120px;background:#ff0000}
		.a .child{position:absolute;left:120px;top:90px;width:80px;height:80px;background:#0000ff}
	</style>
	<div class="a"><div class="child"></div></div>`
	_, layout := h.load("container-only-layers", html)
	raster := h.rasterize("container-only-layers")
	var found bool
	for _, bg := range layout.Backgrounds {
		if bg.Color.R > 200 && bg.Color.B < 60 {
			found = true
		}
	}
	if !found {
		t.Fatalf("the container's own surface is not in the paint list: bgs=%+v", layout.Backgrounds)
	}
	// A point the child does not cover.
	if px := headlessPixelAt(raster, 40, 40); px.R < 200 || px.B > 60 {
		t.Fatalf("the container painted %+v where its only child does not cover it, want its red background", px)
	}
}

// The positive control: the same box with one word of text. It painted its
// surface before the fix, through the text's block, and must still do so.
func TestBrowserHeadlessPositionedContainerWithTextKeepsItsSurface(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff;font-size:20px}
		.a{position:relative;width:200px;height:120px;background:#ff0000}
		.a .child{position:absolute;left:150px;top:50px;width:80px;height:80px;background:#0000ff}
	</style>
	<div class="a">Card<div class="child"></div></div>`
	h.load("container-text", html)
	raster := h.rasterize("container-text")
	if px := headlessPixelAt(raster, 40, 80); px.R < 200 || px.B > 60 {
		t.Fatalf("the container with text painted %+v outside its child, want its red background", px)
	}
}

// A negative z-index child of the red container. The container starts no
// stacking context, so the child belongs to the page's context and paints
// under the container's background: red, not blue.
func TestBrowserHeadlessNegativeChildPaintsUnderAPlainContainer(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.a{position:relative;width:120px;height:100px;background:#ff0000}
		.a .neg{position:absolute;left:0;top:0;width:120px;height:100px;background:#0000ff;z-index:-1}
	</style>
	<div class="a"><div class="neg"></div></div>`
	_, layout := h.load("container-negative", html)
	raster := h.rasterize("container-negative")
	if px := headlessPixelAt(raster, 60, 50); px.R < 200 || px.B > 60 {
		t.Fatalf("the negative child of a plain container painted %+v over it, want the container's red", px)
	}
	if len(layout.Floats) == 0 {
		t.Fatal("the negative child drew no layer at all")
	}
}

// The same shape with an absolutely positioned container: still no stacking
// context, so the negative child paints under its background too.
func TestBrowserHeadlessNegativeChildPaintsUnderAnAbsoluteContainer(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.a{position:absolute;left:20px;top:20px;width:120px;height:100px;background:#ff0000}
		.a .neg{position:absolute;left:0;top:0;width:120px;height:100px;background:#0000ff;z-index:-1}
	</style>
	<div class="a"><div class="neg"></div></div>`
	h.load("container-negative-absolute", html)
	raster := h.rasterize("container-negative-absolute")
	if px := headlessPixelAt(raster, 80, 70); px.R < 200 || px.B > 60 {
		t.Fatalf("the negative child of an absolute container painted %+v over it, want the container's red", px)
	}
}

// The same container with z-index: 0 does start a stacking context, so its
// negative child paints over the container's own surface: blue.
func TestBrowserHeadlessNegativeChildPaintsOverItsStackingContext(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.a{position:relative;z-index:0;width:120px;height:100px;background:#ff0000}
		.a .neg{position:absolute;left:0;top:0;width:120px;height:100px;background:#0000ff;z-index:-1}
	</style>
	<div class="a"><div class="neg"></div></div>`
	h.load("container-negative-context", html)
	raster := h.rasterize("container-negative-context")
	if px := headlessPixelAt(raster, 60, 50); px.B < 200 || px.R > 60 {
		t.Fatalf("the negative child of a stacking context painted %+v, want its blue over the context's surface", px)
	}
}

// isolation: isolate makes a stacking context without positioning. The
// container is also the child's containing block, so the negative child paints
// over the container's white surface: blue.
func TestBrowserHeadlessIsolateKeepsItsNegativeChildInside(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ff0000}
		.iso{position:relative;isolation:isolate;width:120px;height:100px;background:#ffffff;margin-left:40px}
		.iso .neg{position:absolute;left:0;top:0;width:120px;height:100px;background:#0000ff;z-index:-1}
	</style>
	<div class="iso"><div class="neg"></div></div>`
	h.load("container-isolate", html)
	raster := h.rasterize("container-isolate")
	if px := headlessPixelAt(raster, 100, 50); px.B < 200 || px.R > 60 {
		t.Fatalf("a negative child of an isolated box painted %+v, want its blue inside the isolated box", px)
	}
}
