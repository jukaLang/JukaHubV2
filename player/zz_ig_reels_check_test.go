package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestZZIGReelsLayoutCheck(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(os.TempDir(), "ig_new_reels.html"))
	if err != nil {
		t.Skipf("no capture: %v", err)
	}
	address := "https://www.instagram.com/reels/"
	src, _ := webRemoveAds(string(data), address)
	if len(src) == 0 {
		t.Fatal("empty source")
	}
	doc := parseWebPageWithLinkedSheets(src, webReaderCleanCSS(address), address, nil)
	if doc == nil {
		t.Fatal("nil doc")
	}
	h := newHeadlessBrowser(t)
	variable := "zz_ig_reels_check"
	h.elem.Variable = variable
	setBrowserDocument(variable, doc)
	defer setBrowserDocument(variable, nil)
	layout := browserPageLayout(h.config, h.elem)
	if layout == nil {
		t.Fatal("nil layout")
	}
	t.Logf("rows=%d videos=%d images=%d rowH=%d", len(layout.Rows), len(layout.Videos), len(layout.Images), layout.RowH)
	for i, v := range layout.Videos {
		if i >= 4 {
			break
		}
		t.Logf("video %d rect=%+v fit=%d thumb=%v", i, v.Rect, v.ObjectFit, v.Thumb != "")
	}
}
