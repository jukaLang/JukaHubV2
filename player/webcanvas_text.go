package main

// webcanvas_text.go — text on <canvas>: font loading, layout and glyph outlines.
//
// Canvas text is drawn through the same vector path rasterizer as every other
// shape: sfnt (golang.org/x/image/font/sfnt) turns each glyph into outline
// segments, the segments are flattened into polygons under the context's
// current transform, and the scanline filler paints them with the fill or
// stroke paint. That gives rotated/scaled text and gradient text for free.
// Only the metrics (advances, ascent, descent) and textAlign/textBaseline are
// computed here. The bundled Inter faces are preferred; the embedded library
// serif is the always-present fallback, and bold falls back to a synthetic
// emboldened pass when no bold cut is on disk.

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	xfont "golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// webCanvasTextScratch holds per-canvas scratch state for font work.
type webCanvasTextScratch struct {
	buf sfnt.Buffer
}

var webCanvasFontCache struct {
	sync.Mutex
	loaded  bool
	regular *sfnt.Font
	bold    *sfnt.Font
	hasBold bool
}

func webCanvasParseFace(data []byte) *sfnt.Font {
	if len(data) == 0 {
		return nil
	}
	f, err := sfnt.Parse(data)
	if err != nil {
		return nil
	}
	return f
}

func webCanvasLoadFace(name string) *sfnt.Font {
	if name == "" {
		return nil
	}
	var paths []string
	if exe, err := os.Executable(); err == nil {
		paths = append(paths, filepath.Join(filepath.Dir(exe), name))
	}
	paths = append(paths, name)
	if wd, err := os.Getwd(); err == nil {
		paths = append(paths, filepath.Join(wd, name))
	}
	for _, p := range paths {
		if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
			if f := webCanvasParseFace(data); f != nil {
				return f
			}
		}
	}
	return nil
}

// webCanvasFaceInfo returns the face for text at the given weight and whether
// bold must be synthesised by a second offset pass.
func webCanvasFaceInfo(bold bool) (*sfnt.Font, bool) {
	webCanvasFontCache.Lock()
	defer webCanvasFontCache.Unlock()
	if !webCanvasFontCache.loaded {
		webCanvasFontCache.loaded = true
		webCanvasFontCache.regular = webCanvasLoadFace(homeUIFontFile)
		if webCanvasFontCache.regular == nil {
			webCanvasFontCache.regular = webCanvasParseFace(libThemeSerifTTF)
		}
		if b := webCanvasLoadFace(homeUIFontBoldFile); b != nil {
			webCanvasFontCache.bold = b
			webCanvasFontCache.hasBold = true
		}
	}
	if webCanvasFontCache.regular == nil {
		return nil, false
	}
	if bold {
		if webCanvasFontCache.hasBold && webCanvasFontCache.bold != nil {
			return webCanvasFontCache.bold, false
		}
		return webCanvasFontCache.regular, true
	}
	return webCanvasFontCache.regular, false
}

// webCanvasFontSize parses a CSS font shorthand (e.g. "bold 16px Arial") into
// its pixel size in user units and a bold flag. Unknown sizes fall back to the
// canvas default of 10px.
func webCanvasFontSize(font string) (float64, bool) {
	lower := strings.ToLower(font)
	px := 0.0
	weightBold := false
	for i := 0; i < len(lower); {
		c := lower[i]
		if (c >= '0' && c <= '9') || c == '.' {
			j := i
			for j < len(lower) && ((lower[j] >= '0' && lower[j] <= '9') || lower[j] == '.') {
				j++
			}
			num, err := strconv.ParseFloat(lower[i:j], 64)
			k := j
			for k < len(lower) && ((lower[k] >= 'a' && lower[k] <= 'z') || lower[k] == '%') {
				k++
			}
			unit := lower[j:k]
			if err == nil {
				switch unit {
				case "px":
					px = num
				case "pt":
					px = num * 96.0 / 72.0
				case "pc":
					px = num * 16.0
				case "em", "rem":
					px = num * 16.0
				case "":
					if num >= 100 && num <= 900 {
						if num >= 600 {
							weightBold = true
						}
					}
				}
				if px > 0 {
					break
				}
			}
			i = k
			continue
		}
		if strings.HasPrefix(lower[i:], "bold") {
			weightBold = true
			i += 4
			continue
		}
		i++
	}
	if px <= 0 || math.IsNaN(px) {
		px = 10
	}
	return px, weightBold
}

// ---------------------------------------------------------------- layout

type webCanvasGlyphMetrics struct {
	gid  sfnt.GlyphIndex
	kern float64
	adv  float64
}

type webCanvasTextLayout struct {
	face      *sfnt.Font
	synthetic bool
	ppem      fixed.Int26_6
	fontPx    float64
	ascent    float64
	descent   float64
	glyphs    []webCanvasGlyphMetrics
	width     float64
}

func (c *webCanvas) layoutTextInfo(text, font string) *webCanvasTextLayout {
	px, bold := webCanvasFontSize(font)
	face, synthetic := webCanvasFaceInfo(bold)
	if face == nil {
		return nil
	}
	buf := &c.text.buf
	ppem := fixed.Int26_6(math.Round(px * 64))
	lay := &webCanvasTextLayout{face: face, synthetic: synthetic, ppem: ppem, fontPx: px}
	if m, err := face.Metrics(buf, ppem, xfont.HintingNone); err == nil {
		lay.ascent = float64(m.Ascent) / 64
		lay.descent = float64(m.Descent) / 64
	}
	var prev sfnt.GlyphIndex
	havePrev := false
	for _, r := range text {
		gid, err := face.GlyphIndex(buf, r)
		if err != nil {
			gid = 0
		}
		adv, err := face.GlyphAdvance(buf, gid, ppem, xfont.HintingNone)
		if err != nil {
			adv = 0
		}
		kern := 0.0
		if havePrev {
			if kv, err := face.Kern(buf, prev, gid, ppem, xfont.HintingNone); err == nil {
				kern = float64(kv) / 64
			}
		}
		advPx := float64(adv) / 64
		lay.glyphs = append(lay.glyphs, webCanvasGlyphMetrics{gid: gid, kern: kern, adv: advPx})
		lay.width += kern + advPx
		prev = gid
		havePrev = true
	}
	return lay
}

func (c *webCanvas) measureText(font, text string) float64 {
	if text == "" {
		return 0
	}
	lay := c.layoutTextInfo(text, font)
	if lay == nil {
		return 0
	}
	return lay.width
}

// contours flattens the text into device-space polygons under transform m,
// positioned according to textAlign and textBaseline.
func (c *webCanvas) textContours(lay *webCanvasTextLayout, x, y float64, m webCanvasMat, align, baseline string) [][]webCanvasPoint {
	if lay == nil || len(lay.glyphs) == 0 {
		return nil
	}
	startX := x
	switch align {
	case "center":
		startX = x - lay.width/2
	case "right", "end":
		startX = x - lay.width
	}
	baseY := y
	switch baseline {
	case "top":
		baseY = y + lay.ascent
	case "middle":
		baseY = y + (lay.ascent-lay.descent)/2
	case "bottom", "ideographic":
		baseY = y - lay.descent
	case "hanging":
		baseY = y + lay.ascent*0.8
	}
	renderPass := func(offsetX float64) [][]webCanvasPoint {
		var polys [][]webCanvasPoint
		var cur []webCanvasPoint
		var curPt webCanvasPoint
		hasCur := false
		flush := func() {
			if len(cur) >= 2 {
				polys = append(polys, cur)
			}
			cur = nil
			hasCur = false
		}
		penX := startX + offsetX
		for _, g := range lay.glyphs {
			gx := penX + g.kern
			segs, err := lay.face.LoadGlyph(&c.text.buf, g.gid, lay.ppem, nil)
			if err == nil {
				dev := func(ax, ay fixed.Int26_6) webCanvasPoint {
					ux := gx + float64(ax)/64
					uy := baseY + float64(ay)/64
					dx, dy := m.apply(ux, uy)
					return webCanvasPoint{dx, dy}
				}
				for _, seg := range segs {
					switch seg.Op {
					case sfnt.SegmentOpMoveTo:
						flush()
						curPt = dev(seg.Args[0].X, seg.Args[0].Y)
						cur = []webCanvasPoint{curPt}
						hasCur = true
					case sfnt.SegmentOpLineTo:
						p := dev(seg.Args[0].X, seg.Args[0].Y)
						if !hasCur {
							cur = []webCanvasPoint{p}
							hasCur = true
						} else {
							cur = append(cur, p)
						}
						curPt = p
					case sfnt.SegmentOpQuadTo:
						ctrl := dev(seg.Args[0].X, seg.Args[0].Y)
						end := dev(seg.Args[1].X, seg.Args[1].Y)
						if !hasCur {
							cur = []webCanvasPoint{end}
							curPt = end
							hasCur = true
							continue
						}
						steps := webFlattenSteps(curPt, ctrl, end)
						for i := 1; i <= steps; i++ {
							t := float64(i) / float64(steps)
							u := 1 - t
							p := webCanvasPoint{
								X: u*u*curPt.X + 2*u*t*ctrl.X + t*t*end.X,
								Y: u*u*curPt.Y + 2*u*t*ctrl.Y + t*t*end.Y,
							}
							cur = append(cur, p)
						}
						curPt = end
					case sfnt.SegmentOpCubeTo:
						p1 := dev(seg.Args[0].X, seg.Args[0].Y)
						p2 := dev(seg.Args[1].X, seg.Args[1].Y)
						end := dev(seg.Args[2].X, seg.Args[2].Y)
						if !hasCur {
							cur = []webCanvasPoint{end}
							curPt = end
							hasCur = true
							continue
						}
						steps := webFlattenSteps(curPt, p1, p2, end)
						for i := 1; i <= steps; i++ {
							t := float64(i) / float64(steps)
							u := 1 - t
							p := webCanvasPoint{
								X: u*u*u*curPt.X + 3*u*u*t*p1.X + 3*u*t*t*p2.X + t*t*t*end.X,
								Y: u*u*u*curPt.Y + 3*u*u*t*p1.Y + 3*u*t*t*p2.Y + t*t*t*end.Y,
							}
							cur = append(cur, p)
						}
						curPt = end
					}
				}
			}
			flush()
			penX += g.kern + g.adv
		}
		flush()
		return polys
	}
	polys := renderPass(0)
	if lay.synthetic {
		// No bold cut on disk: a second pass shifted by a fraction of the em
		// thickens the glyphs the way a browser synthesises bold.
		polys = append(polys, renderPass(lay.fontPx*0.045)...)
	}
	return polys
}

// strokeFromGlyphContours converts filled glyph contours into outline
// subpaths for strokeText.
func webStrokeGlyphContours(polys [][]webCanvasPoint, halfW float64, capStyle, joinStyle string, miterLimit float64) [][]webCanvasPoint {
	subs := make([]webCanvasSubpath, 0, len(polys))
	for _, p := range polys {
		if len(p) >= 2 {
			subs = append(subs, webCanvasSubpath{pts: p, closed: true})
		}
	}
	return webStrokeSubpaths(subs, halfW, capStyle, joinStyle, miterLimit)
}
