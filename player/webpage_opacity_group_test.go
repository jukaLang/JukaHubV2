package main

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestBrowserHeadlessOpacityIsolatedGroup(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:18px;background:#ffffff}
		.group{margin:10px;padding:14px;width:200px;height:80px;opacity:0.5;background:#102030;color:#ffffff;border:4px solid #c00}
		.child{position:relative;margin:4px 0;padding:6px;background:#ff0000;color:#fff}
	</style>
	<div class="group">Group label
		<div class="child">Child</div>
	</div>`
	name := "opacity-group"
	_, layout := h.load(name, html)
	raster := h.rasterize(name)

	foundGroup := false
	for _, f := range layout.Floats {
		if f.HasGroupOpacity && f.GroupOpacity > 0.49 && f.GroupOpacity < 0.51 {
			foundGroup = true
		}
	}
	if !foundGroup {
		t.Fatalf("opacity element did not become an isolated compositing group (floats=%d)", len(layout.Floats))
	}

	groupBox := h.boxAround(layout, "Group")
	if groupBox.W == 0 {
		t.Fatalf("group box not found")
	}
	cx := groupBox.X + groupBox.W/2
	cy := groupBox.Y + groupBox.H/2
	px := headlessPixelAt(raster, cx, cy)
	// Faded toward the page paper (white): ~0.5 blend gives ~135,143,151.
	if px.R < 120 || px.R > 150 {
		t.Fatalf("group background not faded as a group: got %v at (%d,%d)", px, cx, cy)
	}

	textRect := h.textRect(layout, "Group")
	if textRect.W == 0 {
		t.Fatalf("group text not found")
	}
	surf := headlessPixelAt(raster, cx, cy)
	found := false
	for y := textRect.Y; y < textRect.Y+textRect.H; y++ {
		for x := textRect.X; x < textRect.X+textRect.W; x++ {
			tpx := headlessPixelAt(raster, x, y)
			if (int(tpx.R)+int(tpx.G)+int(tpx.B))-(int(surf.R)+int(surf.G)+int(surf.B)) >= 40 {
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		t.Fatalf("group text lost contrast (isolated group should preserve it): surface=%v", surf)
	}
	_ = sdl.Color{}
}
