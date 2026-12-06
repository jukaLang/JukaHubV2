package main

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestBrowserHeadlessMixBlendMultiply verifies that mix-blend-mode: multiply
// composites a box over its backdrop instead of replacing it.
func TestBrowserHeadlessMixBlendMultiply(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		.wrap{width:200px;height:200px;background:#ff0000}
		.box{width:200px;height:200px;background:#808080;mix-blend-mode:multiply}
	</style>
	<div class="wrap"><div class="box">.</div></div>`
	_, _ = h.load("mixblend", html)
	raster := h.rasterize("mixblend")
	px := headlessPixelAt(raster, 100, 100)
	// red (255,0,0) * gray (128,128,128) = (128,0,0)
	if px.R < 80 || px.R > 180 || px.G > 40 || px.B > 40 {
		t.Fatalf("multiply did not blend: pixel=%v (want dark red)", px)
	}
	_ = sdl.Color{}
}
