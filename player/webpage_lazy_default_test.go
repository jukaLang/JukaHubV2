package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// TestWebUnmarkedOffScreenImageWaitsForScroll proves the default is lazy too:
// an <img> with no loading attribute that sits below the first screen is not
// requested by the initial image pass, and is fetched when the reader scrolls
// it into view.
func TestWebUnmarkedOffScreenImageWaitsForScroll(t *testing.T) {
	var reqs atomic.Int32
	picture := pngBytes(t, 4, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/below.png":
			reqs.Add(1)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(picture)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	h := newHeadlessBrowser(t)
	html := `<html><body>`
	for i := 0; i < 60; i++ {
		html += `<p>A line of text that pushes the picture below the first screen.</p>`
	}
	html += fmt.Sprintf(`<img src="%s/below.png" width="8" height="8" alt="below"></body></html>`, srv.URL)

	doc, layout := h.load("unmarked-offscreen", html)
	if layout == nil {
		t.Fatal("no layout")
	}
	time.Sleep(200 * time.Millisecond)
	if got := reqs.Load(); got != 0 {
		t.Fatalf("below-screen image fetched %d times by the initial pass, want 0", got)
	}

	imgRow, found := -1, false
	key := srv.URL + "/below.png"
	for _, im := range layout.Images {
		if im.Key == key {
			imgRow, found = int(im.Rect.Y/layout.RowH), true
		}
	}
	if !found {
		t.Fatal("below-screen image did not reserve a layout box")
	}
	// Painting the top of the page must not start it either.
	h.paintPage(doc, layout, 0)
	time.Sleep(200 * time.Millisecond)
	if got := reqs.Load(); got != 0 {
		t.Fatalf("image fetched %d times while painted off screen, want 0", got)
	}

	if imgRow < 0 {
		imgRow = 0
	}
	h.paintPage(doc, layout, imgRow)
	deadline := time.Now().Add(3 * time.Second)
	for {
		if reqs.Load() >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("below-screen image was not fetched after scrolling into view")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestWebEagerOffScreenImageFetched proves loading="eager" is honoured even
// when the picture is below the first screen.
func TestWebEagerOffScreenImageFetched(t *testing.T) {
	var reqs atomic.Int32
	picture := pngBytes(t, 4, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/eager.png" {
			reqs.Add(1)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(picture)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	h := newHeadlessBrowser(t)
	html := `<html><body>`
	for i := 0; i < 60; i++ {
		html += `<p>A line of text that pushes the picture below the first screen.</p>`
	}
	html += fmt.Sprintf(`<img src="%s/eager.png" loading="eager" width="8" height="8" alt="eager"></body></html>`, srv.URL)

	doc, _ := h.load("eager-offscreen", html)
	if got := reqs.Load(); got != 1 {
		t.Fatalf("loading=eager image fetched %d times by the initial pass, want 1", got)
	}
	doc.imageMu.Lock()
	_, have := doc.Images[srv.URL+"/eager.png"]
	doc.imageMu.Unlock()
	if !have {
		t.Fatal("loading=eager image bytes were not stored")
	}
}
