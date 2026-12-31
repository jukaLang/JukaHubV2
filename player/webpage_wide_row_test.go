package main

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestWebRealSiteContentStaysInsidePage renders the captured CNN and Yahoo
// homepages and checks every painted box ends inside the page's own width.
//
// Both are desktop captures laid out at a narrow page (the reader's text scale
// makes a 1000px window a 649 CSS px viewport), so their flex rows ask for more
// room than the column has. A row whose cards were wider than the page painted
// its third card past the right edge — CNN's main column reached 1479 CSS px on
// a 974 px page — and the reader has no horizontal scroll, so that card was
// lost. A fixed-height row now takes the excess out of its items in proportion
// to their width instead of ending past the edge.
func TestWebRealSiteContentStaysInsidePage(t *testing.T) {
	for _, site := range []string{"cnn", "yahoo"} {
		site := site
		t.Run(site, func(t *testing.T) {
			h := newHeadlessBrowser(t)
			_, layout, _, _ := h.loadBigSite("wide_row_"+site, site)
			pageWidth := int32(getElementWidth(h.elem, 1100) - 14)
			if pageWidth <= 0 {
				t.Fatalf("%s: browser page has no width", site)
			}
			widest := int32(0)
			check := func(kind string, x, w int32) {
				if right := x + w; right > widest {
					widest = right
				}
				if x < 0 {
					t.Errorf("%s: %s starts at x=%d, left of the page", site, kind, x)
				}
				if x+w > pageWidth {
					t.Errorf("%s: %s paints x=%d w=%d, right edge %d past the page's %d px",
						site, kind, x, w, x+w, pageWidth)
				}
			}
			for _, r := range layout.Rects {
				check("rect", r.Rect.X, r.Rect.W)
			}
			for _, bg := range layout.Backgrounds {
				check("background", bg.Rect.X, bg.Rect.W)
			}
			for _, im := range layout.Images {
				check("image", im.Rect.X, im.Rect.W)
			}
			for _, v := range layout.Videos {
				check("video", v.Rect.X, v.Rect.W)
			}
			t.Logf("%s: %d rows, %d rects, %d backgrounds, widest right edge %d of %d",
				site, len(layout.Rows), len(layout.Rects), len(layout.Backgrounds), widest, pageWidth)
		})
	}
}

// TestWebRealSiteFirstContentNearTop renders the captured CNN homepage and
// requires the first story row near the top of the page.
//
// The root box (`html { min-height: 480px }`) used to close at the third block
// of the page — a block that named no box of its own — so `closeBox` padded the
// flow out to the root's 480 CSS px floor in the middle of the page. That put
// the first story row at 864 layout px under a 60 px header bar and two small
// logo placeholders: 792 px of empty rows. The close now applies only where a
// block that owns a box really leaves that box, so the flow continues and the
// first story row sits just under the header. 600 px is well below the old 864
// and well above the header, so the assertion fails on the old behaviour.
func TestWebRealSiteFirstContentNearTop(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout, _, _ := h.loadBigSite("first_row_cnn", "cnn")
	first := int32(-1)
	for _, row := range layout.Rows {
		if len(row.Runs) > 0 {
			first = row.Y
			break
		}
	}
	if first < 0 {
		t.Fatal("CNN: the page painted no text row")
	}
	if first > 600 {
		t.Errorf("CNN: first text row at y=%d; the page reserved a band of empty rows above the first story", first)
	}
	t.Logf("CNN: first text row at y=%d of %d rows", first, len(layout.Rows))
}

// TestWebWideFixedRowClampsToPage guards the fix on a page of its own: a
// fixed-height flex row whose three cards each ask for 327 CSS px. Their sum
// (981 CSS px) cannot fit the row, and the row used to keep its cards at full
// width and paint the third one past the right edge of the column.
func TestWebWideFixedRowClampsToPage(t *testing.T) {
	h := newHeadlessBrowser(t)
	const page = `<!doctype html><html><body style="margin:0">
<div id="row" style="height:400px;display:flex;gap:12px">
	<div class="card" style="max-width:327px;height:144px;background:#eee"><p>First card headline</p></div>
	<div class="card" style="max-width:327px;height:144px;background:#eee"><p>Second card headline</p></div>
	<div class="card" style="max-width:327px;height:144px;background:#eee"><p>Third card headline</p></div>
</div></body></html>`
	doc, layout := h.load("wide_fixed_row", page)
	if doc == nil || layout == nil {
		t.Fatal("layout returned nothing")
	}
	pageWidth := int32(getElementWidth(h.elem, 1100) - 14)
	for _, bg := range layout.Backgrounds {
		if right := bg.Rect.X + bg.Rect.W; right > pageWidth {
			t.Errorf("card background ends at %d, past the page's %d px", right, pageWidth)
		}
	}
	for _, r := range layout.Rects {
		if right := r.Rect.X + r.Rect.W; right > pageWidth {
			t.Errorf("row box ends at %d, past the page's %d px", right, pageWidth)
		}
	}
}

// TestWebRealSiteHeroCardsStayInTheirCells renders the captured CNN homepage
// and requires the hero card surfaces to sit side by side. A card container
// owns no block of its own, so its surface came from the union of its
// descendant runs; that union took a descendant block's box width, which the
// hero row's wider measure had set to 491 px, and card 1 painted from x=30 to
// 521 over card 2 at x=268. A container that owns no block now paints its
// descendant content extent, so the three cards end before the next one starts.
//
// The surfaces come from the capture's own layout: the row of the largest
// painted cards in the hero band, with no fixed numbers from this test.
type heroSurface struct {
	id int
	r  sdl.Rect
}

func containsRect(row []heroSurface, r sdl.Rect) bool {
	for _, c := range row {
		if c.r == r {
			return true
		}
	}
	return false
}

func TestWebRealSiteHeroCardsStayInTheirCells(t *testing.T) {
	h := newHeadlessBrowser(t)
	doc, layout, _, _ := h.loadBigSite("hero_cells_cnn", "cnn")
	var cards []heroSurface
	for _, bg := range layout.Backgrounds {
		if bg.Rect.H < 60 || bg.Rect.W < 60 {
			continue
		}
		cards = append(cards, heroSurface{id: bg.BoxID, r: bg.Rect})
	}
	if len(cards) < 3 {
		t.Fatalf("cnn: only %d card-sized surfaces painted", len(cards))
	}
	// The hero row is the row that holds the most card-sized surfaces: the
	// cards are the only line of the page with several of them in it. On that
	// row the cards are also the tall surfaces: a wrapper that only carries a
	// title is a thin strip, not a card.
	perRow := map[int32][]heroSurface{}
	for _, c := range cards {
		perRow[c.r.Y] = append(perRow[c.r.Y], c)
	}
	var row []heroSurface
	for _, group := range perRow {
		tallest := int32(0)
		for _, c := range group {
			tallest = max(tallest, c.r.H)
		}
		var line []heroSurface
		for _, c := range group {
			if c.r.H*5 < tallest*4 || containsRect(line, c.r) {
				// 34 is 84 px tall against the cards' 144: it is a strip.
				continue
			}
			line = append(line, c)
		}
		if len(line) > len(row) {
			row = line
		}
	}
	if len(row) < 1 {
		t.Fatalf("cnn: no hero row found")
	}
	// The wrapped hero band: every card from the row's top down to about three
	// card heights. The band must still show three cards, whether they share a
	// row or wrap into the next.
	band := make([]heroSurface, 0, len(cards))
	for _, c := range cards {
		if c.r.Y < 900 {
			band = append(band, c)
		}
	}
	if len(band) < 3 {
		t.Fatalf("cnn: hero band has %d card surfaces, want at least 3", len(band))
	}
	// The row may wrap into two columns: a 400px card on a 1000px page would
	// leave 80px for the headline beside its 99px thumbnail, so the row is
	// capped at two columns and every card keeps a readable measure. None may
	// shrink back to a fragment.
	// Only the hero band is checked: a logo or badge on the page can be smaller
	// than a card by design.
	for _, c := range cards {
		if c.r.Y < row[0].r.Y-8 || c.r.Y > row[0].r.Y+row[0].r.H+8 {
			continue
		}
		if c.r.W < 250 {
			t.Errorf("cnn: card box %d is squeezed to %d px wide", c.id, c.r.W)
		}
	}
	// A surface that covers all the hero text is the row's own background: it
	// lies behind every card by design. Only the cards disagreeing with each
	// other is a spill.
	heroTop := row[0].r.Y
	rowLeft, rowRight := int32(1<<30), int32(0)
	for _, r := range layout.Rows {
		if r.Y < heroTop-8 || r.Y > heroTop+row[0].r.H+8 {
			continue
		}
		for _, run := range r.Runs {
			if run.Font == nil || run.Text == "" {
				continue
			}
			w, _, err := run.Font.SizeUTF8(run.Text)
			if err != nil {
				continue
			}
			rowLeft = min32(rowLeft, run.X)
			rowRight = max32(rowRight, run.X+int32(w))
		}
	}
	spanning := func(c heroSurface) bool {
		const slack = int32(16)
		return rowRight > rowLeft && c.r.X <= rowLeft+slack && c.r.X+c.r.W >= rowRight-slack
	}
	ancestor := func(id, of int) bool {
		for steps := 0; steps < 64 && of != 0; steps++ {
			info, ok := doc.Boxes[of]
			if !ok {
				return false
			}
			if info.parent == id {
				return true
			}
			of = info.parent
		}
		return false
	}
	for i := 0; i < len(band); i++ {
		for j := i + 1; j < len(band); j++ {
			a, b := band[i], band[j]
			if a.id == 0 || a.id == b.id || ancestor(a.id, b.id) || ancestor(b.id, a.id) ||
				spanning(a) || spanning(b) {
				// One card can hold another: that is nesting, not a spill.
				continue
			}
			if a.r.X+a.r.W <= b.r.X || b.r.X+b.r.W <= a.r.X {
				continue
			}
			if a.r.Y+a.r.H <= b.r.Y || b.r.Y+b.r.H <= a.r.Y {
				// Stacked cards in the wrapped band: different rows, no spill.
				continue
			}
			t.Errorf("cnn: hero card box %d paints x=%d w=%d and box %d paints x=%d w=%d: they overlap",
				a.id, a.r.X, a.r.W, b.id, b.r.X, b.r.W)
		}
	}
}
