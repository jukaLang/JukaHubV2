package main

import (
	"testing"
)

// TestBrowserHeadlessFilterGrayscale verifies that a CSS `filter` is applied to
// an element's group surface: a green box with `filter: grayscale(1)` paints as
// a grey box rather than green.
func TestBrowserHeadlessFilterGrayscale(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		.wrap{width:120px;height:120px;background:#ff0000}
		.box{width:120px;height:120px;background:#00ff00;filter:grayscale(1)}
	</style>
	<div class="wrap"><div class="box">.</div></div>`
	_, _ = h.load("filtergray", html)
	raster := h.rasterize("filtergray")
	px := headlessPixelAt(raster, 60, 60)
	if !(px.R > 150 && px.G > 150 && px.B > 150 && px.R < 210 && px.G < 210 && px.B < 210) {
		t.Fatalf("grayscale filter was not applied: pixel=%v", px)
	}
}
