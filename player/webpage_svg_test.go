package main

// webpage_svg_test.go — render tests for the SVG rasteriser's text, image,
// clip-path, pattern and dash support. Each test rasterises a small SVG
// document and checks the pixels in the resulting PNG.

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"
)

func svgTestRender(t *testing.T, markup string) *image.NRGBA {
	t.Helper()
	out, _, ok := webRasterizeSVG([]byte(markup), webSVGOptions{})
	if !ok || len(out) == 0 {
		t.Fatalf("webRasterizeSVG failed for %s", markup)
	}
	decoded, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode SVG PNG: %v", err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, decoded.Bounds().Dx(), decoded.Bounds().Dy()))
	draw.Draw(img, img.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	return img
}

func svgTestPixels(img *image.NRGBA, match func(color.NRGBA) bool) (count, minX, minY, maxX, maxY int) {
	minX, minY = 1<<30, 1<<30
	maxX, maxY = -1, -1
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if !match(img.NRGBAAt(x, y)) {
				continue
			}
			count++
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
		}
	}
	return count, minX, minY, maxX, maxY
}

func TestWebSVGTextFillAndAnchor(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="160" height="48" viewBox="0 0 160 48">` +
		`<rect width="160" height="48" fill="#ffffff"/>` +
		`<text x="8" y="34" font-size="28" fill="#ff0000">Hello</text></svg>`
	img := svgTestRender(t, markup)
	red := func(c color.NRGBA) bool { return c.A > 200 && c.R > 200 && c.G < 80 && c.B < 80 }
	count, minX, minY, maxX, maxY := svgTestPixels(img, red)
	if count < 120 {
		t.Fatalf("text fill painted %d red pixels, want at least 120", count)
	}
	if minX < 8 || maxX > 280 || minY < 10 || maxY > 84 {
		t.Fatalf("text ink bounds (%d,%d)-(%d,%d) outside its baseline box", minX, minY, maxX, maxY)
	}

	centered := `<svg xmlns="http://www.w3.org/2000/svg" width="200" height="48" viewBox="0 0 200 48">` +
		`<text x="100" y="34" font-size="28" text-anchor="middle" fill="#0000ff">MID</text></svg>`
	cimg := svgTestRender(t, centered)
	blue := func(c color.NRGBA) bool { return c.A > 200 && c.B > 200 && c.R < 80 && c.G < 80 }
	n, cx0, _, cx1, _ := svgTestPixels(cimg, blue)
	if n < 100 {
		t.Fatalf("centred text painted %d blue pixels, want at least 100", n)
	}
	center := float64(cx0+cx1) / 2
	if center < 170 || center > 230 {
		t.Fatalf("text-anchor: middle ink centre = %.1f, want near 200 (bounds %d..%d)", center, cx0, cx1)
	}
}

func TestWebSVGTextStroke(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="120" height="56" viewBox="0 0 120 56">` +
		`<text x="10" y="42" font-size="38" fill="none" stroke="#0000ff" stroke-width="2">O</text></svg>`
	img := svgTestRender(t, markup)
	blue := func(c color.NRGBA) bool { return c.A > 180 && c.B > 180 && c.R < 100 && c.G < 100 }
	count, _, _, _, _ := svgTestPixels(img, blue)
	if count < 80 {
		t.Fatalf("outlined glyph painted %d blue pixels, want at least 80", count)
	}
}

func TestWebSVGImageDataURI(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 20, G: 190, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatalf("encode source PNG: %v", err)
	}
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40" viewBox="0 0 40 40">` +
		`<image href="` + uri + `" x="0" y="0" width="40" height="40"/></svg>`
	img := svgTestRender(t, markup)
	mid := img.NRGBAAt(img.Bounds().Dx()/2, img.Bounds().Dy()/2)
	if mid.A < 200 || mid.G < 180 || mid.R > 60 {
		t.Fatalf("scaled SVG <image> centre = %+v, want green", mid)
	}
}

func TestWebSVGClipPath(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<defs><clipPath id="c"><circle cx="50" cy="50" r="30"/></clipPath></defs>` +
		`<rect width="100" height="100" fill="#ff0000" clip-path="url(#c)"/></svg>`
	img := svgTestRender(t, markup)
	center := img.NRGBAAt(100, 100)
	if center.A < 240 || center.R < 220 || center.G > 40 {
		t.Fatalf("clipped rect centre = %+v, want opaque red", center)
	}
	if c := img.NRGBAAt(5, 5); c.A > 30 {
		t.Fatalf("corner outside the circle = %+v, want transparent", c)
	}
	if c := img.NRGBAAt(10, 100); c.A > 30 {
		t.Fatalf("left of the circle = %+v, want transparent", c)
	}
}

func TestWebSVGPatternFill(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="40" viewBox="0 0 100 40">` +
		`<defs><pattern id="p" patternUnits="userSpaceOnUse" width="20" height="20">` +
		`<rect width="10" height="10" fill="#0000ff"/></pattern></defs>` +
		`<rect width="100" height="40" fill="url(#p)"/></svg>`
	img := svgTestRender(t, markup)
	blue := func(c color.NRGBA) bool { return c.A > 200 && c.B > 200 && c.R < 60 && c.G < 60 }
	for _, pt := range [][2]int{{5, 5}, {45, 5}, {85, 5}} {
		if c := img.NRGBAAt(pt[0], pt[1]); !blue(c) {
			t.Fatalf("pattern tile pixel %v = %+v, want blue", pt, c)
		}
	}
	for _, pt := range [][2]int{{25, 5}, {65, 5}} {
		if c := img.NRGBAAt(pt[0], pt[1]); c.A > 30 {
			t.Fatalf("pattern gap pixel %v = %+v, want transparent", pt, c)
		}
	}
}

func TestWebSVGStrokeDasharray(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="160" height="40" viewBox="0 0 160 40">` +
		`<path d="M10 20 H150" fill="none" stroke="#ff0000" stroke-width="10" stroke-dasharray="20 20"/></svg>`
	img := svgTestRender(t, markup)
	red := func(c color.NRGBA) bool { return c.A > 200 && c.R > 200 && c.G < 60 && c.B < 60 }
	for _, x := range []int{40, 120} {
		if c := img.NRGBAAt(x, 40); !red(c) {
			t.Fatalf("dash pixel (%d,40) = %+v, want red", x, c)
		}
	}
	for _, x := range []int{80, 160} {
		if c := img.NRGBAAt(x, 40); c.A > 30 {
			t.Fatalf("gap pixel (%d,40) = %+v, want transparent", x, c)
		}
	}
}

func TestBrowserHeadlessInlineSVGText(t *testing.T) {
	html := `<div style="background:#ffffff;width:320px;height:120px">` +
		`<svg xmlns="http://www.w3.org/2000/svg" width="200" height="60" viewBox="0 0 200 60">` +
		`<rect width="200" height="60" fill="#ffffff"/>` +
		`<text x="10" y="42" font-size="36" fill="#cc0000">LOGIN</text></svg></div>`
	h := newHeadlessBrowser(t)
	h.load("svgtext", html)
	img := h.rasterize("svgtext")
	count := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.NRGBAAt(x, y)
			if c.R > 150 && c.G < 90 && c.B < 90 {
				count++
			}
		}
	}
	if count < 100 {
		t.Fatalf("inline SVG text painted %d red pixels on the page, want at least 100", count)
	}
}
