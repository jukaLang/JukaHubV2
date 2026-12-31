package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBrowserAutoWPEOnFullBrowserFailures checks that pages which need a full
// browser are queued for WPE, and that the render pass hands only the current,
// non-site-app page to an installed WPE browser.
func TestBrowserAutoWPEOnFullBrowserFailures(t *testing.T) {
	if !brwAutoWPENeeded(brwFailWall) || !brwAutoWPENeeded(brwFailTelegram) {
		t.Fatal("wall and Telegram failures should hand off to WPE")
	}
	for _, kind := range []brwFailKind{brwFailNone, brwFailOffline, brwFailHTTP, brwFailContent, brwFailOther} {
		if brwAutoWPENeeded(kind) {
			t.Errorf("failure kind %d should not hand off to WPE", kind)
		}
	}

	root := t.TempDir()
	appDir := filepath.Join(root, "Apps", "WPE")
	for rel, mode := range map[string]os.FileMode{
		"launch.sh":                     0755,
		"config.json":                   0644,
		filepath.Join("bin", "wpe-tsp"): 0755,
	} {
		path := filepath.Join(appDir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), mode); err != nil {
			t.Fatal(err)
		}
	}
	prevRoot := trimuiSDRootFn
	trimuiSDRootFn = func() string { return root }
	defer func() { trimuiSDRootFn = prevRoot }()

	prevLaunch := brwAutoWPELaunch
	var launched string
	brwAutoWPELaunch = func(_ *Config, page string) bool {
		launched = page
		return true
	}
	defer func() { brwAutoWPELaunch = prevLaunch }()
	defer func() {
		brwAutoWPE.mu.Lock()
		brwAutoWPE.pending = false
		brwAutoWPE.mu.Unlock()
	}()

	prevVK, prevTP, prevEdit := virtualKeyboardActive, transitionPhase, textBrowserAddressEditing
	virtualKeyboardActive, transitionPhase, textBrowserAddressEditing = false, "none", false
	defer func() {
		virtualKeyboardActive, transitionPhase, textBrowserAddressEditing = prevVK, prevTP, prevEdit
	}()

	const variable = "auto_wpe_browser_content"
	request := uint64(7)
	textBrowserRequestMutex.Lock()
	textBrowserRequestSequence[variable] = request
	textBrowserRequestMutex.Unlock()
	defer func() {
		textBrowserRequestMutex.Lock()
		delete(textBrowserRequestSequence, variable)
		textBrowserRequestMutex.Unlock()
	}()

	google := "https://www.google.com/search?q=test"
	config := &Config{}
	config.Variables.Custom = map[string]interface{}{textBrowserURLVariable: google}
	elem := Element{Variable: variable}
	fail := brwNewFailure(brwFailWall, google, "")
	if !brwQueueAutoWPE(variable, request, &fail) {
		t.Fatal("a wall failure did not queue a WPE hand-off")
	}
	if !brwTakeAutoWPE(config, elem) || launched != google {
		t.Fatalf("render pass did not launch WPE on %q: launched=%q", google, launched)
	}

	// A page that is no longer the current load is not handed off.
	launched = ""
	request++
	textBrowserRequestMutex.Lock()
	textBrowserRequestSequence[variable] = request
	textBrowserRequestMutex.Unlock()
	if brwQueueAutoWPE(variable, request-1, &fail) {
		if brwTakeAutoWPE(config, elem) || launched != "" {
			t.Fatal("a stale load launched WPE")
		}
	}

	// A site app page keeps its own built-in container.
	insta := "https://www.instagram.com/accounts/login/"
	config.Variables.Custom[textBrowserURLVariable] = insta
	fail = brwNewFailure(brwFailWall, insta, "")
	brwQueueAutoWPE(variable, request, &fail)
	if brwTakeAutoWPE(config, elem) || launched != "" {
		t.Fatal("a site app page was handed to WPE")
	}

	// A normal page failure does not queue a hand-off.
	offline := brwNewFailure(brwFailOffline, "https://example.com/", "")
	if brwQueueAutoWPE(variable, request, &offline) {
		t.Fatal("an offline failure queued a WPE hand-off")
	}
}

// TestBrowserAutoWPEScriptShell checks that a script-only app shell that still
// has almost no text is recognised as complex, while a page its scripts filled
// in, an ordinary page, and a page with no script stay in the built-in reader.
func TestBrowserAutoWPEScriptShell(t *testing.T) {
	shell := `<html><body><div id="root"></div>` +
		`<noscript>You need to enable JavaScript to run this app.</noscript>` +
		`<script src="/app.js"></script></body></html>`
	if !brwScriptShellPage(shell, "You need to enable JavaScript to run this app.") {
		t.Fatal("a script-only app shell was not recognised")
	}
	filled := strings.Repeat("Article text from the app. ", 20)
	if brwScriptShellPage(shell, filled) {
		t.Fatal("a page the scripts filled with text was treated as a shell")
	}
	plain := `<html><body><p>Hello</p><noscript>Enable JavaScript to view comments.</noscript></body></html>`
	if brwScriptShellPage(plain, strings.Repeat("Plain words. ", 10)) {
		t.Fatal("an ordinary page with a noscript note was treated as a shell")
	}
	if brwScriptShellPage(`<html><body><div>No script</div></body></html>`, "No script") {
		t.Fatal("a page with no script was treated as a shell")
	}
}
