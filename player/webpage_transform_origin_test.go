package main

// webpage_transform_origin_test.go pins CSS's transform-origin: the point a
// rotation, scale or skew turns about. The expected geometry is Chrome's own:
// for a 120x60 box at (200,100), `rotate(90deg); transform-origin: 0 0`
// occupies (140,100)-(200,220) in Chrome's getBoundingClientRect, and
// `transform-origin: 100% 100%` puts it at (320,40)-(380,160), so the origin is
// the box corner each fixture names rather than its middle.
//
// Each case renders the page twice, once with the origin under test and once
// with CSS's default 50% 50%. The raster's painted bounds are asserted against
// the analytic footprint (Chrome's box through the matrix about the origin), so
// a shifted corner cannot pass on a sample alone; two sample points, one only
// each footprint covers, additionally prove which way the paint moved.

import (
	"image"
	"image/color"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// originPage stages one absolutely positioned 120x60 box and the transform
// under test. The box is out of flow, so its laid-out place is its authored
// left/top in both a browser and the reader.
func originPage(transform, origin string) string {
	return originPageWith(transform, origin, "")
}

// originPageWith is originPage with the box's own background, so a fixture can
// ask for a tiled gradient (which paints no single box-sized rect) instead of
// the solid fill.
func originPageWith(transform, origin, background string) string {
	style := transform
	if origin != "" {
		style += ";" + origin
	}
	fill := "background:rgb(220,40,40);"
	if background != "" {
		fill = background
	}
	return `<style>
		body{margin:0;background:#ffffff}
		.box{position:absolute;left:200px;top:100px;width:120px;height:60px;` + fill + style + `}
		p{margin:0;font:20px/30px sans-serif;color:#111111}
	</style>
	<p>Lead line</p>
	<div class="box"></div>
	<p>Tail line</p>`
}

// originProbeBox is the laid-out rect of the fixture's box, in layout pixels,
// measured from an untransformed copy of the same page: its paint is exactly
// the border box, so the test never has to guess the box from transformed or
// tiled paint.
func originProbeBox(t *testing.T) sdl.Rect {
	t.Helper()
	p := newHeadlessBrowser(t)
	p.load("origin-probe-box", originPageWith("", "", ""))
	img := p.rasterize("origin-probe-box")
	bounds, ok := originPaintBounds(img)
	if !ok {
		t.Fatalf("the untransformed probe box painted nothing")
	}
	// drawWebDocument paints the page's content at x=7; the page's layout
	// space starts there, so the raster bounds minus that gutter are the
	// box's layout rect.
	return sdl.Rect{X: bounds.X - 7, Y: bounds.Y, W: bounds.W, H: bounds.H}
}

// originInside reports whether the page point (x,y) is inside the box after the
// transform under test, computed the way CSS defines it: the matrix applies
// about the origin point, so the source point is M^-1(p-origin)+origin.
// factor 2 is scale(2), 0 is rotate(90deg).
func originInside(box sdl.Rect, originX, originY float64, x, y float64, factor float64) bool {
	sx, sy := x-originX, y-originY
	if factor != 0 {
		sx, sy = sx/factor, sy/factor
	} else {
		// The inverse of rotate(90deg): (x,y) -> (y,-x).
		sx, sy = sy, -sx
	}
	sx, sy = originX+sx, originY+sy
	const eps = 0.5
	return sx >= float64(box.X)-eps && sx <= float64(box.X+box.W)+eps &&
		sy >= float64(box.Y)-eps && sy <= float64(box.Y+box.H)+eps
}

// originFootprint is the box's painted footprint in the raster: the four
// corners of the 120x60 box mapped through the transform about the origin,
// placed where the box laid out, scaled from CSS pixels and shifted by the
// page's 7px gutter. Its edges are Chrome's getBoundingClientRect edges.
func originFootprint(box sdl.Rect, originX, originY, factor, scale, gutter float64) sdl.Rect {
	corners := [4][2]float64{{0, 0}, {120, 0}, {120, 60}, {0, 60}}
	minX, minY := 1e9, 1e9
	maxX, maxY := -1e9, -1e9
	for _, c := range corners {
		dx, dy := c[0]-originX, c[1]-originY
		if factor != 0 {
			dx, dy = dx*factor, dy*factor
		} else {
			dx, dy = -dy, dx
		}
		px := float64(box.X) + (originX+dx)*scale + gutter
		py := float64(box.Y) + (originY+dy)*scale
		minX, minY = min(minX, px), min(minY, py)
		maxX, maxY = max(maxX, px), max(maxY, py)
	}
	return sdl.Rect{X: int32(minX), Y: int32(minY), W: int32(maxX - minX), H: int32(maxY - minY)}
}

// originSampled reads the page pixel at a layout point. drawWebDocument paints
// the page content at x=7, so the raster is offset by that gutter.
func originSampled(img *image.NRGBA, layoutX, layoutY int32) color.NRGBA {
	return headlessPixelAt(img, layoutX+7, layoutY)
}

// originPaintBounds is the bounding box of the fixture box's red paint in the
// raster. The page's text is black, so only the box can match.
func originPaintBounds(img *image.NRGBA) (sdl.Rect, bool) {
	minX, minY := int32(1<<30), int32(1<<30)
	maxX, maxY := int32(-1), int32(-1)
	for y := int32(0); y < int32(img.Bounds().Dy()); y++ {
		for x := int32(0); x < int32(img.Bounds().Dx()); x++ {
			c := headlessPixelAt(img, x, y)
			red := int(c.R) >= 150 && int(c.R) >= int(c.G)+70 && int(c.R) >= int(c.B)+70
			if !red {
				continue
			}
			minX, minY = min(minX, x), min(minY, y)
			maxX, maxY = max(maxX, x), max(maxY, y)
		}
	}
	if maxX < 0 {
		return sdl.Rect{}, false
	}
	return sdl.Rect{X: minX, Y: minY, W: maxX - minX + 1, H: maxY - minY + 1}, true
}

// originBoundsMatch compares the painted bounds with the analytic footprint,
// allowing the few pixels antialiasing and integer rounding add per edge.
func originBoundsMatch(got, want sdl.Rect) bool {
	const tol = 4
	near := func(a, b int32) bool {
		d := a - b
		if d < 0 {
			d = -d
		}
		return d <= tol
	}
	return near(got.X, want.X) && near(got.Y, want.Y) &&
		near(got.X+got.W, want.X+want.W) && near(got.Y+got.H, want.Y+want.H)
}

// TestBrowserHeadlessTransformOriginMovesThePaint exercises transform-origin
// through the renderer: rotation about the top-left, about 20px/10px, about a
// single vertical keyword and about the three/four-value and prefixed forms;
// scale about the top-left; the individual `rotate`/`scale` properties; and a
// tiled gradient background, which paints no single box-sized rect and used to
// resolve its origin against one 40px tile.
func TestBrowserHeadlessTransformOriginMovesThePaint(t *testing.T) {
	type probe struct {
		name        string
		transform   string
		origin      string
		background  string
		originX     float64 // CSS px from the box's top-left, in Chrome's terms
		originY     float64
		factor      float64 // 0 for the 90deg rotation, the factor for a scale
		onlyOrigin  [2]float64
		onlyDefault [2]float64
	}
	cases := []probe{
		{
			name:      "rotate-top-left",
			transform: "transform:rotate(90deg)",
			origin:    "transform-origin:0 0",
			originX:   0, originY: 0, factor: 0,
			onlyOrigin:  [2]float64{-30, 100},
			onlyDefault: [2]float64{40, 20},
		},
		{
			name:      "prefixed-origin",
			transform: "transform:rotate(90deg)",
			origin:    "-webkit-transform-origin:0 0",
			originX:   0, originY: 0, factor: 0,
			onlyOrigin:  [2]float64{-30, 100},
			onlyDefault: [2]float64{40, 20},
		},
		{
			name:      "three-value-origin",
			transform: "transform:rotate(90deg)",
			origin:    "transform-origin:left 20px top 10px",
			originX:   20, originY: 10, factor: 0,
			onlyOrigin:  [2]float64{0, 100},
			onlyDefault: [2]float64{80, 40},
		},
		{
			name:      "individual-rotate-top-left",
			transform: "rotate:90deg",
			origin:    "transform-origin:0 0",
			originX:   0, originY: 0, factor: 0,
			onlyOrigin:  [2]float64{-30, 100},
			onlyDefault: [2]float64{40, 20},
		},
		{
			name:      "rotate-offset-origin",
			transform: "transform:rotate(90deg)",
			origin:    "transform-origin:20px 10px",
			originX:   20, originY: 10, factor: 0,
			onlyOrigin:  [2]float64{0, 100},
			onlyDefault: [2]float64{80, 40},
		},
		{
			name:      "rotate-top-keyword",
			transform: "transform:rotate(90deg)",
			origin:    "transform-origin:top",
			originX:   60, originY: 0, factor: 0,
			onlyOrigin:  [2]float64{10, 50},
			onlyDefault: [2]float64{70, 80},
		},
		{
			name:      "scale-top-left",
			transform: "transform:scale(2)",
			origin:    "transform-origin:0 0",
			originX:   0, originY: 0, factor: 2,
			onlyOrigin:  [2]float64{220, 110},
			onlyDefault: [2]float64{-40, -20},
		},
		{
			name:      "individual-scale-bottom-right",
			transform: "scale:2",
			origin:    "transform-origin:100% 100%",
			originX:   120, originY: 60, factor: 2,
			onlyOrigin:  [2]float64{-90, -40},
			onlyDefault: [2]float64{160, 80},
		},
		{
			name:      "tiled-gradient-origin",
			transform: "transform:rotate(90deg)",
			origin:    "transform-origin:0 0",
			background: "background:repeating-linear-gradient(90deg,rgb(220,40,40) 0 20px,rgb(215,35,35) 20px 40px);" +
				"box-shadow:0 0 24px 12px rgba(0,0,0,0.15);",
			originX: 0, originY: 0, factor: 0,
			onlyOrigin:  [2]float64{-30, 100},
			onlyDefault: [2]float64{40, 20},
		},
	}
	box := originProbeBox(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			shifted := newHeadlessBrowser(t)
			_, shiftedLayout := shifted.load("origin-"+tc.name, originPageWith(tc.transform, tc.origin, tc.background))
			scale := webCssPixelScale(shiftedLayout)
			if box.W != int32(120*scale) || box.H != int32(60*scale) {
				t.Fatalf("the positioned box is %dx%d layout px at scale %.2f, want %dx%d CSS px scaled",
					box.W, box.H, scale, 120, 60)
			}
			originX, originY := float64(box.X)+tc.originX*scale, float64(box.Y)+tc.originY*scale
			cssCentre := [2]float64{float64(box.X) + 60*scale, float64(box.Y) + 30*scale}
			point := func(p [2]float64) (float64, float64) {
				return float64(box.X) + p[0]*scale, float64(box.Y) + p[1]*scale
			}
			ax, ay := point(tc.onlyOrigin)
			bx, by := point(tc.onlyDefault)
			// The sample arithmetic agrees with the footprint test above, so a
			// failure can only be the renderer.
			if !originInside(box, originX, originY, ax, ay, tc.factor) {
				t.Fatalf("%s: sample (%.0f,%.0f) is outside the origin footprint", tc.name, ax, ay)
			}
			if originInside(box, cssCentre[0], cssCentre[1], ax, ay, tc.factor) {
				t.Fatalf("%s: sample (%.0f,%.0f) is also inside the default footprint", tc.name, ax, ay)
			}
			if originInside(box, originX, originY, bx, by, tc.factor) {
				t.Fatalf("%s: default sample (%.0f,%.0f) is also inside the origin footprint", tc.name, bx, by)
			}
			if !originInside(box, cssCentre[0], cssCentre[1], bx, by, tc.factor) {
				t.Fatalf("%s: default sample (%.0f,%.0f) is outside the default footprint", tc.name, bx, by)
			}

			shiftedImg := shifted.rasterize("origin-" + tc.name)
			inShifted := originSampled(shiftedImg, int32(ax), int32(ay))
			outShifted := originSampled(shiftedImg, int32(bx), int32(by))
			if !headlessNear(inShifted, sdl.Color{R: 220, G: 40, B: 40, A: 255}, 8) {
				t.Fatalf("%s: the box did not paint at (%.0f,%.0f) (%v)", tc.name, ax, ay, inShifted)
			}
			if !headlessNear(outShifted, sdl.Color{R: 255, G: 255, B: 255, A: 255}, 4) {
				t.Fatalf("%s: the origin-shifted box painted at the default footprint's (%.0f,%.0f) (%v)",
					tc.name, bx, by, outShifted)
			}
			// Chrome's painted box: the 120x60 corners through the matrix about
			// the origin, in the raster's pixels.
			want := originFootprint(box, tc.originX, tc.originY, tc.factor, scale, 7)
			if got, ok := originPaintBounds(shiftedImg); !ok {
				t.Fatalf("%s: the origin-shifted fixture painted no red box", tc.name)
			} else if !originBoundsMatch(got, want) {
				t.Fatalf("%s: the origin-shifted box painted %+v, want Chrome's footprint %+v", tc.name, got, want)
			}

			plain := newHeadlessBrowser(t)
			plain.load("origin-"+tc.name+"-default", originPageWith(tc.transform, "", tc.background))
			plainImg := plain.rasterize("origin-" + tc.name + "-default")
			inPlain := originSampled(plainImg, int32(bx), int32(by))
			outPlain := originSampled(plainImg, int32(ax), int32(ay))
			if !headlessNear(inPlain, sdl.Color{R: 220, G: 40, B: 40, A: 255}, 8) {
				t.Fatalf("%s: the default 50%% 50%% box did not paint at (%.0f,%.0f) (%v)",
					tc.name, bx, by, inPlain)
			}
			if !headlessNear(outPlain, sdl.Color{R: 255, G: 255, B: 255, A: 255}, 4) {
				t.Fatalf("%s: the default-origin box painted at the shifted footprint's (%.0f,%.0f) (%v)",
					tc.name, ax, ay, outPlain)
			}
			wantDefault := originFootprint(box, 60, 30, tc.factor, scale, 7)
			if got, ok := originPaintBounds(plainImg); !ok {
				t.Fatalf("%s: the default-origin fixture painted no red box", tc.name)
			} else if !originBoundsMatch(got, wantDefault) {
				t.Fatalf("%s: the default-origin box painted %+v, want Chrome's footprint %+v", tc.name, got, wantDefault)
			}
		})
	}
}

// TestWebTransformOriginValue pins the parser the renderer reads: the keyword
// forms, percentages, lengths, the three/four-value keyword-plus-offset form,
// and the values that name no point (which keep CSS's 50% 50%).
func TestWebTransformOriginValue(t *testing.T) {
	for _, tc := range []struct {
		value                string
		xPct, yPct, xPx, yPx float64
		ok                   bool
	}{
		{"0 0", 0, 0, 0, 0, true},
		{"left top", 0, 0, 0, 0, true},
		{"right bottom", 1, 1, 0, 0, true},
		{"top left", 0, 0, 0, 0, true},
		{"center", 0.5, 0.5, 0, 0, true},
		{"top", 0.5, 0, 0, 0, true},
		{"left", 0, 0.5, 0, 0, true},
		{"20px 10px", 0, 0, 20, 10, true},
		{"100% 50%", 1, 0.5, 0, 0, true},
		{"left 10px top 20px", 0, 0, 10, 20, true},
		{"right 20% bottom 5px", 0.8, 1, 0, -5, true},
		{"left right", 0, 0, 0, 0, false},
		{"inherit", 0, 0, 0, 0, false},
		{"auto", 0, 0, 0, 0, false},
		{"junk", 0, 0, 0, 0, false},
	} {
		xPct, yPct, xPx, yPx, ok := webTransformOriginValue(tc.value, 16)
		if ok != tc.ok || xPct != tc.xPct || yPct != tc.yPct || xPx != tc.xPx || yPx != tc.yPx {
			t.Fatalf("transform-origin %q read as (%v,%v,%v,%v,%v), want (%v,%v,%v,%v,%v)",
				tc.value, xPct, yPct, xPx, yPx, ok, tc.xPct, tc.yPct, tc.xPx, tc.yPx, tc.ok)
		}
	}
}
