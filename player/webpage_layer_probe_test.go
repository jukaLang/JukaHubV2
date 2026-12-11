package main

import "testing"

// Probe: a negative z-index child of a stacking context paints over an
// in-flow sibling's background in the reader; CSS paints it under that
// background (CSS 2.1 Appendix E: negative contexts before in-flow blocks).
func TestProbeNegativeLayerVersusFlowBackground(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.ctx{position:relative;z-index:0;width:200px;height:160px;background:#ffffff}
		.neg{position:absolute;left:0;top:0;width:100px;height:100px;background:#ff0000;z-index:-1}
		.flow{width:100px;height:100px;background:#0000ff}
	</style>
	<div class="ctx"><div class="neg"></div><div class="flow"></div></div>`
	_, layout := h.load("probe-negative-flow-bg", html)
	img := h.rasterize("probe-negative-flow-bg")
	px := headlessPixelAt(img, 10, 10)
	t.Logf("pixel at 10,10 = %+v (want blue over the negative red: flow background is painted after negative z-index)", px)
	for i, f := range layout.Floats {
		t.Logf("float %d phase=%d z=%d nested=%v key=%v rect=%v bgs=%v rects=%v rows=%d", i, f.Phase, f.Z, f.Nested, f.Key, headlessFloatRect(layout, f), f.Backgrounds, f.Rects, len(f.Rows))
	}
	for i, bg := range layout.Backgrounds {
		t.Logf("bg %d box=%d z=%d rect=%v color=%v", i, bg.BoxID, bg.Z, bg.Rect, bg.Color)
	}
}
