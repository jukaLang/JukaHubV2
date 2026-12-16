package main

// jukalinux_e2e_test.go — end-to-end checks for the desktop features that
// touch the real engines: the Browser window (network fetch through a local
// HTTP server, address typing, tabs, bookmarks/history, find in page), the
// Wallpaper setting through all of its choices and across a state reload, and
// the Super shortcuts.

import (
	"fmt"
	"hash/fnv"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxE2EClick clicks the centre of a hit that is on the current frame.
func jlxE2EClick(t *testing.T, g *jlxTestRig, id string) {
	t.Helper()
	g.frame()
	for i := range jlx.hits {
		if jlx.hits[i].id != id {
			continue
		}
		cx, cy := jlx.hits[i].center()
		jlxPointerDown(cx, cy, false, g.cfg)
		jlxPointerUp(cx, cy)
		g.frame()
		return
	}
	t.Fatalf("control %q is not on screen", id)
}

// jlxE2EKey sends one real keyboard press through the shell.
func jlxE2EKey(t *testing.T, g *jlxTestRig, sym sdl.Keycode, mod sdl.Keymod) {
	t.Helper()
	if !jlxKey(&sdl.KeyboardEvent{
		Type:   sdl.KEYDOWN,
		Keysym: sdl.Keysym{Sym: sym, Mod: uint16(mod)},
	}, g.cfg) {
		t.Fatalf("key %v (mod %d) was not taken", sym, mod)
	}
	g.frame()
}

// jlxE2EText types text as SDL text input, in chunks the event can hold.
func jlxE2EText(t *testing.T, g *jlxTestRig, text string) {
	t.Helper()
	for len(text) > 0 {
		n := len(text)
		if n > 30 {
			n = 30
		}
		chunk := text[:n]
		if !jlxTextInput(companionTextEvent(chunk), g.cfg) {
			t.Fatalf("text input %q was not taken", chunk)
		}
		text = text[n:]
	}
}

// jlxE2EWaitBrowser drains Browser load results and draws frames until tab has
// finished its load.
func jlxE2EWaitBrowser(t *testing.T, g *jlxTestRig, w *jlxWindow, tab *jlxBrowserTab) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		jlxBrowserTick()
		g.frame()
		if tab.closed || w.browser == nil {
			t.Fatal("the Browser tab or window closed while loading")
		}
		if !tab.loading {
			if tab.fail != nil {
				t.Fatalf("page %q failed: %+v", tab.url, *tab.fail)
			}
			if tab.doc == nil {
				t.Fatalf("page %q finished loading without a document", tab.url)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("page %q did not finish loading", tab.url)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestJukaLinuxBrowserEndToEnd(t *testing.T) {
	var homeHits, typedHits, linkedHits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			atomic.AddInt32(&homeHits, 1)
			fmt.Fprint(w, `<html><head><title>Home Test</title></head><body><h1>Home</h1><p>Welcome to the local server.</p><p><a href="/linked">Linked page</a></p></body></html>`)
		case "/typed":
			atomic.AddInt32(&typedHits, 1)
			fmt.Fprint(w, `<html><head><title>Typed Test</title></head><body><h1>Typed Page</h1><p>First needle here.</p><p>Second needle here.</p><p><a href="/linked">Linked page</a></p></body></html>`)
		case "/linked":
			atomic.AddInt32(&linkedHits, 1)
			fmt.Fprint(w, `<html><head><title>Linked Test</title></head><body><h1>Linked</h1><p>Arrived through a link.</p></body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	// Isolate the bookmark store from the real data directory.
	t.Cleanup(browserBookmarksResetForTest(filepath.Join(t.TempDir(), "browser-bookmarks.json")))
	g.cfg.Variables.Custom = map[string]interface{}{brwHomePageKey: srv.URL}

	// Open the Browser from its desktop icon with the pad.
	g.frame()
	apps := jlxDesktopApps(g.cfg)
	browserIdx := -1
	for i, app := range apps {
		if app.Internal == "browser" {
			browserIdx = i
			break
		}
	}
	if browserIdx < 0 {
		t.Fatal("the desktop has no Browser icon")
	}
	g.walk(fmt.Sprintf("dapp:%d", browserIdx))
	g.press(sdl.CONTROLLER_BUTTON_A)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinBrowser || w.browser == nil {
		t.Fatalf("A on the Browser desktop icon opened %+v", w)
	}
	tab := w.browser.activeTab()
	if tab == nil {
		t.Fatal("the Browser opened without a tab")
	}
	jlxE2EWaitBrowser(t, g, w, tab)
	if atomic.LoadInt32(&homeHits) == 0 {
		t.Fatal("the Browser did not fetch its home page from the local server")
	}
	if tab.title != "Home Test" || w.title != "Home Test" {
		t.Fatalf("home page title = %q / window %q, want Home Test", tab.title, w.title)
	}

	// Ctrl+L, type a new address, Enter: real text input and navigation.
	jlxE2EKey(t, g, sdl.K_l, sdl.KMOD_CTRL)
	if !w.browser.addrEdit {
		t.Fatal("Ctrl+L did not focus the address bar")
	}
	typedURL := srv.URL + "/typed"
	jlxE2EText(t, g, typedURL)
	if w.browser.addr != typedURL {
		t.Fatalf("typed address = %q, want %q", w.browser.addr, typedURL)
	}
	jlxE2EKey(t, g, sdl.K_RETURN, 0)
	jlxE2EWaitBrowser(t, g, w, tab)
	if atomic.LoadInt32(&typedHits) == 0 {
		t.Fatal("Enter in the address bar did not fetch the typed page")
	}
	if tab.title != "Typed Test" || w.title != "Typed Test" || tab.url != typedURL {
		t.Fatalf("typed page = title %q window %q url %q", tab.title, w.title, tab.url)
	}
	if tab.histIdx != 1 || len(tab.hist) != 2 {
		t.Fatalf("history after typing = idx %d of %d, want 1 of 2", tab.histIdx, len(tab.hist))
	}
	if hist := browserHistoryList(); len(hist) == 0 || hist[0] != typedURL {
		t.Fatalf("browser history top = %v, want %q", hist, typedURL)
	}

	// Click the page's link; then go Back to the typed page.
	g.frame()
	linkID := ""
	for _, h := range jlx.hits {
		if strings.HasPrefix(h.id, jlxWinID(w, "link:")) {
			linkID = h.id
			break
		}
	}
	if linkID == "" {
		t.Fatal("the page's link has no clickable hit")
	}
	jlxE2EClick(t, g, linkID)
	jlxE2EWaitBrowser(t, g, w, tab)
	if atomic.LoadInt32(&linkedHits) == 0 || tab.title != "Linked Test" {
		t.Fatalf("link navigation = hits %d title %q", atomic.LoadInt32(&linkedHits), tab.title)
	}
	if tab.histIdx != 2 || len(tab.hist) != 3 {
		t.Fatalf("history after link = idx %d of %d, want 2 of 3", tab.histIdx, len(tab.hist))
	}
	jlxE2EClick(t, g, jlxWinID(w, "back"))
	jlxE2EWaitBrowser(t, g, w, tab)
	if tab.title != "Typed Test" || tab.url != typedURL {
		t.Fatalf("Back landed on %q (%q), want Typed Test", tab.title, tab.url)
	}

	// New tab, switch to the first tab, close the second.
	jlxE2EKey(t, g, sdl.K_t, sdl.KMOD_CTRL)
	if len(w.browser.tabs) != 2 || w.browser.active != 1 {
		t.Fatalf("Ctrl+T left %d tabs, active %d; want 2, active 1", len(w.browser.tabs), w.browser.active)
	}
	tab2 := w.browser.activeTab()
	jlxE2EWaitBrowser(t, g, w, tab2)
	if tab2.title != "Home Test" {
		t.Fatalf("second tab title = %q, want Home Test", tab2.title)
	}
	jlxE2EClick(t, g, jlxWinID(w, "tab:0"))
	if w.browser.active != 0 || w.browser.activeTab().title != "Typed Test" {
		t.Fatalf("tab switch = active %d title %q", w.browser.active, w.browser.activeTab().title)
	}
	jlxE2EClick(t, g, jlxWinID(w, "tabclose:1"))
	if len(w.browser.tabs) != 1 || w.browser.active != 0 {
		t.Fatalf("closing the second tab left %d tabs, active %d", len(w.browser.tabs), w.browser.active)
	}

	// Bookmark the current page with Ctrl+D and see it in the bookmarks panel.
	jlxE2EKey(t, g, sdl.K_d, sdl.KMOD_CTRL)
	if !browserBookmarkHas(typedURL) {
		t.Fatal("Ctrl+D did not bookmark the current page")
	}
	if marks := browserBookmarksList(); len(marks) == 0 || marks[0].URL != typedURL {
		t.Fatalf("bookmark list = %+v, want %q", marks, typedURL)
	}
	jlxE2EClick(t, g, jlxWinID(w, "bookmarks"))
	if w.browser.panel != "bookmarks" {
		t.Fatalf("bookmarks toolbar button opened panel %q", w.browser.panel)
	}
	foundRow := false
	for _, h := range jlx.hits {
		if strings.HasPrefix(h.id, jlxWinID(w, "panelrow:")) {
			foundRow = true
			break
		}
	}
	if !foundRow {
		t.Fatal("the bookmarks panel drew no rows")
	}
	jlxE2EClick(t, g, jlxWinID(w, "panelclose"))
	if w.browser.panel != "" {
		t.Fatalf("closing the bookmarks panel left %q", w.browser.panel)
	}

	// History panel shows the pages visited.
	jlxE2EClick(t, g, jlxWinID(w, "history"))
	if w.browser.panel != "history" {
		t.Fatalf("history toolbar button opened panel %q", w.browser.panel)
	}
	foundRow = false
	for _, h := range jlx.hits {
		if strings.HasPrefix(h.id, jlxWinID(w, "panelrow:")) {
			foundRow = true
			break
		}
	}
	if !foundRow {
		t.Fatal("the history panel drew no rows")
	}
	jlxE2EClick(t, g, jlxWinID(w, "panelclose"))

	// Find in page: Ctrl+F, type the query, Enter moves to the next match.
	jlxE2EKey(t, g, sdl.K_f, sdl.KMOD_CTRL)
	if w.browser.panel != "find" || !w.browser.findEdit {
		t.Fatalf("Ctrl+F left panel %q findEdit %v", w.browser.panel, w.browser.findEdit)
	}
	jlxE2EText(t, g, "needle")
	g.frame()
	if tab.findQuery != "needle" {
		t.Fatalf("find query = %q, want needle", tab.findQuery)
	}
	if len(tab.findRows) < 2 {
		t.Fatalf("find found %d rows for needle, want at least 2", len(tab.findRows))
	}
	before := tab.findIdx
	jlxE2EKey(t, g, sdl.K_RETURN, 0)
	if tab.findIdx == before {
		t.Fatalf("Enter in the find bar left the match at %d, want the next one of %d", before, len(tab.findRows))
	}
	jlxE2EClick(t, g, jlxWinID(w, "findclose"))
	if w.browser.panel != "" {
		t.Fatalf("closing find left panel %q", w.browser.panel)
	}
}

func TestJukaLinuxWallpaperSettingsPersistsAcrossRestart(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	g.frame()
	jlxOpenSettings(g.cfg)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinSettings {
		t.Fatal("Settings did not open a window")
	}
	g.frame()
	rows := jlxSettingsRows(g.cfg)
	rowIdx := -1
	for i, row := range rows {
		if row.label == "Wallpaper" {
			rowIdx = i
			break
		}
	}
	if rowIdx < 0 {
		t.Fatal("Settings has no Wallpaper row")
	}
	rowID := jlxWinID(w, "row:"+strconv.Itoa(rowIdx))
	frame := jlxWinFrame(w)
	// A strip beside the Settings window: only the desktop wallpaper is
	// drawn there, so its fingerprint changes when the background changes.
	x0 := frame.X + frame.W + 16
	x1 := x0 + 48
	if x1 > screenWidth-280 {
		x1 = screenWidth - 280
	}
	if x1-x0 < 8 {
		x0, x1 = frame.X-56, frame.X-16
	}
	y0, y1 := frame.Y+24, frame.Y+frame.H-24
	if y0 < 4 {
		y0 = 4
	}
	if y1 > screenHeight-4 {
		y1 = screenHeight - 4
	}
	fingerprint := func() uint64 {
		img := jlxTestSurfaceImage(t, g.surface)
		h := fnv.New64a()
		for y := y0; y < y1; y += 6 {
			for x := x0; x < x1; x += 4 {
				i := img.PixOffset(int(x), int(y))
				h.Write(img.Pix[i : i+3])
			}
		}
		return h.Sum64()
	}

	if jlx.state.Wallpaper != "" {
		t.Fatalf("new desktop wallpaper = %q, want Auto", jlx.state.Wallpaper)
	}
	if jlxWallpaperID() != "midnight-aurora" {
		t.Fatalf("Auto on Dark draws %q, want midnight-aurora", jlxWallpaperID())
	}
	autoFP := fingerprint()
	plainFP := autoFP

	// From Auto the row walks Plain, each of the eight shipped pictures, then
	// wraps back to Auto.
	order := jlxWallpaperChoices()
	wantSeq := append([]jlxWallpaperChoice(nil), order[1:]...)
	wantSeq = append(wantSeq, order[0])
	distinctIDs := map[string]uint64{}
	for _, want := range wantSeq {
		jlxE2EClick(t, g, rowID)
		if jlx.state.Wallpaper != want.key {
			t.Fatalf("Wallpaper row cycled to %q, want %q", jlx.state.Wallpaper, want.key)
		}
		if got := jlxSettingsRows(g.cfg)[rowIdx].value; got != jlxWallpaperLabel() {
			t.Fatalf("Wallpaper row value = %q, want %q", got, jlxWallpaperLabel())
		}
		id := jlxWallpaperID()
		fp := fingerprint()
		if want.key == "none" {
			if id != "" {
				t.Fatalf("Plain draws %q, want the plain gradient", id)
			}
			plainFP = fp
			distinctIDs["plain"] = fp
			if fp == autoFP {
				t.Fatal("Plain did not change the visible background from Auto")
			}
			continue
		}
		if id == "" {
			t.Fatalf("%q drew no wallpaper", want.key)
		}
		if tex := jlxWallpaperTexture(g.r, id); tex == nil {
			t.Fatalf("wallpaper %q failed to load", id)
		}
		if jlxWallpaperCache.id != id || jlxWallpaperCache.tex == nil {
			t.Fatalf("wallpaper cache = %q / %v, want %q", jlxWallpaperCache.id, jlxWallpaperCache.tex != nil, id)
		}
		key := "pic:" + id
		if prev, ok := distinctIDs[key]; ok {
			if fp != prev {
				t.Fatalf("wallpaper %q changed its visible pixels between draws", id)
			}
			continue
		}
		if fp == plainFP {
			t.Fatalf("wallpaper %q did not change the visible background from Plain", id)
		}
		for otherKey, otherFP := range distinctIDs {
			if otherKey != "plain" && otherFP == fp {
				t.Fatalf("wallpaper %q and %s render identical pixels", id, otherKey)
			}
		}
		distinctIDs[key] = fp
	}
	if len(distinctIDs) != 9 {
		t.Fatalf("saw %d distinct wallpapers (8 pictures + Plain), want 9", len(distinctIDs))
	}
	if jlx.state.Wallpaper != "" {
		t.Fatalf("a full cycle ended on %q, want Auto again", jlx.state.Wallpaper)
	}

	// Select one picture, check it reached disk, then reload the shell state
	// the way a fresh start does and confirm the same background is drawn.
	const target = "sakura-dusk"
	for i := 0; i < len(wantSeq) && jlx.state.Wallpaper != target; i++ {
		jlxE2EClick(t, g, rowID)
	}
	if jlx.state.Wallpaper != target {
		t.Fatalf("could not select %q, state is %q", target, jlx.state.Wallpaper)
	}
	data, err := os.ReadFile(jlx.paths.State)
	if err != nil {
		t.Fatalf("read saved state: %v", err)
	}
	if !strings.Contains(string(data), "wallpaper="+target) {
		t.Fatalf("saved state does not contain wallpaper=%s:\n%s", target, string(data))
	}
	targetFP := fingerprint()

	// Simulate a restart: close the shell, drop the texture cache and load
	// the state from disk.
	jlxWinCloseAll()
	jlxWallpaperRelease()
	st, err := jlxLoadState(jlx.paths)
	if err != nil {
		t.Fatalf("load saved state: %v", err)
	}
	if st.Wallpaper != target {
		t.Fatalf("reloaded state wallpaper = %q, want %q", st.Wallpaper, target)
	}
	jlx.state = st
	jlx.screen = jlxScreenDesktop
	jlx.focusID = ""
	jlxNc.reset()
	jlxNotifyLive.Store(true)
	g.frame()
	if jlxWallpaperID() != target {
		t.Fatalf("after restart the desktop draws %q, want %q", jlxWallpaperID(), target)
	}
	if jlxWallpaperCache.id != target || jlxWallpaperCache.tex == nil {
		t.Fatalf("after restart wallpaper cache = %q / %v, want %q", jlxWallpaperCache.id, jlxWallpaperCache.tex != nil, target)
	}
	// Reopen Settings so the sampled strip has the same window shadow as
	// when the target fingerprint was taken.
	jlxOpenSettings(g.cfg)
	g.frame()
	if got := fingerprint(); got != targetFP {
		t.Fatalf("after restart the wallpaper pixels differ (got %x, want %x)", got, targetFP)
	}
}

func TestJukaLinuxSuperShortcutsReachActions(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxTestUser(t, "u1", "Stepan")
	g.frame()

	press := func(sym sdl.Keycode) {
		t.Helper()
		jlxE2EKey(t, g, sym, sdl.KMOD_GUI)
	}

	// Super+R and Super+Space open All apps with its search ready. On a pad
	// the on-screen keyboard takes the focus, so typing goes to the field
	// through it; with keyboard hints the field itself keeps the focus.
	searchReady := func(name string) *jlxWindow {
		t.Helper()
		w := jlxWinTop()
		if w == nil || w.kind != jlxWinLibrary || w.library == nil {
			t.Fatalf("%s opened %+v, want the All apps window", name, w)
		}
		searchID := jlxWinID(w, "search")
		if jlx.focusID != searchID && !(jlx.kb.active && jlx.kb.target == "win") {
			t.Fatalf("%s focus = %q (keyboard %v/%q), want the search field %q", name, jlx.focusID, jlx.kb.active, jlx.kb.target, searchID)
		}
		return w
	}
	press(sdl.K_r)
	w := searchReady("Super+R")
	jlxE2EText(t, g, "calc")
	if w.library.query != "calc" {
		t.Fatalf("typing after Super+R set query %q, want calc", w.library.query)
	}
	jlxWinClose(w, g.cfg)
	g.frame()

	press(sdl.K_SPACE)
	w = searchReady("Super+Space")
	jlxE2EText(t, g, "term")
	if w.library.query != "term" {
		t.Fatalf("typing after Super+Space set query %q, want term", w.library.query)
	}
	jlxWinClose(w, g.cfg)
	g.frame()

	// Super+E opens Files.
	press(sdl.K_e)
	w = jlxWinTop()
	if w == nil || w.kind != jlxWinFiles || w.files == nil {
		t.Fatalf("Super+E opened %+v, want the Files window", w)
	}
	jlxWinClose(w, g.cfg)
	g.frame()

	// Super+L locks the desktop to the sign-in screen.
	press(sdl.K_l)
	if jlx.screen != jlxScreenLogin {
		t.Fatalf("Super+L left the desktop on screen %d, want the login screen", jlx.screen)
	}
}
