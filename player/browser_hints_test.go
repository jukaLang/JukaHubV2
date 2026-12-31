package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

// TestBrowserLinkHintsWarmPreconnectAndPreload proves a head hint opens the
// connection and fetches a preloaded picture before the page's image pass.
func TestBrowserLinkHintsWarmPreconnectAndPreload(t *testing.T) {
	var heads, images atomic.Int32
	picture := pngBytes(t, 4, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			if r.Method == http.MethodHead {
				heads.Add(1)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html><body>page</body></html>"))
		case "/hero.png":
			images.Add(1)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(picture)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	html := fmt.Sprintf(`<html><head>`+
		`<link rel="preconnect" href="%s">`+
		`<link rel="preload" as="image" href="/hero.png">`+
		`</head><body>page</body></html>`, srv.URL)
	base, err := url.Parse(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	hints := browserScanLinkHints(html, base)
	if len(hints) != 2 {
		t.Fatalf("scanned %d hints, want 2: %+v", len(hints), hints)
	}
	if !browserPreloadImageSet(hints)[srv.URL+"/hero.png"] {
		t.Fatalf("preload image not recorded: %+v", hints)
	}
	browserStartLinkHints(context.Background(), base, hints)

	deadline := time.Now().Add(4 * time.Second)
	for {
		if heads.Load() >= 1 && images.Load() >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("hints did not warm: heads=%d images=%d", heads.Load(), images.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestBrowserPreconnectDoesNotDowngrade proves an HTTPS page cannot make the
// reader open an unencrypted connection from a hint.
func TestBrowserPreconnectDoesNotDowngrade(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	pageURL, _ := url.Parse("https://example.test/")
	browserStartLinkHints(context.Background(), pageURL, []browserLinkHint{{rel: "preconnect", url: srv.URL}})
	time.Sleep(300 * time.Millisecond)
	if got := requests.Load(); got != 0 {
		t.Fatalf("an HTTPS page preconnected to %s over HTTP (%d requests)", srv.URL, got)
	}
}

// TestBrowserLinkHintsSkipUnsupported proves only the hint kinds the reader
// can use are returned, and relative addresses resolve against the page.
func TestBrowserLinkHintsSkipUnsupported(t *testing.T) {
	base, _ := url.Parse("https://example.test/section/page.html")
	html := `<html><head>` +
		`<link rel="dns-prefetch" href="//cdn.example.test">` +
		`<link rel="preload" as="script" href="/app.js">` +
		`<link rel="modulepreload" href="/mod.js">` +
		`<link rel="preload" as="audio" href="/sound.mp3">` +
		`<link rel="preload" as="image" href="/print.png" media="print">` +
		`<link rel="preload" as="style" href="/site.css">` +
		`<link rel="preload" as="image" href="/a.png" imagesrcset="/small.png 320w, /large.png 1280w">` +
		`<script>var s = '<link rel="preconnect" href="https://evil.test">';</script>` +
		`</head></html>`
	hints := browserScanLinkHints(html, base)
	var dns, css, img, script, module string
	for _, h := range hints {
		switch {
		case h.rel == "dns-prefetch":
			dns = h.url
		case h.rel == "preload" && h.as == "style":
			css = h.url
		case h.rel == "preload" && h.as == "image":
			img = h.url
		case h.rel == "preload" && h.as == "script":
			script = h.url
		case h.rel == "modulepreload":
			module = h.url
		case h.rel == "preload" && h.as == "audio":
			t.Fatalf("unsupported audio preload was returned: %+v", h)
		case h.rel == "preconnect":
			t.Fatalf("a link inside a script string was treated as a hint: %+v", h)
		}
	}
	if dns != "https://cdn.example.test" {
		t.Fatalf("dns-prefetch = %q", dns)
	}
	if css != "https://example.test/site.css" {
		t.Fatalf("style preload = %q", css)
	}
	if img != "https://example.test/large.png" {
		t.Fatalf("image preload with imagesrcset = %q", img)
	}
	if script != "https://example.test/app.js" {
		t.Fatalf("script preload = %q", script)
	}
	if module != "https://example.test/mod.js" {
		t.Fatalf("modulepreload = %q", module)
	}
}
