package main

// browser_hints.go — the <link> hints a page puts in its head.
//
// A browser reads rel="preconnect" and rel="dns-prefetch" as permission to open
// the connection (or look up the name) before the page needs it, and
// rel="preload" as an instruction to fetch a file now. The reader used to wait
// for the parse, the stylesheet pass or the first paint to start any of them,
// which on handheld Wi-Fi is most of a page's delay: a news front page
// connects to six ad and image hosts, and a font preload usually arrives only
// after the scripts have run.
//
// The scanner reads the raw markup before the script pass, so it sees the same
// hints a browser's preload scanner does. Blocked ad and tracker hosts are
// skipped before a connection is opened; every warm has a short deadline and
// no failure can affect the page. Images named by a preload are also recorded
// on the document, so the image pass fetches them even when they are below the
// fold (webImageFetchPlan).

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

const (
	browserPreconnectMax   = 8
	browserDNSPrefetchMax  = 8
	browserPreloadMax      = 12
	browserPreconnectTime  = 4 * time.Second
	browserDNSPrefetchTime = 3 * time.Second
	// One preload is bounded like a page picture; all of them together may
	// take no more than an eighth of the reader's picture allowance per page.
	browserPreloadImageBytes = 4 << 20
	browserPreloadTotalBytes = 8 << 20
)

// browserLinkHint is one usable <link> hint: its rel, its resolved address and
// its preload type ("" unless rel is preload).
type browserLinkHint struct {
	rel string
	url string
	as  string
}

// browserScanLinkHints lists the preconnect, dns-prefetch and preload hints in
// source, in document order. It skips comments and raw script/style text, as
// webLinkedStylesheets does, so a string literal is never mistaken for a link.
func browserScanLinkHints(source string, base *url.URL) []browserLinkHint {
	if base == nil {
		return nil
	}
	var hints []browserLinkHint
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
		if raw := webLinkScanRawTag(source, start); raw != "" {
			end := findTextBrowserTagEnd(source, start+1)
			if end < 0 {
				break
			}
			_, pos, _ = webRawElement(source, end+1, raw)
			continue
		}
		if len(source)-start < 5 || !strings.EqualFold(source[start+1:start+5], "link") ||
			(len(source)-start > 5 && isWebIdentByte(source[start+5])) {
			pos = start + 1
			continue
		}
		end := findTextBrowserTagEnd(source, start+1)
		if end < 0 {
			break
		}
		tag := source[start+1 : end]
		pos = end + 1
		rel := " " + strings.ToLower(strings.Join(strings.Fields(htmlAttrValue(htmlTagAttribute(tag, "rel"))), " ")) + " "
		href := strings.TrimSpace(htmlAttrValue(htmlTagAttribute(tag, "href")))
		if href == "" {
			continue
		}
		as := strings.ToLower(strings.TrimSpace(htmlAttrValue(htmlTagAttribute(tag, "as"))))
		media := strings.TrimSpace(htmlAttrValue(htmlTagAttribute(tag, "media")))
		switch {
		case strings.Contains(rel, " preconnect "):
			if u, ok := browserHintURL(base, href); ok {
				hints = append(hints, browserLinkHint{rel: "preconnect", url: u.Scheme + "://" + u.Host})
			}
		case strings.Contains(rel, " dns-prefetch "):
			if u, ok := browserHintURL(base, href); ok {
				hints = append(hints, browserLinkHint{rel: "dns-prefetch", url: u.Scheme + "://" + u.Host})
			}
		case strings.Contains(rel, " modulepreload "):
			if media != "" && !webMediaBlockApplies(media) {
				continue
			}
			if u, ok := browserHintURL(base, href); ok {
				hints = append(hints, browserLinkHint{rel: "modulepreload", url: u.String(), as: "script"})
			}
		case strings.Contains(rel, " preload "):
			if as != "image" && as != "style" && as != "font" && as != "script" {
				continue
			}
			// A hint limited to print or a non-matching width spends the
			// reader's connection on a file the screen will not use.
			if media != "" && !webMediaBlockApplies(media) {
				continue
			}
			if as == "image" {
				// imagesrcset names the rendition a browser would pick, and
				// imagesizes the slot it is picked for. Use both so the
				// preload is the file the <img> will actually draw.
				if set := strings.TrimSpace(htmlAttrValue(htmlTagAttribute(tag, "imagesrcset"))); set != "" {
					sizes := strings.TrimSpace(htmlAttrValue(htmlTagAttribute(tag, "imagesizes")))
					pick := ""
					if sizes != "" {
						pick = webSrcsetPickSized(set, sizes)
					} else {
						pick = webSrcsetPick(set, webSrcsetTargetWidth)
					}
					if pick != "" {
						href = pick
					}
				}
			}
			if u, ok := browserHintURL(base, href); ok {
				hints = append(hints, browserLinkHint{rel: "preload", url: u.String(), as: as})
			}
		}
	}
	return hints
}

// browserHintURL resolves a hint's href against the page. Only http and https
// addresses without credentials are usable.
func browserHintURL(base *url.URL, raw string) (*url.URL, bool) {
	ref, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, false
	}
	u := base.ResolveReference(ref)
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return nil, false
	}
	u.Fragment = ""
	return u, true
}

// browserPreloadImageSet is the image addresses the page preloaded. The image
// pass fetches them even below the fold, because the author asked for them.
func browserPreloadImageSet(hints []browserLinkHint) map[string]bool {
	var set map[string]bool
	for _, h := range hints {
		if h.rel == "preload" && h.as == "image" && h.url != "" {
			if set == nil {
				set = make(map[string]bool, 4)
			}
			set[h.url] = true
		}
	}
	return set
}

// browserStartLinkHints warms what the hints name, in the background and under
// short deadlines: connections and DNS for preconnect/dns-prefetch, bytes for
// preload. It returns at once; a failed warm is silent.
func browserStartLinkHints(ctx context.Context, pageURL *url.URL, hints []browserLinkHint) {
	if pageURL == nil || len(hints) == 0 {
		return
	}
	page := pageURL.String()
	var preloadBytes atomic.Int64
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logWarn("browser", "link hint pass failed: %v", r)
			}
		}()
		// Separate pools: a slow preconnect must not hold the preloads, and a
		// large preload must not hold every connection warm.
		preconnectSlots := make(chan struct{}, 4)
		dnsSlots := make(chan struct{}, 4)
		preloadSlots := make(chan struct{}, 4)
		run := func(slots chan struct{}, fn func()) {
			go func() {
				select {
				case slots <- struct{}{}:
				case <-ctx.Done():
					return
				}
				defer func() { <-slots }()
				defer func() {
					if r := recover(); r != nil {
						logWarn("browser", "link hint failed: %v", r)
					}
				}()
				fn()
			}()
		}
		preconnect := make(map[string]bool)
		dns := make(map[string]bool)
		preload := make(map[string]bool)
		warmScript := func(address string, module bool) {
			if !browserJavaScriptEnabled() || browserRequestBlocked(page, address) {
				return
			}
			run(preloadSlots, func() {
				cache := webLoadScriptCacheFor(ctx, pageURL)
				if cache == nil {
					return
				}
				specCtx := cache.startSpeculative(ctx)
				if specCtx == nil || specCtx.Err() != nil {
					return
				}
				cache.prefetch(specCtx, address, module)
			})
		}
		for _, h := range hints {
			switch h.rel {
			case "preconnect":
				if len(preconnect) >= browserPreconnectMax || preconnect[h.url] || h.url == "" {
					continue
				}
				if pageURL.Scheme == "https" && !strings.HasPrefix(h.url, "https://") {
					continue
				}
				if browserRequestBlocked(page, h.url+"/") {
					continue
				}
				preconnect[h.url] = true
				origin := h.url
				run(preconnectSlots, func() { browserPreconnect(ctx, pageURL, origin) })
			case "dns-prefetch":
				if len(dns) >= browserDNSPrefetchMax || dns[h.url] || h.url == "" {
					continue
				}
				if browserRequestBlocked(page, h.url+"/") {
					continue
				}
				dns[h.url] = true
				origin := h.url
				run(dnsSlots, func() { browserDNSPrefetch(ctx, origin) })
			case "modulepreload":
				if len(preload) >= browserPreloadMax || preload["script "+h.url] || h.url == "" {
					continue
				}
				preload["script "+h.url] = true
				warmScript(h.url, true)
			case "preload":
				if len(preload) >= browserPreloadMax || preload[h.as+" "+h.url] {
					continue
				}
				preload[h.as+" "+h.url] = true
				address, as := h.url, h.as
				switch as {
				case "image":
					if browserRequestBlocked(page, address) {
						continue
					}
					run(preloadSlots, func() {
						// Reserve the worst case before the download, then hand
						// back what the picture did not use. Reading the total
						// after the fetch let four concurrent preloads pass the
						// same old check and overshoot it.
						if preloadBytes.Add(browserPreloadImageBytes) > browserPreloadTotalBytes {
							preloadBytes.Add(-browserPreloadImageBytes)
							return
						}
						body := webLoadImageBytes(ctx, page, address, browserPreloadImageBytes)
						preloadBytes.Add(int64(len(body)) - browserPreloadImageBytes)
					})
				case "style":
					if browserRequestBlocked(page, address) {
						continue
					}
					run(preloadSlots, func() { webCachedStylesheet(ctx, page, address) })
				case "script":
					warmScript(address, false)
				case "font":
					if browserRequestBlocked(page, address) {
						continue
					}
					run(preloadSlots, func() {
						_, fileCap, totalCap, _ := webFontLimits()
						webFontLoad(ctx, page, []string{address}, fileCap, totalCap)
					})
				}
			}
		}
	}()
}

// browserPreconnect opens a connection to origin and keeps it in the shared
// transport's pool. A HEAD of the origin is the portable way to do it with
// net/http: it costs one round trip, and the TLS connection is then reused by
// the page's own stylesheet and picture requests. The client has no cookie
// jar and sends no navigation headers: a hint is not a visit, so a page
// cannot use it to send a host its cookies, store a new one, or count a page
// view as the reader's own.
func browserPreconnect(parent context.Context, pageURL *url.URL, origin string) {
	if pageURL == nil || (pageURL.Scheme == "https" && !strings.HasPrefix(origin, "https://")) {
		return
	}
	ctx, cancel := context.WithTimeout(parent, browserPreconnectTime)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, origin+"/", nil)
	if err != nil {
		return
	}
	browserChromeResource(req.Header, "empty", "*/*", pageURL, req.URL)
	client := &http.Client{Transport: browserCompressedTransport(browserSharedTransport())}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
}

// browserDNSPrefetch looks a host up so the page's later request finds the
// answer in the resolver's cache.
func browserDNSPrefetch(parent context.Context, origin string) {
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" {
		return
	}
	ctx, cancel := context.WithTimeout(parent, browserDNSPrefetchTime)
	defer cancel()
	_, _ = net.DefaultResolver.LookupHost(ctx, u.Hostname())
}
