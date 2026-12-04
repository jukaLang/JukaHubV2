package main

// webpage_inlineblock_overflow_test.go — a sized inline box stays the size its
// CSS gives it, whatever is inside it.
//
// A declared-width box whose label is wider used to widen to the label on one
// edge and to be clipped nowhere, so the box's background, its border and the
// text after it all moved with the label. These fixtures assert the declared
// outer geometry and the following content's start for a box whose label
// overflows it (visible, hidden and ellipsized), a sized box nested in a sized
// box (each keeps its own width), and `max-width` capping a box that has no
// width of its own. Each fixture also carries a control that must not change: an
// auto-width box still hugs its label, and a box whose label fits still fills
// exactly its declared width.

import (
	"image/color"
	"strings"
	"testing"
)

// placedRunStarting is the first placed run whose text begins with prefix: a
// box that clips its label places a shortened word, so the fixture's word is
// found by its start.
func placedRunStarting(layout *webLayout, prefix string) (webRunPos, bool) {
	for _, row := range layout.Rows {
		for _, run := range row.Runs {
			if strings.HasPrefix(run.Text, prefix) {
				return run, true
			}
		}
	}
	return webRunPos{}, false
}

// inlineTextWidth is a run's text as placed, measured in layout pixels.
func inlineTextWidth(run webRunPos) int32 {
	if run.Font == nil {
		return 0
	}
	w, _, err := run.Font.SizeUTF8(run.Text)
	if err != nil {
		return 0
	}
	return int32(w)
}

// TestInlineBlockOverWideLabelKeepsDeclaredWidth: a 60px box whose label is
// wider than 60px is 60px in the line and in the paint, and the text after it
// starts at its declared edge — while the label, which the page lets overflow,
// is painted past that edge.
func TestInlineBlockOverWideLabelKeepsDeclaredWidth(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		div{margin:0 0 10px 0}
		.box{display:inline-block;width:60px;background:#2b6cb0;color:#fde68a}
		.auto{display:inline-block;background:#4a5568;color:#fde68a}
	</style>
	<div><span class="box">overflowing</span><span>t1</span></div>
	<div><span class="auto">wide</span><span>t2</span></div>`
	_, layout := h.load("inline-block-over-wide", html)

	label := headlessPlacedRuns(layout, "overflowing")
	if len(label) == 0 {
		t.Fatalf("the over-wide label was not laid out")
	}
	box := label[0].webRunPos
	if box.Chip == nil {
		t.Fatalf("the box painted no inline box")
	}
	boxW := h.cssPx(60)
	if got := inlineChipWidth(box); got < boxW-3 || got > boxW+3 {
		t.Fatalf("a 60px box round an over-wide label laid out %dpx wide", got)
	}
	if got := inlineTextWidth(box); got <= boxW {
		t.Fatalf("fixture label is %dpx, not wider than the %dpx box", got, boxW)
	}
	left := box.X - box.ChipLead
	if box.X+inlineTextWidth(box) <= left+boxW {
		t.Fatalf("overflow:visible trimmed the label: it ends at %d, the box at %d", box.X+inlineTextWidth(box), left+boxW)
	}

	// What follows starts at the declared edge, not at the end of the label.
	tail := headlessPlacedRuns(layout, "t1")
	if len(tail) == 0 {
		t.Fatalf("the run after the box was dropped")
	}
	if d := abs64(int64(tail[0].X - tail[0].SpaceBefore - (left + boxW))); d > 3 {
		t.Fatalf("the text after a 60px box started %dpx from its declared edge", d)
	}

	// The control: no width of its own, so the box still hugs its label.
	auto := headlessPlacedRuns(layout, "wide")
	if len(auto) == 0 || auto[0].Chip == nil {
		t.Fatalf("the auto-width control was not laid out as a box")
	}
	if got, hug := inlineChipWidth(auto[0].webRunPos), inlineTextWidth(auto[0].webRunPos); got > hug+8 {
		t.Fatalf("an auto-width box grew to %dpx round a %dpx label", got, hug)
	}

	raster := h.rasterize("inline-block-over-wide")
	painted, ok := inlineColorBox(raster, color.NRGBA{R: 0x2b, G: 0x6c, B: 0xb0, A: 255}, 8)
	if !ok {
		t.Fatalf("the box's background was not painted")
	}
	if painted.W < boxW-3 || painted.W > boxW+3 {
		t.Fatalf("the painted box is %dpx wide, want %d", painted.W, boxW)
	}
	ink, ok := inlineColorBox(raster, color.NRGBA{R: 0xfd, G: 0xe6, B: 0x8a, A: 255}, 24)
	if !ok {
		t.Fatalf("the label was not painted")
	}
	if ink.X+ink.W <= painted.X+painted.W {
		t.Fatalf("overflow:visible clipped the label: its ink ends at %d, the painted box at %d", ink.X+ink.W, painted.X+painted.W)
	}
}

// TestInlineBlockClippedOverflowTrimsTheLabel: a box that hides its overflow
// stops its label at its padding edge — with an ellipsis where the page asks
// for one, as a prefix where it asks for a plain clip — and is still its
// declared width, with the next text at that edge.
func TestInlineBlockClippedOverflowTrimsTheLabel(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		div{margin:0 0 10px 0}
		.trunc{display:inline-block;width:60px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;background:#2f855a;color:#fde68a}
		.hide{display:inline-block;width:60px;overflow:hidden;white-space:nowrap;background:#2b6cb0;color:#fde68a}
		.fits{display:inline-block;width:60px;background:#4a5568;color:#fde68a}
	</style>
	<div><span class="trunc">overflowing</span><span>u1</span></div>
	<div><span class="hide">overflowing</span><span>u2</span></div>
	<div><span class="fits">ok</span><span>u3</span></div>`
	_, layout := h.load("inline-block-clip", html)

	boxW := h.cssPx(60)
	// Both boxes' labels begin with the same letters: take them in row order,
	// the ellipsized box first.
	var labels []webRunPos
	for _, row := range layout.Rows {
		for _, run := range row.Runs {
			if run.Chip != nil && strings.HasPrefix(run.Text, "overfl") {
				labels = append(labels, run)
				break
			}
		}
	}
	if len(labels) != 2 {
		t.Fatalf("found %d clipped labels, want 2", len(labels))
	}
	trunc, clipped := labels[0], labels[1]
	if runs := headlessPlacedRuns(layout, "overflowing"); len(runs) != 0 {
		t.Fatalf("overflow:hidden left the label untrimmed (%d runs)", len(runs))
	}

	if !strings.HasSuffix(strings.TrimSpace(trunc.Text), "…") {
		t.Fatalf("text-overflow:ellipsis placed %q, which has no ellipsis", trunc.Text)
	}
	if trunc.Chip == nil {
		t.Fatalf("the ellipsized box painted no inline box")
	}
	if got := inlineChipWidth(trunc); got < boxW-3 || got > boxW+3 {
		t.Fatalf("the ellipsized box laid out %dpx wide, want %d", got, boxW)
	}
	if got := inlineTextWidth(trunc); got > boxW-2 {
		t.Fatalf("the ellipsized label is %dpx wide in a %dpx box", got, boxW)
	}
	if tail := headlessPlacedRuns(layout, "u1"); len(tail) == 0 {
		t.Fatalf("the run after the ellipsized box was dropped")
	} else if d := abs64(int64(tail[0].X - tail[0].SpaceBefore - (trunc.X - trunc.ChipLead + boxW))); d > 3 {
		t.Fatalf("the text after the ellipsized box started %dpx from its declared edge", d)
	}

	// The plain clip keeps the label's first letters and no ellipsis.
	if strings.Contains(clipped.Text, "…") {
		t.Fatalf("text-overflow:clip placed %q with an ellipsis", clipped.Text)
	}
	if clipped.Chip == nil {
		t.Fatalf("the clipped box painted no inline box")
	}
	if got := inlineChipWidth(clipped); got < boxW-3 || got > boxW+3 {
		t.Fatalf("the clipped box laid out %dpx wide, want %d", got, boxW)
	}
	if got := inlineTextWidth(clipped); got > boxW-2 {
		t.Fatalf("the clipped label is %dpx wide in a %dpx box", got, boxW)
	}

	// The control: a label that fits still fills exactly the declared width and
	// keeps every letter.
	fits := headlessPlacedRuns(layout, "ok")
	if len(fits) == 0 || fits[0].Chip == nil {
		t.Fatalf("the fitting control was not laid out as a box")
	}
	if got := inlineChipWidth(fits[0].webRunPos); got < boxW-3 || got > boxW+3 {
		t.Fatalf("a fitting label in a 60px box laid out %dpx wide", got)
	}
	if tail := headlessPlacedRuns(layout, "u3"); len(tail) == 0 {
		t.Fatalf("the run after the fitting box was dropped")
	} else if d := abs64(int64(tail[0].X - tail[0].SpaceBefore - (fits[0].X - fits[0].ChipLead + boxW))); d > 3 {
		t.Fatalf("the text after a fitting box started %dpx from its declared edge", d)
	}

	// Both clipped labels stop inside their padding edge, so no ink of theirs
	// runs past one box's width from the page's left edge.
	raster := h.rasterize("inline-block-clip")
	ink, ok := inlineColorBox(raster, color.NRGBA{R: 0xfd, G: 0xe6, B: 0x8a, A: 255}, 24)
	if !ok {
		t.Fatalf("the labels were not painted")
	}
	if ink.W > boxW+3 {
		t.Fatalf("a clipped label's ink is %dpx wide in a %dpx box", ink.W, boxW)
	}
}

// TestInlineBlockNestedSizedBoxesSizeIndependently: a 40px box inside a 160px
// box is 40px and the outer box is still 160px, with the text after it at the
// outer box's declared edge.
func TestInlineBlockNestedSizedBoxesSizeIndependently(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		.outer{display:inline-block;width:160px;background:#2b6cb0;color:#fde68a}
		.inner{display:inline-block;width:40px;background:#c53030;color:#ffffff}
	</style>
	<div><span class="outer">A<span class="inner">B</span>C</span><span>t4</span></div>`
	_, layout := h.load("inline-block-nested", html)

	outerW, innerW := h.cssPx(160), h.cssPx(40)
	a := headlessPlacedRuns(layout, "A")
	b := headlessPlacedRuns(layout, "B")
	c := headlessPlacedRuns(layout, "C")
	if len(a) == 0 || len(b) == 0 || len(c) == 0 {
		t.Fatalf("the nested boxes' labels were not placed (A=%d B=%d C=%d)", len(a), len(b), len(c))
	}
	if a[0].Chip == nil || b[0].Chip == nil || c[0].Chip == nil {
		t.Fatalf("a nested box painted no inline box")
	}

	outerLeft := a[0].X - a[0].ChipLead
	outerRight := c[0].X + inlineTextWidth(c[0].webRunPos) + c[0].ChipTrail
	if got := outerRight - outerLeft; got < outerW-4 || got > outerW+4 {
		t.Fatalf("the outer box laid out %dpx wide, want %d", got, outerW)
	}
	innerLeft := b[0].X - b[0].ChipLead
	innerRight := b[0].X + inlineTextWidth(b[0].webRunPos) + b[0].ChipTrail
	if got := innerRight - innerLeft; got < innerW-4 || got > innerW+4 {
		t.Fatalf("the inner box laid out %dpx wide, want %d (it took its parent's width?)", got, innerW)
	}
	if d := abs64(int64(c[0].X - c[0].ChipLead - innerRight)); d > 3 {
		t.Fatalf("the label after the inner box started %dpx from its edge", d)
	}
	tail := headlessPlacedRuns(layout, "t4")
	if len(tail) == 0 {
		t.Fatalf("the run after the outer box was dropped")
	}
	if d := abs64(int64(tail[0].X - tail[0].SpaceBefore - outerRight)); d > 3 {
		t.Fatalf("the text after the outer box started %dpx from its declared edge", d)
	}

	raster := h.rasterize("inline-block-nested")
	blue, ok := inlineColorBox(raster, color.NRGBA{R: 0x2b, G: 0x6c, B: 0xb0, A: 255}, 8)
	if !ok {
		t.Fatalf("the outer box's background was not painted")
	}
	if blue.W < outerW-4 || blue.W > outerW+4 {
		t.Fatalf("the painted outer box is %dpx wide, want %d", blue.W, outerW)
	}
	red, ok := inlineColorBox(raster, color.NRGBA{R: 0xc5, G: 0x30, B: 0x30, A: 255}, 8)
	if !ok {
		t.Fatalf("the inner box's background was not painted")
	}
	if red.W < innerW-4 || red.W > innerW+4 {
		t.Fatalf("the painted inner box is %dpx wide, want %d", red.W, innerW)
	}
	if red.X < blue.X || red.X+red.W > blue.X+blue.W {
		t.Fatalf("the inner box (%d..%d) is not inside the outer box (%d..%d)", red.X, red.X+red.W, blue.X, blue.X+blue.W)
	}
}

// TestInlineBlockMaxWidthCapsAnAutoBox: `max-width` alone caps a box whose
// label would make it wider, and leaves a box whose label is narrower alone.
func TestInlineBlockMaxWidthCapsAnAutoBox(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		div{margin:0 0 10px 0}
		.cap{display:inline-block;max-width:50px;overflow:hidden;background:#805ad5;color:#fde68a}
		.roomy{display:inline-block;max-width:200px;background:#b7791f;color:#fde68a}
	</style>
	<div><span class="cap">unbreakablelabel</span><span>t5</span></div>
	<div><span class="roomy">hi</span><span>t6</span></div>`
	_, layout := h.load("inline-block-max-width", html)

	capW := h.cssPx(50)
	// The capped box clips its label, so the placed run is a shortened prefix of
	// the fixture's word: find it by what it is a prefix of.
	var capRun webRunPos
	found := false
	for _, row := range layout.Rows {
		for _, run := range row.Runs {
			if run.Chip != nil && run.Text != "" && strings.HasPrefix("unbreakablelabel", run.Text) {
				capRun, found = run, true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		t.Fatalf("the capped box's label was not laid out (rows=%d)", len(layout.Rows))
	}
	if got := inlineChipWidth(capRun); got < capW-4 || got > capW+4 {
		t.Fatalf("max-width:50px laid the box out %dpx wide", got)
	}
	if got := inlineTextWidth(capRun); got > capW {
		t.Fatalf("the capped label is %dpx wide in a %dpx box", got, capW)
	}
	if tail := headlessPlacedRuns(layout, "t5"); len(tail) == 0 {
		t.Fatalf("the run after the capped box was dropped")
	} else if d := abs64(int64(tail[0].X - tail[0].SpaceBefore - (capRun.X - capRun.ChipLead + capW))); d > 4 {
		t.Fatalf("the text after a 50px box started %dpx from its declared edge", d)
	}

	// The control: a max-width the label does not reach leaves it hugging.
	roomy := headlessPlacedRuns(layout, "hi")
	if len(roomy) == 0 || roomy[0].Chip == nil {
		t.Fatalf("the roomy control was not laid out as a box")
	}
	if got, hug := inlineChipWidth(roomy[0].webRunPos), inlineTextWidth(roomy[0].webRunPos); got > hug+8 {
		t.Fatalf("max-width:200px widened a %dpx label's box to %dpx", hug, got)
	}
}
