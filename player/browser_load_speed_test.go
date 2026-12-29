package main

// browser_load_speed_test.go covers the first-paint contract of a real load:
// the page as its server sent it is on screen before its scripts are waited
// for, the script pass is cut off at a hard cap instead of holding the load,
// and a page whose scripts change nothing visible is not parsed and drawn a
// second time.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestBrowsePaintsBeforeSlowScripts puts a page with a runaway script through
// the load. The heading must reach the reader while the pass is still running,
// and the load must end at the cap, not at the pass.
func TestBrowsePaintsBeforeSlowScripts(t *testing.T) {
	oldWait := browserScriptWait
	browserScriptWait = 200 * time.Millisecond
	defer func() { browserScriptWait = oldWait }()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<html><head><title>Slow scripts</title></head><body>`+
			`<h1>Server headline</h1><p>Readable body copy.</p>`+
			`<script>while (true) {}</script></body></html>`)
	}))
	defer srv.Close()

	start := time.Now()
	var first time.Duration
	page := browseWebPageResult(browserNavigation{URL: srv.URL + "/"}, webJSLoadGeneration(), func(p browserPage) {
		if first == 0 {
			first = time.Since(start)
		}
	})
	elapsed := time.Since(start)
	if first == 0 {
		t.Fatal("no page was published before the script pass")
	}
	if first > time.Second {
		t.Fatalf("the server page reached the reader after %v", first)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("the load waited %v for a script pass capped at %v", elapsed, browserScriptWait)
	}
	if page.Doc == nil || !strings.Contains(bigSiteText(page.Doc), "Server headline") {
		t.Fatalf("the page on screen lost its server content: %+v", page.Text)
	}
	// The pass itself must be over, not only off the critical path: a session
	// still spinning its runaway loop after the load returned would keep a core
	// busy for the rest of the budget.
	deadline := time.Now().Add(2 * time.Second)
	for {
		webJSRunning.Lock()
		running := len(webJSRunning.sessions)
		webJSRunning.Unlock()
		if running == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d script pass(es) still running after the capped load returned", running)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestBrowseStartsMarkupImagesBesideSlowSheets proves the raw markup's first
// pictures are fetched while a linked style sheet is still awaited, as a
// browser's preload scanner does, and fetched once.
func TestBrowseStartsMarkupImagesBesideSlowSheets(t *testing.T) {
	var imageRequests atomic.Int32
	imageRequested := make(chan struct{})
	var once sync.Once
	picture := pngBytes(t, 4, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = fmt.Fprint(w, `<html><head><title>Slow sheet</title>`+
				`<link rel="stylesheet" href="/slow.css"></head><body>`+
				`<h1>Headline</h1><img src="/hero.png" alt="Hero" width="320" height="200">`+
				`<p>Readable body copy.</p></body></html>`)
		case "/slow.css":
			// Without an early image start nothing asks for the picture until
			// this sheet returns; with it, the picture request frees the sheet.
			select {
			case <-imageRequested:
			case <-time.After(3 * time.Second):
			}
			w.Header().Set("Content-Type", "text/css")
			_, _ = fmt.Fprint(w, "body { font-family: sans-serif; }")
		case "/hero.png":
			imageRequests.Add(1)
			once.Do(func() { close(imageRequested) })
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(picture)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	start := time.Now()
	page := browseWebPageResult(browserNavigation{URL: srv.URL + "/"}, webJSLoadGeneration(), nil)
	elapsed := time.Since(start)
	if imageRequests.Load() == 0 {
		t.Fatal("the markup picture was not requested")
	}
	if elapsed > 2*time.Second {
		t.Fatalf("the picture waited for the slow style sheet: load took %v", elapsed)
	}
	if page.Doc == nil {
		t.Fatal("no page was parsed")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, ok := page.Doc.imageMeta(srv.URL + "/hero.png"); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the picture never reached the document")
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if got := imageRequests.Load(); got != 1 {
		t.Fatalf("the markup picture was fetched %d times, want 1", got)
	}
}

// TestBrowserMarkupScriptScan proves the raw markup scanner finds runnable
// scripts and script hints, and skips comments, non-JavaScript types,
// nomodule scripts and script string literals.
func TestBrowserMarkupScriptScan(t *testing.T) {
	base, _ := url.Parse("https://example.test/page")
	html := `<html><head>` +
		`<link rel="modulepreload" href="/mod.js">` +
		`<link rel="preload" as="script" href="/pre.js">` +
		`<link rel="preload" as="audio" href="/sound.mp3">` +
		`<!-- <script src="/comment.js"></script> -->` +
		`<script type="application/ld+json" src="/data.js"></script>` +
		`<script src="/nomodule.js" nomodule></script>` +
		`<script>var s = '<script src="/inside.js"></script>';</script>` +
		`</head><body><script src="/classic.js"></script>` +
		`<script type="module" src="/module.js"></script></body></html>`
	scripts := browserScanMarkupScripts(html, base)
	want := []browserMarkupScript{
		{url: "https://example.test/mod.js", module: true},
		{url: "https://example.test/pre.js", module: false},
		{url: "https://example.test/classic.js", module: false},
		{url: "https://example.test/module.js", module: true},
	}
	if len(scripts) != len(want) {
		t.Fatalf("scanned %d scripts, want %d: %+v", len(scripts), len(want), scripts)
	}
	for i := range want {
		if scripts[i] != want[i] {
			t.Fatalf("script %d = %+v, want %+v", i, scripts[i], want[i])
		}
	}
}

// TestBrowserPrefetchScriptsStopWithPass proves speculative script downloads
// stop when the script pass stops: queued scripts never start, and requests
// already on the wire are cancelled.
func TestBrowserPrefetchScriptsStopWithPass(t *testing.T) {
	var mu sync.Mutex
	started := map[string]bool{}
	var firstOnce sync.Once
	firstStarted := make(chan struct{})
	var canceled atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = fmt.Fprint(w, `<html><body>`+strings.Repeat(`<script src="/slow.js"></script>`, 0))
			return
		}
		mu.Lock()
		started[r.URL.Path] = true
		mu.Unlock()
		firstOnce.Do(func() { close(firstStarted) })
		select {
		case <-r.Context().Done():
			canceled.Add(1)
		case <-time.After(3 * time.Second):
		}
	}))
	defer srv.Close()

	var body strings.Builder
	body.WriteString(`<html><body>`)
	for i := 0; i < 12; i++ {
		fmt.Fprintf(&body, `<script src="/s%d.js"></script>`, i)
	}
	body.WriteString(`</body></html>`)
	base, _ := url.Parse(srv.URL + "/")
	gen := webJSLoadGeneration() + 101
	ctx := webWithLoadCachesFor(context.Background(), false, gen)
	browserPrefetchScripts(ctx, body.String(), base)
	select {
	case <-firstStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("no script prefetch started")
	}
	webJSStopGeneration(gen)
	defer webJSSetScriptCache(gen, nil)
	time.Sleep(250 * time.Millisecond)
	mu.Lock()
	got := len(started)
	mu.Unlock()
	if got > 6 {
		t.Fatalf("prefetch sent %d scripts, want at most the six connection slots", got)
	}
	if canceled.Load() == 0 {
		t.Fatal("speculative script requests were not cancelled when the pass stopped")
	}
}

// TestBrowserScriptPassRetriesFailedPrefetch proves a failed speculative
// prefetch does not stop the script pass from fetching the script again.
func TestBrowserScriptPassRetriesFailedPrefetch(t *testing.T) {
	var requests atomic.Int32
	firstDone := make(chan struct{})
	var firstOnce sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/app.js" {
			http.NotFound(w, r)
			return
		}
		n := requests.Add(1)
		w.Header().Set("Content-Type", "application/javascript")
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("try again"))
			firstOnce.Do(func() { close(firstDone) })
			return
		}
		_, _ = w.Write([]byte(`document.body.setAttribute("data-retried", "yes");`))
	}))
	defer srv.Close()

	base, _ := url.Parse(srv.URL + "/")
	html := `<html><body><h1>Retry</h1><script src="/app.js"></script></body></html>`
	gen := webJSLoadGeneration()
	ctx := webWithLoadCachesFor(context.Background(), false, gen)
	browserPrefetchScripts(ctx, html, base)
	defer webJSSetScriptCache(gen, nil)
	select {
	case <-firstDone:
	case <-time.After(3 * time.Second):
		t.Fatal("script prefetch did not reach the server")
	}
	res := webJSRunPageFor(html, base, gen, time.Now().Add(10*time.Second))
	if got := requests.Load(); got != 2 {
		t.Fatalf("server saw %d script requests, want 2 (one failed prefetch, one successful retry)", got)
	}
	if !strings.Contains(res.HTML, `data-retried="yes"`) {
		t.Fatalf("script pass did not run the retried script: %+v", res)
	}
	time.Sleep(100 * time.Millisecond)
	if got := requests.Load(); got != 2 {
		t.Fatalf("server saw %d script requests after the pass, want 2", got)
	}
}

// TestBrowseKeepsTheShownPageWhenScriptsChangeNothing checks the second half
// of the contract: a pass that runs, serialises and changes no visible text or
// picture must not make the load parse and draw the page again.
func TestBrowseKeepsTheShownPageWhenScriptsChangeNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<html><head><title>Quiet page</title></head><body>`+
			`<h1>Quiet headline</h1><p>Unchanged by scripts.</p>`+
			`<script>var quiet = 1; document.documentElement.dataset.ready = "1";</script></body></html>`)
	}))
	defer srv.Close()

	var partial browserPage
	page := browseWebPageResult(browserNavigation{URL: srv.URL + "/"}, webJSLoadGeneration(), func(p browserPage) {
		if partial.Doc == nil {
			partial = p
		}
	})
	if partial.Doc == nil {
		t.Fatal("no page was published")
	}
	if page.Doc != partial.Doc {
		t.Fatal("the load parsed and drew the page again although its scripts changed nothing visible")
	}
	if !strings.Contains(bigSiteText(page.Doc), "Quiet headline") {
		t.Fatalf("the kept page lost its content: %q", page.Text)
	}
}

// TestBrowseCapsScriptsOnReadablePage checks that a page whose server markup
// already carries a readable whole page stops waiting for a runaway script at
// browserRichScriptWait, and keeps the page already on screen.
func TestBrowseCapsScriptsOnReadablePage(t *testing.T) {
	oldWait, oldRich := browserScriptWait, browserRichScriptWait
	browserScriptWait = 5 * time.Second
	browserRichScriptWait = 250 * time.Millisecond
	defer func() { browserScriptWait, browserRichScriptWait = oldWait, oldRich }()

	var body strings.Builder
	for i := 0; i < browserRichPreviewBlocks+2; i++ {
		fmt.Fprintf(&body, "<p>Readable paragraph %d with enough words for the reader to read it.</p>", i)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<html><head><title>Readable page</title></head><body>`+body.String()+
			`<script>while (true) {}</script></body></html>`)
	}))
	defer srv.Close()

	start := time.Now()
	var partial browserPage
	page := browseWebPageResult(browserNavigation{URL: srv.URL + "/"}, webJSLoadGeneration(), func(p browserPage) {
		if partial.Doc == nil {
			partial = p
		}
	})
	elapsed := time.Since(start)
	if partial.Doc == nil {
		t.Fatal("no readable page was published")
	}
	if elapsed > 2*time.Second {
		t.Fatalf("the readable page waited %v for scripts capped at %v", elapsed, browserRichScriptWait)
	}
	if page.Doc != partial.Doc {
		t.Fatal("the readable page was parsed and drawn again after the script cap")
	}
	if !strings.Contains(bigSiteText(page.Doc), "Readable paragraph 0") {
		t.Fatalf("the kept page lost its content: %q", page.Text)
	}
}
