package main

// webpage_svg_mask_test.go — render tests for SVG <mask> support: luminance
// masks (solid and gradient), mask-type: alpha, and an inline masked icon
// drawn through the headless page path.

import (
	"image/color"
	"math"
	"testing"
)

func TestWebSVGMaskLuminanceCircle(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<defs><mask id="m"><circle cx="50" cy="50" r="25" fill="#ffffff"/></mask></defs>` +
		`<rect width="100" height="100" fill="#ff0000" mask="url(#m)"/></svg>`
	img := svgTestRender(t, markup)
	center := img.NRGBAAt(100, 100)
	if center.A < 220 || center.R < 200 || center.G > 50 || center.B > 50 {
		t.Fatalf("mask centre not opaque red: %+v", center)
	}
	corner := img.NRGBAAt(10, 10)
	if corner.A > 20 {
		t.Fatalf("masked-out corner still painted: %+v", corner)
	}
	red := func(c color.NRGBA) bool {
		return c.A > 180 && c.R > 200 && c.G < 60 && c.B < 60
	}
	count, minX, minY, maxX, maxY := svgTestPixels(img, red)
	// r=25 CSS px at webSVGRasterScale 2 is a 50 px radius disc: ~7850 px.
	if count < 4500 || count > 10500 {
		t.Fatalf("masked disc painted %d red pixels, want about 7850", count)
	}
	if minX < 45 || maxX > 155 || minY < 45 || maxY > 155 {
		t.Fatalf("masked disc bounds (%d,%d)-(%d,%d) do not match the mask circle", minX, minY, maxX, maxY)
	}
}

func TestWebSVGMaskLuminanceGradient(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="0">` +
		`<stop offset="0" stop-color="#000000"/><stop offset="1" stop-color="#ffffff"/>` +
		`</linearGradient>` +
		`<mask id="m"><rect width="100" height="100" fill="url(#g)"/></mask></defs>` +
		`<rect width="100" height="100" fill="#0000ff" mask="url(#m)"/></svg>`
	img := svgTestRender(t, markup)
	left := img.NRGBAAt(10, 100)
	right := img.NRGBAAt(190, 100)
	if left.A > 80 {
		t.Fatalf("black end of luminance mask did not hide the rect: %+v", left)
	}
	if right.A < 180 || right.B < 150 {
		t.Fatalf("white end of luminance mask did not show the blue rect: %+v", right)
	}
}

func TestWebSVGMaskTypeAlpha(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<defs><mask id="m" style="mask-type:alpha"><rect width="100" height="100" fill="#000000"/></mask></defs>` +
		`<rect width="100" height="100" fill="#00aa00" mask="url(#m)"/></svg>`
	img := svgTestRender(t, markup)
	center := img.NRGBAAt(100, 100)
	if center.A < 220 || center.G < 140 || center.R > 40 || center.B > 40 {
		t.Fatalf("mask-type:alpha with opaque black mask should show green: %+v", center)
	}
}

func TestBrowserHeadlessSVGMaskInline(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}</style>` +
		`<svg xmlns="http://www.w3.org/2000/svg" width="120" height="120" viewBox="0 0 120 120">` +
		`<defs><mask id="m"><rect x="20" y="20" width="80" height="80" fill="#ffffff"/></mask></defs>` +
		`<rect width="120" height="120" fill="#00cc00" mask="url(#m)"/></svg>`
	_, layout := h.load("svgmaskinline", html)
	img := h.rasterize("svgmaskinline")
	side := float64(int32(math.Round(120 * webCssPixelScale(layout))))
	if side < 60 {
		t.Fatalf("inline SVG box too small: %.1f px", side)
	}
	count := 0
	minX, minY := int32(1<<30), int32(1<<30)
	maxX, maxY := int32(-1), int32(-1)
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.NRGBAAt(x, y)
			if !(int(c.G) > int(c.R)+40 && int(c.G) > int(c.B)+40 && c.G > 100) {
				continue
			}
			count++
			if int32(x) < minX {
				minX = int32(x)
			}
			if int32(y) < minY {
				minY = int32(y)
			}
			if int32(x) > maxX {
				maxX = int32(x)
			}
			if int32(y) > maxY {
				maxY = int32(y)
			}
		}
	}
	ratio := float64(count) / (side * side)
	// The mask keeps the central 80 of 120 CSS px: (80/120)^2 = 0.444.
	if ratio < 0.30 || ratio > 0.60 {
		t.Fatalf("inline SVG mask painted %.2f of the box (count=%d, side=%.1f), want about 0.44", ratio, count, side)
	}
	w := float64(maxX-minX+1) / side
	hgt := float64(maxY-minY+1) / side
	if w < 0.55 || w > 0.78 || hgt < 0.55 || hgt > 0.78 {
		t.Fatalf("inline SVG mask visible bounds %.2fx%.2f of the box, want about 0.67x0.67", w, hgt)
	}
}
