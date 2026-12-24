package main

// webpage_scrollrow_test.go covers a plain flex row inside a block that
// scrolls sideways: Instagram's Explore topic pills and card rows. The row used
// to be squeezed onto one line with every pill cut to "P…". Its items now keep
// the width their sheet gave them and wrap into lines, like a flex-wrap row.

import (
	"math"
	"sort"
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

// TestWebSideScrollerCardsKeepBoxWidthAndCaption covers Instagram's Explore
// cards: a sideways scroller whose flex items are wrappers around a 166px card
// with an 8px end margin; the card column wraps a 166px 9:16 thumbnail
// wrapper. Every card keeps that wrapper's width (not the title's), the item
// pitch is the wrapper's 166 CSS px, the thumbnails fill the 158px content box
// (so they sit 8 CSS px apart), the tall picture keeps the wrapper's height
// instead of being cut to the 360px portrait cap (which made it narrower and
// left three blank rows above the caption), and the caption starts right
// under the picture.
func TestWebSideScrollerCardsKeepBoxWidthAndCaption(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px;line-height:1.5}
		.scroller{overflow-x:auto;overflow-y:hidden;width:auto;padding:8px}
		.cards{display:flex;flex-direction:row;position:relative}
		.card{width:166px;margin-right:8px}
		.media{width:166px;aspect-ratio:9/16;background:#dddddd;overflow:hidden;position:relative}
		.media img{width:166px;aspect-ratio:9/16;object-fit:cover}
		.body{padding-top:4px}
	</style>
	<div class="scroller"><div class="cards">
		<div class="item"><div class="card"><div class="media"><img width="166" src="a.jpg" alt="A"></div><div class="body"><div>A much longer caption title here</div><div>25 posts</div></div></div></div>
		<div class="item"><div class="card"><div class="media"><img width="166" src="b.jpg" alt="B"></div><div class="body"><div>Short</div><div>25 posts</div></div></div></div>
		<div class="item"><div class="card"><div class="media"><img width="166" src="c.jpg" alt="C"></div><div class="body"><div>Third caption</div><div>25 posts</div></div></div></div>
	</div></div>`
	_, layout := h.load("scrollrowcards", html)
	if len(layout.Images) != 3 {
		t.Fatalf("want 3 card thumbnails, got %d: %+v", len(layout.Images), layout.Images)
	}
	imgs := append([]webImagePos(nil), layout.Images...)
	sort.Slice(imgs, func(i, j int) bool { return imgs[i].Rect.X < imgs[j].Rect.X })
	scale := layout.BaseSize / 16
	wantW := int32(math.Round(158 * scale)) // 166px card minus the 8px end margin
	wantH := int32(math.Round(float64(wantW) / 0.5625))
	pitch := int32(math.Round(166 * scale))
	gapWant := int32(math.Round(8 * scale))
	for i, im := range imgs {
		if d := im.Rect.W - wantW; d < -2 || d > 2 {
			t.Errorf("card %d thumbnail width = %d, want %d (158 CSS px): %+v", i, im.Rect.W, wantW, im.Rect)
		}
		if d := im.Rect.H - wantH; d < -3 || d > 3 {
			t.Errorf("card %d thumbnail height = %d, want %d (9:16 at 158 CSS px): %+v", i, im.Rect.H, wantH, im.Rect)
		}
		if i == 0 {
			continue
		}
		if got := im.Rect.X - imgs[i-1].Rect.X; got < pitch-1 || got > pitch+1 {
			t.Errorf("card %d starts %d px after card %d, want the wrapper pitch %d (166 CSS px): %+v", i, got, i-1, pitch, im.Rect)
		}
		if gap := im.Rect.X - (imgs[i-1].Rect.X + imgs[i-1].Rect.W); gap < gapWant-2 || gap > gapWant+2 {
			t.Errorf("card %d gap = %d px, want %d (8 CSS px): %+v", i, gap, gapWant, im.Rect)
		}
	}
	captionRow := int32(-1)
	for _, row := range layout.Rows {
		var line strings.Builder
		for _, run := range row.Runs {
			line.WriteString(run.Text)
			line.WriteString(" ")
		}
		if captionRow < 0 && strings.Contains(line.String(), "A much") {
			captionRow = row.Y
		}
	}
	if captionRow < 0 {
		t.Fatalf("the first card caption did not lay out: %v", headlessRunTexts(layout))
	}
	bottom := imgs[0].Rect.Y + imgs[0].Rect.H
	if captionRow < bottom {
		t.Errorf("caption row y=%d sits on the thumbnail ending at %d", captionRow, bottom)
	}
	// The 4px padding above the caption can snap it to the row after the
	// thumbnail's last row; the old 360px cap left it more than two rows down.
	if captionRow-bottom > 2*layout.RowH {
		t.Errorf("caption row y=%d is %d px below the thumbnail ending at %d, want it within two rows (row height %d)", captionRow, captionRow-bottom, bottom, layout.RowH)
	}
}
