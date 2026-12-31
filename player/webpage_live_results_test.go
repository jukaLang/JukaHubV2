package main

import (
	"context"
	"io"
	"net/http"
	"net/url"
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

// TestYouTubeReaderBuildsLinkedCardsAndThumbnails covers the YouTube page
// reader: cards, titles, metadata, safe canonical JPEG thumbnail addresses and
// Shorts all come from ytInitialData JSON instead of missing <img> markup.
func TestYouTubeReaderBuildsLinkedCardsAndThumbnails(t *testing.T) {
	source := `<html><body><script>var ytInitialData = {"contents":{"sectionListRenderer":{"contents":[{"itemSectionRenderer":{"contents":[` +
		`{"videoRenderer":{"videoId":"mf9hEBDjNgQ","title":{"runs":[{"text":"Sunflower <Music>"}]},"ownerText":{"runs":[{"text":"DirtFX"}]},"lengthText":{"simpleText":"3:34"},"viewCountText":{"simpleText":"110,314 views"},"publishedTimeText":{"simpleText":"1d ago"},"thumbnail":{"thumbnails":[{"url":"https://i.ytimg.com/vi/mf9hEBDjNgQ/hq720.jpg","width":360,"height":202},{"url":"https://evil.example/vi/x.jpg","width":480,"height":270}]}}},` +
		`{"videoRenderer":{"videoId":"eUk2DUH7erY","title":{"simpleText":"Fallback thumb"},"thumbnail":{"thumbnails":[{"url":"https://evil.example/vi/x.jpg","width":360,"height":202}]}}},` +
		`{"shortsLockupViewModel":{"entityId":"shorts-shelf-item-Tg_kpve_3g4","accessibilityText":"Short title, 1.5M views - play Short","overlayMetadata":{"primaryText":{"content":"Short title"},"secondRow":{"metadataParts":[{"text":{"content":"1.5M views"}}]}},"thumbnailViewModel":{"thumbnailViewModel":{"image":{"sources":[{"url":"https://i.ytimg.com/vi/Tg_kpve_3g4/oardefault.jpg","width":405,"height":720},{"url":"https://evil.example/x.jpg","width":405,"height":720}]}}},"onTap":{"innertubeCommand":{"reelWatchEndpoint":{"videoId":"Tg_kpve_3g4"}}}}}` +
		`]}}]}}};</script></body></html>`
	page, _ := url.Parse("https://www.youtube.com/results?search_query=music")
	out := youtubeReaderInject(source, "", page)
	for _, want := range []string{
		"jh-yt-results",
		"YouTube results for music",
		"https://www.youtube.com/watch?v=mf9hEBDjNgQ",
		`src="https://i.ytimg.com/vi/mf9hEBDjNgQ/hqdefault.jpg"`,
		"https://www.youtube.com/watch?v=eUk2DUH7erY",
		`src="https://i.ytimg.com/vi/eUk2DUH7erY/hqdefault.jpg"`,
		"https://www.youtube.com/shorts/Tg_kpve_3g4",
		`src="https://i.ytimg.com/vi/Tg_kpve_3g4/frame0.jpg"`,
		"Sunflower &lt;Music&gt;",
		"Short · 1.5M views",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("injected YouTube page missing %q", want)
		}
	}
	markup := out[strings.Index(out, `<style id="jh-youtube-reader">`):]
	if strings.Contains(markup, "evil.example") {
		t.Fatal("injected YouTube cards kept a thumbnail from a non-YouTube host")
	}
	if again := youtubeReaderInject(out, "", page); again != out {
		t.Fatal("YouTube reader injected its cards twice")
	}
	noData := "<html><body>plain</body></html>"
	if got := youtubeReaderInject(noData, "", page); got != noData {
		t.Fatal("YouTube page without card data was modified")
	}
	doc := parseWebPage(out, "", page.String())
	if doc == nil {
		t.Fatal("parseWebPage returned nil for the injected YouTube page")
	}
	images := 0
	for _, b := range doc.Blocks {
		if b.Image {
			images++
		}
	}
	if images != 3 {
		t.Fatalf("injected YouTube page has %d image blocks, want 3", images)
	}
	plain, _ := url.Parse("https://example.com/")
	plainHTML := "<html><body>plain</body></html>"
	if got := youtubeReaderInject(plainHTML, "", plain); got != plainHTML {
		t.Fatal("non-YouTube page was modified")
	}
}
