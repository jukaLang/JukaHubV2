package main

// webpage_layers_containing_test.go covers the containing block a big news
// page's card markup relies on: an element that establishes one through
// containment properties — `transform`, `translate`, `filter`,
// `backdrop-filter`, `perspective`, `contain: paint/layout`, `will-change` or
// `content-visibility` — rather than through `position`. CSS makes such a box
// the containing block of the absolutely and fixed positioned boxes inside it
// (CSS Position 3 §2, CSS Containment §2, CSS Transforms §3), which is how
// CNN's and Yahoo's cards park a badge, a timestamp or a play icon on a photo
// while the card itself is a plain static grid item.
//
// The reader treated only `position: relative/absolute/fixed` and sticky as
// anchors. An absolute badge inside a `transform: translateZ(0)` card was
// therefore placed against the page and drew over the headline above the card,
// and a `position: fixed` bar inside a filtered wrapper pinned to the screen
// instead of the wrapper.

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// containingCardHTML is a static card inside a news column. The card
// establishes a containing block with the given declaration; a badge with
// insets and a `position: fixed` bar sit inside it.
func containingCardHTML(decl string) string {
	return `<style>
		body{margin:0;font-family:sans-serif}
		.column{padding:24px 20px}
		.lede{font-size:22px;margin:0 0 20px}
		.card{position:static;width:420px;height:220px;background:#e8eef7;` + decl + `}
		.badge{position:absolute;top:16px;left:16px;padding:4px 8px;background:#b00020;color:#fff;font-size:13px}
		.bar{position:fixed;top:0;left:0;width:260px;height:36px;background:#17233a;color:#fff;font-size:13px}
		.cardbody{margin:0;padding:60px 16px 0}
	</style>
	<div class="column">
		<p class="lede">Lead story before the card</p>
		<div class="card"><span class="badge">LIVE</span><div class="bar">Bar pinned</div><p class="cardbody">Card body copy</p></div>
	</div>`
}

// TestBrowserHeadlessContainmentAnchorsPositionedBoxes drives each declaration
// that makes a plain block a containing block: the badge must sit inside the
// card's rectangle, not at the page's corner over the lead story.
func TestBrowserHeadlessContainmentAnchorsPositionedBoxes(t *testing.T) {
	cases := []struct{ name, decl string }{
		{"transform-translatez", "transform:translateZ(0)"},
		{"transform-translatey", "transform:translateY(0)"},
		{"translate-property", "translate:0 0"},
		{"filter", "filter:drop-shadow(0 1px 2px rgba(0,0,0,.35))"},
		{"backdrop-filter", "backdrop-filter:blur(2px)"},
		{"perspective", "perspective:800px"},
		{"contain-paint", "contain:paint"},
		{"contain-layout", "contain:layout"},
		{"will-change-transform", "will-change:transform"},
		{"content-visibility", "content-visibility:auto"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHeadlessBrowser(t)
			_, layout := h.load("containing-"+c.name, containingCardHTML(c.decl))
			card := h.boxAround(layout, "Card")
			badge, _ := h.floatTextRect(layout, "LIVE")
			if badge.W <= 0 || badge.H <= 0 {
				t.Fatalf("badge vanished: %+v", badge)
			}
			if !headlessContains(card, badge, 6) {
				t.Fatalf("%s: badge is not inside its card: badge=%+v card=%+v", c.name, badge, card)
			}
			// The card's own body copy starts below the badge, and the badge is
			// at its top-left inset (16 CSS px, scaled by the harness).
			body := h.textRect(layout, "Card")
			if badge.Y > body.Y {
				t.Fatalf("%s: badge is below the card's body copy: badge=%+v body=%+v", c.name, badge, body)
			}
			if badge.X-card.X < 8 || badge.X-card.X > 40 {
				t.Fatalf("%s: badge is not at its left inset: badge=%+v card=%+v", c.name, badge, card)
			}
			if badge.Y-card.Y < 8 || badge.Y-card.Y > 40 {
				t.Fatalf("%s: badge is not at its top inset: badge=%+v card=%+v", c.name, badge, card)
			}
		})
	}
}

// TestBrowserHeadlessContainedFixedStaysInItsWrapper is the other half: a
// `position: fixed` bar inside a containment box is fixed to that box, as CSS
// says, so it must not jump to the screen's corner.
func TestBrowserHeadlessContainedFixedStaysInItsWrapper(t *testing.T) {
	cases := []struct{ name, decl string }{
		{"transform", "transform:translateZ(0)"},
		{"filter", "filter:saturate(1.1)"},
		{"contain-paint", "contain:paint"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHeadlessBrowser(t)
			_, layout := h.load("containing-fixed-"+c.name, containingCardHTML(c.decl))
			card := h.boxAround(layout, "Card")
			bar, _ := h.floatTextRect(layout, "Bar")
			if !headlessContains(card, bar, 6) {
				t.Fatalf("%s: fixed bar is not held by its wrapper: bar=%+v card=%+v", c.name, bar, card)
			}
		})
	}
}

// headlessContains reports whether inner lies within outer, allowing the
// reader's painted edge the given tolerance beyond it.
func headlessContains(outer, inner sdl.Rect, tolerance int32) bool {
	if outer.W <= 0 || outer.H <= 0 {
		return false
	}
	return inner.X >= outer.X-tolerance && inner.Y >= outer.Y-tolerance &&
		inner.X+inner.W <= outer.X+outer.W+tolerance &&
		inner.Y+inner.H <= outer.Y+outer.H+tolerance
}
