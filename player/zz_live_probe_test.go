package main

// Temporary live-site probe, not part of the product.

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestZZLiveProbe(t *testing.T) {
	if os.Getenv("JUKAHUB_LIVE_PROBE") == "" {
		t.Skip("set JUKAHUB_LIVE_PROBE=1")
	}
	InitLogging()
	browserJavaScriptOff.Store(false)
	urls := strings.Split(os.Getenv("JUKAHUB_LIVE_PROBE_URLS"), ",")
	for _, u := range urls {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		t0 := time.Now()
		gen := webJSLoadGeneration()
		page := browseWebPageResult(browserNavigation{URL: u}, gen)
		title := ""
		blocks := 0
		if page.Doc != nil {
			title = page.Doc.Title
			blocks = len(page.Doc.Blocks)
		}
		t.Logf("PROBE %s -> final=%s fail=%v title=%q text=%d bytes doc=%v blocks=%d links=%d took=%s",
			u, page.FinalURL, page.Fail != nil, title, len(page.Text), page.Doc != nil, blocks, len(page.Links), time.Since(t0).Round(time.Millisecond))
		if page.Doc != nil {
			// sample visible text
			var sb strings.Builder
			for _, b := range page.Doc.Blocks {
				for _, r := range b.Runs {
					sb.WriteString(r.Text)
					sb.WriteString(" ")
				}
				if sb.Len() > 600 {
					break
				}
			}
			t.Logf("PROBE-TEXT %s: %s", u, sb.String())
		}
	}
}
