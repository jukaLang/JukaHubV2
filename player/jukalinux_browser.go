package main

// jukalinux_browser.go — the JukaLinux Browser window.
//
// JukaLinux launches its own browser window instead of only borrowing the
// JukaHub Browser scene. The window has the parts a browser is expected to
// have on a desktop: tabs, an address bar that also searches, Back, Forward,
// Reload and Stop, Home, bookmarks, history, downloads, find in page, zoom,
// clickable links and form controls. It reuses JukaHub's page engine
// (fetch, cache, styled document layout, ad blocking and the JavaScript
// sandbox) through the same functions the scene uses, but owns its own tab
// state, history stack, scroll position and editing focus.
//
// Network loads run on their own goroutines and post their results into
// jlxBrowserResults; jlxBrowserTick drains that queue on the render thread
// (jukalinux_input.go), so the document pointers never cross threads by
// accident.

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"

	"github.com/veandco/go-sdl2/sdl"
)

type jlxBrowserTab struct {
	id    int
	url   string
	title string
	doc   *webDocument
	// layout is the last measured page for the current width; drawWebDocument
	// and the link hits share it.
	layout *webLayout
	fail   *brwFailure
	// loading is true from the start of a fetch until its final result lands.
	loading bool
	blocked int
	// scroll is the first visible row; maxScroll is clamped by the last draw.
	scroll    int32
	maxScroll int32
	// hist is this tab's own back/forward stack.
	hist    []string
	histIdx int
	// seq guards against stale fetches: every new load or stop bumps it, and
	// results carrying an older number are dropped.
	seq    uint64
	cancel context.CancelFunc
	closed bool
	// find is the in-page search for this tab.
	findQuery string
	findRows  []int
	findIdx   int
	findFor   string
	// field is the page form field being edited by the keyboard.
	field     *webControl
	fieldText string
}

type jlxBrowser struct {
	tabs      []*jlxBrowserTab
	active    int
	nextID    int
	addr      string
	addrEdit  bool
	addrFresh bool
	findEdit  bool
	findFresh bool
	panel     string // "", "find", "history", "bookmarks", "downloads"
	panelTop  int
	closed    bool
}

// jlxBrowserResult is one finished or partial page load posted for the
// render thread.
type jlxBrowserResult struct {
	tab      *jlxBrowserTab
	seq      uint64
	page     browserPage
	progress bool
}

var jlxBrowserResults = struct {
	mu    sync.Mutex
	items []jlxBrowserResult
}{}

func jlxBrowserResultsPush(r jlxBrowserResult) {
	jlxBrowserResults.mu.Lock()
	jlxBrowserResults.items = append(jlxBrowserResults.items, r)
	jlxBrowserResults.mu.Unlock()
	frameMarkDirty()
}

// jlxBrowserTick drains finished loads on the render thread.
func jlxBrowserTick() {
	jlxBrowserResults.mu.Lock()
	if len(jlxBrowserResults.items) == 0 {
		jlxBrowserResults.mu.Unlock()
		return
	}
	items := jlxBrowserResults.items
	jlxBrowserResults.items = nil
	jlxBrowserResults.mu.Unlock()
	changed := false
	for _, it := range items {
		tab := it.tab
		if tab == nil || tab.closed || it.seq != tab.seq {
			continue
		}
		if it.progress {
			if !tab.loading || it.page.Doc == nil {
				continue
			}
			tab.doc = it.page.Doc
			tab.fail = nil
			tab.layout = nil
			tab.findFor = ""
			tab.title = jlxBrowserTitle(tab)
			changed = true
			continue
		}
		jlxBrowserApplyPage(tab, it.page)
		changed = true
	}
	if changed {
		frameMarkDirty()
	}
}

func (b *jlxBrowser) activeTab() *jlxBrowserTab {
	if b == nil || len(b.tabs) == 0 {
		return nil
	}
	if b.active < 0 {
		b.active = 0
	}
	if b.active >= len(b.tabs) {
		b.active = len(b.tabs) - 1
	}
	return b.tabs[b.active]
}

// jlxBrowserTitle is the tab and window title for a tab's current page.
func jlxBrowserTitle(tab *jlxBrowserTab) string {
	if tab == nil {
		return "Browser"
	}
	if tab.doc != nil {
		if t := strings.TrimSpace(tab.doc.Title); t != "" {
			return jlxClipRunes(t, 90)
		}
	}
	if u, err := url.Parse(tab.url); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return "New Tab"
}

func jlxClipRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func jlxBrowserApplyPage(tab *jlxBrowserTab, page browserPage) {
	if tab == nil || tab.closed {
		return
	}
	tab.loading = false
	tab.layout = nil
	tab.findFor = ""
	tab.findRows = nil
	if page.Fail != nil {
		f := *page.Fail
		tab.fail = &f
		tab.doc = nil
		tab.title = f.Title
		if tab.title == "" {
			tab.title = "Can't open page"
		}
		return
	}
	tab.fail = nil
	if page.Doc != nil {
		tab.doc = page.Doc
	}
	tab.blocked = page.Blocked
	if page.FinalURL != "" {
		tab.url = page.FinalURL
		if tab.histIdx >= 0 && tab.histIdx < len(tab.hist) {
			tab.hist[tab.histIdx] = page.FinalURL
		}
	}
	tab.title = jlxBrowserTitle(tab)
}

// jlxBrowserStop cancels every load of a window that is closing.
func jlxBrowserStop(w *jlxWindow) {
	if w == nil || w.browser == nil {
		return
	}
	b := w.browser
	b.closed = true
	for _, tab := range b.tabs {
		if tab == nil {
			continue
		}
		tab.closed = true
		if tab.cancel != nil {
			tab.cancel()
			tab.cancel = nil
		}
	}
}

func jlxBrowserEndEdit(b *jlxBrowser) {
	if b == nil {
		return
	}
	b.addrEdit = false
	b.addrFresh = false
	b.findEdit = false
	b.findFresh = false
}

// jlxBrowserNewTab adds a tab and loads target (the home page when empty).
func jlxBrowserNewTab(config *Config, w *jlxWindow, target string) *jlxBrowserTab {
	if w == nil || w.browser == nil {
		return nil
	}
	b := w.browser
	b.nextID++
	tab := &jlxBrowserTab{id: b.nextID, histIdx: -1, title: "New Tab"}
	b.tabs = append(b.tabs, tab)
	b.active = len(b.tabs) - 1
	jlxBrowserEndEdit(b)
	if strings.TrimSpace(target) == "" {
		target = brwHomeURL(config)
	}
	if strings.TrimSpace(target) != "" {
		jlxBrowserLoadURL(config, w, tab, target, "push", false)
	}
	return tab
}

// jlxOpenBrowser opens (or raises) the JukaLinux Browser window.
func jlxOpenBrowser(config *Config) {
	w := jlxWinOpenSingle(jlxWinBrowser, "browser", "Browser", "browser", 980, 660, 460, 320)
	if w == nil {
		return
	}
	if w.browser == nil {
		w.browser = &jlxBrowser{}
		jlxBrowserNewTab(config, w, brwHomeURL(config))
	}
	if w.focus == "" {
		w.focus = jlxWinID(w, "url")
		if jlxActiveWindow() == w {
			jlx.focusID = w.focus
		}
	}
	frameMarkDirty()
}

func jlxBrowserCloseTab(config *Config, w *jlxWindow, idx int) {
	if w == nil || w.browser == nil {
		return
	}
	b := w.browser
	if idx < 0 || idx >= len(b.tabs) {
		return
	}
	if len(b.tabs) == 1 {
		jlxWinClose(w, config)
		return
	}
	tab := b.tabs[idx]
	tab.closed = true
	if tab.cancel != nil {
		tab.cancel()
		tab.cancel = nil
	}
	b.tabs = append(b.tabs[:idx], b.tabs[idx+1:]...)
	if b.active >= len(b.tabs) {
		b.active = len(b.tabs) - 1
	} else if idx < b.active {
		b.active--
	}
	jlxBrowserEndEdit(b)
	if b.panel == "find" {
		b.panel = ""
	}
	if tab := b.activeTab(); tab != nil {
		tab.findFor = ""
	}
	frameMarkDirty()
}

// jlxBrowserSwitchTab makes tab idx the visible one.
func jlxBrowserSwitchTab(w *jlxWindow, idx int) {
	if w == nil || w.browser == nil {
		return
	}
	b := w.browser
	if idx < 0 || idx >= len(b.tabs) || b.active == idx {
		return
	}
	b.active = idx
	b.panelTop = 0
	b.panel = ""
	jlxBrowserEndEdit(b)
	w.focus = jlxWinID(w, "url")
	jlx.focusID = w.focus
	if tab := b.activeTab(); tab != nil {
		tab.findFor = ""
	}
	PlayNavSound()
	frameMarkDirty()
}

func jlxBrowserCycleTab(w *jlxWindow, dir int) {
	if w == nil || w.browser == nil || len(w.browser.tabs) < 2 {
		return
	}
	n := len(w.browser.tabs)
	idx := (w.browser.active + dir + n) % n
	jlxBrowserSwitchTab(w, idx)
}

// jlxBrowserLoadURL normalises an address (or search words) and loads it.
func jlxBrowserLoadURL(config *Config, w *jlxWindow, tab *jlxBrowserTab, raw, mode string, fresh bool) {
	if config == nil || tab == nil || tab.closed {
		return
	}
	address, err := normalizeTextBrowserURL(raw)
	if err != nil {
		jlxNotice("Enter a valid http:// or https:// address.", true)
		return
	}
	if target, ok := brwSearchClickTarget(address); ok {
		address = target
	}
	referrer := ""
	if tab.doc != nil && strings.TrimSpace(tab.doc.URL) != "" {
		referrer = tab.doc.URL
	} else if tab.url != "" {
		referrer = tab.url
	}
	nav := browserNavigation{URL: address, Referrer: referrer, Fresh: fresh}
	jlxBrowserLoadNav(config, w, tab, nav, mode)
}

// jlxBrowserLoadNav starts one load on tab. mode is "push" (a new history
// entry and recorded in browser history), "replace" (replaces the current
// entry) or "" (Back, Forward, Reload: the cursor already moved).
func jlxBrowserLoadNav(config *Config, w *jlxWindow, tab *jlxBrowserTab, nav browserNavigation, mode string) {
	if config == nil || w == nil || w.browser == nil || tab == nil || tab.closed {
		return
	}
	address, err := normalizeTextBrowserURL(nav.URL)
	if err != nil {
		jlxNotice("Enter a valid http:// or https:// address.", true)
		return
	}
	post := strings.EqualFold(nav.Method, http.MethodPost)
	if !post {
		if target, ok := brwSearchClickTarget(address); ok {
			address = target
		}
		nav.Method = http.MethodGet
	} else {
		nav.Method = http.MethodPost
	}
	nav.URL = address
	if tab.cancel != nil {
		tab.cancel()
		tab.cancel = nil
	}
	tab.seq++
	seq := tab.seq
	tab.loading = true
	tab.fail = nil
	tab.doc = nil
	tab.layout = nil
	tab.scroll = 0
	tab.maxScroll = 0
	tab.blocked = 0
	tab.field = nil
	tab.fieldText = ""
	tab.findRows = nil
	tab.findFor = ""
	tab.url = address
	b := w.browser
	b.addrEdit = false
	b.addrFresh = false
	if b.panel == "find" {
		b.panel = ""
		b.findEdit = false
	}
	switch mode {
	case "push":
		if tab.histIdx >= 0 && tab.histIdx < len(tab.hist) {
			tab.hist = append([]string(nil), tab.hist[:tab.histIdx+1]...)
		} else {
			tab.hist = nil
		}
		tab.hist = append(tab.hist, address)
		tab.histIdx = len(tab.hist) - 1
		browserRecordURLMode(address, post)
	case "replace":
		if tab.histIdx >= 0 && tab.histIdx < len(tab.hist) {
			tab.hist[tab.histIdx] = address
		} else {
			tab.hist = []string{address}
			tab.histIdx = 0
		}
		browserRecordURL(address)
	}
	tab.title = "Loading…"
	if !post && !nav.Fresh {
		if page, ok := browserCachedPage(address); ok && page.Fail == nil {
			jlxBrowserApplyPage(tab, page)
			frameMarkDirty()
			return
		}
	}
	refreshBrowserBlockAdsSetting(config)
	webJSStopRunning()
	refreshBrowserJavaScriptSetting(config)
	gen := webJSLoadGeneration()
	fetch := currentBrowserPageFetcher()
	ctx, cancel := context.WithCancel(context.Background())
	nav.Context = ctx
	if post {
		browserForgetPage(address)
	}
	tab.cancel = cancel
	go func() {
		defer cancel()
		defer func() {
			if r := recover(); r != nil {
				fail := brwNewFailure(brwFailOther, address, "The reader hit an internal error on this page.")
				fail.Title = "This page could not be shown"
				jlxBrowserResultsPush(jlxBrowserResult{tab: tab, seq: seq, page: browserPage{Fail: &fail}})
			}
		}()
		page := fetch(nav, gen, func(p browserPage) {
			jlxBrowserResultsPush(jlxBrowserResult{tab: tab, seq: seq, page: p, progress: true})
		})
		if !post && page.Fail == nil && page.FinalURL != "" {
			browserCachePage(address, page)
		}
		jlxBrowserResultsPush(jlxBrowserResult{tab: tab, seq: seq, page: page})
	}()
	frameMarkDirty()
}

func jlxBrowserStopLoad(tab *jlxBrowserTab) {
	if tab == nil {
		return
	}
	tab.seq++
	if tab.cancel != nil {
		tab.cancel()
		tab.cancel = nil
	}
	tab.loading = false
	tab.title = jlxBrowserTitle(tab)
}

func jlxBrowserReload(config *Config, w *jlxWindow) {
	if w == nil || w.browser == nil {
		return
	}
	tab := w.browser.activeTab()
	if tab == nil || tab.url == "" {
		return
	}
	jlxBrowserLoadURL(config, w, tab, tab.url, "", true)
}

func jlxBrowserHome(config *Config, w *jlxWindow) {
	if w == nil || w.browser == nil {
		return
	}
	tab := w.browser.activeTab()
	if tab == nil {
		return
	}
	home := brwHomeURL(config)
	if strings.TrimSpace(home) == "" {
		return
	}
	jlxBrowserLoadURL(config, w, tab, home, "push", false)
}

func jlxBrowserHistoryStep(config *Config, w *jlxWindow, dir int) {
	if w == nil || w.browser == nil {
		return
	}
	tab := w.browser.activeTab()
	if tab == nil {
		return
	}
	next := tab.histIdx + dir
	if next < 0 || next >= len(tab.hist) {
		if dir < 0 {
			jlxNotice("No previous page", false)
		} else {
			jlxNotice("No next page", false)
		}
		return
	}
	tab.histIdx = next
	jlxBrowserLoadURL(config, w, tab, tab.hist[next], "", false)
}

// jlxBrowserFocusAddress puts the typing focus in the address bar.
func jlxBrowserFocusAddress(w *jlxWindow) {
	if w == nil || w.browser == nil {
		return
	}
	b := w.browser
	tab := b.activeTab()
	if !b.addrEdit {
		b.addr = ""
		if tab != nil {
			b.addr = tab.url
		}
		b.addrFresh = true
	}
	b.addrEdit = true
	b.findEdit = false
	w.focus = jlxWinID(w, "url")
	jlx.focusID = w.focus
	jlx.navFocus = true
	if !hintsUseKeyboard() {
		jlxKeyboardOpen("win")
	}
	frameMarkDirty()
}

// jlxBrowserOpenFind shows the find bar with the typing focus in it.
func jlxBrowserOpenFind(w *jlxWindow) {
	if w == nil || w.browser == nil {
		return
	}
	b := w.browser
	tab := b.activeTab()
	if tab == nil {
		return
	}
	b.panel = "find"
	b.findEdit = true
	b.findFresh = tab.findQuery == ""
	b.addrEdit = false
	w.focus = jlxWinID(w, "find")
	jlx.focusID = w.focus
	jlx.navFocus = true
	jlxBrowserRefreshFind(tab, w, true)
	if !hintsUseKeyboard() {
		jlxKeyboardOpen("win")
	}
	frameMarkDirty()
}

func jlxBrowserTogglePanel(w *jlxWindow, name string) {
	if w == nil || w.browser == nil {
		return
	}
	b := w.browser
	jlxBrowserEndEdit(b)
	if b.panel == name {
		b.panel = ""
	} else {
		b.panel = name
	}
	b.panelTop = 0
	frameMarkDirty()
}

func jlxBrowserClosePanel(w *jlxWindow) {
	if w == nil || w.browser == nil {
		return
	}
	w.browser.panel = ""
	w.browser.findEdit = false
	frameMarkDirty()
}

func jlxBrowserToggleBookmark(config *Config, w *jlxWindow) {
	if w == nil || w.browser == nil {
		return
	}
	tab := w.browser.activeTab()
	if tab == nil || !strings.HasPrefix(tab.url, "http") {
		return
	}
	if browserBookmarkHas(tab.url) {
		browserBookmarkRemove(tab.url)
		jlxNotice("Bookmark removed", false)
	} else {
		browserBookmarkAdd(tab.url, tab.title)
		jlxNotice("Bookmark added", false)
	}
	PlayToggleSound()
	frameMarkDirty()
}

func jlxBrowserZoomBy(config *Config, step int) {
	idx := browserZoomIndex + step
	if step == 0 {
		idx = browserZoomDefault
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= len(browserZoomSteps) {
		idx = len(browserZoomSteps) - 1
	}
	browserZoomIndex = idx
	browserZoomSave(config)
	jlxNotice("Zoom "+browserZoomLabel(), false)
	PlayToggleSound()
	frameMarkDirty()
}

// jlxBrowserRefreshFind rebuilds the match list for the tab's page and query.
func jlxBrowserFindKey(tab *jlxBrowserTab) string {
	if tab == nil {
		return ""
	}
	return fmt.Sprintf("%p|%s|%.3f", tab.layout, tab.findQuery, browserZoomScale())
}

func jlxBrowserRefreshFind(tab *jlxBrowserTab, w *jlxWindow, keepCurrent bool) {
	if tab == nil {
		return
	}
	if tab.layout == nil {
		tab.findRows = nil
		tab.findFor = ""
		return
	}
	key := jlxBrowserFindKey(tab)
	if !keepCurrent || tab.findFor != key {
		tab.findRows = browserFindScan(tab.layout, tab.findQuery)
		tab.findFor = key
		tab.findIdx = 0
	}
	if len(tab.findRows) == 0 {
		tab.findIdx = -1
		return
	}
	if tab.findIdx < 0 {
		tab.findIdx = 0
	}
	if tab.findIdx >= len(tab.findRows) {
		tab.findIdx = 0
	}
	jlxBrowserFindScroll(tab, w)
}

func jlxBrowserFindScroll(tab *jlxBrowserTab, w *jlxWindow) {
	if tab == nil || len(tab.findRows) == 0 || tab.findIdx < 0 || tab.findIdx >= len(tab.findRows) {
		return
	}
	if w == nil {
		return
	}
	row := int32(tab.findRows[tab.findIdx])
	visible := w.rows
	if visible < 1 {
		visible = 1
	}
	if row < tab.scroll || row >= tab.scroll+int32(visible) {
		tab.scroll = row - int32(visible)/3
		jlxBrowserClampScroll(tab)
	}
}

func jlxBrowserFindNext(w *jlxWindow, dir int) {
	if w == nil || w.browser == nil {
		return
	}
	tab := w.browser.activeTab()
	if tab == nil {
		return
	}
	jlxBrowserRefreshFind(tab, w, false)
	if len(tab.findRows) == 0 {
		return
	}
	n := len(tab.findRows)
	tab.findIdx = (tab.findIdx + dir + n) % n
	jlxBrowserFindScroll(tab, w)
	PlayNavSound()
	frameMarkDirty()
}

func jlxBrowserClampScroll(tab *jlxBrowserTab) {
	if tab == nil {
		return
	}
	if tab.scroll < 0 {
		tab.scroll = 0
	}
	if tab.scroll > tab.maxScroll {
		tab.scroll = tab.maxScroll
	}
	if tab.maxScroll < 0 {
		tab.scroll = 0
	}
}

// ── Input ────────────────────────────────────────────────────────────────

func jlxBrowserCloseKeyboard() {
	if jlx.kb.active && jlx.kb.target == "win" {
		jlxKeyboardClose()
	}
}

func jlxBrowserText(w *jlxWindow, text string) {
	if w == nil || w.browser == nil {
		return
	}
	b := w.browser
	tab := b.activeTab()
	if tab == nil {
		return
	}
	switch {
	case b.addrEdit:
		if b.addrFresh {
			b.addr = ""
			b.addrFresh = false
		}
		b.addr = jlxClipRunes(b.addr+text, 2048)
	case b.findEdit:
		if b.findFresh {
			tab.findQuery = ""
			b.findFresh = false
		}
		tab.findQuery = jlxClipRunes(tab.findQuery+text, 120)
		tab.findFor = ""
	case tab.field != nil:
		tab.fieldText = jlxClipRunes(tab.fieldText+text, 2048)
	}
	frameMarkDirty()
}

func jlxBrowserBackspace(w *jlxWindow) {
	if w == nil || w.browser == nil {
		return
	}
	b := w.browser
	tab := b.activeTab()
	if tab == nil {
		return
	}
	switch {
	case b.addrEdit:
		b.addrFresh = false
		b.addr = jlxDropLastRune(b.addr)
	case b.findEdit:
		b.findFresh = false
		tab.findQuery = jlxDropLastRune(tab.findQuery)
		tab.findFor = ""
	case tab.field != nil:
		tab.fieldText = jlxDropLastRune(tab.fieldText)
	}
	frameMarkDirty()
}

func jlxBrowserTyping(w *jlxWindow) string {
	if w == nil || w.browser == nil {
		return ""
	}
	b := w.browser
	tab := b.activeTab()
	if tab == nil {
		return ""
	}
	if b.addrEdit {
		return b.addr
	}
	if b.findEdit {
		return tab.findQuery
	}
	if tab.field != nil {
		if tab.field.Secret {
			return strings.Repeat("•", len([]rune(tab.fieldText)))
		}
		return tab.fieldText
	}
	return ""
}

// jlxBrowserCommitField sends a page text field from the keyboard.
func jlxBrowserCommitField(config *Config, w *jlxWindow) bool {
	if w == nil || w.browser == nil {
		return false
	}
	tab := w.browser.activeTab()
	if tab == nil || tab.field == nil {
		return false
	}
	ctrl := tab.field
	typed := tab.fieldText
	tab.field = nil
	tab.fieldText = ""
	ctrl.Value = typed
	if tab.doc != nil {
		tab.doc.invalidateFormState()
	}
	tab.layout = nil
	jlxBrowserCloseKeyboard()
	if strings.EqualFold(ctrl.Form.Method, http.MethodPost) {
		jlxNotice("Field filled. Press the form's button to send it.", false)
	} else if strings.TrimSpace(typed) != "" {
		jlxBrowserSubmitForm(config, w, tab, ctrl, typed, false)
	}
	frameMarkDirty()
	return true
}

func jlxBrowserEnter(w *jlxWindow, config *Config) {
	if w == nil || w.browser == nil {
		return
	}
	b := w.browser
	tab := b.activeTab()
	if tab == nil {
		return
	}
	switch {
	case b.addrEdit:
		address := strings.TrimSpace(b.addr)
		b.addrEdit = false
		b.addrFresh = false
		if address == "" {
			return
		}
		jlxBrowserCloseKeyboard()
		jlxBrowserLoadURL(config, w, tab, address, "push", false)
	case b.findEdit:
		jlxBrowserFindNext(w, 1)
	case tab.field != nil:
		jlxBrowserCommitField(config, w)
	}
	frameMarkDirty()
}

// jlxBrowserBack is B / Esc inside the Browser: close a panel, stop a load,
// or go back a page in the tab.
func jlxBrowserBack(w *jlxWindow, config *Config) bool {
	if w == nil || w.browser == nil {
		return false
	}
	b := w.browser
	if b.panel != "" {
		b.panel = ""
		jlxBrowserEndEdit(b)
		PlayBackSound()
		return true
	}
	if b.addrEdit || b.findEdit {
		jlxBrowserEndEdit(b)
		PlayBackSound()
		return true
	}
	tab := b.activeTab()
	if tab == nil {
		return false
	}
	if tab.field != nil {
		tab.field = nil
		tab.fieldText = ""
		PlayBackSound()
		return true
	}
	if tab.loading {
		jlxBrowserStopLoad(tab)
		jlxNotice("Loading stopped", false)
		return true
	}
	if tab.histIdx > 0 {
		jlxBrowserHistoryStep(config, w, -1)
		return true
	}
	return false
}

func jlxBrowserScroll(w *jlxWindow, rows int32) {
	if w == nil || w.browser == nil {
		return
	}
	b := w.browser
	if b.panel == "history" || b.panel == "bookmarks" || b.panel == "downloads" {
		b.panelTop += int(rows)
		if b.panelTop < 0 {
			b.panelTop = 0
		}
		frameMarkDirty()
		return
	}
	tab := b.activeTab()
	if tab == nil {
		return
	}
	tab.scroll += rows
	jlxBrowserClampScroll(tab)
	frameMarkDirty()
}

func jlxBrowserPage(w *jlxWindow, dir int) {
	tab := w.browserActive()
	if tab == nil || w == nil || w.browser == nil {
		return
	}
	b := w.browser
	if b.panel == "history" || b.panel == "bookmarks" || b.panel == "downloads" {
		step := w.rows - 1
		if step < 1 {
			step = 1
		}
		jlxBrowserScroll(w, int32(dir*step))
		return
	}
	visible := w.rows
	if visible < 2 {
		visible = 6
	}
	jlxBrowserScroll(w, int32(dir*(visible-1)))
}

func (w *jlxWindow) browserActive() *jlxBrowserTab {
	if w == nil || w.browser == nil {
		return nil
	}
	return w.browser.activeTab()
}

func jlxBrowserKey(w *jlxWindow, e *sdl.KeyboardEvent, config *Config) bool {
	if w == nil || w.browser == nil || e == nil || e.Type != sdl.KEYDOWN {
		return false
	}
	sym := e.Keysym.Sym
	ctrl := e.Keysym.Mod&sdl.KMOD_CTRL != 0
	alt := e.Keysym.Mod&sdl.KMOD_ALT != 0
	shift := e.Keysym.Mod&sdl.KMOD_SHIFT != 0
	b := w.browser
	tab := b.activeTab()
	if ctrl || alt {
		switch {
		case ctrl && sym == sdl.K_l:
			jlxBrowserFocusAddress(w)
			return true
		case ctrl && sym == sdl.K_t:
			jlxBrowserNewTab(config, w, brwHomeURL(config))
			jlxBrowserFocusAddress(w)
			return true
		case ctrl && sym == sdl.K_w:
			jlxBrowserCloseTab(config, w, b.active)
			return true
		case ctrl && sym == sdl.K_r || sym == sdl.K_F5:
			jlxBrowserReload(config, w)
			return true
		case ctrl && sym == sdl.K_f:
			jlxBrowserOpenFind(w)
			return true
		case ctrl && sym == sdl.K_d:
			jlxBrowserToggleBookmark(config, w)
			return true
		case ctrl && sym == sdl.K_h:
			jlxBrowserTogglePanel(w, "history")
			return true
		case ctrl && sym == sdl.K_j:
			jlxBrowserTogglePanel(w, "downloads")
			return true
		case ctrl && sym == sdl.K_TAB:
			if shift {
				jlxBrowserCycleTab(w, -1)
			} else {
				jlxBrowserCycleTab(w, 1)
			}
			return true
		case ctrl && (sym == sdl.K_EQUALS || sym == sdl.K_PLUS || sym == sdl.K_KP_PLUS):
			jlxBrowserZoomBy(config, 1)
			return true
		case ctrl && (sym == sdl.K_MINUS || sym == sdl.K_KP_MINUS):
			jlxBrowserZoomBy(config, -1)
			return true
		case ctrl && (sym == sdl.K_0 || sym == sdl.K_KP_0):
			jlxBrowserZoomBy(config, 0)
			return true
		case alt && sym == sdl.K_LEFT:
			jlxBrowserHistoryStep(config, w, -1)
			return true
		case alt && sym == sdl.K_RIGHT:
			jlxBrowserHistoryStep(config, w, 1)
			return true
		}
	}
	switch sym {
	case sdl.K_BACKSPACE:
		jlxBrowserBackspace(w)
		return true
	case sdl.K_RETURN, sdl.K_KP_ENTER:
		jlxBrowserEnter(w, config)
		return true
	case sdl.K_F5:
		jlxBrowserReload(config, w)
		return true
	case sdl.K_F3:
		if tab != nil && strings.TrimSpace(tab.findQuery) != "" {
			jlxBrowserOpenFind(w)
		}
		return true
	case sdl.K_PAGEUP:
		if tab != nil && (b.addrEdit || b.findEdit || tab.field != nil) {
			return false
		}
		jlxBrowserScroll(w, -6)
		return true
	case sdl.K_PAGEDOWN:
		if tab != nil && (b.addrEdit || b.findEdit || tab.field != nil) {
			return false
		}
		jlxBrowserScroll(w, 6)
		return true
	}
	return false
}

func jlxBrowserPad(w *jlxWindow, button uint8, config *Config) bool {
	if w == nil || w.browser == nil {
		return false
	}
	tab := w.browser.activeTab()
	b := w.browser
	editing := b.addrEdit || b.findEdit || (tab != nil && tab.field != nil)
	switch button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		if editing {
			return false
		}
		jlxBrowserScroll(w, -1)
		return true
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		if editing {
			return false
		}
		jlxBrowserScroll(w, 1)
		return true
	}
	return false
}

// ── Page controls ────────────────────────────────────────────────────────

func jlxBrowserControls(doc *webDocument) []*webControl {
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
			seen[ctrl] = true
			out = append(out, ctrl)
		}
	}
	return out
}

func jlxBrowserFirstField(doc *webDocument, form webForm) *webControl {
	for _, ctrl := range jlxBrowserControls(doc) {
		if ctrl.Form.ID != form.ID {
			continue
		}
		if ctrl.Kind == "text" || ctrl.Kind == "textarea" {
			return ctrl
		}
	}
	return nil
}

func jlxBrowserFormHasValue(doc *webDocument, form webForm) bool {
	for _, ctrl := range jlxBrowserControls(doc) {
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

func jlxBrowserActivateControl(config *Config, w *jlxWindow, tab *jlxBrowserTab, ctrl *webControl) {
	if config == nil || w == nil || w.browser == nil || tab == nil || ctrl == nil {
		return
	}
	b := w.browser
	b.addrEdit = false
	doc := tab.doc
	switch ctrl.Kind {
	case "select":
		if n := len(ctrl.Options); n > 1 {
			ctrl.Choice = (ctrl.Choice + 1) % n
		} else if n == 0 {
			jlxNotice("This list has no choices", false)
			return
		}
		if doc != nil {
			doc.invalidateFormState()
		}
		tab.layout = nil
		PlayActivateSound()
	case "details":
		ctrl.Checked = !ctrl.Checked
		if doc != nil {
			doc.invalidateFormState()
		}
		tab.layout = nil
		PlayActivateSound()
	case "check", "radio":
		ctrl.Checked = !ctrl.Checked
		if ctrl.Kind == "radio" && ctrl.Checked {
			for _, other := range jlxBrowserControls(doc) {
				if other != ctrl && other.Kind == "radio" && other.Form.ID == ctrl.Form.ID &&
					other.Name != "" && other.Name == ctrl.Name {
					other.Checked = false
				}
			}
		}
		if doc != nil {
			doc.invalidateFormState()
		}
		tab.layout = nil
		PlayActivateSound()
	case "file":
		jlxNotice("File upload is not available in this window.", true)
	case "submit":
		if field := jlxBrowserFirstField(doc, ctrl.Form); field != nil && !jlxBrowserFormHasValue(doc, ctrl.Form) {
			jlxBrowserActivateControl(config, w, tab, field)
			return
		}
		if !jlxBrowserSubmitForm(config, w, tab, ctrl, "", true) {
			if field := jlxBrowserFirstField(doc, ctrl.Form); field != nil {
				jlxBrowserActivateControl(config, w, tab, field)
			} else {
				jlxNotice("Fill in a field first", false)
			}
		}
	case "text", "textarea":
		tab.field = ctrl
		tab.fieldText = ctrl.Value
		w.focus = jlxWinID(w, "field")
		jlx.focusID = w.focus
		jlx.navFocus = true
		if !hintsUseKeyboard() {
			jlxKeyboardOpen("win")
		}
		PlayActivateSound()
	default:
		jlxBrowserSubmitForm(config, w, tab, ctrl, "", true)
	}
	frameMarkDirty()
}

// jlxBrowserSubmitForm collects the form's fields and sends them the way its
// method and enctype say.
func jlxBrowserSubmitForm(config *Config, w *jlxWindow, tab *jlxBrowserTab, ctrl *webControl, typed string, button bool) bool {
	if config == nil || w == nil || tab == nil || ctrl == nil {
		return false
	}
	if typed != "" {
		ctrl.Value = typed
	}
	form := ctrl.Form
	post := strings.EqualFold(form.Method, http.MethodPost)
	controls := jlxBrowserControls(tab.doc)
	hasSecret := ctrl.Secret && ctrl.Value != ""
	for _, other := range controls {
		if other.Form.ID == form.ID && other.Secret && other.Value != "" {
			hasSecret = true
		}
	}
	if hasSecret && !post {
		jlxNotice("Sign-in forms can't be sent from the reader — passwords would end up in the address", true)
		return false
	}
	values := url.Values{}
	if tab.doc != nil {
		for _, hidden := range tab.doc.FormHidden[form.ID] {
			if hidden.Name != "" {
				values.Add(hidden.Name, hidden.Value)
			}
		}
	}
	for _, other := range controls {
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
		case "select":
			if other.Choice >= 0 && other.Choice < len(other.Options) {
				v := other.Options[other.Choice]
				if other.Choice < len(other.OptionValues) && strings.TrimSpace(other.OptionValues[other.Choice]) != "" {
					v = other.OptionValues[other.Choice]
				}
				values.Set(name, v)
			}
		case "check", "radio":
			if other.Checked {
				v := strings.TrimSpace(other.Value)
				if v == "" {
					v = "on"
				}
				values.Set(name, v)
			}
		}
	}
	if button {
		if name := strings.TrimSpace(ctrl.Name); name != "" {
			values.Add(name, strings.TrimSpace(ctrl.Value))
		}
	} else if values.Get(strings.TrimSpace(ctrl.Name)) == "" && typed != "" {
		name := strings.TrimSpace(ctrl.Name)
		if name == "" {
			name = strings.TrimSpace(form.Field)
		}
		if name == "" {
			name = "q"
		}
		values.Set(name, typed)
	}
	if len(values) == 0 {
		jlxNotice("Fill in a field first", false)
		return false
	}
	base := tab.url
	if tab.doc != nil && strings.TrimSpace(tab.doc.URL) != "" {
		base = tab.doc.URL
	}
	nav, err := browserFormNavigation(form, base, values)
	if err != nil {
		jlxNotice("This form cannot be sent here", true)
		return false
	}
	nav.Fresh = true
	jlxBrowserLoadNav(config, w, tab, nav, "push")
	return true
}

func jlxBrowserFollowHit(config *Config, w *jlxWindow, tab *jlxBrowserTab, hit webLinkHit) {
	if config == nil || w == nil || w.browser == nil || tab == nil || tab.closed {
		return
	}
	b := w.browser
	b.addrEdit = false
	b.addrFresh = false
	if hit.Control != nil {
		jlxBrowserActivateControl(config, w, tab, hit.Control)
		return
	}
	base := tab.url
	if tab.doc != nil && strings.TrimSpace(tab.doc.URL) != "" {
		base = tab.doc.URL
	}
	target, ok := browserResolveLink(base, hit.Href)
	if !ok {
		jlxNotice("That link cannot be opened here", true)
		return
	}
	if hit.Video {
		if !IsOnline() {
			jlxNotice("You're offline — videos need an internet connection", true)
			return
		}
		if !brwOpenYouTubeLink(config, target, hit.Text) {
			playSmartURL(config, target)
		}
		return
	}
	if tab.doc != nil {
		if name, marked := tab.doc.DownloadLinks[hit.Href]; marked {
			browserStartDownload(target, name)
			jlxNotice("Download started", false)
			return
		}
	}
	if browserLooksLikeDownload(target) {
		browserStartDownload(target, "")
		jlxNotice("Download started", false)
		return
	}
	jlxBrowserLoadURL(config, w, tab, target, "push", false)
}

// ── Drawing ──────────────────────────────────────────────────────────────

func jlxBrowserElement() Element {
	// The reader's styled document resolves fonts and the body size from
	// the element's font name; "body" is the desktop's reading face.
	return Element{Font: "body"}
}

func jlxDrawBrowser(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	m := jlxM()
	if w.browser == nil {
		w.browser = &jlxBrowser{}
	}
	b := w.browser
	if len(b.tabs) == 0 {
		jlxBrowserNewTab(config, w, brwHomeURL(config))
	}
	tab := b.activeTab()
	if tab == nil {
		return
	}
	// Window title follows the tab.
	title := tab.title
	if title == "" {
		title = "Browser"
	}
	if tab.loading && tab.doc == nil {
		title = "Loading…"
	}
	w.title = title
	w.icon = "browser"

	pad := m.pad
	if m.compact {
		pad = m.gap
	}
	gap := m.gap
	bgap := jlxS(4)
	if bgap > gap {
		bgap = gap
	}
	avail := body.W - 2*pad

	// ── Tab strip ──────────────────────────────────────────────────────
	tabH := m.btnH
	if tabH > jlxS(36) {
		tabH = jlxS(36)
	}
	if tabH < jlxS(24) {
		tabH = jlxS(24)
	}
	tabY := body.Y + pad
	addW := tabH
	addX := body.X + body.W - pad - addW
	tabsArea := avail - addW - gap
	if tabsArea < 1 {
		tabsArea = 1
	}
	n := len(b.tabs)
	tabW := jlxS(180)
	if n > 0 {
		tabW = tabsArea/int32(n) - bgap
	}
	if tabW > jlxS(210) {
		tabW = jlxS(210)
	}
	if tabW < jlxS(84) {
		tabW = jlxS(84)
	}
	firstTab := 0
	shown := n
	if n > 0 {
		per := tabW + bgap
		if per*int32(n) > tabsArea {
			shown = int(tabsArea / per)
			if shown < 1 {
				shown = 1
			}
			firstTab = b.active - shown/2
			if firstTab < 0 {
				firstTab = 0
			}
			if firstTab+shown > n {
				firstTab = n - shown
			}
		}
	}
	for i := firstTab; i < firstTab+shown && i < n; i++ {
		t := b.tabs[i]
		rect := sdl.Rect{X: body.X + pad + int32(i-firstTab)*(tabW+bgap), Y: tabY, W: tabW, H: tabH}
		activeTab := i == b.active
		fill := L.surface2
		border := sdl.Color{}
		if activeTab {
			fill = jlxMix(L.raised, L.accent2, 0.10)
			border = jlxMix(L.border, L.accent2, 0.45)
		}
		id := jlxWinID(w, fmt.Sprintf("tab:%d", i))
		if jlx.focusID == id {
			border = L.accent
		}
		jlxPanel(r, rect, tabH/2, fill, border)
		closeW := tabH - jlxS(8)
		if closeW < jlxS(16) {
			closeW = jlxS(16)
		}
		titleText := t.title
		if titleText == "" {
			titleText = "New Tab"
		}
		if t.loading && t.doc == nil {
			titleText = "Loading…"
		}
		ink := L.muted
		if activeTab {
			ink = L.ink
		}
		room := rect.W - 2*jlxS(8) - closeW
		if room < 0 {
			room = 0
		}
		jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", titleText, room), ink,
			rect.X+jlxS(10), jlxMidY(rect.Y, rect.H, "caption"))
		closeRect := sdl.Rect{X: rect.X + rect.W - closeW - jlxS(2), Y: rect.Y + (rect.H-closeW)/2, W: closeW, H: closeW}
		iconDraw(r, "close", sdl.Rect{X: closeRect.X + closeW/4, Y: closeRect.Y + closeW/4, W: closeW / 2, H: closeW / 2}, L.muted)
		idx := i
		jlxAddHit(id, rect, true, func(*Config) { jlxBrowserSwitchTab(w, idx) })
		closeID := jlxWinID(w, fmt.Sprintf("tabclose:%d", i))
		if jlx.focusID == closeID {
			fillRoundedRect(r, closeRect.X, closeRect.Y, closeRect.W, closeRect.H, closeW/2, jlxMix(L.surface2, L.accent, 0.25))
		}
		jlxAddHit(closeID, closeRect, true, func(c *Config) { jlxBrowserCloseTab(c, w, idx) })
	}
	// New-tab "+" button.
	addRect := sdl.Rect{X: addX, Y: tabY, W: addW, H: tabH}
	addID := jlxWinID(w, "newtab")
	addBorder := sdl.Color{}
	if jlx.focusID == addID {
		addBorder = L.accent
	}
	jlxPanel(r, addRect, tabH/2, L.surface2, addBorder)
	addIcon := m.icon * 3 / 4
	iconDraw(r, "plus", sdl.Rect{X: addRect.X + (addRect.W-addIcon)/2, Y: addRect.Y + (addRect.H-addIcon)/2, W: addIcon, H: addIcon}, L.ink)
	jlxAddHit(addID, addRect, true, func(c *Config) {
		jlxBrowserNewTab(c, w, brwHomeURL(c))
		jlxBrowserFocusAddress(w)
	})

	// ── Toolbar ────────────────────────────────────────────────────────
	toolY := tabY + tabH + gap
	fieldH := m.fieldH
	if fieldH > jlxS(42) {
		fieldH = jlxS(42)
	}
	btn := fieldH

	type toolDef struct {
		id     string
		icon   string
		active bool
		act    func(*Config)
	}
	navDefs := []toolDef{
		{id: "back", icon: "back", act: func(c *Config) { jlxBrowserHistoryStep(c, w, -1) }},
		{id: "forward", icon: "forward", act: func(c *Config) { jlxBrowserHistoryStep(c, w, 1) }},
	}
	if tab.loading {
		navDefs = append(navDefs, toolDef{id: "reload", icon: "close", act: func(*Config) {
			jlxBrowserStopLoad(tab)
			frameMarkDirty()
		}})
	} else {
		navDefs = append(navDefs, toolDef{id: "reload", icon: "refresh", act: func(c *Config) { jlxBrowserReload(c, w) }})
	}
	navDefs = append(navDefs, toolDef{id: "home", icon: "home", act: func(c *Config) { jlxBrowserHome(c, w) }})

	bookmarked := tab.url != "" && browserBookmarkHas(tab.url)
	rightDefs := []toolDef{
		{id: "star", icon: "star", active: bookmarked, act: func(c *Config) { jlxBrowserToggleBookmark(c, w) }},
		{id: "history", icon: "clock", active: b.panel == "history", act: func(*Config) { jlxBrowserTogglePanel(w, "history") }},
		{id: "downloads", icon: "download", active: b.panel == "downloads", act: func(*Config) { jlxBrowserTogglePanel(w, "downloads") }},
		{id: "find", icon: "search", active: b.panel == "find", act: func(*Config) { jlxBrowserOpenFind(w) }},
	}
	if avail >= jlxS(620) {
		rightDefs = append(rightDefs, toolDef{id: "bookmarks", icon: "list", active: b.panel == "bookmarks", act: func(*Config) { jlxBrowserTogglePanel(w, "bookmarks") }})
	}
	needAddr := jlxS(96)
	for len(rightDefs) > 1 {
		count := int32(len(navDefs) + len(rightDefs))
		if avail-count*btn-(count+1)*bgap >= needAddr {
			break
		}
		rightDefs = rightDefs[:len(rightDefs)-1]
	}
	for len(navDefs) > 3 {
		count := int32(len(navDefs) + len(rightDefs))
		if avail-count*btn-(count+1)*bgap >= needAddr {
			break
		}
		navDefs = navDefs[:len(navDefs)-1]
	}
	drawTool := func(def toolDef, rect sdl.Rect, enabled bool) {
		id := jlxWinID(w, def.id)
		fill := L.surface2
		border := sdl.Color{}
		if def.active {
			fill = jlxMix(L.surface2, L.accent2, 0.20)
			border = L.accent2
		}
		if jlx.focusID == id {
			border = L.accent
			fill = jlxMix(fill, L.accent, 0.10)
		}
		jlxPanel(r, rect, m.radius, fill, border)
		ink := L.ink
		if !enabled {
			ink = L.muted
			ink.A = 140
		}
		is := rect.W * 5 / 10
		if is > m.icon+2 {
			is = m.icon + 2
		}
		iconDraw(r, def.icon, sdl.Rect{X: rect.X + (rect.W-is)/2, Y: rect.Y + (rect.H-is)/2, W: is, H: is}, ink)
		if enabled {
			act := def.act
			jlxAddHit(id, rect, true, act)
		} else {
			jlxAddHit(id, rect, false, nil)
		}
	}

	x := body.X + pad
	for _, def := range navDefs {
		enabled := true
		switch def.id {
		case "back":
			enabled = tab.histIdx > 0
		case "forward":
			enabled = tab.histIdx >= 0 && tab.histIdx+1 < len(tab.hist)
		}
		rect := sdl.Rect{X: x, Y: toolY, W: btn, H: btn}
		drawTool(def, rect, enabled)
		x += btn + bgap
	}
	rightW := int32(len(rightDefs)) * (btn + bgap)
	addrX := x
	addrW := body.X + body.W - pad - rightW - gap - addrX
	if addrW < jlxS(50) {
		addrW = jlxS(50)
	}
	urlID := jlxWinID(w, "url")
	urlBorder := L.border
	if jlx.focusID == urlID || b.addrEdit {
		urlBorder = L.accent
	}
	addrRect := sdl.Rect{X: addrX, Y: toolY + (fieldH-btn)/2, W: addrW, H: btn}
	jlxPanel(r, addrRect, btn/2, jlxMix(L.surface2, L.surface, 0.35), urlBorder)
	lockIcon := "globe"
	if strings.HasPrefix(tab.url, "https://") {
		lockIcon = "lock"
	}
	padIcon := m.icon * 8 / 10
	iconX := addrRect.X + jlxS(9)
	iconDraw(r, lockIcon, sdl.Rect{X: iconX, Y: addrRect.Y + (addrRect.H-padIcon)/2, W: padIcon, H: padIcon}, L.muted)
	tx := iconX + padIcon + jlxS(6)
	display := tab.url
	placeholder := false
	if b.addrEdit {
		display = b.addr
	}
	if display == "" {
		display = "Search or enter address"
		placeholder = true
	}
	ink := L.ink
	if placeholder {
		ink = L.muted
	}
	clearW := int32(0)
	if b.addrEdit && b.addr != "" || !b.addrEdit && display != "" && !placeholder {
		clearW = btn * 2 / 3
	}
	room := addrRect.X + addrRect.W - jlxS(8) - clearW - tx
	if room < 0 {
		room = 0
	}
	shownText := jlxTailRaw(config, "body", display, room)
	if b.addrEdit && b.addrFresh && room > 0 {
		// Fresh focus selects the address: show the hint that typing replaces it.
	}
	tw := jlxTextWidthRaw(config, "body", shownText)
	jlxTextRaw(r, config, "body", shownText, ink, tx, jlxMidY(addrRect.Y, addrRect.H, "body"))
	if b.addrEdit {
		caretX := tx + tw + jlxS(1)
		if caretX > addrRect.X+addrRect.W-jlxS(6) {
			caretX = addrRect.X + addrRect.W - jlxS(6)
		}
		jlxSetColor(r, L.accent)
		_ = r.FillRect(&sdl.Rect{X: caretX, Y: addrRect.Y + jlxS(8), W: jlxS(2), H: addrRect.H - 2*jlxS(8)})
	}
	jlxAddHit(urlID, addrRect, true, func(*Config) { jlxBrowserFocusAddress(w) })
	if clearW > 0 && !placeholder {
		clearRect := sdl.Rect{X: addrRect.X + addrRect.W - clearW - jlxS(2), Y: addrRect.Y + (addrRect.H-clearW)/2, W: clearW, H: clearW}
		iconDraw(r, "close", sdl.Rect{X: clearRect.X + clearW/4, Y: clearRect.Y + clearW/4, W: clearW / 2, H: clearW / 2}, L.muted)
		jlxAddHit(jlxWinID(w, "urlclear"), clearRect, true, func(*Config) {
			b.addrEdit = true
			b.addr = ""
			b.addrFresh = false
			w.focus = urlID
			jlx.focusID = urlID
		})
	}
	rx := body.X + body.W - pad - rightW + bgap
	for _, def := range rightDefs {
		rect := sdl.Rect{X: rx, Y: toolY, W: btn, H: btn}
		drawTool(def, rect, true)
		rx += btn + bgap
	}

	// ── Page area ──────────────────────────────────────────────────────
	contentTop := toolY + fieldH + gap
	pageRect := sdl.Rect{X: body.X + pad, Y: contentTop, W: body.W - 2*pad, H: body.Y + body.H - pad - contentTop}
	if pageRect.H < jlxS(40) {
		pageRect.H = jlxS(40)
	}
	w.rows = 0
	if tab.doc == nil && tab.loading {
		// Loading card.
		jlxPanel(r, pageRect, m.radius, jlxMix(L.surface, L.raised, 0.35), L.border)
		title := uiT("Loading…")
		jlxCenterText(r, config, "heading", title, L.ink, pageRect.X+pageRect.W/2, pageRect.Y+pageRect.H/2-m.lineH[jlxRoleHeading])
		jlxCenterText(r, config, "caption", jlxTruncate(config, "caption", tab.url, pageRect.W-2*pad), L.muted,
			pageRect.X+pageRect.W/2, pageRect.Y+pageRect.H/2+jlxS(4))
		brwDrawLoadProgress(r, sdl.Rect{X: pageRect.X + jlxS(16), Y: pageRect.Y + jlxS(12), W: pageRect.W - jlxS(32), H: jlxS(4)}, L.accent)
	} else if tab.fail != nil {
		// Failure / offline card.
		jlxPanel(r, pageRect, m.radius, jlxMix(L.surface, L.raised, 0.35), L.border)
		f := tab.fail
		cardW := pageRect.W - 4*pad
		if cardW > jlxS(520) {
			cardW = jlxS(520)
		}
		if cardW < 40 {
			cardW = pageRect.W - 2*pad
		}
		cx := pageRect.X + (pageRect.W-cardW)/2
		iconSize := jlxS(40)
		iconDraw(r, "globe", sdl.Rect{X: cx, Y: pageRect.Y + pad + jlxS(8), W: iconSize, H: iconSize}, L.muted)
		ty := pageRect.Y + pad + jlxS(12) + iconSize
		title := f.Title
		if title == "" {
			title = uiT("This page could not be shown")
		}
		ty = jlxWrappedText(r, config, "heading", title, L.ink, cx, ty, cardW, 2) + jlxS(2)
		if strings.TrimSpace(f.Detail) != "" {
			ty = jlxWrappedText(r, config, "body", f.Detail, L.muted, cx, ty, cardW, 4) + gap
		}
		btnW := jlxWinButtonW(config, "Try again")
		btnY := ty
		if btnY+m.btnH > pageRect.Y+pageRect.H-jlxS(6) {
			btnY = pageRect.Y + pageRect.H - m.btnH - jlxS(8)
		}
		if btnY < ty {
			btnY = ty
		}
		jlxWinButton(r, config, L, jlxWinID(w, "retry"), sdl.Rect{X: cx, Y: btnY, W: btnW, H: m.btnH}, "Try again", true, func(c *Config) {
			jlxBrowserLoadURL(c, w, tab, tab.url, "", true)
		})
		homeW := jlxWinButtonW(config, "Home")
		if cx+btnW+gap+homeW <= cx+cardW {
			jlxWinButton(r, config, L, jlxWinID(w, "failhome"), sdl.Rect{X: cx + btnW + gap, Y: btnY, W: homeW, H: m.btnH}, "Home", false, func(c *Config) {
				jlxBrowserHome(c, w)
			})
		}
	} else if tab.doc == nil {
		jlxDrawBrowserStart(r, config, L, w, tab, pageRect)
	} else {
		layout := tab.doc.layoutFor(config, jlxBrowserElement(), pageRect.W)
		tab.layout = layout
		if layout != nil && layout.RowH > 0 {
			visible := int(pageRect.H / layout.RowH)
			if visible < 1 {
				visible = 1
			}
			w.rows = visible
			tab.maxScroll = int32(len(layout.Rows) - visible)
			if tab.maxScroll < 0 {
				tab.maxScroll = 0
			}
			jlxBrowserClampScroll(tab)
			// In-page find: match rows for the current query and layout.
			if strings.TrimSpace(tab.findQuery) != "" {
				key := jlxBrowserFindKey(tab)
				if tab.findFor != key {
					prev := tab.findIdx
					tab.findRows = browserFindScan(layout, tab.findQuery)
					tab.findFor = key
					if len(tab.findRows) == 0 {
						tab.findIdx = -1
					} else if prev < 0 || prev >= len(tab.findRows) {
						tab.findIdx = 0
					}
				}
			} else {
				tab.findRows = nil
				tab.findIdx = -1
				tab.findFor = ""
			}
			// Paper, then the document itself.
			jlxPanel(r, pageRect, m.radius, tab.doc.Paper, sdl.Color{})
			drawWebDocument(r, config, tab.doc, layout, pageRect, int(tab.scroll))
			// Find highlights: translucent bands over matched rows, stronger
			// on the current match.
			scrollPx := tab.scroll * layout.RowH
			for i, row := range tab.findRows {
				if row < 0 || row >= len(layout.Rows) {
					continue
				}
				y := pageRect.Y + layout.Rows[row].Y - scrollPx - 2
				band := sdl.Rect{X: pageRect.X, Y: y, W: pageRect.W, H: layout.RowH + 4}
				if cut, ok := band.Intersect(&pageRect); ok {
					c := sdl.Color{R: 255, G: 214, B: 70, A: 70}
					if i == tab.findIdx {
						c = sdl.Color{R: 255, G: 190, B: 40, A: 130}
					}
					jlxSetColor(r, c)
					_ = r.FillRect(&cut)
				}
			}
			// Clickable links and controls, after the page is painted so the
			// visible scroll position is the same one the hits use.
			jlxBrowserAddLinkHits(w, tab, layout, pageRect)
			if tab.loading {
				brwDrawLoadProgress(r, sdl.Rect{X: pageRect.X, Y: pageRect.Y, W: pageRect.W, H: jlxS(4)}, L.accent)
			}
			if tab.doc != nil && tab.fail == nil {
				jlxPanel(r, pageRect, m.radius, sdl.Color{A: 0}, L.border)
			}
		}
	}

	// ── Panels (drawn over the page, hits added last) ──────────────────
	if b.panel == "find" {
		jlxDrawBrowserFindBar(r, config, L, w, tab, pageRect)
	} else if b.panel != "" {
		jlxDrawBrowserPanel(r, config, L, w, tab, pageRect)
	}
}

func jlxBrowserAddLinkHits(w *jlxWindow, tab *jlxBrowserTab, layout *webLayout, pageRect sdl.Rect) {
	if layout == nil || layout.RowH <= 0 {
		return
	}
	scrollPx := tab.scroll * layout.RowH
	for i, hit := range layout.Links {
		var rect sdl.Rect
		if r, ok := webPinnedHitRect(layout, hit, pageRect); ok {
			rect = r
		} else if hit.Box.W > 0 && hit.Box.H > 0 {
			rect = sdl.Rect{X: pageRect.X + hit.Box.X, Y: pageRect.Y + hit.Box.Y - scrollPx, W: hit.Box.W, H: hit.Box.H}
		} else {
			if hit.Row < 0 || hit.Row >= len(layout.Rows) {
				continue
			}
			rect = sdl.Rect{
				X: pageRect.X + hit.X - 4,
				Y: pageRect.Y + layout.Rows[hit.Row].Y - scrollPx - 2,
				W: hit.W + 8,
				H: layout.RowH + 4,
			}
		}
		if rect.W <= 0 || rect.H <= 0 {
			continue
		}
		cut, ok := rect.Intersect(&pageRect)
		if !ok {
			continue
		}
		link := hit
		index := i
		jlxAddHit(jlxWinID(w, fmt.Sprintf("link:%d", index)), cut, false, func(c *Config) {
			if tab.closed || w.browser == nil || w.browser.activeTab() != tab {
				return
			}
			jlxBrowserFollowHit(c, w, tab, link)
		})
	}
}

func jlxDrawBrowserStart(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, tab *jlxBrowserTab, pageRect sdl.Rect) {
	m := jlxM()
	pad := m.pad
	if m.compact {
		pad = m.gap
	}
	jlxPanel(r, pageRect, m.radius, jlxMix(L.surface, L.raised, 0.35), L.border)
	inner := sdl.Rect{X: pageRect.X + pad, Y: pageRect.Y + pad, W: pageRect.W - 2*pad, H: pageRect.H - 2*pad}
	big := jlxS(34)
	iconDraw(r, "browser", sdl.Rect{X: inner.X, Y: inner.Y, W: big, H: big}, L.accent)
	tx := inner.X + big + m.gap
	jlxText(r, config, "heading", "JukaLinux Browser", L.ink, tx, inner.Y)
	jlxText(r, config, "caption", jlxTruncate(config, "caption", "Type an address above, or pick a page below.", inner.X+inner.W-tx), L.muted, tx, inner.Y+big-jlxS(8))
	top := inner.Y + big + m.gap
	// Search / address shortcut.
	searchH := m.fieldH
	search := sdl.Rect{X: inner.X, Y: top, W: inner.W, H: searchH}
	searchID := jlxWinID(w, "startsearch")
	border := L.border
	if jlx.focusID == searchID {
		border = L.accent
	}
	jlxPanel(r, search, searchH/2, jlxMix(L.surface2, L.surface, 0.35), border)
	si := m.icon * 8 / 10
	iconDraw(r, "search", sdl.Rect{X: search.X + jlxS(12), Y: search.Y + (search.H-si)/2, W: si, H: si}, L.muted)
	jlxTextRaw(r, config, "body", "Search or enter address", L.muted, search.X+jlxS(12)+si+jlxS(8), jlxMidY(search.Y, search.H, "body"))
	jlxAddHit(searchID, search, true, func(*Config) { jlxBrowserFocusAddress(w) })
	top += searchH + m.gap
	if top > inner.Y+inner.H-jlxS(8) {
		return
	}

	// Bookmarks first, then recent history.
	marks := browserBookmarksList()
	if len(marks) > 0 {
		jlxText(r, config, "label", "Bookmarks", L.muted, inner.X, top)
		top += m.lineH[jlxRoleLabel] + jlxS(2)
		rowH := m.rowH
		shown := 0
		for i, mark := range marks {
			if shown >= 4 || top+rowH > inner.Y+inner.H {
				break
			}
			rect := sdl.Rect{X: inner.X, Y: top, W: inner.W, H: rowH - jlxS(4)}
			id := jlxWinID(w, fmt.Sprintf("startmark:%d", i))
			b := L.border
			if jlx.focusID == id {
				b = L.accent
			}
			jlxPanel(r, rect, jlxS(8), L.raised, b)
			iconDraw(r, "star", sdl.Rect{X: rect.X + m.pad, Y: rect.Y + (rect.H-m.icon)/2, W: m.icon, H: m.icon}, L.accent2)
			nx := rect.X + m.pad + m.icon + m.gap
			room := rect.X + rect.W - m.pad - nx
			jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", mark.Title, room), L.ink, nx, jlxMidY(rect.Y, rect.H, "body"))
			u := mark.URL
			jlxAddHit(id, rect, true, func(c *Config) { jlxBrowserLoadURL(c, w, tab, u, "push", false) })
			top += rowH
			shown++
		}
		top += jlxS(2)
	}
	if top+m.lineH[jlxRoleLabel]+m.rowH <= inner.Y+inner.H {
		hist := browserHistoryList()
		jlxText(r, config, "label", "Recent pages", L.muted, inner.X, top)
		top += m.lineH[jlxRoleLabel] + jlxS(2)
		shown := 0
		rowH := m.rowH
		for i, u := range hist {
			if shown >= 4 || top+rowH > inner.Y+inner.H {
				break
			}
			rect := sdl.Rect{X: inner.X, Y: top, W: inner.W, H: rowH - jlxS(4)}
			id := jlxWinID(w, fmt.Sprintf("starthist:%d", i))
			b := L.border
			if jlx.focusID == id {
				b = L.accent
			}
			jlxPanel(r, rect, jlxS(8), L.raised, b)
			iconDraw(r, "clock", sdl.Rect{X: rect.X + m.pad, Y: rect.Y + (rect.H-m.icon)/2, W: m.icon, H: m.icon}, L.muted)
			nx := rect.X + m.pad + m.icon + m.gap
			room := rect.X + rect.W - m.pad - nx
			jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", u, room), L.ink, nx, jlxMidY(rect.Y, rect.H, "body"))
			link := u
			jlxAddHit(id, rect, true, func(c *Config) { jlxBrowserLoadURL(c, w, tab, link, "push", false) })
			top += rowH
			shown++
		}
	}
	if len(marks) == 0 && len(browserHistoryList()) == 0 && top+m.btnH <= inner.Y+inner.H {
		jlxText(r, config, "caption", "Bookmarks and pages you visit appear here.", L.muted, inner.X, top)
	}
}

func jlxDrawBrowserFindBar(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, tab *jlxBrowserTab, pageRect sdl.Rect) {
	m := jlxM()
	pad := m.pad
	if m.compact {
		pad = m.gap
	}
	if pageRect.W < 4*pad+jlxS(120) || pageRect.H < m.fieldH+2*pad {
		return
	}
	bar := sdl.Rect{X: pageRect.X + pad, Y: pageRect.Y + pad, W: pageRect.W - 2*pad, H: m.fieldH + pad}
	if bar.H > pageRect.H {
		bar.H = pageRect.H
	}
	jlxAddHit(jlxWinID(w, "panel:bg"), bar, false, nil)
	jlxPanel(r, bar, m.radius, L.raised, L.border)
	innerY := bar.Y + pad/2
	ph := bar.H - pad
	btn := ph
	if btn > m.btnH {
		btn = m.btnH
	}
	inner := sdl.Rect{X: bar.X + pad, Y: innerY, W: bar.W - 2*pad, H: ph}
	closeX := inner.X + inner.W - btn
	nextX := closeX - btn - jlxS(2)
	prevX := nextX - btn - jlxS(2)
	countText := ""
	if strings.TrimSpace(tab.findQuery) == "" {
		countText = ""
	} else if len(tab.findRows) == 0 {
		countText = uiT("No matches")
	} else {
		idx := tab.findIdx + 1
		if idx < 1 {
			idx = 1
		}
		countText = fmt.Sprintf("%d of %d", idx, len(tab.findRows))
	}
	countW := int32(0)
	if countText != "" {
		countW = jlxTextWidth(config, "caption", countText) + m.gap
	}
	fieldW := prevX - jlxS(4) - inner.X - countW
	if fieldW < jlxS(40) {
		fieldW = jlxS(40)
	}
	field := sdl.Rect{X: inner.X, Y: inner.Y, W: fieldW, H: ph}
	fieldID := jlxWinID(w, "find")
	fb := L.border
	if jlx.focusID == fieldID || w.browser.findEdit {
		fb = L.accent
	}
	jlxPanel(r, field, jlxS(7), L.surface2, fb)
	si := m.icon * 8 / 10
	iconDraw(r, "search", sdl.Rect{X: field.X + jlxS(8), Y: field.Y + (field.H-si)/2, W: si, H: si}, L.muted)
	tx := field.X + jlxS(8) + si + jlxS(6)
	room := field.X + field.W - jlxS(8) - tx
	query := tab.findQuery
	ink := L.ink
	if query == "" {
		query = uiT("Find on page")
		ink = L.muted
	}
	jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", query, room), ink, tx, jlxMidY(field.Y, field.H, "body"))
	jlxAddHit(fieldID, field, true, func(*Config) { jlxBrowserOpenFind(w) })
	if countText != "" {
		cx := field.X + field.W + m.gap
		jlxText(r, config, "caption", jlxTruncate(config, "caption", countText, countW), L.muted, cx, jlxMidY(inner.Y, ph, "caption"))
	}
	iconBtn := func(id, icon string, rect sdl.Rect, act func(*Config)) {
		b := sdl.Color{}
		if jlx.focusID == id {
			b = L.accent
		}
		jlxPanel(r, rect, jlxS(7), L.surface2, b)
		is := rect.W * 5 / 10
		iconDraw(r, icon, sdl.Rect{X: rect.X + (rect.W-is)/2, Y: rect.Y + (rect.H-is)/2, W: is, H: is}, L.ink)
		jlxAddHit(id, rect, true, act)
	}
	iconBtn(jlxWinID(w, "findprev"), "back", sdl.Rect{X: prevX, Y: inner.Y, W: btn, H: ph}, func(*Config) { jlxBrowserFindNext(w, -1) })
	iconBtn(jlxWinID(w, "findnext"), "forward", sdl.Rect{X: nextX, Y: inner.Y, W: btn, H: ph}, func(*Config) { jlxBrowserFindNext(w, 1) })
	iconBtn(jlxWinID(w, "findclose"), "close", sdl.Rect{X: closeX, Y: inner.Y, W: btn, H: ph}, func(*Config) {
		w.browser.panel = ""
		jlxBrowserEndEdit(w.browser)
	})
}

func jlxDrawBrowserPanel(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, tab *jlxBrowserTab, pageRect sdl.Rect) {
	m := jlxM()
	b := w.browser
	pad := m.pad
	if m.compact {
		pad = m.gap
	}
	if pageRect.W < 4*pad+jlxS(120) || pageRect.H < m.rowH+2*pad {
		return
	}
	card := sdl.Rect{X: pageRect.X + pad, Y: pageRect.Y + pad, W: pageRect.W - 2*pad, H: pageRect.H - 2*pad}
	maxH := pageRect.H * 3 / 5
	if maxH < m.rowH*2+m.btnH {
		maxH = pageRect.H - 2*pad
	}
	if card.H > maxH {
		card.H = maxH
	}
	// Block clicks on the card from reaching the page links below it.
	jlxAddHit(jlxWinID(w, "panel:bg"), card, false, nil)
	jlxPanel(r, card, m.radius, L.raised, L.border)
	headH := m.btnH + pad
	head := sdl.Rect{X: card.X + pad, Y: card.Y + pad/2, W: card.W - 2*pad, H: m.btnH}
	heading := map[string]string{"history": "History", "bookmarks": "Bookmarks", "downloads": "Downloads"}[b.panel]
	if heading == "" {
		heading = b.panel
	}
	jlxText(r, config, "label", uiT(heading), L.ink, head.X, jlxMidY(head.Y, head.H, "label"))
	closeBtn := m.btnH
	closeRect := sdl.Rect{X: head.X + head.W - closeBtn, Y: head.Y, W: closeBtn, H: closeBtn}
	cb := sdl.Color{}
	if jlx.focusID == jlxWinID(w, "panelclose") {
		cb = L.accent
	}
	jlxPanel(r, closeRect, jlxS(8), L.surface2, cb)
	iconDraw(r, "close", sdl.Rect{X: closeRect.X + closeBtn/4, Y: closeRect.Y + closeBtn/4, W: closeBtn / 2, H: closeBtn / 2}, L.ink)
	jlxAddHit(jlxWinID(w, "panelclose"), closeRect, true, func(*Config) {
		w.browser.panel = ""
		frameMarkDirty()
	})

	list := sdl.Rect{X: card.X + pad, Y: card.Y + pad + headH, W: card.W - 2*pad, H: card.H - headH - pad}
	if list.H < m.rowH {
		return
	}
	rowH := m.rowH
	drawRow := func(i int, id string, icon, title, sub string, act func(*Config), reserve int32) {
		rect := sdl.Rect{X: list.X, Y: list.Y + int32(i)*rowH, W: list.W, H: rowH - jlxS(4)}
		rb := sdl.Color{}
		if jlx.focusID == id {
			rb = L.accent
		}
		jlxPanel(r, rect, jlxS(8), L.surface2, rb)
		iconDraw(r, icon, sdl.Rect{X: rect.X + m.pad, Y: rect.Y + (rect.H-m.icon)/2, W: m.icon, H: m.icon}, L.muted)
		nx := rect.X + m.pad + m.icon + m.gap
		room := rect.X + rect.W - m.pad - reserve - nx
		lineH := m.lineH[jlxRoleBody]
		if sub != "" {
			jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", title, room), L.ink, nx, rect.Y+(rect.H-lineH-m.lineH[jlxRoleCaption])/2)
			jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", sub, room), L.muted, nx, rect.Y+(rect.H-lineH-m.lineH[jlxRoleCaption])/2+lineH)
		} else {
			jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", title, room), L.ink, nx, jlxMidY(rect.Y, rect.H, "body"))
		}
		jlxAddHit(id, rect, true, act)
	}
	visible := int(list.H / rowH)
	if visible < 1 {
		visible = 1
	}
	w.rows = visible
	switch b.panel {
	case "history":
		items := browserHistoryList()
		if b.panelTop > len(items)-visible {
			b.panelTop = len(items) - visible
		}
		if b.panelTop < 0 {
			b.panelTop = 0
		}
		if len(items) == 0 {
			jlxText(r, config, "body", uiT("No history yet"), L.muted, list.X+m.pad, list.Y+m.pad)
			return
		}
		for i := b.panelTop; i < len(items) && i < b.panelTop+visible; i++ {
			u := items[i]
			link := u
			drawRow(i-b.panelTop, jlxWinID(w, fmt.Sprintf("panelrow:%d", i)), "clock", u, "", func(c *Config) {
				b.panel = ""
				jlxBrowserLoadURL(c, w, tab, link, "push", false)
			}, 0)
		}
		if len(items) > visible {
			jlxScrollMark(r, L, list, b.panelTop, visible, len(items))
		}
	case "bookmarks":
		items := browserBookmarksList()
		if b.panelTop > len(items)-visible {
			b.panelTop = len(items) - visible
		}
		if b.panelTop < 0 {
			b.panelTop = 0
		}
		if len(items) == 0 {
			jlxText(r, config, "body", uiT("No bookmarks yet"), L.muted, list.X+m.pad, list.Y+m.pad)
			jlxText(r, config, "caption", uiT("Press the star in the toolbar to save this page."), L.muted, list.X+m.pad, list.Y+m.pad+m.lineH[jlxRoleBody]+jlxS(4))
			return
		}
		bmReserve := m.btnH - jlxS(6)
		for i := b.panelTop; i < len(items) && i < b.panelTop+visible; i++ {
			mark := items[i]
			link := mark.URL
			drawRow(i-b.panelTop, jlxWinID(w, fmt.Sprintf("panelrow:%d", i)), "star", mark.Title, mark.URL, func(c *Config) {
				b.panel = ""
				jlxBrowserLoadURL(c, w, tab, link, "push", false)
			}, bmReserve)
		}
		// Remove buttons carry their own id; re-add with the URL captured.
		for i := b.panelTop; i < len(items) && i < b.panelTop+visible; i++ {
			row := i - b.panelTop
			mark := items[i]
			rect := sdl.Rect{X: list.X, Y: list.Y + int32(row)*rowH, W: list.W, H: rowH - jlxS(4)}
			removeW := m.btnH - jlxS(6)
			rr := sdl.Rect{X: rect.X + rect.W - removeW - jlxS(2), Y: rect.Y + (rect.H-removeW)/2, W: removeW, H: removeW}
			link := mark.URL
			jlxAddHit(jlxWinID(w, fmt.Sprintf("bmremove:%d", row)), rr, true, func(*Config) {
				browserBookmarkRemove(link)
				frameMarkDirty()
			})
		}
		if len(items) > visible {
			jlxScrollMark(r, L, list, b.panelTop, visible, len(items))
		}
	case "downloads":
		items := browserDownloadsSnapshot()
		if b.panelTop > len(items)-visible {
			b.panelTop = len(items) - visible
		}
		if b.panelTop < 0 {
			b.panelTop = 0
		}
		if len(items) == 0 {
			jlxText(r, config, "body", uiT("No downloads yet"), L.muted, list.X+m.pad, list.Y+m.pad)
			jlxText(r, config, "caption", uiT("Files saved from the web appear here."), L.muted, list.X+m.pad, list.Y+m.pad+m.lineH[jlxRoleBody]+jlxS(4))
			return
		}
		for i := b.panelTop; i < len(items) && i < b.panelTop+visible; i++ {
			it := items[i]
			name := strings.TrimSpace(it.Title)
			if name == "" {
				name = it.URL
			}
			status := "Queued"
			switch it.Status {
			case downloadActive:
				status = "Downloading"
				if it.Total > 0 {
					status = fmt.Sprintf("Downloading %d%%", int(it.Done*100/it.Total))
				}
			case downloadDone:
				status = "Saved"
				if it.Path != "" {
					status += " · " + filepath.Base(it.Path)
				}
			case downloadFailed:
				status = "Failed"
				if it.Err != "" {
					status += " · " + it.Err
				}
			}
			path := it.Path
			statusCopy := it.Status
			drawRow(i-b.panelTop, jlxWinID(w, fmt.Sprintf("panelrow:%d", i)), "download", name, status, func(c *Config) {
				if statusCopy == downloadDone && path != "" {
					jlxOpenFiles(c, filepath.Dir(path))
				} else {
					jlxNotice("Download is still running — it saves to Downloads when done.", false)
				}
			}, 0)
		}
		if len(items) > visible {
			jlxScrollMark(r, L, list, b.panelTop, visible, len(items))
		}
	}
}

// jlxBrowserMenuItems is the Browser window's X / right-click menu.
func jlxBrowserMenuItems(w *jlxWindow) []jlxMenuItem {
	if w == nil || w.browser == nil {
		return nil
	}
	tab := w.browser.activeTab()
	bookmarked := tab != nil && tab.url != "" && browserBookmarkHas(tab.url)
	items := []jlxMenuItem{
		{label: "New tab", icon: "plus", act: func(c *Config) {
			jlxBrowserNewTab(c, w, brwHomeURL(c))
			jlxBrowserFocusAddress(w)
		}},
		{label: "Close tab", icon: "close", act: func(c *Config) { jlxBrowserCloseTab(c, w, w.browser.active) }},
		{label: "Reload", icon: "refresh", act: func(c *Config) { jlxBrowserReload(c, w) }},
		{label: "Home", icon: "home", act: func(c *Config) { jlxBrowserHome(c, w) }},
		{label: "Back", icon: "back", act: func(c *Config) { jlxBrowserHistoryStep(c, w, -1) }},
		{label: "Forward", icon: "forward", act: func(c *Config) { jlxBrowserHistoryStep(c, w, 1) }},
		{label: "Find in page", icon: "search", act: func(*Config) { jlxBrowserOpenFind(w) }},
		{label: "History", icon: "clock", act: func(*Config) { jlxBrowserTogglePanel(w, "history") }},
		{label: "Bookmarks", icon: "list", act: func(*Config) { jlxBrowserTogglePanel(w, "bookmarks") }},
		{label: "Downloads", icon: "download", act: func(*Config) { jlxBrowserTogglePanel(w, "downloads") }},
	}
	if bookmarked {
		items = append(items, jlxMenuItem{label: "Remove bookmark", icon: "star", act: func(c *Config) { jlxBrowserToggleBookmark(c, w) }})
	} else {
		items = append(items, jlxMenuItem{label: "Add bookmark", icon: "star", act: func(c *Config) { jlxBrowserToggleBookmark(c, w) }})
	}
	items = append(items,
		jlxMenuItem{label: "Zoom in", icon: "plus", act: func(c *Config) { jlxBrowserZoomBy(c, 1) }},
		jlxMenuItem{label: "Zoom out", icon: "minus", act: func(c *Config) { jlxBrowserZoomBy(c, -1) }},
		jlxMenuItem{label: "Reset zoom", icon: "refresh", act: func(c *Config) { jlxBrowserZoomBy(c, 0) }},
	)
	return items
}
