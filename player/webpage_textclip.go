package main

// webpage_textclip.go — a gradient heading's ramp across its letters.
//
// `background-clip: text` is the idiom landing pages use for a hero heading:
// a linear-gradient painted through the glyphs with the box itself left clear.
// The reader used to resolve the whole ramp to its average colour, so such a
// heading was one flat purple instead of the red-to-blue sweep a browser draws.
//
// The ramp now colours each glyph by its own place in the element's box. The
// element's style keeps the ramp (webStyle.TextClipGradient), the run carries
// it, and the run is split into colour spans once — when the row's paint runs
// are built — so the extra draw calls cost nothing on later frames and a
// stretch of one colour stays one draw call.
//
// What is swept exactly is a horizontal ramp: `to right`, `90deg`, the form
// these headings are written in. A ramp down, off the axes, round (radial) or
// conical keeps the average colour the style resolved, because one glyph is
// one solid colour and those ramps need a mask of the glyph shapes rather than
// a colour per letter. The ramp is sampled across the block's own content box,
// never across the single line, so line two of a wrapped heading continues the
// sweep and an indented or centred heading takes the part of the ramp its box
// covers, as Chrome's clipped background does.

import (
	"math"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// webTextClipMaxGlyphs bounds the glyphs one run is split into. A heading is
// far shorter; a page that sets gradient text on a whole paragraph past this
// keeps its average colour, so a frame can never cost a page's worth of draws.
const webTextClipMaxGlyphs = 512

// webTextClipSpan is one stretch of a gradient-text run drawn in one colour.
type webTextClipSpan struct {
	Text  string
	X     int32
	Color sdl.Color
}

// webTextClipPaint is a gradient-text run split by ramp colour.
type webTextClipPaint struct {
	spans []webTextClipSpan
}

// webTextClipSpans splits a gradient-text run into spans of one colour each,
// sampled at every glyph's own place across the box the ramp fills. It returns
// nil when the run keeps its single colour: no ramp, no font, or a ramp that
// does not run across the line.
func webTextClipSpans(run *webRunPos) *webTextClipPaint {
	if run == nil || run.Font == nil || run.TextClipGradient == nil || run.Text == "" {
		return nil
	}
	g := *run.TextClipGradient
	if len(g.Stops) == 0 || g.Vertical || g.Angled || g.Radial || g.Conic {
		return nil
	}
	boxW := run.TextClipW
	boxX := run.TextClipX
	if boxW <= 0 {
		// A run laid out without a box of its own sweeps across its own
		// words instead.
		boxX = run.X
		if w, _, err := webTextSize(run.Font, run.Text); err == nil {
			boxW = int32(w)
		}
	}
	if boxW <= 0 {
		return nil
	}
	// Stops written in px are resolved once, for this box, as the painter
	// resolves them for a box it fills.
	g = webGradientResolve(g, float64(boxW))
	out := &webTextClipPaint{spans: make([]webTextClipSpan, 0, 4)}
	var prefix strings.Builder
	var span strings.Builder
	var spanColor sdl.Color
	var spanX int32
	prev := int32(0)
	glyphs := 0
	flush := func() {
		if span.Len() == 0 {
			return
		}
		out.spans = append(out.spans, webTextClipSpan{Text: span.String(), X: spanX, Color: spanColor})
		span.Reset()
	}
	for _, ch := range run.Text {
		if glyphs++; glyphs > webTextClipMaxGlyphs {
			return nil
		}
		start := prev
		// The glyph's advance comes from the width of the text up to it, so
		// the spans together are exactly as wide as the run was measured.
		prefix.WriteRune(ch)
		next := prev
		if w, _, err := webTextSize(run.Font, prefix.String()); err == nil {
			next = int32(w)
		}
		mid := float64(run.X+start-boxX) + float64(next-prev)/2
		color := webGradColorIn(g, mid/float64(boxW), math.Inf(-1), math.Inf(1))
		if span.Len() > 0 && color == spanColor {
			span.WriteRune(ch)
		} else {
			flush()
			spanColor, spanX = color, start
			span.WriteRune(ch)
		}
		prev = next
	}
	flush()
	if len(out.spans) <= 1 {
		// One colour across the whole run: the plain single draw is right.
		return nil
	}
	return out
}

// drawWebPaintRunText draws one paint run's text: a gradient-text run span by
// span in its ramp colours, anything else as the one string it always was.
func drawWebPaintRunText(r *sdl.Renderer, config *Config, pr *webPaintRun, x, y int32) {
	if pr == nil {
		return
	}
	if pr.clip != nil {
		for _, span := range pr.clip.spans {
			drawTextRunCached(r, config, pr.cache, pr.run.Font, span.Text, span.Color, x+span.X, y)
		}
		return
	}
	drawTextRunCached(r, config, pr.cache, pr.run.Font, pr.run.Text, pr.run.Color, x, y)
}
