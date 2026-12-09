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

// webApplyClipPathToTexture clips an already-painted render target to a CSS
// `clip-path` value by clearing the alpha of pixels outside the shape.
func webApplyClipPathToTexture(r *sdl.Renderer, tex *sdl.Texture, w, h int32, clipPath string) {
	clipPath = strings.TrimSpace(clipPath)
	if clipPath == "" || strings.EqualFold(clipPath, "none") || w <= 0 || h <= 0 {
		return
	}
	buf := make([]byte, int(w)*int(h)*4)
	if err := r.ReadPixels(&sdl.Rect{X: 0, Y: 0, W: w, H: h}, sdl.PIXELFORMAT_ARGB8888, unsafe.Pointer(&buf[0]), int(w*4)); err != nil {
		return
	}
	for y := int32(0); y < h; y++ {
		for x := int32(0); x < w; x++ {
			if !webClipPathContains(float64(x)+0.5, float64(y)+0.5, float64(w), float64(h), clipPath) {
				buf[(int(y)*int(w)+int(x))*4+3] = 0
			}
		}
	}
	_ = tex.Update(nil, unsafe.Pointer(&buf[0]), int(w*4))
}

func webClipPathContains(px, py, w, h float64, value string) bool {
	value = strings.TrimSpace(value)
	lower := strings.ToLower(value)
	if lower == "none" || lower == "" {
		return true
	}
	// Geometry-box keywords alone mean "no clipping shape".
	switch lower {
	case "border-box", "padding-box", "content-box", "margin-box", "fill-box", "stroke-box", "view-box":
		return true
	}
	m := cssClipPathFuncRe.FindStringSubmatch(value)
	if len(m) < 3 {
		return true
	}
	name := strings.ToLower(strings.TrimSpace(m[1]))
	args := strings.TrimSpace(m[2])
	switch name {
	case "inset":
		return webClipPathInset(px, py, w, h, args)
	case "circle":
		return webClipPathCircle(px, py, w, h, args)
	case "ellipse":
		return webClipPathEllipse(px, py, w, h, args)
	case "polygon":
		return webClipPathPolygon(px, py, w, h, args)
	}
	// path() and url() are not evaluated.
	return true
}

func webClipPathInset(px, py, w, h float64, args string) bool {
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
	if px < left || px > w-right || py < top || py > h-bottom {
		return false
	}
	if round == "" {
		return true
	}
	rfields := strings.Fields(round)
	rx, ry := 0.0, 0.0
	if len(rfields) >= 1 {
		rx = webClipPathLength(rfields[0], w)
		ry = rx
		if len(rfields) >= 2 {
			ry = webClipPathLength(rfields[1], h)
		}
	}
	if rx <= 0 || ry <= 0 {
		return true
	}
	// Rounded-rectangle distance test.
	x := px
	y := py
	// Clamp to the rounded corner centres.
	cx := math.Max(left+rx, math.Min(w-right-rx, x))
	cy := math.Max(top+ry, math.Min(h-bottom-ry, y))
	dx := x - cx
	dy := y - cy
	return (dx*dx)/(rx*rx)+(dy*dy)/(ry*ry) <= 1
}

func webClipPathCircle(px, py, w, h float64, args string) bool {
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
	dx := px - cx
	dy := py - cy
	return dx*dx+dy*dy <= r*r
}

func webClipPathEllipse(px, py, w, h float64, args string) bool {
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
		return true
	}
	dx := px - cx
	dy := py - cy
	return (dx*dx)/(rx*rx)+(dy*dy)/(ry*ry) <= 1
}

func webClipPathPolygon(px, py, w, h float64, args string) bool {
	// Remove an optional fill-rule keyword.
	fields := strings.Fields(strings.ToLower(args))
	if len(fields) > 0 && (fields[0] == "nonzero" || fields[0] == "evenodd") {
		args = strings.TrimSpace(args[len(fields[0]):])
	}
	points := strings.Split(args, ",")
	type pt struct{ x, y float64 }
	var poly []pt
	for _, p := range points {
		fs := strings.Fields(p)
		if len(fs) < 2 {
			continue
		}
		poly = append(poly, pt{webClipPathLength(fs[0], w), webClipPathLength(fs[1], h)})
	}
	if len(poly) < 3 {
		return true
	}
	// Ray casting.
	inside := false
	j := len(poly) - 1
	for i := 0; i < len(poly); i++ {
		xi, yi := poly[i].x, poly[i].y
		xj, yj := poly[j].x, poly[j].y
		if ((yi > py) != (yj > py)) && (px < (xj-xi)*(py-yi)/(yj-yi)+xi) {
			inside = !inside
		}
		j = i
	}
	return inside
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
