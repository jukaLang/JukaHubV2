
package main

// webcanvas_native.go — the Go natives and session registry behind the DOM
// pass's canvas 2D API (webdom/72_canvas.js) and the drawImage image loader.

import (
	"bytes"
	"encoding/json"
	"image"
	"math"
	"strings"

	"github.com/dop251/goja"
)

// webCanvasOpIn is one drawing call from the prelude. Only the fields an op
// uses are set; the rest stay zero.
type webCanvasOpIn struct {
	T      []float64         `json:"t"` // current transform [a b c d e f]
	A      []float64         `json:"a"` // op arguments (coords, rect, arc angles…)
	Text   string            `json:"text"`
	Font   string            `json:"font"`
	Align  string            `json:"align"`
	Base   string            `json:"baseline"`
	Paint  *webCanvasPaintIn `json:"paint"`
	LW     float64           `json:"lw"`
	Cap    string            `json:"cap"`
	Join   string            `json:"join"`
	ML     float64           `json:"ml"`
	Alpha  float64           `json:"alpha"`
	Rule   string            `json:"rule"`
	Dash   []float64         `json:"dash"` // setLineDash segments, in user units
	DashAt float64           `json:"do"`   // lineDashOffset
	Region int               `json:"region"`
	URL    string            `json:"url"`
	Src    int               `json:"src"`
}

type webCanvasPaintIn struct {
	Color string           `json:"color"`
	Grad  *webCanvasGradIn `json:"grad"`
}

type webCanvasGradIn struct {
	Kind  string            `json:"kind"`
	X0    float64           `json:"x0"`
	Y0    float64           `json:"y0"`
	X1    float64           `json:"x1"`
	Y1    float64           `json:"y1"`
	R0    float64           `json:"r0"`
	R1    float64           `json:"r1"`
	Stops []webCanvasStopIn `json:"stops"`
}

type webCanvasStopIn struct {
	O float64 `json:"o"`
	C string  `json:"c"`
}

func webCanvasClamp01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func webCanvasResolvePaint(in *webCanvasPaintIn) *webCanvasPaint {
	if in == nil {
		return &webCanvasPaint{a: 1}
	}
	if in.Grad != nil {
		g := &webCanvasGradient{
			x0: in.Grad.X0, y0: in.Grad.Y0,
			r0: in.Grad.R0,
			x1: in.Grad.X1, y1: in.Grad.Y1,
			r1: in.Grad.R1,
		}
		switch in.Grad.Kind {
		case "linear":
			g.linear = true
			g.r0, g.r1 = 0, 0
		case "radial":
		default:
			// Unknown gradient kind (e.g. conic): paint nothing.
			return &webCanvasPaint{grad: g}
		}
		for _, st := range in.Grad.Stops {
			r, gg, b, a := webCanvasColor(st.C)
			g.stops = append(g.stops, webCanvasGradStop{off: webCanvasClamp01(st.O), r: r, g: gg, b: b, a: a})
		}
		sortSliceStops(g.stops)
		return &webCanvasPaint{grad: g}
	}
	r, g, b, a := webCanvasColor(in.Color)
	return &webCanvasPaint{r: r, g: g, b: b, a: a}
}

func sortSliceStops(stops []webCanvasGradStop) {
	// Insertion sort: gradients have a handful of stops and the canvas
	// session is single-goroutine; this keeps webcanvas.go free of extra
	// sort helpers.
	for i := 1; i < len(stops); i++ {
		for j := i; j > 0 && stops[j].off < stops[j-1].off; j-- {
			stops[j], stops[j-1] = stops[j-1], stops[j]
		}
	}
}

func webCanvasRectPoly(m webCanvasMat, x, y, w, h float64) []webCanvasPoint {
	if w < 0 {
		x += w
		w = -w
	}
	if h < 0 {
		y += h
		h = -h
	}
	p0x, p0y := m.apply(x, y)
	p1x, p1y := m.apply(x+w, y)
	p2x, p2y := m.apply(x+w, y+h)
	p3x, p3y := m.apply(x, y+h)
	return []webCanvasPoint{{p0x, p0y}, {p1x, p1y}, {p2x, p2y}, {p3x, p3y}}
}

// applyOp performs one canvas operation from the prelude.
func (c *webCanvas) applyOp(s *webJSSession, op string, in *webCanvasOpIn) {
	if c == nil {
		return
	}
	m := webCanvasIdentity()
	if len(in.T) == 6 {
		copy(m[:], in.T)
	}
	switch op {
	case "save":
		c.clipStack = append(c.clipStack, c.clip)
	case "restore":
		if n := len(c.clipStack); n > 0 {
			c.clip = c.clipStack[n-1]
			c.clipStack = c.clipStack[:n-1]
		}
	case "beginPath":
		c.path = c.path[:0]
	case "moveTo":
		if len(in.A) >= 2 {
			c.moveTo(m, in.A[0], in.A[1])
		}
	case "lineTo":
		if len(in.A) >= 2 {
			c.lineTo(m, in.A[0], in.A[1])
		}
	case "closePath":
		c.closePath()
	case "quadraticCurveTo":
		if len(in.A) >= 4 {
			c.quadTo(m, in.A[0], in.A[1], in.A[2], in.A[3])
		}
	case "bezierCurveTo":
		if len(in.A) >= 6 {
			c.cubeTo(m, in.A[0], in.A[1], in.A[2], in.A[3], in.A[4], in.A[5])
		}
	case "rect":
		if len(in.A) >= 4 {
			c.rect(m, in.A[0], in.A[1], in.A[2], in.A[3])
		}
	case "roundRect":
		if len(in.A) >= 5 {
			c.roundRect(m, in.A[0], in.A[1], in.A[2], in.A[3], in.A[4])
		}
	case "arc":
		if len(in.A) >= 5 {
			ccw := len(in.A) >= 6 && in.A[5] != 0
			c.arc(m, in.A[0], in.A[1], in.A[2], in.A[2], 0, in.A[3], in.A[4], ccw)
		}
	case "ellipse":
		if len(in.A) >= 8 {
			// ellipse(x, y, rx, ry, rotation, start, end, ccw)
			c.arc(m, in.A[0], in.A[1], in.A[2], in.A[3], in.A[4], in.A[5], in.A[6], in.A[7] != 0)
		}
	case "arcTo":
		if len(in.A) >= 5 {
			c.arcTo(m, in.A[0], in.A[1], in.A[2], in.A[3], in.A[4])
		}
	case "fill":
		evenOdd := in.Rule == "evenodd"
		paint := webCanvasResolvePaint(in.Paint)
		c.fillWithPaint(c.currentPolys(), evenOdd, in.Alpha, paint, m)
	case "stroke":
		h := webStrokeHalfWidth(in.LW, m)
		subs := c.path
		if dash := webDashPattern(in.Dash, math.Sqrt(math.Abs(m.det()))); dash != nil {
			subs = webDashSubpaths(subs, dash, in.DashAt*math.Sqrt(math.Abs(m.det())))
		}
		polys := webStrokeSubpaths(subs, h, webCanvasCapName(in.Cap), webCanvasJoinName(in.Join), in.ML)
		paint := webCanvasResolvePaint(in.Paint)
		c.fillWithPaint(polys, false, in.Alpha, paint, m)
	case "clip":
		evenOdd := in.Rule == "evenodd"
		c.clipWithPolys(c.currentPolys(), evenOdd)
	case "fillRect":
		if len(in.A) >= 4 {
			poly := webCanvasRectPoly(m, in.A[0], in.A[1], in.A[2], in.A[3])
			paint := webCanvasResolvePaint(in.Paint)
			c.fillWithPaint([][]webCanvasPoint{poly}, false, in.Alpha, paint, m)
		}
	case "clearRect":
		if len(in.A) >= 4 {
			poly := webCanvasRectPoly(m, in.A[0], in.A[1], in.A[2], in.A[3])
			c.clearWithPolys([][]webCanvasPoint{poly})
		}
	case "strokeRect":
		if len(in.A) >= 4 {
			poly := webCanvasRectPoly(m, in.A[0], in.A[1], in.A[2], in.A[3])
			h := webStrokeHalfWidth(in.LW, m)
			subs := []webCanvasSubpath{{pts: poly, closed: true}}
			if dash := webDashPattern(in.Dash, math.Sqrt(math.Abs(m.det()))); dash != nil {
				subs = webDashSubpaths(subs, dash, in.DashAt*math.Sqrt(math.Abs(m.det())))
			}
			polys := webStrokeSubpaths(subs, h, webCanvasCapName(in.Cap), webCanvasJoinName(in.Join), in.ML)
			paint := webCanvasResolvePaint(in.Paint)
			c.fillWithPaint(polys, false, in.Alpha, paint, m)
		}
	case "fillText", "strokeText":
		if in.Text == "" || len(in.A) < 2 {
			return
		}
		lay := c.layoutTextInfo(in.Text, in.Font)
		contours := c.textContours(lay, in.A[0], in.A[1], m, in.Align, in.Base)
		if len(contours) == 0 {
			return
		}
		paint := webCanvasResolvePaint(in.Paint)
		if op == "fillText" {
			c.fillWithPaint(contours, false, in.Alpha, paint, m)
			return
		}
		h := webStrokeHalfWidth(in.LW, m)
		polys := webStrokeGlyphContours(contours, h, webCanvasCapName(in.Cap), webCanvasJoinName(in.Join), in.ML)
		c.fillWithPaint(polys, false, in.Alpha, paint, m)
	case "drawImage":
		var src *webCanvasImage
		if in.Src > 0 {
			if sc := s.canvasByID(in.Src); sc != nil && sc.pix != nil {
				cp := image.NewRGBA(image.Rect(0, 0, sc.w, sc.h))
				copy(cp.Pix, sc.pix.Pix)
				src = &webCanvasImage{pix: cp, w: sc.w, h: sc.h}
			}
		} else if in.URL != "" && s != nil {
			src = s.canvasImage(in.URL)
		}
		c.drawImage(src, in.Region, in.A, in.Alpha, m)
	}
}

func webCanvasCapName(cap string) string {
	switch cap {
	case "round":
		return "round"
	case "square":
		return "square"
	default:
		return "butt"
	}
}

func webCanvasJoinName(join string) string {
	switch join {
	case "round":
		return "round"
	case "bevel":
		return "bevel"
	default:
		return "miter"
	}
}

// ---------------------------------------------------------------- session natives

func (s *webJSSession) canvasByID(id int) *webCanvas {
	if s == nil || s.canvases == nil || id <= 0 {
		return nil
	}
	return s.canvases[id]
}

func (s *webJSSession) nCanvasCreate(call goja.FunctionCall) goja.Value {
	w := int(call.Argument(0).ToInteger())
	h := int(call.Argument(1).ToInteger())
	if len(s.canvases) >= webCanvasMaxCount {
		return s.rt.ToValue(0)
	}
	if s.canvases == nil {
		s.canvases = make(map[int]*webCanvas)
	}
	if s.canvasNext <= 0 {
		s.canvasNext = 1
	}
	c := newWebCanvas(w, h)
	id := s.canvasNext
	s.canvasNext++
	s.canvases[id] = c
	return s.rt.ToValue(id)
}

func (s *webJSSession) nCanvasResize(call goja.FunctionCall) goja.Value {
	id := int(call.Argument(0).ToInteger())
	c := s.canvasByID(id)
	if c == nil {
		return s.rt.ToValue(false)
	}
	w := int(call.Argument(1).ToInteger())
	h := int(call.Argument(2).ToInteger())
	c.resetSize(w, h)
	return s.rt.ToValue(true)
}

func (s *webJSSession) nCanvasExport(call goja.FunctionCall) goja.Value {
	id := int(call.Argument(0).ToInteger())
	c := s.canvasByID(id)
	if c == nil {
		return s.rt.ToValue("")
	}
	return s.rt.ToValue(c.pngDataURI())
}

func (s *webJSSession) nCanvasSize(call goja.FunctionCall) goja.Value {
	id := int(call.Argument(0).ToInteger())
	c := s.canvasByID(id)
	if c == nil {
		return s.rt.ToValue([]interface{}{0, 0})
	}
	return s.rt.ToValue([]interface{}{c.w, c.h})
}

func (s *webJSSession) nCanvasMeasure(call goja.FunctionCall) goja.Value {
	id := int(call.Argument(0).ToInteger())
	c := s.canvasByID(id)
	if c == nil {
		return s.rt.ToValue(0.0)
	}
	font := call.Argument(1).String()
	text := call.Argument(2).String()
	return s.rt.ToValue(c.measureText(font, text))
}

// nCanvasOp runs one drawing call. It never throws into page script: bad
// payloads are ignored, so an unsupported call cannot break the page.
func (s *webJSSession) nCanvasOp(call goja.FunctionCall) (ok goja.Value) {
	ok = s.rt.ToValue(false)
	defer func() {
		if r := recover(); r != nil {
			ok = s.rt.ToValue(false)
		}
	}()
	id := int(call.Argument(0).ToInteger())
	op := call.Argument(1).String()
	payload := call.Argument(2).String()
	c := s.canvasByID(id)
	if c == nil {
		return ok
	}
	in := &webCanvasOpIn{}
	if payload != "" {
		if err := json.Unmarshal([]byte(payload), in); err != nil {
			return ok
		}
	}
	c.applyOp(s, op, in)
	return s.rt.ToValue(true)
}

// canvasImage returns the decoded pixels for drawImage(image, ...) from a data
// URI or an http(s) URL. Results (including failures) are cached for the pass.
func (s *webJSSession) canvasImage(rawURL string) *webCanvasImage {
	if s == nil {
		return nil
	}
	url := strings.TrimSpace(rawURL)
	if url == "" {
		return nil
	}
	if s.canvasImgs != nil {
		if img, hit := s.canvasImgs[url]; hit {
			return img
		}
		if s.canvasImgMiss != nil && s.canvasImgMiss[url] {
			return nil
		}
	}
	markMiss := func() *webCanvasImage {
		if s.canvasImgMiss == nil {
			s.canvasImgMiss = make(map[string]bool)
		}
		s.canvasImgMiss[url] = true
		return nil
	}
	var raw []byte
	lower := strings.ToLower(url)
	if strings.HasPrefix(lower, "data:") {
		data, _, ok := decodeWebImageDataURI(url)
		if !ok || len(data) == 0 {
			return markMiss()
		}
		raw = data
	} else if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if s.net == nil {
			return markMiss()
		}
		unblock := s.block()
		resp := s.netDo(webJSRequest{Method: "GET", URL: url})
		unblock()
		if resp.Err != "" || resp.Status < 200 || resp.Status > 299 || len(resp.Body) == 0 {
			return markMiss()
		}
		raw = resp.Body
	} else {
		return markMiss()
	}
	dec, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return markMiss()
	}
	img := webImageToRGBA(dec)
	if img == nil {
		return markMiss()
	}
	if s.canvasImgs == nil {
		s.canvasImgs = make(map[string]*webCanvasImage)
	}
	s.canvasImgs[url] = img
	return img
}
