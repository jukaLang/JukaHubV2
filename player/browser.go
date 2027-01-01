package main

// browser.go — JukaHub's built-in, controller-first web browser.
//
// The device has no system browser, no X11 and no window manager, so a support
// link or a GitHub issue is otherwise unreachable. This browser turns the
// existing textbrowser element into a real (if deliberately simple) reading
// browser: an address bar, back/forward history, a link picker for anchors on
// the page, and quick links to the JukaHub repository and issue tracker.
//
// It is the default browser JukaHub opens, on every device: every Browser
// entry (Home, chat links, sign-in portals) lands here, so the same pages,
// controls and memory budget hold on a Smart Pro and on a PC. Pages that need
// more than it draws have a way out in its Select menu — the desktop's
// browser on a PC, the WPE browser once it is installed on a handheld
// (wpebrowser.go) — but nothing opens them first.

import (
	"bytes"
	"fmt"
	htmlstd "html"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	browserSceneName       = "Browser"
	browserContentVariable = "browser_content"
	browserReposURL        = "https://github.com/jukaLang/JukaHubV2"
	// The start page and the search engine are settings (Settings → Browser,
	// browser_engines.go): brwHomeURL and brwSearchURLFor. Out of the box they
	// are DuckDuckGo Lite, which is server-rendered and readable in the text
	// browser, so the tile opens straight onto a search box.
	browserIssuesURL   = "https://github.com/jukaLang/JukaHubV2/issues"
	browserNewIssueURL = "https://github.com/jukaLang/JukaHubV2/issues/new"

	browserHistoryLimit = 40
	browserLinkLimit    = 80
	// browserUploadMax bounds one file a form sends: a page must not be able
	// to read an arbitrarily large local file into memory on the SD card.
	browserUploadMax = 32 << 20
)

type browserLink struct {
	Text string
	URL  string
}

// browserPage is one fetched page: reader text plus the anchors extracted from
// the same HTML. Keeping both in one result means the link picker can never
// show anchors from a previous page.
type browserPage struct {
	Text     string
	Links    []browserLink
	FinalURL string
	// Doc is the styled document the renderer draws instead of the plain text
	// extract (nil when the page had no readable markup).
	Doc *webDocument
	// Blocked is how many ad/tracker subresource requests the load skipped.
	Blocked int
	// Fail is set when the load produced no page: the browser draws its card
	// (brw_offline.go) instead of the text above.
	Fail *brwFailure
	// ScriptShell marks a script-only app shell the script pass could not
	// fill: the loader queues its WPE hand-off (brw_auto_wpe.go) instead of
	// drawing a near-empty page.
	ScriptShell bool
}

var browserState = struct {
	mu      sync.Mutex
	links   map[string][]browserLink
	history []string
	index   int
}{links: map[string][]browserLink{}, index: -1}

var browserHomeLoaded bool
var browserResumeURL string

// ensureBrowserScene gives the browser a home in memory. The handheld config is
// deliberately pruned and older installs may not have a Browser scene at all,
// so the scene is injected exactly like the Alarm scene: the user's config file
// is never rewritten.
func ensureBrowserScene(config *Config) {
	if config == nil {
		return
	}
	for i := range config.Scenes {
		if config.Scenes[i].Name != browserSceneName {
			continue
		}
		if config.Scenes[i].Description == browserSceneDescription {
			// The injected scene itself (this run's, or one a saved copy of the
			// config carried back): it follows the full-screen switch, so the
			// layout and brwFullScreenOn cannot disagree.
			config.Scenes[i].Elements = browserSceneElements(config)
		} else {
			// A Browser scene the config ships itself keeps the layout it was
			// authored with: no full-screen page, no bars hidden, no rebuild.
			brwFullScreenOn = false
		}
		return
	}
	config.Scenes = append(config.Scenes, SceneConfig{
		Name:        browserSceneName,
		Icon:        "@",
		Description: browserSceneDescription,
		Background:  "#0B0F17",
		Elements:    browserSceneElements(config),
	})
}

// browserSceneElements builds the Browser scene's elements for the layout the
// config asks for, and records that layout (brwFullScreenOn) so the renderer
// and the hit tests measure the page the way it was built: the page alone,
// covering the screen (brw_fullscreen.go), or the classic page framed by its
// toolbar and a row of chips.
func browserSceneElements(config *Config) []Element {
	// Scale the injected scene from the 1280x720 design so it fits the smaller
	// handheld panels too instead of running off the bottom of the screen.
	width, height := screenWidth, screenHeight
	if width <= 0 {
		width = 1280
	}
	if height <= 0 {
		height = 720
	}
	brwFullScreenOn = brwFullScreenSetting(config)
	if brwFullScreenOn {
		return brwFullscreenElements(width, height)
	}
	textBrowser := Element{
		Type:     "textbrowser",
		Text:     "web",
		Color:    "#0c0f16",
		X:        scaleX(24, width),
		Y:        scaleY(72, height),
		Width:    StringOrInt(strconv.Itoa(int(scaleX(1232, width)))),
		Height:   StringOrInt(strconv.Itoa(int(scaleY(496, height)))),
		Variable: browserContentVariable,
		Font:     "small",
	}
	buttons := []struct {
		label   string
		trigger string
	}{
		{"Back", "browser_back"},
		{"Forward", "browser_forward"},
		{"Reload", "browser_reload"},
		{"Links", "browser_links"},
		// Filter turns ad/tracker blocking off for the current site and
		// reloads it, which is the way back from a page that needs the very
		// request the filter drops.
		{"Filter", "browser_filter"},
		// Search is the controller shortcut to the web search box; without
		// it the address bar was the only way in, and that needed a mouse.
		{"Search", "browser_search"},
		{"Home", "browser_home"},
		{"Issues", "browser_issues"},
		// Sites lists the hosts the jar holds, one row each, so one site can be
		// signed out without losing every other login. It is also the controller
		// route into the picker a tap on the cookie strip opens.
		{"Sites", "browser_cookie_sites"},
		// The saved session lives on the card, so forgetting it needs a
		// controller path on this screen rather than a delete-a-file note in
		// the docs. The chip asks twice before it drops anything.
		{"Forget", "browser_forget_cookies"},
		// Save puts the page on screen on the saved list. A page sent in a
		// chat message, or a release-notes link, otherwise costs a full
		// retyping session on a D-pad to reach a second time.
		{"Save", "browser_bookmark_save"},
		// Marks opens that list. The chip carries the count, so a page saved
		// from a link is visible on the chip that opens it.
		{"Marks", "browser_bookmarks"},
		// Find searches the page already on screen. A long issue or release
		// page is otherwise a minute of D-pad paging to reach one paragraph.
		{"Find", "browser_find"},
		// Info opens Site info for the page: its connection, certificate and
		// security headers (brw_siteinfo.go). The padlock in the address bar,
		// `i` and the Select menu's Site info open the same sheet.
		{"Info", "browser_site_info"},
		// Print writes the page on screen to a PDF in Downloads.
		{"Print", "browser_print"},
		{"Reader", "browser_reader_mode"},
		{"Copy", "browser_copy_text"},
		{"Offline", "browser_save_offline"},
		{"Read", "browser_read_aloud"},
		{"Auto", "browser_auto_scroll"},
		{"Night", "browser_night_mode"},
		{"URL", "browser_copy_url"},
	}
	// The chips share the content width, but not equally: each one is as wide
	// as its own word needs to be at this panel's size — measured with the font
	// the row is drawn in, then expressed in the 1232px design column the scene
	// is written in — and the column's surplus is shared out pro rata on top.
	// Equal shares sized the row by the number of actions alone, so once the row
	// grew past nine the widest label ("Forward") no longer fit its chip on any
	// panel, and a chip whose label is clipped is a control the user has to guess
	// at.
	const (
		chipRowX = int32(24)
		chipRowW = int32(1232)
		chipGap  = int32(5)
	)
	chipCount := int32(len(buttons))
	chipAvail := chipRowW - chipGap*(chipCount-1)
	chipFont, _ := getCachedFont(config, "small")
	chipWidths := make([]int32, chipCount)
	var chipDemand int32
	if chipFont == nil {
		// Nothing to measure with (a headless start): equal shares, which is what
		// the row used before it was sized by label.
		for i := range chipWidths {
			chipWidths[i] = chipAvail / chipCount
		}
	} else {
		for i, b := range buttons {
			labelW, _, err := measureUIText(chipFont, b.label)
			if err == nil {
				// Ceil, so the width this is expressed at never rounds the label
				// down below what the row gives it.
				need := (int32(labelW) + 2*SpaceXS) * HomeBaseWidth
				chipWidths[i] = (need + width - 1) / width
			}
			chipDemand += chipWidths[i]
		}
		switch {
		case chipDemand > 0 && chipDemand < chipAvail:
			extra := chipAvail - chipDemand
			for i := range chipWidths {
				chipWidths[i] += extra * chipWidths[i] / chipDemand
			}
		case chipDemand > chipAvail:
			// A theme or an accessibility size so large the row cannot hold its own
			// labels: shrink in proportion rather than run off the design column.
			for i := range chipWidths {
				chipWidths[i] = chipWidths[i] * chipAvail / chipDemand
			}
		}
	}
	elements := []Element{textBrowser}
	chipX := chipRowX
	for i, b := range buttons {
		elements = append(elements, Element{
			Type:    "button",
			Text:    b.label,
			Color:   "$labelColor",
			BgColor: "$buttonColor",
			X:       scaleX(chipX, width),
			Y:       scaleY(584, height),
			Width:   StringOrInt(strconv.Itoa(int(scaleX(chipWidths[i], width)))),
			Height:  StringOrInt(strconv.Itoa(int(scaleY(44, height)))),
			Trigger: b.trigger,
			Font:    "small",
		})
		chipX += chipWidths[i] + chipGap
	}
	return elements
}

// findBrowserElement returns the first web textbrowser in the current scene,
// falling back to any scene so a trigger still works while a transition settles.
func findBrowserElement(config *Config) (Element, bool) {
	if config == nil || len(config.Scenes) == 0 {
		return Element{}, false
	}
	if currentSceneIndex >= 0 && currentSceneIndex < len(config.Scenes) {
		for _, elem := range config.Scenes[currentSceneIndex].Elements {
			if elem.Type == "textbrowser" && textBrowserElementSource(elem) == textBrowserSourceWeb {
				return elem, true
			}
		}
	}
	for _, scene := range config.Scenes {
		for _, elem := range scene.Elements {
			if elem.Type == "textbrowser" && textBrowserElementSource(elem) == textBrowserSourceWeb {
				return elem, true
			}
		}
	}
	return Element{}, false
}

func findBrowserElementByVariable(config *Config, variable string) (Element, bool) {
	if config == nil || variable == "" {
		return Element{}, false
	}
	for _, scene := range config.Scenes {
		for _, elem := range scene.Elements {
			if elem.Type == "textbrowser" && elem.Variable == variable {
				return elem, true
			}
		}
	}
	return Element{}, false
}

// openBrowserHome opens the built-in Browser on its start page. The scene is
// injected on demand, so a config that predates the browser still works.
func openBrowserHome(config *Config) {
	if config == nil {
		return
	}
	// The default browser can be WPE (brw_browser_switch.go).
	if brwDefaultBrowserIsWPE(config) && wpeLaunch(config, "") {
		return
	}
	siteAppSetActive("")
	home := brwHomeURL(config)
	ensureBrowserScene(config)
	idx := sceneIndexExact(config, browserSceneName)
	if idx < 0 {
		showToast("The browser is not available on this build", ToastError())
		return
	}
	browserHomeLoaded = false
	browserResumeURL = ""
	browserPendingURL = ""
	// The home page the user chose, or the search engine's start page.
	config.Variables.Custom[textBrowserURLVariable] = home
	changeSceneTo(config, idx)
	if currentSceneIndex == idx {
		// Already on the Browser scene: no transition will refresh the page.
		if elem, ok := findBrowserElement(config); ok {
			browserHomeLoaded = true
			loadTextBrowserURL(config, elem, home)
		}
	}
}

// openBrowserAtURL opens the built-in Browser on a specific page. Chat links
// use it, so a URL in a message is one click away from being read instead of
// only being copied out of the bubble.
func openBrowserAtURL(config *Config, rawURL string) bool {
	return openBrowserAtURLAs(config, rawURL, "")
}

// openBrowserAtURLAs is openBrowserAtURL with an optional site app container
// (siteapps.go): siteAppID "" is the ordinary browser, a site app's ID opens
// the Browser in that app's container so Home returns to the site's start
// page.
func openBrowserAtURLAs(config *Config, rawURL, siteAppID string) bool {
	if config == nil {
		return false
	}
	address, err := normalizeTextBrowserURL(rawURL)
	if err != nil {
		showToast("Cannot open that link: "+err.Error(), ToastError())
		return false
	}
	// A YouTube video goes straight to the player: the reader cannot show its
	// page, and opening the browser first only to leave it again would cost
	// two scene changes (browser_youtube.go).
	if link, ok := brwYouTubeVideo(address); ok {
		brwPlayYouTube(config, link, "")
		return true
	}
	// The default browser can be WPE; a site app keeps its own built-in
	// container so Home still returns to the site's start page.
	if siteAppID == "" && brwDefaultBrowserIsWPE(config) && wpeLaunch(config, address) {
		return true
	}
	ensureBrowserScene(config)
	idx := sceneIndexExact(config, browserSceneName)
	if idx < 0 {
		showToast("The browser is not available on this build", ToastError())
		return false
	}
	// Claim the start page so the scene's own refresh cannot replace the URL
	// the user asked for with the home page.
	siteAppSetActive(siteAppID)
	browserHomeLoaded = true
	browserResumeURL = ""
	config.Variables.Custom[textBrowserURLVariable] = address
	config.Variables.Custom[browserContentVariable] = "Loading " + address + " ..."
	changeSceneTo(config, idx)
	if currentSceneIndex == idx {
		browserPendingURL = ""
		if elem, ok := findBrowserElement(config); ok {
			loadTextBrowserURL(config, elem, address)
		}
		return true
	}
	// The scene is still on its way in: its arrival loads the page
	// (browserEnsureHome).
	browserPendingURL, browserPendingAt = address, sdl.GetTicks64()
	return true
}

// browserPendingURL is the page openBrowserAtURL asked for while the Browser
// scene was still fading in; browserEnsureHome loads it on arrival. The flag
// that keeps the start page from replacing the link (browserHomeLoaded) also
// kept the link itself from loading, so a link opened from Chat, Home search
// or a paired device sat on "Loading …" for good.
var (
	browserPendingURL string
	browserPendingAt  uint64
)

// browserPendingMaxAge bounds how long a pending page waits: a scene change
// that never happened must not load it on some later visit.
const browserPendingMaxAge = 5000

// browserOpenURL loads a URL into the current browser element.
func browserOpenURL(config *Config, rawURL string) bool {
	// A Screen Share link from another JukaHub is watched full screen: its
	// page is an MJPEG viewer, which this browser does not play, and the link
	// is how a share is handed over (cast_watch.go).
	if castWatchIsShareLink(rawURL) {
		if err := castWatchStart(rawURL); err != nil {
			ShowToast(err.Error(), ToastKindWarning)
			return true
		}
		ShowToast("Watching the share · B closes it", ToastKindInfo)
		return true
	}
	// The default browser can be WPE (brw_browser_switch.go).
	if brwDefaultBrowserIsWPE(config) && wpeLaunch(config, rawURL) {
		return true
	}
	elem, ok := findBrowserElement(config)
	if !ok {
		showToast("Browser is not available on this screen", ToastError())
		return false
	}
	loadTextBrowserURL(config, elem, rawURL)
	return true
}

func browserBack(config *Config) {
	if open, _, _, _ := castWatchSnapshot(); open {
		castWatchStop()
		return
	}
	// Look for the page to load into before stepping the history: the step
	// commits the cursor, so doing it first meant a press with no browser on
	// screen consumed an entry and the next press skipped a page.
	elem, found := findBrowserElement(config)
	if !found {
		return
	}
	address, ok := browserHistoryStep(-1)
	if !ok {
		showToast("No previous page", ToastInfo())
		return
	}
	loadTextBrowserURLAt(config, elem, address, false)
}

func browserForward(config *Config) {
	elem, found := findBrowserElement(config)
	if !found {
		return
	}
	address, ok := browserHistoryStep(1)
	if !ok {
		showToast("No next page", ToastInfo())
		return
	}
	loadTextBrowserURLAt(config, elem, address, false)
}

// browserHome loads the browser's home page, the same way a browser's home
// button does: the one chosen in Settings → Browser, or the search engine's
// start page. Inside a site app container (siteapps.go) it returns to that
// site's start page while the page on screen belongs to the site.
func browserHome(config *Config) {
	elem, ok := findBrowserElement(config)
	if !ok {
		return
	}
	target := brwHomeURL(config)
	if app, ok := siteAppContainerHome(siteAppActiveID(), textBrowserAddress(config)); ok {
		target = app.Home
	}
	loadTextBrowserURL(config, elem, target)
}

// browserToggleAdFilter flips ad/tracker filtering for the site on screen and
// reloads the page, so the recovery is one press instead of a settings hunt.
// The setting is per host, not per URL: an article and its comment page break
// or work together.
func browserToggleAdFilter(config *Config) bool {
	elem, ok := findBrowserElement(config)
	if !ok {
		showToast("Browser is not available on this screen", ToastError())
		return false
	}
	address := textBrowserAddress(config)
	site := browserAdBlockSiteKey(address)
	if site == "" {
		showToast("Open a page before turning the filter off", ToastInfo())
		return false
	}
	// With Settings → Browser → Block ads and trackers off there is nothing
	// to turn on or off per site (brw_adblock.go).
	if !browserBlockAdsEnabled() {
		ShowToast("Blocking ads and trackers is off · Settings → Browser turns it on", ToastKindInfo)
		return false
	}
	off := browserAdBlockOff(site)
	if err := setBrowserAdBlockOff(site, !off); err != nil {
		showToast("Cannot save the filter setting: "+err.Error(), ToastError())
		return false
	}
	setBrowserAdBlockView(elem.Variable, browserAdBlockView{Site: site, Off: !off})
	if off {
		ShowToast("Ad filtering on for "+site, ToastKindInfo)
	} else {
		ShowToast("Ad filtering off for "+site+" — reloading", ToastKindInfo)
	}
	PlayActivateSound()
	browserReload(config)
	return true
}

// browserForgetConfirm arms the Forget chip for one press. Dropping a session
// on a handheld means retyping a login on a D-pad, so the chip asks first and
// forgets on the second press inside browserForgetConfirmWindow — the same
// two-press rule the Wi-Fi picker uses before it forgets a saved network.
var browserForgetConfirm = struct {
	armedAt time.Time
}{}

// browserForgetCookiesAction is the Forget chip. The page is reloaded after the
// drop so what is on screen stops being the signed-in copy: the reload fetches
// the URL again, now without the session cookie.
func browserForgetCookiesAction(config *Config) bool {
	stored := browserCookiesCount()
	if stored == 0 {
		browserForgetConfirm.armedAt = time.Time{}
		ShowToast("No cookies are stored", ToastKindInfo)
		return false
	}
	if browserForgetConfirm.armedAt.IsZero() || time.Since(browserForgetConfirm.armedAt) > browserForgetConfirmWindow {
		browserForgetConfirm.armedAt = time.Now()
		PlayNavSound()
		ShowToast("Press Forget again to drop "+browserCookieCountLabel(stored), ToastKindWarning)
		return false
	}
	browserForgetConfirm.armedAt = time.Time{}
	dropped, err := browserForgetCookies()
	if err != nil {
		ShowToast("Cannot forget cookies: "+err.Error(), ToastKindError)
		return false
	}
	PlayActivateSound()
	ShowToast("Forgot "+browserCookieCountLabel(dropped)+" — reloading", ToastKindInfo)
	browserReloadIfOpen(config)
	return true
}

// browserReloadIfOpen reloads the page that is on screen, if there is one. A
// session that was just dropped is only visibly gone once the page is fetched
// again, but with an empty address the browser would fall back to its start page
// and fetch for nothing.
func browserReloadIfOpen(config *Config) {
	if config == nil {
		return
	}
	if address, _ := config.Variables.Custom[textBrowserURLVariable].(string); strings.TrimSpace(address) != "" {
		browserReload(config)
	}
}

// browserCookieCountLabel keeps the count readable in a toast: "1 cookie", not
// "1 cookie(s)".
func browserCookieCountLabel(n int) string {
	if n == 1 {
		return "1 cookie"
	}
	return strconv.Itoa(n) + " cookies"
}

// browserForgetChipLabel is the Forget chip's text: the saved session is worth
// seeing before you press anything, so the chip carries the count. Zero keeps
// the plain word, which reads as "nothing to drop" next to the press-time
// toast, and the count is capped so the widest label still fits the chip at the
// small font.
func browserForgetChipLabel(n int) string {
	switch {
	case n <= 0:
		return "Forget"
	case n > 99:
		return "Forget 99+"
	default:
		return "Forget " + strconv.Itoa(n)
	}
}

// browserCookieSitesShown is how many hosts the strip under the page names
// before it counts the rest. Three fits the panel at the small font on the
// 800px handheld, and the "+N more" tail keeps a busy jar from turning the
// line into a wall of domains.
const browserCookieSitesShown = 3

// browserCookieSitesLine is the line under the page: which sites the saved
// cookies belong to, so the count on the Forget chip is attached to a host
// instead of being a bare number. An empty jar says so rather than leaving the
// strip blank, which also tells the user the chip's plain "Forget" has nothing
// behind it.
func browserCookieSitesLine(sites []browserCookieSite) string {
	if len(sites) == 0 {
		return "No saved cookies"
	}
	names := make([]string, 0, browserCookieSitesShown+1)
	for i, site := range sites {
		if i == browserCookieSitesShown {
			names = append(names, "+"+strconv.Itoa(len(sites)-browserCookieSitesShown)+" more")
			break
		}
		names = append(names, site.Domain)
	}
	prefix := "Saved cookies: "
	if len(sites) == 1 {
		prefix = "Saved cookie: "
	}
	return prefix + strings.Join(names, ", ")
}

// browserSyncForgetChip rewrites the Forget chip with the live count. It runs
// once per frame while the Browser is on screen and writes the element only
// when the text differs, so an unchanged count costs one string compare. The
// rewrite is what makes the count visible to every route that can change it,
// rather than only to the press that acts on it.
func browserSyncForgetChip(config *Config) {
	if config == nil {
		return
	}
	label := browserForgetChipLabel(browserCookiesCount())
	for s := range config.Scenes {
		if config.Scenes[s].Name != browserSceneName {
			continue
		}
		for i := range config.Scenes[s].Elements {
			elem := &config.Scenes[s].Elements[i]
			if elem.Trigger == "browser_forget_cookies" && elem.Text != label {
				elem.Text = label
			}
		}
		return
	}
}

// browserBookmarkTitle is the label a saved page gets: the styled document's
// own <title> when the page had one, otherwise the host. A bookmark whose
// label is a bare URL is one nobody can pick out of a list.
func browserBookmarkTitle(config *Config, elem Element) string {
	if doc := browserDocumentFor(elem.Variable); doc != nil {
		if title := strings.TrimSpace(doc.Title); title != "" {
			return title
		}
	}
	return browserLinkHost(textBrowserAddress(config))
}

// browserBookmarkSaveAction is the Save chip: it puts the page on screen on
// the saved list. Saving a page that is already saved is not an error the user
// has to undo — it refreshes the title and says so, so pressing Save twice on
// something you mean to keep is harmless.
func browserBookmarkSaveAction(config *Config) bool {
	elem, ok := findBrowserElement(config)
	if !ok {
		showToast("Browser is not available on this screen", ToastError())
		return false
	}
	address := textBrowserAddress(config)
	if browserAdBlockSiteKey(address) == "" ||
		strings.TrimSpace(address) == "" ||
		strings.HasPrefix(strings.TrimSpace(address), "Enter a website") {
		showToast("Open a page before saving it", ToastInfo())
		return false
	}
	if browserBookmarkHas(address) {
		// Already saved: move it back to the top and confirm, rather than
		// silently duplicating it or refusing the press.
		browserBookmarkAdd(address, browserBookmarkTitle(config, elem))
		PlayActivateSound()
		ShowToast("Already in Saved pages — moved to the top", ToastKindInfo)
		return true
	}
	if !browserBookmarkAdd(address, browserBookmarkTitle(config, elem)) {
		showToast("Could not save this page", ToastError())
		return false
	}
	PlayActivateSound()
	ShowToast("Saved “"+browserBookmarkTitle(config, elem)+"”", ToastKindInfo)
	return true
}

// browserSyncBookmarkChips rewrites the Save and Marks chips with live state,
// the same way the Forget chip carries the cookie count. Save reads "Saved"
// when the page on screen is already on the list, so the chip answers "is this
// kept?" without a press; Marks carries the list's length, so a page saved
// from a link is visible on the chip that opens it. Both write only when the
// text differs, so an unchanged frame costs two string compares.
func browserSyncBookmarkChips(config *Config) {
	if config == nil {
		return
	}
	saveLabel := "Save"
	if _, ok := findBrowserElement(config); ok && browserBookmarkHas(textBrowserAddress(config)) {
		saveLabel = "Saved"
	}
	marksLabel := browserMarksChipLabel(browserBookmarksCount())
	for s := range config.Scenes {
		if config.Scenes[s].Name != browserSceneName {
			continue
		}
		for i := range config.Scenes[s].Elements {
			elem := &config.Scenes[s].Elements[i]
			switch elem.Trigger {
			case "browser_bookmark_save":
				if elem.Text != saveLabel {
					elem.Text = saveLabel
				}
			case "browser_bookmarks":
				if elem.Text != marksLabel {
					elem.Text = marksLabel
				}
			}
		}
		return
	}
}

// browserMarksChipLabel is the Marks chip's text: the saved-page count, so the
// list's size is visible before it is opened. Zero keeps the plain word, which
// reads as "nothing saved yet" next to the panel's own empty-state toast, and
// the count is capped so the widest label still fits its chip.
func browserMarksChipLabel(n int) string {
	switch {
	case n <= 0:
		return "Marks"
	case n > 99:
		return "Marks 99+"
	default:
		return "Marks " + strconv.Itoa(n)
	}
}

func browserReload(config *Config) {
	elem, ok := findBrowserElement(config)
	if !ok {
		return
	}
	address := textBrowserAddress(config)
	// Reload means "ask the server again": drop the cached copy so a page that
	// rendered stale or half-loaded is not served from memory. The key is the
	// normalized address, which is what the loader stored it under.
	forget := address
	if normalized, err := normalizeTextBrowserURL(address); err == nil {
		forget = normalized
	}
	browserForgetPage(forget)
	reloadTextBrowserURL(config, elem, address)
}

// browserEnsureHome loads the start page the first time the Browser scene is
// opened. Returning to an already-used browser keeps the current page.
//
// It used to skip the load when the content variable already held something,
// on the theory that a filled page was one this run had opened. It never was:
// the content and the address are saved with the rest of the config, so the
// check meant every launch came back to whatever the last run was reading — a
// news home page, in the report that prompted this — with a stale address bar
// and no request going out. The saved page is not a decision this session made.
// An explicit request still wins, because openBrowserAtURL and openBrowserHome
// claim the flag before the scene is shown.
func browserEnsureHome(config *Config) {
	if config == nil {
		return
	}
	// A page openBrowserAtURL asked for on the way in comes first.
	if pending := browserPendingURL; pending != "" {
		browserPendingURL = ""
		if sdl.GetTicks64()-browserPendingAt <= browserPendingMaxAge {
			if elem, ok := findBrowserElement(config); ok {
				loadTextBrowserURL(config, elem, pending)
			}
			return
		}
		// Its scene change never happened (another fade was running), so its
		// "Loading …" was never followed by a load: the start page replaces it.
		browserHomeLoaded = false
	}
	if browserHomeLoaded {
		return
	}
	elem, ok := findBrowserElement(config)
	if !ok {
		return
	}
	browserHomeLoaded = true
	if resume := browserResumeURL; resume != "" {
		browserResumeURL = ""
		config.Variables.Custom[textBrowserURLVariable] = resume
		loadTextBrowserURLAt(config, elem, resume, false)
		return
	}
	home := brwHomeURL(config)
	config.Variables.Custom[textBrowserURLVariable] = home
	loadTextBrowserURLAt(config, elem, home, true)
}

// ── History ──────────────────────────────────────────────────────────────

func browserRecordURL(address string) {
	browserRecordURLMode(address, false)
}

// A form submission is a new history entry even when it posts to the page's
// own URL. Back should step to the earlier visit rather than skip it.
func browserRecordURLMode(address string, force bool) {
	address = strings.TrimSpace(address)
	if address == "" {
		return
	}
	if incognitoOn(appConfig) {
		return
	}
	browserState.mu.Lock()
	defer browserState.mu.Unlock()
	if !force && browserState.index >= 0 && browserState.index < len(browserState.history) &&
		browserState.history[browserState.index] == address {
		return
	}
	if browserState.index+1 < len(browserState.history) {
		browserState.history = browserState.history[:browserState.index+1]
	}
	browserState.history = append(browserState.history, address)
	if len(browserState.history) > browserHistoryLimit {
		drop := len(browserState.history) - browserHistoryLimit
		browserState.history = browserState.history[drop:]
	}
	browserState.index = len(browserState.history) - 1
}

// browserReplaceURL rewrites the current history entry after a redirect: the
// page the reader is on is the one the redirect landed on, and Back must not
// step through a URL that was only ever a hop to it.
func browserReplaceURL(from, to string) {
	from, to = strings.TrimSpace(from), strings.TrimSpace(to)
	if from == "" || to == "" || from == to {
		return
	}
	if incognitoOn(appConfig) {
		return
	}
	browserState.mu.Lock()
	defer browserState.mu.Unlock()
	if browserState.index >= 0 && browserState.index < len(browserState.history) &&
		browserState.history[browserState.index] == from {
		browserState.history[browserState.index] = to
	}
}

func browserHistoryStep(delta int) (string, bool) {
	browserState.mu.Lock()
	defer browserState.mu.Unlock()
	next := browserState.index + delta
	if next < 0 || next >= len(browserState.history) {
		return "", false
	}
	browserState.index = next
	return browserState.history[next], true
}

// ── Link extraction ──────────────────────────────────────────────────────

// extractBrowserLinks pulls anchors out of the raw HTML before the reader text
// strips them. Relative URLs are resolved against the final page URL, so a
// GitHub issue list can be followed without retyping addresses.
func extractBrowserLinks(source string, base *url.URL) []browserLink {
	if base == nil {
		return nil
	}
	lower := asciiLower(source)
	var links []browserLink
	seen := map[string]bool{}
	for pos := 0; pos < len(source) && len(links) < browserLinkLimit; {
		rel := strings.Index(lower[pos:], "<a")
		if rel < 0 {
			break
		}
		start := pos + rel
		after := start + 2
		if after < len(source) && source[after] != ' ' && source[after] != '\t' &&
			source[after] != '\r' && source[after] != '\n' && source[after] != '>' && source[after] != '/' {
			pos = after
			continue
		}
		end := findTextBrowserTagEnd(source, after)
		if end < 0 {
			break
		}
		tag := source[start+1 : end]
		href := htmlTagAttribute(tag, "href")
		closeRel := strings.Index(lower[end+1:], "</a>")
		label := ""
		if closeRel >= 0 {
			label = cleanTextBrowserHTML(stripBrowserTags(source[end+1 : end+1+closeRel]))
			pos = end + 1 + closeRel + len("</a>")
		} else {
			pos = end + 1
		}
		href = strings.TrimSpace(htmlstd.UnescapeString(href))
		if href == "" || href == "#" {
			continue
		}
		// Telegram app links (tg: resolve/join) stay in the list so the browser
		// can hand them to the Telegram screen (browser_telegram.go).
		if browserTelegramHref(href) {
			if !seen[href] {
				seen[href] = true
				label = strings.Join(strings.Fields(label), " ")
				if label == "" {
					label = href
				}
				links = append(links, browserLink{Text: truncate(label, 100), URL: href})
			}
			continue
		}
		// No scheme blocklist here: url.Parse below decides, and only http and
		// https survive the allowlist. A HasPrefix list missed the spellings a
		// browser tolerates ("java\tscript:", leading whitespace, upper case in
		// the middle), which is exactly what a blocklist gets wrong.
		parsed, err := url.Parse(href)
		if err != nil {
			continue
		}
		parsed = base.ResolveReference(parsed)
		parsed.Scheme = strings.ToLower(strings.TrimSpace(parsed.Scheme))
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			continue
		}
		if parsed.Hostname() == "" || parsed.User != nil {
			continue
		}
		// A click-tracking hop opens the page it names, not the warning page
		// between them (browser_youtube.go, browser_facebook.go).
		tracked := parsed.String()
		if unwrappedAddress := brwUnwrapTracking(tracked); unwrappedAddress != tracked {
			unwrapped, err := url.Parse(unwrappedAddress)
			if err != nil || (unwrapped.Scheme != "http" && unwrapped.Scheme != "https") || unwrapped.Hostname() == "" || unwrapped.User != nil {
				continue
			}
			parsed = unwrapped
		}
		// Fragments stay: an in-page #section jumps on the page it names, and
		// a cross-page one scrolls there once its layout is ready.
		address := parsed.String()
		if seen[address] {
			continue
		}
		seen[address] = true
		label = strings.Join(strings.Fields(label), " ")
		if label == "" {
			label = parsed.Path
			if label == "" || label == "/" {
				label = parsed.Hostname()
			}
		}
		label = truncate(label, 100)
		links = append(links, browserLink{Text: label, URL: address})
	}
	return links
}

// stripBrowserTags removes markup nested inside an anchor label, e.g. the
// `<span>` GitHub wraps around parts of an issue title.
func stripBrowserTags(raw string) string {
	var out strings.Builder
	for i := 0; i < len(raw); {
		if raw[i] != '<' {
			end := strings.IndexByte(raw[i:], '<')
			if end < 0 {
				end = len(raw)
			} else {
				end += i
			}
			out.WriteString(raw[i:end])
			i = end
			continue
		}
		end := findTextBrowserTagEnd(raw, i+1)
		if end < 0 {
			break
		}
		i = end + 1
	}
	return out.String()
}

// htmlTagAttribute reads one attribute from a tag body such as
// `a class="x" href='/issues/1'`. It tolerates single, double and unquoted
// values, which covers the HTML a small server-rendered site emits.
func htmlTagAttribute(tag, want string) string {
	i := 0
	for i < len(tag) && tag[i] != ' ' && tag[i] != '\t' && tag[i] != '\r' && tag[i] != '\n' {
		i++
	}
	for i < len(tag) {
		for i < len(tag) && (tag[i] == ' ' || tag[i] == '\t' || tag[i] == '\r' || tag[i] == '\n' || tag[i] == '/') {
			i++
		}
		start := i
		for i < len(tag) && tag[i] != '=' && tag[i] != ' ' && tag[i] != '\t' && tag[i] != '\r' && tag[i] != '\n' && tag[i] != '/' && tag[i] != '>' {
			i++
		}
		// A '>' the scan stops on without consuming must still be stepped
		// over. findTextBrowserTagEnd reads a quote anywhere as opening a
		// value, so `<img alt=don't>…it's…>` hands this a tag with '>' inside
		// it — and the loop used to spin there forever, freezing the page load.
		if i == start && i < len(tag) && tag[i] != '=' {
			i++
			continue
		}
		name := strings.ToLower(tag[start:i])
		for i < len(tag) && (tag[i] == ' ' || tag[i] == '\t' || tag[i] == '\r' || tag[i] == '\n') {
			i++
		}
		if i >= len(tag) || tag[i] != '=' {
			if name == strings.ToLower(want) {
				return ""
			}
			continue
		}
		i++
		for i < len(tag) && (tag[i] == ' ' || tag[i] == '\t' || tag[i] == '\r' || tag[i] == '\n') {
			i++
		}
		value := ""
		if i < len(tag) && (tag[i] == '"' || tag[i] == '\'') {
			quote := tag[i]
			i++
			start = i
			for i < len(tag) && tag[i] != quote {
				i++
			}
			value = tag[start:i]
			if i < len(tag) {
				i++
			}
		} else {
			start = i
			for i < len(tag) && tag[i] != ' ' && tag[i] != '\t' && tag[i] != '\r' && tag[i] != '\n' && tag[i] != '>' {
				i++
			}
			value = tag[start:i]
		}
		if name == strings.ToLower(want) {
			return value
		}
	}
	return ""
}

// htmlAttrValue decodes one attribute value. Character references are decoded
// inside attribute values just as they are in text, so a paginator button's
// value="&gt;" is an arrow, a field's placeholder="Search&nbsp;here" holds a
// non-breaking space, and a src="?a=1&amp;b=2" still resolves. Read raw, the
// markup itself was drawn on the button face and the query string went out with
// a stray &amp; in it.
func htmlAttrValue(value string) string {
	return strings.TrimSpace(htmlstd.UnescapeString(value))
}

func setBrowserLinks(variable string, links []browserLink) {
	if variable == "" {
		return
	}
	copied := append([]browserLink(nil), links...)
	browserState.mu.Lock()
	if browserState.links == nil {
		browserState.links = map[string][]browserLink{}
	}
	browserState.links[variable] = copied
	browserState.mu.Unlock()
}

func browserLinksFor(variable string) []browserLink {
	browserState.mu.Lock()
	defer browserState.mu.Unlock()
	links := browserState.links[variable]
	out := make([]browserLink, len(links))
	copy(out, links)
	return out
}

// ── Link picker overlay ──────────────────────────────────────────────────

type browserLinkPanelState struct {
	open     bool
	variable string
	cursor   int
	scroll   int
}

var browserLinkPanel browserLinkPanelState
var browserLinkRowHits []struct {
	index int
	rect  sdl.Rect
}
var browserLinkPanelRect sdl.Rect

func openBrowserLinkPanel(config *Config, elem Element) {
	if textBrowserElementSource(elem) != textBrowserSourceWeb {
		return
	}
	links := browserLinksFor(elem.Variable)
	if len(links) == 0 {
		showToast("No links on this page yet — reload or open a site", ToastInfo())
		return
	}
	browserLinkPanel = browserLinkPanelState{open: true, variable: elem.Variable}
	browserLinkRowHits = nil
	browserLinkPanelRect = sdl.Rect{}
	PlayActivateSound()
}

func closeBrowserLinkPanel() {
	if !browserLinkPanel.open {
		return
	}
	browserLinkPanel = browserLinkPanelState{}
	browserLinkRowHits = nil
	browserLinkPanelRect = sdl.Rect{}
	PlayBackSound()
}

func browserLinkPanelMove(delta int) {
	links := browserLinksFor(browserLinkPanel.variable)
	if len(links) == 0 {
		return
	}
	browserLinkPanel.cursor += delta
	if browserLinkPanel.cursor < 0 {
		browserLinkPanel.cursor = len(links) - 1
	}
	if browserLinkPanel.cursor >= len(links) {
		browserLinkPanel.cursor = 0
	}
	PlayNavSound()
}

func browserLinkPanelActivate(config *Config) {
	links := browserLinksFor(browserLinkPanel.variable)
	if browserLinkPanel.cursor < 0 || browserLinkPanel.cursor >= len(links) {
		return
	}
	link := links[browserLinkPanel.cursor]
	elem, ok := findBrowserElementByVariable(config, browserLinkPanel.variable)
	if !ok {
		showToast("This page is no longer open", ToastError())
		closeBrowserLinkPanel()
		return
	}
	closeBrowserLinkPanel()
	// An in-page section link scrolls in place instead of fetching the page
	// again (browserFollowLink does the same for a link picked on the page).
	if browserJumpFragment(config, elem, link.URL, link.URL) {
		return
	}
	// A YouTube video plays in Media (browser_youtube.go).
	if brwOpenYouTubeLink(config, link.URL, link.Text) {
		return
	}
	// A file link saves its file, as it does from the page (browserFollowLink).
	if browserLooksLikeDownload(link.URL) {
		browserStartDownload(link.URL, "")
		return
	}
	loadTextBrowserURL(config, elem, link.URL)
}

// browserLinkPanelDownload saves the file behind the selected link without
// opening it. A page link would be saved as its HTML, which is what a browser
// does when the user asks to download a page rather than view it.
func browserLinkPanelDownload() {
	links := browserLinksFor(browserLinkPanel.variable)
	if browserLinkPanel.cursor < 0 || browserLinkPanel.cursor >= len(links) {
		return
	}
	link := links[browserLinkPanel.cursor]
	if !browserStartDownload(link.URL, link.Text) {
		return
	}
	closeBrowserLinkPanel()
}

func ctrlBrowserLinks(e *sdl.ControllerButtonEvent, config *Config) bool {
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		browserLinkPanelMove(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		browserLinkPanelMove(1)
	case sdl.CONTROLLER_BUTTON_A:
		browserLinkPanelActivate(config)
	case sdl.CONTROLLER_BUTTON_X:
		browserLinkPanelDownload()
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		closeBrowserLinkPanel()
	}
	return true
}

func handleBrowserLinksKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN || !browserLinkPanel.open {
		return false
	}
	switch e.Keysym.Sym {
	case sdl.K_UP:
		browserLinkPanelMove(-1)
	case sdl.K_DOWN:
		browserLinkPanelMove(1)
	case sdl.K_RETURN, sdl.K_SPACE:
		// A held key picks once: the repeats of the press that opened the
		// panel (Enter on the Select menu's Links row) must not follow a link.
		if e.Repeat == 0 {
			browserLinkPanelActivate(config)
		}
	case sdl.K_x:
		if e.Repeat == 0 {
			browserLinkPanelDownload()
		}
	case sdl.K_ESCAPE, sdl.K_BACKSPACE:
		closeBrowserLinkPanel()
	}
	return true
}

func handleBrowserLinksMouse(mx, my int32, config *Config) bool {
	if !browserLinkPanel.open {
		return false
	}
	for _, hit := range browserLinkRowHits {
		if pointInRect(mx, my, hit.rect) {
			browserLinkPanel.cursor = hit.index
			browserLinkPanelActivate(config)
			return true
		}
	}
	if browserLinkPanelRect.W > 0 && pointInRect(mx, my, browserLinkPanelRect) {
		return true
	}
	closeBrowserLinkPanel()
	return true
}

func renderBrowserLinkPanel(renderer *sdl.Renderer, config *Config) {
	if renderer == nil || !browserLinkPanel.open {
		return
	}
	links := browserLinksFor(browserLinkPanel.variable)
	if len(links) == 0 {
		closeBrowserLinkPanel()
		return
	}
	font, _ := getCachedFont(config, "small")
	if font == nil {
		return
	}
	smallH := int32(font.Height())
	rowH := smallH*2 + 12
	// The title band is the shared page header, built before the card is sized so
	// the panel and the bar drawn into it measure the same height. Trailing 9
	// gives back the exact band this panel has always reserved.
	header := UIPanelHeader("Links on this page",
		pluralizeCount(len(links), "link", "links")+" · "+hintSentence2("%s opens · %s closes", "A", "Open", "B", "Close"), "browser")
	header.SubtitleColor = ColorTextSecondary()
	headerH := UIPanelHeaderBand(config, header, 9)
	footerH := 12 + smallH

	panelW := int32(940)
	if panelW > screenWidth-48 {
		panelW = screenWidth - 48
	}
	maxRows := (screenHeight - 120 - headerH - footerH) / rowH
	if maxRows < 3 {
		maxRows = 3
	}
	if int32(len(links)) < maxRows {
		maxRows = int32(len(links))
	}
	panelH := headerH + maxRows*rowH + footerH
	panelX := (screenWidth - panelW) / 2
	panelY := (screenHeight - panelH) / 2
	browserLinkPanelRect = sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}

	if browserLinkPanel.cursor < browserLinkPanel.scroll {
		browserLinkPanel.scroll = browserLinkPanel.cursor
	}
	if browserLinkPanel.cursor >= browserLinkPanel.scroll+int(maxRows) {
		browserLinkPanel.scroll = browserLinkPanel.cursor - int(maxRows) + 1
	}
	if browserLinkPanel.scroll > len(links)-int(maxRows) {
		browserLinkPanel.scroll = len(links) - int(maxRows)
	}
	if browserLinkPanel.scroll < 0 {
		browserLinkPanel.scroll = 0
	}

	card := sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}
	drawOverlayScrim(renderer)
	drawOverlayCard(renderer, card)
	header = overlayHeaderOnCard(header, card)
	UIPageHeaderDraw(renderer, config, header)

	browserLinkRowHits = browserLinkRowHits[:0]
	y := panelY + headerH
	for i := browserLinkPanel.scroll; i < len(links) && i < browserLinkPanel.scroll+int(maxRows); i++ {
		row := sdl.Rect{X: panelX + 12, Y: y, W: panelW - 24, H: rowH - 4}
		if i == browserLinkPanel.cursor {
			// The shared selected row (accent wash and ring), not a solid
			// indigo slab of the panel's own.
			UIListRow(renderer, row, 8, true, false)
		}
		renderText(renderer, config, font, truncate(links[i].Text, 100), ColorTextPrimary(), row.X+12, row.Y+4)
		renderText(renderer, config, font, truncate(browserLinkHost(links[i].URL), 100), ColorTextSecondary(), row.X+12, row.Y+4+smallH)
		browserLinkRowHits = append(browserLinkRowHits, struct {
			index int
			rect  sdl.Rect
		}{index: i, rect: row})
		y += rowH
	}

	hint := hintLine(FooterHint{"D-Pad / Mouse", "Choose"}, FooterHint{"A / Enter", "Open"}, FooterHint{"X", "Download"})
	renderText(renderer, config, font, hint, ColorTextSecondary(), panelX+22, panelY+panelH-footerH+8)
}

func browserLinkHost(address string) string {
	parsed, err := url.Parse(address)
	if err != nil {
		return address
	}
	host := parsed.Hostname()
	path := strings.TrimSuffix(parsed.Path, "/")
	if path != "" {
		return host + truncate(path, 70)
	}
	return host
}

// ── Page focus: links, search and the D-pad ──────────────────────────────
//
// The handheld has no pointer, and the browser used to be a one-way street:
// the D-pad scrolled the page and the only way to open an anchor was the X
// link list, while the address bar and the button row were mouse-only. The
// page now owns a link cursor (Left/Right walk the anchors in reading order,
// A opens the focused one, Y searches) and the D-pad steps out of the panel
// at either end, so every button on the scene is reachable with the pad.

const (
	// browserSearchVariable holds the query typed with the Search shortcut.
	// It is separate from the address so cancelling the keyboard leaves the
	// address bar, and the page on screen, untouched.
	browserSearchVariable = "browser_search_query"

	// browserFormVariable holds the value typed into a form control on the
	// page. Its own buffer is what keeps the address bar and the web search
	// untouched while the keyboard is open for the page itself.
	browserFormVariable = "browser_form_value"
)

// browserSearchPrompt is the Search keyboard's placeholder. It names the
// engine the words go to ("Search Google"): openBrowserSearch and a change in
// Settings → Browser rewrite it (brwSyncSearchPrompt).
var browserSearchPrompt = "Search the web"

var (
	// browserFormEditing says the open keyboard belongs to a control on the
	// page rather than the address bar, the web search or a find field; its
	// text lands in browserFormVariable. browserFormSubmitted is set by the
	// keyboard when it is confirmed, so the field can send the form.
	browserFormEditing   bool
	browserFormSubmitted bool
)

type browserLinkCursorState struct {
	key    string // page identity, so the cursor resets on navigation
	cursor int    // index into the laid-out links, -1 when nothing is picked
}

var browserLinkCursor browserLinkCursorState

// browserPageLayout returns the laid-out page the renderer draws, or nil when
// the page has no styled document (a plain-text fallback).
func browserPageLayout(config *Config, elem Element) *webLayout {
	doc := browserDocumentFor(elem.Variable)
	if doc == nil {
		return nil
	}
	layout, _ := webDocumentRows(doc, config, elem, getElementWidth(elem, 1100)-14)
	return layout
}

// browserCookieStripReserved is the height the last frame kept for the cookie
// strip under the page (render thread). The viewport maths has to leave it out
// like the renderer does: counting it as page made the scroll stop a row short,
// with the last line of every page hidden behind the strip.
var browserCookieStripReserved int32

// browserVisibleRows is how many page rows fit under the toolbar. It mirrors
// the renderer's measurement so the link cursor scrolls to the right place.
func browserVisibleRows(elem Element, layout *webLayout) int {
	if layout == nil || layout.RowH <= 0 {
		return 0
	}
	height := getElementHeight(elem, 480) - 28 - textBrowserURLBarHeight - 12 - browserCookieStripReserved
	if brwFullscreenElem(elem) {
		// Full screen the page is the whole element, less its 4px margins.
		height = getElementHeight(elem, 480) - 8
	}
	rows := int(height / layout.RowH)
	if rows < 1 {
		rows = 1
	}
	return rows
}

// browserScrollMax is the last scroll row for the page: the point where the
// final line sits at the bottom of the viewport.
func browserScrollMax(elem Element, layout *webLayout) int32 {
	if layout == nil {
		return 0
	}
	extra := len(layout.Rows) - browserVisibleRows(elem, layout)
	if extra < 0 {
		extra = 0
	}
	return int32(extra)
}

// browserFocusedLink validates the stored link cursor against the page on
// screen and returns -1 when no link is picked. A new page resets it, so a
// cursor never points at a link from the previous page with the same index.
func browserFocusedLink(elem Element, layout *webLayout) int {
	if layout == nil || len(layout.Links) == 0 {
		browserLinkCursor = browserLinkCursorState{cursor: -1}
		return -1
	}
	doc := browserDocumentFor(elem.Variable)
	key := elem.Variable + "|" + strconv.Itoa(len(layout.Links))
	if doc != nil {
		key = doc.URL + "|" + key
	}
	if browserLinkCursor.key != key {
		browserLinkCursor = browserLinkCursorState{key: key, cursor: -1}
	}
	if browserLinkCursor.cursor < 0 || browserLinkCursor.cursor >= len(layout.Links) {
		return -1
	}
	return browserLinkCursor.cursor
}

// browserRevealLink scrolls the page just enough to show the focused link,
// moving it only when it would otherwise sit off screen.
func browserRevealLink(elem Element, layout *webLayout, hit webLinkHit) {
	if hit.Pinned > 0 {
		// A link on a bar pinned to the screen is always in view.
		return
	}
	max := browserScrollMax(elem, layout)
	if max <= 0 {
		textBrowserScrollY = 0
		return
	}
	visible := browserVisibleRows(elem, layout)
	scroll := int(textBrowserScrollY)
	if hit.Row < scroll {
		scroll = hit.Row
	} else if hit.Row >= scroll+visible {
		scroll = hit.Row - visible + 1
	}
	if scroll < 0 {
		scroll = 0
	}
	if int32(scroll) > max {
		scroll = int(max)
	}
	textBrowserScrollY = int32(scroll)
	textBrowserScrollVelocity = 0
	textBrowserScrollCooldown = 0
}

// browserMovePageLink walks the page's links. With nothing picked, Right lands
// on the first link and Left on the last, so one press always does something.
func browserMovePageLink(config *Config, elem Element, delta int) bool {
	layout := browserPageLayout(config, elem)
	if layout == nil {
		return false
	}
	if len(layout.Links) == 0 {
		showToast("No links on this page", ToastInfo())
		return true
	}
	cursor := browserFocusedLink(elem, layout)
	if cursor < 0 {
		if delta >= 0 {
			cursor = 0
		} else {
			cursor = len(layout.Links) - 1
		}
	} else {
		cursor = (cursor + delta + len(layout.Links)) % len(layout.Links)
	}
	browserLinkCursor.cursor = cursor
	browserRevealLink(elem, layout, layout.Links[cursor])
	PlayNavSound()
	return true
}

// browserLinkRowStep returns the index of the link on the next (dir > 0) or
// previous (dir < 0) visual row that is nearest to the current column. Rows
// wrap at the ends so the pad is never stuck on a page.
//
// Flat reading order is what Left/Right use, and it is wrong for Up/Down: on a
// two-column page a flat step leaves the cursor at the far side of the same
// row, which reads as the focus teleporting. This walks the geometry instead.
func browserLinkRowStep(links []webLinkHit, from, dir int) int {
	if len(links) == 0 {
		return -1
	}
	if from < 0 || from >= len(links) {
		if dir >= 0 {
			return 0
		}
		return len(links) - 1
	}
	cur := links[from]

	// The target row: the closest one in the requested direction, or the
	// opposite end of the page when there is none.
	var targetRow int
	found := false
	for _, l := range links {
		if dir > 0 && l.Row > cur.Row {
			if !found || l.Row < targetRow {
				targetRow, found = l.Row, true
			}
		} else if dir < 0 && l.Row < cur.Row {
			if !found || l.Row > targetRow {
				targetRow, found = l.Row, true
			}
		}
	}
	if !found {
		for _, l := range links {
			if dir > 0 {
				if !found || l.Row < targetRow {
					targetRow, found = l.Row, true
				}
			} else if !found || l.Row > targetRow {
				targetRow, found = l.Row, true
			}
		}
	}
	if !found || targetRow == cur.Row {
		// A one-row page has nothing above or below it.
		return -1
	}

	best := -1
	bestDist := int64(0)
	for i, l := range links {
		if l.Row != targetRow {
			continue
		}
		d := int64(l.X) - int64(cur.X)
		if d < 0 {
			d = -d
		}
		if best < 0 || d < bestDist {
			best, bestDist = i, d
		}
	}
	return best
}

// browserStepPageLinkRow is Up/Down in link mode: the nearest link on the
// adjacent visual row, revealed and announced like any other step.
func browserStepPageLinkRow(config *Config, elem Element, dir int) bool {
	layout := browserPageLayout(config, elem)
	if layout == nil {
		return false
	}
	if len(layout.Links) == 0 {
		showToast("No links on this page", ToastInfo())
		return true
	}
	cursor := browserFocusedLink(elem, layout)
	next := browserLinkRowStep(layout.Links, cursor, dir)
	if next < 0 {
		return true
	}
	browserLinkCursor.cursor = next
	browserRevealLink(elem, layout, layout.Links[next])
	PlayNavSound()
	return true
}

// browserResolveLink turns a raw href into an absolute http(s) address. Only
// http and https survive: the same allowlist the link picker uses, so a
// javascript: or file: href in a page cannot be followed from the pad.
func browserResolveLink(baseURL, href string) (string, bool) {
	href = strings.TrimSpace(href)
	if href == "" || href == "#" {
		return "", false
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return "", false
	}
	ref, err := url.Parse(href)
	if err != nil {
		return "", false
	}
	target := base.ResolveReference(ref)
	target.Scheme = strings.ToLower(strings.TrimSpace(target.Scheme))
	if target.Scheme != "http" && target.Scheme != "https" {
		return "", false
	}
	if target.Hostname() == "" || target.User != nil {
		return "", false
	}
	// A click-tracking hop (a search engine's or Facebook's and Instagram's
	// leaving-the-site wrapper) opens the page it names (browser_youtube.go,
	// browser_facebook.go).
	if tracked := target.String(); true {
		unwrappedAddress := brwUnwrapTracking(tracked)
		if unwrappedAddress != tracked {
			unwrapped, err := url.Parse(unwrappedAddress)
			if err != nil || (unwrapped.Scheme != "http" && unwrapped.Scheme != "https") || unwrapped.Hostname() == "" || unwrapped.User != nil {
				return "", false
			}
			target = unwrapped
		}
	}
	// Fragments are kept: a same-page #section jumps in place
	// (browserJumpFragment), and a cross-page one scrolls to the named element
	// once the page is laid out (browserscroll.go). A YouTube #t= start time
	// is read by the player.
	return target.String(), true
}

// browserURLFragment returns the decoded fragment of an address, without the
// leading '#', or "".
func browserURLFragment(address string) string {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil {
		return ""
	}
	return u.Fragment
}

// browserJumpFragment jumps within the page on screen to the element a
// fragment link names. It reports whether the link targeted this same page
// (href="#history" or the page's own URL with a fragment), so the caller does
// not navigate. The target row moves up by the element's scroll-margin-top and
// the page's scroll-padding-top, so a sticky header does not cover it.
func browserJumpFragment(config *Config, elem Element, href, target string) bool {
	if config == nil {
		return false
	}
	base := textBrowserAddress(config)
	if doc := browserDocumentFor(elem.Variable); doc != nil && strings.TrimSpace(doc.URL) != "" {
		base = doc.URL
	}
	bu, err := url.Parse(strings.TrimSpace(base))
	if err != nil {
		return false
	}
	href = strings.TrimSpace(href)
	frag := ""
	if strings.HasPrefix(href, "#") {
		frag = strings.TrimPrefix(href, "#")
	} else {
		tu, err := url.Parse(strings.TrimSpace(target))
		if err != nil || tu.Fragment == "" {
			return false
		}
		if !strings.EqualFold(tu.Host, bu.Host) || tu.EscapedPath() != bu.EscapedPath() || tu.RawQuery != bu.RawQuery {
			return false
		}
		frag = tu.Fragment
	}
	if decoded, err := url.PathUnescape(frag); err == nil {
		frag = decoded
	}
	bu.Fragment, bu.RawFragment = "", ""
	if frag == "" {
		// A bare "#" goes back to the top of the page.
		textBrowserScrollY = 0
		textBrowserScrollVelocity, textBrowserScrollCooldown = 0, 0
		browserRecordFragmentURL(config, bu, frag)
		return true
	}
	layout := browserPageLayout(config, elem)
	if row, ok := webAnchorRow(layout, frag); ok {
		max := browserScrollMax(elem, layout)
		if row > max {
			row = max
		}
		if row < 0 {
			row = 0
		}
		textBrowserScrollY = row
		textBrowserScrollVelocity = 0
		textBrowserScrollCooldown = 0
	}
	// A missing id leaves the view where it is, as a browser does, but the
	// address still names the fragment the reader asked for.
	browserRecordFragmentURL(config, bu, frag)
	return true
}

// browserRecordFragmentURL writes the page's address with its new fragment to
// the address bar and the history stack, so Back returns to the section the
// reader came from.
func browserRecordFragmentURL(config *Config, base *url.URL, frag string) {
	if config == nil || base == nil {
		return
	}
	u := *base
	u.Fragment = frag
	address := u.String()
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	config.Variables.Custom[textBrowserURLVariable] = address
	browserRecordURL(address)
}

// browserOpenFocusedPageLink follows the link under the cursor. It reports
// false when no link is picked, which leaves A on its old meaning (edit the
// address bar).
func browserOpenFocusedPageLink(config *Config, elem Element) bool {
	layout := browserPageLayout(config, elem)
	if layout == nil {
		return false
	}
	cursor := browserFocusedLink(elem, layout)
	if cursor < 0 {
		return false
	}
	// A script-built button (a role=button div): pressing A runs its click
	// handler in the page's live scripts (webclick.go).
	if node := layout.Links[cursor].ClickNode; node > 0 {
		browserClickPageNode(config, elem, node)
		return true
	}
	base := textBrowserAddress(config)
	if doc := browserDocumentFor(elem.Variable); doc != nil && strings.TrimSpace(doc.URL) != "" {
		base = doc.URL
	}
	target, ok := browserResolveLink(base, layout.Links[cursor].Href)
	if !ok {
		showToast("That link cannot be opened here", ToastInfo())
		return true
	}
	browserFollowLink(config, elem, layout.Links[cursor], target, false)
	return true
}

// browserFollowLink does what activating a page link does, however it was
// activated (A in link mode, a tap, a mouse click): a YouTube video plays in
// Media, a play card streams its video or sound, a download link (<a
// download>, or the address of an archive, an installer or a game file)
// saves its file to Downloads, and anything else opens in the reader. A tap
// on a play card used to open its video's address as a page — the "Can't
// show this file" card — instead of playing it. tap plays the press sound
// before a page opens, as the tap path always did.
func browserFollowLink(config *Config, elem Element, hit webLinkHit, target string, tap bool) {
	browserLinkCursor = browserLinkCursorState{}
	if browserJumpFragment(config, elem, hit.Href, target) {
		if tap {
			PlayActivateSound()
		}
		return
	}
	if hit.Video {
		// A play card is activated, not navigated: the URL streams through
		// yt-dlp inside the embedded player, exactly like a search result —
		// in the card itself, on the page (brw_inline_video.go); a second
		// press on the playing card opens the player.
		if !IsOnline() {
			ShowToast("You're offline — videos need an internet connection", ToastKindWarning)
			return
		}
		brwInlinePlay(config, hit.Href, func() {
			if !brwOpenYouTubeLink(config, target, hit.Text) {
				playSmartURL(config, target)
			}
		})
		return
	}
	if brwOpenYouTubeLink(config, target, hit.Text) {
		return
	}
	if hit.Control == nil {
		name, marked := "", false
		if doc := browserDocumentFor(elem.Variable); doc != nil {
			name, marked = doc.DownloadLinks[hit.Href]
		}
		if marked || browserLooksLikeDownload(target) {
			browserStartDownload(target, name)
			return
		}
	}
	if tap {
		PlayActivateSound()
	}
	loadTextBrowserURL(config, elem, target)
}

// ── Scroll ⇄ Link mode ─────────────────────────────────────────────────
//
// One D-pad, two jobs: scrolling the page and stepping through its links.
// A cycle key switches between them so the same pad does both, the way a
// TV remote alternates between arrow keys and colored buttons. On the
// Trimui Smart Pro the pad arrives as keyboard events (browserKey below),
// so Tab is the cycle and the mode is one shared piece of state.

type browserNavMode int

const (
	browserModeScroll browserNavMode = iota
	browserModeLinks
)

var browserNav = browserModeScroll

func browserToggleNavMode() {
	if browserNav == browserModeLinks {
		browserNav = browserModeScroll
	} else {
		browserNav = browserModeLinks
	}
	showToast(browserNavModeToast(), ToastInfo())
	PlayNavSound()
}

// browserNavModeToast says what the D-pad does now and how to switch, in the
// words of the keys in hand (inputhints.go): B (Esc) leaves link mode, a
// keyboard's Tab switches either way, and on a pad the Select menu's Link
// mode row does. No stick click: not every handheld has one (stickclicks.go).
func browserNavModeToast() string {
	move := hintKeyFor("D-Pad", "Move")
	if browserNav == browserModeLinks {
		return "Link mode — " + move + " steps through links · " + hintKeyFor("B", "Back") + " scrolls again"
	}
	if hintsUseKeyboard() {
		return "Scroll mode — " + move + " scrolls the page · Tab for links"
	}
	return "Scroll mode — " + move + " scrolls the page"
}

// browserEnsureLinkFocus focuses the first link when nothing is picked, so
// entering link mode and pressing A always does something. It reports
// whether a link can be followed.
func browserEnsureLinkFocus(config *Config, elem Element) bool {
	layout := browserPageLayout(config, elem)
	if layout == nil || len(layout.Links) == 0 {
		showToast("No links on this page", ToastInfo())
		return false
	}
	if browserFocusedLink(elem, layout) < 0 {
		browserLinkCursor.cursor = 0
		browserRevealLink(elem, layout, layout.Links[0])
		PlayNavSound()
	}
	return true
}

// browserActivateFocusedLink is what A/Enter do: in link mode it always
// follows a link (focusing the first if none is set), in scroll mode it
// keeps the old behaviour of opening the address bar when nothing is on.
func browserActivateFocusedLink(renderer *sdl.Renderer, config *Config, elem Element) bool {
	if browserNav == browserModeLinks && browserEnsureLinkFocus(config, elem) {
		return browserActivatePageLink(renderer, config, elem)
	}
	return browserActivatePageLink(renderer, config, elem)
}

// browserActivatePageLink opens whatever the cursor is on: a form control does
// what its own kind says, a link navigates. It reports false when the cursor is
// on nothing, so A still falls through to the address bar.
func browserActivatePageLink(renderer *sdl.Renderer, config *Config, elem Element) bool {
	if ctrl, ok := browserFocusedPageControl(config, elem); ok {
		browserActivatePageControl(renderer, config, elem, ctrl)
		return true
	}
	return browserOpenFocusedPageLink(config, elem)
}

// browserActivatePageControl is what pressing A on a control does, and it
// depends on what the control is:
//
//   - a text field or a textarea asks for a value and sends the form
//   - a select steps to its next item in place (a handheld cannot open the
//     author's dropdown, and a stepping control needs no keyboard)
//   - a tick box toggles in place
//   - a submit button sends the form with whatever its fields hold, and when
//     they hold nothing it opens the first field instead of sending an empty
//     search
func browserActivatePageControl(renderer *sdl.Renderer, config *Config, elem Element, ctrl *webControl) {
	if config == nil || ctrl == nil {
		return
	}
	switch ctrl.Kind {
	case "select":
		if n := len(ctrl.Options); n > 1 {
			ctrl.Choice = (ctrl.Choice + 1) % n
		} else if n == 0 {
			showToast("This list has no choices", ToastInfo())
			return
		}
		browserRefreshFormState(elem)
		PlayActivateSound()
		return
	case "range":
		if ctrl.RangeMax <= ctrl.RangeMin {
			showToast("This slider has no range", ToastInfo())
			return
		}
		ctrl.StepRange()
		browserRefreshFormState(elem)
		PlayActivateSound()
		return
	case "color":
		ctrl.StepColor()
		browserRefreshFormState(elem)
		PlayActivateSound()
		return
	case "reset":
		if !resetWebForm(ctrl, browserFormControls(elem)) {
			showToast("This button has no form to reset", ToastInfo())
			return
		}
		browserRefreshFormState(elem)
		PlayActivateSound()
		return
	case "file":
		// A page cannot read a local path by itself: the pick goes through
		// Files, and the chosen file stays on the control until the form is
		// sent. A browser only uploads in a multipart POST; say so here, not
		// after the user has picked a file the form cannot carry.
		if !strings.EqualFold(ctrl.Form.Method, http.MethodPost) || ctrl.Form.Enctype != "multipart/form-data" {
			showToast("This form cannot send a file", ToastWarn())
			return
		}
		if webPickBegin(config, elem.Variable, ctrl) {
			PlayActivateSound()
		}
		return
	case "details":
		// A section opens and closes in place, like a tick box: the body was
		// parsed and kept, so this is a re-measure rather than a re-fetch.
		ctrl.Checked = !ctrl.Checked
		browserRefreshFormState(elem)
		PlayActivateSound()
		return
	case "button":
		// A plain <button type="button"> belongs to the page's script, not to
		// its form: pressing it here sends nothing.
		PlayActivateSound()
		return
	case "check", "radio":
		ctrl.Checked = !ctrl.Checked
		if ctrl.Kind == "radio" && ctrl.Checked {
			// A radio group keeps one choice, so picking this one clears the
			// rest of the group the way the page's own script would.
			for _, other := range browserFormControls(elem) {
				if other != ctrl && other.Kind == "radio" &&
					other.Form.ID == ctrl.Form.ID &&
					other.Name != "" && other.Name == ctrl.Name {
					other.Checked = false
				}
			}
		}
		browserRefreshFormState(elem)
		PlayActivateSound()
		return
	case "submit":
		// A form whose text boxes are all empty has nothing to send, even when
		// the page ships hidden inputs or a preset <select>: those are the
		// site's constants, not the query the user has not typed yet. The press
		// belongs on the box. A form with no text field at all (filters and
		// tick boxes only) still sends on the button.
		if field := browserFormFirstField(elem, ctrl.Form); field != nil &&
			!browserFormHasTypedValue(elem, ctrl.Form) {
			browserFillPageControl(renderer, config, elem, field)
			return
		}
		if browserSubmitFormValues(config, elem, ctrl, "", true) {
			return
		}
		if field := browserFormFirstField(elem, ctrl.Form); field != nil {
			browserFillPageControl(renderer, config, elem, field)
			return
		}
		showToast("Fill in a field first", ToastInfo())
		return
	}
	browserFillPageControl(renderer, config, elem, ctrl)
}

// browserRefreshFormState re-measures the page after a control changed in
// place, so the field, list or box draws its new state on the next frame.
func browserRefreshFormState(elem Element) {
	if doc := browserDocumentFor(elem.Variable); doc != nil {
		doc.invalidateFormState()
	}
}

// browserFormControls walks the page for every form control it drew. The reader
// has no DOM, so the document's runs are the index: each control's state lives
// on the control itself, which is what makes a submit able to collect fields it
// never touched.
func browserFormControls(elem Element) []*webControl {
	doc := browserDocumentFor(elem.Variable)
	if doc == nil {
		return nil
	}
	var out []*webControl
	seen := map[*webControl]bool{}
	for _, block := range doc.Blocks {
		if block.Hidden() {
			continue
		}
		for _, run := range block.Runs {
			ctrl := run.Style.Control
			if ctrl == nil || seen[ctrl] {
				continue
			}
			// A bar is a readout and a plain button is the page's own script
			// hook: neither is a field the form sends or resets.
			if ctrl.IsBar() || ctrl.Kind == "button" {
				continue
			}
			seen[ctrl] = true
			out = append(out, ctrl)
		}
	}
	return out
}

// browserFormFirstField is the field a submit button should open when the form
// is empty: the first text control in the same form, which is the one a user
// would have typed into.
func browserFormFirstField(elem Element, form webForm) *webControl {
	for _, ctrl := range browserFormControls(elem) {
		if ctrl.Kind != "text" && ctrl.Kind != "textarea" {
			continue
		}
		if ctrl.Form.ID == form.ID {
			return ctrl
		}
	}
	return nil
}

// browserFormHasTypedValue reports whether any text box of the form holds a
// value the user can send. Hidden inputs and <select> defaults do not count:
// they are always non-empty, so they cannot stand in for a query.
func browserFormHasTypedValue(elem Element, form webForm) bool {
	for _, ctrl := range browserFormControls(elem) {
		if ctrl.Form.ID != form.ID {
			continue
		}
		if ctrl.Kind != "text" && ctrl.Kind != "textarea" && ctrl.Kind != "file" {
			continue
		}
		if strings.TrimSpace(ctrl.Value) != "" {
			return true
		}
	}
	return false
}

// browserFocusedPageControl returns the form control under the cursor, if the
// cursor is on one rather than on a link.
func browserFocusedPageControl(config *Config, elem Element) (*webControl, bool) {
	layout := browserPageLayout(config, elem)
	if layout == nil || layout.RowH <= 0 || len(layout.Links) == 0 {
		return nil, false
	}
	cursor := browserFocusedLink(elem, layout)
	if cursor < 0 || cursor >= len(layout.Links) {
		return nil, false
	}
	if ctrl := layout.Links[cursor].Control; ctrl != nil {
		return ctrl, true
	}
	return nil, false
}

// browserFillPageControl opens the keyboard for a page control and submits what
// was typed. The field opens holding the value the page shipped, so editing a
// prefilled box keeps what is already there.
func browserFillPageControl(renderer *sdl.Renderer, config *Config, elem Element, ctrl *webControl) {
	if config == nil || ctrl == nil || currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) {
		return
	}
	index := -1
	for i, e := range config.Scenes[currentSceneIndex].Elements {
		if e.Type == "textbrowser" && e.Variable == elem.Variable {
			index = i
			break
		}
	}
	if index < 0 {
		return
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	config.Variables.Custom[browserFormVariable] = ctrl.Value
	browserFormEditing = true
	browserFormSubmitted = false
	vkOpenSceneInput(config, currentSceneIndex, index)
	if strings.TrimSpace(ctrl.Value) != "" {
		// A field that opened holding the page's value starts selected, the way
		// the address bar does: the first character typed replaces it, so
		// correcting a prefilled search box is one press, not a delete-and-hold.
		vkTextSelected = true
	}
	runInputModal(renderer, config)
	browserFormEditing = false
	activeSceneIndex = -1
	activeElementIndex = -1
	if browserFormSubmitted {
		value, _ := config.Variables.Custom[browserFormVariable].(string)
		browserSubmitPageControl(config, elem, ctrl, value)
	}
	browserFormSubmitted = false
	// The typed text has done its job; it is not kept around in memory.
	delete(config.Variables.Custom, browserFormVariable)
}

// browserSubmitPageControl is the text path: the field that was just filled is
// the one being submitted.
func browserSubmitPageControl(config *Config, elem Element, ctrl *webControl, value string) {
	// A POST form can need several fields. Keep each value on the page until
	// its submit button is pressed, so typing a username does not send the form
	// before the password can be entered.
	if strings.EqualFold(ctrl.Form.Method, http.MethodPost) {
		ctrl.Value = value
		browserRefreshFormState(elem)
		PlayActivateSound()
		ShowToast("Field filled — press the form's button to send", ToastKindInfo)
		return
	}
	if strings.TrimSpace(value) == "" {
		showToast("Nothing typed", ToastInfo())
		return
	}
	browserSubmitFormValues(config, elem, ctrl, value, false)
}

// browserSubmitFormValues sends the form by its declared method. GET fields
// go in the address; POST fields stay in the request body and never enter the
// address bar, history or page-cache key.
//
// typed is the value the keyboard just produced for the focused control, when
// there is one; it is written back onto the control so the field keeps showing
// it. button marks a submit-button press: the button's own name and value go
// along the way a browser sends them.
func browserSubmitFormValues(config *Config, elem Element, ctrl *webControl, typed string, button bool) bool {
	if config == nil || ctrl == nil {
		return false
	}
	if typed != "" {
		ctrl.Value = typed
	}
	form := ctrl.Form
	post := strings.EqualFold(form.Method, http.MethodPost)
	// A GET would expose a password in the address, history and Referer. POST
	// keeps it in the body, but an unencrypted HTTP destination still exposes
	// it on the wire.
	hasSecret := ctrl.Secret && ctrl.Value != ""
	for _, other := range browserFormControls(elem) {
		if other.Form.ID == form.ID && other.Secret && other.Value != "" {
			hasSecret = true
		}
	}
	if hasSecret && !post {
		showToast("Sign-in forms can't be sent from the reader — passwords would end up in the address", ToastWarn())
		return false
	}
	values := url.Values{}
	files := map[string]string{}
	// The page's own hidden inputs go first: they are the constants the site's
	// handler expects (`ie=utf-8`, a site key, a locale). A visible field with
	// the same name overwrites one below, because what the user typed is what
	// they meant.
	if doc := browserDocumentFor(elem.Variable); doc != nil {
		for _, hidden := range doc.FormHidden[form.ID] {
			if hidden.Name != "" {
				values.Add(hidden.Name, hidden.Value)
			}
		}
	}
	for _, other := range browserFormControls(elem) {
		// The form's own ID, not its action: a page with two search boxes
		// (site search and web search, say) can point both at one address, and
		// an action comparison sent the other box's fields along with this one.
		if other.Form.ID != form.ID {
			continue
		}
		name := strings.TrimSpace(other.Name)
		if name == "" {
			continue
		}
		switch other.Kind {
		case "text", "textarea":
			if post {
				values.Set(name, other.Value)
			} else if v := strings.TrimSpace(other.Value); v != "" {
				values.Set(name, v)
			}
		case "select", "range", "color":
			values.Set(name, other.submitValue())
		case "check", "radio":
			if other.Checked {
				v := strings.TrimSpace(other.Value)
				if v == "" {
					v = "on"
				}
				values.Set(name, v)
			}
		case "file":
			if path := strings.TrimSpace(other.Value); path != "" {
				files[name] = path
			}
		}
	}
	if button {
		if name := strings.TrimSpace(ctrl.Name); name != "" {
			values.Add(name, strings.TrimSpace(ctrl.Value))
		}
	} else if values.Get(strings.TrimSpace(ctrl.Name)) == "" && typed != "" {
		// A field with no name of its own still has to send something: the form
		// named its first field, and that is the box the page expects.
		name := strings.TrimSpace(ctrl.Name)
		if name == "" {
			name = strings.TrimSpace(form.Field)
		}
		if name == "" {
			name = "q"
		}
		values.Set(name, typed)
	}
	if len(values) == 0 && len(files) == 0 {
		for _, other := range browserFormControls(elem) {
			if other.Form.ID == form.ID && other.Kind == "file" {
				showToast("Choose a file first", ToastInfo())
				break
			}
		}
		return false
	}

	base := textBrowserAddress(config)
	if doc := browserDocumentFor(elem.Variable); doc != nil && strings.TrimSpace(doc.URL) != "" {
		base = doc.URL
	}
	nav, err := browserFormNavigationFiles(form, base, values, files)
	if err != nil {
		showToast("This form's address cannot be opened", ToastError())
		return false
	}
	if hasSecret && strings.HasPrefix(strings.ToLower(nav.URL), "http://") {
		showToast("This sign-in form needs an encrypted HTTPS address", ToastWarn())
		return false
	}
	// A sign-in that is being sent is worth remembering, so the next visit can
	// fill itself instead of making the user type it again on the D-pad.
	if hasSecret {
		browserSaveFormPasswords(elem)
	}
	PlayActivateSound()
	browserLoadNavigation(config, elem, nav, true, !post)
	return true
}

// browserFormNavigationFiles is browserFormNavigation with the file inputs a
// form carries, added as multipart parts. A file upload only goes in a
// multipart POST, as a real browser sends it; the file is read here, bounded,
// and only its base name is sent to the page.
func browserFormNavigationFiles(form webForm, base string, values url.Values, files map[string]string) (browserNavigation, error) {
	nav, err := browserFormNavigation(form, base, values)
	if err != nil || len(files) == 0 {
		return nav, err
	}
	if !strings.EqualFold(form.Method, http.MethodPost) || form.Enctype != "multipart/form-data" {
		return browserNavigation{}, fmt.Errorf("file uploads need a multipart POST form")
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, name := range sortedKeys(values) {
		for _, value := range values[name] {
			if err := writer.WriteField(name, value); err != nil {
				return browserNavigation{}, err
			}
		}
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		path := strings.TrimSpace(files[name])
		if path == "" {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			return browserNavigation{}, fmt.Errorf("open %s: %w", filepath.Base(path), err)
		}
		info, err := f.Stat()
		if err != nil || info.IsDir() || info.Size() > browserUploadMax {
			_ = f.Close()
			if err == nil {
				err = fmt.Errorf("not a file of at most %d MB", browserUploadMax>>20)
			}
			return browserNavigation{}, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		part, err := writer.CreateFormFile(name, filepath.Base(path))
		if err == nil {
			_, err = io.Copy(part, io.LimitReader(f, browserUploadMax+1))
		}
		_ = f.Close()
		if err != nil {
			return browserNavigation{}, err
		}
	}
	if err := writer.Close(); err != nil {
		return browserNavigation{}, err
	}
	nav.Body = body.Bytes()
	nav.ContentType = writer.FormDataContentType()
	return nav, nil
}

// sortedKeys is the sorted key list a multipart body writes its fields in.
func sortedKeys(values url.Values) []string {
	keys := make([]string, 0, len(values))
	for name := range values {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	return keys
}

// browserFormNavigation builds the request from a form's declared action,
// method and encoding. Keeping it separate from the UI path also makes the
// exact bytes sent by POST testable without a running SDL scene.
func browserFormNavigation(form webForm, base string, values url.Values) (browserNavigation, error) {
	address := base
	if action := strings.TrimSpace(form.Action); action != "" {
		if strings.HasPrefix(action, "#") {
			// A fragment-only action submits back to this page.
		} else if resolved, ok := browserResolveLink(base, action); ok {
			// A site app's script-only form endpoint (Facebook's login) posts
			// to the server's plain form endpoint instead (siteapps.go).
			address = siteAppFormAction(resolved)
		} else {
			return browserNavigation{}, fmt.Errorf("unsupported form action %q", action)
		}
	}
	nav := browserNavigation{URL: address, Referrer: base}
	if strings.EqualFold(form.Method, http.MethodPost) {
		nav.Method = http.MethodPost
		if form.Enctype == "multipart/form-data" {
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			keys := make([]string, 0, len(values))
			for name := range values {
				keys = append(keys, name)
			}
			sort.Strings(keys)
			for _, name := range keys {
				for _, value := range values[name] {
					if err := writer.WriteField(name, value); err != nil {
						return browserNavigation{}, err
					}
				}
			}
			if err := writer.Close(); err != nil {
				return browserNavigation{}, err
			}
			nav.Body = body.Bytes()
			nav.ContentType = writer.FormDataContentType()
		} else if form.Enctype == "text/plain" {
			keys := make([]string, 0, len(values))
			for name := range values {
				keys = append(keys, name)
			}
			sort.Strings(keys)
			var body strings.Builder
			for _, name := range keys {
				for _, value := range values[name] {
					body.WriteString(name)
					body.WriteByte('=')
					body.WriteString(value)
					body.WriteString("\r\n")
				}
			}
			nav.Body = []byte(body.String())
			nav.ContentType = "text/plain"
		} else {
			nav.Body = []byte(values.Encode())
			nav.ContentType = "application/x-www-form-urlencoded"
		}
	} else {
		// The action may already carry a query (site search URLs often do),
		// so append the fields rather than replacing it.
		sep := "?"
		if strings.Contains(address, "?") {
			sep = "&"
		}
		nav.URL += sep + values.Encode()
	}
	return nav, nil
}

// submitValue is the value a select, range or colour control sends: for a
// select the chosen option's own value when the markup gave one, otherwise its
// label; for a range the number it is set to; for a colour the #rrggbb text.
func (c *webControl) submitValue() string {
	if c == nil {
		return ""
	}
	if c.Kind == "range" || c.Kind == "color" {
		return strings.TrimSpace(c.Value)
	}
	if c.Choice < 0 || c.Choice >= len(c.Options) {
		return ""
	}
	if c.Choice < len(c.OptionValues) {
		if v := strings.TrimSpace(c.OptionValues[c.Choice]); v != "" {
			return v
		}
	}
	return strings.TrimSpace(c.Options[c.Choice])
}

// browserTextOpener is the scancode of the key whose character
// browserDropKeyText dropped last: a key that opened a keyboard and may still
// be held down. 0 for none. Main thread.
var browserTextOpener sdl.Scancode

// browserDropKeyText removes the text event SDL queued after e, the key being
// handled. A printable key that opens a keyboard (Space or A on the address
// bar or a form field, F for Find, / or Y for Search) is followed by its own
// character, and the modal keyboard it opens would type that character into
// the field. Only the first queued text event goes: the key's own. A key that
// typed nothing leaves the queue alone, or the next character typed would be
// lost: a synthetic key (the Phone Companion, a control profile: scancode 0)
// and a Ctrl, Alt or GUI chord. Main thread.
func browserDropKeyText(e *sdl.KeyboardEvent) {
	if e == nil || e.Keysym.Scancode == 0 || e.Keysym.Mod&uint16(sdl.KMOD_CTRL|sdl.KMOD_ALT|sdl.KMOD_GUI) != 0 {
		return
	}
	browserTextOpener = e.Keysym.Scancode
	sdl.PumpEvents()
	_, _ = sdl.PeepEvents(make([]sdl.Event, 1), sdl.GETEVENT, sdl.TEXTINPUT, sdl.TEXTINPUT)
}

// browserTextOpenerRepeat reports whether e is the auto-repeat of the key that
// opened the keyboard on screen (browserDropKeyText) and drops the character
// it typed: holding / used to type "///" into the search it opened. Such a
// repeat neither types nor acts. runInputModal passes every key event; the
// key's release, or a new press of it, ends the watch. Main thread.
func browserTextOpenerRepeat(e *sdl.KeyboardEvent) bool {
	if e == nil || browserTextOpener == 0 || e.Keysym.Scancode != browserTextOpener {
		return false
	}
	if e.Type != sdl.KEYDOWN || e.Repeat == 0 {
		browserTextOpener = 0
		return false
	}
	browserDropKeyText(e)
	return true
}

// handleBrowserKey mirrors handleBrowserController for the keyboard — which
// is how the Trimui Smart Pro reports its D-pad and face buttons. Tab cycles
// between scrolling the page and stepping through its links; in link mode the
// D-pad walks the anchors and A opens the focused one. Keys outside the
// browser's model return false so older handlers keep working.

func handleBrowserKey(renderer *sdl.Renderer, e *sdl.KeyboardEvent, config *Config, elem Element) bool {
	if e == nil || e.Type != sdl.KEYDOWN || config == nil ||
		textBrowserElementSource(elem) != textBrowserSourceWeb {
		return false
	}
	// JukaLand in the page owns every key; the offline card owns the arrows,
	// Tab and Enter (brw_offline.go).
	if brwGame.active && brwGame.variable == elem.Variable {
		brwGameKey(config, elem, e)
		return true
	}
	if brwCardKey(config, elem, e) {
		return true
	}
	switch e.Keysym.Sym {
	case sdl.K_i:
		// Site info: the connection, certificate and security headers of the
		// page on screen (brw_siteinfo.go).
		brwInfoOpenFor(config)
		return true
	case sdl.K_TAB:
		browserToggleNavMode()
		return true
	case sdl.K_UP:
		if browserNav == browserModeLinks {
			return browserStepPageLinkRow(config, elem, -1)
		}
		return browserScrollButton(config, elem, -1)
	case sdl.K_DOWN:
		if browserNav == browserModeLinks {
			return browserStepPageLinkRow(config, elem, 1)
		}
		return browserScrollButton(config, elem, 1)
	case sdl.K_LEFT:
		// Alt+Left and Alt+Right are a desktop browser's Back and Forward:
		// the full-screen page has no buttons for them (brw_fullscreen.go).
		if e.Keysym.Mod&uint16(sdl.KMOD_ALT) != 0 {
			if e.Repeat == 0 {
				browserBack(config)
			}
			return true
		}
		return browserMovePageLink(config, elem, -1)
	case sdl.K_RIGHT:
		if e.Keysym.Mod&uint16(sdl.KMOD_ALT) != 0 {
			if e.Repeat == 0 {
				browserForward(config)
			}
			return true
		}
		return browserMovePageLink(config, elem, 1)
	case sdl.K_BACKSPACE:
		// Backspace is Back too, as in most desktop browsers.
		if e.Repeat == 0 {
			browserBack(config)
		}
		return true
	case sdl.K_F5:
		if e.Repeat == 0 {
			browserReload(config)
		}
		return true
	case sdl.K_RETURN, sdl.K_SPACE, sdl.K_a:
		if e.Repeat != 0 {
			// A held key acts once, like the pad's A: its repeats would open
			// the next link, or the keyboard again once it was closed.
			return true
		}
		if e.Keysym.Sym != sdl.K_RETURN {
			browserDropKeyText(e)
		}
		if browserActivateFocusedLink(renderer, config, elem) {
			return true
		}
		handleTextBrowserAddressInput(renderer, config, elem)
		return true
	case sdl.K_l, sdl.K_x:
		openBrowserLinkPanel(config, elem)
		return true
	case sdl.K_SLASH, sdl.K_y:
		// The pad's Y: search the web. "/" is the search key on Home and in
		// the music player too; the footer names it ("Y / /"). A held key
		// opens it once, and its repeats type nothing (runInputModal).
		if e.Repeat == 0 {
			browserDropKeyText(e)
			openBrowserSearch(renderer, config, elem)
		}
		return true
	case sdl.K_f:
		// Find on this page: its own keyboard, so the address bar and the
		// web search are both left alone. Once per press, like Search.
		if e.Repeat == 0 {
			browserDropKeyText(e)
			openBrowserFind(renderer, config, elem)
		}
		return true
	case sdl.K_n:
		// N steps to the next match; with no search running the key belongs
		// to nothing, so it falls through instead of swallowing a press.
		return browserFindStep(config, elem, 1)
	case sdl.K_p:
		return browserFindStep(config, elem, -1)
	case sdl.K_MINUS, sdl.K_UNDERSCORE:
		// Zoom the reader text out. A page-scoped size, kept out of the
		// global a11y setting so the rest of the launcher is untouched.
		return browserZoomStep(config, elem, -1)
	case sdl.K_EQUALS, sdl.K_PLUS:
		// '+' is Shift+= on most layouts, so both spellings zoom in.
		return browserZoomStep(config, elem, 1)
	case sdl.K_PAGEUP:
		browserScrollByPage(config, elem, -1)
		return true
	case sdl.K_PAGEDOWN:
		browserScrollByPage(config, elem, 1)
		return true
	case sdl.K_HOME:
		textBrowserScrollY = 0
		textBrowserScrollVelocity = 0
		textBrowserScrollCooldown = 0
		return true
	case sdl.K_END:
		layout := browserPageLayout(config, elem)
		textBrowserScrollY = browserScrollMax(elem, layout)
		textBrowserScrollVelocity = 0
		textBrowserScrollCooldown = 0
		return true
	case sdl.K_ESCAPE, sdl.K_b:
		// A running find owns Escape first: leaving the search is what the
		// reader is asking for, and going back a scene is the press after.
		if browserFind.active {
			browserFindClear()
			return true
		}
		if browserNav == browserModeLinks {
			browserNav = browserModeScroll
			showToast(browserNavModeToast(), ToastInfo())
			PlayNavSound()
			return true
		}
		goBackScene(config)
		return true
	}
	return false
}

// browserScrollButton scrolls one line and, at either end of the page, hands
// the D-pad to the scene: Up leaves to the chrome above, Down to the button
// row below. That is what makes the browser's own buttons reachable from the
// page without a mouse. Full screen there is neither above nor below the page
// (brw_fullscreen.go): the page keeps the pad, and Select opens the menu.
func browserScrollButton(config *Config, elem Element, dir int) bool {
	layout := browserPageLayout(config, elem)
	max := browserScrollMax(elem, layout)
	full := brwFullscreenElem(elem)
	if dir < 0 {
		if textBrowserScrollY <= 0 {
			textBrowserScrollVelocity = 0
			textBrowserScrollCooldown = 0
			if !full {
				moveSelection(config, ActionNavigateUp)
			}
			return true
		}
		textBrowserScrollVelocity -= textBrowserScrollAccel
		if textBrowserScrollVelocity < -textBrowserScrollMaxVel {
			textBrowserScrollVelocity = -textBrowserScrollMaxVel
		}
		textBrowserScrollCooldown = 8
		return true
	}
	if max <= 0 || textBrowserScrollY >= max {
		textBrowserScrollVelocity = 0
		textBrowserScrollCooldown = 0
		if !full {
			moveSelection(config, ActionNavigateDown)
		}
		return true
	}
	textBrowserScrollVelocity += textBrowserScrollAccel
	if textBrowserScrollVelocity > textBrowserScrollMaxVel {
		textBrowserScrollVelocity = textBrowserScrollMaxVel
	}
	textBrowserScrollCooldown = 8
	return true
}

// browserScrollByPage is the L1/R1 jump, clamped to the page.
func browserScrollByPage(config *Config, elem Element, dir int) {
	layout := browserPageLayout(config, elem)
	max := browserScrollMax(elem, layout)
	step := int32(browserVisibleRows(elem, layout) - 1)
	if step < 1 {
		step = 1
	}
	textBrowserScrollY += int32(dir) * step
	if textBrowserScrollY < 0 {
		textBrowserScrollY = 0
	}
	if textBrowserScrollY > max {
		textBrowserScrollY = max
	}
	textBrowserScrollVelocity = 0
	textBrowserScrollCooldown = 0
	PlayNavSound()
}

// openBrowserSearch is the Search shortcut: it opens the keyboard for a query
// and searches for it, without typing over the address bar. A query that is
// itself an address opens it, exactly like the address field.
func openBrowserSearch(renderer *sdl.Renderer, config *Config, elem Element) {
	if config == nil || currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) {
		return
	}
	// The empty field names the engine the words will go to.
	brwSyncSearchPrompt(config)
	for i, current := range config.Scenes[currentSceneIndex].Elements {
		if current.Type != "textbrowser" || current.Variable != elem.Variable {
			continue
		}
		if config.Variables.Custom == nil {
			config.Variables.Custom = map[string]interface{}{}
		}
		config.Variables.Custom[browserSearchVariable] = ""
		textBrowserSearchEditing = true
		textBrowserSearchSubmitted = false
		vkOpenSceneInput(config, currentSceneIndex, i)
		runInputModal(renderer, config)
		textBrowserSearchEditing = false
		activeSceneIndex = -1
		activeElementIndex = -1
		if textBrowserSearchSubmitted {
			if query, ok := config.Variables.Custom[browserSearchVariable].(string); ok {
				if q := strings.TrimSpace(query); q != "" {
					loadTextBrowserURL(config, current, q)
				}
			}
		}
		textBrowserSearchSubmitted = false
		return
	}
}

// handleBrowserController gives the browser its own D-pad model. It returns
// false for buttons it does not own, so the scene's generic handling still
// runs (Y already means something else outside the browser).
func handleBrowserController(renderer *sdl.Renderer, e *sdl.ControllerButtonEvent, config *Config, elem Element) bool {
	if e == nil || config == nil || textBrowserElementSource(elem) != textBrowserSourceWeb {
		return false
	}
	// JukaLand in the page owns the pad (B leaves it); the offline card owns
	// the D-pad and A (brw_offline.go).
	if brwGame.active && brwGame.variable == elem.Variable {
		brwGamePad(config, elem, e)
		return true
	}
	if brwCardPad(config, elem, e) {
		return true
	}
	// Site info and link mode are rows of the Select menu (brw_menu.go); the
	// stick clicks that used to open them are not on every handheld
	// (stickclicks.go), and a Brick's F1 / F2 do their own job here too.
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_BACK:
		// Select is the browser's menu (brw_menu.go). The main loop opens it
		// before the page sees the press; a press that still arrives here came
		// while the menu could not open (a scene fade), and Select must not
		// leave the screen the way B does.
		brwMenuOpen(config)
		return true
	case sdl.CONTROLLER_BUTTON_B:
		if browserFind.active {
			browserFindClear()
		} else if browserNav == browserModeLinks {
			browserNav = browserModeScroll
			showToast(browserNavModeToast(), ToastInfo())
			PlayNavSound()
		} else {
			goBackScene(config)
		}
		return true
	case sdl.CONTROLLER_BUTTON_X:
		openBrowserLinkPanel(config, elem)
		return true
	case sdl.CONTROLLER_BUTTON_Y:
		openBrowserSearch(renderer, config, elem)
		return true
	case sdl.CONTROLLER_BUTTON_A:
		if browserActivateFocusedLink(renderer, config, elem) {
			return true
		}
		handleTextBrowserAddressInput(renderer, config, elem)
		return true
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		return browserMovePageLink(config, elem, -1)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		return browserMovePageLink(config, elem, 1)
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		if browserNav == browserModeLinks {
			return browserStepPageLinkRow(config, elem, -1)
		}
		return browserScrollButton(config, elem, -1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		if browserNav == browserModeLinks {
			return browserStepPageLinkRow(config, elem, 1)
		}
		return browserScrollButton(config, elem, 1)
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		browserScrollByPage(config, elem, -1)
		return true
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		browserScrollByPage(config, elem, 1)
		return true
	}
	return false
}

// ── Clicking links on the page ───────────────────────────────────────

// browserPageContentBox mirrors renderTextBrowser's geometry for the styled
// page: the toolbar, the focus outline and this hit-test share the same
// numbers, so a tap lands on exactly the row the renderer drew.
func browserPageContentBox(elem Element) (left, top, width, height int32) {
	if brwFullscreenElem(elem) {
		// Full screen there is no header band or toolbar above the page.
		return elem.X + 7, elem.Y + 4, getElementWidth(elem, 1100) - 14, getElementHeight(elem, 480) - 8
	}
	width = getElementWidth(elem, 1100) - 14
	headerH := int32(28)
	height = getElementHeight(elem, 480) - headerH - textBrowserURLBarHeight - 12 - browserCookieStripReserved
	left = elem.X + 7
	top = elem.Y + 8 + headerH + textBrowserURLBarHeight + 8
	return left, top, width, height
}

// browserPageLinkRects maps the laid-out links into screen coordinates as the
// renderer draws them at the current scroll. Off-screen links map too — the
// caller decides visibility — so tests can assert where a row landed.
func browserPageLinkRects(config *Config, elem Element, layout *webLayout) []sdl.Rect {
	if layout == nil || layout.RowH <= 0 {
		return nil
	}
	left, top, width, height := browserPageContentBox(elem)
	scroll := int(textBrowserScrollY)
	if scroll > int(browserScrollMax(elem, layout)) {
		scroll = int(browserScrollMax(elem, layout))
	}
	rects := make([]sdl.Rect, len(layout.Links))
	view := sdl.Rect{X: left, Y: top, W: width, H: height}
	for i, hit := range layout.Links {
		// A link on a bar pinned to the screen is where the bar is drawn,
		// whatever the scroll (webpage_layers.go).
		if r, ok := webPinnedHitRect(layout, hit, view); ok {
			rects[i] = r
			continue
		}
		if hit.Box.W > 0 && hit.Box.H > 0 {
			rects[i] = sdl.Rect{X: left + hit.Box.X, Y: top + hit.Box.Y - int32(scroll)*layout.RowH, W: hit.Box.W, H: hit.Box.H}
			continue
		}
		y := top + layout.Rows[hit.Row].Y - int32(scroll)*layout.RowH - 2
		rects[i] = sdl.Rect{
			X: left + hit.X - 4,
			Y: y,
			W: hit.W + 8,
			H: layout.RowH + 4,
		}
	}
	return rects
}

// browserTapPageVideo leaves a tap on one of the page's play cards. It
// fails when the tap is not on one, so the caller can keep the click for
// links and the address bar. A video tap never navigates: the URL goes to
// playSmartURL, which streams media files and hands the rest to yt-dlp.
func browserTapPageVideo(config *Config, elem Element, mx, my int32) bool {
	layout := browserPageLayout(config, elem)
	if layout == nil || len(layout.Videos) == 0 || layout.RowH <= 0 {
		return false
	}
	left, top, width, height := browserPageContentBox(elem)
	if mx < left || mx >= left+width || my < top || my >= top+height {
		return false
	}
	scroll := int(textBrowserScrollY)
	if scroll > int(browserScrollMax(elem, layout)) {
		scroll = int(browserScrollMax(elem, layout))
	}
	scrollPx := int32(scroll) * layout.RowH
	doc := browserDocumentFor(elem.Variable)
	for _, v := range layout.Videos {
		if v.PointerEventsNone {
			continue // the page let taps through this card
		}
		x := left + v.Rect.X
		y := top + v.Rect.Y - scrollPx
		if y >= top+height || y+v.Rect.H <= top {
			continue // off screen
		}
		if !pointInRect(mx, my, sdl.Rect{X: x, Y: y, W: v.Rect.W, H: v.Rect.H}) {
			continue
		}
		base := textBrowserAddress(config)
		if doc != nil && strings.TrimSpace(doc.URL) != "" {
			base = doc.URL
		}
		target, ok := browserResolveLink(base, v.Src)
		if !ok {
			showToast("That video cannot be played here", ToastInfo())
			return true
		}
		if brwOpenYouTubeLink(config, target, v.Title) {
			return true
		}
		if !IsOnline() {
			ShowToast("You're offline — videos need an internet connection", ToastKindWarning)
			return true
		}
		// A tap plays the card in place, as A in link mode does; a second tap
		// on the playing card opens the full player.
		if !brwInlinePlaying(v.Src) {
			PlayActivateSound()
		}
		brwInlinePlay(config, v.Src, func() {
			if !brwOpenYouTubeLink(config, target, v.Title) {
				playSmartURLTitled(config, target, brwVideoTitle(v.Title))
			}
		})
		return true
	}
	return false
}

// browserTapPageLink leaves a tap inside the rendered page on one of its
// links: it fails when the tap is not on one, so the caller can keep the
// click for whatever else wants it.
func browserTapPageLink(renderer *sdl.Renderer, config *Config, elem Element, mx, my int32) bool {
	// The offline card's buttons, and JukaLand when it is being played, own
	// taps on the page area (brw_offline.go).
	if brwPageTap(config, elem, mx, my) {
		return true
	}
	layout := browserPageLayout(config, elem)
	if layout == nil || len(layout.Links) == 0 {
		return false
	}
	// Play cards first: their boxes are drawn where the video sits and a
	// tap cannot land on both.
	if browserTapPageVideo(config, elem, mx, my) {
		return true
	}
	left, top, width, height := browserPageContentBox(elem)
	if mx < left || mx >= left+width || my < top || my >= top+height {
		return false
	}
	// A layer paints over the flow, so a tap on a link or field inside one
	// is that one even where a flow link lies underneath (webpage_layers.go):
	// the layers' hits are tried first.
	rects := browserPageLinkRects(config, elem, layout)
	for pass := 0; pass < 2; pass++ {
		for i, rect := range rects {
			if layout.Links[i].Layer != (pass == 0) {
				continue
			}
			if browserTapPageHit(renderer, config, elem, layout, i, rect, mx, my, top, height) {
				return true
			}
		}
	}
	return false
}

// browserNotePageHover gives the pointer the hand over a page's link or form
// control (cursoricons.go). The rectangles are the tap targets the click path
// uses (browserPageLinkRects), so the hand appears exactly where a click would
// follow the link.
func browserNotePageHover(config *Config, elem Element, layout *webLayout) {
	if layout == nil || len(layout.Links) == 0 {
		return
	}
	left, top, width, height := browserPageContentBox(elem)
	// The drawn pointer can be the pad's, not the real mouse: judge the page
	// box and the link rects by the point the user sees (cursoricons.go).
	hx, hy := cursorHoverPoint()
	if hx < left || hx >= left+width || hy < top || hy >= top+height {
		return
	}
	for _, r := range browserPageLinkRects(config, elem, layout) {
		if r.W > 0 && r.H > 0 && pointInRect(hx, hy, r) {
			cursorNoteHover(cursorHand, r)
			return
		}
	}
}

// browserTapPageHit activates hit i of the page when the tap at (mx, my) is
// on its rectangle, reporting whether it was.
func browserTapPageHit(renderer *sdl.Renderer, config *Config, elem Element, layout *webLayout, i int, rect sdl.Rect, mx, my, top, height int32) bool {
	if rect.Y+rect.H <= top || rect.Y >= top+height {
		return false
	}
	if rect.W > 0 && pointInRect(mx, my, rect) {
		// A form control is a tap target like a link, and a tap does what its
		// kind says: a field opens the keyboard, a select steps, a box ticks.
		if ctrl := layout.Links[i].Control; ctrl != nil {
			PlayActivateSound()
			browserActivatePageControl(renderer, config, elem, ctrl)
			return true
		}
		// A script-built button: the tap runs the page's own click handler
		// (webclick.go).
		if node := layout.Links[i].ClickNode; node > 0 {
			PlayActivateSound()
			browserClickPageNode(config, elem, node)
			return true
		}
		base := textBrowserAddress(config)
		if doc := browserDocumentFor(elem.Variable); doc != nil && strings.TrimSpace(doc.URL) != "" {
			base = doc.URL
		}
		target, ok := browserResolveLink(base, layout.Links[i].Href)
		if !ok {
			showToast("That link cannot be opened here", ToastInfo())
			return true
		}
		browserFollowLink(config, elem, layout.Links[i], target, true)
		return true
	}
	return false
}

// browserDrawPageLinkFocus outlines the link the D-pad is on. Rows are document
// rows and the page is drawn scrolled, so both are shifted the same way.
func browserDrawPageLinkFocus(renderer *sdl.Renderer, elem Element, layout *webLayout, scroll int, contentTop, contentH int32) {
	if renderer == nil || layout == nil || layout.RowH <= 0 || contentH <= 0 {
		return
	}
	cursor := browserFocusedLink(elem, layout)
	if cursor < 0 {
		return
	}
	hit := layout.Links[cursor]
	left := elem.X + 7
	box := sdl.Rect{X: left + hit.X - 4, Y: contentTop + layout.Rows[hit.Row].Y - int32(scroll)*layout.RowH - 2, W: hit.W + 8, H: layout.RowH}
	if hit.Box.W > 0 && hit.Box.H > 0 {
		box = sdl.Rect{X: left + hit.Box.X, Y: contentTop + hit.Box.Y - int32(scroll)*layout.RowH, W: hit.Box.W, H: hit.Box.H}
	}
	if r, ok := webPinnedHitRect(layout, hit, sdl.Rect{X: left, Y: contentTop, W: getElementWidth(elem, 1100) - 14, H: contentH}); ok {
		box = r
	}
	if box.Y+box.H <= contentTop || box.Y >= contentTop+contentH {
		return
	}
	renderWithClip(renderer, left, contentTop, getElementWidth(elem, 1100)-14, contentH, func(r *sdl.Renderer) {
		fillRoundedRect(r, box.X, box.Y, box.W, box.H, 4, WithAlpha(accentColor, 48))
		strokeRoundedRect(r, box.X, box.Y, box.W, box.H, 4, 2, WithAlpha(accentColor, 235))
	})
}
