package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// TestWebLazyOffScreenNotFetched proves an <img loading="lazy"> that is below
// the fold is not requested during the initial image pass and is not requested
// when the page is painted at the top (it is clipped out of the viewport), so
// it costs no bandwidth until the reader actually scrolls to it.
func TestWebLazyOffScreenNotFetched(t *testing.T) {
	var lazyReqs atomic.Int32
	picture := pngBytes(t, 4, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			// Push the lazy image far down the page.
			fmt.Fprint(w, `<html><body>`)
			for i := 0; i < 60; i++ {
				fmt.Fprint(w, `<p>line of text to push the picture below the fold</p>`)
			}
			fmt.Fprint(w, `<img src="/lazy.png" loading="lazy" width="8" height="8" alt="lazy"></body></html>`)
		case "/lazy.png":
			lazyReqs.Add(1)
			w.Header().Set("Content-Type", "image/png")
			w.Write(picture)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	h := newHeadlessBrowser(t)
	html := `<html><body>`
	for i := 0; i < 60; i++ {
		html += `<p>line of text to push the picture below the fold</p>`
	}
	html += fmt.Sprintf(`<img src="%s/lazy.png" loading="lazy" width="8" height="8" alt="lazy"></body></html>`, srv.URL)

	doc, layout := h.load("lazy-offscreen", html)
	if layout == nil {
		t.Fatal("no layout")
	}

	// Give any (unexpected) async fetch a moment to land.
	time.Sleep(200 * time.Millisecond)
	if got := lazyReqs.Load(); got != 0 {
		t.Fatalf("off-screen lazy image fetched %d times before scrolling, want 0", got)
	}

	// The lazy image must be present in the layout (space reserved) but its
	// bytes must not have been fetched.
	foundImg := false
	for _, im := range layout.Images {
		if im.Key == srv.URL+"/lazy.png" {
			foundImg = true
		}
	}
	if !foundImg {
		t.Fatal("lazy image did not reserve a box in the layout")
	}
	doc.imageMu.Lock()
	_, have := doc.Images[srv.URL+"/lazy.png"]
	doc.imageMu.Unlock()
	if have {
		t.Fatal("off-screen lazy image bytes present without a fetch")
	}
	_ = doc
}

// TestWebLazyEntersViewportOnScroll proves a lazy image is fetched only when
// it is painted, i.e. when the reader scrolls it into the viewport.
func TestWebLazyEntersViewportOnScroll(t *testing.T) {
	var lazyReqs atomic.Int32
	picture := pngBytes(t, 4, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<html><body>`)
			for i := 0; i < 40; i++ {
				fmt.Fprint(w, `<p>line of text to push the picture down</p>`)
			}
			fmt.Fprint(w, `<img src="/lazy.png" loading="lazy" width="8" height="8" alt="lazy"></body></html>`)
		case "/lazy.png":
			lazyReqs.Add(1)
			w.Header().Set("Content-Type", "image/png")
			w.Write(picture)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	h := newHeadlessBrowser(t)
	html := `<html><body>`
	for i := 0; i < 40; i++ {
		html += `<p>line of text to push the picture down</p>`
	}
	html += fmt.Sprintf(`<img src="%s/lazy.png" loading="lazy" width="8" height="8" alt="lazy"></body></html>`, srv.URL)

	doc, layout := h.load("lazy-enter", html)
	if layout == nil {
		t.Fatal("no layout")
	}

	// Paint at the top: image is below the fold, so not fetched.
	h.paintPage(doc, layout, 0)
	time.Sleep(200 * time.Millisecond)
	if got := lazyReqs.Load(); got != 0 {
		t.Fatalf("lazy image fetched %d times while off-screen at top, want 0", got)
	}

	// Scroll down far enough to bring it into view and repaint.
	// Find the image's row offset.
	imgRow := int32(0)
	found := false
	for _, im := range layout.Images {
		if im.Key == srv.URL+"/lazy.png" {
			imgRow = im.Rect.Y / layout.RowH
			found = true
		}
	}
	if !found {
		t.Fatal("lazy image not in layout")
	}
	startRow := int(imgRow)
	if startRow < 0 {
		startRow = 0
	}
	h.paintPage(doc, layout, startRow)
	// Wait for the async fetch triggered by paint.
	deadline := time.Now().Add(3 * time.Second)
	for {
		if lazyReqs.Load() >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("lazy image not fetched after scrolling into view (reqs=%d)", lazyReqs.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
}
