package main

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestBrowserHeadlessOpacityGroup(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.wrap{float:left;width:200px;height:200px;opacity:.5}
		.a{position:absolute;top:0;left:0;width:200px;height:200px;background:#ff0000}
		.b{position:absolute;top:0;left:0;width:200px;height:200px;background:#0000ff}
	</style>
	<div class="wrap"><div class="a">.</div><div class="b">.</div></div>`
	_, _ = h.load("opacitygroup", html)
	raster := h.rasterize("opacitygroup")
	px := headlessPixelAt(raster, 100, 100)
	t.Logf("pixel=%v", px)
	// True group: top (blue) occludes red, group faded once over white:
	// blue (0,0,255) at .5 over white = (127,127,255)
	if px.R > 160 || px.G > 160 || px.B < 200 {
		t.Fatalf("group did not composite as one: pixel=%v (want ~ (127,127,255))", px)
	}
	_ = sdl.Color{}
}
