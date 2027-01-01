package main

// romdl_ui.go — drawing and input for Get ROMs (romdl.go).
//
// The screen is the tool screens' frame, in Home's glass: the console chips
// (wrapping, with L1/R1 stepping), the Search chip, the source chip and the
// Popular sites chip, a one-line note, then the result rows. A opens a game's
// details sheet, X downloads straight from the row, and Y opens the keyboard.

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// romdlSearchVKTarget aims the on-screen keyboard at Get ROMs' search.
	romdlSearchVKTarget vkTargetKind = 1910
	romdlChipH                       = int32(40)
)

type romdlScene struct{ sceneBase }

func (romdlScene) render(r *sdl.Renderer, c *Config) bool { romdlRender(r, c); return true }
func (romdlScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	return tbxDispatch(c, tbxKeyAction(e), romdlAction)
}
func (romdlScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return tbxDispatch(c, tbxPadAction(e), romdlAction)
}
func init() { registerScene(romdlScene{sceneBase{name: romdlSceneName}}) }

// romdlOpen opens Get ROMs. Add games' Download ROMs row and the ROMs tab call
// it.
func romdlOpen(config *Config) {
	if config == nil {
		config = appConfig
	}
	if config == nil {
		return
	}
	romdl.embedded = false
	tbxOpenScene(config, romdlSceneName)
}

func romdlEnter() {
	romdl.viewMode = romdlViewResults
	romdl.dirty = true
	if romdl.loading {
		return
	}
	key := romdlCacheKey(romdl.console, romdl.source, strings.TrimSpace(romdl.query))
	if len(romdl.results) == 0 || romdl.loadedKey != key {
		romdlLoad(false)
	}
}

// ── Drawing ─────────────────────────────────────────────────────────────

func romdlHeader() UIPageHeader {
	status, ink := "", ColorTextTertiary()
	view := romdlVisible()
	switch {
	case romdl.loading && len(view) == 0:
		status = "Searching…"
	case romdl.loadErr != "" && len(view) == 0:
		status, ink = "Offline", ToastWarnInk()
	case len(view) > 0:
		status = pluralizeCount(len(view), "game", "games")
	}
	if n, pct, title := romdlActiveJobs(); n > 0 {
		status = "Downloading " + title
		if pct > 0 {
			status += " · " + strconv.Itoa(pct) + "%"
		}
		if n > 1 {
			status += " · " + strconv.Itoa(n-1) + " more"
		}
		ink = ToastSuccessInk()
	}
	return tbxHeader(romdlEntryName, "Search popular ROM sites — downloads land in the right Roms folder", romdlGlyph, status, ink)
}

func romdlRender(renderer *sdl.Renderer, config *Config) {
	romdl.embedded = false
	if romdl.visit.begin() {
		romdlEnter()
	}
	romdl.lastFrame = time.Now()
	fonts, ok := tbxLoadFonts(config)
	if !ok {
		return
	}
	frame := tbxBeginFrame(renderer, config, romdlHeader())
	romdlDrawBody(renderer, config, fonts, frame, frame.bodyRect())
	tbxEndFrame(renderer, config)
}

// romdlDrawBody draws the downloader's chips and list into body: the Get ROMs
// screen's own body, and the Games library console page's Download ROMs tab
// (game_library_tabs.go), which lends it the library's frame and header.
func romdlDrawBody(renderer *sdl.Renderer, config *Config, fonts tbxFonts, frame tbxFrame, body sdl.Rect) {
	nav := &romdl.nav
	nav.begin(body.Y, body.H)
	tbxClip(renderer, body)
	top := body.Y - nav.scroll
	y, row := romdlDrawChips(renderer, config, fonts, frame, top)
	if romdl.viewMode == romdlViewSites {
		romdlDrawSites(renderer, config, fonts, frame, body, top, y, row)
	} else {
		romdlDrawResults(renderer, config, fonts, frame, body, top, y, row)
	}
	tbxUnclip(renderer)
	prev := nav.focus
	nav.end()
	if nav.focus != prev {
		nav.reveal()
	}
	tbxDrawScrollbar(renderer, frame.x+frame.w+10, body.Y, body.H, nav.contentH, nav.scroll)
}

// romdlLeaveLibrary closes the Games library when the downloader is embedded
// in its Download ROMs tab: the library is drawn over every scene, so a
// browser or Wi-Fi page opened from the tab would sit underneath it.
func romdlLeaveLibrary() {
	if romdl.embedded {
		romdl.embedded = false
		closeGameLibraryPanel()
	}
}

// romdlOpenBrowser opens a ROM site's page in the browser, leaving the Games
// library first when the downloader is embedded in it.
func romdlOpenBrowser(config *Config, raw string) bool {
	romdlLeaveLibrary()
	return openBrowserAtURL(config, raw)
}

// romdlOpenWifi opens the Wi-Fi page for an offline download, leaving the
// Games library first when the downloader is embedded in it.
func romdlOpenWifi(config *Config) {
	romdlLeaveLibrary()
	wifiScrOpen(config)
}

func romdlSearchLabel() string {
	q := strings.TrimSpace(romdl.query)
	if q == "" {
		return "Search"
	}
	r := []rune(q)
	if len(r) > 22 {
		q = string(r[:22]) + "…"
	}
	return "Search: " + q
}

func romdlDrawChips(renderer *sdl.Renderer, config *Config, fonts tbxFonts, frame tbxFrame, top int32) (int32, int) {
	nav := &romdl.nav
	x, y, row := frame.x, int32(0), 0
	right := frame.x + frame.w
	chip := func(id, label string, on bool) {
		w := tbxButtonWidth(fonts.small, label, 0)
		if w > frame.w {
			w = frame.w
		}
		if x+w > right && x > frame.x {
			x, y, row = frame.x, y+romdlChipH+8, row+1
		}
		if tw, _, err := measureUIText(fonts.small, label); err == nil && int(tw) > int(w-16) {
			label = ellipsize(fonts.small, label, w-16)
		}
		rect := sdl.Rect{X: x, Y: y, W: w, H: romdlChipH}
		scr := rect
		scr.Y += top
		tbxDrawButton(renderer, config, fonts.small, scr, label, on, nav.focused(id), false)
		if on {
			drawTabUnderline(renderer, scr)
		}
		nav.add(id, rect, row, false)
		x += w + 8
	}
	chip("con:all", "All", romdl.console < 0)
	for i, c := range romdlConsoles {
		chip("con:"+c.ID, c.Label, romdl.console == i)
	}
	chip("search", romdlSearchLabel(), romdl.query != "")
	chip("source", "Source: "+romdlSourceNames[romdl.source], romdl.source != romdlSrcAll)
	if romdl.viewMode == romdlViewSites {
		chip("sites", "Results", true)
	} else {
		chip("sites", "Popular sites", false)
	}
	y += romdlChipH
	nav.extend(y)
	y += 12
	if note := romdlNoteLine(); note != "" {
		renderText(renderer, config, fonts.small, ellipsize(fonts.small, note, frame.w), ColorTextTertiary(), frame.x, top+y)
		y += fonts.smallH + 6
	}
	nav.extend(y)
	return y + 8, row + 1
}

func romdlNoteLine() string {
	if romdl.viewMode == romdlViewSites {
		return "EdgeEmu and Internet Archive download here; the rest open in the browser"
	}
	if romdl.loading {
		return "Searching " + romdlSourceNames[romdl.source] + "…"
	}
	if romdl.loadNote != "" {
		return romdl.loadNote
	}
	q := strings.TrimSpace(romdl.query)
	if q != "" && !strings.EqualFold(q, strings.TrimSpace(romdl.loadedQuery)) {
		return "Showing matches in the last list — press Search to look up “" + q + "”"
	}
	if len(romdl.view) == 0 {
		return ""
	}
	if strings.TrimSpace(romdl.loadedQuery) == "" {
		if romdl.console >= 0 && romdl.console < len(romdlConsoles) {
			return "Picks from EdgeEmu for " + romdlConsoles[romdl.console].Name + " — search for any game by name"
		}
		return "Picks from EdgeEmu — search for any game by name"
	}
	return pluralizeCount(len(romdl.view), "result", "results") + " for “" + romdl.loadedQuery + "”"
}

func romdlDrawResults(renderer *sdl.Renderer, config *Config, fonts tbxFonts, frame tbxFrame, body sdl.Rect, top, y int32, row int) {
	nav := &romdl.nav
	view := romdlVisible()
	if len(view) == 0 {
		icon := romdlGlyph
		title := "Search popular ROM sites"
		text := "Pick a console, then press Search and type a game name. Downloads go straight into that console's Roms folder."
		switch {
		case romdl.loading:
			icon = romdlGlyph
			title = "Searching " + romdlSourceNames[romdl.source] + "…"
			text = "Looking for games and checking their files — this takes a few seconds."
		case romdl.loadErr != "":
			icon = "wifi"
			title = "Could not search the ROM sites"
			text = storeLoadErrorText(romdl.loadErr)
		case strings.TrimSpace(romdl.query) != "" && !strings.EqualFold(strings.TrimSpace(romdl.query), strings.TrimSpace(romdl.loadedQuery)):
			icon = "search"
			title = "Press Search to look up “" + strings.TrimSpace(romdl.query) + "”"
			text = "The list narrows as you type; press the Search chip or Y to search EdgeEmu and Internet Archive."
		case strings.TrimSpace(romdl.loadedQuery) != "":
			icon = "search"
			title = "No games found"
			text = "Try another spelling, a different console, or switch the source to All sites."
		case romdl.console >= 0 && romdl.console < len(romdlConsoles) && romdlConsoles[romdl.console].Edge == "":
			icon = "search"
			title = "Search Internet Archive"
			text = "EdgeEmu has no " + romdlConsoles[romdl.console].Name + " games. Press Search to look on Internet Archive."
		}
		romdlDrawEmpty(renderer, config, fonts, frame, top, y, row, icon, title, text)
		return
	}
	rowH := tbxRowHeight(fonts)
	for _, r := range view {
		rect := sdl.Rect{X: frame.x, Y: y, W: frame.w, H: rowH}
		id := "r:" + r.ID
		nav.add(id, rect, row, false)
		scr := rect
		scr.Y += top
		if pstoreVisible(scr, body) {
			spec := tbxRowSpec{icon: r.Glyph, title: r.Title, subtitle: r.subtitle()}
			if job, ok := romdlJobFor(r.ID); ok {
				switch job.State {
				case romdlJobQueued:
					spec.pill, spec.tone = "Queued", tbxToneNeutral
				case romdlJobWorking:
					pct := 0
					if job.Total > 0 {
						pct = int(job.Done * 100 / job.Total)
					}
					if pct > 0 {
						spec.pill = strconv.Itoa(pct) + "%"
					} else {
						spec.pill = "Downloading"
					}
					spec.tone = tbxToneAccent
				case romdlJobDone:
					spec.pill, spec.tone = "Saved", tbxToneGood
					spec.subtitle = "Saved in Roms/" + r.Folder
				case romdlJobFailed:
					spec.pill, spec.tone = "Failed", tbxToneBad
					spec.subtitle = job.Err
				}
			} else {
				spec.pill, spec.tone = "Download", tbxToneAccent
			}
			tbxDrawRow(renderer, config, fonts, scr, spec, nav.focused(id))
		}
		y += rowH + 8
		row++
	}
	nav.extend(y)
}

func romdlDrawEmpty(renderer *sdl.Renderer, config *Config, fonts tbxFonts, frame tbxFrame, top, y int32, row int, icon, title, text string) {
	nav := &romdl.nav
	rect := sdl.Rect{X: frame.x, Y: top + y, W: frame.w, H: 190}
	tbxDrawEmpty(renderer, config, rect, icon, title, text)
	y += 200
	if romdl.loadErr != "" && !romdl.loading {
		w := tbxButtonWidth(fonts.body, "Try again", 160)
		r := sdl.Rect{X: frame.x + (frame.w-w)/2, Y: y, W: w, H: 46}
		scr := r
		scr.Y += top
		tbxDrawButton(renderer, config, fonts.body, scr, "Try again", true, nav.focused("retry"), false)
		nav.add("retry", r, row, false)
		y += 54
	}
	nav.extend(y)
}

// ── Popular sites ────────────────────────────────────────────────────────

type romdlSite struct {
	ID       string
	Title    string
	Subtitle string
	Glyph    string
	Direct   bool
	Source   int
	URL      func(con *romdlConsole, query string) string
}

var romdlVimmSlugs = map[string]string{
	"nes": "NES", "snes": "SNES", "gb": "GB", "gbc": "GBC", "gba": "GBA", "nds": "DS",
	"n64": "N64", "md": "Genesis", "sms": "SMS", "gg": "GG", "pce": "TG16",
	"ps1": "PS1", "psp": "PSP", "saturn": "Saturn", "dc": "Dreamcast", "gc": "GameCube",
}

var romdlRomspediaSlugs = map[string]string{
	"gba": "gameboy-advance", "gb": "gameboy", "gbc": "gameboy-color", "nes": "nintendo",
	"snes": "super-nintendo", "nds": "nintendo-ds", "n64": "nintendo-64",
	"ps1": "playstation-1", "psp": "playstation-portable", "gc": "gamecube",
}

var romdlRetrosticSlugs = map[string]string{
	"gba": "gba", "gb": "gb", "gbc": "gbc", "nes": "nes", "snes": "snes", "nds": "nds",
	"n64": "n64", "md": "genesis", "ps1": "ps-1", "psp": "psp", "saturn": "saturn", "dc": "dreamcast",
}

var romdlCoolromSlugs = map[string]string{
	"nes": "nes", "snes": "snes", "md": "genesis", "sms": "mastersystem", "gg": "gamegear",
	"ps1": "psx", "saturn": "saturn", "dc": "dc", "neogeo": "neogeo",
}

var romdlRomhustlerSlugs = map[string]string{
	"gba": "gba", "gbc": "gbc", "nes": "nes", "snes": "snes", "nds": "nds", "n64": "n64",
	"md": "genesis", "ps1": "psx", "psp": "playstation-portable", "saturn": "saturn",
	"dc": "dreamcast", "gc": "gamecube",
}

func romdlSiteSlug(m map[string]string, con *romdlConsole) string {
	if con == nil {
		return ""
	}
	return m[con.ID]
}

func romdlVimmURL(con *romdlConsole, query string) string {
	slug := romdlSiteSlug(romdlVimmSlugs, con)
	q := strings.TrimSpace(query)
	if q != "" {
		v := url.Values{"p": {"list"}, "q": {q}}
		if slug != "" {
			v.Set("system", slug)
		}
		return "https://vimm.net/vault/?" + v.Encode()
	}
	if slug != "" {
		return "https://vimm.net/vault/" + slug
	}
	return "https://vimm.net/vault"
}

func romdlRomspediaURL(con *romdlConsole, query string) string {
	if q := strings.TrimSpace(query); q != "" {
		return "https://www.romspedia.com/search?search_term_string=" + url.QueryEscape(q)
	}
	if slug := romdlSiteSlug(romdlRomspediaSlugs, con); slug != "" {
		return "https://www.romspedia.com/roms/" + slug
	}
	return "https://www.romspedia.com/roms"
}

func romdlRetrosticURL(con *romdlConsole, query string) string {
	if q := strings.TrimSpace(query); q != "" {
		return "https://www.retrostic.com/search?search_term_string=" + url.QueryEscape(q)
	}
	if slug := romdlSiteSlug(romdlRetrosticSlugs, con); slug != "" {
		return "https://www.retrostic.com/roms/" + slug
	}
	return "https://www.retrostic.com/roms"
}

func romdlCoolromURL(con *romdlConsole, query string) string {
	if slug := romdlSiteSlug(romdlCoolromSlugs, con); slug != "" {
		return "https://coolrom.com/roms/" + slug + "/"
	}
	return "https://coolrom.com/"
}

func romdlRomhustlerURL(con *romdlConsole, query string) string {
	if q := strings.TrimSpace(query); q != "" {
		return "https://romhustler.org/roms/search?query=" + url.QueryEscape(q)
	}
	if slug := romdlSiteSlug(romdlRomhustlerSlugs, con); slug != "" {
		return "https://romhustler.org/roms/" + slug
	}
	return "https://romhustler.org/roms"
}

func romdlEmuparadiseURL(con *romdlConsole, query string) string {
	return "https://www.emuparadise.me/"
}

var romdlSiteList = []romdlSite{
	{ID: "edge", Title: "EdgeEmu", Subtitle: "Direct downloads: browse picks and search, saved straight into Roms", Glyph: "download", Direct: true, Source: romdlSrcEdge},
	{ID: "archive", Title: "Internet Archive", Subtitle: "The Archive's software library, searched by game name and console", Glyph: "globe", Direct: true, Source: romdlSrcArchive},
	{ID: "vimm", Title: "Vimm's Lair", Subtitle: "The Vault: browse every console's catalogue in the browser", Glyph: "globe", URL: romdlVimmURL},
	{ID: "romspedia", Title: "ROMSPedia", Subtitle: "Popular GBA, DS, SNES, N64, PS1 and more ROM pages", Glyph: "globe", URL: romdlRomspediaURL},
	{ID: "retrostic", Title: "Retrostic", Subtitle: "Browser-playable ROM library with downloads", Glyph: "globe", URL: romdlRetrosticURL},
	{ID: "emuparadise", Title: "Emuparadise", Subtitle: "Classic ROM archive and emulator guides", Glyph: "globe", URL: romdlEmuparadiseURL},
	{ID: "coolrom", Title: "CoolROM", Subtitle: "ROMs and ISOs for many consoles", Glyph: "globe", URL: romdlCoolromURL},
	{ID: "romhustler", Title: "Rom Hustler", Subtitle: "ROMs and emulators for retro consoles", Glyph: "globe", URL: romdlRomhustlerURL},
}

func romdlSiteByID(id string) (romdlSite, bool) {
	for _, s := range romdlSiteList {
		if s.ID == id {
			return s, true
		}
	}
	return romdlSite{}, false
}

func romdlDrawSites(renderer *sdl.Renderer, config *Config, fonts tbxFonts, frame tbxFrame, body sdl.Rect, top, y int32, row int) {
	nav := &romdl.nav
	rowH := tbxRowHeight(fonts)
	tbxDrawSection(renderer, config, "Direct downloads", "download", frame.x, top+y, frame.w)
	y += tbxSectionHeight
	browserSection := false
	for _, s := range romdlSiteList {
		if !s.Direct && !browserSection {
			browserSection = true
			y += 6
			tbxDrawSection(renderer, config, "Open in the browser", "globe", frame.x, top+y, frame.w)
			y += tbxSectionHeight
		}
		rect := sdl.Rect{X: frame.x, Y: y, W: frame.w, H: rowH}
		id := "site:" + s.ID
		nav.add(id, rect, row, false)
		scr := rect
		scr.Y += top
		if pstoreVisible(scr, body) {
			pill, tone := "Open", tbxToneNeutral
			if s.Direct {
				pill, tone = "Search", tbxToneAccent
			}
			tbxDrawRow(renderer, config, fonts, scr, tbxRowSpec{
				icon: s.Glyph, title: s.Title, subtitle: s.Subtitle, pill: pill, tone: tone,
			}, nav.focused(id))
		}
		y += rowH + 8
		row++
	}
	nav.extend(y)
}

// ── Input ────────────────────────────────────────────────────────────────

func romdlAction(config *Config, act tbxAction) bool {
	nav := &romdl.nav
	switch act {
	case tbxActConfirm:
		if it, ok := nav.current(); ok && !it.disabled {
			romdlActivate(config, it.id)
		}
		return true
	case tbxActX:
		romdlQuick(nav.focus)
		return true
	case tbxActY:
		romdlOpenSearch()
		return true
	case tbxActPageUp:
		romdlStepConsole(-1)
		return true
	case tbxActPageDown:
		romdlStepConsole(1)
		return true
	case tbxActBack:
		if romdl.viewMode == romdlViewSites {
			romdl.viewMode = romdlViewResults
			romdl.dirty = true
			PlayBackSound()
			return true
		}
		return false
	}
	return tbxNavAction(nav, act)
}

func romdlClick(mx, my int32, config *Config) bool {
	it, ok := romdl.nav.hit(mx, my)
	if !ok {
		return false
	}
	romdl.nav.focus = it.id
	romdlActivate(config, it.id)
	return true
}

func romdlActivate(config *Config, id string) {
	switch {
	case id == "con:all":
		PlayActivateSound()
		romdl.console = -1
		romdl.dirty = true
		romdlLoad(false)
	case strings.HasPrefix(id, "con:"):
		if con, ok := romdlConsoleByID(id[4:]); ok {
			PlayActivateSound()
			for i, c := range romdlConsoles {
				if c.ID == con.ID {
					romdl.console = i
					break
				}
			}
			romdl.dirty = true
			romdlLoad(false)
		}
	case id == "search":
		romdlOpenSearch()
	case id == "source":
		PlayToggleSound()
		romdl.source = (romdl.source + 1) % len(romdlSourceNames)
		romdl.dirty = true
		romdlLoad(false)
	case id == "sites":
		PlayActivateSound()
		if romdl.viewMode == romdlViewSites {
			romdl.viewMode = romdlViewResults
		} else {
			romdl.viewMode = romdlViewSites
		}
		romdl.nav.scroll = 0
		romdl.dirty = true
	case id == "retry":
		PlayActivateSound()
		romdlLoad(true)
	case strings.HasPrefix(id, "r:"):
		if r := romdlResultByID(id[2:]); r != nil {
			romdlOpenDetail(r)
		}
	case strings.HasPrefix(id, "site:"):
		romdlActivateSite(config, id[5:])
	}
}

func romdlQuick(id string) {
	switch {
	case strings.HasPrefix(id, "r:"):
		if r := romdlResultByID(id[2:]); r != nil {
			romdlEnqueue(r)
		}
	case id == "search":
		if romdl.query != "" {
			PlayBackSound()
			romdlClearSearch()
		}
	}
}

func romdlResultByID(id string) *romdlResult {
	if romdl.byID == nil {
		return nil
	}
	return romdl.byID[id]
}

func romdlOpenSearch() {
	chatInputActive = false
	unitInputActive = false
	vkTarget = romdlSearchVKTarget
	vkLayer = vkLayerLetters
	vkLayoutSig = ""
	keyboardPosY, keyboardPosX = 0, 0
	virtualKeyboardActive = true
	vkAnimStart = sdl.GetTicks64()
	sdl.StartTextInput()
	vkEnsureLayout()
	PlayActivateSound()
}

func romdlActivateSite(config *Config, id string) {
	s, ok := romdlSiteByID(id)
	if !ok {
		return
	}
	if s.Direct {
		PlayActivateSound()
		romdl.source = s.Source
		romdl.viewMode = romdlViewResults
		romdl.nav.focus = "search"
		romdl.nav.scroll = 0
		romdl.dirty = true
		romdlLoad(false)
		return
	}
	if !IsOnline() {
		romdlOpenWifi(config)
		return
	}
	var con *romdlConsole
	if romdl.console >= 0 && romdl.console < len(romdlConsoles) {
		c := romdlConsoles[romdl.console]
		con = &c
	}
	raw := "https://edgeemu.net/"
	if s.URL != nil {
		if u := s.URL(con, romdl.query); u != "" {
			raw = u
		}
	}
	PlayActivateSound()
	if !romdlOpenBrowser(config, raw) {
		return
	}
}

func romdlOpenDetail(res *romdlResult) {
	if res == nil {
		return
	}
	id := res.ID
	buttons := []tbxSheetButton{
		{label: "Download", primary: true, run: func() {
			if r := romdlResultByID(id); r != nil {
				romdlEnqueue(r)
			}
		}},
		{label: "Open on " + res.Source, run: func() {
			if !IsOnline() {
				romdlOpenWifi(appConfig)
				return
			}
			romdlOpenBrowser(appConfig, res.PageURL)
		}},
		{label: "Close"},
	}
	tbxOpenSheet(appConfig, tbxSheetSpec{
		title: res.Title, subtitle: res.Source + " · " + res.ConsoleName, icon: res.Glyph,
		body: romdlDetailBody(res), buttons: buttons, focus: 0,
	})
	PlayActivateSound()
}

func romdlDetailBody(res *romdlResult) string {
	var b strings.Builder
	b.WriteString("Source: " + res.Source + "\n")
	b.WriteString("Console: " + res.ConsoleName + "\n")
	b.WriteString("File: " + res.FileName + "\n")
	if res.SizeLabel != "" {
		b.WriteString("Size: " + res.SizeLabel + "\n")
	}
	b.WriteString("Saves to: Roms/" + res.Folder + "\n")
	if res.Hash != "" {
		b.WriteString("Hash: " + res.Hash + "\n")
	}
	if res.Extra != "" {
		b.WriteString(res.Extra + "\n")
	}
	if res.Desc != "" {
		b.WriteString("\n## About\n" + res.Desc + "\n")
	}
	b.WriteString("\n## Download\nPress Download to save it straight into Roms/" + res.Folder +
		". A single-ROM zip or 7z is unpacked; a multi-file archive is kept as it is.\n")
	b.WriteString("\nOnly download games you own or that are legal where you live.")
	return b.String()
}

func romdlHints() []FooterHint {
	id := romdl.nav.focus
	hints := []FooterHint{{Button: "D-Pad", Label: "Navigate"}}
	a, x := "", ""
	switch {
	case strings.HasPrefix(id, "con:"):
		a = "Show"
	case id == "search":
		a = "Search"
		if romdl.query != "" {
			x = "Clear"
		}
	case id == "source":
		a = "Change site"
	case id == "sites":
		if romdl.viewMode == romdlViewSites {
			a = "Back to results"
		} else {
			a = "Popular sites"
		}
	case id == "retry":
		a = "Try again"
	case strings.HasPrefix(id, "r:"):
		a = "Details"
		x = "Download"
	case strings.HasPrefix(id, "site:"):
		a = "Open"
	}
	if a != "" {
		hints = append(hints, FooterHint{Button: "A", Label: a})
	}
	if x != "" && x != a {
		hints = append(hints, FooterHint{Button: "X", Label: x})
	}
	hints = append(hints, FooterHint{Button: "Y", Label: "Search"}, FooterHint{Button: "L1/R1", Label: "Console"})
	return append(hints, FooterHint{Button: "B", Label: "Back"})
}

// storeLoadErrorText is a store's failed-load line. A reason that already names
// Wi-Fi is not given the advice a second time.
func storeLoadErrorText(reason string) string {
	reason = strings.TrimRight(strings.TrimSpace(reason), ".")
	if strings.Contains(reason, "Wi-Fi") {
		return reason + "."
	}
	return reason + " — connect to Wi-Fi and try again."
}
