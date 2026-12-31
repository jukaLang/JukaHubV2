package main

// webclick.go — pressing the script-built buttons of a page (Instagram's and
// Facebook's widgets: a Bloks <div role="button">, an element with an onclick
// handler).
//
// The reader draws a page the script pass serialised, and normally runs no
// page code after the load. Script-built buttons are not links and not form
// controls, so a tap on one used to do nothing: Instagram's sign-in page draws
// Log in, Forgot password? and Create new account as div buttons, and the
// reader could not press them.
//
// The script pass marks those elements with data-jh-node="k" when it
// serialises the page (webdom/90_host.js, webdom/35_serialize.js), and the
// renderer makes each marked element a tap target (collectWebClicks below,
// webpage.go). For a site app's page the script session is kept alive after
// the load (webJSLiveHold): the DOM and the page's script state remain in
// memory, so a press sends the click back into that session, lets the page's
// handlers and network requests run for a few seconds, and draws the DOM they
// leave. A click handler that navigates (location.href = …) loads the page it
// names, through the same navigation the rest of the Browser uses.

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/veandco/go-sdl2/sdl"
)

const (
	// webJSInteractBudget bounds one click: the page's handlers, the timers
	// they queue and the requests they start must finish in this time.
	webJSInteractBudget = 4 * time.Second
	// webJSInteractPublishTimeout bounds the work of drawing what the click
	// left: style sheets and the parse of the new DOM.
	webJSInteractPublishTimeout = 20 * time.Second
	// brwClickNavMaxAge (ms) drops a queued navigation whose page the reader
	// has already left.
	brwClickNavMaxAge uint64 = 10000
)

// webJSLive is the script session of the page on screen when the page belongs
// to a site app (Instagram, Facebook). One slot: a new page load stops and
// closes it (webJSStopRunning), as does the memory guard.
var webJSLive struct {
	mu   sync.Mutex
	s    *webJSSession
	url  string // key of the page the session belongs to (webJSLiveKey)
	html string // the last markup the session serialised
}

// webJSLiveKey is the page address in the form the live slot compares: the
// fragment dropped, the host lower-case, the path without a trailing slash.
func webJSLiveKey(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	u.Fragment = ""
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	if u.Path == "" {
		u.Path = "/"
	} else if len(u.Path) > 1 {
		u.Path = strings.TrimRight(u.Path, "/")
	}
	return u.String()
}

// webJSLiveHold keeps the session of the page that just loaded when the reader
// may still press a script-built button on it: the page is one of the site
// apps' sites (Instagram, Facebook) and the pass produced the page the reader
// is about to show. A new page load stops and closes the session. It reports
// whether the session was kept; false lets the caller close it.
func webJSLiveHold(s *webJSSession, res webJSPageResult, page *url.URL) bool {
	if s == nil || page == nil || !res.Serialized || res.Navigate != "" {
		return false
	}
	if res.Reason == webJSSuperseded || strings.HasPrefix(res.Reason, "stopped: memory") {
		return false
	}
	if webJSGeneration.Load() != s.gen {
		return false
	}
	if _, ok := siteAppForURL(page.String()); !ok {
		return false
	}
	key := webJSLiveKey(page.String())
	if key == "" {
		return false
	}
	webJSLive.mu.Lock()
	old := webJSLive.s
	webJSLive.s, webJSLive.url, webJSLive.html = s, key, res.HTML
	webJSLive.mu.Unlock()
	if old != nil && old != s {
		old.close()
	}
	return true
}

// webJSLiveForget drops s from the live slot when it is the one there; called
// by close() so a closed session is never clicked.
func webJSLiveForget(s *webJSSession) {
	webJSLive.mu.Lock()
	if webJSLive.s == s {
		webJSLive.s, webJSLive.url, webJSLive.html = nil, "", ""
	}
	webJSLive.mu.Unlock()
}

// webJSLiveClear closes and forgets the live session. A new page load calls it
// before it stops the passes in flight (webJSStopRunning).
func webJSLiveClear() {
	webJSLive.mu.Lock()
	s := webJSLive.s
	webJSLive.s, webJSLive.url, webJSLive.html = nil, "", ""
	webJSLive.mu.Unlock()
	if s != nil {
		s.close()
	}
}

// webJSLiveAvailable reports whether the page at pageURL has a live script
// session that can take a click now. Any goroutine.
func webJSLiveAvailable(pageURL string) bool {
	key := webJSLiveKey(pageURL)
	if key == "" {
		return false
	}
	webJSLive.mu.Lock()
	defer webJSLive.mu.Unlock()
	return webJSLive.s != nil && webJSLive.url == key
}

// webJSLiveClick clicks node in the live session of pageURL and reports the
// markup the page's handlers left, or the address they navigated to. ok is
// false when the page has no live session, or when the click changed nothing
// the reader would draw (the result then has neither HTML nor Navigate).
func webJSLiveClick(pageURL string, node int, budget time.Duration) (res webJSPageResult, ok bool) {
	if node <= 0 || budget <= 0 {
		return webJSPageResult{}, false
	}
	key := webJSLiveKey(pageURL)
	webJSLive.mu.Lock()
	s := webJSLive.s
	if s == nil || key == "" || webJSLive.url != key {
		webJSLive.mu.Unlock()
		return webJSPageResult{}, false
	}
	prev := webJSLive.html
	webJSLive.mu.Unlock()
	res, err := s.interact(node, budget)
	if err != nil {
		return webJSPageResult{}, false
	}
	if res.Navigate == "" {
		if !res.Serialized || res.HTML == "" || res.HTML == prev {
			return res, false
		}
		webJSLive.mu.Lock()
		if webJSLive.s == s {
			webJSLive.html = res.HTML
		}
		webJSLive.mu.Unlock()
	}
	return res, true
}

// interact sends a click on the marked node into the session's DOM and runs
// the page's event loop until it settles or budget runs out, then serialises
// the DOM again. Runtime goroutine only, one call at a time (interactMu).
func (s *webJSSession) interact(node int, budget time.Duration) (res webJSPageResult, err error) {
	s.interactMu.Lock()
	defer s.interactMu.Unlock()
	s.mu.Lock()
	if s.abort == webJSSuperseded {
		s.mu.Unlock()
		return webJSPageResult{}, errWebJSSuperseded
	}
	s.abort = ""
	s.deadline = time.Now().Add(budget)
	if s.cancel != nil {
		s.cancel()
	}
	s.ctx, s.cancel = context.WithDeadline(context.Background(), s.deadline)
	s.mu.Unlock()
	s.net.setDeadline(s.deadline)
	// A fresh share of tasks for the click, and no interrupt left over from
	// the load's own pass (the prelude repairs a half-done call on entry).
	s.tasks = 0
	s.nav = ""
	s.rt.ClearInterrupt()
	v, err := s.call(s.host.click, s.rt.ToValue(node))
	if err != nil {
		return webJSPageResult{}, err
	}
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) || !v.ToBoolean() {
		// No such element any more (the page re-rendered it away), or the
		// handler was stopped before the click landed: keep the page as it is.
		return webJSPageResult{}, nil
	}
	s.loop()
	s.mu.Lock()
	if grace := time.Now().Add(webJSSerializeGrace); grace.After(s.deadline) {
		s.deadline = grace
	}
	abort := s.abort
	s.mu.Unlock()
	res.Ran = true
	res.Navigate = s.nav
	if abort == webJSSuperseded {
		res.Navigate = ""
		res.Reason = "stopped: a new page is loading"
		return res, nil
	}
	if abort == "memory" {
		res.Navigate = ""
		res.Reason = "stopped: memory limit"
		return res, nil
	}
	hv, err := s.call(s.host.serialize)
	if err != nil || hv == nil || goja.IsUndefined(hv) || goja.IsNull(hv) {
		res.Reason = "serialisation failed"
		return res, nil
	}
	res.HTML = hv.String()
	res.Serialized = res.HTML != ""
	res.Reason = abort
	if res.Reason != "" {
		logDebug("browser", "click on %s: script run ended (%s)", webJSLogURL(s.page), res.Reason)
	}
	return res, nil
}

// collectWebClicks turns a script-built button's laid-out text into a hit: the
// words inside an element the script pass marked (data-jh-node) that is not
// already a link or a form control. Adjacent runs of the same node are one
// target, the way a control's runs are.
func collectWebClicks(layout *webLayout) []webLinkHit {
	if layout == nil {
		return nil
	}
	var hits []webLinkHit
	for rowIdx := 0; rowIdx < len(layout.Rows); rowIdx++ {
		row := layout.Rows[rowIdx]
		for i := 0; i < len(row.Runs); {
			run := row.Runs[i]
			if run.ClickNode <= 0 || run.Font == nil || run.PointerEventsNone ||
				run.Href != "" || run.Control != nil || run.TapControl != nil {
				i++
				continue
			}
			node := run.ClickNode
			startX := run.X - run.ChipLead
			endX := run.X
			label := ""
			j := i
			for ; j < len(row.Runs); j++ {
				cur := row.Runs[j]
				if cur.ClickNode != node || cur.Font == nil || cur.PointerEventsNone ||
					cur.Href != "" || cur.Control != nil || cur.TapControl != nil {
					break
				}
				w := cur.ImageW
				if cur.Image == nil {
					tw, _, err := webTextSize(cur.Font, cur.Text)
					if err != nil {
						break
					}
					w = int32(tw)
				} else if cur.Image.ImageAlt != "" {
					label += " " + cur.Image.ImageAlt
				}
				label += " " + cur.Text
				if end := cur.X + w + cur.ChipTrail; end > endX {
					endX = end
				}
			}
			if j == i {
				j = i + 1
			}
			i = j
			if endX <= startX {
				endX = startX + 1
			}
			hit := webLinkHit{
				Row:       rowIdx,
				X:         startX,
				W:         endX - startX,
				Text:      strings.Join(strings.Fields(label), " "),
				ClickNode: node,
			}
			if c := run.Chip; c != nil && run.Image == nil {
				hit.Box = sdl.Rect{X: startX, Y: row.Y + run.VerticalOffset - c.padT, W: endX - startX, H: int32(run.Font.Height()) + c.padT + c.padB}
			}
			hits = append(hits, hit)
		}
	}
	return hits
}

// browserClickPageNode is what a tap or A on a script-built button does: it
// asks the page's live script session to click the marked node and draws the
// DOM the handler leaves. Main thread.
func browserClickPageNode(config *Config, elem Element, node int) {
	if config == nil || node <= 0 {
		return
	}
	variable := elem.Variable
	if variable == "" {
		variable = findTextBrowserVariable(config)
	}
	doc := browserDocumentFor(variable)
	pageURL := textBrowserAddress(config)
	if doc != nil && strings.TrimSpace(doc.URL) != "" {
		pageURL = doc.URL
	}
	if !webJSLiveAvailable(pageURL) {
		showToast("This button is not ready yet — wait for the page to finish loading", ToastInfo())
		return
	}
	textBrowserRequestMutex.Lock()
	id := textBrowserRequestSequence[variable]
	textBrowserRequestMutex.Unlock()
	go browserRunPageClick(variable, id, pageURL, node)
}

// browserRunPageClick runs one click-off the render thread: the page's
// handlers and network work run beside it, and the result is published the
// way a load publishes a page — only while it is still the newest request for
// this Browser and the page has not changed under it.
func browserRunPageClick(variable string, request uint64, pageURL string, node int) {
	defer func() {
		if r := recover(); r != nil {
			u, _ := url.Parse(pageURL)
			logWarn("browser", "page click failed on %s: %v", webJSLogURL(u), r)
		}
	}()
	res, ok := webJSLiveClick(pageURL, node, webJSInteractBudget)
	if !ok {
		return
	}
	textBrowserRequestMutex.Lock()
	stale := textBrowserRequestSequence[variable] != request
	textBrowserRequestMutex.Unlock()
	if stale {
		return
	}
	if res.Navigate != "" {
		brwQueueClickNav(variable, request, res.Navigate)
		return
	}
	if !res.Serialized || strings.TrimSpace(res.HTML) == "" {
		return
	}
	u, err := url.Parse(pageURL)
	if err != nil || u.Hostname() == "" {
		return
	}
	source := res.HTML
	if !browserAdBlockOff(pageURL) {
		source, _ = webRemoveAds(source, pageURL)
	}
	ctx, cancel := context.WithTimeout(context.Background(), webJSInteractPublishTimeout)
	defer cancel()
	source = webExpandInlineCSSImportsContext(ctx, source, u)
	sheets := fetchWebStylesheetBlocksContext(ctx, source, u)
	title, pageText := extractTextBrowserHTML(source)
	if title == "" {
		title = u.Hostname()
	}
	if pageText == "" {
		pageText = "This page has no readable text content."
	}
	links := extractBrowserLinks(source, u)
	doc := parseWebPageWithLinkedSheets(source, webReaderCleanCSS(pageURL), pageURL, sheets)
	if doc == nil || len(doc.Blocks) == 0 {
		return
	}
	doc.Title = title
	doc.Favicon = browserFaviconURL(source, u)
	pageText = capTextBrowserText(pageText)
	page := browserPage{
		Text: browserReaderText(title, pageURL, len(links), pageText,
			browserBlockedRequests(), browserAdBlockOff(pageURL), false, textBrowserPageLimitBytes()),
		Links:    links,
		FinalURL: pageURL,
		Doc:      doc,
		Blocked:  browserBlockedRequests(),
	}
	textBrowserRequestMutex.Lock()
	if textBrowserRequestSequence[variable] != request {
		textBrowserRequestMutex.Unlock()
		return
	}
	setBrowserLinks(variable, page.Links)
	setBrowserDocument(variable, page.Doc)
	browserFormAutofill(Element{Variable: variable})
	brwSetFailure(variable, nil)
	publishCustom(variable, page.Text)
	textBrowserRequestMutex.Unlock()
	browserCachePage(pageURL, page)
	// The page's pictures load beside the screen, as they do after a load.
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logWarn("browser", "image pass after click failed: %v", r)
			}
		}()
		fetchWebImages(doc)
	}()
}

// brwClickNav carries a navigation a script button's click handler asked for
// (location.href = …) from the click goroutine to the render pass, which
// loads it on the main thread.
var brwClickNav struct {
	mu       sync.Mutex
	pending  bool
	variable string
	request  uint64
	url      string
	at       uint64
}

// brwQueueClickNav queues target as the next navigation of variable's Browser,
// for the load request number request.
func brwQueueClickNav(variable string, request uint64, target string) {
	target = strings.TrimSpace(target)
	if target == "" {
		return
	}
	brwClickNav.mu.Lock()
	brwClickNav.pending = true
	brwClickNav.variable, brwClickNav.request, brwClickNav.url = variable, request, target
	brwClickNav.at = sdl.GetTicks64()
	brwClickNav.mu.Unlock()
}

// brwTakeClickNav starts a navigation a script button's click handler asked
// for. Main thread only, called from the render pass. A queued navigation for
// a request the reader has already left, or one that waited too long, is
// dropped.
func brwTakeClickNav(config *Config, element Element) {
	if config == nil || virtualKeyboardActive || transitionPhase != "none" {
		return
	}
	brwClickNav.mu.Lock()
	if !brwClickNav.pending {
		brwClickNav.mu.Unlock()
		return
	}
	variable, request, target, at := brwClickNav.variable, brwClickNav.request, brwClickNav.url, brwClickNav.at
	brwClickNav.pending = false
	brwClickNav.mu.Unlock()
	if element.Variable != "" && element.Variable != variable {
		return
	}
	textBrowserRequestMutex.Lock()
	current := textBrowserRequestSequence[variable] == request
	textBrowserRequestMutex.Unlock()
	if !current || sdl.GetTicks64()-at > brwClickNavMaxAge {
		return
	}
	browserLoadURL(config, element, target, true, false)
}
