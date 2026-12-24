package main

// webpage_scrollrow_test.go covers a plain flex row inside a block that
// scrolls sideways: Instagram's Explore topic pills and card rows. The row used
// to be squeezed onto one line with every pill cut to "P…". Its items now keep
// the width their sheet gave them and wrap into lines, like a flex-wrap row.

import (
	"strings"
	"testing"
)

func TestWebRowInsideSideScrollerKeepsItemWidths(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0}
		.scroller{overflow-x:auto;overflow-y:hidden;width:auto;padding:8px}
		.pills{display:flex;flex-direction:row;gap:8px;position:relative}
		.pill{width:200px;padding:8px 12px;background:#eeeeee}
	</style>
	<div class="scroller"><div class="pills">
		<div class="pill">Patriots</div>
		<div class="pill">SpaceX</div>
		<div class="pill">Trumpaccounts</div>
	</div></div>`
	doc, layout := h.load("scrollrow", html)
	scrollWrap := false
	for _, v := range doc.FlexScrollWrap {
		scrollWrap = scrollWrap || v
	}
	if !scrollWrap {
		t.Fatalf("the row inside the side scroller is not marked FlexScrollWrap")
	}
	scale := layout.BaseSize / 16
	want := int32(200 * scale)
	var pills []webBackgroundPaint
	for _, bg := range layout.Backgrounds {
		if bg.Rect.W >= want-2 && bg.Rect.W <= want+2 && bg.Rect.H > 0 {
			pills = append(pills, bg)
		}
	}
	if len(pills) != 3 {
		t.Fatalf("want 3 pill surfaces %dpx wide, got %d: %v", want, len(pills), cardRects(pills))
	}
	sortRectsByX(pills)
	for i := 1; i < len(pills); i++ {
		if pills[i].Rect.Y != pills[0].Rect.Y {
			t.Fatalf("pills should share one line: %v", cardRects(pills))
		}
		if pills[i-1].Rect.X+pills[i-1].Rect.W > pills[i].Rect.X {
			t.Fatalf("pills overlap: %v and %v", pills[i-1].Rect, pills[i].Rect)
		}
	}
	texts := strings.Join(headlessRunTexts(layout), " ")
	for _, label := range []string{"Patriots", "SpaceX", "Trumpaccounts"} {
		if !strings.Contains(texts, label) {
			t.Errorf("text %q missing from layout runs: %s", label, texts)
		}
	}
}

func TestWebRowInsideSideScrollerWrapsToLines(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0}
		.scroller{overflow-x:auto;overflow-y:hidden;width:auto;padding:8px}
		.cards{display:flex;flex-direction:row;gap:8px;position:relative}
		.card{width:250px;padding:8px;background:#eeeeee}
	</style>
	<div class="scroller"><div class="cards">
		<div class="card">First</div>
		<div class="card">Second</div>
		<div class="card">Third</div>
	</div></div>`
	_, layout := h.load("scrollrowwrap", html)
	scale := layout.BaseSize / 16
	want := int32(250 * scale)
	var cards []webBackgroundPaint
	for _, bg := range layout.Backgrounds {
		if bg.Rect.W >= want-2 && bg.Rect.W <= want+2 && bg.Rect.H > 0 {
			cards = append(cards, bg)
		}
	}
	if len(cards) != 3 {
		t.Fatalf("want 3 card surfaces %dpx wide, got %d: %v", want, len(cards), cardRects(cards))
	}
	// Two cards fit one harness line; the third moves to the next line.
	// Paint order is document order: First, Second, Third.
	if cards[0].Rect.Y != cards[1].Rect.Y {
		t.Fatalf("first two cards should share a line: %v", cardRects(cards))
	}
	if cards[0].Rect.X+cards[0].Rect.W > cards[1].Rect.X {
		t.Fatalf("first two cards overlap: %v", cardRects(cards))
	}
	if cards[2].Rect.Y <= cards[0].Rect.Y {
		t.Fatalf("third card should wrap to a lower line: %v", cardRects(cards))
	}
	if cards[2].Rect.X != cards[0].Rect.X {
		t.Fatalf("wrapped card should start at the row's left edge: %v", cardRects(cards))
	}
}
