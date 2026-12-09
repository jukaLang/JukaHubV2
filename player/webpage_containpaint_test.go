package main

import (
	"testing"
)

// TestBrowserHeadlessContainPaintClips verifies that `contain: paint` clips a
// positioned descendant to the containing element's padding box.
func TestBrowserHeadlessContainPaintClips(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#fff}
		.box{width:120px;height:120px;contain:paint;position:relative;background:#ddd}
		.inner{position:absolute;top:90px;left:90px;width:60px;height:60px;background:#00ff00}
	</style>
	<div class="box"><div class="inner"></div></div>`
	_, _ = h.load("containpaint", html)
	raster := h.rasterize("containpaint")
	// The inner box reaches past the container; this point is outside it.
	px := headlessPixelAt(raster, 130, 130)
	if px.R < 100 && px.G > 200 {
		t.Fatalf("contain:paint did not clip descendant: %+v", px)
	}
}
