package main

// castautogames.go — Screen Share's Auto-share games: the handheld's TV mode.
//
// A game owns the whole screen, so the Screen Share panel cannot be opened
// while one runs. Turning Auto-share games on in the panel lets a game started
// from the library switch Screen Share on by itself (on the same-Wi-Fi link,
// not the public internet one) and switch it off again when the game exits —
// unless sharing was already on before the launch. The TV page opens before
// the game does and starts showing it as soon as the share comes up; the
// handheld stays in the player's hands as the controller.

import (
	"os/exec"
	"sync/atomic"
	"time"
)

// castAutoGamesKey is the saved setting in the user config's Custom map.
const castAutoGamesKey = "castAutoGames"

// castAutoGamesFor reads Auto-share games: off unless turned on, and only on a
// device that can share a game's picture at all.
func castAutoGamesFor(config *Config) bool {
	if config == nil || !castGamesSupported() {
		return false
	}
	return customBool(config.Variables.Custom, castAutoGamesKey, false)
}

// castAutoShared records that this share was started by a game launch, so the
// game's exit stops it again. Main-thread hooks only.
var castAutoShared atomic.Bool

func init() {
	gameLaunchRegisterStarted(func(game libraryGame, launcher string, cmd *exec.Cmd) {
		castAutoGamesStarted()
	})
	gameLaunchRegisterExited(func(game libraryGame, launcher string, ranFor time.Duration, waitErr error) {
		// The exit hook runs on the game's reaper goroutine; castSetEnabled
		// reads the config and touches UI state, so it belongs on the main thread.
		tbxPost(castAutoGamesExited)
	})
}

// castAutoGamesStarted is the game's start (gameLaunchRegisterStarted, main
// thread): turn sharing on when Auto-share games asked for it.
func castAutoGamesStarted() {
	if castIsEnabled() || !castAutoGamesFor(appConfig) {
		return
	}
	if why := castShareBlocked(); why != "" {
		logInfo("cast", "auto-share games skipped: %s", why)
		return
	}
	castAutoShared.Store(true)
	castSetEnabledWithInternet(true, false)
	logInfo("cast", "a game started: Screen Share on for the TV (Auto-share games)")
}

// castAutoGamesExited is posted to the main thread when the game is gone:
// stop the share if this launch was what started it.
func castAutoGamesExited() {
	if !castAutoShared.Swap(false) {
		return
	}
	if castIsEnabled() {
		castSetEnabled(false)
		logInfo("cast", "the game ended: Screen Share off (Auto-share games)")
	}
}
