package main

import (
	"net/url"
	"strings"
	"testing"
)

const anchorFixtureHTML = `<!doctype html>
<html><head><base href="https://fixture.jukahub.test/">
<style>
html { scroll-padding-top: 50px; }
body { margin: 0; font-size: 16px; }
header { position: sticky; top: 0; height: 48px; background: #222; color: #fff; }
h2 { scroll-margin-top: 75px; }
p { margin: 0 0 8px 0; }
.spacer { height: 1200px; }
</style></head>
<body>
<header>Sticky site header</header>
<div class="spacer">Long lead-in before the first heading.</div>
<h2 id="history">History</h2>
<p>History section text.</p>
<h2 id="later">Later section</h2>
<p>Later section text.</p>
</body></html>`

func TestWebAnchorJumpClearsStickyHeader(t *testing.T) {
	h := newHeadlessBrowser(t)
	doc, layout := h.load("anchor_gap", anchorFixtureHTML)

	if got, want := doc.ScrollPaddingTop, 50.0; got != want {
		t.Fatalf("document scroll-padding-top = %v, want %v", got, want)
	}
	anchor, ok := layout.Anchors["history"]
	if !ok {
		t.Fatalf("layout has no anchor for #history (anchors=%v)", layout.Anchors)
	}
	if got, want := anchor.Gap, 125.0; got != want {
		t.Fatalf("anchor gap = %v px, want scroll-margin-top 75 + scroll-padding-top 50 = %v", got, want)
	}
	row, ok := webAnchorRow(layout, "history")
	if !ok {
		t.Fatal("webAnchorRow(#history) not found")
	}
	if row >= anchor.Row {
		t.Fatalf("anchor row %d not above its target row %d", row, anchor.Row)
	}
	if _, ok := webAnchorRow(layout, "no-such-id"); ok {
		t.Fatal("webAnchorRow returned true for a missing anchor")
	}

	// The element lands below the sticky header the page pins.
	var sticky webFloat
	found := false
	for _, f := range layout.Stickies {
		if f.H > 0 && f.W > 0 && f.Top == 0 {
			sticky, found = f, true
			break
		}
	}
	if !found {
		t.Fatalf("fixture sticky header not collected into layout.Stickies (%d entries)", len(layout.Stickies))
	}
	landing := int32(anchor.Row-row) * layout.RowH
	if landing < sticky.H {
		t.Fatalf("heading lands at y=%d px, covered by %d px sticky header (row=%d anchorRow=%d rowH=%d)", landing, sticky.H, row, anchor.Row, layout.RowH)
	}
}

func TestBrowserResolveAndExtractKeepSectionFragments(t *testing.T) {
	base := "https://en.wikipedia.org/wiki/Web_browser"
	got, ok := browserResolveLink(base, "#History")
	if !ok || got != base+"#History" {
		t.Fatalf("browserResolveLink(#History) = %q, %v; want %q", got, ok, base+"#History")
	}
	if _, ok := browserResolveLink(base, "#"); ok {
		t.Fatal("browserResolveLink accepted a bare #")
	}
	if got, ok := browserResolveLink(base, "Other_page#See_also"); !ok || got != "https://en.wikipedia.org/wiki/Other_page#See_also" {
		t.Fatalf("browserResolveLink(Other_page#See_also) = %q, %v", got, ok)
	}

	bu, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	links := extractBrowserLinks(`<p><a href="#History">History</a><a href="#">Top</a></p>`, bu)
	if len(links) != 1 || links[0].URL != base+"#History" || links[0].Text != "History" {
		t.Fatalf("extractBrowserLinks = %+v, want one History link to %s#History", links, base)
	}
	if !webHrefFollowable("#History") {
		t.Fatal("webHrefFollowable(#History) = false")
	}
	if webHrefFollowable("#") || webHrefFollowable("") {
		t.Fatal("webHrefFollowable accepted an empty href or bare #")
	}
}

func TestBrowserJumpFragmentSamePageAndPendingAnchor(t *testing.T) {
	h := newHeadlessBrowser(t)
	doc, layout := h.load("anchor_jump", anchorFixtureHTML)
	wantRow, ok := webAnchorRow(layout, "history")
	if !ok {
		t.Fatal("webAnchorRow(#history) not found")
	}

	oldY, oldV, oldCool := textBrowserScrollY, textBrowserScrollVelocity, textBrowserScrollCooldown
	if h.config.Variables.Custom == nil {
		h.config.Variables.Custom = map[string]interface{}{}
	}
	oldPending, oldAddr := browserPending, textBrowserAddress(h.config)
	t.Cleanup(func() {
		textBrowserScrollY, textBrowserScrollVelocity, textBrowserScrollCooldown = oldY, oldV, oldCool
		browserPending = oldPending
		if h.config.Variables.Custom != nil {
			h.config.Variables.Custom[textBrowserURLVariable] = oldAddr
		}
	})

	base := doc.URL
	base = strings.Split(base, "#")[0]
	h.config.Variables.Custom[textBrowserURLVariable] = base
	target, ok := browserResolveLink(base, "#history")
	if !ok {
		t.Fatal("browserResolveLink(#history) failed")
	}
	textBrowserScrollY = 0
	if !browserJumpFragment(h.config, h.elem, "#history", target) {
		t.Fatal("browserJumpFragment did not claim same-page link")
	}
	wantScroll := wantRow
	if maxRow := browserScrollMax(h.elem, layout); wantScroll > maxRow {
		wantScroll = maxRow
	}
	if textBrowserScrollY != wantScroll {
		t.Fatalf("same-page jump scroll = %d, want %d (clamped to scroll max)", textBrowserScrollY, wantScroll)
	}
	if got := textBrowserAddress(h.config); got != base+"#history" {
		t.Fatalf("address after jump = %q, want %q", got, base+"#history")
	}

	// A cross-page section link arms the pending jump for the loaded layout.
	address := "https://en.wikipedia.org/wiki/Web_browser#history"
	browserScrollPendingClear()
	browserScrollPendingSetAnchor(address, "history")
	textBrowserScrollY = 0
	browserScrollPendingApply(address, 100000, layout)
	if textBrowserScrollY != wantRow {
		t.Fatalf("pending anchor scroll = %d, want %d", textBrowserScrollY, wantRow)
	}
	if browserPending.active {
		t.Fatal("pending anchor was not consumed")
	}

	// A missing fragment leaves the view at its remembered row, clamped.
	browserScrollPendingSetAnchor(address, "missing")
	textBrowserScrollY = 0
	browserScrollPendingApply(address, 100000, layout)
	if textBrowserScrollY != 0 {
		t.Fatalf("missing anchor scrolled to %d, want fallback 0", textBrowserScrollY)
	}

	// A same-host link with a different path is not a same-page jump.
	if browserJumpFragment(h.config, h.elem, "https://example.org/other#history", "https://example.org/other#history") {
		t.Fatal("browserJumpFragment claimed another page's link")
	}
}
