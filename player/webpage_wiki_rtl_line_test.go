package main

import (
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// The wikipedia.org portal places each top language in an absolutely
// positioned box at top:80%. Persian uses a fallback RTL face whose glyph
// metrics are taller than the author's 21px line-height. Before the line slot
// honoured that line-height, each Persian line took two grid rows, so the
// language box ran past its container and the search bar covered the second
// line. The two lines must stay consecutive and end above the next flow box.
func TestBrowserHeadlessRTLLineHeightFitsTruthfulRows(t *testing.T) {
	html := `<style>
body{margin:0;font-family:sans-serif}
.featured{position:relative;height:480px;width:600px}
.lang{position:absolute;top:80%;width:250px;text-align:center;font-size:16px;line-height:21px}
.lang a{display:block}
.lang strong{display:block;font-size:16px}
.lang small{display:inline-block;font-size:13px;line-height:1.6}
.next{margin-top:6px}
</style>
<div class="featured"><div class="lang"><a href="/fa"><strong><bdi dir="rtl">فارسی</bdi></strong><small>۱٬۱۲۲٬۰۰۰+ مقاله</small></a></div></div>
<div class="next">Tap to type</div>`

	h := newHeadlessBrowser(t)
	_, layout := h.load("wiki-rtl-line-height", html)
	find := func(prefix string) sdl.Rect {
		h.t.Helper()
		for _, row := range layout.Rows {
			for _, run := range row.Runs {
				if run.Font != nil && strings.HasPrefix(strings.Join(strings.Fields(run.Text), " "), prefix) {
					return sdl.Rect{X: run.X, Y: row.Y, W: 1, H: 1}
				}
			}
		}
		for _, f := range layout.Floats {
			for _, row := range f.Rows {
				for _, run := range row.Runs {
					if run.Font != nil && strings.HasPrefix(strings.Join(strings.Fields(run.Text), " "), prefix) {
						return sdl.Rect{X: f.X + run.X, Y: f.Y + row.Y, W: 1, H: 1}
					}
				}
			}
		}
		h.t.Fatalf("layout has no text run starting with %q; runs=%v", prefix, headlessRunTexts(layout))
		return sdl.Rect{}
	}
	title := find("ﯽﺳﺭﺎﻓ")
	count := find("۱٬۱۲۲٬۰۰۰+")
	next := find("Tap")
	if count.Y-title.Y > layout.RowH {
		t.Fatalf("the second Persian line took an extra row: title y=%d count y=%d rowH=%d", title.Y, count.Y, layout.RowH)
	}
	if next.Y < count.Y+layout.RowH {
		t.Fatalf("the next box (y=%d) overlaps the Persian count (y=%d rowH=%d)", next.Y, count.Y, layout.RowH)
	}
}
