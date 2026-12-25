package main

// gamebrightness.go — per-game screen brightness (ROADMAP_LOG.md, TortOS).
//
// The game options sheet's Brightness row stores "brightness" in
// data/game-options.json, in percent (0 = follow Settings). Before a library
// game starts, the launch prepare hook lowers or raises the screen to that
// level through the brightness controller; when the game's process exits, the
// level from before the launch is put back. Nothing is saved to jukauser.json,
// so the user's own brightness is unchanged after the game.
//
// The restore runs on the game's reaper goroutine and posts to the UI thread,
// because the brightness worker's mailbox has one sender (brightnessctl.go).

import (
	"fmt"
	"sync"
	"time"
)

const (
	gameBrightnessStep = 10
	gameBrightnessMax  = 100
)

// normaliseGameBrightness maps a stored value onto 0 (follow Settings) or
// 1–100 percent.
func normaliseGameBrightness(v int) int {
	if v <= 0 {
		return 0
	}
	if v > gameBrightnessMax {
		return gameBrightnessMax
	}
	return v
}

// gameBrightnessStops are the row's ladder, from "Follow settings" to 100%.
var gameBrightnessStops = [...]int{0, 10, 20, 30, 40, 50, 60, 70, 80, 90, 100}

// cycleGameBrightness moves one step along the ladder without wrapping, like
// the CPU profile row. Left/Right and A (which steps +1) both use it.
func cycleGameBrightness(cur, delta int) int {
	cur = normaliseGameBrightness(cur)
	idx := 0
	for i, v := range gameBrightnessStops {
		if v == cur {
			idx = i
			break
		}
	}
	idx += delta
	if idx < 0 {
		idx = 0
	}
	if idx >= len(gameBrightnessStops) {
		idx = len(gameBrightnessStops) - 1
	}
	return gameBrightnessStops[idx]
}

// gameBrightnessValue is the sheet's right-hand reading.
func gameBrightnessValue(v int) string {
	v = normaliseGameBrightness(v)
	if v == 0 {
		return "Follow settings"
	}
	return fmt.Sprintf("%d%%", v)
}

// gameBrightnessRun is the launch's saved brightness, guarded by mu because
// the exit hook runs on the reaper goroutine.
var gameBrightnessRun struct {
	mu     sync.Mutex
	active bool
	path   string
	prev   int
}

func init() {
	gameLaunchRegisterPrepare(func(launcher string, game libraryGame) {
		gameBrightnessBeforeLaunch(game.Path)
	})
	gameLaunchRegisterExited(func(game libraryGame, launcher string, ranFor time.Duration, waitErr error) {
		path := game.Path
		tbxPost(func() { gameBrightnessAfterExit(path) })
	})
}

// gameBrightnessBeforeLaunch applies the game's own brightness, remembering
// the level to put back. Main thread only (the prepare hook's thread).
func gameBrightnessBeforeLaunch(path string) {
	if path == "" {
		return
	}
	opts := gameOptionsFor(path)
	level := normaliseGameBrightness(opts.Brightness)
	if level <= 0 {
		return
	}
	prev := brightnessBase()
	applied := brightnessApplyLevel(level)
	gameBrightnessRun.mu.Lock()
	gameBrightnessRun.active = true
	gameBrightnessRun.path = path
	gameBrightnessRun.prev = prev
	gameBrightnessRun.mu.Unlock()
	logInfo("game", "brightness for %s: %d%% (was %d%%)", path, applied, prev)
}

// gameBrightnessAfterExit puts the user's brightness back once that game's
// process is gone. Main thread only.
func gameBrightnessAfterExit(path string) {
	gameBrightnessRun.mu.Lock()
	if !gameBrightnessRun.active || gameBrightnessRun.path != path {
		gameBrightnessRun.mu.Unlock()
		return
	}
	prev := gameBrightnessRun.prev
	gameBrightnessRun.active = false
	gameBrightnessRun.path = ""
	gameBrightnessRun.mu.Unlock()
	brightnessApplyLevel(prev)
	logInfo("game", "brightness restored to %d%% after %s", prev, path)
}
