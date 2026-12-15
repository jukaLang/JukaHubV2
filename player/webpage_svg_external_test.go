package main

// webpage_svg_external_test.go — headless render tests for external SVG
// sprite sheets referenced by <use href="sprite.svg#id">. The sprite is served
// by a local HTTP test server so the whole parser -> image pass -> raster path
// runs offline.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestBrowserHeadlessExternalSVGSpriteUse(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/icons.svg" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		w.Header().Set("Content-Type", "image/svg+xml")
		fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg">`+
			`<symbol id="badge" viewBox="0 0 24 24">`+
			`<rect x="2" y="2" width="20" height="20" fill="currentColor"/>`+
			`</symbol></svg>`)
	}))
	defer srv.Close()

	html := `<style>body{margin:0}</style>` +
		`<svg xmlns="http://www.w3.org/2000/svg" width="96" height="96" viewBox="0 0 24 24" style="color:#cc0000">` +
		`<use href="icons.svg#badge"/></svg>`
	h := newHeadlessBrowser(t)
	h.loadAt("svgsprite", html, srv.URL+"/page")
	img := h.rasterize("svgsprite")
	if hits.Load() == 0 {
		t.Fatalf("external sprite /icons.svg was never fetched")
	}
	red := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.NRGBAAt(x, y)
			if c.R > 150 && c.G < 90 && c.B < 90 {
				red++
			}
		}
	}
	if red < 400 {
		t.Fatalf("external <use href=icons.svg#badge> painted %d red pixels, want at least 400", red)
	}
}

func TestBrowserHeadlessExternalSVGSpritesSameSymbolID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		switch r.URL.Path {
		case "/a.svg":
			fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg">`+
				`<symbol id="mark" viewBox="0 0 24 24">`+
				`<rect x="2" y="2" width="20" height="20" fill="#cc0000"/></symbol></svg>`)
		case "/b.svg":
			fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg">`+
				`<symbol id="mark" viewBox="0 0 24 24">`+
				`<rect x="2" y="2" width="20" height="20" fill="#0000cc"/></symbol></svg>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	html := `<style>body{margin:0}</style>` +
		`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="72" height="72" viewBox="0 0 24 24">` +
		`<use href="/a.svg#mark"/></svg>` +
		`<svg xmlns="http://www.w3.org/2000/svg" width="72" height="72" viewBox="0 0 24 24">` +
		`<use xlink:href="/b.svg#mark"/></svg>`
	h := newHeadlessBrowser(t)
	h.loadAt("svgspriteids", html, srv.URL+"/")
	img := h.rasterize("svgspriteids")
	red, blue := 0, 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.NRGBAAt(x, y)
			if c.R > 150 && c.G < 90 && c.B < 90 {
				red++
			}
			if c.B > 150 && c.R < 90 && c.G < 90 {
				blue++
			}
		}
	}
	if red < 300 || blue < 300 {
		t.Fatalf("same-id external sprites painted red=%d blue=%d, want at least 300 each", red, blue)
	}
}
