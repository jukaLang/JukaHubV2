package main

// browser_subres.go — a page's style sheets and pictures, sooner and once.
//
// A page used to fetch its subresources in strict turns: the markup, then the
// whole script pass (seconds on a handheld), then its style sheets, then the
// parse, and its pictures only after all of that — even when the markup the
// server sent had been drawn meanwhile (browserPreview), that early page had
// no pictures. Every page also fetched its site's style sheets again, though
// the page before had just used the same ones. Modern browsers start what the
// markup names at once (a preload scanner) and keep what recent pages used in
// a memory cache. The reader now does both, on its own scale:
//
//   - The style sheets the server's markup links start downloading as soon as
//     it is here, beside the script pass (browserPrefetchSheets). The load's
//     sheet cache (webCachedStylesheet) hands each one to whoever asks first
//     and makes the others wait for that download instead of starting another.
//   - The first pictures the raw markup names start downloading beside those
//     sheets (browserPrefetchMarkupImages), like a browser's preload scanner
//     starts a page's hero image before its CSS has arrived or its document
//     has been parsed. The load's picture cache hands them to the parse.
//   - The page drawn while its scripts run gets its pictures and web fonts
//     too (browserPreview), the ones on screen first. Its pictures go through
//     the load's picture cache (webLoadImageBytes), so the finished page takes
//     what the early one fetched — or is still fetching — instead of fetching
//     it again, and the early page stops starting new pictures the moment the
//     finished page's own pass begins.
//   - The head's preconnect, dns-prefetch and preload hints start beside the
//     sheet prefetch (browser_hints.go), so a font or hero picture is already
//     on the wire while the scripts run.
//   - What a page fetched is kept for the next pages: its style sheets in a
//     15-minute memory of up to 8 MB, and its pictures and fonts in the HTTP
//     cache (browser_httpcache.go), which obeys Cache-Control and revalidates
//     with ETag / Last-Modified instead of fetching a file again. A blocked
//     address is never served from either, a page whose site has ad filtering
//     off keeps sheets of its own, Reload fetches everything again, and
//     leaving the Browser lets it all go (browserReleaseMemory).

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// browserSubresTTL is how long a remembered sheet is served before the
	// HTTP cache revalidates it with the site.
	browserSubresTTL = 15 * time.Minute
	// The memory budgets: all sheets, one sheet. Pictures live in the HTTP
	// cache (browser_httpcache.go), which keeps their validators too.
	browserSheetMemoryCap      = 8 << 20
	browserSheetMemoryMaxEntry = 2 << 20
	// browserPrefetchSheetsMax bounds the sheets started before the parse,
	// six at a time.
	browserPrefetchSheetsMax = 24
	// browserPrefetchImagesMax bounds the pictures started from the raw
	// markup before the parse, four at a time.
	browserPrefetchImagesMax = 8
	// browserPrefetchScriptsMax bounds the scripts started from the raw
	// markup before the script pass.
	browserPrefetchScriptsMax = 16
)

// browserMemEntry is one remembered sheet.
type browserMemEntry struct {
	css  string
	size int
	at   time.Time
	used uint64
}

// browserSubresMemory is the reader's memory of recent pages' sheets, by
// address. Any thread. Pictures are kept by the HTTP cache instead.
var browserSubresMemory struct {
	mu         sync.Mutex
	sheets     map[string]*browserMemEntry
	sheetBytes int
	tick       uint64
}

// webLoadCachesKey is the context key of one page load's picture cache.
type webLoadCachesKey struct{}

// browserAssetContextKey carries the page-lifetime context for the picture
// and web-font passes that run after the page is on screen. The download
// context is canceled as soon as the load returns; these passes must keep
// going until the reader opens another page or leaves the Browser.
type browserAssetContextKey struct{}

// browserAssetBase returns the page-lifetime context carried by ctx, or ctx
// itself when there is none (tests and direct callers keep their own context).
func browserAssetBase(ctx context.Context) context.Context {
	if ctx != nil {
		if asset, ok := ctx.Value(browserAssetContextKey{}).(context.Context); ok && asset != nil {
			return asset
		}
	}
	return ctx
}

// webLoadCaches is what one page load shares between the page drawn while
// its scripts run and the page they build.
type webLoadCaches struct {
	// fresh is a Reload: nothing is served from the reader's memory.
	fresh bool
	// gen is the page load's script-pass generation.
	gen uint64
	mu  sync.Mutex
	// images holds the pictures this load fetched; pending the ones being
	// fetched, closed when the download ends.
	images  map[string][]byte
	pending map[string]chan struct{}
	// scripts is the page's shared script cache and scriptPage the page it
	// belongs to (a script navigation changes the page within one load).
	scripts    *webScriptCache
	scriptPage string
	// final is set when the finished page's own image pass begins: the early
	// page's pass starts no new picture after it.
	final atomic.Bool
}

// webWithLoadCaches gives a page load's context its sheet and picture caches.
// fresh (Reload) keeps the reader's memory out of this load.
func webWithLoadCaches(ctx context.Context, fresh bool) context.Context {
	return webWithLoadCachesFor(ctx, fresh, webJSLoadGeneration())
}

// webWithLoadCachesFor is webWithLoadCaches for a page load of generation gen.
func webWithLoadCachesFor(ctx context.Context, fresh bool, gen uint64) context.Context {
	ctx = webWithSheetCache(ctx)
	return context.WithValue(ctx, webLoadCachesKey{}, &webLoadCaches{fresh: fresh, gen: gen, images: make(map[string][]byte, 32)})
}

// webLoadScriptCacheFor returns the load's script cache for pageURL, creating
// it (and handing it to the script pass of gen) on first use. A script
// navigation to another page replaces the cache with one for that page.
func webLoadScriptCacheFor(ctx context.Context, pageURL *url.URL) *webScriptCache {
	lc := webLoadCachesFrom(ctx)
	if lc == nil || pageURL == nil {
		return nil
	}
	page := pageURL.String()
	lc.mu.Lock()
	defer lc.mu.Unlock()
	if lc.scripts != nil && lc.scriptPage == page {
		return lc.scripts
	}
	old := lc.scripts
	cache := newWebScriptCache(pageURL, lc.gen)
	lc.scripts, lc.scriptPage = cache, page
	webJSSetScriptCache(lc.gen, cache)
	if old != nil {
		old.stopSpeculative()
	}
	return cache
}

// webCarryLoadCaches returns parent carrying the load caches ctx has: the
// finished page's pictures and fonts run on the page's own context, past the
// load's deadline, but share what the load fetched.
func webCarryLoadCaches(parent, ctx context.Context) context.Context {
	if sheets, ok := ctx.Value(webSheetCacheKey{}).(*webSheetCache); ok {
		parent = context.WithValue(parent, webSheetCacheKey{}, sheets)
	}
	if lc := webLoadCachesFrom(ctx); lc != nil {
		parent = context.WithValue(parent, webLoadCachesKey{}, lc)
	}
	return parent
}

// webLoadCachesFrom returns the load's caches, or nil outside a page load.
func webLoadCachesFrom(ctx context.Context) *webLoadCaches {
	if ctx == nil {
		return nil
	}
	lc, _ := ctx.Value(webLoadCachesKey{}).(*webLoadCaches)
	return lc
}

// webLoadFresh reports whether this load must not use the reader's memory.
func webLoadFresh(ctx context.Context) bool {
	lc := webLoadCachesFrom(ctx)
	return lc != nil && lc.fresh
}

// browserPrefetchSheets starts the style sheets html links downloading into
// the load's sheet cache, six at a time, and returns at once: the preview and
// the page find them there, fetched or arriving.
func browserPrefetchSheets(ctx context.Context, html string, pageURL *url.URL) {
	if pageURL == nil {
		return
	}
	go func() {
		sheets := webLinkedStylesheets(html, pageURL)
		if len(sheets) > browserPrefetchSheetsMax {
			sheets = sheets[:browserPrefetchSheetsMax]
		}
		page := pageURL.String()
		slots := make(chan struct{}, 6)
		for _, sheet := range sheets {
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			go func(address string) {
				defer func() { <-slots }()
				// The fetch parses what the network sent (imports, url()s): a bug
				// there must not take the hub down from a goroutine nothing else
				// recovers.
				defer func() {
					if r := recover(); r != nil {
						logWarn("browser", "style sheet prefetch failed: %v", r)
					}
				}()
				webCachedStylesheet(ctx, page, address)
			}(sheet.url)
		}
	}()
}

// browserMarkupImageURL resolves an <img> source as the parser does: an
// http(s) address relative to the page, with data: URIs left to the parser.
func browserMarkupImageURL(base *url.URL, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(strings.ToLower(raw), "data:") {
		return ""
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	abs := base.ResolveReference(ref)
	if abs.Scheme != "http" && abs.Scheme != "https" || abs.Hostname() == "" {
		return ""
	}
	return abs.String()
}

// browserScanMarkupImages lists the first pictures the raw markup shows, in
// document order, as a browser's preload scanner finds them before the parse:
// the same choice the parser makes between srcset, data-src and src. Lazy
// pictures are left for the scroll, and scripts, styles, templates and other
// raw-text elements are skipped so a string literal is never an image.
func browserScanMarkupImages(source string, base *url.URL) []string {
	if base == nil {
		return nil
	}
	var srcs []string
	seen := make(map[string]bool)
	for pos := 0; pos < len(source) && len(srcs) < browserPrefetchImagesMax; {
		lt := strings.IndexByte(source[pos:], '<')
		if lt < 0 {
			break
		}
		start := pos + lt
		if strings.HasPrefix(source[start:], "<!--") {
			end := strings.Index(source[start+4:], "-->")
			if end < 0 {
				pos = start + 4
				continue
			}
			pos = start + 4 + end + 3
			continue
		}
		i := start + 1
		for i < len(source) && webSelectorNameByte(source[i]) {
			i++
		}
		name := strings.ToLower(source[start+1 : i])
		if name != "" && (name == "title" || name == "style" || webRawTextElement(name)) {
			end := findTextBrowserTagEnd(source, start+1)
			if end < 0 {
				break
			}
			_, pos, _ = webRawElement(source, end+1, name)
			continue
		}
		if name != "img" {
			pos = start + 1
			continue
		}
		end := findTextBrowserTagEnd(source, start+1)
		if end < 0 {
			break
		}
		tag := source[start+1 : end]
		pos = end + 1
		if strings.EqualFold(strings.TrimSpace(htmlAttrValue(htmlTagAttribute(tag, "loading"))), "lazy") ||
			htmlTagAttributeHas(strings.TrimSuffix(tag, "/"), "hidden") {
			continue
		}
		raw := ""
		if set := webImageAttrValue(tag, "data-srcset", "srcset"); set != "" {
			if sizes := webImageAttrValue(tag, "data-sizes", "sizes"); sizes != "" {
				raw = webSrcsetPickSized(set, sizes)
			} else {
				raw = webSrcsetPick(set, webSrcsetTargetWidth)
			}
		}
		if raw == "" {
			for _, attr := range []string{"data-src", "data-original", "data-lazy-src", "src"} {
				if v := htmlAttrValue(htmlTagAttribute(tag, attr)); strings.TrimSpace(v) != "" {
					raw = v
					break
				}
			}
		}
		address := browserMarkupImageURL(base, raw)
		if address == "" || seen[address] {
			continue
		}
		seen[address] = true
		srcs = append(srcs, address)
	}
	return srcs
}

// browserMarkupScript is one script the raw markup names: its resolved
// address and whether it is an ES module.
type browserMarkupScript struct {
	url    string
	module bool
}

// browserScanMarkupScripts lists the scripts the raw markup names, in document
// order: runnable <script src> elements, modulepreload links and script
// preload hints. Comments, non-JavaScript script types, nomodule scripts and
// script string literals are skipped.
func browserScanMarkupScripts(source string, base *url.URL) []browserMarkupScript {
	if base == nil {
		return nil
	}
	var scripts []browserMarkupScript
	seen := make(map[string]bool)
	add := func(raw string, module bool) {
		u, ok := browserHintURL(base, raw)
		if !ok {
			return
		}
		key := "c " + u.String()
		if module {
			key = "m " + u.String()
		}
		if seen[key] {
			return
		}
		seen[key] = true
		scripts = append(scripts, browserMarkupScript{url: u.String(), module: module})
	}
	for pos := 0; pos < len(source); {
		lt := strings.IndexByte(source[pos:], '<')
		if lt < 0 {
			break
		}
		start := pos + lt
		if strings.HasPrefix(source[start:], "<!--") {
			end := strings.Index(source[start+4:], "-->")
			if end < 0 {
				pos = start + 4
				continue
			}
			pos = start + 4 + end + 3
			continue
		}
		i := start + 1
		for i < len(source) && webSelectorNameByte(source[i]) {
			i++
		}
		name := strings.ToLower(source[start+1 : i])
		if name == "script" {
			end := findTextBrowserTagEnd(source, start+1)
			if end < 0 {
				break
			}
			tag := source[start+1 : end]
			_, pos, _ = webRawElement(source, end+1, "script")
			if htmlTagAttributeHas(tag, "nomodule") {
				continue
			}
			typ := strings.ToLower(strings.TrimSpace(htmlAttrValue(htmlTagAttribute(tag, "type"))))
			if cut := strings.IndexByte(typ, ';'); cut >= 0 {
				typ = strings.TrimSpace(typ[:cut])
			}
			if !webJSRunnableType(typ) {
				continue
			}
			if src := strings.TrimSpace(htmlAttrValue(htmlTagAttribute(tag, "src"))); src != "" {
				add(src, typ == "module")
			}
			continue
		}
		if name != "" && (name == "title" || name == "style" || webRawTextElement(name)) {
			end := findTextBrowserTagEnd(source, start+1)
			if end < 0 {
				break
			}
			_, pos, _ = webRawElement(source, end+1, name)
			continue
		}
		if name != "link" {
			pos = start + 1
			continue
		}
		end := findTextBrowserTagEnd(source, start+1)
		if end < 0 {
			break
		}
		tag := source[start+1 : end]
		pos = end + 1
		href := strings.TrimSpace(htmlAttrValue(htmlTagAttribute(tag, "href")))
		if href == "" {
			continue
		}
		rel := " " + strings.ToLower(strings.Join(strings.Fields(htmlAttrValue(htmlTagAttribute(tag, "rel"))), " ")) + " "
		media := strings.TrimSpace(htmlAttrValue(htmlTagAttribute(tag, "media")))
		switch {
		case strings.Contains(rel, " modulepreload "):
			if media != "" && !webMediaBlockApplies(media) {
				continue
			}
			add(href, true)
		case strings.Contains(rel, " preload ") &&
			strings.EqualFold(strings.TrimSpace(htmlAttrValue(htmlTagAttribute(tag, "as"))), "script"):
			if media != "" && !webMediaBlockApplies(media) {
				continue
			}
			add(href, false)
		}
	}
	return scripts
}

// browserPrefetchScripts starts the raw markup's scripts downloading beside
// the style sheets and script pass, through the load's shared script cache.
// The prefetch stops as soon as the script pass stops (webScriptCache); a
// failed prefetch is not kept, so the pass can fetch the script again.
func browserPrefetchScripts(ctx context.Context, html string, pageURL *url.URL) {
	if pageURL == nil || !browserJavaScriptEnabled() {
		return
	}
	scripts := browserScanMarkupScripts(html, pageURL)
	if len(scripts) == 0 {
		return
	}
	if len(scripts) > browserPrefetchScriptsMax {
		scripts = scripts[:browserPrefetchScriptsMax]
	}
	cache := webLoadScriptCacheFor(ctx, pageURL)
	if cache == nil {
		return
	}
	specCtx := cache.startSpeculative(ctx)
	if specCtx == nil {
		return
	}
	page := pageURL.String()
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logWarn("browser", "script prefetch failed: %v", r)
			}
		}()
		slots := make(chan struct{}, 6)
		for _, script := range scripts {
			if browserRequestBlocked(page, script.url) {
				continue
			}
			select {
			case slots <- struct{}{}:
			case <-specCtx.Done():
				return
			}
			go func(script browserMarkupScript) {
				defer func() { <-slots }()
				defer func() {
					if r := recover(); r != nil {
						logWarn("browser", "script prefetch failed: %v", r)
					}
				}()
				if specCtx.Err() != nil {
					return
				}
				cache.prefetch(specCtx, script.url, script.module)
			}(script)
		}
	}()
}

// browserPrefetchMarkupImages starts the first pictures of the raw markup
// downloading into the load's picture cache while the style sheets and the
// script pass are still in flight, four at a time and under the preload byte
// budget. The preview and the finished page take those bytes (or wait for
// them) through webLoadImageBytes, so nothing is fetched twice; a Reload's
// fresh load and the per-site ad filter still apply.
func browserPrefetchMarkupImages(ctx context.Context, html string, pageURL *url.URL) {
	if pageURL == nil {
		return
	}
	srcs := browserScanMarkupImages(html, pageURL)
	if len(srcs) == 0 {
		return
	}
	page := pageURL.String()
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logWarn("browser", "image prefetch failed: %v", r)
			}
		}()
		var spent atomic.Int64
		slots := make(chan struct{}, 4)
		for _, src := range srcs {
			if browserRequestBlocked(page, src) {
				continue
			}
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			go func(address string) {
				defer func() { <-slots }()
				defer func() {
					if r := recover(); r != nil {
						logWarn("browser", "image prefetch failed: %v", r)
					}
				}()
				if spent.Add(browserPreloadImageBytes) > browserPreloadTotalBytes {
					spent.Add(-browserPreloadImageBytes)
					return
				}
				body := webLoadImageBytes(ctx, page, address, browserPreloadImageBytes)
				spent.Add(int64(len(body)) - browserPreloadImageBytes)
			}(src)
		}
	}()
}

// browserSheetMemoryKey is a sheet's place in the memory: its address, and
// whether ad filtering was off for the page — the imports a sheet folds in are
// filtered for the page that asked.
func browserSheetMemoryKey(pageURL, address string) string {
	if browserAdBlockOff(pageURL) {
		return address + "\x00off"
	}
	return address
}

// browserSheetRecall returns a sheet the reader fetched for a recent page.
func browserSheetRecall(ctx context.Context, pageURL, address string) (string, bool) {
	if webLoadFresh(ctx) || browserRequestBlocked(pageURL, address) {
		return "", false
	}
	key := browserSheetMemoryKey(pageURL, address)
	m := &browserSubresMemory
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.sheets[key]
	if e == nil {
		return "", false
	}
	if time.Since(e.at) > browserSubresTTL {
		delete(m.sheets, key)
		m.sheetBytes -= e.size
		return "", false
	}
	m.tick++
	e.used = m.tick
	return e.css, true
}

// browserSheetKeep remembers a fetched sheet for the next pages.
func browserSheetKeep(pageURL, address, css string) {
	if css == "" || len(css) > browserSheetMemoryMaxEntry {
		return
	}
	key := browserSheetMemoryKey(pageURL, address)
	m := &browserSubresMemory
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sheets == nil {
		m.sheets = make(map[string]*browserMemEntry, 32)
	}
	if old := m.sheets[key]; old != nil {
		m.sheetBytes -= old.size
	}
	m.tick++
	m.sheets[key] = &browserMemEntry{css: css, size: len(css), at: time.Now(), used: m.tick}
	m.sheetBytes += len(css)
	m.sheetBytes = browserMemTrim(m.sheets, m.sheetBytes, browserSheetMemoryCap)
}

// browserMemTrim drops the least recently used entries until total fits in
// limit, and returns the new total. The caller holds the memory's lock.
func browserMemTrim(entries map[string]*browserMemEntry, total, limit int) int {
	for total > limit && len(entries) > 0 {
		oldest, key := uint64(0), ""
		for k, e := range entries {
			if key == "" || e.used < oldest {
				oldest, key = e.used, k
			}
		}
		total -= entries[key].size
		delete(entries, key)
	}
	return total
}

// browserSheetMemoryClear forgets every remembered sheet: the Browser is
// letting its memory go (browserReleaseMemory). The HTTP cache goes too.
func browserSheetMemoryClear() {
	m := &browserSubresMemory
	m.mu.Lock()
	m.sheets = nil
	m.sheetBytes = 0
	m.mu.Unlock()
	browserHTTPCacheClear()
}

// webLoadImageBytes is fetchWebImageBytes through the load's picture cache and
// the HTTP cache: a picture the load already fetched is handed over, one being
// fetched is waited for, and a picture a recent page fetched is served or
// revalidated instead of downloaded again.
func webLoadImageBytes(ctx context.Context, pageURL, address string, maxBytes int64) []byte {
	if maxBytes <= 0 {
		return nil
	}
	lc := webLoadCachesFrom(ctx)
	if lc == nil {
		return fetchWebImageBytes(ctx, pageURL, address, maxBytes)
	}
	lc.mu.Lock()
	body, have := lc.images[address]
	wait, busy := lc.pending[address]
	if !have && !busy {
		if lc.pending == nil {
			lc.pending = make(map[string]chan struct{}, 16)
		}
		done := make(chan struct{})
		lc.pending[address] = done
		lc.mu.Unlock()
		body = fetchWebImageBytes(ctx, pageURL, address, maxBytes)
		lc.mu.Lock()
		if len(body) > 0 {
			lc.images[address] = body
		}
		delete(lc.pending, address)
		lc.mu.Unlock()
		close(done)
		return body
	}
	lc.mu.Unlock()
	if busy {
		// Another pass is fetching it: its result, or a try of our own when
		// that one failed (it may have had less of the budget to spend).
		select {
		case <-wait:
		case <-ctx.Done():
			return nil
		}
		lc.mu.Lock()
		body, have = lc.images[address]
		lc.mu.Unlock()
		if !have {
			return fetchWebImageBytes(ctx, pageURL, address, maxBytes)
		}
	}
	if int64(len(body)) > maxBytes {
		return nil
	}
	return body
}
