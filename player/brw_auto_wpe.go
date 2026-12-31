package main

// brw_auto_wpe.go — automatic hand-off to the WPE browser for pages that need
// a full browser.
//
// A search-wall card and Telegram's web app both say the page needs a full
// browser. When WPE is installed on the handheld, the reader opens it on that
// page instead of leaving the person on the card. The fetch goroutine cannot
// start another app, so it queues the hand-off; the render pass takes it once
// the page is still the current one on screen, the same way a YouTube landing
// is taken (browser_youtube.go). A page without WPE installed stays on its
// card, which already offers the download.

import (
	"strings"
	"sync"

	"github.com/veandco/go-sdl2/sdl"
)

// brwAutoWPEMaxAge bounds how long a hand-off waits for the browser to settle
// on screen: a page the reader left must not launch WPE later.
const brwAutoWPEMaxAge = 10000

// brwAutoWPELaunch is the launch call; tests replace it to observe the hand-off
// without starting a process.
var brwAutoWPELaunch = wpeLaunch

var brwAutoWPE struct {
	mu       sync.Mutex
	pending  bool
	at       uint64
	variable string
	request  uint64
	address  string
}

// brwAutoWPENeeded reports whether this failure is a page that needs a full
// browser, rather than a network error or a file the reader cannot show.
func brwAutoWPENeeded(kind brwFailKind) bool {
	return kind == brwFailWall || kind == brwFailTelegram
}

// brwQueueAutoWPE records a full-browser page for the render pass. It returns
// false when the failure is not one that needs another browser or the address
// is empty. The request number lets the render pass ignore a load the reader
// has already replaced.
func brwQueueAutoWPE(variable string, request uint64, f *brwFailure) bool {
	if f == nil || !brwAutoWPENeeded(f.Kind) {
		return false
	}
	return brwQueueAutoWPEAddress(variable, request, f.URL)
}

// brwQueueAutoWPEAddress queues a page the reader cannot draw for the render
// pass, without a failure card: a script-only app shell that still showed
// almost no text after its script pass.
func brwQueueAutoWPEAddress(variable string, request uint64, address string) bool {
	address = strings.TrimSpace(address)
	if variable == "" || request == 0 || address == "" {
		return false
	}
	brwAutoWPE.mu.Lock()
	brwAutoWPE.pending = true
	brwAutoWPE.at = sdl.GetTicks64()
	brwAutoWPE.variable = variable
	brwAutoWPE.request = request
	brwAutoWPE.address = address
	brwAutoWPE.mu.Unlock()
	return true
}

// brwScriptShellPage reports a script-only app shell: the page asks for
// JavaScript in a <noscript> block and, after its script pass, still shows
// almost no text (a React or similar app bundle that did not fill the page).
func brwScriptShellPage(source, text string) bool {
	if len(strings.TrimSpace(text)) > 300 {
		return false
	}
	lower := asciiLower(source)
	if !strings.Contains(lower, "<script") {
		return false
	}
	for {
		i := strings.Index(lower, "<noscript")
		if i < 0 {
			return false
		}
		open := strings.IndexByte(lower[i:], '>')
		if open < 0 {
			return false
		}
		start := i + open + 1
		end := strings.Index(lower[start:], "</noscript>")
		if end < 0 {
			return false
		}
		inner := lower[start : start+end]
		if strings.Contains(inner, "javascript") &&
			(strings.Contains(inner, "enable") || strings.Contains(inner, "required") || strings.Contains(inner, "disabled")) {
			return true
		}
		lower = lower[start+end+len("</noscript>"):]
	}
}

// brwTakeAutoWPE hands the queued page to the WPE browser on the render pass:
// once the browser is settled on screen with no keyboard up, the page is still
// the current load, the address bar still names it, and WPE is installed. A
// site app page keeps its own built-in container (siteapps.go), so it is left
// alone. Returns whether WPE was launched.
func brwTakeAutoWPE(config *Config, element Element) bool {
	if config == nil || virtualKeyboardActive || transitionPhase != "none" || textBrowserAddressEditing {
		return false
	}
	brwAutoWPE.mu.Lock()
	if !brwAutoWPE.pending {
		brwAutoWPE.mu.Unlock()
		return false
	}
	brwAutoWPE.pending = false
	at, variable, request, address := brwAutoWPE.at, brwAutoWPE.variable, brwAutoWPE.request, brwAutoWPE.address
	brwAutoWPE.mu.Unlock()
	if element.Variable != "" && element.Variable != variable {
		return false
	}
	if sdl.GetTicks64()-at > brwAutoWPEMaxAge {
		return false
	}
	textBrowserRequestMutex.Lock()
	current := textBrowserRequestSequence[variable] == request
	textBrowserRequestMutex.Unlock()
	if !current {
		return false
	}
	if _, ok := siteAppForURL(address); ok {
		return false
	}
	if strings.TrimSpace(textBrowserAddress(config)) != address {
		return false
	}
	if !wpeBrowserInstalled() {
		return false
	}
	if !brwAutoWPELaunch(config, address) {
		return false
	}
	ShowToast("Opening this page in the WPE browser", ToastKindInfo)
	return true
}
