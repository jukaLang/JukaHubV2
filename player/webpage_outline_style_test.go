package main

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestBrowserHeadlessOutlineStyleHonoursProperty verifies that outline-style is
// no longer ignored: an element with `outline-style: dashed` paints an outline
// rect whose BorderStyle is dashed rather than the default solid.
func TestBrowserHeadlessOutlineStyleHonoursProperty(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:18px}
		.box{margin:10px;padding:8px;width:120px;height:40px;background:#eef;outline:4px dashed #c00}
	</style>
	<div class="box">x</div>`
	name := "outline-style"
	_, layout := h.load(name, html)
	found := false
	for _, r := range layout.Rects {
		if !r.Stroke {
			continue
		}
		if r.BorderStyle != webBorderDashed {
			continue
		}
		found = true
	}
	// The outline may also be carried on a float (positioned/isolated box);
	// check floats too.
	if !found {
		for _, f := range layout.Floats {
			for _, r := range f.Rects {
				if r.Stroke && r.BorderStyle == webBorderDashed {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatalf("no dashed outline rect found in layout (rects=%d, floats=%d)", len(layout.Rects), len(layout.Floats))
	}
	_ = sdl.Color{}
}
