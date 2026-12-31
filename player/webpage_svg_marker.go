package main

// webpage_svg_marker.go — SVG marker-start/mid/end arrowheads and dots.
//
// The path sink records each subpath's command vertices in raster space. A
// marker is drawn at the start, every interior vertex and the end, turned to
// the path direction for orient="auto" and scaled by stroke-width unless the
// marker asks for userSpaceOnUse.

import (
	"math"
	"strconv"
	"strings"
)

type webSVGMarkerSub struct {
	pts    []webSVGPt
	closed bool
}

// mark records one command vertex for markers. Curves record their endpoint,
// not every flattened chord, so marker-mid stays on the path's real vertices.
func (s *webSVGPathSink) mark(x, y float64) {
	if s == nil || len(s.markerCur) >= webSVGMaxEdges {
		return
	}
	px, py := s.m.apply(x, y)
	if math.IsNaN(px) || math.IsNaN(py) || math.IsInf(px, 0) || math.IsInf(py, 0) {
		return
	}
	s.markerCur = append(s.markerCur, webSVGPt{px, py})
}

func webSVGMarkerRef(props map[string]string, which string) string {
	if v, ok := props["marker-"+which]; ok {
		v = strings.TrimSpace(v)
		if v != "" && !strings.EqualFold(v, "none") {
			return v
		}
	}
	if v, ok := props["marker"]; ok {
		v = strings.TrimSpace(v)
		if v != "" && !strings.EqualFold(v, "none") {
			return v
		}
	}
	return ""
}

func webSVGMarkerAngle(a, b webSVGPt) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	if math.Abs(dx) < 1e-9 && math.Abs(dy) < 1e-9 {
		return 0
	}
	return math.Atan2(dy, dx)
}

func (r *webSVGRenderer) markerNode(doc *webSVGDoc, ref string) *webSVGNode {
	id := webSVGURLRef(ref)
	if id == "" {
		return nil
	}
	n := r.lookup(doc, id)
	if n == nil || n.name != "marker" {
		return nil
	}
	return n
}

// markers paints the marker-start/mid/end references on a path, line,
// polyline or polygon.
func (r *webSVGRenderer) markers(n *webSVGNode, st webSVGState, sink *webSVGPathSink, m webSVGMatrix) {
	if n == nil || sink == nil || len(sink.markerSubs) == 0 || !st.visible || st.opacity <= 0 {
		return
	}
	switch n.name {
	case "path", "line", "polyline", "polygon":
	default:
		return
	}
	props := webSVGDeclared(n)
	startRef := webSVGMarkerRef(props, "start")
	midRef := webSVGMarkerRef(props, "mid")
	endRef := webSVGMarkerRef(props, "end")
	if startRef == "" && midRef == "" && endRef == "" {
		return
	}
	start := r.markerNode(n.doc, startRef)
	mid := r.markerNode(n.doc, midRef)
	end := r.markerNode(n.doc, endRef)
	for _, sub := range sink.markerSubs {
		pts := sub.pts
		if len(pts) == 0 {
			continue
		}
		if start != nil {
			angle := 0.0
			if len(pts) > 1 {
				angle = webSVGMarkerAngle(pts[0], pts[1])
			}
			r.drawMarker(start, pts[0], angle, st, m, 0, true)
		}
		if end != nil {
			angle := 0.0
			endPt := pts[len(pts)-1]
			if sub.closed {
				endPt = pts[0]
				if len(pts) > 1 {
					angle = webSVGMarkerAngle(pts[len(pts)-1], pts[0])
				}
			} else if len(pts) > 1 {
				angle = webSVGMarkerAngle(pts[len(pts)-2], pts[len(pts)-1])
			}
			r.drawMarker(end, endPt, angle, st, m, 0, false)
		}
		if mid == nil {
			continue
		}
		if sub.closed {
			for i := 1; i < len(pts); i++ {
				next := pts[0]
				if i+1 < len(pts) {
					next = pts[i+1]
				}
				r.drawMarker(mid, pts[i], webSVGMarkerAngle(pts[i-1], next), st, m, 0, false)
			}
		} else {
			for i := 1; i+1 < len(pts); i++ {
				r.drawMarker(mid, pts[i], webSVGMarkerAngle(pts[i-1], pts[i+1]), st, m, 0, false)
			}
		}
	}
}

// drawMarker paints one marker instance at pt. start is true for a
// marker-start, which orient="auto-start-reverse" turns around.
func (r *webSVGRenderer) drawMarker(marker *webSVGNode, pt webSVGPt, angle float64, st webSVGState, m webSVGMatrix, depth int, start bool) {
	if marker == nil || r.markerDepth >= 4 || depth > webSVGMaxDepth {
		return
	}
	unit := 1.0
	if !strings.EqualFold(strings.TrimSpace(marker.attrs["markerunits"]), "userSpaceOnUse") {
		unit = st.strokeWidth * m.scale()
		if unit <= 0 {
			unit = m.scale()
		}
		if unit <= 0 {
			unit = 1
		}
	}
	mw, ok := webSVGLength(marker.attrs["markerwidth"], 0)
	if !ok || mw <= 0 {
		mw = 3
	}
	mh, ok := webSVGLength(marker.attrs["markerheight"], 0)
	if !ok || mh <= 0 {
		mh = 3
	}
	refX, _ := webSVGLength(marker.attrs["refx"], 0)
	refY, _ := webSVGLength(marker.attrs["refy"], 0)
	orient := strings.ToLower(strings.TrimSpace(marker.attrs["orient"]))
	switch orient {
	case "", "0":
		angle = 0
	case "auto":
	case "auto-start-reverse":
		if start {
			angle += math.Pi
		}
	default:
		if f, err := strconv.ParseFloat(strings.TrimSuffix(orient, "deg"), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			angle = f * math.Pi / 180
		} else {
			angle = 0
		}
	}
	cos, sin := math.Cos(angle), math.Sin(angle)
	tr := webSVGTranslate(pt.x, pt.y).
		mul(webSVGMatrix{a: cos, b: sin, c: -sin, d: cos})
	if vb, hasVB := webSVGViewBox(marker.attrs["viewbox"]); hasVB {
		// The viewBox matrix already maps the marker content to the marker
		// viewport, whose size includes the marker-unit scale.
		tr = tr.mul(webSVGViewBoxMatrix(vb, mw*unit, mh*unit, marker.attrs["preserveaspectratio"]))
		tr = tr.mul(webSVGTranslate(-refX, -refY))
	} else {
		tr = tr.mul(webSVGScale(unit, unit))
		tr = tr.mul(webSVGTranslate(-refX, -refY))
	}
	mst := webSVGApply(webSVGInitialState(), webSVGDeclared(marker))
	mst.opacity *= st.opacity
	if vb, hasVB := webSVGViewBox(marker.attrs["viewbox"]); hasVB {
		mst.vw, mst.vh = vb[2], vb[3]
	} else {
		mst.vw, mst.vh = mw, mh
	}
	r.markerDepth++
	defer func() { r.markerDepth-- }()
	for _, c := range marker.children {
		r.render(c, mst, tr, depth+1)
	}
}
