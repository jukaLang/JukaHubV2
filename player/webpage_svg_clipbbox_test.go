package main

// webpage_svg_clipbbox_test.go — offline pixel tests for
// clipPathUnits="objectBoundingBox" in inline SVG, SVG files, CSS backgrounds
// and external sprite sheets.

import (
	"image/color"
	"net/http"
	"net/http/httptest"
	"testing"
)

func clipBoxRed(c color.NRGBA) bool { return c.A > 180 && c.R > 200 && c.G < 80 && c.B < 80 }

const clipBoxSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
	`<defs><clipPath id="half" clipPathUnits="objectBoundingBox">` +
	`<rect x="0" y="0" width="0.5" height="1"/></clipPath></defs>` +
	`<rect x="20" y="20" width="60" height="60" fill="#ff0000" clip-path="url(#half)"/></svg>`

func TestWebSVGClipPathObjectBoundingBox(t *testing.T) {
	img := svgTestRender(t, clipBoxSVG)
	count, minX, minY, maxX, maxY := svgTestPixels(img, clipBoxRed)
	// The 60x60 rect is clipped to its left half: 30x60 CSS, 60x120 raster.
	if count < 5000 || count > 9000 {
		t.Fatalf("objectBoundingBox clip painted %d red pixels, want about 7200", count)
	}
	if minX < 35 || minX > 45 || maxX < 95 || maxX > 108 || minY < 35 || maxY > 165 {
		t.Fatalf("clipped bounds (%d,%d)-(%d,%d), want the left half of the rect", minX, minY, maxX, maxY)
	}
}

func TestWebSVGClipPathObjectBoundingBoxTransform(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<defs><clipPath id="right" clipPathUnits="objectBoundingBox" transform="translate(0.5 0)">` +
		`<rect width="0.5" height="1"/></clipPath></defs>` +
		`<rect x="20" y="20" width="60" height="60" fill="#ff0000" clip-path="url(#right)"/></svg>`
	img := svgTestRender(t, markup)
	count, minX, minY, maxX, maxY := svgTestPixels(img, clipBoxRed)
	if count < 5000 || count > 9000 {
		t.Fatalf("translated objectBoundingBox clip painted %d red pixels, want about 7200", count)
	}
	if minX < 95 || maxX < 155 || minY < 35 || maxY > 165 {
		t.Fatalf("translated clip bounds (%d,%d)-(%d,%d), want the right half of the rect", minX, minY, maxX, maxY)
	}
}

func TestWebSVGClipPathObjectBoundingBoxGroup(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<defs><clipPath id="half" clipPathUnits="objectBoundingBox">` +
		`<rect width="0.5" height="1"/></clipPath></defs>` +
		`<g clip-path="url(#half)">` +
		`<rect x="20" y="20" width="30" height="60" fill="#ff0000"/>` +
		`<rect x="70" y="20" width="30" height="60" fill="#ff0000"/></g></svg>`
	img := svgTestRender(t, markup)
	count, minX, minY, maxX, maxY := svgTestPixels(img, clipBoxRed)
	// The group box spans x=20..100; its left half is x=20..60, so only the
	// left rect (x=20..50) survives.
	if count < 5000 || count > 9000 {
		t.Fatalf("group objectBoundingBox clip painted %d red pixels, want about 7200", count)
	}
	if minX < 35 || minX > 45 || maxX < 95 || maxX > 108 || minY < 35 || maxY > 165 {
		t.Fatalf("group clip bounds (%d,%d)-(%d,%d), want only the left rect", minX, minY, maxX, maxY)
	}
}

func TestBrowserHeadlessInlineSVGClipPathObjectBoundingBox(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}</style>` + clipBoxSVG
	_, layout := h.load("clipboxinline", html)
	img := h.rasterize("clipboxinline")
	count, minX, _, maxX, _ := svgTestPixels(img, clipBoxRed)
	scale := webCssPixelScale(layout)
	if count < 1000 {
		t.Fatalf("inline objectBoundingBox clip painted %d red pixels, want the left half", count)
	}
	if w := float64(maxX - minX + 1); w > 45*scale {
		t.Fatalf("inline clipped width %.1f, want about 30 CSS px (scale %.2f); the element was not clipped", w, scale)
	}
}

func TestBrowserHeadlessSVGFileClipPathObjectBoundingBox(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/icon.svg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(clipBoxSVG))
	}))
	defer srv.Close()
	h := newHeadlessBrowser(t)
	_, layout := h.loadAt("clipboxfile", `<style>body{margin:0}</style><img src="/icon.svg" width="100" height="100">`, srv.URL+"/page.html")
	img := h.rasterize("clipboxfile")
	count, minX, _, maxX, _ := svgTestPixels(img, clipBoxRed)
	scale := webCssPixelScale(layout)
	if count < 1000 {
		t.Fatalf("SVG file objectBoundingBox clip painted %d red pixels, want the left half", count)
	}
	if w := float64(maxX - minX + 1); w > 45*scale {
		t.Fatalf("SVG file clipped width %.1f, want about 30 CSS px (scale %.2f); the element was not clipped", w, scale)
	}
}

func TestBrowserHeadlessCSSBackgroundSVGClipPathObjectBoundingBox(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/icon.svg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(clipBoxSVG))
	}))
	defer srv.Close()
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}.pic{width:100px;height:100px;background-image:url('/icon.svg');` +
		`background-size:100px 100px;background-repeat:no-repeat}</style><div class="pic"></div>`
	_, layout := h.loadAt("clipboxbackground", html, srv.URL+"/page.html")
	img := h.rasterize("clipboxbackground")
	count, minX, _, maxX, _ := svgTestPixels(img, clipBoxRed)
	scale := webCssPixelScale(layout)
	if count < 1000 {
		t.Fatalf("CSS background objectBoundingBox clip painted %d red pixels, want the left half", count)
	}
	if w := float64(maxX - minX + 1); w > 45*scale {
		t.Fatalf("CSS background clipped width %.1f, want about 30 CSS px (scale %.2f); the element was not clipped", w, scale)
	}
}

func TestBrowserHeadlessExternalSpriteClipPathObjectBoundingBox(t *testing.T) {
	sprite := `<svg xmlns="http://www.w3.org/2000/svg"><symbol id="half" viewBox="0 0 100 100">` +
		`<defs><clipPath id="halfclip" clipPathUnits="objectBoundingBox">` +
		`<rect width="0.5" height="1"/></clipPath></defs>` +
		`<rect x="20" y="20" width="60" height="60" fill="#ff0000" clip-path="url(#halfclip)"/></symbol></svg>`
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
		`<use href="/sprite.svg#half"/></svg>`
	_, layout := h.loadAt("clipboxsprite", html, srv.URL+"/page.html")
	img := h.rasterize("clipboxsprite")
	count, minX, _, maxX, _ := svgTestPixels(img, clipBoxRed)
	scale := webCssPixelScale(layout)
	if count < 1000 {
		t.Fatalf("sprite objectBoundingBox clip painted %d red pixels, want the left half", count)
	}
	if w := float64(maxX - minX + 1); w > 45*scale {
		t.Fatalf("sprite clipped width %.1f, want about 30 CSS px (scale %.2f); the element was not clipped", w, scale)
	}
}
