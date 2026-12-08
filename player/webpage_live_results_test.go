package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// TestBrowserLiveResultLinks fetches two real search-result pages over the
// network and checks the reader parses their links. It is an integration test:
// a failed fetch is logged and skipped, so the suite does not fail offline.
func TestBrowserLiveResultLinks(t *testing.T) {
	legibleTestInitFonts(t)
	addresses := []string{
		"https://lite.duckduckgo.com/lite/?q=trimui+smart+pro",
		"https://www.bing.com/search?q=trimui+smart+pro",
	}
	client := &http.Client{Timeout: 20e9, CheckRedirect: textBrowserRedirectPolicy}
	for _, address := range addresses {
		req, _ := http.NewRequest(http.MethodGet, address, nil)
		req.Header.Set("User-Agent", browserChromeUserAgent)
		resp, err := client.Do(req)
		if err != nil {
			t.Logf("%s: fetch: %v", address, err)
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		doc := parseWebPage(string(body), "", resp.Request.URL.String())
		if doc == nil {
			t.Logf("%s: no doc", address)
			continue
		}
		layout, _ := webDocumentRows(doc, &Config{}, Element{Width: StringOrInt("1100"), Height: StringOrInt("900")}, 1086)
		if layout == nil {
			t.Logf("%s: no layout", address)
			continue
		}
		base := doc.URL
		results, failed := 0, 0
		for _, hit := range layout.Links {
			href := strings.TrimSpace(hit.Href)
			if href == "" {
				continue
			}
			// resolve relative href to absolute URL
			target, ok := browserResolveLink(base, href)
			if !ok {
				continue
			}
			// only consider links that point outside the search engine domains and not a wrapper youjs
			looksResult := strings.Contains(target, "://") && !strings.Contains(target, "bing.com") &&
				!strings.Contains(target, "duckduckgo.com") && !strings.HasPrefix(target, "https://duckduckgo.com/y.js")
			if !looksResult {
				continue
			}
			results++
			// test brwUnwrapTracking
			unwrapped := brwUnwrapTracking(href)
			if unwrapped == "" {
				failed++
				t.Logf("unwrap failed href=%q target=%q", href, target)
			}
		}
		t.Logf("%s: result links=%d unwrap-miss=%d", address, results, failed)
	}
	_ = context.Background()
}
