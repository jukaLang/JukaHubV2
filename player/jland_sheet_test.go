package main

// jland_sheet_test.go — the session sheet on screen, and the invite coming
// back after a restart.
//
// The row builder is checked in jland_join_test.go. These tests go through the
// panel's own layout and hit-testing (jlandDrawSheet, jlandSheetTap) on the
// same software renderer the app paints with, at the shipped canvases and at
// the largest accessibility text, with a long invite and a full nearby list.
// Every row it draws must have a hit rectangle inside the card, in the drawn
// order, so no row is clipped or pressable through another.

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// sheetTestConfig is the config the panel measures its fonts from. The app's
// shipped layout is used so the header and hint heights are the real ones.
func sheetTestConfig(t *testing.T) *Config {
	t.Helper()
	cfg, _, err := LoadXMLConfigWithFallback("jukaconfig.json")
	if err != nil {
		t.Fatalf("load the shipped layout: %v", err)
	}
	return cfg
}

// sheetTestNearby puts a full list of sessions on the Wi-Fi.
func sheetTestNearby(t *testing.T) {
	t.Helper()
	rooms := make([]jlandNetNearby, 0, 12)
	for i := 0; i < 12; i++ {
		rooms = append(rooms, jlandNetNearby{
			Addr:    fmt.Sprintf("192.168.1.%d:8320", 20+i),
			Code:    "ABCDE",
			Room:    fmt.Sprintf("World %d with a long name", i+1),
			Host:    "TrimuiSmartProJuka",
			Players: i%4 + 1,
		})
	}
	jlandNearby.mu.Lock()
	oldRooms, oldScans := jlandNearby.rooms, jlandNearby.scans
	jlandNearby.mu.Unlock()
	jlandNearbyMerge(rooms, time.Now())
	t.Cleanup(func() {
		jlandNearby.mu.Lock()
		jlandNearby.rooms, jlandNearby.scans = oldRooms, oldScans
		jlandNearby.mu.Unlock()
	})
}

// sheetRowLabels lists the rows so a failure says which one moved.
func sheetRowLabels(rows []jlandSheetRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.label
	}
	return out
}

// TestJlandSessionSheetEveryRowFitsThePanel lays the session sheet out at the
// shipped canvases with a long invite, a failed invite and a full nearby list,
// and checks every drawn row: a hit rectangle inside the card and the view, in
// the drawn order, touching no other row, and the deepest row's rectangle
// really pressing that row.
func TestJlandSessionSheetEveryRowFitsThePanel(t *testing.T) {
	legibleTestInitFonts(t)
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Fatalf("initialize SDL video: %v", err)
	}
	oldW, oldH, oldScale := screenWidth, screenHeight, a11y.fontScale
	t.Cleanup(func() {
		screenWidth, screenHeight, a11y.fontScale = oldW, oldH, oldScale
		a11yRefreshFonts()
		ClearTextCache()
		jlandUI.sheet, jlandUI.rows, jlandUI.count = jlandSheetNone, nil, 0
		jlandUI.view, jlandUI.card = sdl.Rect{}, sdl.Rect{}
	})

	resetJlandChatForTest(t)
	cfg := sheetTestConfig(t)
	oldConfig := appConfig
	appConfig = cfg
	t.Cleanup(func() { appConfig = oldConfig })

	oldJoined, oldFailed := jlandJoinedInvite, jlandFailedInvite
	t.Cleanup(func() { jlandJoinedInvite, jlandFailedInvite = oldJoined, oldFailed })
	// An invite as long as a real one gets: a full IPv6 address and the code,
	// which is wider than the card's row.
	jlandJoinedInvite = "fe80::8c2d:71ff:fe13:9a4b:8320 K7QXZ"
	jlandFailedInvite = "192.168.123.247:8320 QQZZ9"
	sheetTestNearby(t)

	profiles := []struct {
		name  string
		w, h  int32
		scale float64
	}{
		{"wide-1280", 1280, 720, 1.0},
		{"compact-1024", uiCanvasCompactW, uiCanvasCompactH, 1.0},
		{"compact-maxtext", uiCanvasCompactW, uiCanvasCompactH, a11yMaxScale},
		// A narrow desktop window or the browser's page area: shorter than any
		// shipped canvas, so the nearby list has to give way.
		{"short-window", 1100, 430, 1.0},
	}
	for _, p := range profiles {
		t.Run(p.name, func(t *testing.T) {
			screenWidth, screenHeight = p.w, p.h
			a11y.fontScale = p.scale
			a11yRefreshFonts()
			ClearTextCache()

			jlandUI.sheet = jlandSheetSession
			jlandUI.focus = 0
			jlandUI.rows = nil
			jlandUI.rowSig = ""
			jlandUI.rowsAt = 0

			view := sdl.Rect{X: 0, Y: 0, W: p.w, H: p.h}
			r := menuContainmentRenderer(t, p.w, p.h)
			jlandDrawSheet(r, cfg, view)

			rows := jlandUI.rows
			// The host row, Join again, Try again, Join with a code, Look again
			// and Close are always offered, however short the panel.
			if len(rows) < 6 {
				t.Fatalf("only %d rows with a full nearby list: %v", len(rows), sheetRowLabels(rows))
			}
			if p.name == "wide-1280" && len(rows) < 12 {
				t.Fatalf("the wide canvas shows only %d rows of a full nearby list: %v", len(rows), sheetRowLabels(rows))
			}
			if roomCap := jlandSheetRowCap(cfg, view); len(rows) > roomCap {
				t.Fatalf("the row list holds %d rows, more than the %d that fit a %dx%d panel: %v",
					len(rows), roomCap, p.w, p.h, sheetRowLabels(rows))
			}
			if p.name == "short-window" && len(rows) >= 14 {
				t.Fatalf("a 430-high panel kept the whole 14-row list: %v", sheetRowLabels(rows))
			}
			if jlandUI.count != len(rows) {
				t.Fatalf("the panel drew %d of %d rows: %v", jlandUI.count, len(rows), sheetRowLabels(rows))
			}
			want := map[string]bool{"Join again": false, "Try again": false, "Join with a code": false, "Look again": false, "Close": false}
			for _, row := range rows {
				if _, ok := want[row.label]; ok {
					want[row.label] = true
				}
			}
			for label, seen := range want {
				if !seen {
					t.Fatalf("%q is missing from %v", label, sheetRowLabels(rows))
				}
			}

			card := jlandUI.card
			if card.W <= 0 || card.H <= 0 {
				t.Fatalf("no card was laid out for a %dx%d view", p.w, p.h)
			}
			if card.X < view.X || card.Y < view.Y || card.X+card.W > view.X+view.W || card.Y+card.H > view.Y+view.H {
				t.Fatalf("card %+v runs outside the %dx%d view", card, p.w, p.h)
			}
			for i := 0; i < jlandUI.count; i++ {
				rect := jlandUI.rects[i]
				if rect.W <= 0 || rect.H <= 0 {
					t.Fatalf("row %d (%s) has no area: %+v", i, rows[i].label, rect)
				}
				if rect.X < card.X || rect.Y < card.Y || rect.X+rect.W > card.X+card.W || rect.Y+rect.H > card.Y+card.H {
					t.Fatalf("row %d (%s) %+v is outside the card %+v", i, rows[i].label, rect, card)
				}
				if rect.X < view.X || rect.Y < view.Y || rect.X+rect.W > view.X+view.W || rect.Y+rect.H > view.Y+view.H {
					t.Fatalf("row %d (%s) %+v is off the picture", i, rows[i].label, rect)
				}
				if i > 0 {
					prev := jlandUI.rects[i-1]
					if rect.Y < prev.Y+prev.H {
						t.Fatalf("row %d (%s) %+v overlaps row %d (%s) %+v", i, rows[i].label, rect, i-1, rows[i-1].label, prev)
					}
				}
				cx, cy := rect.X+rect.W/2, rect.Y+rect.H/2
				for j := 0; j < jlandUI.count; j++ {
					if j != i && pointInRect(cx, cy, jlandUI.rects[j]) {
						t.Fatalf("the centre of row %d (%s) also hits row %d (%s)", i, rows[i].label, j, rows[j].label)
					}
				}
			}

			// The deepest row's rectangle presses the deepest row: the panel's
			// own hit test, not a points-into-a-rect check.
			last := len(rows) - 1
			tail := jlandUI.rects[last]
			if !jlandSheetTap(cfg, tail.X+tail.W/2, tail.Y+tail.H/2) {
				t.Fatal("the sheet did not take a tap on its last row")
			}
			if jlandUI.focus != last {
				t.Fatalf("a tap on the last row focused row %d, want %d", jlandUI.focus, last)
			}
			if jlandUI.sheet != jlandSheetNone {
				t.Fatalf("the last row (%s) did not close the sheet", rows[last].label)
			}
		})
	}
}

// TestJlandBlocksAndToolsSheetsFit640x480 paints both sheets on the 640x480
// JukaLand scene view: every block cell has a hit rectangle inside the card,
// the last block can be tapped, and the Tools sheet keeps all eight rows
// including Close.
func TestJlandBlocksAndToolsSheetsFit640x480(t *testing.T) {
	legibleTestInitFonts(t)
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Fatalf("initialize SDL video: %v", err)
	}
	oldW, oldH, oldScale := screenWidth, screenHeight, a11y.fontScale
	oldSheet, oldFocus, oldRows, oldCount := jlandUI.sheet, jlandUI.focus, jlandUI.rows, jlandUI.count
	oldView, oldCard, oldResume := jlandUI.view, jlandUI.card, jlandUI.resumePause
	oldGame := jlandRT.game
	oldConfig := appConfig
	t.Cleanup(func() {
		screenWidth, screenHeight, a11y.fontScale = oldW, oldH, oldScale
		a11yRefreshFonts()
		ClearTextCache()
		jlandUI.sheet, jlandUI.focus, jlandUI.rows, jlandUI.count = oldSheet, oldFocus, oldRows, oldCount
		jlandUI.view, jlandUI.card, jlandUI.resumePause = oldView, oldCard, oldResume
		jlandRT.game, appConfig = oldGame, oldConfig
	})
	screenWidth, screenHeight = 640, 480
	a11y.fontScale = 1
	a11yRefreshFonts()
	ClearTextCache()
	cfg := sheetTestConfig(t)
	appConfig = cfg
	g := newJlandGame(41)
	jlandRT.game = g
	view := jlandSceneView()
	r := menuContainmentRenderer(t, 640, 480)

	if len(jlandPaletteTiles) > len(jlandUI.rects) {
		t.Fatalf("the Blocks sheet has %d blocks but only %d hit rectangles", len(jlandPaletteTiles), len(jlandUI.rects))
	}
	jlandUI.sheet = jlandSheetNone
	jlandOpenBlockSheet()
	jlandDrawSheet(r, cfg, view)
	if jlandUI.count != len(jlandPaletteTiles) {
		t.Fatalf("the Blocks sheet laid out %d of %d cells", jlandUI.count, len(jlandPaletteTiles))
	}
	card := jlandUI.card
	if card.X < view.X || card.Y < view.Y || card.X+card.W > view.X+view.W || card.Y+card.H > view.Y+view.H {
		t.Fatalf("Blocks card %+v runs outside the 640x480 scene view %+v", card, view)
	}
	for i := 0; i < jlandUI.count; i++ {
		rect := jlandUI.rects[i]
		if rect.W <= 0 || rect.H <= 0 || rect.X < card.X || rect.Y < card.Y || rect.X+rect.W > card.X+card.W || rect.Y+rect.H > card.Y+card.H {
			t.Fatalf("block %d (%s) rect %+v is outside the card %+v", i, jlandDef(jlandPaletteTiles[i]).Name, rect, card)
		}
		if i > 0 {
			prev := jlandUI.rects[i-1]
			if rect.Y < prev.Y+prev.H && rect.X < prev.X+prev.W && rect.X+rect.W > prev.X {
				t.Fatalf("block %d rect %+v overlaps the previous cell %+v", i, rect, prev)
			}
		}
	}
	last := len(jlandPaletteTiles) - 1
	tail := jlandUI.rects[last]
	if !jlandSheetTap(cfg, tail.X+tail.W/2, tail.Y+tail.H/2) {
		t.Fatal("the Blocks sheet did not take a tap on its last block")
	}
	if jlandUI.sheet != jlandSheetNone || g.selected() != jlandPaletteTiles[last] {
		t.Fatalf("tapping the last block (index %d) left sheet %d and selected %s, want %s",
			last, jlandUI.sheet, jlandDef(g.selected()).Name, jlandDef(jlandPaletteTiles[last]).Name)
	}

	jlandOpenToolsSheet()
	jlandDrawSheet(r, cfg, view)
	rows := jlandUI.rows
	if len(rows) != 8 || rows[len(rows)-1].label != "Close" {
		t.Fatalf("Tools sheet rows = %v, want all eight including Close", sheetRowLabels(rows))
	}
	if jlandUI.count != len(rows) {
		t.Fatalf("the Tools sheet drew %d of %d rows at 640x480: %v", jlandUI.count, len(rows), sheetRowLabels(rows))
	}
	card = jlandUI.card
	if card.X < view.X || card.Y < view.Y || card.X+card.W > view.X+view.W || card.Y+card.H > view.Y+view.H {
		t.Fatalf("Tools card %+v runs outside the 640x480 scene view %+v", card, view)
	}
	for i := 0; i < jlandUI.count; i++ {
		rect := jlandUI.rects[i]
		if rect.W <= 0 || rect.H <= 0 || rect.X < card.X || rect.Y < card.Y || rect.X+rect.W > card.X+card.W || rect.Y+rect.H > card.Y+card.H {
			t.Fatalf("Tools row %d (%s) rect %+v is outside the card %+v", i, rows[i].label, rect, card)
		}
		if i > 0 {
			prev := jlandUI.rects[i-1]
			if rect.Y < prev.Y+prev.H {
				t.Fatalf("Tools row %d (%s) %+v overlaps row %d (%s) %+v", i, rows[i].label, rect, i-1, rows[i-1].label, prev)
			}
		}
	}
	closeRect := jlandUI.rects[len(rows)-1]
	if !jlandSheetTap(cfg, closeRect.X+closeRect.W/2, closeRect.Y+closeRect.H/2) {
		t.Fatal("the Tools sheet did not take a tap on Close")
	}
	if jlandUI.sheet != jlandSheetNone {
		t.Fatalf("tapping Close left sheet %d open", jlandUI.sheet)
	}
}

// TestJlandRememberedInviteSurvivesAColdStart joins a real loopback host, saves
// the invite through the app's own settings writer, then reads it back the way
// boot does and joins with the row that comes back. With nothing saved, the row
// must not be offered.
func TestJlandRememberedInviteSurvivesAColdStart(t *testing.T) {
	resetJlandChatForTest(t)
	oldGame := jlandRT.game
	jlandRT.game = newJlandGame(5)
	oldConfig := appConfig
	oldCache := userConfigCache
	oldWrites := userConfigWritesEnabled
	oldJoined, oldFailed := jlandJoinedInvite, jlandFailedInvite
	oldView := jlandUI.view
	oldSheet, oldRows := jlandUI.sheet, jlandUI.rows
	t.Cleanup(func() {
		jlandNetLeave()
		jlandRT.game = oldGame
		appConfig = oldConfig
		userConfigCache = oldCache
		userConfigWritesEnabled = oldWrites
		jlandJoinedInvite, jlandFailedInvite = oldJoined, oldFailed
		jlandUI.view, jlandUI.sheet, jlandUI.rows = oldView, oldSheet, oldRows
		cancelPendingUserConfigSave(t)
	})

	_, room, invite := startTestJlandHost(t, 77)

	// The join records the invite with the app's own setter.
	saved := &Config{}
	setStoreString(saved, jlandInviteKey, invite)

	// The settings writer, into a folder that stands in for the app's own.
	dir := t.TempDir()
	cancelPendingUserConfigSave(t)
	userConfigWritesEnabled = true
	err := saveUserConfigFile(dir, userConfigFromVariables(saved), false)
	userConfigWritesEnabled = false
	cancelPendingUserConfigSave(t)
	if err != nil {
		t.Fatalf("save the settings: %v", err)
	}

	// A cold start: read the file with boot's reader and merge it into a fresh
	// layout, as main does.
	user, err := readUserConfigFile(filepath.Join(dir, "jukauser.json"))
	if err != nil {
		t.Fatalf("read the saved settings: %v", err)
	}
	fresh := sheetTestConfig(t)
	mergeUserConfig(fresh, user)
	if got, _ := customString(fresh.Variables.Custom, jlandInviteKey); got != invite {
		t.Fatalf("the settings kept %q, want %q", got, invite)
	}

	// A new process remembers nothing in memory.
	jlandJoinedInvite, jlandFailedInvite = "", ""
	appConfig = fresh
	jlandUI.view = sdl.Rect{X: 0, Y: 0, W: uiCanvasCompactW, H: uiCanvasCompactH}
	rows := jlandSessionRows()
	at := -1
	for i, row := range rows {
		if row.label == "Join again" {
			at = i
			if row.invite != invite {
				t.Fatalf("Join again offers %q, want %q", row.invite, invite)
			}
		}
	}
	if at < 0 {
		t.Fatalf("a cold start lost the remembered invite: %v", sheetRowLabels(rows))
	}

	jlandUI.sheet = jlandSheetSession
	jlandUI.rows = rows
	jlandUI.focus = at
	jlandSheetActivate(fresh, at)
	if jlandNet.client == nil {
		t.Fatal("Join again did not rejoin after the restart")
	}
	if n := len(room.Players()); n != 2 {
		t.Fatalf("the room holds %d players after the restart join, want 2", n)
	}

	// With no invite saved, the row is not offered at all.
	jlandNetLeave()
	jlandJoinedInvite, jlandFailedInvite = "", ""
	empty := sheetTestConfig(t)
	mergeUserConfig(empty, &UserConfig{})
	appConfig = empty
	for _, row := range jlandSessionRows() {
		if row.label == "Join again" || row.label == "Try again" {
			t.Fatalf("the sheet offers %q with nothing saved", row.label)
		}
	}
	if v := jlandSavedInvite(); strings.TrimSpace(v) != "" {
		t.Fatalf("a fresh start still remembers %q", v)
	}
}
