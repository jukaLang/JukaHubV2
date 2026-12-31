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
		{"rotate-property", "rotate:45deg"},
		{"scale-property", "scale:1.5"},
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
			// The badge is in the card's top half, at its left and top insets
			// (16 CSS px, scaled by the harness).
			if badge.Y > card.Y+card.H/2 {
				t.Fatalf("%s: badge is not near the card's top: badge=%+v card=%+v", c.name, badge, card)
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

// TestBrowserHeadlessTranslatePropertyCentresLayer covers the individual
// `translate` property, which Tailwind 4 emits for its translate utilities:
// left/top 50% plus `translate: -50% -50%` centres a dialog layer, exactly as
// `transform: translate(-50%, -50%)` does.
func TestBrowserHeadlessTranslatePropertyCentresLayer(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-family:sans-serif}
		.wrap{position:relative;width:600px;height:400px;background:#dde3ee}
		.hint{margin:0;padding:8px;font-size:12px}
		.modal{position:absolute;left:50%;top:50%;width:240px;height:120px;background:#123;color:#fff;translate:-50% -50%}
	</style><p>Intro text</p>
	<div class="wrap"><p class="hint">Wrapper hint</p><div class="modal">Centred dialog</div></div>`
	_, layout := h.load("translate-property", html)
	wrap := h.boxAround(layout, "Wrapper")
	box := h.floatBoxAround(layout, "Centred")
	if dx := box.X + box.W/2 - (wrap.X + wrap.W/2); dx < -24 || dx > 24 {
		t.Fatalf("translate: -50%% did not centre the dialog across its wrapper: box=%+v wrap=%+v", box, wrap)
	}
	if dy := box.Y + box.H/2 - (wrap.Y + wrap.H/2); dy < -24 || dy > 24 {
		t.Fatalf("translate: -50%% did not centre the dialog down its wrapper: box=%+v wrap=%+v", box, wrap)
	}
}

// TestBrowserHeadlessStickyKeepsItsStackingContext covers a sticky bar inside
// a stacking context: the bar's own z-index orders it inside the card's
// z-index, as CSS does, so a z-index: 2 panel beside the card stays over it.
func TestBrowserHeadlessStickyKeepsItsStackingContext(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-family:sans-serif}
		.card{position:relative;z-index:1;height:300px;background:#eef;margin:20px}
		.bar{position:sticky;top:0;z-index:50;background:#123;color:#fff;padding:8px}
		.panel{position:relative;z-index:2;background:#fed;padding:10px;margin:-120px 20px 0}
	</style>
	<div class="card"><div class="bar">Pinned bar</div><p>Card copy</p></div>
	<div class="panel">Panel copy</div>`
	_, layout := h.load("sticky-context", html)
	if len(layout.Stickies) != 1 {
		t.Fatalf("expected one sticky bar, got %d", len(layout.Stickies))
	}
	key := layout.Stickies[0].Key
	if key.n < 2 || key.levels[0].z != 1 || key.levels[1].z != 50 {
		t.Fatalf("sticky bar's stacking key does not nest in its card's context: %+v", key)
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

// TestBrowserHeadlessStackingContextTriggers covers the CSS properties that
// establish a stacking context even though the reader draws none of their
// effect: a positioned, z-indexed child inside such a container must nest
// its stacking key in the container's context instead of competing at page
// level (no z-index leakage).
func TestBrowserHeadlessStackingContextTriggers(t *testing.T) {
	cases := []struct {
		name, decl string
	}{
		{"opacity", "opacity:0.5"},
		{"transform", "transform:translateZ(0)"},
		{"rotate", "rotate:45deg"},
		{"scale", "scale:1.5"},
		{"translate", "translate:0 0"},
		{"filter", "filter:blur(2px)"},
		{"backdrop-filter", "backdrop-filter:blur(2px)"},
		{"clip-path", "clip-path:inset(0)"},
		{"mask", "mask:linear-gradient(#000,#fff)"},
		{"perspective", "perspective:800px"},
		{"isolation", "isolation:isolate"},
		{"mix-blend-mode", "mix-blend-mode:multiply"},
		{"will-change", "will-change:transform"},
		{"contain-paint", "contain:paint"},
		{"content-visibility", "content-visibility:auto"},
		{"backface-visibility", "backface-visibility:hidden"},
		{"transform-style", "transform-style:preserve-3d"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHeadlessBrowser(t)
			html := `<style>
				body{margin:0;font-family:sans-serif}
				.wrap{` + c.decl + `;position:relative;width:400px;height:200px;background:#eef;margin:20px}
				.layer{position:absolute;top:8px;left:8px;width:80px;height:40px;background:#123;color:#fff;z-index:5}
				.sibling{position:relative;z-index:2;background:#fed;padding:10px;margin:-120px 20px 0}
			</style>
			<div class="wrap"><div class="layer">Layer</div></div>
			<div class="sibling">Sibling</div>`
			_, layout := h.load("sc-"+c.name, html)
			// Find the layer float.
			var found bool
			for _, f := range layout.Floats {
				if f.Key.n >= 2 {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("%s: positioned layer did not nest in its container's stacking context (no float with >=2 key levels)", c.name)
			}
		})
	}
}
