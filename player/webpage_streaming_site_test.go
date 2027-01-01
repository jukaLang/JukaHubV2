package main

import "testing"

// Tailwind's preflight resets every element with `border:0 solid #e5e7eb`.
// That shorthand declares no positive width and must draw no frame around
// every box on a Tailwind page.
func TestWebBorderResetZeroWidthPaintsNothing(t *testing.T) {
	legibleTestInitFonts(t)
	source := `<style>*,:before,:after{box-sizing:border-box;border:0 solid #e5e7eb}` +
		`.box{padding:8px;background:#eee}</style><div class="box">Hello</div>`
	layout := parseWebPage(source, "", "https://example.com/").computeLayout(&Config{}, Element{Font: "body"}, 720)
	found := 0
	for _, r := range layout.Rects {
		if r.IsBorder && (r.Stroke || r.Thickness > 0) {
			found++
		}
	}
	for _, f := range layout.Floats {
		for _, r := range f.Rects {
			if r.IsBorder && (r.Stroke || r.Thickness > 0) {
				found++
			}
		}
	}
	if found != 0 {
		t.Fatalf("a zero-width border reset drew %d border rects", found)
	}
}

// A nowrap row inside an overflow-hidden ancestor is clipped sideways. It
// must stay on one line instead of stacking every item into its own row.
func TestWebOverflowClipMarqueeStaysOnOneRow(t *testing.T) {
	legibleTestInitFonts(t)
	source := `<style>.clip{overflow:hidden}.strip{display:flex;flex-direction:row;gap:12px;padding:8px}` +
		`.strip span{white-space:nowrap;flex-shrink:0}</style>` +
		`<div class="clip"><div class="strip">` +
		`<span>AlphaBetaGammaDelta Epsilon</span><span>BetaGammaDeltaEpsilon Zeta</span>` +
		`<span>GammaDeltaEpsilonZeta Eta</span><span>DeltaEpsilonZetaEta Theta</span>` +
		`<span>EpsilonZetaEtaTheta Iota</span><span>ZetaEtaThetaIota Kappa</span>` +
		`</div></div>`
	layout := parseWebPage(source, "", "https://example.com/").computeLayout(&Config{}, Element{Font: "body"}, 420)
	row0, x0 := webTestTextPosition(t, layout, "AlphaBetaGammaDelta")
	for i, text := range []string{"BetaGammaDeltaEpsilon", "GammaDeltaEpsilonZeta", "DeltaEpsilonZetaEta", "EpsilonZetaEtaTheta", "ZetaEtaThetaIota"} {
		row, x := webTestTextPosition(t, layout, text)
		if row != row0 {
			t.Fatalf("marquee item %d %q wrapped to row %d; item 0 is on row %d", i+1, text, row, row0)
		}
		if x <= x0 {
			t.Fatalf("marquee item %q at x=%d is not after the previous item at x=%d", text, x, x0)
		}
		x0 = x
	}
}

// A muted autoplay loop with no controls is decoration (a hero background
// clip), not a video the reader should offer as a play card.
func TestWebDecorativeHeroVideoIsNotAPlayCard(t *testing.T) {
	legibleTestInitFonts(t)
	source := `<video autoplay muted loop playsinline><source src="https://example.com/intro.mp4"></video><p>After video</p>` +
		`<video controls src="https://example.com/episode.mp4"></video>`
	layout := parseWebPage(source, "", "https://example.com/").computeLayout(&Config{}, Element{Font: "body"}, 720)
	if len(layout.Videos) != 1 {
		t.Fatalf("want only the controlled video as a play card, got %d cards", len(layout.Videos))
	}
	webTestTextPosition(t, layout, "After")
}

// A rule that only names an outline style (no width) must not draw a ring by
// itself, and the ring colour Tailwind sets on every element must not turn it
// into a frame around every box.
func TestWebOutlineStyleAloneDrawsNoFrame(t *testing.T) {
	legibleTestInitFonts(t)
	source := `<style>*{outline-color:#eee}.x{outline-style:solid;padding:8px;background:#222;color:#fff}</style>` +
		`<div class="x">Hello</div>`
	layout := parseWebPage(source, "", "https://example.com/").computeLayout(&Config{}, Element{Font: "body"}, 720)
	found := 0
	for _, r := range layout.Rects {
		if r.IsBorder && r.Stroke {
			found++
		}
	}
	if found != 0 {
		t.Fatalf("outline-style alone drew %d outline frames", found)
	}
}

// An inline entrance fade leaves opacity:0 in the server HTML until scripts
// reveal it. Without scripts the reader must show the content, not hide it.
func TestWebInlineFadeStartShowsContent(t *testing.T) {
	legibleTestInitFonts(t)
	source := `<div style="opacity:0;transition:opacity 180ms ease-out"><span>Lunar wordmark</span></div>` +
		`<div style="opacity:0">Hidden panel</div>`
	doc := parseWebPage(source, "", "https://example.com/")
	layout := doc.computeLayout(&Config{}, Element{Font: "body"}, 720)
	webTestTextPosition(t, layout, "Lunar")
	for _, row := range layout.Rows {
		for _, run := range row.Runs {
			if run.Text == "Hidden panel" && !run.Invisible {
				t.Fatalf("an opacity:0 element with no fade transition must stay hidden")
			}
		}
	}
}
