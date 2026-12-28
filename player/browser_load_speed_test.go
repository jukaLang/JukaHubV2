
package main

// browser_load_speed_test.go covers the first-paint contract of a real load:
// the page as its server sent it is on screen before its scripts are waited
// for, the script pass is cut off at a hard cap instead of holding the load,
// and a page whose scripts change nothing visible is not parsed and drawn a
// second time.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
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
