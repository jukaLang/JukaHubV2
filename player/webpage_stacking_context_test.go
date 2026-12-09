package main

import (
	"testing"
)

// TestBrowserHeadlessStackingZIndex checks a higher z-index paints on top.
func TestBrowserHeadlessStackingZIndex(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
body{margin:0}
.wrap{position:relative;width:120px;height:80px}
.low{position:absolute;top:0;left:0;width:80px;height:80px;background:#f00;z-index:1}
.high{position:absolute;top:0;left:0;width:80px;height:80px;background:#00f;z-index:2}
</style>
<div class="wrap"><div class="low"></div><div class="high"></div></div>`
	_, _ = h.load("stack-zindex", html)
	img := h.rasterize("stack-zindex")
	c := headlessPixelAt(img, 10, 10)
	if c.B < 200 {
		t.Fatalf("expected high z-index (blue) on top, got %+v", c)
	}
}

// TestBrowserHeadlessStackingContextEscape checks a child cannot escape its parent context.
func TestBrowserHeadlessStackingContextEscape(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
body{margin:0}
.wrap{position:relative;width:120px;height:80px}
.low{position:relative;z-index:1;width:80px;height:80px;background:#f00}
.low .child{position:absolute;top:0;left:0;width:80px;height:80px;background:#0f0;z-index:999}
.high{position:absolute;top:0;left:0;width:80px;height:80px;background:#00f;z-index:2}
</style>
<div class="wrap"><div class="low"><div class="child"></div></div><div class="high"></div></div>`
	_, _ = h.load("stack-escape", html)
	img := h.rasterize("stack-escape")
	c := headlessPixelAt(img, 10, 10)
	if c.B < 200 {
		t.Fatalf("child escaped parent stacking context: expected blue on top, got %+v", c)
	}
}
