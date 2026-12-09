package main

import "testing"

func TestProbeRenderBigSites(t *testing.T) {
	for _, site := range []string{"cnn", "yahoo"} {
		h := newHeadlessBrowser(t)
		_, layout, _, _ := h.loadBigSite("probe_"+site, site)
		h.rasterize("look-" + site)
		t.Logf("%s rows=%d", site, len(layout.Rows))
	}
}
