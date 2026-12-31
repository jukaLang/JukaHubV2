package main

// game_hints_overlay.go — the game's control chart shown over the picture for
// a few seconds when a game starts (NX Redux's control hints overlay).
//
// The chart is the one the game's Controls card and the in-game Manual already
// show (manControls): its control layout when it has one, otherwise its
// buttons, Turbo and JukaHub's in-game chords. It opens through the in-game
// menu's own overlay (gameassist.go, gamemanual_ingame.go), so the game is
// paused while the chart is up and resumes as soon as it closes. Any button
// closes it early; otherwise it closes by itself after a few seconds. It
// needs the handheld's screen-overlay support, and can be turned off in
// Settings → Controls → "Control hints at game start".

import (
	"os/exec"
	"sync"
	"time"
)

const (
	gameHintsKey   = "gameHintsAtLaunch"
	gameHintsDelay = 3 * time.Second
	gameHintsShow  = 6 * time.Second
	// gameHintsGiveUp is how long an overlay that could not open waits before
	// the launch is forgotten (an alarm, sleep or another overlay holds it).
	gameHintsGiveUp = 15 * time.Second
)

type gameHintsLaunchState struct {
	mu   sync.Mutex
	game libraryGame
	due  time.Time
	has  bool
	done bool
}

var gameHintsLaunch gameHintsLaunchState

func init() {
	gameLaunchRegisterStarted(func(game libraryGame, launcher string, cmd *exec.Cmd) {
		if !gameAssistSupported() {
			return
		}
		gameHintsLaunch.mu.Lock()
		gameHintsLaunch.game = game
		gameHintsLaunch.due = time.Now().Add(gameHintsDelay)
		gameHintsLaunch.has, gameHintsLaunch.done = true, false
		gameHintsLaunch.mu.Unlock()
	})
	gameLaunchRegisterExited(func(game libraryGame, launcher string, ranFor time.Duration, waitErr error) {
		gameHintsLaunch.mu.Lock()
		gameHintsLaunch.has, gameHintsLaunch.done = false, true
		gameHintsLaunch.mu.Unlock()
	})
}

// gameHintsEnabled reports Settings → Controls → "Control hints at game
// start" (on unless turned off).
func gameHintsEnabled(config *Config) bool {
	if config == nil {
		return false
	}
	return customBool(config.Variables.Custom, gameHintsKey, true)
}

// gameHintsSettingsRow is the switch in Settings → Controls.
func gameHintsSettingsRow() setRow {
	return setRow{
		ID:      gameHintsKey,
		Label:   "Control hints at game start",
		Kind:    setKindToggle,
		Detail:  setStatic("Show the game's control chart over the picture for a few seconds when a game starts"),
		Visible: func(*Config) bool { return gameAssistSupported() },
		Get:     gameHintsEnabled,
		Set: func(c *Config, on bool) {
			gameAssistStore(c, gameHintsKey, on)
			setToast("Control hints at game start: " + setOnOff(on))
		},
	}
}

// gameHintsParkedTick runs in the parked main loop while a game owns the
// screen: once the game has had a moment to show its first frames, pause it
// and open its control chart over the picture.
func gameHintsParkedTick(config *Config) {
	if !gameAssistSupported() {
		return
	}
	gameHintsLaunch.mu.Lock()
	has, done := gameHintsLaunch.has, gameHintsLaunch.done
	due, game := gameHintsLaunch.due, gameHintsLaunch.game
	gameHintsLaunch.mu.Unlock()
	if !has || done {
		return
	}
	now := time.Now()
	if !gameHintsEnabled(config) || !gameScreenSuspended() || len(liveScreenChildren()) == 0 {
		gameHintsParkedDone()
		return
	}
	if now.Before(due) {
		return
	}
	if gaOverlay.active || alarmFiringActive() || powerSleepActive() || gmQuitting.Load() || startupLocked() || !gameMenuEnabled(config) {
		if now.Sub(due) >= gameHintsGiveUp {
			gameHintsParkedDone()
		}
		return
	}
	// The game is paused and its last picture is held while the chart is up.
	if !gaOpen(config, gaModeMenu) {
		gameHintsParkedDone()
		return
	}
	gameHintsParkedDone()
	gameHintsOpen(game)
}

func gameHintsParkedDone() {
	gameHintsLaunch.mu.Lock()
	gameHintsLaunch.done = true
	gameHintsLaunch.mu.Unlock()
}

// gameHintsOpen shows just the Controls part over the paused game, with a
// deadline. Main thread, after gaOpen.
func gameHintsOpen(game libraryGame) {
	if !gaOverlay.active {
		return
	}
	title, pairs, note := manControls(game)
	if len(pairs) == 0 {
		return
	}
	gmManText.mu.Lock()
	gmManText.gen++
	gmManText.texts, gmManText.failed, gmManText.ready = nil, nil, nil
	gmManText.mu.Unlock()
	gmManUI.open = true
	gmManUI.openedAt = gaOverlay.openedAt
	gmManUI.parts = []gmManPart{{title: title, pairs: pairs, note: note, guide: -1}}
	gmManUI.part, gmManUI.scroll, gmManUI.page, gmManUI.total = 0, 0, 0, 0
	gmManUI.hints = true
	gmManUI.autoCloseAt = time.Now().Add(gameHintsShow)
}

// gameHintsTick closes the auto-opened chart when its time is up. Called from
// gaTick (gameassist.go). true when it closed the overlay.
func gameHintsTick(now time.Time) bool {
	if !gmManUI.open || !gmManUI.hints || gmManUI.autoCloseAt.IsZero() || now.Before(gmManUI.autoCloseAt) {
		return false
	}
	gmManUI.open = false
	gmManUI.parts = nil
	gmManUI.hints = false
	gmManUI.autoCloseAt = time.Time{}
	if gaOverlay.active {
		gaClose("the control hints time was up", true)
	}
	return true
}
