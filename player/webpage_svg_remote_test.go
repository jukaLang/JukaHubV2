package main

// webpage_svg_remote_test.go — offline tests for remote SVG <image> loading:
// a relative URL in an inline SVG, an SVG file with its own relative picture,
// a picture inside an external sprite sheet, and a remote SVG image.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func svgRemotePNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test picture: %v", err)
	}
	return buf.Bytes()
}

func svgRemotePixels(t *testing.T, img *image.NRGBA, want color.NRGBA) (count int, minX, minY, maxX, maxY int32) {
	t.Helper()
	minX, minY = 1<<30, 1<<30
	maxX, maxY = -1, -1
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.NRGBAAt(x, y)
			if absInt(int(c.R)-int(want.R)) > 60 || absInt(int(c.G)-int(want.G)) > 60 ||
				absInt(int(c.B)-int(want.B)) > 60 || c.A < 180 {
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
	return count, minX, minY, maxX, maxY
}

func TestBrowserHeadlessSVGRemoteImage(t *testing.T) {
	pic := svgRemotePNG(t, 40, 20, color.NRGBA{R: 255, A: 255})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/pic.png" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pic)
	}))
	defer srv.Close()
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}</style>` +
		`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<image href="pic.png" x="0" y="0" width="100" height="100" preserveAspectRatio="xMidYMid meet"/></svg>`
	_, layout := h.loadAt("svgremote", html, srv.URL+"/page.html")
	img := h.rasterize("svgremote")
	side := float64(int32(math.Round(100 * webCssPixelScale(layout))))
	count, minX, minY, maxX, maxY := svgRemotePixels(t, img, color.NRGBA{R: 255, A: 255})
	ratio := float64(count) / (side * side)
	// A 40x20 picture in a 100x100 meet box is 100x50: half the box.
	if ratio < 0.35 || ratio > 0.65 {
		t.Fatalf("remote SVG image painted %.2f of the box (count=%d side=%.1f), want about 0.50", ratio, count, side)
	}
	w := float64(maxX - minX + 1)
	hgt := float64(maxY - minY + 1)
	if w < side*0.85 || w > side*1.15 || hgt < side*0.35 || hgt > side*0.65 {
		t.Fatalf("remote SVG image bounds %.1fx%.1f, want about %.1fx%.1f", w, hgt, side, side/2)
	}
}

func TestBrowserHeadlessSVGRemoteImageAbsolute(t *testing.T) {
	pic := svgRemotePNG(t, 20, 20, color.NRGBA{R: 255, A: 255})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/pic.png" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pic)
	}))
	defer srv.Close()
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}</style>` +
		`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<image href="` + srv.URL + `/pic.png" x="0" y="0" width="100" height="100"/></svg>`
	_, layout := h.loadAt("svgremoteabs", html, srv.URL+"/page.html")
	img := h.rasterize("svgremoteabs")
	side := float64(int32(math.Round(100 * webCssPixelScale(layout))))
	count, _, _, _, _ := svgRemotePixels(t, img, color.NRGBA{R: 255, A: 255})
	ratio := float64(count) / (side * side)
	if ratio < 0.90 {
		t.Fatalf("absolute remote SVG image painted %.2f of the box (count=%d side=%.1f), want about 1.0", ratio, count, side)
	}
}

func TestBrowserHeadlessSVGFileRemoteImage(t *testing.T) {
	pic := svgRemotePNG(t, 20, 20, color.NRGBA{B: 255, A: 255})
	icon := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="100" height="100" viewBox="0 0 100 100">` +
		`<image xlink:href="pic.png" x="10" y="10" width="80" height="80"/></svg>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/assets/pic.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pic)
		case "/assets/icon.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(icon))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}</style><img src="/assets/icon.svg" width="100" height="100">`
	_, layout := h.loadAt("svgfileremote", html, srv.URL+"/page.html")
	img := h.rasterize("svgfileremote")
	side := float64(int32(math.Round(100 * webCssPixelScale(layout))))
	count, minX, minY, maxX, maxY := svgRemotePixels(t, img, color.NRGBA{B: 255, A: 255})
	ratio := float64(count) / (side * side)
	// The picture fills 80 of the 100-unit SVG: (80/100)^2 = 0.64.
	if ratio < 0.45 || ratio > 0.80 {
		t.Fatalf("SVG file remote image painted %.2f of the box (count=%d side=%.1f), want about 0.64", ratio, count, side)
	}
	w := float64(maxX - minX + 1)
	hgt := float64(maxY - minY + 1)
	if w < side*0.65 || w > side*0.95 || hgt < side*0.65 || hgt > side*0.95 {
		t.Fatalf("SVG file remote image bounds %.1fx%.1f, want about %.1fx%.1f", w, hgt, side*0.8, side*0.8)
	}
}

func TestBrowserHeadlessSVGRemoteImageInSprite(t *testing.T) {
	pic := svgRemotePNG(t, 20, 20, color.NRGBA{G: 255, A: 255})
	sprite := `<svg xmlns="http://www.w3.org/2000/svg"><symbol id="pic" viewBox="0 0 100 100">` +
		`<image href="pic.png" x="20" y="20" width="60" height="60"/></symbol></svg>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/assets/pic.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pic)
		case "/assets/sprite.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(sprite))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}</style>` +
		`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<use href="/assets/sprite.svg#pic"/></svg>`
	_, layout := h.loadAt("svgspriteimage", html, srv.URL+"/page.html")
	img := h.rasterize("svgspriteimage")
	side := float64(int32(math.Round(100 * webCssPixelScale(layout))))
	count, minX, minY, maxX, maxY := svgRemotePixels(t, img, color.NRGBA{G: 255, A: 255})
	ratio := float64(count) / (side * side)
	// The sprite's picture fills 60 of the 100-unit symbol: (60/100)^2 = 0.36.
	if ratio < 0.20 || ratio > 0.55 {
		t.Fatalf("sprite remote image painted %.2f of the box (count=%d side=%.1f), want about 0.36", ratio, count, side)
	}
	w := float64(maxX - minX + 1)
	hgt := float64(maxY - minY + 1)
	if w < side*0.45 || w > side*0.80 || hgt < side*0.45 || hgt > side*0.80 {
		t.Fatalf("sprite remote image bounds %.1fx%.1f, want about %.1fx%.1f", w, hgt, side*0.6, side*0.6)
	}
}

func TestBrowserHeadlessSVGRemoteSVGImage(t *testing.T) {
	logo := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<rect width="100" height="100" fill="#ff0000"/></svg>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/logo.svg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(logo))
	}))
	defer srv.Close()
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}</style>` +
		`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">` +
		`<image href="logo.svg" x="0" y="0" width="100" height="100"/></svg>`
	_, layout := h.loadAt("svgremoteimage", html, srv.URL+"/page.html")
	img := h.rasterize("svgremoteimage")
	side := float64(int32(math.Round(100 * webCssPixelScale(layout))))
	count, _, _, _, _ := svgRemotePixels(t, img, color.NRGBA{R: 255, A: 255})
	ratio := float64(count) / (side * side)
	if ratio < 0.70 {
		t.Fatalf("remote SVG image painted %.2f of the box (count=%d side=%.1f), want about 1.0", ratio, count, side)
	}
}
