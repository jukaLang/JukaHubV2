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
// Every width and room comes from the helper its renderer calls
// (overlayCardWidth, overlayRowIn, overlayTextRoom, overlayTitleRoom,
// overlayRowTextWidth, overlayHintLine, startMenuItemRowWidth,
// startMenuItemRooms, startMenuGroupRoom, themeCommunityRowTextRoom,
// raOverviewColumns, raRecentRowWidth, raRecentTitleRoom, raProgressRowWidth,
// raPresenceRoom, raSettingsRowWidth, setuiRailWidth, setuiRailTextRoom), so a
// screen and the table cannot disagree.
//
// The two faces are the ones the screens draw, resolved by the same calls:
// the name role "medium" (24 px) through getCachedFont, and the Start menu's
// caption role "small" at footerHintSize (16 px) through getFontSized — the
// badge is a pill, not a name, and measuring it at 24 px was 3× too wide
// (CHANGELOG "Built-in" 180 px at the wrong face, 51 px drawn). Accessibility
// text size and the legibility floor therefore apply where the renderer
// applies them.

// overlayMeasureFonts resolves the two faces the overlays draw with: the name
// role and the Start menu's caption role, exactly as renderStartMenu does.
func overlayMeasureFonts(t *testing.T) (name, badge *ttf.Font) {
	t.Helper()
	legibleTestInitFonts(t)
	config := &Config{}
	name, _ = getCachedFont(config, "medium")
	badge = getFontSized(config, "small", footerHintSize)
	if name == nil || badge == nil {
		t.Fatalf("resolve the medium and caption fonts")
	}
	return name, badge
}

// overlayCatalogueLanguages are the shipped catalogues (i18n/<code>.json):
// every one of them draws in place of English when it is picked.
var overlayCatalogueLanguages = []string{"ar", "de", "es", "fr", "it", "ja", "ko", "pt-BR", "ru", "uk", "zh-CN"}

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
	// is at least the measured string. Every other slot is the layout's to
	// ellipsize, and its row proves the drawn ellipsis fits the measured room.
	whole bool
}

// overlayScreen is one shipped geometry.
type overlayScreen struct {
	name          string
	width, height int32
}

// overlayWidth is the drawn width of s at font's size.
func overlayWidth(font *ttf.Font, s string) int32 {
	w, _, _ := font.SizeUTF8(s)
	return int32(w)
}

// overlayLongestString is the widest string the catalogue hands the slot for
// english: the English string itself or any language's translation of it,
// whichever measures wider. A counted key's object form gives its widest form;
// a value that is not a catalogue key (a game's name, a snapshot's label) is
// measured as written.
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
// Start menu keeps its state badge and still draws its name, the GAME PROGRESS
// row keeps its count wherever the row can carry it, every footer keeps its
// way out, and the shared helpers' own arithmetic (the insets, the beside
// element, the gap, the 24 px floor and the two columns) is pinned here
// rather than in separate tests of one formula.
func TestOverlayTextSlotsHoldTheirCatalogueString(t *testing.T) {
	font, badgeFont := overlayMeasureFonts(t)

	screens := []overlayScreen{
		{name: "1280×720", width: 1280, height: 720},
		{name: "640×480", width: 640, height: 480},
	}
	// The hints the Community hub draws right-aligned on its values (and
	// drops first on a narrow card), not an invented set: A Select, the paged
	// list's range and the way out (community.go).
	hubHints := []string{
		hintLine(FooterHint{Button: "A", Label: "Select"}),
		hintLine(FooterHint{Button: "L / R", Label: "Page 1-4 of 11"}),
		hintLine(FooterHint{Button: "B", Label: "Close"}),
	}
	// The values the Curation Hub draws beside a label: its status line, its
	// profile values and the way back.
	curationValues := []string{"Back to the app", "Curation Hub", "Community feed", "Built-in only",
		"Updated 12m ago", "dark · 110%", "3 voted", "12/12 ready", "file issues"}
	// The values the Save Manager draws beside a label: a snapshot time, a
	// resume file name and a count.
	saveValues := []string{"Per game", "None", "Today, 14:32", "Save game.sav", "12"}
	raTimes := []string{"now", "5m", "2d", "1y 2m", "HC · 1y 2m"}
	slots := []overlaySlot{
		{
			// The hub's label has its line to itself: the hint is on the
			// value's line, so nothing is drawn beside the label.
			name: "community hub row label",
			labels: []string{"Web API · 12.4k games", "Scanning the ROM library…", "Community hub",
				"Optional downloads you list", "Read from <data>/reference", "Back to the app"},
			rowW: func(screenW int32) int32 { return overlayRowIn(overlayCardWidth(screenW, 760, 40)) },
			room: func(rowW, besideW int32) int32 { return overlayRowTextWidth(rowW, 0) },
		},
		{
			// The value is network text (a catalog link), so the narrow row
			// ellipsizes it: the measured check found it 387 px against the
			// 291 px the paging hint leaves on the 640 card.
			name: "community hub row value",
			labels: []string{"Install from <data>/plugin-catalog", "Show a phone picture fullscreen",
				"Optional downloads you list", "Free Windows programs to try",
				"PS1 · Dreamcast · Saturn", "Read from <data>/reference",
				"Describe the problem", "Redacted support report", "Back to the app", "Changelog"},
			beside: hubHints,
			rowW:   func(screenW int32) int32 { return overlayRowIn(overlayCardWidth(screenW, 760, 40)) },
			room:   overlayRowTextWidth,
		},
		{
			// The curation label takes what the row's value leaves: the value
			// is the element drawn beside it, not the footer hint.
			name: "curation hub row label",
			labels: []string{"Nothing to vote on yet", "Scanning the ROM library…", "Compatibility votes",
				"UI & theme profiles", "Community feed", "Apply essentials", "Capture this setup",
				"Import folder", "Submit votes", "Refresh", "Close", "Back"},
			beside: curationValues,
			rowW:   func(screenW int32) int32 { return overlayRowIn(overlayCardWidth(screenW, 880, 48)) },
			room:   overlayRowTextWidth,
		},
		{
			name:   "curation hub row value",
			labels: []string{"Back to the app", "Curation Hub", "▲ voted", "On", "Off"},
			rowW:   func(screenW int32) int32 { return overlayRowIn(overlayCardWidth(screenW, 880, 48)) },
			room:   overlayRowTextWidth,
			whole:  true,
		},
		{
			// The save row's label takes what its value leaves: a snapshot
			// time or a resume file name is drawn beside it.
			name: "save manager row label",
			labels: []string{"Phone resume bundle", "No snapshots yet", "Snapshot now", "Restore latest",
				"Browse snapshots", "Time Machine", "Save folders", "Syncthing", "Refresh",
				"No saves found", "Start a game once, then refresh."},
			beside: saveValues,
			rowW:   func(screenW int32) int32 { return overlayRowIn(overlayCardWidth(screenW, 860, 48)) },
			room:   overlayRowTextWidth,
		},
		{
			// The name and the detail have the text column to themselves; only
			// the hint on the byline's line narrows it.
			name:   "theme library row name",
			labels: []string{"midnight", "Community theme", "No themes yet"},
			rowW:   func(screenW int32) int32 { return overlayRowIn(overlayCardWidth(screenW, 880, 40)) },
			room:   func(rowW, besideW int32) int32 { return themeCommunityRowTextRoom(rowW, 0) },
			whole:  true,
		},
		{
			name:   "theme library row byline",
			labels: []string{"by community · dark, minimal", "by sundown · oled, retro, grid"},
			beside: []string{"A install", "Installed", "Reserved id"},
			rowW:   func(screenW int32) int32 { return overlayRowIn(overlayCardWidth(screenW, 880, 40)) },
			room:   themeCommunityRowTextRoom,
		},
		{
			name:   "retroachievements recent title",
			labels: []string{"Waiting for the first sync", "Syncing…", "Fetching completion progress…"},
			beside: raTimes,
			rowW:   func(screenW int32) int32 { return raRecentRowWidth(overlayCardWidth(screenW, 1120, 32)) },
			room:   raRecentTitleRoom,
		},
		{
			name:   "retroachievements relative time",
			labels: raTimes,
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
			name:   "retroachievements presence line",
			labels: []string{"Playing Insider Preview", "Playing: Half-Life 2", "Playing: The Legend of Zelda: Ocarina of Time"},
			rowW:   func(screenW int32) int32 { return overlayCardWidth(screenW, 1120, 32) },
			room:   func(rowW, besideW int32) int32 { return raPresenceRoom(rowW) },
		},
		{
			name:   "retroachievements account value",
			labels: []string{"Not set", "Scan a code, type both on your phone", "Create or copy your Web API key at retroachievements.org/settings → Keys."},
			beside: []string{hintLine(FooterHint{Button: "A", Label: "Show code"}), hintLine(FooterHint{Button: "A", Label: "Edit"})},
			rowW:   func(screenW int32) int32 { return raSettingsRowWidth(overlayCardWidth(screenW, 1120, 32) - 240) },
			room:   overlayRowTextWidth,
		},
		{
			name:   "settings rail title",
			labels: []string{"Games & emulators", "Backup & restore", "Accessibility", "Appearance", "Network", "Accounts", "Storage", "Privacy", "About", "Controls"},
			rowW:   setuiRailWidth,
			room:   func(rowW, besideW int32) int32 { return setuiRailTextRoom(rowW) },
		},
	}
	for _, screen := range screens {
		for _, slot := range slots {
			rowW := slot.rowW(screen.width)
			beside, besideW := "", int32(0)
			for _, english := range slot.beside {
				// A beside value is a catalogue string too (a curation status, a
				// row's date): a wider translation is the drawn one.
				longest := overlayLongestString(t, font, english)
				if w := overlayWidth(font, longest); w > besideW {
					beside, besideW = longest, w
				}
			}
			label, labelW := "", int32(0)
			for _, english := range slot.labels {
				longest := overlayLongestString(t, font, english)
				if w := overlayWidth(font, longest); w > labelW {
					label, labelW = longest, w
				}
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
		}

		// The Start menu draws its badge at the hint size (16 px) while the
		// name uses the 24 px body role, so the badge is measured at the face
		// it is drawn with. The badge stays for every string the menu builds
		// (startmenu.go: "Built-in", setOnOff, mailcalMenuBadge, a trophy's
		// "12/101"), and the name is ellipsized to the room it leaves.
		rowW := startMenuItemRowWidth(screen.width)
		badges := []string{"Built-in", "On", "Off", "12/101", "3/57"}
		names := []string{"Gestion des sauvegardes", "Sichern & Wiederherstellen", "Дополнительно",
			"Community theme", "Screens", "Plugins", "Device", "Toolbox"}
		for _, badge := range badges {
			badgeW := overlayWidth(badgeFont, badge)
			room, drawn := startMenuItemRooms(rowW, badgeW)
			t.Logf("%s: start menu badge %q %d px in row %d px, name room %d px, drawn %v",
				screen.name, badge, badgeW, rowW, room, drawn)
			if !drawn {
				t.Errorf("%s: Start menu dropped its %q badge (%d px) in a %d px row",
					screen.name, badge, badgeW, rowW)
			}
			if room < 48 {
				t.Errorf("%s: Start menu name room %d px is under the 48 px floor", screen.name, room)
			}
			for _, name := range names {
				if w := overlayWidth(font, ellipsize(font, name, room)); w > room {
					t.Errorf("%s: Start menu drew %d px of %q in a %d px room", screen.name, w, name, room)
				}
			}
		}
		// A translation one word longer than any shipped name: the drawn
		// ellipsis stays inside the room and the badge is still drawn.
		longer := "Gestion des sauvegardes · Controls"
		room, drawn := startMenuItemRooms(rowW, overlayWidth(badgeFont, "Built-in"))
		clipped := ellipsize(font, longer, room)
		t.Logf("%s: start menu longer name %q drawn %q %d px in a %d px room, badge %v",
			screen.name, longer, clipped, overlayWidth(font, clipped), room, drawn)
		if !drawn {
			t.Errorf("%s: Start menu dropped the badge beside a name that needs ellipsizing", screen.name)
		}
		if w := overlayWidth(font, clipped); w > room {
			t.Errorf("%s: Start menu drew %d px of a long name in a %d px room", screen.name, w, room)
		}
		if clipped == longer {
			t.Errorf("%s: Start menu drew %q whole in a %d px room", screen.name, longer, room)
		}

		// A group rail row ellipsizes its name to the row less the glyph
		// column and margin (startMenuGroupRoom, the renderer's own call).
		groupW := startMenuGroupRoom(startMenuGroupW)
		groupName := overlayLongestString(t, font, "Community theme")
		t.Logf("%s: start menu group row %d px, name room %d px, longest name %q %d px",
			screen.name, startMenuGroupW, groupW, groupName, overlayWidth(font, groupName))
		if w := overlayWidth(font, ellipsize(font, groupName, groupW)); w > groupW {
			t.Errorf("%s: start menu group name drew %d px in a %d px room", screen.name, w, groupW)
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
				if !strings.Contains(line, last.Label) || last.Label == "" {
					t.Errorf("%s: %s footer dropped its way out %q from %q", screen.name, footer.name, last.Label, line)
				}
			}
			t.Logf("%s: %s footer %d px, line %q %d px", screen.name, footer.name, maxW, line, overlayWidth(font, line))
		}
	}

	// The GAME PROGRESS row keeps its count wherever the row can carry it: the
	// full label on the 1280 card, the count alone on the 640 one (the bar's
	// fill is still the percentage), the word for a full set, and the
	// percentage alone only for a 0/0 set, which has nothing to count. The
	// title keeps a column the row's label leaves (overlayTitleRoom, without
	// the drawing floor, so a wider label really fails here).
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
			labelW := overlayWidth(font, label)
			t.Logf("%s: progress %d/%d label %q %d px in row %d px, title room %d px",
				screen.name, c.awarded, c.max, label, labelW, rowW, overlayTitleRoom(rowW, labelW))
			if labelW > rowW-20 {
				t.Errorf("%s: progress label %q %d px overflows its %d px row", screen.name, label, labelW, rowW)
			}
			if !strings.Contains(label, c.keeps) {
				t.Errorf("%s: progress %d/%d lost %q: %q", screen.name, c.awarded, c.max, c.keeps, label)
			}
			if c.want != "" && label != c.want {
				t.Errorf("%s: progress %d/%d reads %q, want %q", screen.name, c.awarded, c.max, label, c.want)
			}
			if room := overlayTitleRoom(rowW, labelW); room < 24 {
				t.Errorf("%s: progress %q leaves the title %d px", screen.name, label, room)
			}
		}
	}

	// The shared arithmetic itself, folded here from the one-formula tests: the
	// 16 px insets, the beside element and its gap, the 10 px insets and the
	// 24 px floor, the card width, the list row inset and the two columns.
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
	if got := overlayRowTextRoom(140, 10, 100); got != 24 {
		t.Errorf("a row too narrow for its line leaves %d px, want the 24 px floor", got)
	}
	if got := overlayTitleRoom(140, 100); got != 8 {
		t.Errorf("the same row's title has %d px before the floor, want 8", got)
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
