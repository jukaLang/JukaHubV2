package main

// webpage_layers_lift_test.go covers the other half of webLiftPositioned: a
// relatively positioned element of the flow is painted in stacking order over
// a layer it overlaps, and CSS paints the element's floats with it, inside its
// own stacking context. A hero's floated badge, figure or search box used to
// stay with the page's floats — under the hero's `absolute inset-0` cover
// picture — while the heading beside it rose over it. The lift also has to be
// reproducible: two lifted elements that tie on stacking order paint in
// document order, never in map order.

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// headlessBadgeBlue matches the fixtures' badge fill (#1e40ff): a blue no
// other part of these pages paints.
func headlessBadgeBlue(c color.NRGBA) bool {
	return int(c.B) > 120 && int(c.B) > int(c.R)+60 && int(c.B) > int(c.G)+60
}

// liftedHeroHTML is a hero whose cover picture is an `absolute inset-0` layer
// and whose heading, badge and copy sit in a `relative z-10` box over it.
func liftedHeroHTML(extra string) string {
	return `<style>
		body{margin:0;font-family:sans-serif}
		.hero{position:relative;height:340px;overflow:hidden;background:#101820}
		.hero .cover{position:absolute;inset:0;width:100%;height:100%;object-fit:cover}
		.hero .content{position:relative;z-index:10;padding:18px}
		.hero h1{margin:0 0 12px;color:#fff;font-size:26px}
		.hero .badge{float:left;width:200px;height:84px;margin:0 14px 0 0;padding:8px;background:#1e40ff;color:#fff}
		.hero p{margin:0;color:#fff}
		` + extra + `
	</style>
	<div class="hero">
		<img class="cover" src="` + headlessPhoto + `" alt="Hero cover">
		<div class="content">
			<h1>Headline</h1>
			<div class="badge">Sale</div>
			<p>Body copy that runs beside the badge inside the hero.</p>
		</div>
	</div>`
}

// TestBrowserHeadlessLiftedHeroCarriesItsFloat renders the hero idiom and
// checks the floated badge's own fill is what the reader sees over the cover
// picture: the badge is painted with the lifted content, not left under the
// absolutely positioned picture with the page's other floats.
func TestBrowserHeadlessLiftedHeroCarriesItsFloat(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout := h.load("lift-hero-float", liftedHeroHTML(""))
	raster := h.rasterize("lift-hero-float")

	_, cover := headlessLayerPicture(h, layout)
	badge := h.floatBoxAround(layout, "Sale")
	if !headlessOverlap(badge, cover, 0) {
		t.Fatalf("fixture does not put the badge over the cover picture: badge=%+v cover=%+v", badge, cover)
	}
	blue, total := countPixels(raster, badge, headlessBadgeBlue)
	if blue*2 < total {
		t.Fatalf("the lifted hero's floated badge is painted under its cover picture: badge=%+v blue=%d/%d", badge, blue, total)
	}
	// The heading it rose with is still the lifted content, not the cover.
	heading := h.floatTextRect2(layout, "Headline")
	if heading.W <= 0 || !headlessOverlap(heading, cover, 0) {
		t.Fatalf("heading is not over the cover picture: heading=%+v cover=%+v", heading, cover)
	}
}

// TestBrowserHeadlessLiftedHeroCarriesItsVideo is the same hero with a play
// card beside the heading: a video is the element's inline content as much as
// a picture is, so it paints with the lifted element, over the cover picture
// the element already cleared. Left in the page's own video pass it painted
// under that picture, the card a dark rectangle hidden behind the photo.
func TestBrowserHeadlessLiftedHeroCarriesItsVideo(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-family:sans-serif}
		.hero{position:relative;height:460px;overflow:hidden;background:#101820}
		.hero .cover{position:absolute;inset:0;width:100%;height:100%;object-fit:cover}
		.hero .content{position:relative;z-index:10;padding:18px}
		.hero h1{margin:0 0 12px;color:#fff;font-size:26px}
		.hero video{display:block;width:360px;height:200px;background:#1e40ff}
	</style>
	<div class="hero">
		<img class="cover" src="` + headlessPhoto + `" alt="Hero cover">
		<div class="content">
			<h1>Headline</h1>
			<video src="https://example.com/hero-clip.mp4" controls></video>
		</div>
	</div>`
	_, layout := h.load("lift-hero-video", html)
	raster := h.rasterize("lift-hero-video")

	card := sdl.Rect{}
	lifted := false
	for _, v := range layout.Videos {
		if strings.Contains(v.Src, "hero-clip.mp4") {
			card, lifted = v.Rect, v.Lifted
		}
	}
	if card.W <= 0 || card.H <= 0 {
		t.Fatalf("fixture laid out no play card for the clip: videos=%d", len(layout.Videos))
	}
	copies := 0
	for _, f := range layout.Floats {
		for _, v := range f.Videos {
			if strings.Contains(v.Src, "hero-clip.mp4") {
				copies++
			}
		}
	}
	_, cover := headlessLayerPicture(h, layout)
	if !headlessOverlap(card, cover, 0) {
		t.Fatalf("fixture does not put the video over the cover picture: card=%+v cover=%+v", card, cover)
	}
	// The play card's own chrome (#101218) is what the reader must see there.
	h.requireFill(raster, card, sdl.Color{R: 16, G: 18, B: 24, A: 255}, 0.5,
		fmt.Sprintf("lifted hero video (lifted=%v, layer copies=%d, floats=%d)", lifted, copies, len(layout.Floats)))
}

// TestBrowserHeadlessLiftedFloatsKeepDocumentOrder lays out two overlapping
// `relative z-10` cards over one absolute layer several times: both are
// lifted, both tie on stacking order, and CSS breaks the tie in document
// order. Built from a map, the order was the runtime's map order, so the same
// page could paint its cards differently every load.
func TestBrowserHeadlessLiftedFloatsKeepDocumentOrder(t *testing.T) {
	html := `<style>
		body{margin:0;font-family:sans-serif}
		.hero{position:relative;height:300px;overflow:hidden;background:#20303c}
		.hero .cover{position:absolute;inset:0;width:100%;height:100%;object-fit:cover}
		.card{position:relative;z-index:10;background:#1e40ff;color:#fff;padding:10px;margin:10px}
	</style>
	<div class="hero">
		<img class="cover" src="` + headlessPhoto + `" alt="Cover">
		<div class="card">First card</div>
		<div class="card">Second card</div>
	</div>`
	for i := 0; i < 6; i++ {
		h := newHeadlessBrowser(t)
		_, layout := h.load("lift-order-"+string(rune('a'+i)), html)
		var roots []int
		for _, f := range layout.Floats {
			if f.Lift {
				roots = append(roots, f.Root)
			}
		}
		if len(roots) != 2 {
			t.Fatalf("run %d: expected two lifted cards, got %d (floats=%d)", i, len(roots), len(layout.Floats))
		}
		if roots[0] >= roots[1] {
			t.Fatalf("run %d: lifted cards are not in document order: roots=%v", i, roots)
		}
	}
}

// floatTextRect2 is floatTextRect for a lifted run without failing the test.
func (h *headlessBrowser) floatTextRect2(layout *webLayout, text string) sdl.Rect {
	for _, f := range layout.Floats {
		for _, row := range f.Rows {
			for _, run := range row.Runs {
				if run.Text != text || run.Font == nil {
					continue
				}
				w, hgt, err := run.Font.SizeUTF8(run.Text)
				if err != nil {
					continue
				}
				return sdl.Rect{X: f.X + run.X, Y: f.Y + row.Y, W: int32(w), H: int32(hgt)}
			}
		}
	}
	return sdl.Rect{}
}
