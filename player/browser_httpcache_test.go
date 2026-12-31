package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// TestBrowserHTTPCacheRevalidatesWithETag proves a stale picture is not
// downloaded again when the server says 304, and that the cached bytes are
// returned.
func TestBrowserHTTPCacheRevalidatesWithETag(t *testing.T) {
	browserHTTPCacheClear()
	defer browserHTTPCacheClear()
	var requests, conditional atomic.Int32
	picture := pngBytes(t, 4, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("If-None-Match") == `"v1"` {
			conditional.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Cache-Control", "max-age=0")
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(picture)
	}))
	defer srv.Close()

	address := srv.URL + "/pic.png"
	page := srv.URL + "/"
	first := fetchWebImageBytes(context.Background(), page, address, 1<<20)
	second := fetchWebImageBytes(context.Background(), page, address, 1<<20)
	if len(first) != len(picture) || len(second) != len(picture) {
		t.Fatalf("cached picture not returned: first=%d second=%d want=%d", len(first), len(second), len(picture))
	}
	if got := requests.Load(); got != 2 {
		t.Fatalf("server saw %d requests, want 2 (one fetch, one revalidation)", got)
	}
	if got := conditional.Load(); got != 1 {
		t.Fatalf("server saw %d conditional requests, want 1", got)
	}
}

// TestBrowserHTTPCacheServesFreshResponse proves Cache-Control max-age is
// obeyed: a fresh entry makes no request at all.
func TestBrowserHTTPCacheServesFreshResponse(t *testing.T) {
	browserHTTPCacheClear()
	defer browserHTTPCacheClear()
	var requests atomic.Int32
	picture := pngBytes(t, 4, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Cache-Control", "max-age=300")
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(picture)
	}))
	defer srv.Close()

	address := srv.URL + "/fresh.png"
	_ = fetchWebImageBytes(context.Background(), srv.URL+"/", address, 1<<20)
	_ = fetchWebImageBytes(context.Background(), srv.URL+"/", address, 1<<20)
	if got := requests.Load(); got != 1 {
		t.Fatalf("server saw %d requests, want 1", got)
	}
}

// TestBrowserHTTPCacheBypassedOnReload proves a fresh load (Reload) asks the
// server again and does not send validators from the old entry.
func TestBrowserHTTPCacheBypassedOnReload(t *testing.T) {
	browserHTTPCacheClear()
	defer browserHTTPCacheClear()
	var requests, conditional atomic.Int32
	picture := pngBytes(t, 4, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("If-None-Match") != "" || r.Header.Get("If-Modified-Since") != "" {
			conditional.Add(1)
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Cache-Control", "max-age=300")
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(picture)
	}))
	defer srv.Close()

	address := srv.URL + "/reload.png"
	_ = fetchWebImageBytes(context.Background(), srv.URL+"/", address, 1<<20)
	reload := webWithLoadCaches(context.Background(), true)
	_ = fetchWebImageBytes(reload, srv.URL+"/", address, 1<<20)
	if got := requests.Load(); got != 2 {
		t.Fatalf("server saw %d requests, want 2", got)
	}
	if got := conditional.Load(); got != 0 {
		t.Fatalf("Reload sent %d conditional requests, want 0", got)
	}
}

// TestBrowserHTTPCacheRevalidatesStylesheet covers the same rule for a style
// sheet: a 304 reuses the CSS.
func TestBrowserHTTPCacheRevalidatesStylesheet(t *testing.T) {
	browserHTTPCacheClear()
	defer browserHTTPCacheClear()
	var requests, conditional atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("If-None-Match") == `"css1"` {
			conditional.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"css1"`)
		w.Header().Set("Cache-Control", "max-age=0")
		w.Header().Set("Content-Type", "text/css")
		_, _ = w.Write([]byte("body { color: #123456 }"))
	}))
	defer srv.Close()

	page := srv.URL + "/"
	first := fetchWebStylesheet(page, srv.URL+"/site.css")
	second := fetchWebStylesheet(page, srv.URL+"/site.css")
	if first == "" || second == "" || first != second {
		t.Fatalf("cached sheet not returned: first=%q second=%q", first, second)
	}
	if got := requests.Load(); got != 2 {
		t.Fatalf("server saw %d requests, want 2", got)
	}
	if got := conditional.Load(); got != 1 {
		t.Fatalf("server saw %d conditional requests, want 1", got)
	}
}
