package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestZZIGHomeProbe(t *testing.T) {
	if os.Getenv("JH_IG_LIVE") == "" {
		t.Skip("set JH_IG_LIVE=1")
	}
	address := "https://www.instagram.com/"
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client := browserHTTPClient(90 * time.Second)
	client.CheckRedirect = textBrowserRedirectPolicy
	fetched, err := fetchTextBrowserDocumentWithRetry(ctx, client, browserNavigation{URL: address, Context: ctx})
	if err != nil {
		t.Fatalf("fetch: %v", err)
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
	logArticle := func(label, markup string) {
		lower := asciiLower(markup)
		at := strings.Index(lower, "<article")
		if at < 0 {
			t.Logf("%s: no <article>, len=%d svg=%d", label, len(markup), strings.Count(lower, "<svg"))
			return
		}
		end := strings.Index(lower[at:], "</article>")
		snippet := markup[at:]
		if end >= 0 {
			snippet = markup[at : at+end+len("</article>")]
		}
		if len(snippet) > 2500 {
			snippet = snippet[:2500]
		}
		t.Logf("%s: article at=%d len=%d svg=%d openIG=%v closeFriends=%v ariaIG=%v wordmark=%v",
			label, at, len(snippet), strings.Count(asciiLower(snippet), "<svg"),
			strings.Contains(asciiLower(snippet), "open instagram"),
			strings.Contains(asciiLower(snippet), "close friends"),
			strings.Contains(asciiLower(snippet), `aria-label="instagram"`),
			strings.Contains(snippet, "jh-ig-wordmark"))
		t.Logf("%s article=%s", label, snippet)
	}
	logArticle("before-clean", src)
	src, _ = webRemoveAds(src, pageURL.String())
	logArticle("after-clean", src)
	src = webExpandInlineCSSImportsContext(ctx, src, pageURL)
	pageSheets := fetchWebStylesheetBlocksContext(ctx, src, pageURL)
	doc := parseWebPageWithLinkedSheets(src, webReaderCleanCSS(pageURL.String()), pageURL.String(), pageSheets)
	if doc == nil {
		t.Fatalf("nil doc")
	}
	fetchWebImages(doc)
	h := newHeadlessBrowser(t)
	variable := "zz_ig_home_live"
	h.elem.Variable = variable
	setBrowserDocument(variable, doc)
	layout := browserPageLayout(h.config, h.elem)
	if layout != nil {
		h.paintPage(doc, layout, 0)
		h.rasterize("zz_ig_home_live")
		t.Logf("layout rows=%d imgs=%d borders=%d svgInline=%d", len(layout.Rows), len(layout.Images), len(layout.Rects), len(doc.SVGInline))
		for _, r := range layout.Rects {
			if r.IsBorder {
				t.Logf("border rect=%+v color=%+v style=%d", r.Rect, r.Color, r.BorderStyle)
			}
		}
		for _, row := range layout.Rows {
			for _, run := range row.Runs {
				if strings.Contains(strings.ToLower(run.Text), "instagram") || strings.Contains(run.Text, "Open") || strings.Contains(run.Text, "Log in") {
					t.Logf("run y=%d x=%d text=%q", row.Y, run.X, run.Text)
				}
			}
		}
	}
	t.Logf("ran=%v ser=%v dur=%v len=%d blocks=%d", res.Ran, res.Serialized, time.Since(start), len(src), len(doc.Blocks))
	setBrowserDocument(variable, nil)
}
