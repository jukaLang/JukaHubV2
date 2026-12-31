package main

// gmeta_autoload_test.go — the per-game "Load newest save state" switch
// (game-options.json "auto_load_newest", gmeta_autoload.go): which state it
// picks, when it stages nothing, and the options sheet row.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGmetaNewestState(t *testing.T) {
	t0 := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	at := func(slot, minutes int) gmetaState {
		return gmetaState{Slot: slot, Time: t0.Add(time.Duration(minutes) * time.Minute)}
	}
	cases := []struct {
		name   string
		states []gmetaState
		want   int
		ok     bool
	}{
		{"empty", nil, 0, false},
		{"only prev", []gmetaState{at(gmetaPrevAutoSlot, 5)}, 0, false},
		{"auto only", []gmetaState{at(gmetaAutoSlot, 5)}, gmetaAutoSlot, true},
		{"newest numbered slot wins", []gmetaState{at(gmetaAutoSlot, 10), at(0, 12), at(3, 15), at(gmetaPrevAutoSlot, 30)}, 3, true},
		{"newest auto wins", []gmetaState{at(3, 15), at(gmetaAutoSlot, 16)}, gmetaAutoSlot, true},
		{"tie keeps the auto state", []gmetaState{at(3, 15), at(gmetaAutoSlot, 15)}, gmetaAutoSlot, true},
		{"tie takes the lower slot", []gmetaState{at(4, 15), at(1, 15)}, 1, true},
		{"prev is not a candidate even when newest", []gmetaState{at(gmetaAutoSlot, 10), at(2, 11), at(gmetaPrevAutoSlot, 99)}, 2, true},
	}
	for _, tc := range cases {
		got, ok := gmetaNewestState(tc.states)
		if ok != tc.ok || (ok && got.Slot != tc.want) {
			t.Errorf("%s: gmetaNewestState = slot %d (ok %t), want slot %d (ok %t)", tc.name, got.Slot, ok, tc.want, tc.ok)
		}
	}
}

func TestGameOptionsAutoLoadNewest(t *testing.T) {
	if !(gameOptions{}).empty() {
		t.Fatal("zero game options read as non-empty")
	}
	o := normaliseGameOptions(gameOptions{AutoLoadNewest: true})
	if !o.AutoLoadNewest {
		t.Fatal("normaliseGameOptions dropped auto_load_newest")
	}
	if o.empty() {
		t.Fatal("a game with auto_load_newest read as empty")
	}
	// The stored JSON names the field only when it is on.
	data, err := json.Marshal(gameOptions{AutoLoadNewest: true})
	if err != nil || !strings.Contains(string(data), `"auto_load_newest":true`) {
		t.Fatalf("JSON of auto-load newest = %s (%v)", data, err)
	}
	data, _ = json.Marshal(gameOptions{})
	if strings.Contains(string(data), "auto_load_newest") {
		t.Fatalf("JSON of the zero options names auto_load_newest: %s", data)
	}
	// Round trip through the file the store writes.
	path := filepath.Join(t.TempDir(), "game-options.json")
	if err := saveGameOptionsFile(path, map[string]gameOptions{"/roms/one.gba": {AutoLoadNewest: true}}); err != nil {
		t.Fatalf("saveGameOptionsFile: %v", err)
	}
	loaded := loadGameOptionsFile(path)
	if got, ok := loaded[gameOptionsKey("/roms/one.gba")]; !ok || !got.AutoLoadNewest {
		t.Fatalf("loaded options = %#v, want auto_load_newest on", loaded)
	}
}

// autoLoadOptions points the game options store at games for the test and puts
// the previous store back afterwards. It returns the file's path.
func autoLoadOptions(t *testing.T, games map[string]gameOptions) string {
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

// autoLoadSetup isolates the launch prepare's inputs: the RetroArch config
// lookup, the scope journal, the config the settings read and the stage mark.
// It returns a temp folder with a ROM and a RetroArch launcher script.
func autoLoadSetup(t *testing.T) (dir, rom, launcher string, base time.Time) {
	t.Helper()
	t.Setenv("JUKAHUB_RETROARCH_CFG", filepath.Join(t.TempDir(), "no-retroarch.cfg"))
	raScopeTestSetup(t)
	prevCfg := appConfig
	appConfig = &Config{}
	t.Cleanup(func() { appConfig = prevCfg })
	clearStaged := func() {
		gmetaStaged.mu.Lock()
		gmetaStaged.path = ""
		gmetaStaged.mu.Unlock()
	}
	clearStaged()
	t.Cleanup(clearStaged)
	dir = t.TempDir()
	rom = filepath.Join(dir, "Game.gba")
	if err := os.WriteFile(rom, []byte("rom"), 0o644); err != nil {
		t.Fatal(err)
	}
	launcher = filepath.Join(dir, "launch.sh")
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\nexec retroarch \"$1\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	base = time.Date(2026, 12, 27, 10, 0, 0, 0, time.Local)
	return dir, rom, launcher, base
}

func autoLoadStateFile(t *testing.T, path, body string, at time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func autoLoadReadFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(raw)
}

func TestPrepareGameAutoLoadStagesTheNewestState(t *testing.T) {
	dir, rom, launcher, base := autoLoadSetup(t)
	autoLoadOptions(t, map[string]gameOptions{gameOptionsKey(rom): {AutoLoadNewest: true}})

	auto := filepath.Join(dir, "Game.state.auto")
	prev := auto + gmetaPrevSuffix
	slot1 := filepath.Join(dir, "Game.state1")
	slot3 := filepath.Join(dir, "Game.state3")
	autoLoadStateFile(t, auto, "auto", base)
	// The previous auto save is newer than every candidate and must not win.
	autoLoadStateFile(t, prev, "previous", base.Add(4*time.Hour))
	autoLoadStateFile(t, slot1, "slot-one", base.Add(1*time.Hour))
	autoLoadStateFile(t, slot3, "slot-three", base.Add(2*time.Hour))

	game := libraryGame{Path: rom, System: "GBA"}
	if !prepareGameAutoLoad(launcher, game, true) {
		t.Fatal("prepareGameAutoLoad did not stage the newest state")
	}
	if got := autoLoadReadFile(t, auto); got != "slot-three" {
		t.Fatalf("auto state = %q, want the newest slot's state", got)
	}
	if got := autoLoadReadFile(t, prev); got != "auto" {
		t.Fatalf("previous auto save = %q, want the old auto state", got)
	}
	info, err := os.Stat(auto)
	if err != nil {
		t.Fatal(err)
	}
	if d := info.ModTime().Sub(base.Add(2 * time.Hour)); d < -time.Second || d > time.Second {
		t.Errorf("auto state date = %v, want the slot's date %v", info.ModTime(), base.Add(2*time.Hour))
	}
	// The next step of the launch prepare (prepareGameMenuStates) rotates the
	// auto state into the previous copy; the stage mark keeps it from copying
	// the staged state over the old auto state kept above.
	prepareGameMenuStates(launcher, rom)
	if got := autoLoadReadFile(t, prev); got != "auto" {
		t.Fatalf("previous auto save after the launch prepare = %q, want the old auto state kept", got)
	}
	if got := autoLoadReadFile(t, auto); got != "slot-three" {
		t.Fatalf("auto state after the launch prepare = %q, want the staged state", got)
	}
}

func TestPrepareGameAutoLoadStagesNothing(t *testing.T) {
	t.Run("switch off", func(t *testing.T) {
		dir, rom, launcher, base := autoLoadSetup(t)
		autoLoadOptions(t, map[string]gameOptions{gameOptionsKey(rom): {CPUProfile: "battery"}})
		auto := filepath.Join(dir, "Game.state.auto")
		autoLoadStateFile(t, auto, "auto", base)
		autoLoadStateFile(t, filepath.Join(dir, "Game.state3"), "slot-three", base.Add(time.Hour))
		if prepareGameAutoLoad(launcher, libraryGame{Path: rom, System: "GBA"}, true) {
			t.Fatal("staged a state with the switch off")
		}
		if got := autoLoadReadFile(t, auto); got != "auto" {
			t.Fatalf("auto state = %q, want it unchanged", got)
		}
	})

	t.Run("auto state is the newest", func(t *testing.T) {
		dir, rom, launcher, base := autoLoadSetup(t)
		autoLoadOptions(t, map[string]gameOptions{gameOptionsKey(rom): {AutoLoadNewest: true}})
		auto := filepath.Join(dir, "Game.state.auto")
		autoLoadStateFile(t, auto, "auto", base.Add(2*time.Hour))
		autoLoadStateFile(t, filepath.Join(dir, "Game.state3"), "slot-three", base.Add(time.Hour))
		if prepareGameAutoLoad(launcher, libraryGame{Path: rom, System: "GBA"}, true) {
			t.Fatal("staged a state although the auto state is the newest")
		}
		if got := autoLoadReadFile(t, auto); got != "auto" {
			t.Fatalf("auto state = %q, want it unchanged", got)
		}
		if staged := gmetaStagedPath(); staged != "" {
			t.Fatalf("staged mark = %q, want none", staged)
		}
	})

	t.Run("resume switches not written", func(t *testing.T) {
		dir, rom, launcher, base := autoLoadSetup(t)
		autoLoadOptions(t, map[string]gameOptions{gameOptionsKey(rom): {AutoLoadNewest: true}})
		auto := filepath.Join(dir, "Game.state.auto")
		autoLoadStateFile(t, auto, "auto", base)
		autoLoadStateFile(t, filepath.Join(dir, "Game.state3"), "slot-three", base.Add(time.Hour))
		// prepareSavestateResume found no RetroArch config: auto-load is not on.
		if prepareGameAutoLoad(launcher, libraryGame{Path: rom, System: "GBA"}, false) {
			t.Fatal("staged a state although the launch's resume switches were not written")
		}
		if got := autoLoadReadFile(t, auto); got != "auto" {
			t.Fatalf("auto state = %q, want it unchanged", got)
		}
	})

	t.Run("launcher is not RetroArch", func(t *testing.T) {
		dir, rom, _, base := autoLoadSetup(t)
		autoLoadOptions(t, map[string]gameOptions{gameOptionsKey(rom): {AutoLoadNewest: true}})
		plain := filepath.Join(dir, "mgba.sh")
		if err := os.WriteFile(plain, []byte("#!/bin/sh\nexec mgba \"$1\"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		auto := filepath.Join(dir, "Game.state.auto")
		autoLoadStateFile(t, auto, "auto", base)
		autoLoadStateFile(t, filepath.Join(dir, "Game.state3"), "slot-three", base.Add(time.Hour))
		if prepareGameAutoLoad(plain, libraryGame{Path: rom, System: "GBA"}, true) {
			t.Fatal("staged a state for a launcher that is not RetroArch")
		}
		if got := autoLoadReadFile(t, auto); got != "auto" {
			t.Fatalf("auto state = %q, want it unchanged", got)
		}
	})

	t.Run("PS2 in ARMSX2", func(t *testing.T) {
		dir, rom, _, base := autoLoadSetup(t)
		autoLoadOptions(t, map[string]gameOptions{gameOptionsKey(rom): {AutoLoadNewest: true}})
		core := filepath.Join(dir, "armsx2_libretro.so")
		if err := os.WriteFile(core, []byte("core"), 0o644); err != nil {
			t.Fatal(err)
		}
		auto := filepath.Join(dir, "Game.state.auto")
		autoLoadStateFile(t, auto, "auto", base)
		autoLoadStateFile(t, filepath.Join(dir, "Game.state3"), "slot-three", base.Add(time.Hour))
		if prepareGameAutoLoad(core, libraryGame{Path: rom, System: "PlayStation 2"}, true) {
			t.Fatal("staged a state for ARMSX2, whose auto-load is always off")
		}
		if got := autoLoadReadFile(t, auto); got != "auto" {
			t.Fatalf("auto state = %q, want it unchanged", got)
		}
	})

	t.Run("core with no .info system id", func(t *testing.T) {
		dir, rom, _, base := autoLoadSetup(t)
		autoLoadOptions(t, map[string]gameOptions{gameOptionsKey(rom): {AutoLoadNewest: true}})
		core := filepath.Join(dir, "fceumm_libretro.so")
		if err := os.WriteFile(core, []byte("core"), 0o644); err != nil {
			t.Fatal(err)
		}
		auto := filepath.Join(dir, "Game.state.auto")
		autoLoadStateFile(t, auto, "auto", base)
		autoLoadStateFile(t, filepath.Join(dir, "Game.state3"), "slot-three", base.Add(time.Hour))
		if prepareGameAutoLoad(core, libraryGame{Path: rom, System: "NES"}, true) {
			t.Fatal("staged a state for a core with no .info system id, whose auto-load is off")
		}
		if got := autoLoadReadFile(t, auto); got != "auto" {
			t.Fatalf("auto state = %q, want it unchanged", got)
		}
	})

	t.Run("no states", func(t *testing.T) {
		_, rom, launcher, _ := autoLoadSetup(t)
		autoLoadOptions(t, map[string]gameOptions{gameOptionsKey(rom): {AutoLoadNewest: true}})
		if prepareGameAutoLoad(launcher, libraryGame{Path: rom, System: "GBA"}, true) {
			t.Fatal("staged a state for a game with none")
		}
	})

	t.Run("state picked on the game page wins", func(t *testing.T) {
		dir, rom, launcher, base := autoLoadSetup(t)
		autoLoadOptions(t, map[string]gameOptions{gameOptionsKey(rom): {AutoLoadNewest: true}})
		auto := filepath.Join(dir, "Game.state.auto")
		slot1 := filepath.Join(dir, "Game.state1")
		autoLoadStateFile(t, auto, "auto", base)
		autoLoadStateFile(t, slot1, "slot-one", base.Add(time.Hour))
		autoLoadStateFile(t, filepath.Join(dir, "Game.state3"), "slot-three", base.Add(2*time.Hour))
		// gmetaPlayWith stages the picked state before it calls launch.
		if err := gmetaStageState(gmetaState{Path: slot1, Slot: 1, Time: base.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if prepareGameAutoLoad(launcher, libraryGame{Path: rom, System: "GBA"}, true) {
			t.Fatal("auto-load replaced the state the player picked")
		}
		if got := autoLoadReadFile(t, auto); got != "slot-one" {
			t.Fatalf("auto state = %q, want the picked state", got)
		}
	})
}

func TestGameOptionsAutoLoadRow(t *testing.T) {
	prevOpen, prevGame, prevOpts, prevCursor, prevChoice, prevScroll :=
		gameOptsUI.open, gameOptsUI.game, gameOptsUI.opts, gameOptsUI.cursor, gameOptsUI.choice, gameOptsUI.scroll
	t.Cleanup(func() {
		gameOptsUI.open, gameOptsUI.game, gameOptsUI.opts = prevOpen, prevGame, prevOpts
		gameOptsUI.cursor, gameOptsUI.choice, gameOptsUI.scroll = prevCursor, prevChoice, prevScroll
	})
	dir, rom, launcher, _ := autoLoadSetup(t)
	plain := filepath.Join(dir, "mgba.sh")
	if err := os.WriteFile(plain, []byte("#!/bin/sh\nexec mgba \"$1\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	optionsPath := autoLoadOptions(t, map[string]gameOptions{gameOptionsKey(rom): {Emulator: launcher}})
	gameOptsUI.open = true
	gameOptsUI.game = libraryGame{Path: rom, Title: "Game", System: "GBA"}
	gameOptsUI.opts = gameOptionsFor(rom)
	gameOptsUI.choice = gameOptionsChoiceNone
	gameOptsUI.scroll = 0

	if got := gameOptionsRowName(gameOptionsRowAutoLoad); got != "Load newest save state" {
		t.Fatalf("row name = %q", got)
	}
	if got := gameOptionsRowHint(gameOptionsRowAutoLoad); got != "RetroArch games start from their newest save state, not only the auto state" {
		t.Fatalf("row hint in RetroArch = %q", got)
	}
	updateGameOptions(rom, func(o gameOptions) gameOptions {
		o.Emulator = plain
		return o
	})
	gameOptsUI.opts = gameOptionsFor(rom)
	if got := gameOptionsRowHint(gameOptionsRowAutoLoad); got != "Needs a RetroArch emulator · pick it in the Emulator row" {
		t.Fatalf("row hint in a standalone emulator = %q", got)
	}
	if err := setGameOptions(rom, gameOptions{}); err != nil {
		t.Fatal(err)
	}
	gameOptsUI.opts = gameOptionsFor(rom)
	if got := gameOptionsRowValue(gameOptionsRowAutoLoad, gameOptions{}); got != "Off" {
		t.Fatalf("row value off = %q", got)
	}
	if got := gameOptionsRowValue(gameOptionsRowAutoLoad, gameOptions{AutoLoadNewest: true}); got != "On" {
		t.Fatalf("row value on = %q", got)
	}
	pos := -1
	for i := 0; i < gameOptionsRows(); i++ {
		if gameOptionsRowAt(i) == gameOptionsRowAutoLoad {
			pos = i
			break
		}
	}
	if pos < 0 {
		t.Fatal("the emulated game's sheet has no Load newest save state row")
	}
	gameOptsUI.cursor = pos
	adjustGameOptions(1)
	if !gameOptsUI.opts.AutoLoadNewest {
		t.Fatal("Right did not switch Load newest save state on")
	}
	if got := gameOptionsFor(rom); !got.AutoLoadNewest {
		t.Fatal("the switch was not stored for the game")
	}
	if !strings.Contains(autoLoadReadFile(t, optionsPath), `"auto_load_newest": true`) {
		t.Fatalf("game-options.json has no auto_load_newest entry:\n%s", autoLoadReadFile(t, optionsPath))
	}
	activateGameOptionsRow()
	if gameOptsUI.opts.AutoLoadNewest {
		t.Fatal("A did not switch Load newest save state off")
	}
	if got := gameOptionsFor(rom); got.AutoLoadNewest || !got.empty() {
		t.Fatalf("options after switching off = %#v, want none stored", got)
	}
	if strings.Contains(autoLoadReadFile(t, optionsPath), "auto_load_newest") {
		t.Fatalf("game-options.json still names the switch after switching it off:\n%s", autoLoadReadFile(t, optionsPath))
	}
	// Ports and browser games have no RetroArch save states.
	for _, system := range []string{html5LibrarySystem, portsLibrarySystem} {
		gameOptsUI.game.System = system
		for i := 0; i < gameOptionsRows(); i++ {
			if gameOptionsRowAt(i) == gameOptionsRowAutoLoad {
				t.Errorf("%s sheet shows Load newest save state", system)
			}
		}
	}
}

// TestGameLaunchPrepareAllStagesNewestState runs the real launch prepare
// sequence (gameLaunchPrepareAll) with a RetroArch config the resume switches
// are written to: the switch stages the newest slot and the rotation in
// prepareGameMenuStates keeps the old auto state as the previous auto save.
func TestGameLaunchPrepareAllStagesNewestState(t *testing.T) {
	dir, rom, launcher, base := autoLoadSetup(t)
	cfg := filepath.Join(t.TempDir(), "retroarch.cfg")
	if err := os.WriteFile(cfg, []byte("savestate_auto_load = \"false\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JUKAHUB_RETROARCH_CFG", cfg)
	autoLoadOptions(t, map[string]gameOptions{gameOptionsKey(rom): {AutoLoadNewest: true}})
	auto := filepath.Join(dir, "Game.state.auto")
	prev := auto + gmetaPrevSuffix
	autoLoadStateFile(t, auto, "auto", base)
	autoLoadStateFile(t, filepath.Join(dir, "Game.state3"), "slot-three", base.Add(time.Hour))

	game := libraryGame{Path: rom, System: "GBA", Title: "Game"}
	gameLaunchPrepareAll(launcher, game)

	if got := autoLoadReadFile(t, auto); got != "slot-three" {
		t.Fatalf("auto state after the launch prepare = %q, want the newest slot's state", got)
	}
	if got := autoLoadReadFile(t, prev); got != "auto" {
		t.Fatalf("previous auto save after the launch prepare = %q, want the old auto state", got)
	}
	raw := autoLoadReadFile(t, cfg)
	if v, ok := retroArchConfigValue(raw, savestateAutoLoadKey); !ok || !strings.EqualFold(v, "true") {
		t.Fatalf("the launch prepare left savestate_auto_load = %q (found %t), want true", v, ok)
	}
	raScopeRestoreNow(t)
	if got := autoLoadReadFile(t, cfg); got != "savestate_auto_load = \"false\"\n" {
		t.Fatalf("after the game the config is %q, want the user's value back", got)
	}
}
