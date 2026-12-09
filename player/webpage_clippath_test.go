package main

import (
	"testing"
)

// TestBrowserHeadlessClipPathInset verifies that a CSS `clip-path` clips an
// element's group surface: only the inset centre stays green, the corners fall
// back to the page background.
func TestBrowserHeadlessClipPathInset(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		.box{width:120px;height:120px;background:#00ff00;clip-path:inset(40px)}
	</style>
	<div class="box">.</div>`
	_, _ = h.load("clipinset", html)
	raster := h.rasterize("clipinset")
	center := headlessPixelAt(raster, 60, 60)
	corner := headlessPixelAt(raster, 10, 10)
	if center.R > 50 || center.G < 200 {
		t.Fatalf("clipped centre not green: %v", center)
	}
	if corner.R != 255 || corner.G != 255 || corner.B != 255 {
		t.Fatalf("clipped corner not page background: %v", corner)
	}
}
