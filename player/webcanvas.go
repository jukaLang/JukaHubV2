package main

// webcanvas.go — the software rasterizer behind <canvas> 2D drawing.
//
// The browser's scripting pass (webdom_runtime.go, prelude webdom/72_canvas.js)
// exposes HTMLCanvasElement.getContext('2d') through a small set of natives.
// Every drawing call lands here: a canvas is an in-memory RGBA bitmap (1 unit =
// 1 bitmap pixel, exactly like the attribute-sized backing store of a desktop
// browser), sized by width/height attributes and clamped to a memory budget.
// Shapes are flattened into device-space polygons under the current transform,
// filled with a scanline rasterizer (analytic x coverage, 4 vertical subsamples)
// and composited source-over into the bitmap; clipping is a per-pixel coverage
// mask intersected at each clip() call and restored on save()/restore().
//
// When the DOM pass serializes the page, the canvas bitmap is encoded as a PNG
// data URI on a data-jh-canvas attribute (webdom/35_serialize.js). The reader's
// parser then turns that <canvas> into an ordinary image block (webpage.go
// addCanvasBlock), so CSS sizing, object-fit, border-radius, opacity, stacking
// and the page's image pipeline all apply to it unchanged. A canvas no script
// touches never gets that attribute and stays the placeholder box it always
// was.

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"sort"
	"strings"
)

const (
	// webCanvasMaxDim and webCanvasMaxPixels bound one canvas bitmap: the
	// reader targets handhelds, and a 6000x4000 backing store is 96 MB.
	webCanvasMaxDim    = 2048
	webCanvasMaxPixels = 1500000
	// webCanvasMaxCount bounds canvases per script pass.
	webCanvasMaxCount = 48
)

// webCanvasMat is a 2D affine transform [a b c d e f]: x' = a*x + c*y + e,
// y' = b*x + d*y + f. Same layout as the JS state's transform array.
type webCanvasMat [6]float64

func webCanvasIdentity() webCanvasMat { return webCanvasMat{1, 0, 0, 1, 0, 0} }

func (m webCanvasMat) apply(x, y float64) (float64, float64) {
	return m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5]
}

func (m webCanvasMat) det() float64 { return m[0]*m[3] - m[1]*m[2] }

func (m webCanvasMat) inv() (webCanvasMat, bool) {
	d := m.det()
	if math.Abs(d) < 1e-12 {
		return webCanvasIdentity(), false
	}
	return webCanvasMat{
		m[3] / d, -m[1] / d, -m[2] / d, m[0] / d,
		(m[2]*m[5] - m[3]*m[4]) / d,
		(m[1]*m[4] - m[0]*m[5]) / d,
	}, true
}

// webCanvasPoint is one flattened path vertex in device pixels.
type webCanvasPoint struct {
	X, Y float64
}

// webCanvasSubpath is one contour of the current path. Points are already in
// device space: Canvas2D transforms path coordinates by the CTM in effect when
// they are added, not when the path is filled or stroked.
type webCanvasSubpath struct {
	pts    []webCanvasPoint
	closed bool
}

// webCanvas is one canvas's backing store plus its path, clip masks and
// reusable scratch buffers. Only the script pass goroutine touches it.
type webCanvas struct {
	w, h      int
	pix       *image.RGBA
	clip      []uint8   // nil = unclipped; else w*h coverage 0..255
	clipStack [][]uint8 // saved clip masks for save()/restore()
	path      []webCanvasSubpath
	cov       []float32 // w*h coverage scratch

	edgeScratch   []webCanvasEdge
	activeScratch []webCanvasEdge
	crossScratch  []webCanvasCrossing

	text webCanvasTextScratch
}

func newWebCanvas(w, h int) *webCanvas {
	w, h = webCanvasClampSize(w, h)
	return &webCanvas{w: w, h: h, pix: image.NewRGBA(image.Rect(0, 0, w, h))}
}

// webCanvasClampSize turns a requested canvas size into a bitmap size that
// fits the budget. Invalid or zero-by-negatives sizes become 1 pixel, missing
// defaults are applied by the caller (JS passes the attribute defaults).
func webCanvasClampSize(w, h int) (int, int) {
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 1
	}
	if w > webCanvasMaxDim {
		w = webCanvasMaxDim
	}
	if h > webCanvasMaxDim {
		h = webCanvasMaxDim
	}
	if int64(w)*int64(h) > webCanvasMaxPixels {
		f := math.Sqrt(float64(webCanvasMaxPixels) / (float64(w) * float64(h)))
		w = int(math.Max(1, math.Floor(float64(w)*f)))
		h = int(math.Max(1, math.Floor(float64(h)*f)))
	}
	return w, h
}

func (c *webCanvas) resetSize(w, h int) {
	w, h = webCanvasClampSize(w, h)
	c.w, c.h = w, h
	c.pix = image.NewRGBA(image.Rect(0, 0, w, h))
	c.clip = nil
	c.clipStack = nil
	c.path = nil
	c.cov = nil
}

func (c *webCanvas) pngDataURI() string {
	if c == nil || c.pix == nil {
		return ""
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, c.pix); err != nil {
		return ""
	}
	if buf.Len() > webMaxImageBytes {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// ---------------------------------------------------------------- paint

// webCanvasPaint is a resolved fill/stroke paint: either one straight RGBA
// colour or a gradient.
type webCanvasPaint struct {
	r, g, b, a float64
	grad       *webCanvasGradient
}

type webCanvasGradient struct {
	linear bool
	x0, y0 float64
	r0     float64
	x1, y1 float64
	r1     float64
	stops  []webCanvasGradStop
}

type webCanvasGradStop struct {
	off        float64
	r, g, b, a float64
}

// webCanvasColor parses one CSS colour string into straight 0..1 RGBA.
func webCanvasColor(s string) (float64, float64, float64, float64) {
	v := strings.ToLower(strings.TrimSpace(s))
	if v == "" {
		return 0, 0, 0, 1
	}
	if c, ok := webCSSColor(v, 0); ok {
		cl := func(x float64) float64 {
			if math.IsNaN(x) || x < 0 {
				return 0
			}
			if x > 1 {
				return 1
			}
			return x
		}
		return cl(c.r), cl(c.g), cl(c.b), cl(c.a)
	}
	return 0, 0, 0, 1
}

// (eval paints one device pixel at device coordinates dx, dy: it maps the
// pixel center back into user space for gradients, which are defined there.)
func (p *webCanvasPaint) solid() bool { return p == nil || p.grad == nil }

func (p *webCanvasPaint) eval(dx, dy float64, inv webCanvasMat, hasInv bool) (r, g, b, a float64) {
	if p == nil {
		return 0, 0, 0, 1
	}
	if p.grad == nil {
		return p.r, p.g, p.b, p.a
	}
	if !hasInv {
		return 0, 0, 0, 0
	}
	ux := inv[0]*dx + inv[2]*dy + inv[4]
	uy := inv[1]*dx + inv[3]*dy + inv[5]
	return p.grad.eval(ux, uy)
}

func (g *webCanvasGradient) eval(x, y float64) (r, gch, b, a float64) {
	if len(g.stops) == 0 {
		return 0, 0, 0, 0
	}
	var t float64
	if g.linear {
		dx := g.x1 - g.x0
		dy := g.y1 - g.y0
		l2 := dx*dx + dy*dy
		if l2 <= 1e-12 {
			return 0, 0, 0, 0
		}
		t = ((x-g.x0)*dx + (y-g.y0)*dy) / l2
	} else {
		// Radial gradient: map the point onto the offset circles. The common
		// concentric glow (same centre) reduces to distance over radius.
		if g.x0 == g.x1 && g.y0 == g.y1 {
			dist := math.Hypot(x-g.x0, y-g.y0)
			dr := g.r1 - g.r0
			if math.Abs(dr) < 1e-9 {
				if dist <= g.r0 {
					t = 0
				} else {
					return 0, 0, 0, 0
				}
			} else {
				t = (dist - g.r0) / dr
			}
		} else {
			dx, dy := g.x1-g.x0, g.y1-g.y0
			dr := g.r1 - g.r0
			px, py := x-g.x0, y-g.y0
			A := dx*dx + dy*dy - dr*dr
			B := -2 * (px*dx + py*dy + g.r0*dr)
			C := px*px + py*py - g.r0*g.r0
			var roots []float64
			if math.Abs(A) < 1e-12 {
				if math.Abs(B) < 1e-12 {
					return 0, 0, 0, 0
				}
				roots = append(roots, -C/B)
			} else {
				D := B*B - 4*A*C
				if D < 0 {
					return 0, 0, 0, 0
				}
				sq := math.Sqrt(D)
				roots = append(roots, (-B+sq)/(2*A), (-B-sq)/(2*A))
			}
			best := math.Inf(1)
			found := false
			for _, cand := range roots {
				if g.r0+cand*dr >= 0 && cand < best {
					best = cand
					found = true
				}
			}
			if !found {
				return 0, 0, 0, 0
			}
			t = best
		}
	}
	if t <= 0 {
		s := g.stops[0]
		return s.r, s.g, s.b, s.a
	}
	if t >= 1 {
		s := g.stops[len(g.stops)-1]
		return s.r, s.g, s.b, s.a
	}
	// Find the two neighbouring stops.
	i := 0
	for i < len(g.stops)-2 && g.stops[i+1].off < t {
		i++
	}
	s0 := g.stops[i]
	s1 := g.stops[i+1]
	span := s1.off - s0.off
	u := 0.0
	if span > 1e-9 {
		u = (t - s0.off) / span
	}
	// Interpolate in premultiplied sRGB, as canvas gradients are defined.
	a = s0.a + (s1.a-s0.a)*u
	pr := s0.r*s0.a + (s1.r*s1.a-s0.r*s0.a)*u
	pg := s0.g*s0.a + (s1.g*s1.a-s0.g*s0.a)*u
	pb := s0.b*s0.a + (s1.b*s1.a-s0.b*s0.a)*u
	if a > 1e-9 {
		return pr / a, pg / a, pb / a, a
	}
	return 0, 0, 0, 0
}

// ---------------------------------------------------------------- compositing

// composite blends a straight RGBA source colour over pixel (x, y) with
// coverage (0..1) and the context's globalAlpha, honouring the clip mask.
func (c *webCanvas) composite(x, y int, r, g, b, a, alpha float64) {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	if a <= 0 || alpha <= 0 {
		return
	}
	cov := alpha
	if c.clip != nil {
		cov *= float64(c.clip[y*c.w+x]) / 255
		if cov <= 0 {
			return
		}
	}
	sa := a * cov
	if sa > 1 {
		sa = 1
	}
	clamp01 := func(v float64) float64 {
		if math.IsNaN(v) || v < 0 {
			return 0
		}
		if v > 1 {
			return 1
		}
		return v
	}
	sr := clamp01(r) * sa
	sg := clamp01(g) * sa
	sb := clamp01(b) * sa
	off := y*c.pix.Stride + x*4
	inv := 1 - sa
	blend := func(dst uint8, src float64) uint8 {
		v := src + (float64(dst)/255)*inv
		if v < 0 {
			v = 0
		} else if v > 1 {
			v = 1
		}
		return uint8(math.Round(v * 255))
	}
	c.pix.Pix[off] = blend(c.pix.Pix[off], sr)
	c.pix.Pix[off+1] = blend(c.pix.Pix[off+1], sg)
	c.pix.Pix[off+2] = blend(c.pix.Pix[off+2], sb)
	c.pix.Pix[off+3] = blend(c.pix.Pix[off+3], sa)
}

// clearWithPolys is destination-out over the polygons (clearRect and
// destination-out style erasing), honouring the clip mask.
func (c *webCanvas) clearWithPolys(polys [][]webCanvasPoint) {
	minRow, maxRow := c.rasterize(polys, false)
	if minRow > maxRow {
		return
	}
	for py := minRow; py <= maxRow; py++ {
		for px := 0; px < c.w; px++ {
			cv := float64(c.cov[py*c.w+px])
			if cv <= 0 {
				continue
			}
			if cv > 1 {
				cv = 1
			}
			if c.clip != nil {
				cv *= float64(c.clip[py*c.w+px]) / 255
			}
			keep := 1 - cv
			if keep < 0 {
				keep = 0
			}
			off := py*c.pix.Stride + px*4
			for k := 0; k < 4; k++ {
				c.pix.Pix[off+k] = uint8(math.Round(float64(c.pix.Pix[off+k]) * keep))
			}
		}
	}
	c.clearCov(minRow, maxRow)
}

// fillWithPaint rasterizes the polygons and composites the paint through them.
func (c *webCanvas) fillWithPaint(polys [][]webCanvasPoint, evenOdd bool, alpha float64, paint *webCanvasPaint, m webCanvasMat) {
	if len(polys) == 0 || alpha <= 0 {
		return
	}
	if paint == nil {
		return
	}
	minRow, maxRow := c.rasterize(polys, evenOdd)
	if minRow > maxRow {
		return
	}
	solid := paint.grad == nil
	var inv webCanvasMat
	hasInv := false
	if !solid {
		inv, hasInv = m.inv()
		if !hasInv {
			c.clearCov(minRow, maxRow)
			return
		}
	}
	for py := minRow; py <= maxRow; py++ {
		row := py * c.w
		for px := 0; px < c.w; px++ {
			cv := float64(c.cov[row+px])
			if cv <= 0 {
				continue
			}
			if cv > 1 {
				cv = 1
			}
			var r, g, b, a float64
			if solid {
				r, g, b, a = paint.r, paint.g, paint.b, paint.a
			} else {
				r, g, b, a = paint.eval(float64(px)+0.5, float64(py)+0.5, inv, hasInv)
			}
			if a <= 0 {
				continue
			}
			c.composite(px, py, r, g, b, a, cv*alpha)
		}
	}
	c.clearCov(minRow, maxRow)
}

// clipWithPolys intersects the clip mask with the filled region of the path.
func (c *webCanvas) clipWithPolys(polys [][]webCanvasPoint, evenOdd bool) {
	mask := make([]uint8, c.w*c.h)
	minRow, maxRow := c.rasterize(polys, evenOdd)
	if minRow <= maxRow {
		for py := minRow; py <= maxRow; py++ {
			row := py * c.w
			for px := 0; px < c.w; px++ {
				cv := c.cov[row+px]
				if cv <= 0 {
					continue
				}
				if cv > 1 {
					cv = 1
				}
				mask[row+px] = uint8(math.Round(float64(cv) * 255))
			}
		}
		c.clearCov(minRow, maxRow)
	}
	if c.clip == nil {
		c.clip = mask
		return
	}
	for i := range c.clip {
		if mask[i] == 255 {
			continue
		}
		c.clip[i] = uint8(uint32(c.clip[i]) * uint32(mask[i]) / 255)
	}
}

// ---------------------------------------------------------------- rasterizer

type webCanvasEdge struct {
	x0, y0, x1, y1 float64
	dir            int
}

type webCanvasCrossing struct {
	x   float64
	dir int
}

func (c *webCanvas) clearCov(minRow, maxRow int) {
	if c.cov == nil || minRow > maxRow {
		return
	}
	if minRow < 0 {
		minRow = 0
	}
	if maxRow >= c.h {
		maxRow = c.h - 1
	}
	for i := minRow * c.w; i < (maxRow+1)*c.w && i < len(c.cov); i++ {
		c.cov[i] = 0
	}
}

// rasterize flattens the polygons' edges into c.cov (rows minRow..maxRow hold
// coverage 0..1). The caller must call clearCov(minRow, maxRow) when done. A
// return of (1, 0) means nothing was covered and cov was not touched.
func (c *webCanvas) rasterize(polys [][]webCanvasPoint, evenOdd bool) (int, int) {
	if c.cov == nil {
		c.cov = make([]float32, c.w*c.h)
	}
	if len(polys) == 0 || c.w <= 0 || c.h <= 0 {
		return 1, 0
	}
	edges := c.edgeScratch[:0]
	minY, maxY := math.Inf(1), math.Inf(-1)
	for _, poly := range polys {
		n := len(poly)
		if n < 3 {
			continue
		}
		for i := 0; i < n; i++ {
			a := poly[i]
			b := poly[(i+1)%n]
			if a.Y == b.Y {
				continue
			}
			var e webCanvasEdge
			if a.Y < b.Y {
				e = webCanvasEdge{a.X, a.Y, b.X, b.Y, 1}
			} else {
				e = webCanvasEdge{b.X, b.Y, a.X, a.Y, -1}
			}
			if e.y1 <= 0 || e.y0 >= float64(c.h) {
				continue
			}
			if e.y0 < minY {
				minY = e.y0
			}
			if e.y1 > maxY {
				maxY = e.y1
			}
			edges = append(edges, e)
		}
	}
	c.edgeScratch = edges
	if len(edges) == 0 {
		return 1, 0
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].y0 < edges[j].y0 })

	startRow := int(math.Floor(minY))
	if startRow < 0 {
		startRow = 0
	}
	endRow := int(math.Ceil(maxY)) - 1
	if endRow >= c.h {
		endRow = c.h - 1
	}
	if startRow > endRow {
		return 1, 0
	}
	active := c.activeScratch[:0]
	crossings := c.crossScratch[:0]
	ei := 0
	minTouched, maxTouched := c.h, -1
	for py := startRow; py <= endRow; py++ {
		for sub := 0; sub < 4; sub++ {
			y := float64(py) + (float64(sub)+0.5)/4
			for ei < len(edges) && edges[ei].y0 <= y {
				active = append(active, edges[ei])
				ei++
			}
			w := 0
			for i := 0; i < len(active); i++ {
				if active[i].y1 > y {
					active[w] = active[i]
					w++
				}
			}
			active = active[:w]
			if len(active) == 0 {
				continue
			}
			crossings = crossings[:0]
			for i := range active {
				e := &active[i]
				t := (y - e.y0) / (e.y1 - e.y0)
				x := e.x0 + t*(e.x1-e.x0)
				crossings = append(crossings, webCanvasCrossing{x, e.dir})
			}
			if len(crossings) == 0 {
				continue
			}
			sort.Slice(crossings, func(i, j int) bool { return crossings[i].x < crossings[j].x })
			winding := 0
			inSpan := false
			startX := 0.0
			for _, cr := range crossings {
				prev := winding
				winding += cr.dir
				var was, now bool
				if evenOdd {
					was = prev%2 != 0
					now = winding%2 != 0
				} else {
					was = prev != 0
					now = winding != 0
				}
				if !was && now {
					inSpan = true
					startX = cr.x
				} else if was && !now && inSpan {
					inSpan = false
					x0 := startX
					x1 := cr.x
					if x0 < 0 {
						x0 = 0
					}
					if x1 > float64(c.w) {
						x1 = float64(c.w)
					}
					if x1 <= x0 {
						continue
					}
					p0 := int(math.Floor(x0))
					if p0 < 0 {
						p0 = 0
					}
					p1 := int(math.Floor(x1 - 1e-9))
					if p1 >= c.w {
						p1 = c.w - 1
					}
					row := py * c.w
					for px := p0; px <= p1; px++ {
						l := x0
						if float64(px) > l {
							l = float64(px)
						}
						rr := x1
						if float64(px+1) < rr {
							rr = float64(px + 1)
						}
						if rr > l {
							c.cov[row+px] += float32((rr - l) * 0.25)
						}
					}
					if py < minTouched {
						minTouched = py
					}
					if py > maxTouched {
						maxTouched = py
					}
				}
			}
		}
	}
	c.activeScratch = active
	c.crossScratch = crossings
	if maxTouched < minTouched {
		return 1, 0
	}
	return minTouched, maxTouched
}

// ---------------------------------------------------------------- path building

func (c *webCanvas) appendPoint(p webCanvasPoint) {
	n := len(c.path)
	if n == 0 {
		c.path = append(c.path, webCanvasSubpath{})
		n = 1
	}
	c.path[n-1].pts = append(c.path[n-1].pts, p)
}

func (c *webCanvas) startSubpath(p webCanvasPoint) {
	c.path = append(c.path, webCanvasSubpath{pts: []webCanvasPoint{p}})
}

func (c *webCanvas) lastPoint() (webCanvasPoint, bool) {
	if n := len(c.path); n > 0 {
		if pts := c.path[n-1].pts; len(pts) > 0 {
			return pts[len(pts)-1], true
		}
	}
	return webCanvasPoint{}, false
}

func (c *webCanvas) moveTo(m webCanvasMat, x, y float64) {
	dx, dy := m.apply(x, y)
	c.startSubpath(webCanvasPoint{dx, dy})
}

func (c *webCanvas) lineTo(m webCanvasMat, x, y float64) {
	dx, dy := m.apply(x, y)
	p := webCanvasPoint{dx, dy}
	if n := len(c.path); n > 0 && !c.path[n-1].closed {
		c.appendPoint(p)
		return
	}
	c.startSubpath(p)
}

func (c *webCanvas) closePath() {
	if n := len(c.path); n > 0 {
		c.path[n-1].closed = true
	}
}

func webFlattenSteps(pts ...webCanvasPoint) int {
	l := 0.0
	for i := 1; i < len(pts); i++ {
		l += math.Hypot(pts[i].X-pts[i-1].X, pts[i].Y-pts[i-1].Y)
	}
	n := int(math.Ceil(l / 2))
	if n < 4 {
		n = 4
	}
	if n > 48 {
		n = 48
	}
	return n
}

func (c *webCanvas) quadTo(m webCanvasMat, cpx, cpy, x, y float64) {
	dxc, dyc := m.apply(cpx, cpy)
	dxe, dye := m.apply(x, y)
	ctrl := webCanvasPoint{dxc, dyc}
	end := webCanvasPoint{dxe, dye}
	cur, ok := c.lastPoint()
	if !ok || c.path[len(c.path)-1].closed {
		// No current point: start from the control point.
		c.startSubpath(ctrl)
		c.appendPoint(end)
		return
	}
	steps := webFlattenSteps(cur, ctrl, end)
	for i := 1; i <= steps; i++ {
		t := float64(i) / float64(steps)
		u := 1 - t
		c.appendPoint(webCanvasPoint{
			X: u*u*cur.X + 2*u*t*ctrl.X + t*t*end.X,
			Y: u*u*cur.Y + 2*u*t*ctrl.Y + t*t*end.Y,
		})
	}
}

func (c *webCanvas) cubeTo(m webCanvasMat, c1x, c1y, c2x, c2y, x, y float64) {
	x1, y1 := m.apply(c1x, c1y)
	x2, y2 := m.apply(c2x, c2y)
	xe, ye := m.apply(x, y)
	p1 := webCanvasPoint{x1, y1}
	p2 := webCanvasPoint{x2, y2}
	end := webCanvasPoint{xe, ye}
	cur, ok := c.lastPoint()
	if !ok || c.path[len(c.path)-1].closed {
		c.startSubpath(p1)
		c.appendPoint(p2)
		c.appendPoint(end)
		return
	}
	steps := webFlattenSteps(cur, p1, p2, end)
	for i := 1; i <= steps; i++ {
		t := float64(i) / float64(steps)
		u := 1 - t
		c.appendPoint(webCanvasPoint{
			X: u*u*u*cur.X + 3*u*u*t*p1.X + 3*u*t*t*p2.X + t*t*t*end.X,
			Y: u*u*u*cur.Y + 3*u*u*t*p1.Y + 3*u*t*t*p2.Y + t*t*t*end.Y,
		})
	}
}

func (c *webCanvas) rect(m webCanvasMat, x, y, w, h float64) {
	p0x, p0y := m.apply(x, y)
	p1x, p1y := m.apply(x+w, y)
	p2x, p2y := m.apply(x+w, y+h)
	p3x, p3y := m.apply(x, y+h)
	c.path = append(c.path, webCanvasSubpath{
		pts:    []webCanvasPoint{{p0x, p0y}, {p1x, p1y}, {p2x, p2y}, {p3x, p3y}},
		closed: true,
	})
}

// arcSweep turns a start/end angle pair and direction into a positive sweep
// magnitude in [0, 2π].
func webArcSweep(a0, a1 float64, ccw bool) float64 {
	raw := math.Abs(a1 - a0)
	if raw >= 2*math.Pi {
		return 2 * math.Pi
	}
	var sw float64
	if ccw {
		sw = math.Mod(a0-a1, 2*math.Pi)
	} else {
		sw = math.Mod(a1-a0, 2*math.Pi)
	}
	if sw < 0 {
		sw += 2 * math.Pi
	}
	return sw
}

// appendArcPoint appends one angle of an ellipse arc, transformed by m.
func (c *webCanvas) appendArcPoint(m webCanvasMat, cx, cy, rx, ry, rot, a float64) {
	cosA, sinA := math.Cos(a), math.Sin(a)
	lx, ly := rx*cosA, ry*sinA
	cosR, sinR := math.Cos(rot), math.Sin(rot)
	ux := cx + lx*cosR - ly*sinR
	uy := cy + lx*sinR + ly*cosR
	dx, dy := m.apply(ux, uy)
	c.appendPoint(webCanvasPoint{dx, dy})
}

func webArcSteps(m webCanvasMat, rx, ry, sweep float64) int {
	scale := math.Sqrt(math.Abs(m.det()))
	if math.IsNaN(scale) || scale <= 0 {
		scale = 1
	}
	r := math.Max(math.Abs(rx), math.Abs(ry)) * scale
	steps := int(math.Ceil(math.Abs(sweep) * math.Max(r, 1) / 3))
	if steps < 6 {
		steps = 6
	}
	if steps > 160 {
		steps = 160
	}
	return steps
}

func (c *webCanvas) arc(m webCanvasMat, cx, cy, rx, ry, rot, a0, a1 float64, ccw bool) {
	if rx < 0 || ry < 0 {
		return
	}
	sweep := webArcSweep(a0, a1, ccw)
	dir := 1.0
	if ccw {
		dir = -1
	}
	startX := cx + rx*math.Cos(a0)*math.Cos(rot) - ry*math.Sin(a0)*math.Sin(rot)
	startY := cy + rx*math.Cos(a0)*math.Sin(rot) + ry*math.Sin(a0)*math.Cos(rot)
	sx, sy := m.apply(startX, startY)
	if n := len(c.path); n > 0 && !c.path[n-1].closed {
		c.appendPoint(webCanvasPoint{sx, sy})
	} else {
		c.startSubpath(webCanvasPoint{sx, sy})
	}
	steps := webArcSteps(m, rx, ry, sweep)
	for i := 1; i <= steps; i++ {
		a := a0 + dir*sweep*float64(i)/float64(steps)
		c.appendArcPoint(m, cx, cy, rx, ry, rot, a)
	}
}

func (c *webCanvas) arcTo(m webCanvasMat, x1, y1, x2, y2, r float64) {
	if r < 0 {
		return
	}
	cur, ok := c.lastPoint()
	if !ok {
		c.moveTo(m, x1, y1)
		return
	}
	inv, hasInv := m.inv()
	if !hasInv {
		return
	}
	p0x := inv[0]*cur.X + inv[2]*cur.Y + inv[4]
	p0y := inv[1]*cur.X + inv[3]*cur.Y + inv[5]
	if r == 0 || (p0x == x1 && p0y == y1) || (x1 == x2 && y1 == y2) {
		c.lineTo(m, x1, y1)
		return
	}
	v1x, v1y := p0x-x1, p0y-y1
	v2x, v2y := x2-x1, y2-y1
	l1 := math.Hypot(v1x, v1y)
	l2 := math.Hypot(v2x, v2y)
	if l1 < 1e-9 || l2 < 1e-9 {
		c.lineTo(m, x1, y1)
		return
	}
	n1x, n1y := v1x/l1, v1y/l1
	n2x, n2y := v2x/l2, v2y/l2
	dot := n1x*n2x + n1y*n2y
	if dot > 1 {
		dot = 1
	} else if dot < -1 {
		dot = -1
	}
	theta := math.Acos(dot)
	if theta < 1e-6 || math.Abs(theta-math.Pi) < 1e-6 {
		c.lineTo(m, x1, y1)
		return
	}
	half := theta / 2
	td := r / math.Tan(half)
	t1x, t1y := x1+n1x*td, y1+n1y*td
	t2x, t2y := x1+n2x*td, y1+n2y*td
	// Centre lies along the angle bisector at r/sin(half).
	bx, by := n1x+n2x, n1y+n2y
	bl := math.Hypot(bx, by)
	if bl < 1e-9 {
		c.lineTo(m, x1, y1)
		return
	}
	bx /= bl
	by /= bl
	cx, cy := x1+bx*(r/math.Sin(half)), y1+by*(r/math.Sin(half))
	c.lineTo(m, t1x, t1y)
	a0 := math.Atan2(t1y-cy, t1x-cx)
	a1 := math.Atan2(t2y-cy, t2x-cx)
	// Arc the short way from t1 to t2.
	delta := a1 - a0
	for delta > math.Pi {
		delta -= 2 * math.Pi
	}
	for delta < -math.Pi {
		delta += 2 * math.Pi
	}
	steps := webArcSteps(m, r, r, delta)
	for i := 1; i <= steps; i++ {
		a := a0 + delta*float64(i)/float64(steps)
		c.appendArcPoint(m, cx, cy, r, r, 0, a)
	}
}

func (c *webCanvas) roundRect(m webCanvasMat, x, y, w, h, r float64) {
	if w < 0 {
		x += w
		w = -w
	}
	if h < 0 {
		y += h
		h = -h
	}
	if w <= 0 || h <= 0 {
		return
	}
	if r < 0 {
		r = 0
	}
	if r > w/2 {
		r = w / 2
	}
	if r > h/2 {
		r = h / 2
	}
	c.moveTo(m, x+r, y)
	c.lineTo(m, x+w-r, y)
	steps := 6
	for i := 1; i <= steps; i++ {
		a := -math.Pi/2 + (math.Pi/2)*float64(i)/float64(steps)
		ux := x + w - r + r*math.Cos(a)
		uy := y + r + r*math.Sin(a)
		dx, dy := m.apply(ux, uy)
		c.appendPoint(webCanvasPoint{dx, dy})
	}
	c.lineTo(m, x+w, y+h-r)
	for i := 1; i <= steps; i++ {
		a := (math.Pi / 2) * float64(i) / float64(steps)
		ux := x + w - r + r*math.Cos(a)
		uy := y + h - r + r*math.Sin(a)
		dx, dy := m.apply(ux, uy)
		c.appendPoint(webCanvasPoint{dx, dy})
	}
	c.lineTo(m, x+r, y+h)
	for i := 1; i <= steps; i++ {
		a := math.Pi/2 + (math.Pi/2)*float64(i)/float64(steps)
		ux := x + r + r*math.Cos(a)
		uy := y + h - r + r*math.Sin(a)
		dx, dy := m.apply(ux, uy)
		c.appendPoint(webCanvasPoint{dx, dy})
	}
	c.lineTo(m, x, y+r)
	for i := 1; i <= steps; i++ {
		a := math.Pi + (math.Pi/2)*float64(i)/float64(steps)
		ux := x + r + r*math.Cos(a)
		uy := y + r + r*math.Sin(a)
		dx, dy := m.apply(ux, uy)
		c.appendPoint(webCanvasPoint{dx, dy})
	}
	if n := len(c.path); n > 0 {
		c.path[n-1].closed = true
	}
}

// currentPolys returns the path as polygons in device space (each subpath
// closed implicitly, as fill() does).
func (c *webCanvas) currentPolys() [][]webCanvasPoint {
	out := make([][]webCanvasPoint, 0, len(c.path))
	for i := range c.path {
		if len(c.path[i].pts) >= 2 {
			out = append(out, c.path[i].pts)
		}
	}
	return out
}

// strokeSubpaths builds the outline polygons of a set of subpaths: one quad
// per segment plus caps and joins, all oriented consistently so a nonzero fill
// takes their union.
func webStrokeSubpaths(subs []webCanvasSubpath, halfW float64, capStyle, joinStyle string, miterLimit float64) [][]webCanvasPoint {
	if halfW < 0.35 {
		halfW = 0.35
	}
	if miterLimit < 1 {
		miterLimit = 1
	}
	var out [][]webCanvasPoint
	for _, sp := range subs {
		pts := make([]webCanvasPoint, 0, len(sp.pts))
		for _, p := range sp.pts {
			if n := len(pts); n > 0 && math.Abs(pts[n-1].X-p.X) < 1e-9 && math.Abs(pts[n-1].Y-p.Y) < 1e-9 {
				continue
			}
			pts = append(pts, p)
		}
		n := len(pts)
		if n == 0 {
			continue
		}
		closed := sp.closed
		if closed && n > 1 && math.Abs(pts[0].X-pts[n-1].X) < 1e-9 && math.Abs(pts[0].Y-pts[n-1].Y) < 1e-9 {
			pts = pts[:n-1]
			n--
		}
		if n == 1 {
			if capStyle == "round" {
				out = append(out, webOrientPoly(webCirclePoly(pts[0], halfW)))
			} else if capStyle == "square" {
				q := halfW
				out = append(out, webOrientPoly([]webCanvasPoint{
					{pts[0].X - q, pts[0].Y - q}, {pts[0].X + q, pts[0].Y - q},
					{pts[0].X + q, pts[0].Y + q}, {pts[0].X - q, pts[0].Y + q},
				}))
			}
			continue
		}
		segCount := n - 1
		if closed {
			segCount = n
		}
		for i := 0; i < segCount; i++ {
			a := pts[i]
			b := pts[(i+1)%n]
			dx, dy := b.X-a.X, b.Y-a.Y
			l := math.Hypot(dx, dy)
			if l < 1e-9 {
				continue
			}
			ux, uy := dx/l, dy/l
			nx, ny := -uy*halfW, ux*halfW
			ax, ay, bx, by := a.X, a.Y, b.X, b.Y
			if !closed && capStyle == "square" {
				if i == 0 {
					ax -= ux * halfW
					ay -= uy * halfW
				}
				if i == segCount-1 {
					bx += ux * halfW
					by += uy * halfW
				}
			}
			out = append(out, webOrientPoly([]webCanvasPoint{
				{ax + nx, ay + ny}, {bx + nx, by + ny},
				{bx - nx, by - ny}, {ax - nx, ay - ny},
			}))
		}
		joinCount := n - 2
		if closed {
			joinCount = n
		}
		for j := 0; j < joinCount; j++ {
			var v, prev, next webCanvasPoint
			if closed {
				v = pts[j%n]
				prev = pts[(j+n-1)%n]
				next = pts[(j+1)%n]
			} else {
				idx := j + 1
				v, prev, next = pts[idx], pts[idx-1], pts[idx+1]
			}
			d1x, d1y := v.X-prev.X, v.Y-prev.Y
			d2x, d2y := next.X-v.X, next.Y-v.Y
			l1, l2 := math.Hypot(d1x, d1y), math.Hypot(d2x, d2y)
			if l1 < 1e-9 || l2 < 1e-9 {
				continue
			}
			d1x, d1y = d1x/l1, d1y/l1
			d2x, d2y = d2x/l2, d2y/l2
			cross := d1x*d2y - d1y*d2x
			if math.Abs(cross) < 1e-6 {
				continue
			}
			n1x, n1y := -d1y*halfW, d1x*halfW
			n2x, n2y := -d2y*halfW, d2x*halfW
			bevel := func() {
				out = append(out, webOrientPoly([]webCanvasPoint{
					v, {v.X + n1x, v.Y + n1y}, {v.X + n2x, v.Y + n2y},
				}))
				out = append(out, webOrientPoly([]webCanvasPoint{
					v, {v.X - n1x, v.Y - n1y}, {v.X - n2x, v.Y - n2y},
				}))
			}
			switch joinStyle {
			case "round":
				out = append(out, webOrientPoly(webCirclePoly(v, halfW)))
			case "bevel":
				bevel()
			default:
				bx, by := n1x+n2x, n1y+n2y
				bl := math.Hypot(bx, by)
				if bl < 1e-9 {
					bevel()
					continue
				}
				bx /= bl
				by /= bl
				cosHalf := bx*n1x + by*n1y
				if cosHalf < 1e-6 || 1/cosHalf > miterLimit {
					bevel()
					continue
				}
				ext := halfW / cosHalf
				for _, s := range []float64{1, -1} {
					m := webCanvasPoint{X: v.X + s*bx*ext, Y: v.Y + s*by*ext}
					out = append(out, webOrientPoly([]webCanvasPoint{
						v, {v.X + s*n1x, v.Y + s*n1y}, m, {v.X + s*n2x, v.Y + s*n2y},
					}))
				}
			}
		}
		if !closed && capStyle == "round" {
			out = append(out, webOrientPoly(webCirclePoly(pts[0], halfW)))
			out = append(out, webOrientPoly(webCirclePoly(pts[n-1], halfW)))
		}
	}
	return out
}

// webDashPattern normalizes a canvas line dash list into device units: an odd
// list repeats to make pairs, non-finite and negative entries become zero, and
// a list with no length at all is no dash (the line is solid).
func webDashPattern(dash []float64, scale float64) []float64 {
	if len(dash) == 0 {
		return nil
	}
	if len(dash) > 64 {
		dash = dash[:64]
	}
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		scale = 1
	}
	out := make([]float64, 0, len(dash)+1)
	total := 0.0
	for _, v := range dash {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			v = 0
		}
		v *= scale
		out = append(out, v)
		total += v
	}
	if total <= 1e-9 {
		return nil
	}
	if len(out)%2 == 1 {
		out = append(out, out...)
	}
	return out
}

// webDashSubpaths cuts subpaths into the on-dash pieces of a dash pattern, as
// canvas stroke() does: the pattern walks along the path from its start, the
// offset picks the place in the pattern to start, and a closed subpath keeps
// the pattern running round its loop.
func webDashSubpaths(subs []webCanvasSubpath, dash []float64, offset float64) []webCanvasSubpath {
	total := 0.0
	for _, v := range dash {
		total += v
	}
	if len(dash) < 2 || total <= 1e-9 {
		return subs
	}
	phase := math.Mod(offset, total)
	if phase < 0 {
		phase += total
	}
	var out []webCanvasSubpath
	for _, sp := range subs {
		pts := sp.pts
		if len(pts) < 2 {
			continue
		}
		if sp.closed {
			loop := make([]webCanvasPoint, len(pts)+1)
			copy(loop, pts)
			loop[len(pts)] = pts[0]
			pts = loop
		}
		idx, remain := 0, dash[0]
		for remain <= 1e-9 {
			idx = (idx + 1) % len(dash)
			remain = dash[idx]
		}
		for phase > 1e-9 {
			if phase < remain {
				remain -= phase
				break
			}
			phase -= remain
			idx = (idx + 1) % len(dash)
			remain = dash[idx]
			for remain <= 1e-9 {
				idx = (idx + 1) % len(dash)
				remain = dash[idx]
			}
		}
		on := idx%2 == 0
		var piece []webCanvasPoint
		if on {
			piece = []webCanvasPoint{pts[0]}
		}
		pieces := 0
		for i := 1; i < len(pts) && pieces < 4096; i++ {
			a, b := pts[i-1], pts[i]
			dx, dy := b.X-a.X, b.Y-a.Y
			seg := math.Hypot(dx, dy)
			if seg <= 1e-9 {
				continue
			}
			ux, uy := dx/seg, dy/seg
			for pos := 0.0; pos < seg-1e-9 && pieces < 4096; {
				step := math.Min(remain, seg-pos)
				if on {
					piece = append(piece, webCanvasPoint{a.X + ux*(pos+step), a.Y + uy*(pos+step)})
				}
				pos += step
				remain -= step
				if remain > 1e-9 {
					continue
				}
				if on {
					if len(piece) >= 2 {
						out = append(out, webCanvasSubpath{pts: piece})
						pieces++
					}
					piece = nil
				} else {
					piece = []webCanvasPoint{{a.X + ux*pos, a.Y + uy*pos}}
				}
				idx = (idx + 1) % len(dash)
				remain = dash[idx]
				for remain <= 1e-9 {
					idx = (idx + 1) % len(dash)
					remain = dash[idx]
				}
				on = idx%2 == 0
			}
		}
		if on && len(piece) >= 2 {
			out = append(out, webCanvasSubpath{pts: piece})
		}
	}
	return out
}

func webCirclePoly(center webCanvasPoint, r float64) []webCanvasPoint {
	steps := int(math.Ceil(2 * math.Pi * r / 2))
	if steps < 8 {
		steps = 8
	}
	if steps > 48 {
		steps = 48
	}
	pts := make([]webCanvasPoint, 0, steps)
	for i := 0; i < steps; i++ {
		a := 2 * math.Pi * float64(i) / float64(steps)
		pts = append(pts, webCanvasPoint{center.X + r*math.Cos(a), center.Y + r*math.Sin(a)})
	}
	return pts
}

// webOrientPoly makes the polygon's signed area positive so overlapping
// polygons of one stroke union under the nonzero winding rule.
func webOrientPoly(pts []webCanvasPoint) []webCanvasPoint {
	area := 0.0
	n := len(pts)
	for i := 0; i < n; i++ {
		a := pts[i]
		b := pts[(i+1)%n]
		area += a.X*b.Y - b.X*a.Y
	}
	if area >= 0 {
		return pts
	}
	rev := make([]webCanvasPoint, n)
	for i := 0; i < n; i++ {
		rev[i] = pts[n-1-i]
	}
	return rev
}

func webStrokeHalfWidth(lineWidth float64, m webCanvasMat) float64 {
	scale := math.Sqrt(math.Abs(m.det()))
	if math.IsNaN(scale) || scale <= 0 {
		scale = 1
	}
	hw := lineWidth * scale / 2
	if hw < 0.35 {
		hw = 0.35
	}
	return hw
}

// ---------------------------------------------------------------- image drawing

// webCanvasImage is a decoded source image cached per script session for
// drawImage(image, ...).
type webCanvasImage struct {
	pix      *image.RGBA
	w, h     int
	straight []uint8 // unused placeholder to keep struct simple
}

func webImageToRGBA(src image.Image) *webCanvasImage {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return &webCanvasImage{pix: dst, w: w, h: h}
}

func (c *webCanvas) drawImage(src *webCanvasImage, region int, a []float64, alpha float64, m webCanvasMat) {
	if src == nil || src.pix == nil || src.w <= 0 || src.h <= 0 {
		return
	}
	var sx, sy, sw, sh, dx, dy, dw, dh float64
	switch region {
	case 2:
		if len(a) < 2 {
			return
		}
		sx, sy, sw, sh = 0, 0, float64(src.w), float64(src.h)
		dx, dy, dw, dh = a[0], a[1], float64(src.w), float64(src.h)
	case 4:
		if len(a) < 4 {
			return
		}
		sx, sy, sw, sh = 0, 0, float64(src.w), float64(src.h)
		dx, dy, dw, dh = a[0], a[1], a[2], a[3]
	case 8:
		if len(a) < 8 {
			return
		}
		sx, sy, sw, sh = a[0], a[1], a[2], a[3]
		dx, dy, dw, dh = a[4], a[5], a[6], a[7]
	default:
		return
	}
	if sw <= 0 || sh <= 0 || dw == 0 || dh == 0 {
		return
	}
	inv, ok := m.inv()
	if !ok {
		return
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, corner := range [4][2]float64{{dx, dy}, {dx + dw, dy}, {dx + dw, dy + dh}, {dx, dy + dh}} {
		ux, uy := m.apply(corner[0], corner[1])
		if ux < minX {
			minX = ux
		}
		if ux > maxX {
			maxX = ux
		}
		if uy < minY {
			minY = uy
		}
		if uy > maxY {
			maxY = uy
		}
	}
	x0 := int(math.Floor(minX)) - 1
	x1 := int(math.Ceil(maxX)) + 1
	y0 := int(math.Floor(minY)) - 1
	y1 := int(math.Ceil(maxY)) + 1
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 >= c.w {
		x1 = c.w - 1
	}
	if y1 >= c.h {
		y1 = c.h - 1
	}
	if x0 > x1 || y0 > y1 {
		return
	}
	for py := y0; py <= y1; py++ {
		for px := x0; px <= x1; px++ {
			dxp := float64(px) + 0.5
			dyp := float64(py) + 0.5
			ux := inv[0]*dxp + inv[2]*dyp + inv[4]
			uy := inv[1]*dxp + inv[3]*dyp + inv[5]
			u := (ux - dx) / dw
			v := (uy - dy) / dh
			if u < 0 || u >= 1 || v < 0 || v >= 1 {
				continue
			}
			sxF := sx + u*sw
			syF := sy + v*sh
			if sxF < 0 || syF < 0 || sxF >= float64(src.w) || syF >= float64(src.h) {
				continue
			}
			sxi := int(sxF)
			syi := int(syF)
			off := syi*src.pix.Stride + sxi*4
			sa := float64(src.pix.Pix[off+3]) / 255
			if sa <= 0 {
				continue
			}
			sr := math.Min(1, float64(src.pix.Pix[off])/255/sa)
			sg := math.Min(1, float64(src.pix.Pix[off+1])/255/sa)
			sb := math.Min(1, float64(src.pix.Pix[off+2])/255/sa)
			c.composite(px, py, sr, sg, sb, sa, alpha)
		}
	}
}
