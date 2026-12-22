
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func swapSiteAppFetcher(t *testing.T, fn func(browserNavigation, uint64, ...browserPageProgress) browserPage) {
	t.Helper()
	browserPageFetcherMu.Lock()
	old := browserPageFetcher
	browserPageFetcher = fn
	browserPageFetcherMu.Unlock()
	t.Cleanup(func() {
		browserPageFetcherMu.Lock()
		browserPageFetcher = old
		browserPageFetcherMu.Unlock()
	})
}

func swapSiteAppOnline(t *testing.T, online func() bool) {
	t.Helper()
	old := siteAppOnline
	siteAppOnline = online
	t.Cleanup(func() { siteAppOnline = old })
}

func TestSiteAppHosts(t *testing.T) {
	for _, raw := range []string{
		"https://www.instagram.com/",
		"https://instagram.com/",
		"https://m.facebook.com/",
		"https://m.facebook.com/login",
		"https://www.facebook.com/",
	} {
		if _, ok := siteAppForURL(raw); !ok {
			t.Errorf("siteAppForURL(%q) = false, want true", raw)
		}
	}
	for _, raw := range []string{
		"https://example.com/",
		"https://notinstagram.com/",
		"https://instagram.com.example.com/",
		"",
	} {
		if _, ok := siteAppForURL(raw); ok {
			t.Errorf("siteAppForURL(%q) = true, want false", raw)
		}
	}
	for _, app := range siteApps {
		if app.Home == "" || app.Name == "" || app.ID == "" || len(app.Hosts) == 0 {
			t.Fatalf("incomplete site app %+v", app)
		}
		if !iconKnown(app.Glyph) {
			t.Errorf("site app %q glyph %q is unknown", app.ID, app.Glyph)
		}
		if got, ok := siteAppForURL(app.Home); !ok || got.ID != app.ID {
			t.Errorf("site app %q home %q resolves to %+v, %v", app.ID, app.Home, got, ok)
		}
	}
}

func TestSiteAppMobileIdentity(t *testing.T) {
	instagram, _ := url.Parse("https://www.instagram.com/")
	facebook, _ := url.Parse("https://m.facebook.com/")
	other, _ := url.Parse("https://example.com/")

	for _, target := range []*url.URL{instagram} {
		h := http.Header{}
		browserChromePageIdentity(h, nil, target)
		if h.Get("User-Agent") != browserChromeMobileUserAgent || h.Get("Sec-CH-UA-Mobile") != "?1" {
			t.Errorf("%s identity = UA %q, Mobile %q; want mobile", target, h.Get("User-Agent"), h.Get("Sec-CH-UA-Mobile"))
		}
	}
	h := http.Header{}
	browserChromePageIdentity(h, nil, facebook)
	if h.Get("User-Agent") != browserFacebookMobileUserAgent || h.Get("Sec-CH-UA") != "" || h.Get("Sec-CH-UA-Mobile") != "" || h.Get("Sec-CH-UA-Platform") != "" {
		t.Errorf("%s identity = UA %q, hints %q/%q/%q; want classic mobile Chrome without client hints", facebook, h.Get("User-Agent"), h.Get("Sec-CH-UA"), h.Get("Sec-CH-UA-Mobile"), h.Get("Sec-CH-UA-Platform"))
	}
	// A subresource from an Instagram page to its image host stays mobile too.
	h = http.Header{}
	browserChromePageIdentity(h, instagram, other)
	if h.Get("User-Agent") != browserChromeMobileUserAgent {
		t.Errorf("subresource of Instagram page got desktop UA")
	}
	h = http.Header{}
	browserChromePageIdentity(h, facebook, other)
	if h.Get("User-Agent") != browserFacebookMobileUserAgent {
		t.Errorf("subresource of Facebook page got UA %q, want classic mobile Chrome", h.Get("User-Agent"))
	}
	h = http.Header{}
	browserChromePageIdentity(h, instagram, facebook)
	if h.Get("User-Agent") != browserChromeMobileUserAgent {
		t.Errorf("Instagram request to Facebook got UA %q, want Instagram mobile Chrome", h.Get("User-Agent"))
	}
	h = http.Header{}
	browserChromePageIdentity(h, other, other)
	if h.Get("User-Agent") != browserChromeUserAgent || h.Get("Sec-CH-UA-Mobile") != "?0" {
		t.Errorf("other site identity = UA %q, Mobile %q; want desktop", h.Get("User-Agent"), h.Get("Sec-CH-UA-Mobile"))
	}
}

func TestSiteAppScriptEnvironment(t *testing.T) {
	instagram, _ := url.Parse("https://www.instagram.com/")
	other, _ := url.Parse("https://example.com/")
	facebook, _ := url.Parse("https://m.facebook.com/")
	for _, tc := range []struct {
		u        *url.URL
		wantUA   string
		wantPlat string
	}{
		{instagram, browserChromeMobileUserAgent, "Linux armv8l"},
		{facebook, browserFacebookMobileUserAgent, "Linux armv8l"},
		{other, webJSUserAgent, webJSPlatform()},
	} {
		s := &webJSSession{page: tc.u}
		var cfg struct {
			UserAgent string `json:"userAgent"`
			Platform  string `json:"platform"`
		}
		if err := json.Unmarshal([]byte(s.configJSON()), &cfg); err != nil {
			t.Fatalf("configJSON for %s: %v", tc.u, err)
		}
		if cfg.UserAgent != tc.wantUA || cfg.Platform != tc.wantPlat {
			t.Errorf("%s script identity = UA %q, platform %q; want %q, %q", tc.u, cfg.UserAgent, cfg.Platform, tc.wantUA, tc.wantPlat)
		}
	}
	// A site app's start page gets the longer script pass and call timeout;
	// another page keeps the usual ones.
	site := newWebJSSession(instagram, 0, webJSSiteAppBudget)
	defer site.close()
	if site.callTimeout != webJSSiteAppCallTimeout {
		t.Errorf("Instagram script call timeout = %v, want %v", site.callTimeout, webJSSiteAppCallTimeout)
	}
	usual := newWebJSSession(other, 0, webJSBudget)
	defer usual.close()
	if usual.callTimeout != webJSCallTimeout {
		t.Errorf("other page script call timeout = %v, want %v", usual.callTimeout, webJSCallTimeout)
	}
}

func TestSiteAppContainerHome(t *testing.T) {
	app, ok := siteAppContainerHome(siteAppIDInstagram, "https://www.instagram.com/explore/")
	if !ok || app.ID != siteAppIDInstagram || app.Home != "https://www.instagram.com/" {
		t.Errorf("container home in Instagram = %+v, %v", app, ok)
	}
	if _, ok := siteAppContainerHome(siteAppIDFacebook, "https://www.instagram.com/"); ok {
		t.Errorf("Facebook container kept active on an Instagram page")
	}
	if _, ok := siteAppContainerHome(siteAppIDInstagram, "https://example.com/"); ok {
		t.Errorf("Instagram container kept active on another site")
	}
	if _, ok := siteAppContainerHome("", "https://www.instagram.com/"); ok {
		t.Errorf("empty active container returned a home")
	}
	if _, ok := siteAppContainerHome("unknown", "https://www.instagram.com/"); ok {
		t.Errorf("unknown active container returned a home")
	}
}

func TestSiteAppNoteNavigation(t *testing.T) {
	t.Cleanup(func() { siteAppSetActive("") })
	siteAppSetActive(siteAppIDInstagram)
	siteAppNoteNavigation("https://www.instagram.com/accounts/login/")
	if got := siteAppActiveID(); got != siteAppIDInstagram {
		t.Fatalf("active after Instagram link = %q, want %q", got, siteAppIDInstagram)
	}
	siteAppNoteNavigation("https://example.com/")
	if got := siteAppActiveID(); got != "" {
		t.Fatalf("active after leaving site = %q, want empty", got)
	}
}

func TestSiteAppStartAddress(t *testing.T) {
	app, _ := siteAppByID(siteAppIDInstagram)
	if got := siteAppStartAddress(app, "https://www.instagram.com/explore/"); got != "https://www.instagram.com/explore/" {
		t.Errorf("start address inside app = %q", got)
	}
	if got := siteAppStartAddress(app, "https://example.com/"); got != app.Home {
		t.Errorf("start address outside app = %q, want %q", got, app.Home)
	}
	if got := siteAppStartAddress(app, ""); got != app.Home {
		t.Errorf("start address empty = %q, want %q", got, app.Home)
	}
}

func TestSiteAppPrecacheOne(t *testing.T) {
	app, _ := siteAppByID(siteAppIDInstagram)
	address, err := normalizeTextBrowserURL(app.Home)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("caches a page on the app site", func(t *testing.T) {
		browserForgetPage(address)
		swapSiteAppOnline(t, func() bool { return true })
		calls := 0
		swapSiteAppFetcher(t, func(nav browserNavigation, gen uint64, _ ...browserPageProgress) browserPage {
			calls++
			return browserPage{FinalURL: nav.URL, Text: "Instagram home"}
		})
		if !siteAppPrecacheOne(context.Background(), app) {
			t.Fatal("siteAppPrecacheOne = false, want true")
		}
		if calls != 1 {
			t.Fatalf("fetcher calls = %d, want 1", calls)
		}
		if page, ok := browserCachedPage(address); !ok || page.Text != "Instagram home" {
			t.Fatalf("cached page = %+v, %v; want Instagram home", page, ok)
		}
		// A second run finds the cached page and does not fetch again.
		swapSiteAppFetcher(t, func(browserNavigation, uint64, ...browserPageProgress) browserPage {
			t.Fatal("fetcher called for an already cached page")
			return browserPage{}
		})
		if !siteAppPrecacheOne(context.Background(), app) {
			t.Fatal("second siteAppPrecacheOne = false, want true")
		}
		browserForgetPage(address)
	})

	t.Run("skips offline", func(t *testing.T) {
		browserForgetPage(address)
		swapSiteAppOnline(t, func() bool { return false })
		swapSiteAppFetcher(t, func(browserNavigation, uint64, ...browserPageProgress) browserPage {
			t.Fatal("fetcher called while offline")
			return browserPage{}
		})
		if siteAppPrecacheOne(context.Background(), app) {
			t.Fatal("siteAppPrecacheOne offline = true, want false")
		}
	})

	t.Run("rejects a redirect off the site", func(t *testing.T) {
		browserForgetPage(address)
		swapSiteAppOnline(t, func() bool { return true })
		swapSiteAppFetcher(t, func(browserNavigation, uint64, ...browserPageProgress) browserPage {
			return browserPage{FinalURL: "https://example.com/login", Text: "Login"}
		})
		if siteAppPrecacheOne(context.Background(), app) {
			t.Fatal("siteAppPrecacheOne on off-site redirect = true, want false")
		}
		if _, ok := browserCachedPage(address); ok {
			t.Fatal("off-site redirect was cached under the app's start address")
		}
	})

	t.Run("rejects a failed load", func(t *testing.T) {
		browserForgetPage(address)
		swapSiteAppOnline(t, func() bool { return true })
		swapSiteAppFetcher(t, func(browserNavigation, uint64, ...browserPageProgress) browserPage {
			return browserPage{FinalURL: address, Fail: &brwFailure{Kind: brwFailOffline, URL: address, Detail: "offline"}}
		})
		if siteAppPrecacheOne(context.Background(), app) {
			t.Fatal("siteAppPrecacheOne on failed load = true, want false")
		}
	})
}

func TestSiteAppEntriesOnHomeAndStartMenu(t *testing.T) {
	oldScene, oldLayout, oldQR := currentSceneIndex, homeLayout, companion.qr
	currentSceneIndex, homeLayout, companion.qr = -1, nil, [][]bool{}
	defer func() {
		currentSceneIndex, homeLayout, companion.qr = oldScene, oldLayout, oldQR
	}()

	for _, name := range []string{siteAppNameInstagram, siteAppNameFacebook} {
		found := false
		for _, group := range startMenuGroups(&Config{}) {
			for _, entry := range group.items {
				if entry.name == name {
					found = true
					if entry.action == nil || entry.scene != "" {
						t.Errorf("Start menu %q must be an action, not a scene: %+v", name, entry)
					}
				}
			}
		}
		if !found {
			t.Errorf("Start menu has no %q entry", name)
		}
	}

	config := &Config{Scenes: []SceneConfig{
		{Name: "Settings", Icon: "S"},
		{Name: "Chat", Icon: "C"},
		{Name: playtimeSceneName, Icon: "T"},
		{Name: "FileExplorer", Icon: "F"},
	}}
	wantRefs := map[string]string{
		homeTileActionPrefix + siteAppNameInstagram: "Instagram",
		homeTileActionPrefix + siteAppNameFacebook:  "Facebook",
	}
	for _, item := range homeTabsMainItems(config) {
		if title, ok := wantRefs[item.Ref]; ok {
			if item.Title != title {
				t.Errorf("Main item %q title = %q, want %q", item.Ref, item.Title, title)
			}
			delete(wantRefs, item.Ref)
		}
	}
	if len(wantRefs) != 0 {
		var missing []string
		for ref := range wantRefs {
			missing = append(missing, ref)
		}
		t.Errorf("Main tab is missing site app items: %s", strings.Join(missing, ", "))
	}
}
