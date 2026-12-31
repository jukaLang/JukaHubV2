package main

import (
	"image"
	"math"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// headlessInkMean is the mean colour of the ink in r: the pixels that are not
// the page's paper. Antialiased glyph edges blend toward the paper, so every
// non-paper pixel counts and the mean lands on the glyphs' own colour.
func headlessInkMean(img *image.NRGBA, r sdl.Rect) (mr, mg, mb float64, n int) {
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			c := headlessPixelAt(img, x, y)
			if c.R > 235 && c.G > 235 && c.B > 235 {
				continue
			}
			mr += float64(c.R)
			mg += float64(c.G)
			mb += float64(c.B)
			n++
		}
	}
	if n > 0 {
		mr /= float64(n)
		mg /= float64(n)
		mb /= float64(n)
	}
	return mr, mg, mb, n
}

// headlessFindRun returns the first run whose text holds want, with its row.
func headlessFindRun(layout *webLayout, want string) (webRunPos, webRow, bool) {
	for _, row := range layout.Rows {
		for _, run := range row.Runs {
			if strings.Contains(run.Text, want) {
				return run, row, true
			}
		}
	}
	return webRunPos{}, webRow{}, false
}

// headlessInkBand samples the ink of a run over the given share of its own
// text, which is the box a `width: fit-content` heading fills.
func headlessInkBand(t *testing.T, img *image.NRGBA, run webRunPos, row webRow, from, to float64) (float64, float64, float64, int) {
	t.Helper()
	if run.Font == nil {
		t.Fatalf("run %q has no font", run.Text)
	}
	w, _, err := run.Font.SizeUTF8(run.Text)
	if err != nil || w <= 0 {
		t.Fatalf("measure run %q: %v (%d px)", run.Text, err, w)
	}
	r := sdl.Rect{
		X: 7 + run.X + int32(float64(w)*from),
		Y: row.Y,
		W: max(1, int32(float64(w)*(to-from))),
		H: max(1, int32(run.Font.Height())),
	}
	return headlessInkMean(img, r)
}

// TestBrowserHeadlessGradientTextSweepsAcrossItsGlyphs proves that a
// `background-clip: text` heading paints its ramp across the letters, as a
// browser does, instead of one flat average colour for the whole heading.
// The paper is white, so the left of a red-to-blue ramp reads red (R above
// G) and its right reads blue (B above R); one average purple would read the
// same colour at both ends.
func TestBrowserHeadlessGradientTextSweepsAcrossItsGlyphs(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:30px;font-weight:bold;line-height:1.2}
		.ramp{width:fit-content;background-image:linear-gradient(90deg,#ff0000,#0000ff);
			-webkit-background-clip:text;background-clip:text;color:transparent}
	</style>
	<div class="ramp">GRADIENT</div>`
	_, layout := h.load("text-clip-ramp", html)
	img := h.rasterize("text-clip-ramp")

	run, row, ok := headlessFindRun(layout, "GRADIENT")
	if !ok {
		t.Fatalf("the heading did not lay out: %v", headlessRunTexts(layout))
	}
	if !run.TextClip || run.TextClipGradient == nil {
		t.Fatalf("the run did not keep its clip ramp: clip=%v ramp=%v", run.TextClip, run.TextClipGradient)
	}
	leftR, leftG, _, leftN := headlessInkBand(t, img, run, row, 0.0, 0.3)
	rightR, _, rightB, rightN := headlessInkBand(t, img, run, row, 0.7, 1.0)
	if leftN < 20 || rightN < 20 {
		t.Fatalf("too little ink to judge the ramp: left=%d right=%d pixels", leftN, rightN)
	}
	if leftR-leftG < 60 {
		t.Fatalf("the ramp's left end is not red: mean %.0f,%.0f (want R well above G)", leftR, leftG)
	}
	if rightB-rightR < 60 {
		t.Fatalf("the ramp's right end is not blue: mean %.0f,%.0f (want B well above R)", rightB, rightR)
	}
}

// TestBrowserHeadlessGradientTextRunsDownKeepsItsColour pins the documented
// limit: a ramp that runs down the page, not across the words, keeps the
// average colour, because a glyph is one solid colour. Both ends must read
// the same, so a wrong axis map (sampling a vertical ramp across the line)
// fails here.
func TestBrowserHeadlessGradientTextRunsDownKeepsItsColour(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:30px;font-weight:bold;line-height:1.2}
		.ramp{width:fit-content;background-image:linear-gradient(to bottom,#ff0000,#0000ff);
			-webkit-background-clip:text;background-clip:text;color:transparent}
	</style>
	<div class="ramp">GRADIENT</div>`
	_, layout := h.load("text-clip-down", html)
	img := h.rasterize("text-clip-down")

	run, row, ok := headlessFindRun(layout, "GRADIENT")
	if !ok {
		t.Fatalf("the heading did not lay out: %v", headlessRunTexts(layout))
	}
	leftR, leftG, leftB, leftN := headlessInkBand(t, img, run, row, 0.0, 0.3)
	rightR, rightG, rightB, rightN := headlessInkBand(t, img, run, row, 0.7, 1.0)
	if leftN < 20 || rightN < 20 {
		t.Fatalf("too little ink to judge the colour: left=%d right=%d pixels", leftN, rightN)
	}
	if math.Abs(leftR-rightR) > 24 || math.Abs(leftG-rightG) > 24 || math.Abs(leftB-rightB) > 24 {
		t.Fatalf("a vertical ramp changed colour across the line: left %.0f,%.0f,%.0f right %.0f,%.0f,%.0f",
			leftR, leftG, leftB, rightR, rightG, rightB)
	}
}
