package main

// minigame_framerate_test.go — what a played minigame asks of the loop. The
// seven arcade games move every sixtieth of a second, so dirty-frame
// presentation must present every iteration while one runs, and the main loop
// must give it the real-time apps' 60 fps budget instead of the menus' cadence.
// Flappy at the idle rule was about a frame a second (2026-12-05).

import (
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// minigameGovernor installs a fresh controller as the loop's own and puts the
// minigame globals back afterwards, so a test does not leak a game or a
// cadence into the rest of the package.
func minigameGovernor(t *testing.T) *FrameRateController {
	t.Helper()
	fc := NewFrameRateController()
	oldCtrl := frameRateCtrl
	frameRateCtrl = fc
	t.Cleanup(func() {
		minigameMu.Lock()
		activeGame, gameOver = gameNone, false
		minigameMu.Unlock()
		fc.SetGameActive(false)
		frameRateCtrl = oldCtrl
	})
	return fc
}

// idleFor makes the controller believe nothing has been touched for ms.
func idleFor(fc *FrameRateController, ms uint64) {
	fc.mu.Lock()
	fc.lastInputTime = sdl.GetTicks64() - ms
	fc.mu.Unlock()
}

func TestARunningMinigameAsksForEveryFrame(t *testing.T) {
	if !stillFramesEnabled() {
		t.Skip("Still frames is off: every iteration draws anyway")
	}
	fc := minigameGovernor(t)
	// The player has not touched a button for half a minute: the game's own
	// tick is what moves it, and that must still draw.
	fc.SetLowPower(true)
	idleFor(fc, 30000)

	minigameMu.Lock()
	activeGame = gameFlappy
	gameOver = false
	initFlappy()
	noteMinigameCadence()
	minigameMu.Unlock()

	if !fc.GameActive() {
		t.Fatal("starting a game did not tell the frame governor")
	}
	if !dirtyFrameAnimated(false, false) {
		t.Fatal("a running game left the iteration undrawn: the panel keeps the 1 Hz idle redraw")
	}
	if !realtimeAppActive(&Config{}) {
		t.Fatal("a running game is not on the real-time frame budget")
	}
	if got := realtimeAppLabel(&Config{}); got != "Games" {
		t.Fatalf("the power log's name for a running game = %q, want \"Games\"", got)
	}
}

// TestAGameIsDrawnEveryPoll counts what the loop's own decision answers over a
// second of polls, the way dirtyframe_test.go's TestIdleDrawReduction does:
// the same polls that leave a menu to its 1 Hz safety redraw draw every one
// while a game runs. This is the decision, not a frame on glass.
func TestAGameIsDrawnEveryPoll(t *testing.T) {
	if !stillFramesEnabled() {
		t.Skip("Still frames is off: every iteration draws anyway")
	}
	_ = minigameGovernor(t)

	// animated is the loop's own answer for the screen; nothing else is
	// dirty and no clock minute passes, so what the decision draws is the
	// safety redraw (a menu) or every poll (a game).
	polls := func(animated bool) (int, int) {
		n, drawn := 0, 0
		start := time.Now()
		last := start
		for now := start; now.Sub(start) < time.Second; now = now.Add(16 * time.Millisecond) {
			n++
			if frameShouldPresent(last, now, false, animated, 0, 0) {
				drawn++
				last = now
			}
		}
		return n, drawn
	}

	menuPolls, menuDrawn := polls(false)
	minigameMu.Lock()
	activeGame = gamePong
	gameOver = false
	initPong()
	noteMinigameCadence()
	minigameMu.Unlock()
	if !stillFramesEnabled() {
		t.Skip("Still frames is off: every iteration draws anyway")
	}
	// dirtyFrameAnimated is what the loop feeds this for the games screen.
	if !dirtyFrameAnimated(false, false) {
		t.Fatal("the loop would not draw the polls of a running game")
	}
	gamePolls, gameDrawn := polls(dirtyFrameAnimated(false, false))

	t.Logf("one second of 16 ms polls: Games menu %d/%d drawn, Pong running %d/%d drawn",
		menuDrawn, menuPolls, gameDrawn, gamePolls)
	if gameDrawn != gamePolls {
		t.Fatalf("a running game drew %d of %d polls", gameDrawn, gamePolls)
	}
	if menuDrawn >= menuPolls/2 {
		t.Fatalf("the Games menu drew %d of %d polls, it should idle on the safety redraw", menuDrawn, menuPolls)
	}
}

func TestTheGamesMenuIsStillAMenu(t *testing.T) {
	fc := minigameGovernor(t)
	// No game open: the Games screen is a page of cards, and its frames idle
	// like every other menu's.
	if realtimeAppActive(&Config{}) {
		t.Fatal("the Games screen counted as a live game with none open")
	}
	fc.SetGameActive(true)
	fc.SetGameActive(false)
	minigameMu.Lock()
	activeGame = gameNone
	noteMinigameCadence()
	minigameMu.Unlock()
	if realtimeAppActive(&Config{}) {
		t.Fatal("an ended game kept the real-time frame budget")
	}
}

func TestLeavingTheGameLetsTheLoopIdleAgain(t *testing.T) {
	fc := minigameGovernor(t)

	minigameMu.Lock()
	activeGame = gameSnake
	gameOver = false
	initSnake()
	noteMinigameCadence()
	minigameMu.Unlock()
	if !fc.GameActive() {
		t.Fatal("a running game is not on the real-time frame budget")
	}

	// The back button (ctrlActiveGame's B) leaves the game, and the tick
	// parks: the answer has to come back from that path alone.
	minigameMu.Lock()
	activeGame = gameNone
	gameOver = false
	noteMinigameCadence()
	minigameMu.Unlock()

	if fc.GameActive() {
		t.Fatal("the governor still thinks a game is playing after it was left")
	}
	if realtimeAppActive(&Config{}) {
		t.Fatal("the real-time frame budget outlived the game")
	}
	if got := realtimeAppLabel(&Config{}); got != "" {
		t.Fatalf("a left game is still named %q in the power log", got)
	}
}

// TestLeavingTheGamesScreenEndsTheGame covers the header's Back (or the Start
// menu, a notification) while a game runs: the game is over, and the loop and
// the clock class go back to a menu's, instead of a hidden tick holding the
// real-time budget for a game nobody can see.
func TestLeavingTheGamesScreenEndsTheGame(t *testing.T) {
	fc := minigameGovernor(t)

	minigameMu.Lock()
	activeGame = gameTetris
	gameOver = false
	initTetris()
	noteMinigameCadence()
	minigameMu.Unlock()

	minigameSceneDeparture("Home")
	if !fc.GameActive() {
		t.Fatal("leaving another screen ended the game")
	}
	minigameSceneDeparture("Games")
	if fc.GameActive() {
		t.Fatal("a game survived the Games screen being left")
	}
	if realtimeAppActive(&Config{}) {
		t.Fatal("the real-time frame budget survived the Games screen being left")
	}
}

func TestAGameOverSettlesTheCadence(t *testing.T) {
	fc := minigameGovernor(t)

	minigameMu.Lock()
	activeGame = gameFlappy
	gameOver = false
	initFlappy()
	noteMinigameCadence()
	minigameMu.Unlock()
	if !fc.GameActive() {
		t.Fatal("a running game is not on the real-time frame budget")
	}

	// The run ends: the board with its score and ghost is static and may
	// settle. The tick is what notices, and it returns early on a game over,
	// so the answer has to come before that return.
	minigameMu.Lock()
	gameOver = true
	minigameMu.Unlock()
	tickActiveGame()

	if fc.GameActive() {
		t.Fatal("a game over kept the real-time frame budget")
	}
}
