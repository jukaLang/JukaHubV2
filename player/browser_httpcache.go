package main

// browser_httpcache.go — a bounded HTTP cache for a page's subresources.
//
// httpcache.go serves a different job: a handful of feed and release-metadata
// URLs, kept only when they carry a validator. A page's pictures and sheets
// are larger, arrive in parallel and need Cache-Control freshness (max-age,
// no-cache, no-store), so this cache is its own store with its own budget.
//
// The reader already remembered style sheets and small pictures for fifteen
// minutes, but it could only serve them whole: a sheet or picture the site had
// changed stayed old until the entry fell out, and a page fetched past the
// entry's life paid for the file again even when nothing had changed. This is
// a small HTTP cache instead. It keeps the validators a response carries
// (ETag and Last-Modified), asks with If-None-Match / If-Modified-Since when
// the entry is stale, and reuses the bytes on 304. Cache-Control's max-age and
// no-cache, Expires and a Last-Modified heuristic decide freshness; no-store
// and Vary: * are never kept. The cache is per run and bounded (16 MiB on a
// PC, 8 MiB on a handheld, 4 MiB / 1 MiB for one file), so a news front page
// cannot grow it without end. Reload skips it, as the Reload button promises.

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	browserHTTPCachePCCap      = 16 << 20
	browserHTTPCachePCEntry    = 4 << 20
	browserHTTPCacheDeviceCap  = 8 << 20
	browserHTTPCacheDeviceSize = 1 << 20
	// browserHTTPFreshFallback is the freshness of a response with no
	// Cache-Control, Expires or Last-Modified. Browsers may use a heuristic;
	// a short one keeps a site's news front page from looking frozen.
	browserHTTPFreshFallback = 2 * time.Minute
)

type browserHTTPCacheEntry struct {
	body         []byte
	contentType  string
	etag         string
	lastModified string
	finalURL     *url.URL
	stored       time.Time
	freshFor     time.Duration
	noCache      bool
	used         uint64
}

type browserHTTPCacheState struct {
	sync.Mutex
	entries map[string]*browserHTTPCacheEntry
	bytes   int64
	tick    uint64
}

var browserHTTPCache browserHTTPCacheState

// browserHTTPCacheLimits are the cache's total and per-file byte limits.
func browserHTTPCacheLimits() (total, entry int) {
	if IsTrimuiDevice() {
		return browserHTTPCacheDeviceCap, browserHTTPCacheDeviceSize
	}
	return browserHTTPCachePCCap, browserHTTPCachePCEntry
}

// browserHTTPFreshness reads a response's lifetime: max-age first, then
// Expires, then a Last-Modified heuristic (a tenth of the file's age), and a
// short fallback. no-cache means "usable only after revalidation".
func browserHTTPFreshness(header http.Header, now time.Time) (time.Duration, bool) {
	cc := strings.ToLower(header.Get("Cache-Control"))
	noCache, immutable := false, false
	maxAge := time.Duration(-1)
	for _, part := range strings.Split(cc, ",") {
		d := strings.TrimSpace(part)
		switch {
		case d == "no-cache":
			noCache = true
		case d == "immutable":
			immutable = true
		case strings.HasPrefix(d, "max-age="):
			raw := strings.Trim(strings.TrimSpace(d[len("max-age="):]), `"`)
			if seconds, err := strconv.Atoi(raw); err == nil && seconds >= 0 {
				maxAge = time.Duration(seconds) * time.Second
			}
		}
	}
	if maxAge >= 0 {
		return maxAge, noCache
	}
	if immutable {
		return 24 * time.Hour, noCache
	}
	if expires := header.Get("Expires"); expires != "" {
		if t, err := http.ParseTime(expires); err == nil {
			d := t.Sub(now)
			if d < 0 {
				d = 0
			}
			return d, noCache
		}
	}
	if modified := header.Get("Last-Modified"); modified != "" {
		if t, err := http.ParseTime(modified); err == nil {
			d := now.Sub(t) / 10
			if d < time.Minute {
				d = time.Minute
			}
			if d > 24*time.Hour {
				d = 24 * time.Hour
			}
			return d, noCache
		}
	}
	return browserHTTPFreshFallback, noCache
}

// browserHTTPNoStore reports whether header forbids keeping the response.
func browserHTTPNoStore(header http.Header) bool {
	for _, part := range strings.Split(strings.ToLower(header.Get("Cache-Control")), ",") {
		if strings.TrimSpace(part) == "no-store" {
			return true
		}
	}
	return strings.TrimSpace(header.Get("Vary")) == "*"
}

// browserHTTPCacheRecall returns a stored response, fresh or stale. A stale
// one is still returned: its validators make the next request conditional.
func browserHTTPCacheRecall(address string, maxBytes int64) (browserHTTPCacheEntry, bool) {
	m := &browserHTTPCache
	m.Lock()
	defer m.Unlock()
	e := m.entries[address]
	if e == nil || len(e.body) == 0 || int64(len(e.body)) > maxBytes {
		return browserHTTPCacheEntry{}, false
	}
	m.tick++
	e.used = m.tick
	return *e, true
}

// browserHTTPCacheRefresh updates a stored entry from a 304's headers.
func browserHTTPCacheRefresh(address string, header http.Header) {
	m := &browserHTTPCache
	m.Lock()
	defer m.Unlock()
	e := m.entries[address]
	if e == nil {
		return
	}
	now := time.Now()
	if etag := header.Get("ETag"); etag != "" {
		e.etag = etag
	}
	if modified := header.Get("Last-Modified"); modified != "" {
		e.lastModified = modified
	}
	e.freshFor, e.noCache = browserHTTPFreshness(header, now)
	e.stored = now
	m.tick++
	e.used = m.tick
}

// browserHTTPCachePut keeps one 200 response when it may be cached.
func browserHTTPCachePut(address string, res browserHTTPFetched) {
	if len(res.Body) == 0 || browserHTTPNoStore(res.Header) {
		return
	}
	total, entryMax := browserHTTPCacheLimits()
	if len(res.Body) > entryMax {
		return
	}
	now := time.Now()
	freshFor, noCache := browserHTTPFreshness(res.Header, now)
	e := &browserHTTPCacheEntry{
		body:         res.Body,
		contentType:  res.ContentType,
		etag:         res.Header.Get("ETag"),
		lastModified: res.Header.Get("Last-Modified"),
		finalURL:     res.URL,
		stored:       now,
		freshFor:     freshFor,
		noCache:      noCache,
	}
	m := &browserHTTPCache
	m.Lock()
	defer m.Unlock()
	if m.entries == nil {
		m.entries = make(map[string]*browserHTTPCacheEntry, 32)
	}
	if old := m.entries[address]; old != nil {
		m.bytes -= int64(len(old.body))
	}
	m.tick++
	e.used = m.tick
	m.entries[address] = e
	m.bytes += int64(len(e.body))
	for m.bytes > int64(total) && len(m.entries) > 0 {
		oldest, key := uint64(0), ""
		for k, candidate := range m.entries {
			if key == "" || candidate.used < oldest {
				oldest, key = candidate.used, k
			}
		}
		m.bytes -= int64(len(m.entries[key].body))
		delete(m.entries, key)
	}
}

// browserHTTPCacheClear forgets every stored response: the Browser is letting
// its memory go, or a test starts from a clean cache.
func browserHTTPCacheClear() {
	m := &browserHTTPCache
	m.Lock()
	m.entries = nil
	m.bytes = 0
	m.Unlock()
}

// browserHTTPFetched is one response through the cache: the bytes, the headers
// a caller reads, and the URL after redirects (a sheet's url()s rebase against
// it).
type browserHTTPFetched struct {
	Body        []byte
	Header      http.Header
	ContentType string
	URL         *url.URL
}

// browserHTTPGetCached fetches a subresource through browser_httpcache.go.
// kind and accept shape the request like a browser's; keep decides whether a
// 200 is worth storing (an HTML error page served for an image is not). On a
// 304 it returns the stored body. Blocked addresses never touch the cache.
func browserHTTPGetCached(ctx context.Context, pageURL, address, kind, accept string, maxBytes int64,
	keep func(contentType string) bool) (browserHTTPFetched, bool) {
	if maxBytes <= 0 || browserRequestBlocked(pageURL, address) {
		return browserHTTPFetched{}, false
	}
	freshLoad := webLoadFresh(ctx)
	var hit browserHTTPCacheEntry
	var cached bool
	if !freshLoad {
		hit, cached = browserHTTPCacheRecall(address, maxBytes)
	}
	if cached && time.Since(hit.stored) < hit.freshFor && !hit.noCache {
		brwDevLogCached(kind, address, int64(len(hit.body)))
		return browserHTTPFetched{
			Body: hit.body, Header: http.Header{}, ContentType: hit.contentType, URL: hit.finalURL,
		}, true
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return browserHTTPFetched{}, false
	}
	browserChromeResource(req.Header, kind, accept, browserURL(pageURL), req.URL)
	// Google Fonts answers a browser with WOFF2 but a plain client with
	// TrueType, which the reader can open (webpage_webfont.go).
	webFontsSheetRequest(req)
	if cached && !freshLoad {
		if hit.etag != "" {
			req.Header.Set("If-None-Match", hit.etag)
		}
		if hit.lastModified != "" {
			req.Header.Set("If-Modified-Since", hit.lastModified)
		}
	}
	// The caller's context carries the per-fetch deadline; the client's own
	// is zero so a pooled connection is not cut short twice.
	client := browserHTTPClient(0)
	resp, err := client.Do(req)
	if err != nil {
		return browserHTTPFetched{}, false
	}
	defer resp.Body.Close()
	browserClientHintsNote(resp.Header, resp.Request.URL)
	if resp.StatusCode == http.StatusNotModified && cached {
		browserHTTPCacheRefresh(address, resp.Header)
		brwDevLogCached(kind, address, int64(len(hit.body)))
		return browserHTTPFetched{
			Body: hit.body, Header: resp.Header, ContentType: hit.contentType, URL: hit.finalURL,
		}, true
	}
	if resp.StatusCode != http.StatusOK {
		return browserHTTPFetched{}, false
	}
	if ct := strings.ToLower(resp.Header.Get("Content-Type")); ct != "" && !strings.Contains(ct, "image") &&
		!strings.Contains(ct, "css") && !strings.Contains(ct, "font") && !strings.Contains(ct, "octet-stream") {
		// Some servers omit a type; an explicit HTML/JSON type on a picture
		// or sheet is an error page, not a subresource.
		if kind == "image" || kind == "style" {
			return browserHTTPFetched{}, false
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || int64(len(body)) > maxBytes {
		return browserHTTPFetched{}, false
	}
	res := browserHTTPFetched{
		Body:        body,
		Header:      resp.Header.Clone(),
		ContentType: strings.ToLower(resp.Header.Get("Content-Type")),
		URL:         resp.Request.URL,
	}
	if len(body) > 0 && (keep == nil || keep(res.ContentType)) {
		browserHTTPCachePut(address, res)
	}
	return res, true
}
