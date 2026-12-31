package main

// videosheet_test.go — the settings sheet's pure parts: which rows a page has,
// which values count as changed, and the note under the list. The drawing and
// the presses read the same helpers, so these cases are the ones a real sheet
// uses.

import (
	"strings"
	"testing"
)

// TestVideoSheetRowsIncludeThePlaybackChoices: Picture, Repeat and Continue
// watching are on the settings page for a stream and for a file on the card.
func TestVideoSheetRowsIncludeThePlaybackChoices(t *testing.T) {
	for _, local := range []bool{false, true} {
		ids := videoSheetRowIDsFor(videoSheetMain, videoSheetContext{local: local})
		for _, want := range []videoSheetRowID{vsRowPicture, vsRowRepeat, vsRowContinue} {
			found := false
			for _, id := range ids {
				if id == want {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("local=%v: row %v is missing from %v", local, want, ids)
			}
		}
		// The Save offline page stays as it was.
		save := videoSheetRowIDsFor(videoSheetSave, videoSheetContext{local: local})
		for _, id := range save {
			if id == vsRowPicture || id == vsRowRepeat || id == vsRowContinue {
				t.Errorf("local=%v: a playback row leaked onto the save page", local)
			}
		}
	}
}

// TestVideoSheetRowDefaults: every row that has a value names the value its
// setting shows when untouched, and a row without one says so.
func TestVideoSheetRowDefaults(t *testing.T) {
	want := map[videoSheetRowID]string{
		vsRowSubtitles:  "Off",
		vsRowFullscreen: "Off",
		vsRowSpeed:      "1×",
		vsRowQuality:    "Auto",
		vsRowPicture:    "Fit",
		vsRowRepeat:     "Off",
		vsRowSponsor:    "On",
		vsRowContinue:   "Not in list",
	}
	for id, value := range want {
		got, ok := videoSheetRowDefaultValue(id)
		if !ok || got != value {
			t.Errorf("row %v default = %q, %v; want %q", id, got, ok, value)
		}
	}
	for _, id := range []videoSheetRowID{vsRowClose, vsRowSave, vsRowUpNext, vsRowBack, vsRowBlockChannel, vsRowChapter} {
		if _, ok := videoSheetRowDefaultValue(id); ok {
			t.Errorf("row %v has no value but reports a default", id)
		}
	}
}

// TestVideoSheetRowIsSet: the default is not "set" (so it stays quiet), a
// changed value is, and a row without a default never lights up.
func TestVideoSheetRowIsSet(t *testing.T) {
	if videoSheetRowIsSet(vsRowRepeat, "Off") {
		t.Error("the default Repeat value was drawn as changed")
	}
	if !videoSheetRowIsSet(vsRowRepeat, "This video") {
		t.Error("Repeat: This video was not drawn as changed")
	}
	if !videoSheetRowIsSet(vsRowPicture, "Fill") {
		t.Error("Picture: Fill was not drawn as changed")
	}
	if videoSheetRowIsSet(vsRowClose, "Close") {
		t.Error("a row without a value was drawn as changed")
	}
	if videoSheetRowIsSet(vsRowQuality, "Auto (480p)") {
		t.Error("the Auto ceiling was drawn as changed")
	}
	if videoSheetRowIsSet(vsRowQuality, "720p (file)") {
		t.Error("a local file's own height was drawn as changed")
	}
	if !videoSheetRowIsSet(vsRowQuality, "720p (this video)") {
		t.Error("a per-video quality pin was not drawn as changed")
	}
	// No row may report its own default as changed.
	for id := videoSheetRowID(0); id <= vsRowAudioTrack; id++ {
		if def, ok := videoSheetRowDefaultValue(id); ok && videoSheetRowIsSet(id, def) {
			t.Errorf("row %v: the default %q counts as changed", id, def)
		}
	}
}

// TestVideoSheetFitsANarrowPlayer lays the sheet out at a narrow player width
// and its full row count: it keeps the player's inset on both sides, lines up
// with the control bar's right edge, and still ends above the bar.
func TestVideoSheetFitsANarrowPlayer(t *testing.T) {
	const w, h = int32(360), int32(640)
	g := vcLayoutFor(w, h, true, 40, 44)
	if g.bar.W <= 0 {
		t.Fatal("the layout dropped the bar")
	}
	rows := 14 // a YouTube file on the card: every settings row, the most the sheet holds
	sheet, rowH := vcSheetRect(g, 0, 0, rows)
	if sheet.W > w-32 {
		t.Errorf("the sheet is wider than the player's inset: %d > %d", sheet.W, w-32)
	}
	if sheet.X < 0 || sheet.X+sheet.W > w {
		t.Errorf("the sheet leaves the player: %+v", sheet)
	}
	if want := g.bar.X + g.bar.W; sheet.X+sheet.W != want {
		t.Errorf("the sheet's right edge is %d, want the bar's %d", sheet.X+sheet.W, want)
	}
	if sheet.Y < 12 {
		t.Errorf("the sheet is pushed off the top: y=%d", sheet.Y)
	}
	if sheet.Y+sheet.H > g.bar.Y {
		t.Errorf("the sheet covers the control bar: %+v, bar at %d", sheet, g.bar.Y)
	}
	if rowH < videoSettingsRowMinH || rowH > videoSettingsRowH {
		t.Errorf("row height %d is outside %d..%d", rowH, videoSettingsRowMinH, videoSettingsRowH)
	}
}

// TestVideoSheetRowIcons: every row of the sheet has a glyph to sit beside its
// name, so no row is found by text alone.
func TestVideoSheetRowIcons(t *testing.T) {
	for id := videoSheetRowID(0); id <= vsRowAudioTrack; id++ {
		if videoSheetRowIcon(id) == "" {
			t.Errorf("row %v has no icon", id)
		}
	}
}

// TestVideoSheetStatusLine: the note under the list names what the selected
// row does, and the Save offline page always says where saved files go.
func TestVideoSheetStatusLine(t *testing.T) {
	oldPage := videoSettingsPage
	defer func() { videoSettingsPage = oldPage }()
	videoSettingsPage = videoSheetMain

	ids := []videoSheetRowID{vsRowRepeat, vsRowPicture, vsRowContinue, vsRowSponsor}
	wants := map[videoSheetRowID]string{
		vsRowRepeat:   "Repeat",
		vsRowPicture:  "picture",
		vsRowContinue: "Continue watching",
		vsRowSponsor:  "SponsorBlock",
	}
	for i, id := range ids {
		line := videoSheetStatusLine(ids, i)
		if !strings.Contains(line, wants[id]) {
			t.Errorf("row %v note = %q, want it to name %q", id, line, wants[id])
		}
	}
	if line := videoSheetStatusLine(ids, -1); line == "" {
		t.Error("no selection gave an empty note")
	}

	videoSettingsPage = videoSheetSave
	if got := videoSheetStatusLine(ids, 0); !strings.Contains(got, "Media → Downloads") {
		t.Errorf("save page note = %q", got)
	}
}
