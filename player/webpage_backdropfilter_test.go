package main

import (
	"testing"
)

func TestBrowserHeadlessBackdropFilterInvertsBackdrop(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		.wrap{width:120px;height:120px;background:#ff0000;position:relative}
		.box{position:absolute;top:20px;left:20px;width:80px;height:80px;backdrop-filter:invert(1)}
	</style>
	<div class="wrap"><div class="box">.</div></div>`
	_, _ = h.load("backdropfilter", html)
	img := h.rasterize("backdropfilter")
	px := headlessPixelAt(img, 60, 60)
	if px.R > 100 || px.G < 150 || px.B < 150 {
		t.Fatalf("backdrop-filter did not invert backdrop: %+v", px)
	}
}

func TestBrowserHeadlessBackdropFilterInOpacityGroup(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:18px;background:#ffffff}
		.group{margin:10px;padding:14px;width:200px;height:80px;opacity:0.5;background:#ff0000;color:#ffffff}
		.child{margin:4px 0;padding:6px;width:80px;height:40px;transform:translate(0);background:transparent;backdrop-filter:invert(1);color:#fff}
	</style>
	<div class="group">Group label
		<div class="child">Child</div>
	</div>`
	_, layout := h.load("backdropfilter-opacity", html)
	raster := h.rasterize("backdropfilter-opacity")
	groupBox := h.boxAround(layout, "Group")
	if groupBox.W == 0 {
		t.Fatalf("group box not found")
	}
	// Find child box by text.
	childRect := h.textRect(layout, "Child")
	if childRect.W == 0 {
		t.Fatalf("child text not found")
	}
	cx := childRect.X + childRect.W/2
	cy := childRect.Y + childRect.H/2
	px := headlessPixelAt(raster, cx, cy)
	// Group is composited at 0.5 over white; inverted red backdrop becomes cyan.
	if px.R > 170 || px.G < 180 || px.B < 180 {
		t.Fatalf("backdrop-filter not applied inside opacity group: %+v", px)
	}
}
