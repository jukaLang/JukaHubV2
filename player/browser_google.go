package main

// browser_google.go — Google's home page and web search, served to the reader.
//
// Google's /search route answers a client without a full browser with a robot
// check and no results (browser_engines.go). Its document research endpoint,
// POST /document/d/{id}/explore/search on docs.google.com, is a plain form
// request that returns general web results as JSON with no login, script or
// special browser identity. The reader uses that endpoint for google.com
// search URLs and builds a small results page its own layout engine draws.
//
// The home page gets the same reader page: Google's real home relies on
// scripts to hide its panels and place its search box, so on this reader it
// turned into a broken pile of panels and a clipped field. The clean page
// keeps the logo, the search form and the usual links, and the form sends its
// words to /search, where the results page takes over.
//
// If the endpoint refuses or answers with something other than its JSON
// message, the load falls back to the ordinary Google request, so the wall
// card stays the way out when Google changes its answer.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// googleSearchLogo is Google's own logo image, the same one its home page
	// uses.
	googleSearchLogo = "https://www.google.com/images/branding/googlelogo/1x/googlelogo_color_272x92dp.png"
	// googleDocsSearchTimeout bounds the whole result request, including a
	// failover to another document.
	googleDocsSearchTimeout = 8 * time.Second
	// googleDocsSearchMaxBody bounds the JSON answer read from the endpoint.
	googleDocsSearchMaxBody = 1 << 20
	// googleDocsSearchCount is the results asked for per page.
	googleDocsSearchCount = 10
)

// googleDocsSearchDocPool holds public document IDs that passed a live search.
// The endpoint takes one as request context; the document's contents do not
// scope the search. They can stop being available, so a failed ID moves to the
// next one.
var googleDocsSearchDocPool = []string{
	"1RvhQAEIrVLHbyNnuaT99-6u9ZUMp7BfkPupT2LAZK7w",
	"10QkXwiZfBL7wBKHHFslooXvGDKHA75jkkgiIXuKFryM",
	"1HtTI0rJEGP_MSf6eO87aCmx_tzpovPAAg7U2Zxwm8FE",
}

var googleDocsSearchPref struct {
	sync.Mutex
	index int
}

// googleDocsSearchHit is one organic result of the endpoint.
type googleDocsSearchHit struct {
	URL     string
	Title   string
	Snippet string
}

// googleReaderHTML returns a reader page for a Google home or web search URL,
// and whether the URL was one. A false result leaves the normal load alone.
func googleReaderHTML(ctx context.Context, address string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u == nil {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if !brwIsGoogleHost(host) {
		return "", false
	}
	origin := u.Scheme + "://" + u.Host
	path := strings.TrimSuffix(u.Path, "/")
	if path == "" || path == "/webhp" {
		if strings.TrimSpace(u.Query().Get("q")) == "" {
			return googleHomeReaderHTML(origin), true
		}
	}
	if path != "/search" {
		return "", false
	}
	q := strings.TrimSpace(u.Query().Get("q"))
	if q == "" {
		return "", false
	}
	// Image, video, news and book tabs use their own page; only web results
	// come from this endpoint.
	if strings.TrimSpace(u.Query().Get("tbm")) != "" {
		return "", false
	}
	start := googleSearchStart(u.Query().Get("start"))
	results, ok := googleDocsSearch(ctx, q, start)
	if !ok {
		return "", false
	}
	return googleResultsReaderHTML(origin, q, start, results), true
}

// googleSearchStart reads a result page offset from Google's start parameter.
func googleSearchStart(raw string) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return 0
	}
	const maxStart = 20 * googleDocsSearchCount
	if n > maxStart {
		n = maxStart
	}
	return n
}

// googleDocsCursor encodes the endpoint's page cursor: base64 of protobuf
// field 1 (offset) as an unsigned varint. Offset 0 is "CAA=" and 10 is "CAo=".
func googleDocsCursor(offset int) string {
	b := []byte{0x08}
	for offset >= 0x80 {
		b = append(b, byte(offset)|0x80)
		offset >>= 7
	}
	b = append(b, byte(offset))
	return base64.StdEncoding.EncodeToString(b)
}

// googleDocsSearch asks Google's document research endpoint for one page of
// results, moving to another public document when one answers that it is not
// available. It gives up on context errors, redirects and rate limits rather
// than cycling the pool.
func googleDocsSearch(parent context.Context, query string, start int) ([]googleDocsSearchHit, bool) {
	ctx, cancel := context.WithTimeout(parent, googleDocsSearchTimeout)
	defer cancel()
	pool := googleDocsSearchDocPool
	if len(pool) == 0 {
		return nil, false
	}
	googleDocsSearchPref.Lock()
	first := googleDocsSearchPref.index
	googleDocsSearchPref.Unlock()
	if first < 0 || first >= len(pool) {
		first = 0
	}
	for attempt := 0; attempt < len(pool); attempt++ {
		if ctx.Err() != nil {
			return nil, false
		}
		idx := (first + attempt) % len(pool)
		hits, ok, next := googleDocsSearchOne(ctx, pool[idx], query, start)
		if ok {
			googleDocsSearchPref.Lock()
			googleDocsSearchPref.index = idx
			googleDocsSearchPref.Unlock()
			return hits, true
		}
		if !next {
			return nil, false
		}
	}
	return nil, false
}

// googleDocsSearchOne makes one endpoint request. next is true when another
// document in the pool may work.
func googleDocsSearchOne(ctx context.Context, docID, query string, start int) (hits []googleDocsSearchHit, ok bool, next bool) {
	payload, err := json.Marshal([]interface{}{
		"documentsuggest.search.search_request",
		query,
		[]interface{}{googleDocsSearchCount, googleDocsCursor(start)},
		[]interface{}{"en", "en"},
		1,
	})
	if err != nil {
		return nil, false, false
	}
	form := url.Values{"request": {string(payload)}}.Encode()
	endpoint := "https://docs.google.com/document/d/" + url.PathEscape(docID) + "/explore/search"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form))
	if err != nil {
		return nil, false, false
	}
	browserChromeIdentity(req.Header)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	client := browserHTTPClient(googleDocsSearchTimeout)
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false, false
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, false, false
	}
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			return nil, false, false
		}
		return nil, false, resp.StatusCode >= 500 || resp.StatusCode == http.StatusUnauthorized ||
			resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, googleDocsSearchMaxBody))
	if err != nil {
		return nil, false, false
	}
	hits, ok = googleDocsParseSearchResponse(body)
	if !ok {
		return nil, false, true
	}
	return hits, true, false
}

// googleDocsParseSearchResponse reads the endpoint's JSON message. ok is false
// for HTML, malformed JSON or a different message, so an error page never
// becomes an empty result list. A valid message with no records is a genuine
// zero-result search.
func googleDocsParseSearchResponse(body []byte) ([]googleDocsSearchHit, bool) {
	s := strings.TrimSpace(string(body))
	if strings.HasPrefix(s, ")]}'") {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		} else {
			s = s[len(")]}'"):]
		}
		s = strings.TrimSpace(s)
	}
	var root []json.RawMessage
	if err := json.Unmarshal([]byte(s), &root); err != nil || len(root) == 0 {
		return nil, false
	}
	var message []json.RawMessage
	if err := json.Unmarshal(root[0], &message); err != nil || len(message) == 0 {
		return nil, false
	}
	var name string
	if err := json.Unmarshal(message[0], &name); err != nil || name != "documentsuggest.search.search_response" {
		return nil, false
	}
	if len(message) < 2 || bytes.Equal(bytes.TrimSpace(message[1]), []byte("null")) {
		return []googleDocsSearchHit{}, true
	}
	var records []json.RawMessage
	if err := json.Unmarshal(message[1], &records); err != nil {
		return nil, false
	}
	hits := make([]googleDocsSearchHit, 0, len(records))
	seen := map[string]bool{}
	for _, record := range records {
		var fields []json.RawMessage
		if err := json.Unmarshal(record, &fields); err != nil || len(fields) == 0 {
			continue
		}
		var item []json.RawMessage
		if err := json.Unmarshal(fields[0], &item); err != nil || len(item) < 2 {
			continue
		}
		var link, title, snippet string
		if err := json.Unmarshal(item[0], &link); err != nil {
			continue
		}
		if err := json.Unmarshal(item[1], &title); err != nil {
			continue
		}
		if len(item) > 2 {
			_ = json.Unmarshal(item[2], &snippet)
		}
		link = strings.TrimSpace(link)
		u, err := url.Parse(link)
		if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			continue
		}
		if seen[link] {
			continue
		}
		seen[link] = true
		title = strings.TrimSpace(title)
		if title == "" {
			title = strings.TrimPrefix(u.Host, "www.")
		}
		hits = append(hits, googleDocsSearchHit{
			URL:     link,
			Title:   title,
			Snippet: strings.TrimSpace(snippet),
		})
	}
	return hits, true
}

// googleHomeReaderHTML is the clean Google start page: logo, search form and
// the links a visitor expects, without the panels and popups its scripts
// place.
func googleHomeReaderHTML(origin string) string {
	search := html.EscapeString(origin + "/search")
	home := html.EscapeString(origin + "/")
	logo := html.EscapeString(googleSearchLogo)
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8">`)
	b.WriteString(`<meta name="viewport" content="width=device-width, initial-scale=1">`)
	b.WriteString(`<title>Google</title><style data-jh-google>`)
	b.WriteString(`body{margin:0;background:#fff;color:#202124;font-family:Arial,Helvetica,sans-serif;font-size:18px}`)
	b.WriteString(`.gpage{max-width:760px;margin:0 auto;padding:0 24px}`)
	b.WriteString(`.gtop{text-align:right;padding:16px 0;font-size:16px}`)
	b.WriteString(`.gtop a{color:#202124;margin-left:20px;text-decoration:none}`)
	b.WriteString(`.ghome{padding:56px 0 40px;text-align:center}`)
	b.WriteString(`.ghome img{width:272px;height:92px}`)
	b.WriteString(`.gform{display:block;width:100%;max-width:620px;margin:28px auto 0;text-align:center}`)
	b.WriteString(`.gq{display:block;width:100%;box-sizing:border-box;height:48px;padding:0 20px;border:1px solid #dfe1e5;border-radius:24px;background:#fff;color:#202124;font-size:18px}`)
	b.WriteString(`.gbtn{display:inline-block;margin-top:12px;padding:12px 24px;border:1px solid #dfe1e5;border-radius:4px;background:#f8f9fa;color:#3c4043;font-size:16px;font-weight:bold}`)
	b.WriteString(`.ghint{color:#70757a;font-size:14px;margin-top:18px}`)
	b.WriteString(`.gfoot{text-align:center;padding:24px 0 30px;border-top:1px solid #dadce0;color:#70757a;font-size:15px}`)
	b.WriteString(`.gfoot a{color:#70757a;margin:0 10px;text-decoration:none}`)
	b.WriteString(`</style></head><body><div class="gpage">`)
	b.WriteString(`<div class="gtop"><a href="https://mail.google.com/">Gmail</a><a href="` + html.EscapeString(origin+"/imghp?hl=en") + `">Images</a><a href="https://accounts.google.com/">Sign in</a></div>`)
	b.WriteString(`<div class="ghome"><a href="` + home + `"><img src="` + logo + `" alt="Google" width="272" height="92"></a>`)
	b.WriteString(`<form class="gform" action="` + search + `" method="get"><input type="hidden" name="hl" value="en">`)
	b.WriteString(`<input class="gq" type="text" name="q" placeholder="Search Google" aria-label="Search">`)
	b.WriteString(`<input class="gbtn" type="submit" value="Google Search"></form>`)
	b.WriteString(`<div class="ghint">Search the web with Google</div></div>`)
	b.WriteString(`<div class="gfoot"><a href="https://about.google/">About</a><a href="https://ads.google.com/">Advertising</a><a href="https://www.google.com/search/howsearchworks/">How Search works</a><a href="https://policies.google.com/privacy">Privacy</a><a href="https://policies.google.com/terms">Terms</a><a href="https://www.google.com/preferences">Settings</a></div>`)
	b.WriteString(`</div></body></html>`)
	return b.String()
}

// googleResultsReaderHTML builds the results page for one search page.
func googleResultsReaderHTML(origin, query string, start int, hits []googleDocsSearchHit) string {
	search := html.EscapeString(origin + "/search")
	home := html.EscapeString(origin + "/")
	logo := html.EscapeString(googleSearchLogo)
	title := html.EscapeString(query + " - Google Search")
	queryAttr := html.EscapeString(query)
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8">`)
	b.WriteString(`<meta name="viewport" content="width=device-width, initial-scale=1">`)
	b.WriteString(`<title>` + title + `</title><style data-jh-google>`)
	b.WriteString(`body{margin:0;background:#fff;color:#202124;font-family:Arial,Helvetica,sans-serif;font-size:18px;line-height:1.45}`)
	b.WriteString(`.gpage{max-width:760px;margin:0 auto;padding:0 24px}`)
	b.WriteString(`.gtop{padding:18px 0 14px;border-bottom:1px solid #dadce0}`)
	b.WriteString(`.gtop img{width:104px;height:36px}`)
	b.WriteString(`.gform{display:block;margin-top:12px;text-align:center}`)
	b.WriteString(`.gq{display:block;width:100%;box-sizing:border-box;height:44px;padding:0 18px;border:1px solid #dfe1e5;border-radius:22px;background:#fff;color:#202124;font-size:18px}`)
	b.WriteString(`.gbtn{display:inline-block;margin-top:10px;padding:10px 18px;border:1px solid #dfe1e5;border-radius:4px;background:#f8f9fa;color:#3c4043;font-size:16px;font-weight:bold}`)
	b.WriteString(`.gmeta{color:#70757a;font-size:15px;padding:14px 0 4px}`)
	b.WriteString(`.gres{padding:18px 0;border-bottom:1px solid #ebebeb}`)
	b.WriteString(`.gsite{color:#4d5156;font-size:14px;line-height:1.3}`)
	b.WriteString(`.gres h2{margin:4px 0 6px;font-size:22px;line-height:1.3;font-weight:bold}`)
	b.WriteString(`.gres h2 a{color:#1a0dab;text-decoration:none}`)
	b.WriteString(`.gsnip{margin:4px 0 0;color:#4d5156;font-size:16px}`)
	b.WriteString(`.gpager{padding:24px 0 40px;text-align:center;font-size:18px;font-weight:bold}`)
	b.WriteString(`.gpager a{color:#1a0dab;text-decoration:none;margin:0 12px}`)
	b.WriteString(`.gempty{padding:28px 0;color:#4d5156}`)
	b.WriteString(`</style></head><body><div class="gpage">`)
	b.WriteString(`<div class="gtop"><a href="` + home + `"><img src="` + logo + `" alt="Google" width="104" height="36"></a>`)
	b.WriteString(`<form class="gform" action="` + search + `" method="get"><input type="hidden" name="hl" value="en">`)
	b.WriteString(`<input class="gq" type="text" name="q" value="` + queryAttr + `" placeholder="Search Google" aria-label="Search">`)
	b.WriteString(`<input class="gbtn" type="submit" value="Search"></form></div>`)
	b.WriteString(`<div class="gmeta">Results for <b>` + html.EscapeString(query) + `</b></div>`)
	if len(hits) == 0 {
		b.WriteString(`<div class="gempty">No results found for <b>` + html.EscapeString(query) + `</b>. Check the spelling or try other words.</div>`)
	} else {
		for _, hit := range hits {
			b.WriteString(`<div class="gres"><div class="gsite">` + html.EscapeString(googleResultSite(hit.URL)) + `</div>`)
			b.WriteString(`<h2><a href="` + html.EscapeString(hit.URL) + `">` + html.EscapeString(hit.Title) + `</a></h2>`)
			if hit.Snippet != "" {
				b.WriteString(`<p class="gsnip">` + html.EscapeString(hit.Snippet) + `</p>`)
			}
			b.WriteString(`</div>`)
		}
	}
	var pager []string
	if start > 0 {
		prev := start - googleDocsSearchCount
		if prev < 0 {
			prev = 0
		}
		pager = append(pager, `<a href="`+html.EscapeString(googleSearchPageURL(origin, query, prev))+`">Previous</a>`)
	}
	if len(hits) >= googleDocsSearchCount {
		pager = append(pager, `<a href="`+html.EscapeString(googleSearchPageURL(origin, query, start+googleDocsSearchCount))+`">Next page</a>`)
	}
	if len(pager) > 0 {
		b.WriteString(`<div class="gpager">` + strings.Join(pager, " ") + `</div>`)
	}
	b.WriteString(`</div></body></html>`)
	return b.String()
}

// googleSearchPageURL is the address of another page of the same search. The
// load turns this address back into an endpoint request (googleReaderHTML).
func googleSearchPageURL(origin, query string, start int) string {
	u := fmt.Sprintf("%s/search?q=%s&hl=en", origin, url.QueryEscape(query))
	if start > 0 {
		u += "&start=" + strconv.Itoa(start)
	}
	return u
}

// googleResultSite is the short line above a result title: the host without
// www, then the path's parts joined by "›", as Google shows it.
func googleResultSite(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u == nil {
		return raw
	}
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	site := host
	if p := strings.Trim(u.Path, "/"); p != "" {
		parts := strings.Split(p, "/")
		if len(parts) > 3 {
			parts = parts[:3]
		}
		site += " › " + strings.Join(parts, " › ")
	}
	return googleShortRunes(site, 84)
}

func googleShortRunes(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	count := 0
	for i := range s {
		if count == limit {
			return s[:i] + "…"
		}
		count++
	}
	return s
}
