package main

// stayawake_test.go — the per-game "Stay awake" switch (game-options.json
// "stay_awake"): Dim when idle in games never dims or sleeps that game, other
// games still dim, and the options sheet row reads and writes it.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGameOptionsStayAwake(t *testing.T) {
	if !(gameOptions{}).empty() {
		t.Fatal("zero game options read as non-empty")
	}
	o := normaliseGameOptions(gameOptions{StayAwake: true})
	if !o.StayAwake || o.empty() {
		t.Fatal("normaliseGameOptions dropped stay_awake")
	}
	data, err := json.Marshal(gameOptions{StayAwake: true})
	if err != nil || !strings.Contains(string(data), `"stay_awake":true`) {
		t.Fatalf("JSON of stay awake = %s (%v)", data, err)
	}
	data, _ = json.Marshal(gameOptions{})
	if strings.Contains(string(data), "stay_awake") {
		t.Fatalf("JSON of the zero options names stay_awake: %s", data)
	}
	path := filepath.Join(t.TempDir(), "game-options.json")
	if err := saveGameOptionsFile(path, map[string]gameOptions{"/roms/one.gba": {StayAwake: true}}); err != nil {
		t.Fatalf("saveGameOptionsFile: %v", err)
	}
	loaded := loadGameOptionsFile(path)
	if got, ok := loaded[gameOptionsKey("/roms/one.gba")]; !ok || !got.StayAwake {
		t.Fatalf("loaded options = %#v, want stay_awake on", loaded)
	}
}

func TestIdleWatchStayAwakeSkipsTheWatcher(t *testing.T) {
	prevSupported := idleWatchSupportedFn
	prevApp := appConfig
	idleWatchSupportedFn = func() bool { return true }
	t.Cleanup(func() {
		idleWatchSupportedFn = prevSupported
		appConfig = prevApp
		idleWatch.mu.Lock()
		cur := idleWatch.cur
		idleWatch.cur = nil
		idleWatch.mu.Unlock()
		if cur != nil {
			cur.end()
		}
	})
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{
		idleWatchDimKey: "10",
	}}}
	rom := "/roms/Game.gba"
	autoLoadOptions(t, map[string]gameOptions{gameOptionsKey(rom): {StayAwake: true}})

	idleWatchStarted(libraryGame{Path: rom}, "", nil)
	if idleWatch.cur != nil {
		t.Fatal("a game with Stay awake on started the idle watcher")
	}

	// A game without Stay awake still gets its watcher.
	other := "/roms/Other.gba"
	idleWatchStarted(libraryGame{Path: other}, "", nil)
	idleWatch.mu.Lock()
	cur := idleWatch.cur
	idleWatch.mu.Unlock()
	if cur == nil {
		t.Fatal("a game without Stay awake got no idle watcher")
	}

	// Switching Stay awake on stops the previous game's watcher at the next
	// start.
	updateGameOptions(other, func(o gameOptions) gameOptions {
		o.StayAwake = true
		return o
	})
	idleWatchStarted(libraryGame{Path: other}, "", nil)
	if idleWatch.cur != nil {
		t.Fatal("the idle watcher stayed after a Stay awake game started")
	}
}

func TestGameOptionsStayAwakeRow(t *testing.T) {
	prevOpen, prevGame, prevOpts, prevCursor, prevChoice, prevScroll :=
		gameOptsUI.open, gameOptsUI.game, gameOptsUI.opts, gameOptsUI.cursor, gameOptsUI.choice, gameOptsUI.scroll
	t.Cleanup(func() {
		gameOptsUI.open, gameOptsUI.game, gameOptsUI.opts = prevOpen, prevGame, prevOpts
		gameOptsUI.cursor, gameOptsUI.choice, gameOptsUI.scroll = prevCursor, prevChoice, prevScroll
	})
	rom := filepath.Join(t.TempDir(), "Game.gba")
	optionsPath := autoLoadOptions(t, map[string]gameOptions{})
	gameOptsUI.open = true
	gameOptsUI.game = libraryGame{Path: rom, Title: "Game", System: "GBA"}
	gameOptsUI.opts = gameOptionsFor(rom)
	gameOptsUI.choice = gameOptionsChoiceNone
	gameOptsUI.scroll = 0

	if got := gameOptionsRowName(gameOptionsRowStayAwake); got != "Stay awake" {
		t.Fatalf("row name = %q", got)
	}
	if got := gameOptionsRowHint(gameOptionsRowStayAwake); !strings.Contains(got, "Dim when idle in games") {
		t.Fatalf("row hint = %q", got)
	}
	if got := gameOptionsRowValue(gameOptionsRowStayAwake, gameOptions{}); got != "Off" {
		t.Fatalf("row value off = %q", got)
	}
	if got := gameOptionsRowValue(gameOptionsRowStayAwake, gameOptions{StayAwake: true}); got != "On" {
		t.Fatalf("row value on = %q", got)
	}
	pos := -1
	for i := 0; i < gameOptionsRows(); i++ {
		if gameOptionsRowAt(i) == gameOptionsRowStayAwake {
			pos = i
			break
		}
	}
	if pos < 0 {
		t.Fatal("the emulated game's sheet has no Stay awake row")
	}
	gameOptsUI.cursor = pos
	adjustGameOptions(1)
	if !gameOptsUI.opts.StayAwake || !gameOptionsFor(rom).StayAwake {
		t.Fatal("Right did not switch Stay awake on")
	}
	raw, err := os.ReadFile(optionsPath)
	if err != nil || !strings.Contains(string(raw), `"stay_awake": true`) {
		t.Fatalf("game-options.json has no stay_awake entry (%v):\n%s", err, raw)
	}
	activateGameOptionsRow()
	if gameOptsUI.opts.StayAwake || gameOptionsFor(rom).StayAwake {
		t.Fatal("A did not switch Stay awake off")
	}
	if got := gameOptionsFor(rom); !got.empty() {
		t.Fatalf("options after switching off = %#v, want none stored", got)
	}
	// Browser games and ports have no Dim when idle in games.
	for _, system := range []string{html5LibrarySystem, portsLibrarySystem} {
		gameOptsUI.game.System = system
		for i := 0; i < gameOptionsRows(); i++ {
			if gameOptionsRowAt(i) == gameOptionsRowStayAwake {
				t.Errorf("%s sheet shows Stay awake", system)
			}
		}
	}
}
