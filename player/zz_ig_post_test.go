package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestZZIGHeaderDiag(t *testing.T) {
	address := "https://www.instagram.com/instagram/"
	html := `<style>` + webReaderCleanCSS(address) + `</style>
	<header class="xrvj5dj">
	<div class="html-div xdj266r x78zum5 x15mokao x1ga7v0g x16uus16 xbiv7yw" style="display:flex;flex-direction:row;align-items:center;justify-content:space-between">
	  <div class="x78zum5 x193iq5w x6ikm8r x10wlt62 x1pha0wt">
	    <div class="x6s0dn4 x78zum5 x1q0g3np xs83m0k xeuugli x1n2onr6">
	      <h2 class="x1lliihq x193iq5w xeuugli" dir="auto"><span>instagram</span> <span style="color:rgb(0,149,246)">&#10003;</span></h2>
	    </div>
	  </div>
	  <div style="--x-width: 34px;"><div role="button"><div><svg aria-label="Options" fill="#000" width="16" height="16" viewBox="0 0 16 16"><circle cx="8" cy="3" r="1.5"/><circle cx="8" cy="8" r="1.5"/><circle cx="8" cy="13" r="1.5"/></svg></div></div></div>
	</div>
	</header>`
	h := newHeadlessBrowser(t)
	_, layout := h.loadAt("zz_ig_hdr", html, address)
	h.rasterize("zz_ig_hdr")
	for _, row := range layout.Rows {
		for _, run := range row.Runs {
			if run.Text != "" {
				t.Logf("row %d run %q x=%d", row.Y, run.Text, run.X)
			}
		}
	}
	for _, r := range layout.Rects {
		if r.Color.B > 200 && r.Color.R < 80 {
			t.Logf("blue rect %+v", r.Rect)
		}
	}
}

func TestZZIGRenderLive(t *testing.T) {
	if os.Getenv("JH_IG_LIVE") == "" {
		t.Skip("set JH_IG_LIVE=1")
	}
	cases := []struct{ name, url string }{
		{"profile", "https://www.instagram.com/instagram/"},
	}
	for _, tc := range cases {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		client := browserHTTPClient(90 * time.Second)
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
		src, _ = webRemoveAds(src, pageURL.String())
		if err := os.WriteFile(filepath.Join(os.TempDir(), "ig_new_"+tc.name+".html"), []byte(src), 0o644); err != nil {
			t.Logf("write capture: %v", err)
		}
		src = webExpandInlineCSSImportsContext(ctx, src, pageURL)
		pageSheets := fetchWebStylesheetBlocksContext(ctx, src, pageURL)
		doc := parseWebPageWithLinkedSheets(src, webReaderCleanCSS(pageURL.String()), pageURL.String(), pageSheets)
		if doc == nil {
			t.Logf("%s: nil doc", tc.name)
			cancel()
			continue
		}
		t.Logf("%s svg inline=%d", tc.name, len(doc.SVGInline))
		for _, b := range doc.Blocks {
			for _, r := range b.Runs {
				if strings.Contains(r.Text, "instagram") {
					rows := ""
					for _, rr := range b.Runs {
						rows += rr.Text + "|"
					}
					t.Logf("%s block clamp=%d runs=%q", tc.name, b.Style.LineClamp, rows)
				}
			}
		}
		fetchWebImages(doc)
		h := newHeadlessBrowser(t)
		variable := "zz_ig_live_" + tc.name
		h.elem.Variable = variable
		setBrowserDocument(variable, doc)
		layout := browserPageLayout(h.config, h.elem)
		if layout != nil {
			h.paintPage(doc, layout, 0)
			h.rasterize("zz_ig2_" + tc.name)
		}
		rows, videos, imgs := 0, 0, 0
		if layout != nil {
			rows, videos, imgs = len(layout.Rows), len(layout.Videos), len(layout.Images)
		}
		t.Logf("%s ran=%v ser=%v dur=%v len=%d blocks=%d rows=%d imgs=%d videos=%d", tc.name, res.Ran, res.Serialized, time.Since(start), len(src), len(doc.Blocks), rows, imgs, videos)
		setBrowserDocument(variable, nil)
		cancel()
	}
}
