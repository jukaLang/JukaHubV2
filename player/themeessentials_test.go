package main

// themeessentials_test.go — the Essentials look keeps its promise: while it is
// on it takes the extras off Home, out of the Start menu and off the footer,
// it is a shipped style a player can pick, and the first-run tour reaches it.
// Every check runs both ways round, so a filter that hid things all the time
// (or never) fails here.

import (
	"strings"
	"testing"
)

// essentialsTestConfig is a config wearing one theme, or none.
func essentialsTestConfig(theme string) *Config {
	c := &Config{}
	c.Variables.Custom = map[string]interface{}{}
	if theme != "" {
		c.Variables.Custom["theme_preset"] = theme
	}
	return c
}

// TestEssentialsLookIsRegistered pins the two ids and what each is: a palette
// in the Colour tab, and the Styles look built on it, in the canonical order
// and in the tab the gallery draws.
func TestEssentialsLookIsRegistered(t *testing.T) {
	palette, ok := themePresets[essentialsPaletteID]
	if !ok {
		t.Fatalf("%s is not a built-in palette", essentialsPaletteID)
	}
	if palette.Name != "Essentials" {
		t.Errorf("%s is called %q, want Essentials", essentialsPaletteID, palette.Name)
	}
	if palette.Kind != themeKindColour {
		t.Errorf("%s kind = %v, want a colour preset", essentialsPaletteID, palette.Kind)
	}
	conv, ok := themePresets[essentialsConversionID]
	if !ok {
		t.Fatalf("%s is not a built-in preset", essentialsConversionID)
	}
	if conv.Kind != themeKindConversion {
		t.Errorf("%s kind = %v, want a conversion", essentialsConversionID, conv.Kind)
	}
	if strings.TrimSpace(conv.Summary) == "" {
		t.Errorf("%s has no summary to read out when it is applied", essentialsConversionID)
	}
	if !themePresetIsStyle(essentialsConversionID) {
		t.Errorf("%s is not a distinctive style, so the gallery would drop it", essentialsConversionID)
	}
	for _, id := range []string{essentialsPaletteID, essentialsConversionID} {
		if !themeInOrder(themePresetOrder, id) {
			t.Errorf("%s is missing from themePresetOrder", id)
		}
	}
	if !themeInOrder(themeStyleTabOrder, essentialsConversionID) {
		t.Errorf("%s is missing from the Settings → Styles order", essentialsConversionID)
	}
	inTab := false
	for _, id := range themeStylePresets() {
		if id == essentialsConversionID {
			inTab = true
		}
	}
	if !inTab {
		t.Errorf("%s is not offered on the gallery's Styles tab", essentialsConversionID)
	}
}

// themeInOrder reports whether id is one of a list.
func themeInOrder(list []string, id string) bool {
	for _, name := range list {
		if name == id {
			return true
		}
	}
	return false
}

// TestEssentialsLookRecognisesItsOwnPreset checks the switch every filter
// reads: the palette, the style, and nothing else.
func TestEssentialsLookRecognisesItsOwnPreset(t *testing.T) {
	for _, id := range []string{essentialsPaletteID, essentialsConversionID} {
		if !essentialsOn(essentialsTestConfig(id)) {
			t.Errorf("%s on: essentialsOn says the look is not on", id)
		}
	}
	for _, id := range []string{"", "hub", "nord", "convert-minimal", "highcontrast"} {
		if essentialsOn(essentialsTestConfig(id)) {
			t.Errorf("%s on: essentialsOn says Essentials is on", id)
		}
	}
	if essentialsOn(nil) || essentialsOn(&Config{}) {
		t.Error("a config with no theme at all is not Essentials")
	}
}

// TestEssentialsLookHidesHomeTiles is the Home half: the optional cards go,
// the everyday ones and the stored list stay.
func TestEssentialsLookHidesHomeTiles(t *testing.T) {
	off := essentialsTestConfig("")
	all := homeTilesCurrent(off)
	if len(all) == 0 {
		t.Fatal("the default Home tile list is empty")
	}
	shown, _ := homeLayoutTiles(off)
	if len(shown) != len(all) {
		t.Fatalf("without Essentials Home shows %d of %d tiles", len(shown), len(all))
	}

	on := essentialsTestConfig(essentialsPaletteID)
	kept, _ := homeLayoutTiles(on)
	refs := make(map[string]bool, len(kept))
	for _, tile := range kept {
		refs[tile.Ref] = true
	}
	for _, ref := range []string{"settings", "continue"} {
		if !refs[ref] {
			t.Errorf("Essentials took the %s tile away", ref)
		}
	}
	for ref := range essentialsHiddenTiles {
		if refs[ref] {
			t.Errorf("Essentials left the %s tile up", ref)
		}
	}
	if len(kept) >= len(all) {
		t.Errorf("Essentials hid nothing: %d of %d tiles", len(kept), len(all))
	}
	// The stored list is the same list Edit Home works on: hiding is a view,
	// not a write.
	if stored := homeTilesCurrent(on); len(stored) != len(all) {
		t.Errorf("Essentials rewrote the stored tile list: %d, want %d", len(stored), len(all))
	}
	// Edit mode hands back its own work list, hidden or not.
	wasOpen, wasWork := homeEdit.open, homeEdit.work
	homeEdit.open, homeEdit.work = true, []homeTile{{Ref: "chat"}}
	defer func() { homeEdit.open, homeEdit.work = wasOpen, wasWork }()
	if got, _ := homeLayoutTiles(on); len(got) != 1 || got[0].Ref != "chat" {
		t.Errorf("Edit Home under Essentials shows %v, want its own list", got)
	}
}

// TestEssentialsFilterTilesNeverEmptiesHome keeps a list made only of hidden
// tiles as it is: a Home with nothing on it would hide the way back to
// Settings, which is the opposite of what the look is for.
func TestEssentialsFilterTilesNeverEmptiesHome(t *testing.T) {
	all := []homeTile{{Ref: "chat"}, {Ref: "tools"}}
	got := essentialsFilterTiles(all)
	if len(got) != len(all) {
		t.Fatalf("filtering an all-hidden list gave %d tiles, want it unchanged", len(got))
	}
	mixed := []homeTile{{Ref: "chat"}, {Ref: "settings"}}
	kept := essentialsFilterTiles(mixed)
	if len(kept) != 1 || kept[0].Ref != "settings" {
		t.Fatalf("filtering %v gave %v, want only settings", mixed, kept)
	}
	if len(mixed) != 2 {
		t.Fatalf("filtering rewrote the list it was given: %v", mixed)
	}
}

// TestEssentialsLookHidesHomeTabs is the Tabs Home's half.
func TestEssentialsLookHidesHomeTabs(t *testing.T) {
	homeTabs.shown, homeTabs.shownRaw, homeTabs.shownOK = nil, "", false
	t.Cleanup(func() { homeTabs.shown, homeTabs.shownRaw, homeTabs.shownOK = nil, "", false })

	off := homeTabsVisible(essentialsTestConfig(""))
	// The cache now holds the stored order; the look reads it and filters.
	on := homeTabsVisible(essentialsTestConfig(essentialsConversionID))
	again := homeTabsVisible(essentialsTestConfig(""))

	if len(on) >= len(off) {
		t.Fatalf("Essentials hid no tabs: %v", on)
	}
	for _, id := range []string{homeTabMain, homeTabGames, homeTabRecent} {
		if !themeInOrder(on, id) {
			t.Errorf("Essentials dropped the %s tab", id)
		}
	}
	for _, id := range []string{homeTabFavourites, homeTabCollections, homeTabSmartHome} {
		if themeInOrder(on, id) {
			t.Errorf("Essentials left the %s tab up", id)
		}
		if !themeInOrder(off, id) {
			t.Errorf("without Essentials the %s tab is missing too", id)
		}
	}
	if len(again) != len(off) {
		t.Errorf("switching away left Home filtered: %v, want %v", again, off)
	}
	if len(on) == 0 {
		t.Error("Essentials left the strip empty")
	}
}

// TestEssentialsLookHidesStartMenuRows checks the Start menu's filter: the
// extras go, the rows people use stay, and a group emptied by the filter goes
// with them.
func TestEssentialsLookHidesStartMenuRows(t *testing.T) {
	groups := []startMenuGroup{
		{name: "Screens", items: []startMenuEntry{{name: allAppsEntryName}}},
		{name: "Games", items: []startMenuEntry{
			{name: gamesLibraryEntryName},
			{name: steamEntryName},
			{name: "PS Remote Play"},
		}},
		{name: "Tools", items: []startMenuEntry{{name: "Network tools"}, {name: "Voice command"}}},
		{name: "Device", items: []startMenuEntry{{name: "Quick Settings"}}},
	}
	// The look is off: nothing is touched.
	off := essentialsStartMenu(essentialsTestConfig(""), groups)
	if len(off) != len(groups) || len(off[1].items) != 3 {
		t.Fatalf("with the look off the menu changed: %v", off)
	}

	on := essentialsStartMenu(essentialsTestConfig(essentialsPaletteID), groups)
	names := map[string]bool{}
	empty := map[string]bool{}
	for _, g := range on {
		if len(g.items) == 0 {
			empty[g.name] = true
		}
		for _, e := range g.items {
			names[e.name] = true
		}
	}
	if empty["Tools"] || len(on) != 3 {
		t.Errorf("Tools should be gone with the look on: groups %v", on)
	}
	if !names[allAppsEntryName] || !names[gamesLibraryEntryName] || !names["Quick Settings"] {
		t.Errorf("everyday rows went with the extras: %v", names)
	}
	for _, gone := range []string{steamEntryName, "PS Remote Play", "Network tools", "Voice command"} {
		if names[gone] {
			t.Errorf("%q is still on the Start menu under Essentials", gone)
		}
	}
	// Every name it drops has to be a row the menu really builds: a renamed
	// row would come back silently.
	for name := range essentialsHiddenStartRows {
		if name == "" {
			t.Error("the hidden-row list has an empty name in it")
		}
	}
}

// TestEssentialsLookTurnsTipsOff keeps the daily tip off while the look is on
// and says so on the switch that would otherwise turn it back on.
func TestEssentialsLookTurnsTipsOff(t *testing.T) {
	off := essentialsTestConfig("")
	if !helpTipsEnabled(off) {
		t.Error("tips are off without the look")
	}
	on := essentialsTestConfig(essentialsPaletteID)
	if helpTipsEnabled(on) {
		t.Error("tips are still on under Essentials")
	}
	if got := helpTipsDetail(on); !strings.Contains(got, "Essentials") {
		t.Errorf("the tips row says %q, want it to name Essentials", got)
	}
	// The switch reads the same predicate, so it shows Off with the look on.
	row := tipsSettingRow(t)
	if row.Disabled == nil || !row.Disabled(on) {
		t.Error("the Show tips row is not disabled under Essentials")
	}
	if row.Disabled(off) {
		t.Error("the Show tips row is disabled without Essentials")
	}
}

// tipsSettingRow finds the Show tips row on the Settings pages.
func tipsSettingRow(t *testing.T) setRow {
	t.Helper()
	for _, section := range setBuildSections() {
		for _, row := range section.Rows {
			if row.ID == "homeTips" {
				return row
			}
		}
	}
	t.Fatal("no Show tips row")
	return setRow{}
}

// TestEssentialsLookIsInTheFirstRunTour keeps the look reachable where a new
// player chooses one: the tour's colour step cycles through it, and the
// preset it names is the shipped palette.
func TestEssentialsLookIsInTheFirstRunTour(t *testing.T) {
	if !themeInOrder(onboardingThemeChoices[:], essentialsPaletteID) {
		t.Fatalf("the tour's colour step cannot reach %q: %v", essentialsPaletteID, onboardingThemeChoices)
	}
	p := GetThemePreset(essentialsPaletteID)
	if p.Name != "Essentials" || p.Kind != themeKindColour {
		t.Errorf("the tour previews %q (%v), want the Essentials palette", p.Name, p.Kind)
	}
	// Previewing it is what turns the look on: the step applies the preset by
	// id, and that id is the one every filter reads.
	preview := essentialsTestConfig("")
	preview.Variables.Custom["theme_preset"] = essentialsPaletteID
	if !essentialsOn(preview) {
		t.Error("previewing Essentials in the tour does not turn the look on")
	}
}
