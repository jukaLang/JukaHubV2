package main

import (
	"testing"
)

// CNN's elevated article byline is a span with inline-flex authors. A nested
// picture is display:inline-block, and the parent rule `.authors > * { display:
// inline-flex }` reaches it through the reader's descendant-tolerant child
// combinator. An inline-flex picture is still inline-level, so it must stay in
// the byline row with the author names instead of breaking each one onto its
// own line.
func TestBrowserHeadlessCNNBylauthorsStayInline(t *testing.T) {
	html := `<style>
body{margin:0;font-family:sans-serif}
.vossi-byline_elevate__authors{display:inline-flex;flex-wrap:wrap;align-items:center}
.vossi-byline_elevate__author{display:inline-flex;align-items:center}
.vossi-byline_elevate .vossi-byline_elevate__authors>*{display:inline-flex;align-items:center}
.vossi-byline_elevate__image{display:inline-block;width:24px;height:24px;border-radius:50%}
</style>
<div class="vossi-byline_elevate">
<span class="vossi-byline_elevate__authors">By
<span class="vossi-byline_elevate__author"><a href="/alayna"><span><img class="vossi-byline_elevate__image" src="` + headlessPhoto + `" width="24" height="24" alt=""></span></a><a href="/alayna"><span>Alayna Treene</span></a></span>,
<span class="vossi-byline_elevate__author"><a href="/natasha"><span><img class="vossi-byline_elevate__image" src="` + headlessPhoto + `" width="24" height="24" alt=""></span></a><a href="/natasha"><span>Natasha Bertrand</span></a></span>
</span>
</div>`

	h := newHeadlessBrowser(t)
	doc, layout := h.load("cnn-byline", html)

	for i := range doc.Blocks {
		if doc.Blocks[i].Image && doc.Blocks[i].InlineGroup == 0 {
			t.Fatalf("byline picture block %d is not inline (display=%d inlineBlock=%v)", i, doc.Blocks[i].Style.Display, doc.Blocks[i].Style.DisplayInlineBlock)
		}
	}

	by := h.textRectPrefix(layout, "By")
	alayna := h.textRectPrefix(layout, "Alayna")
	natasha := h.textRectPrefix(layout, "Natasha")
	if d := alayna.Y - by.Y; d < -4 || d > 4 {
		t.Fatalf("first author (y=%d) is not on the By line (y=%d)", alayna.Y, by.Y)
	}
	if d := natasha.Y - by.Y; d < -4 || d > 4 {
		t.Fatalf("second author (y=%d) is not on the By line (y=%d)", natasha.Y, by.Y)
	}
	if alayna.X <= by.X+by.W {
		t.Fatalf("first author (x=%d) does not follow By (x=%d w=%d)", alayna.X, by.X, by.W)
	}
	if natasha.X <= alayna.X+alayna.W {
		t.Fatalf("second author (x=%d) does not follow the first (x=%d w=%d)", natasha.X, alayna.X, alayna.W)
	}
}
