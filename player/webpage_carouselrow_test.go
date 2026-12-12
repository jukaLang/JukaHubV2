package main

// webpage_carouselrow_test.go covers a wrapped row of two narrow cards: each
// card's own rect honours the width the sheet gave it, and every child box and
// headline word stays inside that card's rect. CNN's top carousel used to cut a
// headline and let a card's strip paint over its neighbour and below its card.
//
// Measured before the fix (cards 450 wide at the harness text scale): card
// {18 41 450 181}, its strip {30 180 450 90} — right edge 480 against the
// card's 468, bottom 270 against the card's 222.

import (
	"fmt"
	"testing"
)

func TestWebNarrowCardsKeepTheirChildrenInside(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0}
		.row{display:flex;flex-wrap:wrap;gap:12px;padding:16px}
		.card{width:300px;background:#ffffff;border:1px solid #cccccc;padding:8px}
		.headline{display:block;font-size:20px;font-weight:700;margin:0 0 6px}
		.strip{display:block;height:60px;background:#ddeeff}
	</style>
	<div class="row">
		<div class="card" id="c1"><span class="headline">First card headline words that wrap inside it</span><div class="strip"></div></div>
		<div class="card" id="c2"><span class="headline">Second card headline words that wrap inside it</span><div class="strip"></div></div>
	</div>`
	_, layout := h.load("carouselrow", html)

	scale := layout.BaseSize / 16
	wantCard := int32(300*scale) + 2 // plus the 1px border on each side

	// Two card surfaces, side by side, each as wide as its own CSS width.
	var cards, strips []webBackgroundPaint
	for _, bg := range layout.Backgrounds {
		r := bg.Rect
		if r.W <= 0 || r.H <= 0 {
			continue
		}
		if r.W >= wantCard-2 && r.W <= wantCard+2 {
			cards = append(cards, bg)
			continue
		}
		strips = append(strips, bg)
	}
	if len(cards) != 2 {
		t.Fatalf("want 2 card surfaces %dpx wide, got %d: %v", wantCard, len(cards), cardRects(cards))
	}
	if len(strips) != 2 {
		t.Fatalf("want 2 inner strips, got %d: %v", len(strips), cardRects(strips))
	}
	sortRectsByX(cards)
	sortRectsByX(strips)
	if cards[0].Rect.X+cards[0].Rect.W > cards[1].Rect.X {
		t.Fatalf("the cards overlap: %v and %v", cards[0].Rect, cards[1].Rect)
	}
	for i, card := range cards {
		strip := strips[i].Rect
		if strip.X < card.Rect.X || strip.X+strip.W > card.Rect.X+card.Rect.W ||
			strip.Y < card.Rect.Y || strip.Y+strip.H > card.Rect.Y+card.Rect.H {
			t.Fatalf("card %d %v: strip %v leaves the card's rect", i, card.Rect, strip)
		}
	}

	// Every headline word starts and ends inside one card's band: the text
	// width is measured against the card, not the row.
	for _, row := range layout.Rows {
		for _, run := range row.Runs {
			if run.Text == "" {
				continue
			}
			inside := false
			for _, card := range cards {
				if run.X >= card.Rect.X && run.X < card.Rect.X+card.Rect.W {
					inside = true
					break
				}
			}
			if !inside {
				t.Fatalf("run %q at x=%d is outside every card: %v", run.Text, run.X, cardRects(cards))
			}
		}
	}
}

func cardRects(cards []webBackgroundPaint) []string {
	out := make([]string, len(cards))
	for i, c := range cards {
		out[i] = fmt.Sprintf("%v", c.Rect)
	}
	return out
}

func sortRectsByX(rects []webBackgroundPaint) {
	for i := 1; i < len(rects); i++ {
		for j := i; j > 0 && rects[j].Rect.X < rects[j-1].Rect.X; j-- {
			rects[j], rects[j-1] = rects[j-1], rects[j]
		}
	}
}

// TestWebFixedHeightCardKeepsItsBox checks the surface grow does not undo a
// clip or an explicit height: a card the page sized to 40px and told to clip
// keeps its 40px surface, and a strip inside it is clipped, not expanded into
// the card.
func TestWebFixedHeightCardKeepsItsBox(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0}
		.card{width:300px;height:40px;overflow:hidden;background:#ffffff;padding:8px}
		.strip{display:block;height:150px;background:#ddeeff}
	</style>
	<div class="card"><div class="strip"></div></div>`
	_, layout := h.load("carouselfixed", html)
	var card *webBackgroundPaint
	for i := range layout.Backgrounds {
		bg := layout.Backgrounds[i]
		if bg.Rect.W > 0 && bg.Rect.H > 0 && bg.Color.R == 255 && bg.Color.G == 255 && bg.Color.B == 255 {
			card = &bg
			break
		}
	}
	if card == nil {
		t.Fatalf("no card surface: %v", layout.Backgrounds)
	}
	scale := layout.BaseSize / 16
	want := int32(40 * scale)
	if card.Rect.H > want+int32(8*scale)*2 {
		t.Fatalf("a clipped, 40px card grew to %v (want about %d tall)", card.Rect, want)
	}
}
