package main

import (
	"math"
	"strings"
	"testing"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

func TestWebClipPathShapes(t *testing.T) {
	cases := []struct {
		value   string
		w, h    float64
		inside  [][2]float64
		outside [][2]float64
	}{
		{"inset(10px 20px 30px 40px)", 100, 80, [][2]float64{{50, 40}, {40.5, 10.5}, {79.5, 49.5}}, [][2]float64{{39.5, 40}, {80.5, 40}, {50, 9.5}, {50, 50.5}}},
		{"inset(0% round 20px)", 100, 100, [][2]float64{{50, 50}, {5, 50}, {50, 5}}, [][2]float64{{0.5, 0.5}, {99.5, 99.5}, {1, 1}, {99, 1}}},
		{"circle(30px at 50% 50%)", 100, 100, [][2]float64{{50, 50}, {79, 50}, {50, 21}}, [][2]float64{{81, 50}, {50, 81}, {21, 21}}},
		{"ellipse(30px 10px at 50% 50%)", 100, 100, [][2]float64{{50, 50}, {75, 50}, {50, 59}}, [][2]float64{{81, 50}, {50, 61}, {19, 50}}},
		{"polygon(0 0, 100% 0, 50% 100%)", 100, 100, [][2]float64{{50, 10}, {50, 80}}, [][2]float64{{5, 90}, {95, 90}, {5, 20}}},
		{"polygon(evenodd, 0 0, 100% 0, 50% 100%)", 100, 100, [][2]float64{{50, 10}}, [][2]float64{{5, 90}}},
		{"border-box", 100, 100, [][2]float64{{0, 0}, {50, 50}, {100, 100}}, nil},
		{"none", 100, 100, [][2]float64{{0, 0}, {50, 50}}, nil},
	}
	for _, tc := range cases {
		for _, pt := range tc.inside {
			if !webClipPathContains(pt[0], pt[1], tc.w, tc.h, tc.value) {
				t.Errorf("%s: (%v,%v) should be inside", tc.value, pt[0], pt[1])
			}
		}
		for _, pt := range tc.outside {
			if webClipPathContains(pt[0], pt[1], tc.w, tc.h, tc.value) {
				t.Errorf("%s: (%v,%v) should be outside", tc.value, pt[0], pt[1])
			}
		}
	}
}

// The reference helpers below are the original per-pixel clip-path geometry
// test. The pixel equivalence test keeps them verbatim as the source of truth
// for webApplyClipPathToTexture's fast paths.
func refClipPathInset(px, py, w, h float64, args string) bool {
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
	x := px
	y := py
	cx := math.Max(left+rx, math.Min(w-right-rx, x))
	cy := math.Max(top+ry, math.Min(h-bottom-ry, y))
	dx := x - cx
	dy := y - cy
	return (dx*dx)/(rx*rx)+(dy*dy)/(ry*ry) <= 1
}

func refClipPathCircle(px, py, w, h float64, args string) bool {
	args = strings.TrimSpace(args)
	radius := ""
	at := ""
	if i := strings.Index(strings.ToLower(args), " at "); i >= 0 {
		radius = strings.TrimSpace(args[:i])
		at = strings.TrimSpace(args[i+4:])
	} else {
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

func refClipPathEllipse(px, py, w, h float64, args string) bool {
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

func refClipPathPolygon(px, py, w, h float64, args string) bool {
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

func refClipPathContains(px, py, w, h float64, value string) bool {
	value = strings.TrimSpace(value)
	lower := strings.ToLower(value)
	if lower == "none" || lower == "" {
		return true
	}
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
		return refClipPathInset(px, py, w, h, args)
	case "circle":
		return refClipPathCircle(px, py, w, h, args)
	case "ellipse":
		return refClipPathEllipse(px, py, w, h, args)
	case "polygon":
		return refClipPathPolygon(px, py, w, h, args)
	}
	return true
}

func readClipTargetPixels(t *testing.T, r *sdl.Renderer, w, h int32) []byte {
	t.Helper()
	buf := make([]byte, int(w)*int(h)*4)
	if err := r.ReadPixels(&sdl.Rect{X: 0, Y: 0, W: w, H: h}, sdl.PIXELFORMAT_ARGB8888, unsafe.Pointer(&buf[0]), int(w*4)); err != nil {
		t.Fatalf("read clip target %dx%d: %v", w, h, err)
	}
	return buf
}

// TestWebClipPathTextureEquivalence checks, pixel by pixel, that
// webApplyClipPathToTexture clears exactly the alpha bytes the original
// per-pixel geometry test clears, and leaves every other byte untouched. It
// covers the row/strip inset fast path, the parsed rounded/general path, and
// the no-clip early return at boundary positions and several surface sizes.
func TestWebClipPathTextureEquivalence(t *testing.T) {
	h := newHeadlessBrowser(t)
	values := []string{
		"none", "", "border-box", "padding-box", "content-box", "margin-box",
		"fill-box", "stroke-box", "view-box", "url(#clip)", "path('M0 0 L 10 10')",
		"inset(0)", "inset(40px)", "inset(10px 20px 30px 40px)",
		"inset(10.5px 20.5px 30.5px 40.5px)", "inset(0.5px)",
		"inset(10% 5% 20% 30%)", "inset(0 -6px -6px)", "inset(200px)", "inset(-10px)",
		"inset(0% round 4px)", "inset(0% round 8px)", "inset(10px 20px round 20px)",
		"inset(10px 20px 30px 40px round 10px 5px)", "inset(0 round 50%)",
		"inset(10px round 0)", "inset(10px round 200px)",
		"circle(30px)", "circle(50%)", "circle(closest-side at 50% 50%)",
		"circle(farthest-side at 30% 40%)", "circle(at 50% 40%)",
		"circle(40px at 20px 30px)", "circle(30px at 50.5px 41.5px)", "circle(0)",
		"ellipse(40px 25px)", "ellipse(50% 25% at 40% 60%)", "ellipse(closest-side)",
		"ellipse(farthest-side at 20px 30px)", "ellipse(30px 20px at 50.5px 41.5px)",
		"ellipse(0 10px)",
		"polygon(0 0, 100% 0, 50% 100%)",
		"polygon(evenodd, 50% 0, 100% 50%, 50% 100%, 0 50%)",
		"polygon(nonzero, 10px 10px, 90% 10px, 50% 90%)",
		"polygon(0.5px 0.5px, 100.5px 0.5px, 50.5px 82.5px)",
		"polygon(0 0, 100% 0)",
		"  INSET(10px 20px)  ",
	}
	for _, size := range [][2]int32{{101, 83}, {64, 48}} {
		w, hgt := size[0], size[1]
		for _, value := range values {
			checkClipTexture(t, h.renderer, w, hgt, value)
		}
	}
}

func checkClipTexture(t *testing.T, r *sdl.Renderer, w, hgt int32, value string) {
	t.Helper()
	prev := r.GetRenderTarget()
	tex, err := r.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_TARGET, w, hgt)
	if err != nil || tex == nil {
		t.Fatalf("clip %q: create %dx%d target: %v", value, w, hgt, err)
	}
	if err := r.SetRenderTarget(tex); err != nil {
		tex.Destroy()
		t.Fatalf("clip %q: set target: %v", value, err)
	}
	cleanup := func() {
		_ = r.SetRenderTarget(prev)
		tex.Destroy()
	}
	_ = r.SetDrawColor(37, 123, 211, 255)
	_ = r.Clear()
	_ = r.SetDrawColor(210, 43, 77, 255)
	_ = r.FillRect(&sdl.Rect{X: w / 3, Y: hgt / 4, W: w / 2, H: hgt / 2})
	before := readClipTargetPixels(t, r, w, hgt)
	nonzero := false
	for i := 3; i < len(before); i += 4 {
		if before[i] != 0 {
			nonzero = true
			break
		}
	}
	if !nonzero {
		cleanup()
		t.Fatalf("clip %q: texture alpha is zero before masking", value)
	}
	expected := append([]byte(nil), before...)
	ow, oh := float64(w), float64(hgt)
	for y := int32(0); y < hgt; y++ {
		for x := int32(0); x < w; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			want := refClipPathContains(px, py, ow, oh, value)
			if got := webClipPathContains(px, py, ow, oh, value); got != want {
				cleanup()
				t.Fatalf("clip %q size %dx%d pixel (%d,%d): contains=%v want %v", value, w, hgt, x, y, got, want)
			}
			if !want {
				expected[(int(y)*int(w)+int(x))*4+3] = 0
			}
		}
	}
	webApplyClipPathToTexture(r, tex, w, hgt, value)
	after := readClipTargetPixels(t, r, w, hgt)
	cleanup()
	for i := range after {
		if after[i] != expected[i] {
			p := i / 4
			t.Fatalf("clip %q size %dx%d pixel (%d,%d) byte %d: got %d want %d",
				value, w, hgt, p%int(w), p/int(w), i%4, after[i], expected[i])
		}
	}
}

func TestBrowserHeadlessClipPathInset(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		.box{width:120px;height:120px;background:#00ff00;clip-path:inset(40px)}
	</style>
	<div class="box">.</div>`
	_, _ = h.load("clipinset", html)
	raster := h.rasterize("clipinset")
	center := headlessPixelAt(raster, 60, 60)
	corner := headlessPixelAt(raster, 10, 10)
	if center.R > 50 || center.G < 200 {
		t.Fatalf("clipped centre not green: %v", center)
	}
	if corner.R != 255 || corner.G != 255 || corner.B != 255 {
		t.Fatalf("clipped corner not page background: %v", corner)
	}
}

// TestBrowserHeadlessClipPathURLUsesInlineSVG renders a block whose CSS
// clip-path names an inline SVG <clipPath> with objectBoundingBox units. The
// shape cuts the lower-right half away and leaves the upper-left red.
func TestBrowserHeadlessClipPathURLUsesInlineSVG(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;background:#ffffff}
		.box{width:240px;height:120px;background:#ff0000;clip-path:url(#cut)}
	</style>
	<svg width="0" height="0"><clipPath id="cut" clipPathUnits="objectBoundingBox"><path d="M0,0 H1 V0.5 L0,1 Z"/></clipPath></svg>
	<div class="box"></div>`
	_, _ = h.load("clip-url-bbox", html)
	img := h.rasterize("clip-url-bbox")
	if img == nil {
		t.Fatal("fixture rasterized no image")
	}
	// The clip shape reaches the top-left and both far edges of the box, so
	// the red pixel extent gives the clipped box rectangle at any scale.
	box := sdl.Rect{X: 1 << 30, Y: 1 << 30}
	maxX, maxY := -1, -1
	b := img.Bounds()
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			p := img.NRGBAAt(x, y)
			if p.R < 180 || p.G > 90 || p.B > 90 {
				continue
			}
			if x < int(box.X) {
				box.X = int32(x)
			}
			if y < int(box.Y) {
				box.Y = int32(y)
			}
			if x > maxX {
				maxX = x
			}
			if y > maxY {
				maxY = y
			}
		}
	}
	if maxX < 0 || maxY < 0 {
		t.Fatal("fixture rasterized no red clipped box")
	}
	box.W = int32(maxX) - box.X + 1
	box.H = int32(maxY) - box.Y + 1
	inside := headlessPixelAt(img, box.X+box.W/5, box.Y+box.H/5)
	if inside.R < 200 || inside.G > 80 || inside.B > 80 {
		t.Fatalf("inside the SVG clip shape is not red at %+v: %+v", box, inside)
	}
	outside := headlessPixelAt(img, box.X+box.W*9/10, box.Y+box.H*85/100)
	if outside.R < 230 || outside.G < 230 || outside.B < 230 {
		t.Fatalf("outside the SVG clip shape is not white at %+v: %+v", box, outside)
	}
}
