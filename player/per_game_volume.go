package main

// per_game_volume.go — remember the volume level per game (ROADMAP_LOG.md,
// MustardOS).
//
// Before a library game starts, the level remembered for it in
// data/game-volume.json is applied on top of the user's global volume; the
// global level is kept and put back when the game exits. On exit the mixer's
// level is saved for that game (whether it was changed in the in-game menu or
// with the device's volume keys), so the next launch starts where the last one
// ended. Nothing is written to jukauser.json for the game's own level.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var gameVolumesMu sync.Mutex

// gameVolumeRun is the active launch's bookkeeping. The exit hook runs on the
// game's reaper goroutine and posts the restore to the UI thread.
var gameVolumeRun struct {
	mu      sync.Mutex
	active  bool
	path    string
	prev    int
	restore bool
}

func init() {
	gameLaunchRegisterPrepare(func(_ string, game libraryGame) {
		gameVolumeBeforeLaunch(game.Path)
	})
	gameLaunchRegisterExited(func(game libraryGame, _ string, _ time.Duration, _ error) {
		path := game.Path
		level, ok := systemVolume()
		if !ok {
			if pct, known := volumeCurrent(); known {
				level, ok = pct, true
			}
		}
		if ok {
			gameVolumeRemember(path, level)
		}
		tbxPost(func() { gameVolumeAfterExit(path) })
	})
}

// gameVolumeStorePath is the per-game volume storage file.
func gameVolumeStorePath() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "game-volume.json")
}

// loadGameVolumes reads every remembered level, keyed by normalised game path.
func loadGameVolumes() map[string]int {
	out := map[string]int{}
	path := gameVolumeStorePath()
	if path == "" {
		return out
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	var stored map[string]int
	if err := json.Unmarshal(data, &stored); err != nil {
		return out
	}
	for k, v := range stored {
		if k == "" || v < 0 || v > 100 {
			continue
		}
		out[k] = v
	}
	return out
}

// gameVolumeLookup returns the remembered level for a game.
func gameVolumeLookup(path string) (int, bool) {
	key := gameOptionsKey(path)
	if key == "" {
		return 0, false
	}
	gameVolumesMu.Lock()
	defer gameVolumesMu.Unlock()
	level, ok := loadGameVolumes()[key]
	return level, ok
}

// gameVolumeRemember stores the level the game ended at.
func gameVolumeRemember(path string, level int) {
	key := gameOptionsKey(path)
	if key == "" {
		return
	}
	level = volumeClamp(level)
	gameVolumesMu.Lock()
	defer gameVolumesMu.Unlock()
	all := loadGameVolumes()
	if old, ok := all[key]; ok && old == level {
		return
	}
	all[key] = level
	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return
	}
	storePath := gameVolumeStorePath()
	if storePath == "" {
		return
	}
	if err := os.WriteFile(storePath, data, 0644); err != nil {
		logWarn("game", "cannot save per-game volume: %v", err)
	}
}

// gameVolumeShowLevel keeps Quick Settings' volume slider in step with a level
// applied outside volumeSetLevel.
func gameVolumeShowLevel(pct int) {
	if len(qs.sliders) > 0 && qs.sliders[0].Action == "volume" {
		qs.sliders[0].Value = float64(pct) / 100
		qs.lastVolume = pct
	}
}

// gameVolumeBeforeLaunch applies the game's remembered level. Main thread only.
func gameVolumeBeforeLaunch(path string) {
	if path == "" {
		return
	}
	level, ok := gameVolumeLookup(path)
	if !ok {
		return
	}
	prev := volumeBase()
	applied := volumeApplyLevel(volumeLimitApply(appConfig, volumeClamp(level)))
	gameVolumeShowLevel(applied)
	gameVolumeRun.mu.Lock()
	gameVolumeRun.active = true
	gameVolumeRun.path = path
	gameVolumeRun.prev = prev
	gameVolumeRun.restore = true
	gameVolumeRun.mu.Unlock()
	logInfo("game", "volume for %s: %d%% (was %d%%)", path, applied, prev)
}

// gameVolumeAfterExit puts the user's global level back. Main thread only.
func gameVolumeAfterExit(path string) {
	gameVolumeRun.mu.Lock()
	if !gameVolumeRun.active || gameVolumeRun.path != path {
		gameVolumeRun.mu.Unlock()
		return
	}
	prev, restore := gameVolumeRun.prev, gameVolumeRun.restore
	gameVolumeRun.active = false
	gameVolumeRun.path = ""
	gameVolumeRun.restore = false
	gameVolumeRun.mu.Unlock()
	if !restore {
		return
	}
	applied := volumeApplyLevel(volumeLimitApply(appConfig, volumeClamp(prev)))
	gameVolumeShowLevel(applied)
	logInfo("game", "volume restored to %d%% after %s", applied, path)
}
