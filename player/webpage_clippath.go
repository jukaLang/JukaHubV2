package main

import (
	"math"
	"strconv"
	"strings"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

var cssClipPathFuncRe = lazyRegexp(`([a-zA-Z-]+)\s*\((.*)\)`)

// webClipPathBBoxPrefix marks a resolved inline SVG clipPath whose path data
// is in the element box's 0..1 units (clipPathUnits="objectBoundingBox").
const webClipPathBBoxPrefix = "jhbbox:"

// webClipPathKind is the parsed shape of a CSS clip-path value.
type webClipPathKind uint8

const (
	webClipPathNone webClipPathKind = iota
	webClipPathInsetShape
	webClipPathCircleShape
	webClipPathEllipseShape
	webClipPathPolygonShape
	webClipPathPathShape
)

type webClipPathPoint struct{ x, y float64 }

// webClipPathShape holds a clip-path value parsed for one surface size, so the
// per-pixel mask loop does no string work. Parsing the CSS string inside the
// pixel loop (a regexp match and a field split for every pixel) was 81% of the
// paint time on CNN's rounded image frames.
type webClipPathShape struct {
	kind                     webClipPathKind
	left, right, top, bottom float64 // inset bounds
	rx, ry                   float64 // corner radii, or circle/ellipse radii
	cx, cy                   float64 // circle/ellipse centre
	rounded                  bool
	points                   []webClipPathPoint
	// contours and evenOdd hold a path() clip: one or more flattened
	// subpaths in surface pixels and the fill rule its winding test uses.
	contours [][]webClipPathPoint
	evenOdd  bool
}

func (s *webClipPathShape) contains(px, py float64) bool {
	switch s.kind {
	case webClipPathInsetShape:
		if px < s.left || px > s.right || py < s.top || py > s.bottom {
			return false
		}
		if !s.rounded {
			return true
		}
		cx := math.Max(s.left+s.rx, math.Min(s.right-s.rx, px))
		cy := math.Max(s.top+s.ry, math.Min(s.bottom-s.ry, py))
		dx := px - cx
		dy := py - cy
		return (dx*dx)/(s.rx*s.rx)+(dy*dy)/(s.ry*s.ry) <= 1
	case webClipPathCircleShape:
		dx := px - s.cx
		dy := py - s.cy
		return dx*dx+dy*dy <= s.rx*s.rx
	case webClipPathEllipseShape:
		dx := px - s.cx
		dy := py - s.cy
		return (dx*dx)/(s.rx*s.rx)+(dy*dy)/(s.ry*s.ry) <= 1
	case webClipPathPolygonShape:
		inside := false
		j := len(s.points) - 1
		for i := 0; i < len(s.points); i++ {
			xi, yi := s.points[i].x, s.points[i].y
			xj, yj := s.points[j].x, s.points[j].y
			if ((yi > py) != (yj > py)) && (px < (xj-xi)*(py-yi)/(yj-yi)+xi) {
				inside = !inside
			}
			j = i
		}
		return inside
	case webClipPathPathShape:
		if len(s.contours) == 0 {
			return true
		}
		winding := 0
		for _, poly := range s.contours {
			n := len(poly)
			if n < 3 {
				continue
			}
			j := n - 1
			for i := 0; i < n; i++ {
				xi, yi := poly[i].x, poly[i].y
				xj, yj := poly[j].x, poly[j].y
				// isLeft of the directed edge (j -> i) as seen from (px, py)
				side := (xi-xj)*(py-yj) - (px-xj)*(yi-yj)
				if yj <= py {
					if yi > py && side > 0 {
						winding++
					}
				} else if yi <= py && side < 0 {
					winding--
				}
				j = i
			}
		}
		if s.evenOdd {
			return winding%2 != 0
		}
		return winding != 0
	default:
		return true
	}
}

// webApplyClipPathToTexture clips an already-painted render target to a CSS
// `clip-path` value by clearing the alpha of pixels outside the shape.
func webApplyClipPathToTexture(r *sdl.Renderer, tex *sdl.Texture, w, h int32, clipPath string) {
	if w <= 0 || h <= 0 {
		return
	}
	shape := webParseClipPath(clipPath, float64(w), float64(h))
	if shape.kind == webClipPathNone {
		return
	}
	buf := make([]byte, int(w)*int(h)*4)
	if err := r.ReadPixels(&sdl.Rect{X: 0, Y: 0, W: w, H: h}, sdl.PIXELFORMAT_ARGB8888, unsafe.Pointer(&buf[0]), int(w*4)); err != nil {
		return
	}
	if shape.kind == webClipPathInsetShape && !shape.rounded &&
		!math.IsNaN(shape.left) && !math.IsNaN(shape.right) && !math.IsNaN(shape.top) && !math.IsNaN(shape.bottom) {
		// A plain inset is a rectangle: clear whole rows outside it and the
		// side strips inside it, so no shape test runs per pixel.
		startX := int32(0)
		if v := math.Ceil(shape.left - 0.5); v > 0 {
			if v >= float64(w) {
				startX = w
			} else {
				startX = int32(v)
			}
		}
		endX := int32(-1)
		if v := math.Floor(shape.right - 0.5); v >= 0 {
			if v >= float64(w) {
				endX = w - 1
			} else {
				endX = int32(v)
			}
		}
		startY := int32(0)
		if v := math.Ceil(shape.top - 0.5); v > 0 {
			if v >= float64(h) {
				startY = h
			} else {
				startY = int32(v)
			}
		}
		endY := int32(-1)
		if v := math.Floor(shape.bottom - 0.5); v >= 0 {
			if v >= float64(h) {
				endY = h - 1
			} else {
				endY = int32(v)
			}
		}
		row := int(w) * 4
		if startX > endX || startY > endY {
			for y := int32(0); y < h; y++ {
				base := int(y) * row
				for x := 0; x < row; x += 4 {
					buf[base+x+3] = 0
				}
			}
		} else {
			for y := int32(0); y < h; y++ {
				base := int(y) * row
				if y < startY || y > endY {
					for x := 0; x < row; x += 4 {
						buf[base+x+3] = 0
					}
					continue
				}
				for x := int32(0); x < startX; x++ {
					buf[base+int(x)*4+3] = 0
				}
				for x := endX + 1; x < w; x++ {
					buf[base+int(x)*4+3] = 0
				}
			}
		}
		_ = tex.Update(nil, unsafe.Pointer(&buf[0]), int(w*4))
		return
	}
	for y := int32(0); y < h; y++ {
		py := float64(y) + 0.5
		base := int(y) * int(w) * 4
		for x := int32(0); x < w; x++ {
			if !shape.contains(float64(x)+0.5, py) {
				buf[base+int(x)*4+3] = 0
			}
		}
	}
	_ = tex.Update(nil, unsafe.Pointer(&buf[0]), int(w*4))
}

// webClipPathUnescape turns the backslash escapes of a CSS quoted string into
// the characters they stand for, so path("M0 0 L10 10") and an escaped quote in
// path data both reach the SVG path parser as plain text.
func webClipPathUnescape(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			b.WriteByte(s[i])
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func webParseClipPath(value string, w, h float64) webClipPathShape {
	var shape webClipPathShape
	value = strings.TrimSpace(value)
	lower := strings.ToLower(value)
	if lower == "none" || lower == "" {
		return shape
	}
	// Geometry-box keywords alone mean "no clipping shape".
	switch lower {
	case "border-box", "padding-box", "content-box", "margin-box", "fill-box", "stroke-box", "view-box":
		return shape
	}
	if strings.HasPrefix(lower, webClipPathBBoxPrefix) {
		data := strings.TrimSpace(value[len(webClipPathBBoxPrefix):])
		return webClipPathFromPathData(data, w, h, false, webSVGMatrix{a: w, d: h})
	}
	m := cssClipPathFuncRe.FindStringSubmatch(value)
	if len(m) < 3 {
		return shape
	}
	name := strings.ToLower(strings.TrimSpace(m[1]))
	args := strings.TrimSpace(m[2])
	switch name {
	case "inset":
		// Split off an optional "round ..." radius.
		round := ""
		if i := strings.Index(strings.ToLower(args), "round"); i >= 0 {
			round = strings.TrimSpace(args[i+5:])
			args = strings.TrimSpace(args[:i])
		}
		fields := strings.Fields(args)
		top, right, bottom, left := 0.0, 0.0, 0.0, 0.0
		switch len(fields) {
		case 1:
			top = webClipPathLength(fields[0], h)
			right = webClipPathLength(fields[0], w)
			bottom = top
			left = right
		case 2:
			top = webClipPathLength(fields[0], h)
			bottom = top
			right = webClipPathLength(fields[1], w)
			left = right
		case 3:
			top = webClipPathLength(fields[0], h)
			right = webClipPathLength(fields[1], w)
			left = right
			bottom = webClipPathLength(fields[2], h)
		case 4:
			top = webClipPathLength(fields[0], h)
			right = webClipPathLength(fields[1], w)
			bottom = webClipPathLength(fields[2], h)
			left = webClipPathLength(fields[3], w)
		}
		shape.kind = webClipPathInsetShape
		shape.left = left
		shape.right = w - right
		shape.top = top
		shape.bottom = h - bottom
		if round != "" {
			rfields := strings.Fields(round)
			rx, ry := 0.0, 0.0
			if len(rfields) >= 1 {
				rx = webClipPathLength(rfields[0], w)
				ry = rx
				if len(rfields) >= 2 {
					ry = webClipPathLength(rfields[1], h)
				}
			}
			if rx > 0 && ry > 0 {
				shape.rounded = true
				shape.rx, shape.ry = rx, ry
			}
		}
		return shape
	case "circle":
		args = strings.TrimSpace(args)
		radius := ""
		at := ""
		if i := strings.Index(strings.ToLower(args), " at "); i >= 0 {
			radius = strings.TrimSpace(args[:i])
			at = strings.TrimSpace(args[i+4:])
		} else {
			// Could be "at cx cy" without radius.
			if strings.HasPrefix(strings.ToLower(args), "at ") {
				at = strings.TrimSpace(args[3:])
			} else {
				radius = args
			}
		}
		cx, cy := w/2, h/2
		if at != "" {
			fields := strings.Fields(at)
			if len(fields) >= 1 {
				cx = webClipPathLength(fields[0], w)
			}
			if len(fields) >= 2 {
				cy = webClipPathLength(fields[1], h)
			}
		}
		r := 0.0
		if radius == "" || strings.EqualFold(radius, "closest-side") {
			r = math.Min(math.Min(cx, w-cx), math.Min(cy, h-cy))
		} else if strings.EqualFold(radius, "farthest-side") {
			r = math.Max(math.Max(cx, w-cx), math.Max(cy, h-cy))
		} else {
			r = webClipPathLength(radius, math.Min(w, h))
		}
		shape.kind = webClipPathCircleShape
		shape.cx, shape.cy, shape.rx = cx, cy, r
		return shape
	case "ellipse":
		args = strings.TrimSpace(args)
		rxStr, ryStr := "", ""
		at := ""
		if i := strings.Index(strings.ToLower(args), " at "); i >= 0 {
			radii := strings.TrimSpace(args[:i])
			at = strings.TrimSpace(args[i+4:])
			rfields := strings.Fields(radii)
			if len(rfields) >= 1 {
				rxStr = rfields[0]
			}
			if len(rfields) >= 2 {
				ryStr = rfields[1]
			}
		} else {
			if strings.HasPrefix(strings.ToLower(args), "at ") {
				at = strings.TrimSpace(args[3:])
			} else {
				rfields := strings.Fields(args)
				if len(rfields) >= 1 {
					rxStr = rfields[0]
				}
				if len(rfields) >= 2 {
					ryStr = rfields[1]
				}
			}
		}
		cx, cy := w/2, h/2
		if at != "" {
			fields := strings.Fields(at)
			if len(fields) >= 1 {
				cx = webClipPathLength(fields[0], w)
			}
			if len(fields) >= 2 {
				cy = webClipPathLength(fields[1], h)
			}
		}
		rx := 0.0
		ry := 0.0
		if rxStr == "" || strings.EqualFold(rxStr, "closest-side") {
			rx = math.Min(cx, w-cx)
		} else if strings.EqualFold(rxStr, "farthest-side") {
			rx = math.Max(cx, w-cx)
		} else {
			rx = webClipPathLength(rxStr, w)
		}
		if ryStr == "" || strings.EqualFold(ryStr, "closest-side") {
			ry = math.Min(cy, h-cy)
		} else if strings.EqualFold(ryStr, "farthest-side") {
			ry = math.Max(cy, h-cy)
		} else {
			ry = webClipPathLength(ryStr, h)
		}
		if rx <= 0 || ry <= 0 {
			return shape
		}
		shape.kind = webClipPathEllipseShape
		shape.cx, shape.cy, shape.rx, shape.ry = cx, cy, rx, ry
		return shape
	case "polygon":
		// Remove an optional fill-rule keyword.
		fields := strings.Fields(strings.ToLower(args))
		if len(fields) > 0 && (fields[0] == "nonzero" || fields[0] == "evenodd") {
			args = strings.TrimSpace(args[len(fields[0]):])
		}
		points := strings.Split(args, ",")
		var poly []webClipPathPoint
		for _, p := range points {
			fs := strings.Fields(p)
			if len(fs) < 2 {
				continue
			}
			poly = append(poly, webClipPathPoint{webClipPathLength(fs[0], w), webClipPathLength(fs[1], h)})
		}
		if len(poly) < 3 {
			return shape
		}
		shape.kind = webClipPathPolygonShape
		shape.points = poly
		return shape
	case "path":
		// path( [ <fill-rule> , ]? "<svg path data>" ). The data is flattened
		// with the same SVG path engine the inline <svg> painter uses, so
		// curves, arcs and multiple subpaths all become polygons in surface
		// pixels (CSS px of the reference box).
		evenOdd := false
		args = strings.TrimSpace(args)
		lowerArgs := strings.ToLower(args)
		if strings.HasPrefix(lowerArgs, "evenodd") {
			evenOdd = true
			args = strings.TrimLeft(strings.TrimSpace(args[len("evenodd"):]), " \t\r\n,")
		} else if strings.HasPrefix(lowerArgs, "nonzero") {
			args = strings.TrimLeft(strings.TrimSpace(args[len("nonzero"):]), " \t\r\n,")
		}
		if len(args) >= 2 && (args[0] == '"' || args[0] == '\'') {
			quote := args[0]
			if end := strings.LastIndexByte(args, quote); end > 0 {
				args = args[1:end]
			}
		}
		args = webClipPathUnescape(args)
		return webClipPathFromPathData(args, w, h, evenOdd, webSVGIdentity)
	}
	// url() references are resolved against inline SVG defs after parsing
	// (webResolveCSSClipPathURLs), so an unresolved one draws no clip.
	return shape
}

// webClipPathFromPathData flattens SVG path data into CSS clip-path contours,
// transformed by m. An objectBoundingBox path passes the element's size as a
// scale matrix from 0..1 coordinates.
func webClipPathFromPathData(data string, w, h float64, evenOdd bool, m webSVGMatrix) webClipPathShape {
	var shape webClipPathShape
	if strings.TrimSpace(data) == "" {
		return shape
	}
	budget := 100000
	sink := &webSVGPathSink{m: m, budget: &budget}
	webSVGPathData(data, sink)
	sink.flush(false)
	var contours [][]webClipPathPoint
	for _, poly := range sink.polys {
		if len(poly) < 3 {
			continue
		}
		c := make([]webClipPathPoint, len(poly))
		for i, p := range poly {
			c[i] = webClipPathPoint(p)
		}
		contours = append(contours, c)
	}
	if len(contours) == 0 {
		return shape
	}
	shape.kind = webClipPathPathShape
	shape.contours = contours
	shape.evenOdd = evenOdd
	return shape
}

func webClipPathContains(px, py, w, h float64, value string) bool {
	shape := webParseClipPath(value, w, h)
	return shape.contains(px, py)
}

func webClipPathLength(s string, base float64) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if strings.HasSuffix(s, "%") {
		v, _ := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
		return base * v / 100
	}
	s = strings.TrimSuffix(s, "px")
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

// webClipPathURLRef returns the local id of a CSS clip-path url(#id) value.
// External references and non-url values return false.
func webClipPathURLRef(value string) (string, bool) {
	v := strings.TrimSpace(value)
	if len(v) < 5 || !strings.EqualFold(v[:4], "url(") {
		return "", false
	}
	end := strings.IndexByte(v[4:], ')')
	if end < 0 {
		return "", false
	}
	ref := strings.TrimSpace(v[4 : 4+end])
	if len(ref) >= 2 && (ref[0] == '"' || ref[0] == '\'') && ref[len(ref)-1] == ref[0] {
		ref = strings.TrimSpace(ref[1 : len(ref)-1])
	}
	if !strings.HasPrefix(ref, "#") || len(ref) < 2 {
		return "", false
	}
	return strings.TrimSpace(ref[1:]), true
}

func webClipPathNum(v float64) string {
	return strconv.FormatFloat(v, 'f', 4, 64)
}

// webCompileCSSClipPath turns a local inline-SVG <clipPath id=...> into the
// reader's CSS shape syntax. The SVG shapes are flattened to one path, in
// 0..1 units for objectBoundingBox clip paths and page pixels for user-space
// paths.
func webCompileCSSClipPath(doc *webDocument, id string) string {
	id = strings.TrimSpace(id)
	if doc == nil || id == "" {
		return ""
	}
	docs := webDocumentSVGDefs(doc)
	var cp *webSVGNode
	for _, d := range docs {
		if n := d.ids[id]; n != nil && n.name == "clippath" {
			cp = n
			break
		}
	}
	if cp == nil {
		return ""
	}
	bbox := strings.EqualFold(strings.TrimSpace(cp.attrs["clippathunits"]), "objectBoundingBox")
	m := webSVGIdentity
	if t := cp.attrs["transform"]; t != "" {
		m = m.mul(webSVGParseTransform(t))
	}
	st := webSVGInitialState()
	st.visible = true
	st.vw, st.vh = 1, 1
	baseDoc := cp.doc
	if baseDoc == nil {
		baseDoc = &webSVGDoc{}
	}
	r := &webSVGRenderer{doc: baseDoc, defs: docs, budget: 20000}
	var polys [][]webSVGPt
	var walk func(nodes []*webSVGNode, st webSVGState, m webSVGMatrix, depth int)
	walk = func(nodes []*webSVGNode, st webSVGState, m webSVGMatrix, depth int) {
		if depth > webSVGMaxDepth || r.budget <= 0 {
			return
		}
		for _, n := range nodes {
			if n == nil {
				continue
			}
			switch n.name {
			case "path", "rect", "circle", "ellipse", "line", "polyline", "polygon", "g", "use":
			default:
				continue
			}
			props := webSVGDeclared(n)
			if strings.EqualFold(strings.TrimSpace(props["display"]), "none") {
				continue
			}
			st2 := webSVGApply(st, props)
			if !st2.visible {
				continue
			}
			m2 := m
			if t := n.attrs["transform"]; t != "" {
				m2 = m.mul(webSVGParseTransform(t))
			}
			switch n.name {
			case "g":
				walk(n.children, st2, m2, depth+1)
			case "use":
				href := n.attrs["href"]
				hash := strings.IndexByte(href, '#')
				if hash < 0 {
					continue
				}
				target := r.lookup(n.doc, href[hash+1:])
				if target == nil || target == n {
					continue
				}
				x, _ := webSVGLength(n.attrs["x"], st2.vw)
				y, _ := webSVGLength(n.attrs["y"], st2.vh)
				mUse := m2.mul(webSVGTranslate(x, y))
				tp := webSVGDeclared(target)
				if strings.EqualFold(strings.TrimSpace(tp["display"]), "none") && target.name != "symbol" {
					continue
				}
				st3 := webSVGApply(st2, tp)
				if target.name == "symbol" || target.name == "svg" {
					walk(target.children, st3, mUse, depth+1)
				} else {
					walk([]*webSVGNode{target}, st3, mUse, depth+1)
				}
			default:
				sink := r.shapeSink(n, st2, m2)
				for _, poly := range sink.polys {
					if len(poly) >= 3 {
						polys = append(polys, poly)
					}
				}
			}
		}
	}
	walk(cp.children, st, m, 0)
	if len(polys) == 0 {
		return ""
	}
	var b strings.Builder
	for _, poly := range polys {
		b.WriteString("M")
		for i, p := range poly {
			if i > 0 {
				b.WriteString(" L")
			}
			b.WriteString(webClipPathNum(p.x))
			b.WriteString(" ")
			b.WriteString(webClipPathNum(p.y))
		}
		b.WriteString(" Z ")
	}
	data := strings.TrimSpace(b.String())
	if data == "" {
		return ""
	}
	if bbox {
		return webClipPathBBoxPrefix + data
	}
	return `path("` + data + `")`
}

// webResolveCSSClipPathURLs replaces every CSS clip-path: url(#id) style with
// its inline SVG clipPath shape once, after the page's inline SVG definitions
// have all been read.
func webResolveCSSClipPathURLs(doc *webDocument) {
	if doc == nil {
		return
	}
	cache := make(map[string]string)
	resolve := func(style *webStyle) {
		id, ok := webClipPathURLRef(style.ClipPath)
		if !ok {
			return
		}
		if done, seen := cache[id]; seen {
			style.ClipPath = done
			return
		}
		css := webCompileCSSClipPath(doc, id)
		cache[id] = css
		style.ClipPath = css
	}
	for id, box := range doc.Boxes {
		if _, ok := webClipPathURLRef(box.style.ClipPath); !ok {
			continue
		}
		resolve(&box.style)
		doc.Boxes[id] = box
	}
	for i := range doc.Layers {
		resolve(&doc.Layers[i].style)
	}
}
