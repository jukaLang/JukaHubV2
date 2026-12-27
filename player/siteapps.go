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
	// siteAppPrecacheTimeout bounds one site's page load (scripts included).
	// It is the open path's own limit for a site app page: the fetch timeout
	// plus the longer script wait (textbrowser.go siteAppScriptWait). A shorter
	// limit cut slow pages off while their scripts were still building them,
	// so the app opened without the warm page.
	siteAppPrecacheTimeout = 55 * time.Second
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
		ID:   siteAppIDInstagram,
		Name: siteAppNameInstagram,
		// The site's root page is only a sign-up splash in the reader: its
		// posts are built on the client after a sign-in. Explore is public
		// and loads topics, profiles and reels signed out.
		Home:  "https://www.instagram.com/explore/",
		Glyph: "instagram",
		Note:  "Photos and stories",
		Hosts: []string{"instagram.com"},
	},
	{
		ID:   siteAppIDFacebook,
		Name: siteAppNameFacebook,
		// m.facebook.com is Facebook's phone site. mbasic now redirects here
		// to the sign-in page. Facebook's current mobile login page throws in
		// its own load handler, so the root and login page use the classic
		// mobile identity that gets the clean login page; Watch, profiles and
		// posts use the current mobile Chrome identity so Facebook serves
		// their content instead of a browser-not-supported page
		// (browser_headers.go).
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

// siteAppFormAction rewrites a site's script-only form endpoint to the plain
// form endpoint its server accepts. Facebook's phone login page points its
// form at /login/device-based/login/async/ from page script; a normal POST
// there only gets a ServerJS script payload for the page to run, not a page or
// a redirect. The same server handles that POST at
// /login/device-based/regular/login/ — the address of its no-script form —
// answering with the login page and its error, or with the signed-in page.
// resolved is the absolute action address; any other action is left alone.
func siteAppFormAction(resolved string) string {
	u, err := url.Parse(strings.TrimSpace(resolved))
	if err != nil || u.Hostname() == "" {
		return resolved
	}
	app, ok := siteAppForHost(u.Hostname())
	if !ok || app.ID != siteAppIDFacebook {
		return resolved
	}
	const asyncPath, regularPath = "/login/device-based/login/async", "/login/device-based/regular/login/"
	path := strings.TrimSuffix(u.Path, "/")
	if !strings.HasSuffix(path, asyncPath) {
		return resolved
	}
	u.Path = strings.TrimSuffix(path, asyncPath) + regularPath
	return u.String()
}

// siteAppButtonType adapts a script-driven button of a site app to the
// reader. The reader runs a page's scripts when it loads the page, but it
// does not fire the click handler a button would run. Facebook's phone login
// page writes its Log in button as type="button": page script posts the form.
// The reader drew that button as a plain label, so the login form had no
// button to press. On a Facebook page, a type="button" button that carries a
// name or a value (the attributes a submit button sends with the form) is
// read as a submit button; the press then sends the form's fields. Every
// other button and every other site keeps its declared type.
func siteAppButtonType(pageURL, kind, attrs string) string {
	if kind != "button" {
		return kind
	}
	u, err := url.Parse(strings.TrimSpace(pageURL))
	if err != nil || u.Hostname() == "" || !browserFacebookPage(u, nil) {
		return kind
	}
	if htmlAttrValue(htmlTagAttribute(attrs, "name")) == "" && htmlAttrValue(htmlTagAttribute(attrs, "value")) == "" {
		return kind
	}
	return "submit"
}

// siteAppHomeRedirect sends the active site app's own Home link to the app's
// start page. Instagram's signed-out root page (https://www.instagram.com/ and
// the /?nb=l Home link of its bottom bar) is only a sign-up splash, while
// Explore is the public page the app opens on: inside the Instagram app, Home
// goes to Explore instead of the splash. Every other address and app is left
// alone. Pure.
func siteAppHomeRedirect(active, address string) string {
	if active != siteAppIDInstagram {
		return address
	}
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Hostname() == "" {
		return address
	}
	app, ok := siteAppForHost(u.Hostname())
	if !ok || app.ID != siteAppIDInstagram {
		return address
	}
	if u.Path != "" && u.Path != "/" {
		return address
	}
	return app.Home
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
