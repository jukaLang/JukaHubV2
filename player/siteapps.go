package main

// siteapps.go — Instagram and Facebook as site apps: shortcuts that open the
// built-in Browser as a small container for one site.
//
// Each site app has a fixed start page and its own hosts. Inside the container
// the browser sends a mobile browser identity, so the site serves its phone
// layout instead of the desktop one (browser_headers.go), and the site's own
// scripts see a phone in navigator too (webdom_runtime.go configJSON). Its
// start page gets a longer script pass: Instagram's app bundle is 5 MB of
// JavaScript (webdom_runtime.go webJSSiteAppBudget, textbrowser.go
// siteAppScriptWait). Home goes back to the site's start page while the page on
// screen belongs to that site (browser.go). Sign-in cookies stay in the
// browser's normal jar.
//
// So the first press is fast, the start pages are fetched into the Browser's
// page and HTTP caches after the first frame (deferStartupTask), one site at a
// time and only while online. Opening the app then shows the cached page at
// once, and the page's sheets and pictures come from the HTTP cache.

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	siteAppNameInstagram = "Instagram"
	siteAppNameFacebook  = "Facebook"
	siteAppIDInstagram   = "instagram"
	siteAppIDFacebook    = "facebook"

	// siteAppPrecacheDelay lets the first screen and its deferred work settle
	// before the background fetch starts.
	siteAppPrecacheDelay = 4 * time.Second
	// siteAppPrecacheTimeout bounds one site's page load (scripts included),
	// so a slow or walled site cannot hold the background task for long.
	siteAppPrecacheTimeout = 20 * time.Second
)

// siteApp is one website shown in its own Browser container.
type siteApp struct {
	ID    string
	Name  string
	Home  string
	Glyph string
	Note  string
	Hosts []string // registrable domains, matched with their subdomains
}

var siteApps = []siteApp{
	{
		ID:    siteAppIDInstagram,
		Name:  siteAppNameInstagram,
		Home:  "https://www.instagram.com/",
		Glyph: "instagram",
		Note:  "Photos and stories",
		Hosts: []string{"instagram.com"},
	},
	{
		ID:   siteAppIDFacebook,
		Name: siteAppNameFacebook,
		// m.facebook.com is Facebook's phone site. mbasic now redirects here
		// to the sign-in page. Facebook's current mobile login page throws in
		// its own load handler, so the container uses the classic mobile
		// identity (browser_headers.go) that gets the clean login page.
		Home:  "https://m.facebook.com/",
		Glyph: "facebook",
		Note:  "Friends and feeds",
		Hosts: []string{"facebook.com"},
	},
}

// siteAppByID finds a site app by its ID.
func siteAppByID(id string) (siteApp, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, app := range siteApps {
		if app.ID == id {
			return app, true
		}
	}
	return siteApp{}, false
}

// siteAppForHost finds the site app a hostname belongs to. Pure.
func siteAppForHost(host string) (siteApp, bool) {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" {
		return siteApp{}, false
	}
	for _, app := range siteApps {
		for _, domain := range app.Hosts {
			if host == domain || strings.HasSuffix(host, "."+domain) {
				return app, true
			}
		}
	}
	return siteApp{}, false
}

// siteAppForURL finds the site app an address belongs to. Pure.
func siteAppForURL(raw string) (siteApp, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return siteApp{}, false
	}
	return siteAppForHost(u.Hostname())
}

// siteAppMobilePage reports whether a request from page to target is for one
// of the site apps' sites and should carry a mobile browser identity: the
// Instagram and Facebook pages, their pictures and their scripts.
func siteAppMobilePage(page, target *url.URL) bool {
	for _, u := range []*url.URL{page, target} {
		if u == nil {
			continue
		}
		if _, ok := siteAppForHost(u.Hostname()); ok {
			return true
		}
	}
	return false
}

// ── The container state ───────────────────────────────────────────────────

// siteAppState remembers which site app the Browser was opened as. Render and
// event thread write it; it is guarded so tests and background work can read
// it safely.
var siteAppState struct {
	mu     sync.Mutex
	active string
}

func siteAppActiveID() string {
	siteAppState.mu.Lock()
	defer siteAppState.mu.Unlock()
	return siteAppState.active
}

func siteAppSetActive(id string) {
	siteAppState.mu.Lock()
	siteAppState.active = id
	siteAppState.mu.Unlock()
}

// siteAppNoteNavigation keeps or drops the container when the browser moves
// to a new address: a page inside the active site stays in the container, a
// page anywhere else leaves it. Pure read of the active app.
func siteAppNoteNavigation(address string) {
	active := siteAppActiveID()
	if active == "" {
		return
	}
	if app, ok := siteAppForURL(address); !ok || app.ID != active {
		siteAppSetActive("")
	}
}

// siteAppContainerHome is the Home target while the Browser is in a site app
// container: the app's start page, when the page on screen still belongs to
// that app. Pure.
func siteAppContainerHome(active, address string) (siteApp, bool) {
	if active == "" {
		return siteApp{}, false
	}
	app, ok := siteAppByID(active)
	if !ok {
		return siteApp{}, false
	}
	page, ok := siteAppForURL(address)
	if !ok || page.ID != app.ID {
		return siteApp{}, false
	}
	return app, true
}

// siteAppStartAddress is the page the app opens: the app's start page, or the
// page already on screen when it is inside the same app (so coming back to the
// app from Home resumes rather than reloads the feed). Pure.
func siteAppStartAddress(app siteApp, current string) string {
	if page, ok := siteAppForURL(current); ok && page.ID == app.ID {
		return strings.TrimSpace(current)
	}
	return app.Home
}

// siteAppOpen opens a site app in the built-in Browser. Main thread.
func siteAppOpen(config *Config, id string) bool {
	app, ok := siteAppByID(id)
	if !ok || config == nil {
		return false
	}
	address := siteAppStartAddress(app, textBrowserAddress(config))
	return openBrowserAtURLAs(config, address, app.ID)
}

// ── Background pre-cache ──────────────────────────────────────────────────

// siteAppOnline is the connectivity question the pre-cache asks; a variable so
// tests can answer it without a network.
var siteAppOnline = IsOnline

var siteAppPrecache struct {
	once sync.Once
}

func init() {
	deferStartupTask("site-apps-precache", func() {
		siteAppPrecache.once.Do(func() {
			go func() {
				time.Sleep(siteAppPrecacheDelay)
				siteAppPrecacheAll(context.Background())
			}()
		})
	})
}

// siteAppPrecacheAll warms the Browser's page cache with each site app's start
// page, one at a time. It returns the apps whose page was cached. Any goroutine.
func siteAppPrecacheAll(ctx context.Context) []siteApp {
	var warmed []siteApp
	for _, app := range siteApps {
		if ctx.Err() != nil {
			break
		}
		if siteAppPrecacheOne(ctx, app) {
			warmed = append(warmed, app)
		}
	}
	return warmed
}

// siteAppPrecacheOne fetches one site app's start page into the Browser page
// cache. The parse and script pass run once here; opening the app then finds
// the finished page. It reports whether a usable page is cached. Any goroutine.
func siteAppPrecacheOne(ctx context.Context, app siteApp) bool {
	if !siteAppOnline() {
		return false
	}
	address, err := normalizeTextBrowserURL(app.Home)
	if err != nil {
		return false
	}
	if _, ok := browserCachedPage(address); ok {
		return true // already warm (opened or cached earlier this run)
	}
	fetch := currentBrowserPageFetcher()
	loadCtx, cancel := context.WithTimeout(ctx, siteAppPrecacheTimeout)
	defer cancel()
	page := fetch(browserNavigation{URL: address, Context: loadCtx}, webJSLoadGeneration())
	if page.FinalURL == "" || page.Fail != nil {
		return false
	}
	// Only keep a page that stayed on the app's own site: a redirect off the
	// site (a wall or a sign-in page on another host) is not the app's page.
	if hosted, ok := siteAppForURL(page.FinalURL); !ok || hosted.ID != app.ID {
		return false
	}
	browserCachePage(address, page)
	return true
}
