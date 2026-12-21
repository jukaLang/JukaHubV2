package main

// hometabs_front.go — the Front page tab and the Tabs Home's search bar.
//
// The Front page is the first tab, built to make finding things quick: a
// Search tile and a glass search bar over the page, a Power tile that opens
// the power card (home_power.go), what Continue resumes, shortcuts that jump
// straight to the other tabs, the everyday apps, recent games and favourites.
// Tapping the search bar, pressing A on it or Y still opens the global search
// sheet (globalsearch.go).
//
// The bar sits above the page on every plain page view (grid, rows, list,
// carousel, compact); the Library, Backdrop and Minimal views keep their whole
// canvas, and folder sub-pages keep their Back line. It is a third focus stop
// of the Tabs Home (homeTabsSearchID): Up from the page's first row reaches
// it, Down returns to the page, and Up from it reaches the strip or the top
// bar.

import (
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// homeTabsSearchKey and homeTabsPowerKey are the Front page's fixed tiles.
	homeTabsSearchKey = "front:search"
	homeTabsPowerKey  = "front:power"

	// How many items the Front page takes from each source, after the fixed
	// head (Search, Continue, the tab shortcuts).
	homeTabsFrontQuickApps = 6
	homeTabsFrontRecents   = 4
	homeTabsFrontFavs      = 4
	homeTabsFrontMax       = 26
)

// homeTabsSearchVisibleFor reports whether the page level draws the search
// bar. Folders keep their Back line; the three full-canvas views keep the
// whole page.
func homeTabsSearchVisibleFor(lvl *homeTabsLevel) bool {
	if lvl == nil || lvl.folder.Folder {
		return false
	}
	switch homeTabsViewFor(appConfig, lvl.key) {
	case homeTabViewLibrary, homeTabViewBackdrop, homeTabViewMinimal:
		return false
	}
	return true
}

// tabsSearchShown reports whether the current page draws the search bar.
func (h *HomeLayout) tabsSearchShown() bool {
	return homeTabsSearchVisibleFor(homeTabsLevelNow())
}

// tabsSearchBarHeight, tabsSearchBarGap and tabsSearchBand are the bar's
// metrics in screen pixels.
func (h *HomeLayout) tabsSearchBarHeight() int32 { return scaleY(42, h.Height) }
func (h *HomeLayout) tabsSearchBarGap() int32    { return scaleY(12, h.Height) }
func (h *HomeLayout) tabsSearchBand() int32 {
	return h.tabsSearchBarHeight() + h.tabsSearchBarGap()
}

// tabsSearchRect is the bar's rect above body: a wide pill centred on the
// page, capped so it does not run the full width of a TV.
func (h *HomeLayout) tabsSearchRect(body sdl.Rect) sdl.Rect {
	ht := h.tabsSearchBarHeight()
	w := min32(body.W, scaleX(720, h.Width))
	return sdl.Rect{
		X: body.X + (body.W-w)/2,
		Y: body.Y - h.tabsSearchBarGap() - ht,
		W: max32(w, 1),
		H: ht,
	}
}

// homeTabsFrontItems builds the Front page: Search first, then what Continue
// resumes (or today's challenge), shortcuts to the other visible tabs, the
// hub's everyday apps, recent items and a few favourites. Every item keeps
// the same Activate it has on its own tab, so a tile works wherever it is
// shown.
func homeTabsFrontItems(c *Config) []homeTabItem {
	out := make([]homeTabItem, 0, homeTabsFrontMax)
	seen := make(map[string]bool, homeTabsFrontMax)
	add := func(it homeTabItem, ok bool) bool {
		if !ok || it.Key == "" || len(out) >= homeTabsFrontMax {
			return false
		}
		key := strings.ToLower(it.Key)
		if seen[key] {
			return false
		}
		seen[key] = true
		out = append(out, it)
		return true
	}

	add(homeTabItem{
		Key:   homeTabsSearchKey,
		Title: "Search",
		Sub:   "Apps, games, files and the web",
		Glyph: homeTabsGlyph("search"),
		Badge: "Y",
		Activate: func(c *Config) {
			homeSearchOpen(c, homeActivateFromPad || homeOnHandheld())
		},
	}, true)

	// The power card: Exit, Sleep, Restart and Power off (on the handheld).
	add(homeTabItem{
		Key:   homeTabsPowerKey,
		Title: "Power",
		Sub:   "Sleep, restart or power off",
		Glyph: homeTabsGlyph("power"),
		Activate: func(c *Config) {
			homePowerOpen()
		},
	}, true)

	// What Continue would resume, then today's challenge when the Continue
	// card of the other layouts would show it (game_daily.go).
	resume, hasResume := homeContinueItem()
	if ch, daily := homeContinueDaily(resume, hasResume); daily {
		add(homeTabsDailyItem(ch), true)
	}
	if hasResume {
		item := resume
		add(homeTabsContinueItem(homeContinueStateFor(item), func(c *Config) {
			homeContinueInvalidate()
			homePlayRecent(c, item)
		}), true)
	}

	// Jump straight to the other tabs that are on the strip.
	for _, id := range homeTabsVisible(c) {
		if id == homeTabFront {
			continue
		}
		add(homeTabsTabShortcutItem(c, id))
	}

	// The hub's everyday apps and settings, minus anything already listed.
	quick := 0
	for _, it := range homeTabsMainItems(c) {
		if quick >= homeTabsFrontQuickApps || len(out) >= homeTabsFrontMax {
			break
		}
		if add(it, true) {
			quick++
		}
	}

	// Recent games and apps, then a taste of Favourites.
	if recents, _ := homeTabsRecentItems(c); len(recents) > 0 {
		n := 0
		for _, it := range recents {
			if n >= homeTabsFrontRecents {
				break
			}
			if add(it, true) {
				n++
			}
		}
	}
	// Favourites only when that tab is on the strip, and never its "No
	// favourites yet" placeholder: the Front page lists real things.
	if homeTabIndexIn(homeTabsVisible(c), homeTabFavourites) >= 0 {
		n := 0
		for _, it := range homeTabsFavouriteItems(c) {
			if n >= homeTabsFrontFavs {
				break
			}
			if it.Key == "x:favourites-help" {
				continue
			}
			if add(it, true) {
				n++
			}
		}
	}

	return out
}

// homeTabsTabShortcutItem is the Front page tile that opens another tab, or
// false when that tab is not on the strip. It stays available for every tab
// that is shown, including one the Front page does not list above.
func homeTabsTabShortcutItem(c *Config, id string) (homeTabItem, bool) {
	if id == "" || id == homeTabFront || homeTabIndexIn(homeTabsVisible(c), id) < 0 {
		return homeTabItem{}, false
	}
	sub, glyph := homeTabsTabShortcutInfo(id)
	target := id
	return homeTabItem{
		Key:   "front:tab:" + id,
		Title: homeTabLabel(id),
		Sub:   sub,
		Glyph: homeTabsGlyph(glyph, "apps"),
		Activate: func(c *Config) {
			homeTabsJumpTo(c, target)
		},
	}, true
}

// homeTabsTabShortcutInfo is the line and the glyph a shortcut to a tab
// wears.
func homeTabsTabShortcutInfo(id string) (sub, glyph string) {
	switch id {
	case homeTabRecent:
		return "Games and apps you used last", "continue"
	case homeTabMain:
		return "All apps, settings and the hub", "apps"
	case homeTabGames:
		return "Consoles, games and remote play", "emulator"
	case homeTabEntertainment:
		return "YouTube, music and podcasts", "tv"
	case homeTabSmartHome:
		return "Lights, plugs and speakers", "smarthome"
	case homeTabFavourites:
		return "Games and apps you starred", "heart"
	case homeTabCollections:
		return "Your own lists of games and apps", "folder"
	case homeTabTools:
		return "Every screen and tool in one place", "tools"
	}
	return "", "apps"
}

// homeTabsJumpTo switches to another tab from the Front page (or any page)
// and puts the focus on its page.
func homeTabsJumpTo(c *Config, id string) {
	if c == nil || !homeTabsOn() {
		return
	}
	if homeTabIndexIn(homeTabsVisible(c), id) < 0 {
		return
	}
	homeTabsGo(c, id, 1)
}

// tabsPaintSearchTile paints the Front page's Search tile: the accent wash of
// the Media card, the magnifier and the label, so Search reads as the way in
// even before the search bar above the page catches the eye.
func (h *HomeLayout) tabsPaintSearchTile(renderer *sdl.Renderer, fonts HomeFonts, it homeTabItem, base, draw sdl.Rect, focused, pressed bool, alpha uint8) {
	if renderer == nil || draw.W <= 0 || draw.H <= 0 {
		return
	}
	ring := homeTabsTileRing(focused)
	if ring {
		drawHomeFocusGlow(renderer, draw)
	}
	inkA := func(c sdl.Color) sdl.Color {
		c.A = uint8(int32(c.A) * int32(alpha) / 255)
		return c
	}
	left := sdl.Color{R: ColorAccent.R, G: ColorAccent.G, B: ColorAccent.B, A: 92}
	right := sdl.Color{R: 59, G: 130, B: 246, A: 58}
	if alpha < 255 {
		left.A = uint8(int32(left.A) * int32(alpha) / 255)
		right.A = uint8(int32(right.A) * int32(alpha) / 255)
	}
	if focused {
		left.A = uint8(min32(int32(left.A)+30, 255))
		right.A = uint8(min32(int32(right.A)+24, 255))
	}
	if pressed {
		left.A = uint8(min32(int32(left.A)+16, 255))
		right.A = uint8(min32(int32(right.A)+14, 255))
	}
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	fillRoundedGradient(renderer, draw, homeTileRadius, left, right, true)
	edge := WithAlpha(ColorAccent, 110)
	if focused {
		edge = WithAlpha(ColorAccent, 185)
	}
	strokeRoundedRect(renderer, draw.X, draw.Y, draw.W, draw.H, homeTileRadius, 1, inkA(edge))
	if ring {
		drawHomeFocusRing(renderer, base, draw, homeTileRadius)
	}

	title, sub := fonts.Tile, fonts.Meta
	if title == nil {
		title = fonts.Card
	}
	if draw.W < scaleX(130, h.Width) {
		title, sub = fonts.Small, nil
	}
	if title == nil {
		return
	}
	pad := max32(scaleX(10, h.Width), draw.W/14)
	textW := draw.W - 2*pad
	th := int32(title.Height())
	showSub := sub != nil && it.Sub != "" && draw.H >= scaleY(140, h.Height)
	textH := th
	if showSub {
		textH += int32(sub.Height()) + scaleY(2, h.Height)
	}
	gs := draw.W * 34 / 100
	gs = min32(gs, draw.H-textH-3*pad)
	if gs < scaleY(16, h.Height) {
		gs = 0
	}
	gap := scaleY(10, h.Height)
	top := draw.Y + (draw.H-gs-gap-textH)/2
	glyph := it.Glyph
	if glyph == "" {
		glyph = homeTabsGlyph("search")
	}
	if gs > 0 {
		drawHomeGlyphTinted(renderer, glyph, sdl.Rect{X: draw.X + (draw.W-gs)/2, Y: top, W: gs, H: gs},
			homeTabsInk(ColorTextPrimary(), alpha))
	}
	y := top + gs + gap
	if gs == 0 {
		y = draw.Y + (draw.H-textH)/2
	}
	cx := draw.X + draw.W/2
	if textW > 0 {
		drawText(renderer, title, ellipsize(title, it.Title, textW), cx, y, homeTabsInk(ColorTextPrimary(), alpha), textAlignCenter)
		if showSub {
			drawText(renderer, sub, ellipsize(sub, it.Sub, textW), cx, y+th+scaleY(2, h.Height),
				homeTabsInk(ColorTextMuted(), alpha), textAlignCenter)
		}
	}
	h.tabsPaintCorner(renderer, fonts, it, draw, false, alpha)
}
