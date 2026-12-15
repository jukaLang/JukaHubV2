package main

// webpage_svg_filter_test.go — pixel tests for SVG filter effects: blur,
// offset, drop-shadow, flood/blend, colour matrix/composite/merge, an inline
// SVG filtered icon on a page, and CSS filter: url(#id) on an HTML element.

import (
	"image/color"
	"math"
	"testing"
)

func TestWebSVGFilterGaussianBlur(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<defs><filter id="f"><feGaussianBlur stdDeviation="4"/></filter></defs>` +
		`<rect x="30" y="30" width="40" height="40" fill="#ff0000" filter="url(#f)"/></svg>`
	img := svgTestRender(t, markup)
	center := img.NRGBAAt(100, 100)
	if center.A < 240 || center.R < 220 || center.G > 40 || center.B > 40 {
		t.Fatalf("blur centre not opaque red: %+v", center)
	}
	// 4 px outside the original left edge (x=30 CSS -> px 60): only the blur
	// can reach it.
	edge := img.NRGBAAt(56, 100)
	if edge.A < 20 || edge.R < 20 {
		t.Fatalf("blur did not spread past the rect edge: %+v", edge)
	}
	far := img.NRGBAAt(10, 100)
	if far.A > 8 {
		t.Fatalf("blur reached the far canvas edge: %+v", far)
	}
}

func TestWebSVGFilterOffset(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<defs><filter id="f"><feOffset dx="50" dy="0"/></filter></defs>` +
		`<rect x="10" y="10" width="20" height="20" fill="#00ff00" filter="url(#f)"/></svg>`
	img := svgTestRender(t, markup)
	if old := img.NRGBAAt(40, 40); old.A > 10 {
		t.Fatalf("offset left paint at the original rectangle: %+v", old)
	}
	moved := img.NRGBAAt(140, 40)
	if moved.A < 220 || moved.G < 200 || moved.R > 50 || moved.B > 50 {
		t.Fatalf("offset did not paint green 50 CSS px right: %+v", moved)
	}
	green := func(c color.NRGBA) bool {
		return c.A > 180 && c.G > 200 && c.R < 60 && c.B < 60
	}
	count, minX, minY, maxX, maxY := svgTestPixels(img, green)
	if count < 1200 || count > 2200 {
		t.Fatalf("offset green area %d px, want about 1600", count)
	}
	if minX < 110 || maxX > 170 || minY < 15 || maxY > 65 {
		t.Fatalf("offset green bounds (%d,%d)-(%d,%d) do not match dx=50", minX, minY, maxX, maxY)
	}
}

func TestWebSVGFilterDropShadow(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<defs><filter id="f"><feDropShadow dx="40" dy="0" stdDeviation="0" flood-color="#ff0000" flood-opacity="1"/></filter></defs>` +
		`<rect x="10" y="30" width="20" height="40" fill="#00ff00" filter="url(#f)"/></svg>`
	img := svgTestRender(t, markup)
	box := img.NRGBAAt(40, 100)
	if box.A < 220 || box.G < 200 || box.R > 60 {
		t.Fatalf("feDropShadow source not green: %+v", box)
	}
	shadow := img.NRGBAAt(120, 100)
	if shadow.A < 220 || shadow.R < 200 || shadow.G > 60 || shadow.B > 60 {
		t.Fatalf("feDropShadow shadow not red 40 CSS px right: %+v", shadow)
	}
}

func TestWebSVGFilterFloodBlend(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<defs><filter id="f">` +
		`<feFlood flood-color="#ff0000" result="r"/>` +
		`<feFlood flood-color="#00ff00" result="g"/>` +
		`<feBlend in="r" in2="g" mode="screen"/>` +
		`</filter></defs>` +
		`<rect x="30" y="30" width="40" height="40" fill="#0000ff" filter="url(#f)"/></svg>`
	img := svgTestRender(t, markup)
	corner := img.NRGBAAt(20, 20)
	if corner.A < 220 || corner.R < 200 || corner.G < 200 || corner.B > 60 {
		t.Fatalf("feBlend screen of red and green floods is not yellow: %+v", corner)
	}
}

func TestWebSVGFilterColorMatrixCompositeMerge(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<defs><filter id="f">` +
		`<feColorMatrix in="SourceGraphic" type="matrix" values="0 1 0 0 0  0 0 0 0 0  0 0 0 0 0  0 0 0 1 0" result="redShape"/>` +
		`<feFlood flood-color="#0000ff" result="blue"/>` +
		`<feComposite in="blue" in2="redShape" operator="out" result="notRed"/>` +
		`<feMerge><feMergeNode in="notRed"/><feMergeNode in="redShape"/></feMerge>` +
		`</filter></defs>` +
		`<rect x="20" y="20" width="60" height="60" fill="#00ff00" filter="url(#f)"/></svg>`
	img := svgTestRender(t, markup)
	corner := img.NRGBAAt(20, 20)
	if corner.A < 220 || corner.B < 200 || corner.R > 60 || corner.G > 60 {
		t.Fatalf("feComposite/feMerge outside the shape is not blue: %+v", corner)
	}
	center := img.NRGBAAt(100, 100)
	if center.A < 220 || center.R < 200 || center.G > 60 || center.B > 60 {
		t.Fatalf("feColorMatrix/feMerge inside the shape is not red: %+v", center)
	}
}

func TestBrowserHeadlessInlineSVGFilter(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}</style>` +
		`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<defs><filter id="f"><feFlood flood-color="#ff0000"/></filter></defs>` +
		`<rect width="100" height="100" fill="#00ff00" filter="url(#f)"/></svg>`
	_, layout := h.load("svginlinefilter", html)
	img := h.rasterize("svginlinefilter")
	side := float64(int32(math.Round(100 * webCssPixelScale(layout))))
	red, green := 0, 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.NRGBAAt(x, y)
			if c.R > 180 && c.G < 80 && c.B < 80 {
				red++
			}
			if c.G > 180 && c.R < 80 && c.B < 80 {
				green++
			}
		}
	}
	ratio := float64(red) / (side * side)
	if ratio < 0.55 || ratio > 1.30 {
		t.Fatalf("inline SVG feFlood painted %.2f of the box red (red=%d green=%d side=%.1f), want about 1.0", ratio, red, green, side)
	}
	if green > red/20 {
		t.Fatalf("inline SVG filter left green pixels behind: red=%d green=%d", red, green)
	}
}

func TestBrowserHeadlessCSSFilterURLOffsetGrowsSurface(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}.box{width:80px;height:80px;background:#00ff00;filter:url(#f)}</style>` +
		`<div style="display:none"><svg><defs><filter id="f"><feOffset dx="40" dy="0"/></filter></defs></svg></div>` +
		`<div class="box">.</div>`
	_, layout := h.load("svgcssfilteroffset", html)
	img := h.rasterize("svgcssfilteroffset")
	scale := webCssPixelScale(layout)
	side := float64(int32(math.Round(80 * scale)))
	count := 0
	minX, minY := int32(1<<30), int32(1<<30)
	maxX, maxY := int32(-1), int32(-1)
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.NRGBAAt(x, y)
			if !(c.G > 180 && c.R < 80 && c.B < 80) {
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
	w := float64(maxX - minX + 1)
	if w < side*0.9 || w > side*1.15 {
		t.Fatalf("offset filtered box width %.1f px, want about %.1f (margin missing or clipped)", w, side)
	}
	// The original box starts at page x 13 (7 gutter + 6 offset); a 40 CSS px
	// shift at 1.5 pixel scale moves it 60 px right, so the green box must not
	// still start at the original left edge.
	if minX < int32(math.Round(13+40*scale*0.75)) {
		t.Fatalf("offset CSS filter left original box pixels at x=%d (minY=%d maxY=%d count=%d)", minX, minY, maxY, count)
	}
	if count < int(side*side*0.75) {
		t.Fatalf("offset CSS filter painted only %d green pixels, want about %.0f", count, side*side)
	}
}

func TestBrowserHeadlessCSSFilterURL(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}.box{width:80px;height:80px;background:#00ff00;filter:url(#f)}</style>` +
		`<div style="display:none"><svg><defs><filter id="f">` +
		`<feColorMatrix type="matrix" values="0 1 0 0 0  0 0 0 0 0  0 0 0 0 0  0 0 0 1 0"/>` +
		`</filter></defs></svg></div><div class="box">.</div>`
	_, layout := h.load("svgcssfilter", html)
	img := h.rasterize("svgcssfilter")
	side := float64(int32(math.Round(80 * webCssPixelScale(layout))))
	red, green := 0, 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.NRGBAAt(x, y)
			if c.R > 180 && c.G < 80 && c.B < 80 {
				red++
			}
			if c.G > 180 && c.R < 80 && c.B < 80 {
				green++
			}
		}
	}
	ratio := float64(red) / (side * side)
	if ratio < 0.60 || ratio > 1.25 {
		t.Fatalf("CSS filter:url(#f) painted %.2f of the box red (red=%d green=%d side=%.1f), want about 1.0", ratio, red, green, side)
	}
	if green > red/20 {
		t.Fatalf("CSS filter:url(#f) left the box green: red=%d green=%d", red, green)
	}
}
