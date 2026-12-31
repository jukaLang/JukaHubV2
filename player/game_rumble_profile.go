package main

// game_rumble_profile.go — per-game vibration strength (ROADMAP_LOG.md).
//
// A game can remember its own handheld motor strength: Follow settings, Off,
// Soft, Normal or Strong. It is stored in the game's normal record in
// data/game-options.json, so Reset game, Rename file and Delete game already
// carry or clear it with the rest of the game's options.
//
// Before a game starts the selected strength is put on the motor driver's
// max_scale limit (rumblescale.go), which limits every writer of the motor,
// running games included. When the game exits the user's global strength is put
// back. The row is offered only where that writable limit node exists, because
// other motors cannot be limited for a running game.

import (
	"os/exec"
	"strings"
	"sync"
	"time"
)

// gameRumbleRun is the active launch's override. The exit hook runs on the
// game's reaper goroutine and posts the restore to the UI thread.
var gameRumbleRun struct {
	mu     sync.Mutex
	active bool
	path   string
	level  string
}

// gameRumbleStops is the row's ladder, from Follow settings to the strongest.
var gameRumbleStops = [...]string{"", "off", "soft", "normal", "strong"}

// normaliseGameRumble reads a stored per-game strength: "", "off", "soft",
// "normal" or "strong". Anything else follows Settings.
func normaliseGameRumble(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "soft", "normal", "strong":
		return strings.ToLower(strings.TrimSpace(v))
	}
	return ""
}

// gameRumbleLabel is one stop's text: "Follow settings", "Off", "Soft",
// "Normal" or "Strong". Pure.
func gameRumbleLabel(v string) string {
	switch normaliseGameRumble(v) {
	case "off":
		return "Off"
	case "soft":
		return "Soft"
	case "normal":
		return "Normal"
	case "strong":
		return "Strong"
	}
	return "Follow settings"
}

// gameRumbleValue is the game options sheet's right-hand reading.
func gameRumbleValue(v string) string { return gameRumbleLabel(v) }

// cycleGameRumble moves one step along the ladder without wrapping, like the
// brightness row. Left/Right and A (which steps +1) both use it.
func cycleGameRumble(cur string, delta int) string {
	cur = normaliseGameRumble(cur)
	idx := 0
	for i, v := range gameRumbleStops {
		if v == cur {
			idx = i
			break
		}
	}
	idx += delta
	if idx < 0 {
		idx = 0
	}
	if idx >= len(gameRumbleStops) {
		idx = len(gameRumbleStops) - 1
	}
	return gameRumbleStops[idx]
}

// gameRumbleProfilePercent is the motor strength percent to use now. ok is
// true while a game's own override is in force; Off or the global Vibration
// switch being off gives 0. Any goroutine.
func gameRumbleProfilePercent() (int, bool) {
	gameRumbleRun.mu.Lock()
	active, level := gameRumbleRun.active, gameRumbleRun.level
	gameRumbleRun.mu.Unlock()
	if !active || level == "" {
		return 0, false
	}
	if !hapticOn.Load() || level == "off" {
		return 0, true
	}
	if pct := hapticScalePercent(true, level); pct > 0 {
		return pct, true
	}
	// An unknown stored strength follows Settings rather than silencing the
	// motor for the whole game.
	return 0, false
}

// gameRumbleProfileBeforeLaunch applies the game's own strength, remembering
// it for the restore. Main thread only (the prepare hook's thread).
func gameRumbleProfileBeforeLaunch(path string) {
	if path == "" {
		return
	}
	level := normaliseGameRumble(gameOptionsFor(path).Rumble)
	if level == "" {
		return
	}
	if !hapticStrengthLimitAvailable() {
		return
	}
	gameRumbleRun.mu.Lock()
	gameRumbleRun.active = true
	gameRumbleRun.path = path
	gameRumbleRun.level = level
	gameRumbleRun.mu.Unlock()
	hapticsSyncStrength()
	logInfo("game", "vibration for %s: %s (was %s)", path, gameRumbleLabel(level), hapticsLevelNow().label)
}

// gameRumbleProfileAfterExit puts the user's global strength back once that
// game's process is gone. Main thread only.
func gameRumbleProfileAfterExit(path string) {
	gameRumbleRun.mu.Lock()
	if !gameRumbleRun.active || gameRumbleRun.path != path {
		gameRumbleRun.mu.Unlock()
		return
	}
	gameRumbleRun.active = false
	gameRumbleRun.path = ""
	gameRumbleRun.level = ""
	gameRumbleRun.mu.Unlock()
	hapticsSyncStrength()
	logInfo("game", "vibration restored to %s after %s", hapticsLevelNow().label, path)
}

func init() {
	// Started, not prepare: a launch that fails before the process exists must
	// not leave the game's limit on the motor.
	gameLaunchRegisterStarted(func(game libraryGame, _ string, _ *exec.Cmd) {
		gameRumbleProfileBeforeLaunch(game.Path)
	})
	gameLaunchRegisterExited(func(game libraryGame, launcher string, ranFor time.Duration, waitErr error) {
		path := game.Path
		tbxPost(func() { gameRumbleProfileAfterExit(path) })
	})
}
