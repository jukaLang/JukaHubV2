package main

// webpage_svg_marker_test.go — pixel tests for SVG marker-start/mid/end.

import (
	"image/color"
	"net/http"
	"net/http/httptest"
	"testing"
)

func markerRed(c color.NRGBA) bool   { return c.A > 180 && c.R > 200 && c.G < 80 && c.B < 80 }
func markerGreen(c color.NRGBA) bool { return c.A > 180 && c.G > 200 && c.R < 80 && c.B < 80 }

const markerArrowDefs = `<defs><marker id="arrow" markerWidth="10" markerHeight="10" refX="9" refY="5" ` +
	`orient="auto" markerUnits="strokeWidth" viewBox="0 0 10 10">` +
	`<path d="M0,0 L10,5 L0,10 Z" fill="#ff0000"/></marker></defs>`

func TestWebSVGMarkerArrowhead(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		markerArrowDefs +
		`<path d="M10,50 L90,50" fill="none" stroke="#000000" stroke-width="2" marker-end="url(#arrow)"/></svg>`
	img := svgTestRender(t, markup)
	count, minX, minY, maxX, maxY := svgTestPixels(img, markerRed)
	if count < 200 {
		t.Fatalf("marker-end painted %d red pixels, want at least 200", count)
	}
	// The arrow tip is at x=90 CSS (180 raster); its base is about 36 px left.
	if maxX < 170 || maxX > 190 || minX < 130 || minX > 160 || minY < 70 || maxY > 130 {
		t.Fatalf("arrowhead bounds (%d,%d)-(%d,%d), want a triangle at the line end", minX, minY, maxX, maxY)
	}
}

func TestWebSVGMarkerDefaultFill(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<defs><marker id="arrow" markerWidth="10" markerHeight="10" refX="9" refY="5" ` +
		`orient="auto" markerUnits="strokeWidth" viewBox="0 0 10 10">` +
		`<path d="M0,0 L10,5 L0,10 Z"/></marker></defs>` +
		`<path d="M10,50 L90,50" fill="none" stroke="#0000ff" stroke-width="2" marker-end="url(#arrow)"/></svg>`
	img := svgTestRender(t, markup)
	black := func(c color.NRGBA) bool { return c.A > 180 && c.R < 80 && c.G < 80 && c.B < 80 }
	count, _, _, maxX, _ := svgTestPixels(img, black)
	if count < 200 || maxX < 170 {
		t.Fatalf("default-fill marker painted %d black pixels, max x %d; want a black arrowhead at the line end", count, maxX)
	}
}

func TestWebSVGMarkerOrientAuto(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		markerArrowDefs +
		`<path d="M50,10 L50,90" fill="none" stroke="#000000" stroke-width="2" marker-end="url(#arrow)"/></svg>`
	img := svgTestRender(t, markup)
	count, minX, minY, maxX, maxY := svgTestPixels(img, markerRed)
	if count < 200 {
		t.Fatalf("vertical marker painted %d red pixels, want at least 200", count)
	}
	// orient="auto" turns the arrow down the vertical line: its tip is at
	// (50,90) CSS, or (100,180) raster, with the base above it.
	if maxY < 170 || minY < 130 || minX < 70 || maxX > 130 {
		t.Fatalf("vertical arrow bounds (%d,%d)-(%d,%d), want a downward triangle at the line end", minX, minY, maxX, maxY)
	}
}

func TestWebSVGMarkerMidDots(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<defs><marker id="dot" markerWidth="8" markerHeight="8" refX="4" refY="4" ` +
		`markerUnits="strokeWidth" viewBox="0 0 8 8"><circle cx="4" cy="4" r="3" fill="#00ff00"/></marker></defs>` +
		`<polyline points="20,50 50,50 80,50" fill="none" stroke="#000000" stroke-width="2" marker-mid="url(#dot)"/></svg>`
	img := svgTestRender(t, markup)
	count, minX, minY, maxX, maxY := svgTestPixels(img, markerGreen)
	if count < 100 {
		t.Fatalf("marker-mid painted %d green pixels, want at least 100", count)
	}
	// The middle vertex is (50,50) CSS, or (100,100) raster.
	if minX < 80 || maxX > 120 || minY < 80 || maxY > 120 {
		t.Fatalf("mid dot bounds (%d,%d)-(%d,%d), want a dot at the middle vertex", minX, minY, maxX, maxY)
	}
}

func TestWebSVGMarkerStartAndEnd(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<defs>` +
		`<marker id="start" markerWidth="8" markerHeight="8" refX="4" refY="4" viewBox="0 0 8 8">` +
		`<circle cx="4" cy="4" r="3" fill="#00ff00"/></marker>` +
		`<marker id="end" markerWidth="8" markerHeight="8" refX="4" refY="4" viewBox="0 0 8 8">` +
		`<circle cx="4" cy="4" r="3" fill="#ff0000"/></marker></defs>` +
		`<path d="M10,50 L90,50" fill="none" stroke="#000000" stroke-width="2" ` +
		`marker-start="url(#start)" marker-end="url(#end)"/></svg>`
	img := svgTestRender(t, markup)
	green, gx0, _, gx1, _ := svgTestPixels(img, markerGreen)
	red, rx0, _, rx1, _ := svgTestPixels(img, markerRed)
	if green < 50 || red < 50 {
		t.Fatalf("start/end markers painted green=%d red=%d, want both", green, red)
	}
	if gx1 > 60 || rx0 < 160 {
		t.Fatalf("start/end marker x bounds green=%d..%d red=%d..%d, want start left and end right", gx0, gx1, rx0, rx1)
	}
}

func TestBrowserHeadlessInlineSVGMarker(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}</style>` +
		`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		markerArrowDefs +
		`<path d="M10,50 L90,50" fill="none" stroke="#000000" stroke-width="2" marker-end="url(#arrow)"/></svg>`
	h.load("markerinline", html)
	img := h.rasterize("markerinline")
	count, _, _, maxX, _ := svgTestPixels(img, markerRed)
	if count < 100 || maxX < 100 {
		t.Fatalf("inline SVG marker painted %d red pixels, max x %d; want an arrowhead at the line end", count, maxX)
	}
}

func TestBrowserHeadlessSVGFileMarker(t *testing.T) {
	icon := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		markerArrowDefs +
		`<path d="M10,50 L90,50" fill="none" stroke="#000000" stroke-width="2" marker-end="url(#arrow)"/></svg>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/icon.svg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(icon))
	}))
	defer srv.Close()
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}</style><img src="/icon.svg" width="100" height="100">`
	h.loadAt("markerfile", html, srv.URL+"/page.html")
	img := h.rasterize("markerfile")
	count, _, _, maxX, _ := svgTestPixels(img, markerRed)
	if count < 100 || maxX < 100 {
		t.Fatalf("SVG file marker painted %d red pixels, max x %d; want an arrowhead at the line end", count, maxX)
	}
}

func TestBrowserHeadlessCSSBackgroundSVGMarker(t *testing.T) {
	icon := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		markerArrowDefs +
		`<path d="M10,50 L90,50" fill="none" stroke="#000000" stroke-width="2" marker-end="url(#arrow)"/></svg>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/icon.svg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(icon))
	}))
	defer srv.Close()
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}.pic{width:100px;height:100px;background-image:url('/icon.svg');` +
		`background-size:100px 100px;background-repeat:no-repeat}</style><div class="pic"></div>`
	h.loadAt("markerbackground", html, srv.URL+"/page.html")
	img := h.rasterize("markerbackground")
	count, _, _, maxX, _ := svgTestPixels(img, markerRed)
	if count < 100 || maxX < 100 {
		t.Fatalf("CSS background SVG marker painted %d red pixels, max x %d; want an arrowhead at the line end", count, maxX)
	}
}

func TestBrowserHeadlessExternalSpriteMarker(t *testing.T) {
	sprite := `<svg xmlns="http://www.w3.org/2000/svg"><symbol id="arrowline" viewBox="0 0 100 100">` +
		markerArrowDefs +
		`<path d="M10,50 L90,50" fill="none" stroke="#000000" stroke-width="2" marker-end="url(#arrow)"/></symbol></svg>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sprite.svg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(sprite))
	}))
	defer srv.Close()
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}</style>` +
		`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<use href="/sprite.svg#arrowline"/></svg>`
	h.loadAt("markersprite", html, srv.URL+"/page.html")
	img := h.rasterize("markersprite")
	count, _, _, maxX, _ := svgTestPixels(img, markerRed)
	if count < 100 || maxX < 100 {
		t.Fatalf("sprite marker painted %d red pixels, max x %d; want an arrowhead at the line end", count, maxX)
	}
}
