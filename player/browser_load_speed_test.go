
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
