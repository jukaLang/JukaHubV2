package main

// webpage_click_targets_test.go — what a tap or the D-pad can reach.
//
// Chrome makes everything that activates something a target: an <a> whose only
// content is a picture, and the words of a <label> that tick the box beside
// them. Both used to draw as plain page content here — the picture was not a
// cursor stop at all, and a label's text was not a tap on its field — so these
// fixtures read the laid-out hits back and check the target covers what the
// reader sees.

import (
	"testing"
)

const clickPixelGIF = "data:image/gif;base64,R0lGODlhAQABAIAAAP///wAAACH5BAEAAAAALAAAAAABAAEAAAICRAEAOw=="

func clickPage(body string) string {
	return `<style>body{margin:0;font-size:16px}</style>` + body + `<p>tail</p>`
}

// clickHit returns the first page hit that matches, or nil.
func clickHit(layout *webLayout, match func(webLinkHit) bool) *webLinkHit {
	for i := range layout.Links {
		if match(layout.Links[i]) {
			return &layout.Links[i]
		}
	}
	return nil
}

// TestWebClickImageOnlyAnchorIsFollowable proves a link made only of a picture
// is a cursor stop and a tap target the size of the picture. The href has no
// text run to ride on, so the hit comes from the laid-out image itself.
func TestWebClickImageOnlyAnchorIsFollowable(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := clickPage(`<a href="/photo"><img src="` + clickPixelGIF + `" width="160" height="90" alt="Album cover"></a>`)
	_, layout := h.load("click-image-link", html)

	if len(layout.Images) == 0 {
		t.Fatal("the picture was not laid out")
	}
	img := layout.Images[0]
	hit := clickHit(layout, func(hit webLinkHit) bool { return hit.Href == "/photo" })
	if hit == nil {
		t.Fatalf("an image-only link is not a cursor stop; hits=%+v", layout.Links)
	}
	if hit.Text != "Album cover" {
		t.Fatalf("the image link's name = %q, want its alt text", hit.Text)
	}
	if hit.Box.W < img.Rect.W || hit.Box.H < img.Rect.H {
		t.Fatalf("the image link's target %+v is smaller than the picture %+v", hit.Box, img.Rect)
	}
	if hit.Box.X > img.Rect.X || hit.Box.X+hit.Box.W < img.Rect.X+img.Rect.W {
		t.Fatalf("the image link's target %+v does not cover the picture %+v", hit.Box, img.Rect)
	}
}

// TestWebClickImageLinkIsOneStop proves a link that carries both a picture and
// text stays one cursor stop, as it is one link in a browser.
func TestWebClickImageLinkIsOneStop(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := clickPage(`<a href="/story"><img src="` + clickPixelGIF + `" width="80" height="40" alt="Thumb"><span>Read the story</span></a>`)
	_, layout := h.load("click-image-text-link", html)

	stops := 0
	for _, hit := range layout.Links {
		if hit.Href == "/story" {
			stops++
		}
	}
	if stops != 1 {
		t.Fatalf("a picture-and-text link is %d cursor stops, want 1", stops)
	}
}

// TestWebClickLabelIsTheControlsTarget proves a <label for> makes its words a
// tap on the control it names, and that the words are inside the target, so a
// tap on the text does what a tap on the box does.
func TestWebClickLabelIsTheControlsTarget(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := clickPage(`<form><input type="checkbox" id="news" name="news"><label for="news">Weekly newsletter</label></form>`)
	_, layout := h.load("click-label-for", html)

	first := h.textRect(layout, "Weekly")
	last := h.textRect(layout, "newsletter")
	hit := clickHit(layout, func(hit webLinkHit) bool {
		return hit.Control != nil && hit.Control.Kind == "check"
	})
	if hit == nil {
		t.Fatalf("no checkbox hit; hits=%+v", layout.Links)
	}
	if hit.Box.W <= 0 || hit.Box.H <= 0 {
		t.Fatalf("the checkbox has a collapsed tap target: %+v", hit.Box)
	}
	if hit.Box.X > first.X || hit.Box.X+hit.Box.W < last.X+last.W {
		t.Fatalf("the checkbox's target %+v does not cover its label's words %d..%d", hit.Box, first.X, last.X+last.W)
	}
	// The hit is still the checkbox: its words activate it, they are not a
	// control of their own.
	if hit.Text == "" || hit.Text == "□" {
		t.Fatalf("the checkbox's hit lost its label's words: %q", hit.Text)
	}
}

// TestWebClickWrappingLabel proves <label> around its own field works the same
// way, which is how most settings lists are written.
func TestWebClickWrappingLabel(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := clickPage(`<form><label><input type="checkbox" name="terms"> Accept the terms</label></form>`)
	_, layout := h.load("click-label-wrap", html)

	words := h.textRect(layout, "Accept")
	hit := clickHit(layout, func(hit webLinkHit) bool {
		return hit.Control != nil && hit.Control.Kind == "check"
	})
	if hit == nil {
		t.Fatalf("no checkbox hit; hits=%+v", layout.Links)
	}
	if hit.Box.X > words.X || hit.Box.X+hit.Box.W < words.X+words.W {
		t.Fatalf("the wrapping label's words are outside the target %+v", hit.Box)
	}
}

// TestWebClickLabelNamesField proves a label before a text field makes its
// words open that field, the label being resolved after the whole page is read.
func TestWebClickLabelNamesField(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := clickPage(`<form><label for="q">Search terms</label><input id="q" name="q" type="text"></form>`)
	_, layout := h.load("click-label-field", html)

	words := h.textRect(layout, "Search")
	hit := clickHit(layout, func(hit webLinkHit) bool {
		return hit.Control != nil && hit.Control.Kind == "text" && hit.Control.Name == "q"
	})
	if hit == nil {
		t.Fatalf("no search field hit; hits=%+v", layout.Links)
	}
	if hit.Box.X > words.X || hit.Box.X+hit.Box.W < words.X+words.W {
		t.Fatalf("the field's target %+v does not cover its label %d..%d", hit.Box, words.X, words.X+words.W)
	}
}

// TestWebClickUnlabelledBoxStaysSmall is the control: a checkbox with no label
// keeps a target of its own box, so the label work did not widen every field
// to the rest of its row.
func TestWebClickUnlabelledBoxStaysSmall(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := clickPage(`<form><input type="checkbox" name="lone"></form>`)
	_, layout := h.load("click-box-alone", html)

	hit := clickHit(layout, func(hit webLinkHit) bool {
		return hit.Control != nil && hit.Control.Kind == "check"
	})
	if hit == nil {
		t.Fatalf("no checkbox hit; hits=%+v", layout.Links)
	}
	if limit := h.cssPx(48); hit.Box.W > limit {
		t.Fatalf("an unlabelled checkbox's target is %d px wide, want at most %d", hit.Box.W, limit)
	}
}
