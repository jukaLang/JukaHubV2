package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestZZIGLive(t *testing.T) {
	if os.Getenv("JH_IG_LIVE") == "" {
		t.Skip("set JH_IG_LIVE=1")
	}
	cases := []struct{ name, url string }{
		{"profile", "https://www.instagram.com/instagram/"},
		{"reels", "https://www.instagram.com/reels/"},
	}
	for _, tc := range cases {
		ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
		client := browserHTTPClient(75 * time.Second)
		client.CheckRedirect = textBrowserRedirectPolicy
		fetched, err := fetchTextBrowserDocumentWithRetry(ctx, client, browserNavigation{URL: tc.url, Context: ctx})
		if err != nil {
			t.Logf("%s fetch: %v", tc.name, err)
			cancel()
			continue
		}
		pageURL := fetched.URL
		html := stripBlockedWebScripts(string(fetched.Body), pageURL)
		gen := webJSLoadGeneration()
		webJSNotePageServer(gen, pageURL, fetched.Server)
		ctx = webWithLoadCaches(ctx, false)
		browserPrefetchSheets(ctx, html, pageURL)
		linkHints := browserScanLinkHints(html, pageURL)
		browserStartLinkHints(ctx, pageURL, linkHints)
		webJSSetSheetSource(gen, func(page, address string) string {
			wait, c := context.WithTimeout(ctx, webJSSheetWait)
			defer c()
			return webCachedStylesheet(wait, page, address)
		})
		start := time.Now()
		res := webJSRunPageFor(html, pageURL, gen, time.Now().Add(40*time.Second))
		webJSSetSheetSource(gen, nil)
		src := res.HTML
		if !res.Serialized {
			src = webDOMRendererMarkup(src)
		}
		cleaned, _ := webRemoveAds(src, pageURL.String())
		src = cleaned
		out := filepath.Join(os.TempDir(), "ig_capture_"+tc.name+".html")
		if err := os.WriteFile(out, []byte(src), 0o644); err != nil {
			t.Errorf("write: %v", err)
		}
		t.Logf("%s ran=%v ser=%v dur=%v len=%d", tc.name, res.Ran, res.Serialized, time.Since(start), len(src))
		for _, needle := range []string{"684M", "Get the full experience", "Come on ladies", "onepoundfishofficial"} {
			if i := strings.Index(src, needle); i >= 0 {
				t.Logf("%s around %q: %s", tc.name, needle, truncate(strings.ReplaceAll(src[max(0, i-350):min(len(src), i+350)], "><", ">\n<"), 900))
			}
		}
		cancel()
	}
}
