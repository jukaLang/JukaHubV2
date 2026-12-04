package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/ttf"
)

// overlay_measure_test.go — one real-font table for every overlay card's text
// slot, at the Smart Pro's 1280×720 and the smaller 640×480 geometry.
//
// A slot is either one that must hold its longest string whole — a label, a
// value, a title or a footer line — or one the layout lets ellipsize (a game's
// title, a section name in a fixed rail, a network theme's byline): every such
// row asserts the drawn ellipsis fits the measured room, a check that fails
// the moment a slot shrinks or ellipsize runs past its room.
//
// The string for a slot is the widest the catalogue can hand it: the English
// string the code writes, or any shipped language's translation of it in
// i18n/*.json, whichever measures wider, because that is the string the
// frame draws. Values that are not catalogue keys (a game's title, a theme's
// byline, a relative time) are measured as written.
//
// The room comes from the same helpers the renderers call (overlayCardWidth,
// overlayRowIn, overlayTextRoom, overlayRowTextWidth, overlayHintLine,
// startMenuItemRowWidth, startMenuItemRooms, themeCommunityRowTextRoom,
// raOverviewColumns, raRecentRowWidth, raProgressRowWidth, raSettingsRowWidth,
// setuiRailWidth, setuiRailTextRoom), so a card that clips a label, drops a
// badge or cuts its way out at either resolution fails here with the slot
// named. The font is the repo's own Inter-Regular.ttf at the size the screens
// really draw: every overlay panel takes `getCachedFont(config, "small")`, and
// the shipped config sets no "small" entry, so the role falls back to 24 px
// (core.go's font cache default) — not the 20 pt an earlier comment assumed.
const overlayMeasureSize = 24

// overlayCatalogueLanguages are the shipped catalogues (i18n/<code>.json):
// every one of them draws in place of English when it is picked.
var overlayCatalogueLanguages = []string{"de", "es", "fr", "it", "ja", "ko", "pt-BR", "ru", "uk", "zh-CN"}

// overlayCatalogueStrings is every shipped catalogue, parsed once: the table
// asks for hundreds of strings, and re-reading ten JSON files per string made
// the check slower than the screens it proves.
var overlayCatalogueStrings []map[string]json.RawMessage

// overlayCatalogues returns the parsed catalogues, loading them once.
func overlayCatalogues(t *testing.T) []map[string]json.RawMessage {
	t.Helper()
	if overlayCatalogueStrings != nil {
		return overlayCatalogueStrings
	}
	for _, code := range overlayCatalogueLanguages {
		data, err := uiCatalogFiles.ReadFile("i18n/" + code + ".json")
		if err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		var file uiCatalogFile
		if err := json.Unmarshal(data, &file); err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		overlayCatalogueStrings = append(overlayCatalogueStrings, file.Strings)
	}
	return overlayCatalogueStrings
}

// overlaySlot is one overlay card's text slot: the English strings its main
// line can draw, what is drawn beside it (nothing when it has the row's whole
// width), the row the screen gives it and the room the shared helper leaves.
type overlaySlot struct {
	name   string
	labels []string
	beside []string
	rowW   func(screenW int32) int32
	room   func(rowW, besideW int32) int32
	// whole marks a slot that must hold its longest string whole: its room
	// is at least the measured string.
	whole bool
	// minRoom is the room the slot measured at the narrow geometry, so an
	// ellipsized slot that shrinks under it has lost its column.
	minRoom int32
	// keepsBeside marks the Start menu's badge: the beside element itself
	// must be drawn, through the same helper the renderer calls.
	keepsBeside bool
}

// overlayScreen is one shipped geometry.
type overlayScreen struct {
	name          string
	width, height int32
}

// overlayWidth is the shipped 24 px width of s.
func overlayWidth(font *ttf.Font, s string) int32 {
	w, _, _ := font.SizeUTF8(s)
	return int32(w)
}

// overlayLongestString is the widest string the catalogue hands the slot for
// english: the English string itself or any language's translation of it,
// whichever measures wider. A counted key's object form gives its widest
// category; a value that is not a catalogue key (a game's name, a snapshot's
// label) is measured as written.
func overlayLongestString(t *testing.T, font *ttf.Font, english string) string {
	t.Helper()
	catalogues := overlayCatalogues(t)
	best, bestW := english, overlayWidth(font, english)
	for _, strings := range catalogues {
		raw, ok := strings[english]
		if !ok {
			continue
		}
		translated := ""
		if err := json.Unmarshal(raw, &translated); err != nil {
			var plurals map[string]string
			if err := json.Unmarshal(raw, &plurals); err != nil {
				continue
			}
			for _, form := range plurals {
				if w := overlayWidth(font, form); w > overlayWidth(font, translated) {
					translated = form
				}
			}
		}
		if w := overlayWidth(font, translated); translated != "" && w > bestW {
			best, bestW = translated, w
		}
	}
	return best
}

// TestOverlayTextSlotsHoldTheirCatalogueString is the one measurement table:
// every whole-fit slot holds its longest real catalogue string at 1280×720 and
// 640×480, every ellipsized slot's drawn text fits its measured room, the
// Start menu keeps its state badge on both, the GAME PROGRESS row keeps its
// count wherever the row can carry it, every footer keeps its way out, and the
// shared helpers' own arithmetic (the insets, the beside element, the gap, the
// 24 px floor and the two columns) is pinned here rather than in separate
// tests of one formula.
func TestOverlayTextSlotsHoldTheirCatalogueString(t *testing.T) {
	legibleTestInitFonts(t)
	font := loadCachedFont(homeUIFontFile, overlayMeasureSize)
	if font == nil {
		t.Fatalf("load %s at %d px", homeUIFontFile, overlayMeasureSize)
	}

	screens := []overlayScreen{
		{name: "1280×720", width: 1280, height: 720},
		{name: "640×480", width: 640, height: 480},
	}
	hubHints := []string{
		hintLine(FooterHint{Button: "A", Label: "Read"}), hintLine(FooterHint{Button: "A", Label: "Inspect"}),
		hintLine(FooterHint{Button: "A", Label: "Browse"}), hintLine(FooterHint{Button: "A", Label: "Wait"}),
		hintLine(FooterHint{Button: "A", Label: "Install"}), hintLine(FooterHint{Button: "A", Label: "Export"}),
		hintLine(FooterHint{Button: "A", Label: "Open"}), hintLine(FooterHint{Button: "A", Label: "Toggle"}),
	}
	slots := []overlaySlot{
		{
			name: "community hub row value",
			labels: []string{"Install from <data>/plugin-catalog", "Show a phone picture fullscreen",
				"Optional downloads you list", "Free Windows programs to try",
				"PS1 · Dreamcast · Saturn", "Read from <data>/reference",
				"Describe the problem", "Redacted support report", "Back to the app", "Changelog"},
			beside: hubHints,
			rowW:   func(screenW int32) int32 { return overlayRowIn(overlayCardWidth(screenW, 760, 40)) },
			room:   overlayRowTextWidth,
			whole:  true,
		},
		{
			name: "curation hub row label",
			labels: []string{"Nothing to vote on yet", "Scanning the ROM library…", "Compatibility votes",
				"UI & theme profiles", "Community feed", "Apply essentials", "Capture this setup",
				"Import folder", "Submit votes", "Refresh", "Close", "Back"},
			beside:  []string{"Back to the app", "Curation Hub", "▲ voted", "On", "Off"},
			rowW:    func(screenW int32) int32 { return overlayRowIn(overlayCardWidth(screenW, 880, 48)) },
			room:    overlayRowTextWidth,
			minRoom: 272,
		},
		{
			name:   "curation hub row value",
			labels: []string{"Back to the app", "Curation Hub", "▲ voted", "On", "Off"},
			rowW:   func(screenW int32) int32 { return overlayRowIn(overlayCardWidth(screenW, 880, 48)) },
			room:   overlayRowTextWidth,
			whole:  true,
		},
		{
			name: "save manager row label",
			labels: []string{"Phone resume bundle", "No snapshots yet", "Snapshot now", "Restore latest",
				"Browse snapshots", "Time Machine", "Save folders", "Syncthing", "Refresh",
				"No saves found", "Start a game once, then refresh."},
			beside: []string{"Per game"},
			rowW:   func(screenW int32) int32 { return overlayRowIn(overlayCardWidth(screenW, 860, 48)) },
			room:   overlayRowTextWidth,
			whole:  true,
		},
		{
			name: "start menu item name",
			labels: []string{"Stick Calibration", "RetroAchievements", "PS Remote Play", "Liquid background",
				"Wi-Fi Networks", "Quit JukaHub", "Curation Hub", "Quick Settings", "Screen Share",
				"Voice command", "Recent screens", "Accessibility", "Save Manager", "Network tools",
				"Screenshot", "Sleep Screen", "Wallpapers", "Ambient", "Emulators", "Commands"},
			beside:      []string{"On", "Off", "Built-in", "Off · 12 trophies"},
			rowW:        startMenuItemRowWidth,
			keepsBeside: true,
		},
		{
			name:    "start menu group name",
			labels:  []string{"System", "Games", "Network", "Extras", "Devices", "Media"},
			rowW:    func(screenW int32) int32 { return startMenuGroupW },
			room:    func(rowW, besideW int32) int32 { return overlayTextRoom(rowW, 44, 8, 0) },
			minRoom: 106,
		},
		{
			name:   "theme library row name",
			labels: []string{"midnight", "Community theme", "No themes yet"},
			beside: []string{"A install", "Installed", "Reserved id"},
			rowW:   func(screenW int32) int32 { return overlayRowIn(overlayCardWidth(screenW, 880, 40)) },
			room:   themeCommunityRowTextRoom,
			whole:  true,
		},
		{
			name:   "theme library row byline",
			labels: []string{"by community · dark, minimal", "by sundown · oled, retro, grid"},
			beside: []string{"A install", "Installed", "Reserved id"},
			rowW:   func(screenW int32) int32 { return overlayRowIn(overlayCardWidth(screenW, 880, 40)) },
			room:   themeCommunityRowTextRoom,
			// Network text: bounded by no catalogue, so it ellipsizes.
			minRoom: 284,
		},
		{
			name:    "retroachievements recent title",
			labels:  []string{"Waiting for the first sync", "Syncing…", "Fetching completion progress…"},
			beside:  []string{"HC · 1y 2m", "999d"},
			rowW:    func(screenW int32) int32 { return raRecentRowWidth(overlayCardWidth(screenW, 1120, 32)) },
			room:    func(rowW, besideW int32) int32 { return overlayTextRoom(rowW, 56, 12, besideW) },
			minRoom: 96,
		},
		{
			name:   "retroachievements relative time",
			labels: []string{"now", "5m", "2d", "1y 2m", "HC · 1y 2m"},
			rowW:   func(screenW int32) int32 { return raRecentRowWidth(overlayCardWidth(screenW, 1120, 32)) },
			room:   func(rowW, besideW int32) int32 { return rowW },
			whole:  true,
		},
		{
			name:   "retroachievements progress label",
			labels: []string{"Mastered"},
			rowW:   func(screenW int32) int32 { return raProgressRowWidth(overlayCardWidth(screenW, 1120, 32)) },
			room:   func(rowW, besideW int32) int32 { return rowW },
			whole:  true,
		},
		{
			name:    "retroachievements presence line",
			labels:  []string{"Playing: Half-Life 2", "Playing: The Legend of Zelda: Ocarina of Time"},
			rowW:    func(screenW int32) int32 { return overlayCardWidth(screenW, 1120, 32) },
			room:    func(rowW, besideW int32) int32 { return overlayTextRoom(rowW, 52, 60, 0) },
			minRoom: 496,
		},
		{
			name:   "retroachievements account value",
			labels: []string{"Not set", "Scan a code, type both on your phone", "Create or copy your Web API key at retroachievements.org/settings → Keys."},
			beside: []string{hintLine(FooterHint{Button: "A", Label: "Show code"}), hintLine(FooterHint{Button: "A", Label: "Edit"})},
			rowW:   func(screenW int32) int32 { return raSettingsRowWidth(overlayCardWidth(screenW, 1120, 32) - 240) },
			room:   overlayRowTextWidth,
			// A help sentence is not bounded by the catalogue.
			minRoom: 126,
		},
		{
			name:    "settings rail title",
			labels:  []string{"Games & emulators", "Backup & restore", "Accessibility", "Appearance", "Network", "Accounts", "Storage", "Privacy", "About", "Controls"},
			rowW:    setuiRailWidth,
			room:    func(rowW, besideW int32) int32 { return setuiRailTextRoom(rowW) },
			minRoom: 134,
		},
	}
	for _, screen := range screens {
		for _, slot := range slots {
			rowW := slot.rowW(screen.width)
			besideW, beside := int32(0), ""
			for _, b := range slot.beside {
				if w := overlayWidth(font, overlayLongestString(t, font, b)); w > besideW {
					beside, besideW = overlayLongestString(t, font, b), w
				}
			}
			label, labelW := "", int32(0)
			for _, english := range slot.labels {
				longest := overlayLongestString(t, font, english)
				if w := overlayWidth(font, longest); w > labelW {
					label, labelW = longest, w
				}
			}
			if slot.keepsBeside {
				// The Start menu's badge: the same helper the renderer calls
				// must keep it drawn and leave a readable name beside it.
				room, drawn := startMenuItemRooms(rowW, besideW)
				t.Logf("%s: %s row %d px, badge %q %d px, name room %d px, longest name %q %d px",
					screen.name, slot.name, rowW, beside, besideW, room, label, labelW)
				if !drawn {
					t.Errorf("%s: %s dropped its %q badge (%d px beside a %d px row)", screen.name, slot.name, beside, besideW, rowW)
				}
				if room < 48 {
					t.Errorf("%s: %s name room %d px is under the 48 px floor", screen.name, slot.name, room)
				}
				if w := overlayWidth(font, ellipsize(font, label, room)); w > room {
					t.Errorf("%s: %s drew %d px of name in a %d px room", screen.name, slot.name, w, room)
				}
				continue
			}
			room := slot.room(rowW, besideW)
			t.Logf("%s: %s row %d px, beside %q %d px, room %d px, longest string %q %d px",
				screen.name, slot.name, rowW, beside, besideW, room, label, labelW)
			if slot.whole {
				if room < labelW {
					t.Errorf("%s: %s room %d px cannot hold %q %d px (row %d, beside %d)",
						screen.name, slot.name, room, label, labelW, rowW, besideW)
				}
				continue
			}
			if w := overlayWidth(font, ellipsize(font, label, room)); w > room {
				t.Errorf("%s: %s drew %d px of text in a %d px room", screen.name, slot.name, w, room)
			}
			if slot.minRoom > 0 && room < slot.minRoom {
				t.Errorf("%s: %s room %d px shrank under the measured %d px", screen.name, slot.name, room, slot.minRoom)
			}
		}

		footers := []struct {
			name    string
			cardW   int32
			hints   []FooterHint
			mayDrop []int
		}{
			{"community hub", overlayCardWidth(screen.width, 760, 40), []FooterHint{
				{Button: "A", Label: "Select"}, {Button: "L / R", Label: "Page 1-4 of 11"},
				{Button: "B", Label: "Close"}}, []int{1}},
			{"curation hub", overlayCardWidth(screen.width, 880, 48), []FooterHint{
				{Button: "A", Label: "Apply"}, {Button: "X", Label: "Delete Saved"},
				{Button: "Y", Label: "Export"}, {Button: "L / R", Label: "Page 1-4 of 11"},
				{Button: "B", Label: "Back"}}, []int{2, 3}},
			{"theme library", overlayCardWidth(screen.width, 880, 40), []FooterHint{
				{Button: "A", Label: "Install"}, {Button: "X", Label: "Details"},
				{Button: "Y", Label: "Refresh"}, {Button: "L / R", Label: "Page 1-4 of 11"},
				{Button: "B", Label: "Close"}}, []int{2, 3}},
			{"save manager", overlayCardWidth(screen.width, 860, 48), []FooterHint{
				{Button: "A", Label: "Open"}, {Button: "L / R", Label: "Page 1-4 of 11"},
				{Button: "B", Label: "Close"}}, []int{1}},
			{"retroachievements", overlayCardWidth(screen.width, 1120, 32), []FooterHint{
				{Button: "D-Pad", Label: "Navigate"}, {Button: "X", Label: "Settings"},
				{Button: "Y", Label: "Refresh"}, {Button: "L / R", Label: "Column"},
				{Button: "B", Label: "Close"}}, []int{0, 3, 2}},
		}
		for _, footer := range footers {
			translated := make([]FooterHint, 0, len(footer.hints))
			for _, hint := range footer.hints {
				translated = append(translated, FooterHint{
					Button: hint.Button, Label: overlayLongestString(t, font, hint.Label)})
			}
			droppable := make([]FooterHint, 0, len(footer.mayDrop))
			for _, i := range footer.mayDrop {
				droppable = append(droppable, translated[i])
			}
			maxW := footer.cardW - 2*OverlayPadX
			line := overlayHintLine(font, maxW, translated, droppable)
			if w := overlayWidth(font, line); w > maxW {
				t.Errorf("%s: %s footer %d px cannot fit its %d px line", screen.name, footer.name, maxW, w)
			}
			if len(translated) > 1 {
				// The way out is never the hint that gives way: a narrow card
				// keeps the last hint whole instead of cutting it.
				last := translated[len(translated)-1]
				if !containsLine(line, last.Label) {
					t.Errorf("%s: %s footer dropped its way out %q from %q", screen.name, footer.name, last.Label, line)
				}
			}
			t.Logf("%s: %s footer %d px, line %q %d px", screen.name, footer.name, maxW, line, overlayWidth(font, line))
		}
	}

	// The GAME PROGRESS row keeps its count wherever the row can carry it: the
	// full label on the 1280 card, the count alone on the 640 one (the bar's
	// fill is still the percentage), the word for a full set, and the
	// percentage alone only for a 0/0 set, which has nothing to count.
	for _, screen := range screens {
		rowW := raProgressRowWidth(overlayCardWidth(screen.width, 1120, 32))
		cases := []struct {
			pct, awarded, max int
			keeps             string
			want              string
		}{
			{42, 420, 1000, "/1000", ""},
			{99, 999, 1000, "/1000", ""},
			{100, 1000, 1000, "Mastered", "Mastered"},
			{0, 0, 0, "0%", "0%"},
		}
		for _, c := range cases {
			label := raProgressLayout(font, c.pct, c.awarded, c.max, rowW)
			t.Logf("%s: progress %d/%d label %q in row %d px", screen.name, c.awarded, c.max, label, rowW)
			if w := overlayWidth(font, label); w > rowW-20 {
				t.Errorf("%s: progress label %q %d px overflows its %d px row", screen.name, label, w, rowW)
			}
			if !strings.Contains(label, c.keeps) {
				t.Errorf("%s: progress %d/%d lost %q: %q", screen.name, c.awarded, c.max, c.keeps, label)
			}
			if c.want != "" && label != c.want {
				t.Errorf("%s: progress %d/%d reads %q, want %q", screen.name, c.awarded, c.max, label, c.want)
			}
			if room := overlayRowTextRoom(rowW, 10, overlayWidth(font, label)); room < 24 {
				t.Errorf("%s: progress %q leaves the title %d px", screen.name, label, room)
			}
		}
	}

	// The shared arithmetic itself, folded here from the three one-formula
	// tests: the 16 px insets, the beside element and its gap, the general
	// inset pair and the 24 px floor.
	const rowW = 712
	if got, want := overlayRowTextWidth(rowW, 0), int32(rowW-32); got != want {
		t.Errorf("a row with nothing beside it gives its line %d px, want %d", got, want)
	}
	if got, want := overlayRowTextWidth(rowW, 120), int32(rowW-32-120-12); got != want {
		t.Errorf("a row with a 120 px neighbour gives its line %d px, want %d", got, want)
	}
	if got, want := overlayRowTextRoom(700, 10, 100), int32(700-20-100-12); got != want {
		t.Errorf("a 700 px row with 10 px insets leaves %d px, want %d", got, want)
	}
	if got := overlayRowTextRoom(140, 10, 100); got < 24 {
		t.Errorf("a narrow row leaves %d px, want the 24 px floor", got)
	}
	if got, want := overlayCardWidth(1280, 1120, 32), int32(1120); got != want {
		t.Errorf("a 1280 px screen gives the card %d px, want %d", got, want)
	}
	if got, want := overlayCardWidth(640, 1120, 32), int32(608); got != want {
		t.Errorf("a 640 px screen gives the card %d px, want %d", got, want)
	}
	if got, want := overlayRowIn(1120), int32(1120-2*OverlayPadX); got != want {
		t.Errorf("a 1120 px card gives its rows %d px, want %d", got, want)
	}
	if left, right := raOverviewColumns(1120); left != 638 || right != 414 {
		t.Errorf("the overview splits into %d and %d px, want 638 and 414", left, right)
	}
}

// containsLine reports whether one hint's label is drawn in the footer line.
func containsLine(line, label string) bool {
	return label != "" && strings.Contains(line, label)
}
