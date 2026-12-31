package main

// hiderecents_test.go — the per-game "Hide from recents" switch
// (game-options.json "hide_from_recents"): a hidden game leaves the Home
// Continue card and the recents lists, while the stored recents, saves and
// play time stay.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func hideRecentsOptions(t *testing.T, games map[string]gameOptions) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "game-options.json")
	if err := saveGameOptionsFile(path, games); err != nil {
		t.Fatal(err)
	}
	prevPath := gameOptionsPath
	gameOptionsPath = func() string { return path }
	gameOptionsMu.Lock()
	prevStore, prevLoaded := gameOptionsStore, gameOptionsLoaded
	gameOptionsStore, gameOptionsLoaded = nil, false
	gameOptionsMu.Unlock()
	t.Cleanup(func() {
		gameOptionsMu.Lock()
		gameOptionsPath = prevPath
		gameOptionsStore, gameOptionsLoaded = prevStore, prevLoaded
		gameOptionsMu.Unlock()
	})
	return path
}

func TestGameOptionsHideFromRecents(t *testing.T) {
	if !(gameOptions{}).empty() {
		t.Fatal("zero game options read as non-empty")
	}
	o := normaliseGameOptions(gameOptions{HideFromRecents: true})
	if !o.HideFromRecents || o.empty() {
		t.Fatal("normaliseGameOptions dropped hide_from_recents")
	}
	data, err := json.Marshal(gameOptions{HideFromRecents: true})
	if err != nil || !strings.Contains(string(data), `"hide_from_recents":true`) {
		t.Fatalf("JSON of hide from recents = %s (%v)", data, err)
	}
	data, _ = json.Marshal(gameOptions{})
	if strings.Contains(string(data), "hide_from_recents") {
		t.Fatalf("JSON of the zero options names hide_from_recents: %s", data)
	}
	path := filepath.Join(t.TempDir(), "game-options.json")
	if err := saveGameOptionsFile(path, map[string]gameOptions{"/roms/one.gba": {HideFromRecents: true}}); err != nil {
		t.Fatalf("saveGameOptionsFile: %v", err)
	}
	loaded := loadGameOptionsFile(path)
	if got, ok := loaded[gameOptionsKey("/roms/one.gba")]; !ok || !got.HideFromRecents {
		t.Fatalf("loaded options = %#v, want hide_from_recents on", loaded)
	}
}

func TestGameOptionsHideFromRecentsRow(t *testing.T) {
	prevOpen, prevGame, prevOpts, prevCursor, prevChoice, prevScroll :=
		gameOptsUI.open, gameOptsUI.game, gameOptsUI.opts, gameOptsUI.cursor, gameOptsUI.choice, gameOptsUI.scroll
	t.Cleanup(func() {
		gameOptsUI.open, gameOptsUI.game, gameOptsUI.opts = prevOpen, prevGame, prevOpts
		gameOptsUI.cursor, gameOptsUI.choice, gameOptsUI.scroll = prevCursor, prevChoice, prevScroll
	})
	rom := filepath.Join(t.TempDir(), "Game.gba")
	optionsPath := hideRecentsOptions(t, map[string]gameOptions{})
	gameOptsUI.open = true
	gameOptsUI.game = libraryGame{Path: rom, Title: "Game", System: "GBA"}
	gameOptsUI.opts = gameOptionsFor(rom)
	gameOptsUI.choice = gameOptionsChoiceNone
	gameOptsUI.scroll = 0

	if got := gameOptionsRowName(gameOptionsRowHideRecents); got != "Hide from recents" {
		t.Fatalf("row name = %q", got)
	}
	if got := gameOptionsRowHint(gameOptionsRowHideRecents); !strings.Contains(got, "Continue card") {
		t.Fatalf("row hint = %q", got)
	}
	if got := gameOptionsRowValue(gameOptionsRowHideRecents, gameOptions{}); got != "Off" {
		t.Fatalf("row value off = %q", got)
	}
	if got := gameOptionsRowValue(gameOptionsRowHideRecents, gameOptions{HideFromRecents: true}); got != "On" {
		t.Fatalf("row value on = %q", got)
	}
	pos := -1
	for i := 0; i < gameOptionsRows(); i++ {
		if gameOptionsRowAt(i) == gameOptionsRowHideRecents {
			pos = i
			break
		}
	}
	if pos < 0 {
		t.Fatal("the emulated game's sheet has no Hide from recents row")
	}
	gameOptsUI.cursor = pos
	adjustGameOptions(1)
	if !gameOptsUI.opts.HideFromRecents || !gameOptionsFor(rom).HideFromRecents || !gameHiddenFromRecents(rom) {
		t.Fatal("Right did not switch Hide from recents on")
	}
	raw, err := os.ReadFile(optionsPath)
	if err != nil || !strings.Contains(string(raw), `"hide_from_recents": true`) {
		t.Fatalf("game-options.json has no hide_from_recents entry (%v):\n%s", err, raw)
	}
	activateGameOptionsRow()
	if gameOptsUI.opts.HideFromRecents || gameOptionsFor(rom).HideFromRecents {
		t.Fatal("A did not switch Hide from recents off")
	}
	if got := gameOptionsFor(rom); !got.empty() {
		t.Fatalf("options after switching off = %#v, want none stored", got)
	}
	// Ports and browser games have recents too, so their sheets have the row.
	for _, system := range []string{html5LibrarySystem, portsLibrarySystem} {
		gameOptsUI.game.System = system
		found := false
		for i := 0; i < gameOptionsRows(); i++ {
			if gameOptionsRowAt(i) == gameOptionsRowHideRecents {
				found = true
			}
		}
		if !found {
			t.Errorf("%s sheet has no Hide from recents row", system)
		}
	}
}

func TestHiddenGameLeavesRecentsViews(t *testing.T) {
	now := time.Now()
	hiddenPath := filepath.Join(t.TempDir(), "Hidden.gba")
	shownPath := filepath.Join(t.TempDir(), "Shown.gba")
	hideRecentsOptions(t, map[string]gameOptions{hiddenPath: {HideFromRecents: true}})

	recentsPath := filepath.Join(t.TempDir(), "game-recents.json")
	if err := saveGameRecentsFile(recentsPath, []recentGame{
		{Path: hiddenPath, System: "GBA", Title: "Hidden", PlayedAt: now},
		{Path: shownPath, System: "GBA", Title: "Shown", PlayedAt: now.Add(-time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}
	prevFile := gameRecentsFile
	gameRecentsFile = func() string { return recentsPath }
	gameRecentsMu.Lock()
	prevRecents, prevLoaded := gameRecents, gameRecentsLoaded
	gameRecents, gameRecentsLoaded = nil, false
	gameRecentsMu.Unlock()
	t.Cleanup(func() {
		gameRecentsMu.Lock()
		gameRecentsFile = prevFile
		gameRecents, gameRecentsLoaded = prevRecents, prevLoaded
		gameRecentsMu.Unlock()
	})
	favoritesMutex.Lock()
	prevFav := favoritesStore.Recent
	favoritesStore.Recent = nil
	favoritesMutex.Unlock()
	t.Cleanup(func() {
		favoritesMutex.Lock()
		favoritesStore.Recent = prevFav
		favoritesMutex.Unlock()
	})

	// The stored recents keep both games (history and play time still see them).
	if got := recentGames(); len(got) != 2 {
		t.Fatalf("stored recents = %d, want 2", len(got))
	}
	vis := recentGamesVisible()
	if len(vis) != 1 || vis[0].Path != shownPath {
		t.Fatalf("visible recents = %+v, want only Shown", vis)
	}
	items := getRecentItems()
	if len(items) != 1 || items[0].Label() != "Shown" {
		t.Fatalf("Continue items = %+v, want only Shown", items)
	}
	if it, ok := homeContinueItem(); !ok || it.Label() != "Shown" {
		t.Fatalf("homeContinueItem = %+v, %v; want Shown", it, ok)
	}
	systems := librarySystemsForUI(gameLibraryReport{}, recentGames())
	if len(systems) != 1 || systems[0].Name != continueSystemName || len(systems[0].Games) != 1 || systems[0].Games[0].Title != "Shown" {
		t.Fatalf("library Continue systems = %+v, want only Shown", systems)
	}
	if gameHiddenFromRecents(shownPath) {
		t.Fatal("Shown is hidden from recents")
	}
	// The hidden game still appears when the switch is off again.
	updateGameOptions(hiddenPath, func(o gameOptions) gameOptions {
		o.HideFromRecents = false
		return o
	})
	if len(recentGamesVisible()) != 2 {
		t.Fatalf("visible recents after switch off = %d, want 2", len(recentGamesVisible()))
	}
}
