package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

var cssClipPathFuncRe = regexp.MustCompile(`([a-zA-Z-]+)\s*\((.*)\)`)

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
		if strings.TrimSpace(args) == "" {
			return shape
		}
		budget := 100000
		sink := &webSVGPathSink{m: webSVGIdentity, budget: &budget}
		webSVGPathData(args, sink)
		sink.flush(false)
		var contours [][]webClipPathPoint
		for _, poly := range sink.polys {
			if len(poly) < 3 {
				continue
			}
			c := make([]webClipPathPoint, len(poly))
			for i, p := range poly {
				c[i] = webClipPathPoint{p.x, p.y}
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
	// url() references the clip paths of inline SVG defs and is not evaluated
	// here.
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
