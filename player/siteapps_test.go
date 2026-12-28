package main

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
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
	for _, target := range []*url.URL{facebook} {
		h := http.Header{}
		browserChromePageIdentity(h, nil, target)
		if h.Get("User-Agent") != browserFacebookMobileUserAgent || h.Get("Sec-CH-UA") != "" || h.Get("Sec-CH-UA-Mobile") != "" || h.Get("Sec-CH-UA-Platform") != "" {
			t.Errorf("%s identity = UA %q, hints %q/%q/%q; want classic mobile Chrome without client hints", target, h.Get("User-Agent"), h.Get("Sec-CH-UA"), h.Get("Sec-CH-UA-Mobile"), h.Get("Sec-CH-UA-Platform"))
		}
	}
	login, _ := url.Parse("https://m.facebook.com/login/")
	for _, target := range []*url.URL{login} {
		h := http.Header{}
		browserChromePageIdentity(h, nil, target)
		if h.Get("User-Agent") != browserFacebookMobileUserAgent || h.Get("Sec-CH-UA") != "" || h.Get("Sec-CH-UA-Mobile") != "" || h.Get("Sec-CH-UA-Platform") != "" {
			t.Errorf("%s identity = UA %q, hints %q/%q/%q; want classic mobile Chrome without client hints", target, h.Get("User-Agent"), h.Get("Sec-CH-UA"), h.Get("Sec-CH-UA-Mobile"), h.Get("Sec-CH-UA-Platform"))
		}
	}
	watch, _ := url.Parse("https://m.facebook.com/watch/")
	profile, _ := url.Parse("https://m.facebook.com/@facebook/")
	for _, target := range []*url.URL{watch, profile} {
		h := http.Header{}
		browserChromePageIdentity(h, nil, target)
		if h.Get("User-Agent") != browserChromeMobileUserAgent || h.Get("Sec-CH-UA-Mobile") != "?1" || h.Get("Sec-CH-UA-Platform") != `"Android"` {
			t.Errorf("%s identity = UA %q, Mobile %q, Platform %q; want current mobile Chrome with Android hints", target, h.Get("User-Agent"), h.Get("Sec-CH-UA-Mobile"), h.Get("Sec-CH-UA-Platform"))
		}
		if h.Get("Sec-CH-UA") == "" {
			t.Errorf("%s identity dropped the low-entropy Chrome brand hints", target)
		}
	}
	// A subresource from an Instagram page to its image host stays mobile too.
	h := http.Header{}
	browserChromePageIdentity(h, instagram, other)
	if h.Get("User-Agent") != browserChromeMobileUserAgent {
		t.Errorf("subresource of Instagram page got desktop UA")
	}
	h = http.Header{}
	browserChromePageIdentity(h, facebook, other)
	if h.Get("User-Agent") != browserFacebookMobileUserAgent {
		t.Errorf("subresource of Facebook root got UA %q, want classic mobile Chrome", h.Get("User-Agent"))
	}
	h = http.Header{}
	browserChromePageIdentity(h, login, other)
	if h.Get("User-Agent") != browserFacebookMobileUserAgent {
		t.Errorf("subresource of Facebook login got UA %q, want classic mobile Chrome", h.Get("User-Agent"))
	}
	h = http.Header{}
	browserChromePageIdentity(h, watch, other)
	if h.Get("User-Agent") != browserChromeMobileUserAgent || h.Get("Sec-CH-UA-Mobile") != "?1" {
		t.Errorf("subresource of Facebook Watch got UA %q, Mobile %q; want current mobile Chrome", h.Get("User-Agent"), h.Get("Sec-CH-UA-Mobile"))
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
	facebookLogin, _ := url.Parse("https://m.facebook.com/login/")
	facebookWatch, _ := url.Parse("https://m.facebook.com/watch/")
	for _, tc := range []struct {
		u        *url.URL
		wantUA   string
		wantPlat string
	}{
		{instagram, browserChromeMobileUserAgent, "Linux armv8l"},
		{facebook, browserFacebookMobileUserAgent, "Linux armv8l"},
		{facebookLogin, browserFacebookMobileUserAgent, "Linux armv8l"},
		{facebookWatch, browserChromeMobileUserAgent, "Linux armv8l"},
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
	app, ok := siteAppContainerHome(siteAppIDInstagram, "https://www.instagram.com/reels/")
	if !ok || app.ID != siteAppIDInstagram || app.Home != "https://www.instagram.com/explore/" {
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

func TestSiteAppHomeRedirect(t *testing.T) {
	tests := []struct {
		name, active, address, want string
	}{
		{"Instagram Home link opens Explore", siteAppIDInstagram, "https://www.instagram.com/?nb=l", "https://www.instagram.com/explore/"},
		{"Instagram root opens Explore", siteAppIDInstagram, "https://www.instagram.com/", "https://www.instagram.com/explore/"},
		{"Instagram subdomain root opens Explore", siteAppIDInstagram, "https://m.instagram.com/", "https://www.instagram.com/explore/"},
		{"Instagram Explore stays", siteAppIDInstagram, "https://www.instagram.com/explore/", "https://www.instagram.com/explore/"},
		{"Instagram login stays", siteAppIDInstagram, "https://www.instagram.com/accounts/login/", "https://www.instagram.com/accounts/login/"},
		{"Instagram reels stay", siteAppIDInstagram, "https://www.instagram.com/reels/", "https://www.instagram.com/reels/"},
		{"Facebook root stays", siteAppIDFacebook, "https://m.facebook.com/", "https://m.facebook.com/"},
		{"ordinary browser root stays", "", "https://www.instagram.com/", "https://www.instagram.com/"},
		{"another site stays", siteAppIDInstagram, "https://example.com/", "https://example.com/"},
		{"unparseable address stays", siteAppIDInstagram, "not a url", "not a url"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := siteAppHomeRedirect(tc.active, tc.address); got != tc.want {
				t.Errorf("siteAppHomeRedirect(%q, %q) = %q, want %q", tc.active, tc.address, got, tc.want)
			}
		})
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

func TestSiteAppFormAction(t *testing.T) {
	tests := []struct {
		name, base, action, want string
	}{
		{
			name:   "Facebook script-only login posts to the regular login",
			base:   "https://m.facebook.com/",
			action: "/login/device-based/login/async/?refsrc=deprecated&lwv=100",
			want:   "https://m.facebook.com/login/device-based/regular/login/?refsrc=deprecated&lwv=100",
		},
		{
			name:   "absolute Facebook login address",
			base:   "https://www.facebook.com/",
			action: "https://www.facebook.com/login/device-based/login/async/",
			want:   "https://www.facebook.com/login/device-based/regular/login/",
		},
		{
			name:   "another Facebook form is left alone",
			base:   "https://m.facebook.com/",
			action: "/search/top/",
			want:   "https://m.facebook.com/search/top/",
		},
		{
			name:   "the same path on another site is left alone",
			base:   "https://example.com/",
			action: "/login/device-based/login/async/",
			want:   "https://example.com/login/device-based/login/async/",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			nav, err := browserFormNavigation(webForm{Action: tc.action, Method: http.MethodPost}, tc.base,
				url.Values{"email": {"user@example.com"}, "pass": {"secret"}})
			if err != nil {
				t.Fatalf("browserFormNavigation: %v", err)
			}
			if nav.URL != tc.want {
				t.Errorf("form action %q -> %q, want %q", tc.action, nav.URL, tc.want)
			}
			body := string(nav.Body)
			if !strings.Contains(body, "email=user%40example.com") || !strings.Contains(body, "pass=secret") {
				t.Errorf("form body = %q, want the typed sign-in fields", body)
			}
		})
	}
}

func TestSiteAppButtonType(t *testing.T) {
	login := `type="button" name="login" value="Log in"`
	tests := []struct {
		name, pageURL, kind, attrs, want string
	}{
		{"Facebook login button becomes a submit button", "https://m.facebook.com/login/?refsrc=deprecated", "button", login, "submit"},
		{"Facebook value-only button becomes a submit button", "https://m.facebook.com/login/", "button", `type="button" value="Log in"`, "submit"},
		{"Facebook unnamed script button keeps its type", "https://m.facebook.com/login/", "button", `type="button" aria-label="Menu"`, "button"},
		{"Facebook submit button is unchanged", "https://m.facebook.com/login/", "submit", login, "submit"},
		{"Facebook reset button is unchanged", "https://m.facebook.com/login/", "reset", login, "reset"},
		{"Instagram button is unchanged", "https://www.instagram.com/accounts/login/", "button", login, "button"},
		{"another site keeps its button", "https://example.com/login", "button", login, "button"},
		{"empty address keeps its button", "", "button", login, "button"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := siteAppButtonType(tc.pageURL, tc.kind, tc.attrs); got != tc.want {
				t.Errorf("siteAppButtonType(%q, %q) = %q, want %q", tc.pageURL, tc.kind, got, tc.want)
			}
		})
	}
}

// siteAppFacebookLoginHTML is the form Facebook's phone login page draws: the
// Log in button is type="button" because page script posts the form.
const siteAppFacebookLoginHTML = `<form method="post" action="/login/device-based/login/async/?refsrc=deprecated&amp;lwv=100" id="login_form">
<input type="hidden" name="lsd" value="AVabc">
<input type="text" name="email" id="m_login_email">
<input type="password" name="pass" id="m_login_password">
<button type="button" name="login" value="Log in" data-sigil="touchable login_button_block m_login_button">Log in</button>
<button type="button" aria-label="Menu"></button>
</form>`

func TestSiteAppFacebookLoginButton(t *testing.T) {
	const variable = "siteapp_fb_login_button_test"
	parse := func(pageURL string) []*webControl {
		doc := parseWebPage(siteAppFacebookLoginHTML, "", pageURL)
		if doc == nil {
			t.Fatal("login form did not parse")
		}
		setBrowserDocument(variable, doc)
		t.Cleanup(func() { setBrowserDocument(variable, nil) })
		return browserFormControls(Element{Variable: variable})
	}

	var submit *webControl
	var fields []*webControl
	for _, ctrl := range parse("https://m.facebook.com/login/?refsrc=deprecated&lwv=100") {
		switch ctrl.Kind {
		case "submit":
			submit = ctrl
		case "text":
			fields = append(fields, ctrl)
		}
	}
	if submit == nil {
		t.Fatalf("Facebook Log in button is not a form control")
	}
	if submit.Name != "login" || submit.Value != "Log in" || strings.TrimSpace(submit.Display()) != "Log in" {
		t.Errorf("Log in control = name %q value %q label %q", submit.Name, submit.Value, submit.Display())
	}
	if !strings.EqualFold(submit.Form.Method, http.MethodPost) || submit.Form.Action != "/login/device-based/login/async/?refsrc=deprecated&lwv=100" {
		t.Errorf("Log in control form = %+v", submit.Form)
	}
	if len(fields) != 2 {
		t.Fatalf("login text fields = %d, want email and pass", len(fields))
	}
	// Pressing the button sends its own name and value with the typed fields.
	values := url.Values{"login": {submit.Value}, "email": {"user@example.com"}, "pass": {"secret"}}
	nav, err := browserFormNavigation(submit.Form, "https://m.facebook.com/login/", values)
	if err != nil {
		t.Fatalf("browserFormNavigation: %v", err)
	}
	if nav.URL != "https://m.facebook.com/login/device-based/regular/login/?refsrc=deprecated&lwv=100" {
		t.Errorf("Log in press URL = %q", nav.URL)
	}
	if body := string(nav.Body); !strings.Contains(body, "login=Log+in") || !strings.Contains(body, "email=user%40example.com") || !strings.Contains(body, "pass=secret") {
		t.Errorf("Log in press body = %q", body)
	}

	// The same type="button" button on another site is still only a label.
	for _, ctrl := range parse("https://example.com/login") {
		if ctrl.Kind == "submit" {
			t.Errorf("another site's type=button button became a submit control: %+v", ctrl)
		}
	}
}

func TestSiteAppPrecacheTimeoutCoversScripts(t *testing.T) {
	want := textBrowserFetchTimeout + siteAppScriptWait
	if siteAppPrecacheTimeout < want {
		t.Errorf("siteAppPrecacheTimeout = %v, want at least %v (fetch timeout plus site app script wait)", siteAppPrecacheTimeout, want)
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

func TestBrowserInstagramPageHosts(t *testing.T) {
	cases := []struct {
		address string
		want    bool
	}{
		{"https://www.instagram.com/accounts/login/", true},
		{"https://instagram.com/", true},
		{"https://notinstagram.com/", false},
		{"https://example.com/", false},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.address)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.address, err)
		}
		if got := browserInstagramPage(u, nil); got != tc.want {
			t.Errorf("browserInstagramPage(%q) = %v, want %v", tc.address, got, tc.want)
		}
	}
}

func TestWebReaderCleanCSSInstagram(t *testing.T) {
	// Instagram's script-built sign-in page crushes its sign-in card into a
	// thin column behind the language selector; the reader's sheet hides the
	// selector on Instagram pages only (webpage_adremove.go).
	const rule = `div[aria-label^="Select language"]{display:none !important}`
	const loginRule = `div[style*="min-width: 44px"][style*="height: 44px"]`
	const logoRule = `img[alt="Instagram from Meta"]`
	got := webReaderCleanCSS("https://www.instagram.com/accounts/login/")
	if !strings.Contains(got, rule) {
		t.Errorf("Instagram page sheet is missing the sign-in selector rule: %q", got)
	}
	if !strings.Contains(got, loginRule) {
		t.Errorf("Instagram login sheet is missing the button centring rule")
	}
	if !strings.Contains(got, logoRule) {
		t.Errorf("Instagram login sheet is missing the logo spacing rule")
	}
	if strings.Contains(got, webFacebookCleanCSS) {
		t.Errorf("Instagram page sheet carries Facebook's rules")
	}
	explore := webReaderCleanCSS("https://www.instagram.com/explore/")
	if strings.Contains(explore, "\n.xixxii4{display:none") {
		t.Errorf("Instagram sheet still hides every fixed element by its position utility class")
	}
	for _, chromeRule := range []string{`div.xixxii4 > div.xixxii4{display:none !important}`, `._abpb{display:none !important}`, `.xstkc06{display:none !important}`, `div[role="dialog"][aria-label="Watch this reel in the app"]{display:none !important}`} {
		if !strings.Contains(explore, chromeRule) {
			t.Errorf("Instagram sheet is missing the scoped app chrome rule %q", chromeRule)
		}
	}
	for _, loginOnly := range []string{loginRule, logoRule, `div[style*="border-radius: 16px"]`, `div[style*="padding-top: 12px"]`, `div[style*="aspect-ratio: 5"]`} {
		if strings.Contains(explore, loginOnly) {
			t.Errorf("Instagram Explore sheet carries sign-in-only rule %q", loginOnly)
		}
	}
	if fb := webReaderCleanCSS("https://m.facebook.com/"); !strings.Contains(fb, `._4g34 img[alt="facebook"]{display:block !important;height:37px !important;width:auto !important;margin:0 auto !important;object-fit:contain !important}`) {
		t.Errorf("Facebook sheet is missing the scoped logo rule")
	}
	for _, address := range []string{"https://www.facebook.com/", "https://example.com/"} {
		if strings.Contains(webReaderCleanCSS(address), rule) {
			t.Errorf("%s: sheet carries Instagram's rule", address)
		}
	}
}

func TestWebInstagramLoginLayout(t *testing.T) {
	h := newHeadlessBrowser(t)
	address := "https://www.instagram.com/accounts/login/"
	html := `<style>` + webReaderCleanCSS(address) + `
	body{margin:0}div{box-sizing:border-box}
	</style>
	<div>top</div>
	<div style="display:flex;flex-direction:row;align-items:center;justify-content:center;min-width: 44px; height: 44px; flex-grow:1; background: rgba(0,100,224,1.0000); padding-left:20px;padding-right:20px;"><div style="display:flex;flex-direction:row;align-items:center;justify-content:center;"><div style="display:block;line-height:1.3;text-align:start;">Log in</div></div></div>
	<div style="display:flex;flex-direction:row;align-items:center;justify-content:center;min-width: 44px; height: 44px; flex-grow:1; background: rgba(255,255,255,0.2000); border: 1px solid rgba(0,100,224,1.0000); padding-left:20px;padding-right:20px;"><div style="display:flex;flex-direction:row;align-items:center;justify-content:center;"><div style="display:block;line-height:1.3;text-align:start;">Create new account</div></div></div>
	<div style="display:flex;flex-direction:column;align-items:center;justify-content:center;padding-top: 12px;padding-bottom: 0px;"><div style="display:flex;flex-direction:row;justify-content:center;"><div style="display:block;line-height:1.3;text-align: start;">Forgot password?</div></div></div>
	<div style="display:flex;flex-direction:row;align-items:center;background: rgba(255,255,255,0.2000);border:1px solid rgba(224,226,228,1.0000);border-radius: 16px;padding-top: 10px;padding-bottom: 10px;padding-left:16px;padding-right:16px;"><div style="display:flex;flex-direction:column;flex-grow:1;"><div style="min-height:22px;">Username, email or mobile number</div></div></div>
	<div style="display:flex;flex-direction:row;align-items:center;background: rgba(255,255,255,0.2000);border:1px solid rgba(224,226,228,1.0000);border-radius: 16px;padding-top: 10px;padding-bottom: 10px;padding-left:16px;padding-right:16px;"><div style="display:flex;flex-direction:column;flex-grow:1;"><div style="min-height:22px;">Password</div></div></div>
	<div style="display:flex;flex-direction:column;align-items:center;justify-content:center;padding-top:20px;padding-bottom:20px;"><div style="display:flex;flex-direction:row;height: 12px; aspect-ratio: 5;align-items:stretch;background:#111111;">Meta</div></div>`
	_, layout := h.loadAt("iglogin", html, address)
	var fields, buttons []sdl.Rect
	var mark sdl.Rect
	var markSeen bool
	for _, bg := range layout.Backgrounds {
		switch {
		case bg.Color.R == 0 && bg.Color.G == 100 && bg.Color.B == 224 && bg.Color.A == 255:
			buttons = append(buttons, bg.Rect)
		case bg.Color.R == 255 && bg.Color.G == 255 && bg.Color.B == 255 && bg.Color.A == 51:
			if bg.Rect.H <= 70 {
				buttons = append(buttons, bg.Rect)
			} else {
				fields = append(fields, bg.Rect)
			}
		case bg.Color.R == 17 && bg.Color.G == 17 && bg.Color.B == 17:
			mark, markSeen = bg.Rect, true
		}
	}
	if len(fields) != 2 {
		t.Fatalf("field backgrounds = %d, want 2: %+v (all: %+v)", len(fields), fields, layout.Backgrounds)
	}
	if fields[0].Y+fields[0].H > fields[1].Y {
		t.Errorf("login fields overlap: first=%+v second=%+v", fields[0], fields[1])
	}
	if len(buttons) != 2 {
		t.Fatalf("button backgrounds = %d, want 2: %+v", len(buttons), buttons)
	}
	for _, label := range []string{"Log in", "Create new account"} {
		rowY := int32(-1)
		for _, row := range layout.Rows {
			for _, run := range row.Runs {
				if strings.Contains(run.Text, strings.Split(label, " ")[0]) {
					rowY = row.Y
					break
				}
			}
			if rowY >= 0 {
				break
			}
		}
		if rowY < 0 {
			t.Fatalf("no row for %q", label)
		}
		centred := false
		for _, b := range buttons {
			if d := rowY - b.Y; d >= 12 && d <= 18 {
				centred = true
			}
		}
		if !centred {
			t.Errorf("%q row y=%d is not centred in the button boxes %+v", label, rowY, buttons)
		}
	}
	forgotX := int32(-1)
	for _, row := range layout.Rows {
		for _, run := range row.Runs {
			if strings.Contains(run.Text, "Forgot") {
				forgotX = run.X
			}
		}
	}
	if forgotX < 250 || forgotX > 500 {
		t.Errorf("Forgot password x=%d is not centred in the 1000px page", forgotX)
	}
	if !markSeen {
		t.Fatal("Meta mark box was not painted")
	}
	if mark.W < 80 || mark.W > 100 {
		t.Errorf("Meta mark width = %+v, want about 90", mark)
	}
}

// TestWebInstagramLoginLogoSpacing proves the sign-in page keeps room above
// the wordmark and between the wordmark and the first field: the login sheet
// gives the wordmark a taller 80x108 box with object-fit:contain, so the
// picture stays centred inside it and the first field still starts below the
// box, not on top of it. The box stays centred in the page.
func TestWebInstagramLoginLogoSpacing(t *testing.T) {
	h := newHeadlessBrowser(t)
	address := "https://www.instagram.com/accounts/login/"
	pic := image.NewNRGBA(image.Rect(0, 0, 40, 30))
	for y := 0; y < 30; y++ {
		for x := 0; x < 40; x++ {
			pic.SetNRGBA(x, y, color.NRGBA{R: 220, G: 30, B: 30, A: 255})
		}
	}
	html := `<style>` + webReaderCleanCSS(address) + `
	body{margin:0}div{box-sizing:border-box}
	</style>
	<div style="display:flex;flex-direction:column;">
		<div style="display:flex;flex-direction:column;margin-top: 0px; margin-bottom: 20px; flex-grow: 1; flex-shrink: 100;">
			<div style="display:flex;flex-direction:row;width: 100%; align-items: center; justify-content: center;"><img alt="Instagram from Meta" src="` + headlessImageURI(pic) + `" style="max-height: 60px; min-height: 0px; object-fit: contain; overflow: hidden;"></div>
		</div>
		<div style="display:flex;flex-direction:column;"><div style="display:block;line-height:1.3;">Username, email or mobile number</div></div>
	</div>`
	_, layout := h.loadAt("igloginlogo", html, address)
	raster := h.rasterize("igloginlogo")
	if len(layout.Images) == 0 {
		t.Fatal("the wordmark did not lay out")
	}
	logo := layout.Images[0].Rect
	if logo.W < 117 || logo.W > 123 {
		t.Errorf("wordmark box width = %d, want 120 (80 CSS px)", logo.W)
	}
	if logo.H < 159 || logo.H > 165 {
		t.Errorf("wordmark box height = %d, want 162 (108 CSS px): the picture has no room above or below it", logo.H)
	}
	if logo.X < 420 || logo.X > 460 {
		t.Errorf("wordmark box x=%d, want it centred in the 1000px page (about 440)", logo.X)
	}
	// The 4:3 picture paints 120x90 inside the 120x162 box, centred, so the
	// red pixels start 36px below the top of the page and are 90px tall.
	redTop, redBottom := int32(-1), int32(-1)
	bounds := raster.Bounds()
	for y := 0; y < bounds.Dy(); y++ {
		for x := 0; x < bounds.Dx(); x++ {
			c := raster.NRGBAAt(x, y)
			if c.R > 150 && c.G < 100 && c.B < 100 {
				if redTop < 0 {
					redTop = int32(y)
				}
				redBottom = int32(y)
			}
		}
	}
	if redTop < 0 {
		t.Fatal("the wordmark picture did not paint")
	}
	if redTop < 30 || redTop > 42 {
		t.Errorf("wordmark picture starts at y=%d, want about 36 (24 CSS px of room above it)", redTop)
	}
	if band := redBottom - redTop + 1; band < 86 || band > 94 {
		t.Errorf("wordmark picture band height = %d px, want about 90 (60 CSS px, not stretched)", band)
	}
	_, row, ok := headlessFindRun(layout, "Username")
	if !ok {
		t.Fatalf("the first field label did not lay out: %v", headlessRunTexts(layout))
	}
	if row.Y < logo.Y+logo.H {
		t.Errorf("first field row y=%d sits on the wordmark box ending at %d", row.Y, logo.Y+logo.H)
	}
	if row.Y-(logo.Y+logo.H) > layout.RowH {
		t.Errorf("first field row y=%d is %d px below the wordmark box ending at %d, want it in the next row", row.Y, row.Y-(logo.Y+logo.H), logo.Y+logo.H)
	}
}

func TestWebFlexAspectRatioWidth(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}div{box-sizing:border-box}</style>
	<div style="display:flex;flex-direction:column;align-items:center;"><div style="height:12px;aspect-ratio:5;background:#111111;">Meta</div></div>`
	_, layout := h.load("flexaspect", html)
	for _, bg := range layout.Backgrounds {
		if bg.Color.R == 17 && bg.Color.G == 17 && bg.Color.B == 17 {
			if bg.Rect.W < 80 || bg.Rect.W > 100 {
				t.Errorf("aspect-ratio flex item = %+v, want width about 90", bg.Rect)
			}
			return
		}
	}
	t.Fatal("aspect-ratio flex item was not painted")
}
