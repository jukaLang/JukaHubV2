package main

// themeessentials.go — Essentials: JukaHub with the extras taken away.
//
// There are a lot of features in here and not everybody wants all of them on
// screen. While the Essentials look is on, the parts kept for people who want
// more are simply not shown: Home's secondary tabs and tiles, the Start
// menu's other ways to stream, install and tinker, and the daily tip. What
// stays is the everyday — what is on now, the games, media, apps, Files and
// Settings.
//
// Nothing is stored or rewritten. Every filter here reads the theme in force
// and answers on the spot, so choosing another theme puts every row back at
// once, and Edit Home still lists the whole tile list while the look is on.
// That is the same shape as the light/dark schedule standing aside for a
// total conversion (themeschedule.go) and Kid mode filtering the Start menu
// (uimode.go): the theme is the switch, so there is no second setting to
// forget — and no way to lose a feature, only to stop seeing it.

const (
	// essentialsPaletteID is the palette in the Colour tab; the Styles tab's
	// look (convert-essentials) is built on it and behaves the same way.
	essentialsPaletteID    = "essentials"
	essentialsConversionID = "convert-essentials"
)

// essentialsOn reports whether the Essentials look is the one in force. The
// behaviour belongs to the palette, so the palette and every conversion
// built on it count. Main thread: it reads the config the UI already holds.
func essentialsOn(config *Config) bool {
	if config == nil || config.Variables.Custom == nil {
		return false
	}
	id, _ := customString(config.Variables.Custom, "theme_preset")
	if id == essentialsPaletteID || id == essentialsConversionID {
		return true
	}
	// Any other conversion built on the palette is the same look.
	for _, spec := range themeConversionSpecs {
		if spec.key == id && spec.palette == essentialsPaletteID {
			return true
		}
	}
	return false
}

// ── Home tiles ────────────────────────────────────────────────────────────

// essentialsHiddenTiles are Home's optional built-ins: the cards someone who
// wants a plain device does not miss. Continue, the games, media, apps, Files
// and Settings stay, and so does anything the user added themselves — this is
// a list of what to take away, never of what may be shown, so a tile of their
// own can never be caught by it.
var essentialsHiddenTiles = map[string]bool{
	"packages": true, "favorites": true, "browser": true, "chat": true,
	"tools": true, "app:scene:All apps": true,
}

// essentialsFilterTiles drops the hidden tiles from a copy, leaving the list
// it was given untouched (homeLayoutTiles passes the cached list). An empty
// result is refused: a Home with nothing on it would leave no way back to
// Settings, which is the opposite of what this look is for.
func essentialsFilterTiles(tiles []homeTile) []homeTile {
	kept := make([]homeTile, 0, len(tiles))
	for _, t := range tiles {
		if !essentialsHiddenTiles[t.Ref] {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		return tiles
	}
	return kept
}

// ── Home tabs ─────────────────────────────────────────────────────────────

// essentialsHiddenTabs are the Tabs Home's secondary tabs. Recent, what is on
// now, the games and media stay; Tools is already off until it is switched on
// (homeTabHiddenByDefault).
var essentialsHiddenTabs = map[string]bool{
	homeTabFavourites: true, homeTabCollections: true, homeTabSmartHome: true,
}

// essentialsFilterTabs drops the hidden tabs from a copy. The strip is never
// empty: homeTabsVisible keeps its own fallback for a list with nothing left.
func essentialsFilterTabs(tabs []string) []string {
	kept := make([]string, 0, len(tabs))
	for _, id := range tabs {
		if !essentialsHiddenTabs[id] {
			kept = append(kept, id)
		}
	}
	if len(kept) == 0 {
		return tabs
	}
	return kept
}

// ── Start menu ────────────────────────────────────────────────────────────

// essentialsHiddenStartRows are the Start menu's extra rows: the other ways
// to play somewhere else, the stores and installers, and the power tools.
// The groups keep their own rows — Screens, the games themselves, Mail,
// Downloads, Accessibility and everything on Device are all still there.
var essentialsHiddenStartRows = map[string]bool{
	// Playing somewhere else.
	"PS Remote Play":        true,
	xboxRemotePlayEntryName: true,
	moonlightEntryName:      true,
	cloudGamingEntryName:    true,
	steamEntryName:          true,
	// Stores and installers.
	portsStoreEntryName:  true,
	homebrewEntryName:    true,
	wasm4CartsEntryName:  true,
	chip8ShelfEntryName:  true,
	apkStoreEntryName:    true,
	minecraftEntryName:   true,
	windowsAppsEntryName: true,
	portMasterEntryName:  true,
	pico8SploreEntryName: true,
	// The power tools and the extras.
	"JukaLinux":         true,
	"Evergreen":         true,
	"Network tools":     true,
	"Screen Share":      true,
	"Voice command":     true,
	"Recent screens":    true,
	"Commands":          true,
	"Curation Hub":      true,
	"Smart Home":        true,
	"Stick Calibration": true,
	artManagerEntryName: true,
	devCheckEntryName:   true,
}

// essentialsStartMenu is startMenuGroups' hook: while Essentials is on the
// extra rows go and the groups they emptied go with them. It runs before
// Kid/Kiosk mode's own filter (uimode.go), so Unlock is still added to
// Device afterwards.
func essentialsStartMenu(config *Config, groups []startMenuGroup) []startMenuGroup {
	if !essentialsOn(config) {
		return groups
	}
	out := make([]startMenuGroup, 0, len(groups))
	for _, g := range groups {
		items := make([]startMenuEntry, 0, len(g.items))
		for _, e := range g.items {
			if !essentialsHiddenStartRows[e.name] {
				items = append(items, e)
			}
		}
		if len(items) == 0 {
			continue
		}
		g.items = items
		out = append(out, g)
	}
	return out
}
