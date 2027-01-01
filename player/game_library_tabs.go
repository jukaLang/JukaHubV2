package main

// game_library_tabs.go — the console page's tabs: Home (its games) and
// Download ROMs (Get ROMs for that console, romdl.go).
//
// A console's page used to be one view: its games. Now a real console's page
// carries a tab strip under the header — Home, the games it always had, and
// Download ROMs, the Get ROMs screen (romdl_ui.go) with the console already
// picked and its downloads landing in that console's Roms folder. Home is the
// default tab, L2 / R2 switch between them (gameLibraryTrigger,
// game_library_scrub.go), and a click on a pill switches too.
//
// The downloader is the same state and drawing as the standalone Get ROMs
// screen (romdlDrawBody): while the tab is open its keys, pad presses, clicks
// and wheel go to romdlAction / romdlClick. Opening a site in the browser (or
// the Wi-Fi page when offline) closes the library first, since the library is
// drawn over every scene (romdlOpenBrowser, romdlOpenWifi).

import (
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	gameLibTabHome = iota
	gameLibTabRoms
)

var gameLibraryTabLabels = [...]string{"Home", "Download ROMs"}

const (
	gameLibTabH    = int32(46)
	gameLibTabGap  = int32(10)
	gameLibTabMinW = int32(120)
)

// gameLibraryTabsAvailable reports whether system's page offers the tab strip:
// a real console, not the Continue row, a Home collection, the built-in games
// or the other app shelves (Android, HTML5, Ports, OldBits).
func gameLibraryTabsAvailable(system librarySystem) bool {
	if system.Collection != "" {
		return false
	}
	switch system.Name {
	case continueSystemName, builtInLibrarySystem, androidLibrarySystem, html5LibrarySystem, portsLibrarySystem, oldBitsLibrarySystem:
		return false
	}
	return true
}

// gameLibraryRomsConsole returns the downloader's console index for a library
// console. Both use the library's canonical names ("PlayStation Portable",
// "Mega Drive"), with the short label and ID as fallbacks for plugin rows.
func gameLibraryRomsConsole(system librarySystem) (int, bool) {
	for i, c := range romdlConsoles {
		if strings.EqualFold(c.Name, system.Name) {
			return i, true
		}
	}
	name := strings.ToLower(strings.TrimSpace(system.Name))
	for i, c := range romdlConsoles {
		if c.ID == name || strings.EqualFold(c.Label, system.Name) {
			return i, true
		}
	}
	return -1, false
}

// gameLibraryTabActive reports whether the console page on screen is showing
// its Download ROMs tab.
func gameLibraryTabActive() bool {
	if !gameLib.open || gameLib.focus != 1 || gameLib.tab != gameLibTabRoms {
		return false
	}
	system, ok := selectedLibrarySystem()
	return ok && gameLibraryTabsAvailable(system)
}

// gameLibraryResetTab returns a console page to its Home tab and forgets the
// downloader sync, so the next console opens on Home and points Get ROMs at
// itself again.
func gameLibraryResetTab() {
	gameLib.tab = gameLibTabHome
	gameLib.romsSynced = ""
	gameLib.tabHits = gameLib.tabHits[:0]
}

// gameLibraryRomsSync points the embedded downloader at the console on screen
// and loads its list. force re-applies the console even when the tab was
// already synced, so entering the tab always lands on this console.
func gameLibraryRomsSync(force bool) {
	system, ok := selectedLibrarySystem()
	if !ok {
		return
	}
	if !force && gameLib.romsSynced == system.Name {
		return
	}
	gameLib.romsSynced = system.Name
	romdl.embedded = true
	romdl.console = -1
	if idx, ok := gameLibraryRomsConsole(system); ok {
		romdl.console = idx
	}
	romdl.viewMode = romdlViewResults
	romdl.nav.scroll = 0
	romdl.dirty = true
	// A load still running belongs to the console just left; romdlLoad starts
	// this console's answer in its place and drops the old one by generation.
	key := romdlCacheKey(romdl.console, romdl.source, strings.TrimSpace(romdl.query))
	if romdl.loading && romdl.loadedKey != key {
		romdlLoad(false)
		return
	}
	romdlEnter()
}

// gameLibraryTabStep switches the console page's tab by dir (-1 previous, +1
// next), wrapping around. It reports whether the page has tabs at all.
func gameLibraryTabStep(dir int) bool {
	system, ok := selectedLibrarySystem()
	if !ok || gameLib.focus != 1 || dir == 0 || !gameLibraryTabsAvailable(system) {
		return false
	}
	n := len(gameLibraryTabLabels)
	next := ((gameLib.tab+dir)%n + n) % n
	if next == gameLib.tab {
		return false
	}
	gameLibrarySetTab(next)
	PlayNavSound()
	return true
}

// gameLibrarySetTab opens tab on the console page. Entering Download ROMs
// points the downloader at this console.
func gameLibrarySetTab(tab int) {
	if tab < 0 || tab >= len(gameLibraryTabLabels) || tab == gameLib.tab {
		return
	}
	gameLib.tab = tab
	gameLibraryScrubReset()
	if tab == gameLibTabRoms {
		gameLibraryRomsSync(true)
	}
}

// drawGameLibraryTabs draws the console page's tab pills at y and returns the
// y below them. The hit rects are kept for the mouse.
func drawGameLibraryTabs(renderer *sdl.Renderer, config *Config, x, y, w int32) int32 {
	gameLib.tabHits = gameLib.tabHits[:0]
	font, _ := getCachedFont(config, "medium")
	if font == nil {
		font, _ = getCachedFont(config, "small")
	}
	if font == nil {
		return y
	}
	cx := x
	for i, label := range gameLibraryTabLabels {
		bw := tbxButtonWidth(font, label, gameLibTabMinW)
		if cx+bw > x+w && cx > x {
			bw = x + w - cx
		}
		if bw < 64 {
			break
		}
		rect := sdl.Rect{X: cx, Y: y, W: bw, H: gameLibTabH}
		on := i == gameLib.tab
		tbxDrawButton(renderer, config, font, rect, ellipsize(font, label, bw-16), on, false, false)
		if on {
			drawTabUnderline(renderer, rect)
		}
		gameLib.tabHits = append(gameLib.tabHits, gameLibRowHit{index: i, rect: rect})
		cx += bw + gameLibTabGap
	}
	return y + gameLibTabH
}

// gameLibraryRomsStatus is the console page's header line on the Download ROMs
// tab: the console's own status, or what the downloader is doing right now.
func gameLibraryRomsStatus(base string) string {
	if n, pct, title := romdlActiveJobs(); n > 0 {
		status := "Downloading " + title
		if pct > 0 {
			status += " · " + itoa(pct) + "%"
		}
		if n > 1 {
			status += " · " + itoa(n-1) + " more"
		}
		return status
	}
	if romdl.loading && len(romdlVisible()) == 0 {
		return "Searching " + romdlSourceNames[romdl.source] + "…"
	}
	return base
}

// gameLibraryRomsHints is the footer while the Download ROMs tab is open: the
// downloader's own hints (romdlHints), with the tab switch and B first so a
// narrow footer keeps the way out.
func gameLibraryRomsHints() []FooterHint {
	hints := []FooterHint{{"L2/R2", "Tabs"}, {"B", "Back"}}
	for _, h := range romdlHints() {
		if h.Button == "B" || h.Button == "D-Pad" {
			continue
		}
		hints = append(hints, h)
	}
	return hints
}

// gameLibraryRomsKey routes a key to the embedded downloader: the same keys
// Get ROMs uses, with B backing out to the console's Home tab when the
// downloader has nowhere left to go back to.
func gameLibraryRomsKey(e *sdl.KeyboardEvent, config *Config) bool {
	act := tbxKeyAction(e)
	if act == tbxActNone {
		return true
	}
	if romdlAction(config, act) {
		return true
	}
	if act == tbxActBack {
		gameLibraryBack()
	}
	return true
}

// gameLibraryRomsPad is gameLibraryRomsKey for the pad.
func gameLibraryRomsPad(e *sdl.ControllerButtonEvent, config *Config) bool {
	act := tbxPadAction(e)
	if act != tbxActNone && romdlAction(config, act) {
		return true
	}
	if act == tbxActBack {
		gameLibraryBack()
	}
	return true
}

// gameLibraryWheel scrolls the embedded downloader (or its open sheet) under
// the mouse wheel.
func gameLibraryWheel(dy int32) bool {
	if !gameLib.open || dy == 0 {
		return false
	}
	if tbxSheetVisible(appConfig) {
		if dy > 0 {
			tbxSheetAction(tbxActUp)
		} else {
			tbxSheetAction(tbxActDown)
		}
		return true
	}
	if gameLibraryTabActive() {
		romdl.nav.scrollBy(-dy * 48)
		return true
	}
	return false
}
