package main

// webpage_emptyslot_test.go covers the ad-space contract: a box left with no
// content by the ad pass reserves no height of its own, even when the page sized
// it with a height, min-height or aspect-ratio, while a skeleton banner the page
// paints with a real gradient is kept.

import (
	"strings"
	"testing"
)

func emptySlotRows(t *testing.T, html string) int {
	t.Helper()
	h := newHeadlessBrowser(t)
	_, layout := h.load("emptyslot-"+strings.ReplaceAll(html, " ", ""), html)
	return len(layout.Rows)
}

// TestWebEmptiedAdSlotTakesNoHeight lays an empty, undecorated wrapper between
// two paragraphs. A height, min-height or aspect-ratio the page gave it must not
// push the second paragraph down: the box paints nothing and holds nothing.
func TestWebEmptiedAdSlotTakesNoHeight(t *testing.T) {
	for _, tc := range []struct{ name, style string }{
		{"height", "height:320px"},
		{"min-height", "min-height:320px"},
		{"aspect-ratio", "width:240px;aspect-ratio:2/1"},
		{"height and aspect-ratio", "height:320px;min-height:280px;aspect-ratio:2/1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plain := emptySlotRows(t, `<html><body><p>Before line</p><p>After line</p></body></html>`)
			withSlot := emptySlotRows(t, `<html><body><p>Before line</p><div id="slot" style="`+tc.style+`"></div><p>After line</p></body></html>`)
			if withSlot > plain {
				t.Fatalf("the emptied slot adds %d rows", withSlot-plain)
			}
		})
	}
}

// TestWebEmptiedAdSlotTakesNoWidth parses an empty box with an inline width,
// min-width, height and flex basis. After the collapse no box keeps those
// sizes, so the slot contributes no column and no row.
func TestWebEmptiedAdSlotTakesNoWidth(t *testing.T) {
	doc := parseWebPage(`<html><body><div id="slot" style="width:300px;min-width:300px;height:200px;flex-basis:300px"></div><p>Tail line</p></body></html>`, "", "https://fixture.jukahub.test/")
	if doc == nil {
		t.Fatal("no document")
	}
	for id, info := range doc.Boxes {
		if info.style.Width > 0 || info.style.MinWidth > 0 || info.style.MaxWidth > 0 || info.style.Height > 0 || info.style.MinHeight > 0 || info.style.MaxHeight > 0 || info.style.FlexBasis > 0 {
			t.Fatalf("box %d keeps width %.0f/%.0f and height %.0f/%.0f after the collapse",
				id, info.style.Width, info.style.MinWidth, info.style.Height, info.style.MinHeight)
		}
	}
}

// TestWebEmptiedAdSlotLeavesNoRect renders an empty, ad-named,
// position:relative slot with inline width/min-width/max-width/height/
// flex-basis, padding and margin between two paragraphs. The slot must paint
// nothing and take no rows.
func TestWebEmptiedAdSlotLeavesNoRect(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, plainLayout := h.load("emptyslot-rect-plain",
		`<html><body><p>Before line</p><p>After line</p></body></html>`)
	h2 := newHeadlessBrowser(t)
	_, slotLayout := h2.load("emptyslot-rect-slot",
		`<html><body><p>Before line</p><div class="ad-slot" style="position:relative;width:300px;min-width:300px;max-width:300px;height:320px;min-height:200px;flex-basis:300px;padding:20px;margin:40px;background:#eeeeee"></div><p>After line</p></body></html>`)
	if len(slotLayout.Backgrounds) > len(plainLayout.Backgrounds) {
		t.Fatalf("the emptied slot paints %d extra surface(s)", len(slotLayout.Backgrounds)-len(plainLayout.Backgrounds))
	}
	if len(slotLayout.Rects) > len(plainLayout.Rects) {
		t.Fatalf("the emptied slot paints %d extra rect(s)", len(slotLayout.Rects)-len(plainLayout.Rects))
	}
	if len(slotLayout.Rows) > len(plainLayout.Rows) {
		t.Fatalf("the emptied slot adds %d rows", len(slotLayout.Rows)-len(plainLayout.Rows))
	}
	plainPos, plainRow, ok := headlessFindRun(plainLayout, "After")
	if !ok {
		t.Fatal("the plain page did not lay out its second paragraph")
	}
	slotPos, slotRow, ok := headlessFindRun(slotLayout, "After")
	if !ok {
		t.Fatal("the slot page did not lay out its second paragraph")
	}
	if slotPos.X != plainPos.X || slotRow.Y != plainRow.Y {
		t.Fatalf("the emptied slot moved the next line: plain=%d,%d slot=%d,%d", plainPos.X, plainRow.Y, slotPos.X, slotRow.Y)
	}
}

// TestWebEmptiedAdSlotFlexRowKeepsTheParagraphLeft puts the same slot first in a
// flex row. The paragraph beside it must start at the page's left content edge.
func TestWebEmptiedAdSlotFlexRowKeepsTheParagraphLeft(t *testing.T) {
	page := func(slot string) string {
		return `<html><body><div style="display:flex"><div ` + slot + `></div><p>Probe word</p></div><p>Tail line</p></body></html>`
	}
	plain := newHeadlessBrowser(t)
	_, plainLayout := plain.load("emptyslot-row-plain", page(`id="gone"`))
	slotted := newHeadlessBrowser(t)
	slotDoc, slotLayout := slotted.load("emptyslot-row-slot", page(`class="ad-slot" style="position:relative;width:300px;min-width:300px;height:200px;flex-basis:300px;padding:20px"`))
	// The slot's own rect is zero in both axes: its box keeps no size, and
	// nothing is painted with its ID.
	slotID := 0
	for id, info := range slotDoc.Boxes {
		if info.slot {
			slotID = id
		}
	}
	if slotID == 0 {
		t.Fatal("the slot box was cut before layout; the fixture no longer reaches the collapse")
	}
	if st := slotDoc.Boxes[slotID].style; st.Width > 0 || st.Height > 0 || st.MinWidth > 0 || st.MinHeight > 0 || st.MaxWidth > 0 || st.MaxHeight > 0 || st.FlexBasis > 0 {
		t.Fatalf("the emptied slot keeps its own size: w=%.0f h=%.0f min=%.0f/%.0f max=%.0f/%.0f basis=%.0f",
			st.Width, st.Height, st.MinWidth, st.MinHeight, st.MaxWidth, st.MaxHeight, st.FlexBasis)
	}
	for _, r := range slotLayout.Rects {
		if r.BoxID == slotID {
			t.Fatalf("the emptied slot paints a rect: %v", r.Rect)
		}
	}
	for _, bg := range slotLayout.Backgrounds {
		if bg.BoxID == slotID {
			t.Fatalf("the emptied slot paints a surface: %v", bg.Rect)
		}
	}
	plainPos, plainRow, ok := headlessFindRun(plainLayout, "Probe")
	if !ok {
		t.Fatal("the plain page did not lay out its paragraph")
	}
	slotPos, slotRow, ok := headlessFindRun(slotLayout, "Probe")
	if !ok {
		t.Fatal("the page with the slot did not lay out its paragraph")
	}
	if slotPos.X != plainPos.X || slotRow.Y != plainRow.Y {
		t.Fatalf("the emptied slot moved the paragraph: plain=%d,%d slot=%d,%d", plainPos.X, plainRow.Y, slotPos.X, slotRow.Y)
	}
	if len(slotLayout.Backgrounds) > len(plainLayout.Backgrounds) || len(slotLayout.Rects) > len(plainLayout.Rects) {
		t.Fatalf("the emptied slot paints a surface: backgrounds %d/%d rects %d/%d",
			len(slotLayout.Backgrounds), len(plainLayout.Backgrounds), len(slotLayout.Rects), len(plainLayout.Rects))
	}
}

// TestWebEmptiedAdSlotCollapseIsWhyTheSpaceGoes reruns the rendered page with
// the collapse switched off, the way a test can: the same empty slot must then
// take its rows, so the test above is known to depend on the collapse and not
// on some other pass. The switch is a test hook, never set in a build.
func TestWebEmptiedAdSlotCollapseIsWhyTheSpaceGoes(t *testing.T) {
	slot := `<html><body><p>Before line</p><div class="ad-slot" style="position:relative;width:300px;min-width:300px;max-width:300px;height:320px;min-height:200px;flex-basis:300px;padding:20px;margin:40px;background:#eeeeee"></div><p>After line</p></body></html>`
	plain := `<html><body><p>Before line</p><p>After line</p></body></html>`
	shot := func(name, html string) *webLayout {
		h := newHeadlessBrowser(t)
		_, layout := h.load(name, html)
		return layout
	}
	if on, want := shot("emptyslot-proof-on-slot", slot), shot("emptyslot-proof-on-plain", plain); len(on.Rows) != len(want.Rows) {
		t.Fatalf("with the collapse on, the slot page has %d rows, the control %d", len(on.Rows), len(want.Rows))
	}
	webSlotCollapseDisabled = true
	defer func() { webSlotCollapseDisabled = false }()
	off, control := shot("emptyslot-proof-off-slot", slot), shot("emptyslot-proof-off-plain", plain)
	if len(off.Rows) <= len(control.Rows) {
		t.Fatalf("with the collapse off the slot page still has %d rows (control %d): the collapse is not what keeps the space", len(off.Rows), len(control.Rows))
	}
	t.Logf("collapse off: slot page %d rows, control %d", len(off.Rows), len(control.Rows))
}

// TestWebRemoveAdsKeepsAGradientSkeleton checks the ad pass itself: a plain
// shimmer placeholder is cut, but a shimmer banner with a real gradient is a
// visible surface and survives.
func TestWebRemoveAdsKeepsAGradientSkeleton(t *testing.T) {
	src := `<html><body>` +
		`<div class="shimmer_banner" style="height:120px;background:linear-gradient(#eee,#fff)"></div>` +
		`<div class="shimmer_shimmer__GgM0s" style="height:80px"></div>` +
		`</body></html>`
	cleaned, _ := webRemoveAds(src, "https://fixture.jukahub.test/")
	if !strings.Contains(cleaned, "shimmer_banner") {
		t.Fatal("a shimmer banner with a real gradient was cut")
	}
	if strings.Contains(cleaned, "shimmer_shimmer") {
		t.Fatal("a plain shimmer placeholder survived the ad pass")
	}
}

// TestWebRemoveAdsTakesTheSizedWrapperWithItsAd cuts an ad inside a wrapper the
// page sized itself: the wrapper must go with it, so no inline height or
// min-height is left behind as a gap.
func TestWebRemoveAdsTakesTheSizedWrapperWithItsAd(t *testing.T) {
	src := `<html><body><p>Before</p>` +
		`<div style="height:320px;min-height:280px"><div class="ad-slot" data-testid="ad-slot">Advertisement<div>Ad body</div></div></div>` +
		`<p>After</p></body></html>`
	cleaned, n := webRemoveAds(src, "https://fixture.jukahub.test/")
	if n == 0 {
		t.Fatal("the ad was not cut")
	}
	if strings.Contains(cleaned, "height:320px") {
		t.Fatalf("the sized wrapper survived the cut: %s", cleaned)
	}
	if !strings.Contains(cleaned, "Before") || !strings.Contains(cleaned, "After") {
		t.Fatal("the ad pass cut the page's own text")
	}
}
