package main

import (
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestBrowserHeadlessTabSizeHonoursProperty verifies that `tab-size` is no
// longer ignored in preserved text: a tab advances by the declared number of
// spaces instead of the hard-coded four.
func TestBrowserHeadlessTabSizeHonoursProperty(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:18px;line-height:1.4}
		.a{white-space:pre-wrap;tab-size:2}
		.b{white-space:pre-wrap;tab-size:8}
	</style>
	<div class="a">` + "\t" + `two</div>
	<div class="b">` + "\t" + `eight</div>`
	_, layout := h.load("tab-size", html)
	raster := h.rasterize("tab-size")
	_ = raster
	_ = sdl.Color{}
	// The tab must have been expanded, not left as a literal tab.
	for _, want := range []string{"  two", "        eight"} {
		if !headlessHasTextContaining(layout, want) {
			t.Fatalf("tab-size was not honoured: missing %q in runs=%v", want, headlessRunTexts(layout))
		}
	}
	// The two indents must differ in width.
	run2 := headlessPlacedRuns(layout, "  two")
	run8 := headlessPlacedRuns(layout, "        eight")
	if len(run2) == 0 || len(run8) == 0 {
		t.Fatalf("missing runs: %v", headlessRunTexts(layout))
	}
	if run2[0].X == run8[0].X {
		t.Fatalf("tab-size did not change the indent: both at x=%d", run2[0].X)
	}
	_ = strings.TrimSpace
}