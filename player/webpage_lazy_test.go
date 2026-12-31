package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestWebLazyImageNotFetchedInitially(t *testing.T) {
	var eagerReqs, lazyReqs atomic.Int32
	picture := pngBytes(t, 2, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<html><body>`+
				`<img src="/eager.png" alt="eager">`+
				`<img src="/lazy.png" loading="lazy" alt="lazy">`+
				`</body></html>`)
		case "/eager.png":
			eagerReqs.Add(1)
			w.Header().Set("Content-Type", "image/png")
			w.Write(picture)
		case "/lazy.png":
			lazyReqs.Add(1)
			w.Header().Set("Content-Type", "image/png")
			w.Write(picture)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	doc := parseWebPage(`<html><body>`+
		`<img src="`+srv.URL+`/eager.png" alt="eager">`+
		`<img src="`+srv.URL+`/lazy.png" loading="lazy" alt="lazy">`+
		`</body></html>`, "", srv.URL+"/")

	// Confirm the parser recorded the lazy flag.
	lazyCount := 0
	for _, b := range doc.Blocks {
		if b.Image && b.ImageLazy {
			lazyCount++
		}
	}
	if lazyCount != 1 {
		t.Fatalf("expected 1 lazy image block, got %d", lazyCount)
	}

	fetchWebImages(doc)

	if eagerReqs.Load() != 1 {
		t.Fatalf("eager image fetched %d times, want 1", eagerReqs.Load())
	}
	if lazyReqs.Load() != 0 {
		t.Fatalf("lazy image fetched %d times during initial pass, want 0", lazyReqs.Load())
	}

	// On-demand fetch when it scrolls into view.
	lazyKey := srv.URL + "/lazy.png"
	doc.fetchLazyImage(lazyKey)

	deadline := time.Now().Add(3 * time.Second)
	for {
		doc.imageMu.Lock()
		_, have := doc.Images[lazyKey]
		doc.imageMu.Unlock()
		if have {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("lazy image did not arrive after fetchLazyImage")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if lazyReqs.Load() != 1 {
		t.Fatalf("lazy image fetched %d times after on-demand trigger, want 1", lazyReqs.Load())
	}
}
