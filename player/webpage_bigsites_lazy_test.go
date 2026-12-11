package main

import (
	"net/url"
	"testing"
)

// TestBigSitesLazyImagePlanAndHints runs the CNN and Yahoo fixtures through the
// real hint scanner and image plan. The first screen keeps a bounded set of
// pictures; the rest wait for the reader to scroll to them. Yahoo also has to
// expose its image preload hints.
func TestBigSitesLazyImagePlanAndHints(t *testing.T) {
	for _, site := range []string{"cnn", "yahoo"} {
		t.Run(site, func(t *testing.T) {
			html, baseURL, sheets := loadBigSiteFixtures(t, site)
			base, err := url.Parse(baseURL)
			if err != nil {
				t.Fatalf("base URL %q: %v", baseURL, err)
			}
			hints := browserScanLinkHints(html, base)
			doc := parseWebPageWithLinkedSheets(html, "", baseURL, sheets)
			if doc == nil {
				t.Fatal("parse returned no document")
			}
			doc.PreloadImages = browserPreloadImageSet(hints)
			eager, lazy := webImageFetchPlan(doc)

			total, eagerOnPage := 0, 0
			seen := make(map[string]bool)
			for _, b := range doc.Blocks {
				if !b.Image || b.ImageSrc == "" || seen[b.ImageSrc] {
					continue
				}
				seen[b.ImageSrc] = true
				total++
				if eager[b.ImageSrc] {
					eagerOnPage++
				}
			}
			if total < 5 {
				t.Fatalf("fixture has %d distinct <img> sources, want at least 5", total)
			}
			if eagerOnPage == 0 {
				t.Fatal("no picture is fetched eagerly")
			}
			if eagerOnPage >= total {
				t.Fatalf("every one of %d pictures starts in the first pass; none waits for scroll", total)
			}
			if got := total - eagerOnPage; got < 2 {
				t.Fatalf("only %d pictures wait for scroll", got)
			}
			t.Logf("%s: %d pictures, %d eager, %d deferred, %d explicit lazy, %d hints",
				site, total, eagerOnPage, total-eagerOnPage, len(lazy), len(hints))

			switch site {
			case "yahoo":
				if len(lazy) == 0 {
					t.Fatal("Yahoo fixture has no loading=lazy pictures")
				}
				preloads := 0
				for _, h := range hints {
					if h.rel == "preload" && h.as == "image" {
						preloads++
					}
				}
				if preloads < 3 {
					t.Fatalf("scanned %d Yahoo image preload hints, want at least 3", preloads)
				}
			case "cnn":
				connections := 0
				for _, h := range hints {
					if h.rel == "preconnect" || h.rel == "dns-prefetch" {
						connections++
					}
				}
				if connections == 0 {
					t.Fatal("CNN fixture has no preconnect or dns-prefetch hint")
				}
			}
		})
	}
}
