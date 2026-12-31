package main

// webpage_svg_clipbox.go — local bounding boxes for
// clipPathUnits="objectBoundingBox". A clip path in that mode uses 0..1
// coordinates relative to the element's own geometry (or its group's union),
// not the SVG viewport.

import (
	"strings"
)

// elementLocalBox returns n's bounding box in n's own user coordinates,
// before n's transform. ok is false for content with no measurable geometry
// (text, an external <use> target, or an empty group); the clip is then
// skipped rather than clipped to a made-up box.
func (r *webSVGRenderer) elementLocalBox(n *webSVGNode, st webSVGState, depth int) (x0, y0, x1, y1 float64, ok bool) {
	if n == nil || depth > webSVGMaxDepth {
		return 0, 0, 0, 0, false
	}
	switch n.name {
	case "path", "rect", "circle", "ellipse", "line", "polyline", "polygon":
		saved := r.budget
		r.budget = webSVGMaxEdges
		sink := r.shapeSink(n, st, webSVGIdentity)
		r.budget = saved
		if sink.hasBox && sink.maxX > sink.minX && sink.maxY > sink.minY {
			return sink.minX, sink.minY, sink.maxX, sink.maxY, true
		}
		return 0, 0, 0, 0, false
	case "image":
		x, _ := webSVGLength(n.attrs["x"], st.vw)
		y, _ := webSVGLength(n.attrs["y"], st.vh)
		w, okW := webSVGLength(n.attrs["width"], st.vw)
		h, okH := webSVGLength(n.attrs["height"], st.vh)
		if okW && okH && w > 0 && h > 0 {
			return x, y, x + w, y + h, true
		}
		return 0, 0, 0, 0, false
	case "g", "a":
		for _, c := range n.children {
			if c == nil {
				continue
			}
			switch c.name {
			case "path", "rect", "circle", "ellipse", "line", "polyline", "polygon", "image", "g", "a", "use":
			default:
				continue
			}
			props := webSVGDeclared(c)
			if strings.EqualFold(strings.TrimSpace(props["display"]), "none") {
				continue
			}
			cst := webSVGApply(st, props)
			if !cst.visible {
				continue
			}
			cm := webSVGIdentity
			if t := c.attrs["transform"]; t != "" {
				cm = webSVGParseTransform(t)
			}
			cx0, cy0, cx1, cy1, cok := r.elementLocalBox(c, cst, depth+1)
			if !cok {
				continue
			}
			for _, p := range [][2]float64{{cx0, cy0}, {cx1, cy0}, {cx1, cy1}, {cx0, cy1}} {
				px, py := cm.apply(p[0], p[1])
				if !ok {
					x0, y0, x1, y1, ok = px, py, px, py, true
					continue
				}
				x0, x1 = min(x0, px), max(x1, px)
				y0, y1 = min(y0, py), max(y1, py)
			}
		}
		return x0, y0, x1, y1, ok
	case "use":
		href := strings.TrimSpace(n.attrs["href"])
		hash := strings.IndexByte(href, '#')
		if hash < 0 {
			return 0, 0, 0, 0, false
		}
		target := r.lookup(n.doc, href[hash+1:])
		if target == nil || target == n {
			return 0, 0, 0, 0, false
		}
		cx0, cy0, cx1, cy1, cok := r.elementLocalBox(target, webSVGApply(st, webSVGDeclared(target)), depth+1)
		if !cok {
			return 0, 0, 0, 0, false
		}
		tm := webSVGTranslate(0, 0)
		if x, okX := webSVGLength(n.attrs["x"], st.vw); okX {
			tm.e = x
		}
		if y, okY := webSVGLength(n.attrs["y"], st.vh); okY {
			tm.f = y
		}
		if t := target.attrs["transform"]; t != "" {
			tm = tm.mul(webSVGParseTransform(t))
		}
		xs := []float64{cx0, cx1, cx1, cx0}
		ys := []float64{cy0, cy0, cy1, cy1}
		for i := range xs {
			px, py := tm.apply(xs[i], ys[i])
			if i == 0 {
				x0, y0, x1, y1, ok = px, py, px, py, true
				continue
			}
			x0, x1 = min(x0, px), max(x1, px)
			y0, y1 = min(y0, py), max(y1, py)
		}
		return x0, y0, x1, y1, ok
	}
	return 0, 0, 0, 0, false
}
