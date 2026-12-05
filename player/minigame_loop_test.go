package main

// minigame_loop_test.go — every arcade minigame, driven through the loop the
// window runs.
//
// The earlier proof was the decision predicate with one game (Flappy's frame
// asked for, Pong polled by hand). This one plays each of the games the menu
// lists through the real per-iteration path: dirtyFrameDue decides, the tick
// the 60 Hz goroutine calls moves the game, the Games screen's own render
// draws it into a real renderer and Present hands the frame over — then it
// reports how many of the second's iterations actually drew and what one
// iteration's update+render+present cost.
//
// It exists because a game whose render never asks for a frame, or whose tick
// parks, is a bug nobody should have to find with their eyes (2026-12-05:
// Flappy and the rest were presented about once a second).

import (
	"hash/fnv"
	"sort"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// minigameNamesUnderTest reads the arcade games off the Games menu — the list
// the screen draws — so the test enumerates them from the code and not from a
// hand-kept copy: every entry with no scene of its own is a minigame played on
// that screen.
func minigameNamesUnderTest(config *Config) []gameEntry {
	var out []gameEntry
	for _, g := range gameMenuEntries(config) {
		if g.scene == "" && g.id != gameNone {
			out = append(out, g)
		}
	}
	return out
}

// minigameStillRunning reports whether the game is being played (not over),
// for the harness's restart between runs.
func minigameStillRunning() bool {
	minigameMu.Lock()
	defer minigameMu.Unlock()
	return minigameFrameActive()
}

type minigameLoopResult struct {
	name         string
	polls, drawn int
	work         []time.Duration // steady state only: the first frames warm the caches
	warm         []time.Duration // the game's first frames, cold text and shape caches
	// distinct is how many different pictures the sampled frames held: one
	// means the screen never changed, which for a game whose world moves by
	// itself means its own tick is not advancing.
	distinct int
	moves    bool
}

func (r minigameLoopResult) stats() (avg, p95, max time.Duration) {
	if len(r.work) == 0 {
		return 0, 0, 0
	}
	sorted := append([]time.Duration(nil), r.work...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	var total time.Duration
	for _, d := range sorted {
		total += d
	}
	p95 = sorted[min(len(sorted)-1, len(sorted)*95/100)]
	return total / time.Duration(len(sorted)), p95, sorted[len(sorted)-1]
}

// TestEveryMinigameDrawsEveryPollOfTheRealLoop plays each game for a simulated
// second through dirtyFrameDue -> tickActiveGame -> the Games scene's render ->
// Present, and requires a frame on every iteration of that second.
func TestEveryMinigameDrawsEveryPollOfTheRealLoop(t *testing.T) {
	if !stillFramesEnabled() {
		t.Skip("Still frames is off: every iteration draws anyway")
	}
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Fatalf("initialize SDL video: %v", err)
	}
	if err := ttf.Init(); err != nil {
		t.Fatalf("initialize SDL_ttf: %v", err)
	}

	cfg := focusMenuConfig()
	currentSceneIndex = sceneIndexExact(cfg, "Games")
	appConfig = cfg

	oldCtrl := frameRateCtrl
	fc := NewFrameRateController()
	frameRateCtrl = fc
	t.Cleanup(func() {
		minigameMu.Lock()
		activeGame, gameOver = gameNone, false
		minigameMu.Unlock()
		fc.SetGameActive(false)
		frameRateCtrl = oldCtrl
	})
	// The handheld's defaults: Low Power on, and a thumb off the pad.
	fc.SetLowPower(true)
	idleFor(fc, 30000)

	surface, err := sdl.CreateRGBSurface(0, screenWidth, screenHeight, 32, 0, 0, 0, 0)
	if err != nil {
		t.Fatalf("create surface: %v", err)
	}
	defer surface.Free()
	renderer, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil {
		t.Fatalf("create renderer: %v", err)
	}
	defer func() {
		// Text and shape textures belong to this renderer: clear the caches
		// while it is still alive (focus_visibility_test.go does the same).
		ClearTextCache()
		ClearShapeCache()
		ClearIconAtlas()
		renderer.Destroy()
	}()
	renderer.SetDrawColor(ColorBackground.R, ColorBackground.G, ColorBackground.B, 255)
	renderer.Clear()

	// The frames have to carry the games' own text (score, titles): a run
	// without a font would measure a cheaper screen than the one on glass.
	if font, _ := getCachedFont(cfg, "medium"); font == nil {
		t.Fatal("no font resolved: the measured frames would draw no text")
	}

	scene := gamesScene{}
	games := minigameNamesUnderTest(cfg)
	if len(games) < 7 {
		t.Fatalf("the Games menu lists %d minigames, want the whole arcade", len(games))
	}

	var results []minigameLoopResult
	for _, g := range games {
		r := playOneSecondOfMinigame(t, scene, renderer, cfg, g)
		r.moves = minigameWorldMovesByItself(g.id)
		results = append(results, r)
	}

	for _, r := range results {
		avg, p95, max := r.stats()
		var warmMax time.Duration
		for _, d := range r.warm {
			if d > warmMax {
				warmMax = d
			}
		}
		t.Logf("%-13s %2d/%2d frames drawn, %d distinct frames, update+render+present avg %.2f ms (%.0f%% of the 16 ms budget), p95 %.2f ms, max %.2f ms (first frames, cold caches: %.2f ms)",
			r.name, r.drawn, r.polls, r.distinct, float64(avg)/float64(time.Millisecond),
			100*float64(avg)/float64(16*time.Millisecond),
			float64(p95)/float64(time.Millisecond), float64(max)/float64(time.Millisecond),
			float64(warmMax)/float64(time.Millisecond))
	}
	for _, r := range results {
		if r.drawn != r.polls {
			t.Errorf("%s drew %d of %d loop iterations", r.name, r.drawn, r.polls)
		}
		avg, p95, _ := r.stats()
		if avg >= 16*time.Millisecond {
			t.Errorf("%s: update+render+present averages %.2f ms, over the 16 ms frame budget",
				r.name, float64(avg)/float64(time.Millisecond))
		}
		// The 95th percentile is the frame that has to fit: one stray
		// scheduler or GC pause in a 63-frame harness is the machine, not
		// the game, and the max is reported beside it.
		if p95 >= 16*time.Millisecond {
			t.Errorf("%s: the 95th percentile frame costs %.2f ms, over the 16 ms frame budget",
				r.name, float64(p95)/float64(time.Millisecond))
		}
		// The frames were drawn; did the game's own timing run? Snake's step
		// timer, Flappy's gravity, Tetris's drop and the balls move the
		// picture in a second, so those frames must differ.
		if r.moves && r.drawn >= 12 && r.distinct < 2 {
			t.Errorf("%s drew %d frames but all of them were the same picture: its own tick is not advancing",
				r.name, r.drawn)
		}
	}
}

// minigamePress is the press a player makes to set a game moving, delivered
// through the Games screen's own input handler: Brick Breaker's ball waits on
// the paddle until it is launched, and Flappy's bird waits for its first flap.
// Without it those two pictures would sit still, which is the design and not a
// stopped tick.
func minigamePress(id gameID) *sdl.KeyboardEvent {
	switch id {
	case gameBrickBreaker, gameFlappy:
		return &sdl.KeyboardEvent{
			Type:   sdl.KEYDOWN,
			Keysym: sdl.Keysym{Sym: sdl.K_SPACE, Scancode: sdl.GetScancodeFromKey(sdl.K_SPACE)},
		}
	}
	return nil
}

// playOneSecondOfMinigame runs the loop's second for one game: startGame (the
// entry the card and the library use), then 16 ms iterations of the loop's
// own decision, the tick, the scene's render and Present.
func playOneSecondOfMinigame(t *testing.T, scene gamesScene, renderer *sdl.Renderer, cfg *Config, g gameEntry) minigameLoopResult {
	t.Helper()
	res := minigameLoopResult{name: g.name}
	startGame(g.id)
	defer func() {
		minigameMu.Lock()
		activeGame, gameOver = gameNone, false
		noteMinigameCadence()
		minigameMu.Unlock()
	}()

	// A fresh presentation history: the loop's first frame always draws.
	framesPresented = framePresented{}
	sampled := map[uint64]bool{}
	// One buffer for every sampled frame: a fresh 3.7 MB slice per sample
	// made the harness's own garbage a suspect in the frame times.
	px := make([]byte, int(screenWidth*screenHeight*4))
	deadline := time.Now().Add(time.Second)
	next := time.Now()
	for time.Now().Before(deadline) {
		now := time.Now()
		animating := dirtyFrameAnimated(false, false)
		res.polls++
		if dirtyFrameDue(now, animating, false) {
			t0 := time.Now()
			// The tick goroutine's call, then the Games screen's frame.
			tickActiveGame()
			if !scene.render(renderer, cfg) {
				t.Fatalf("%s: the Games screen did not draw", g.name)
			}
			renderer.Present()
			// The first frames of a game pay for cold text and shape caches,
			// as the real first frame after a screen switch does; the budget
			// is about the frames after that.
			if spent := time.Since(t0); res.drawn < 3 {
				res.warm = append(res.warm, spent)
			} else {
				res.work = append(res.work, spent)
			}
			res.drawn++
			// A player taps: Brick Breaker's serve and Flappy's flap.
			if press := minigamePress(g.id); press != nil && res.drawn%12 == 0 {
				handleActiveGameInput(press)
			}
			// Every twelfth frame, look at what reached the surface. Reading
			// it back is not part of the frame's cost, so it is not timed.
			if res.drawn%12 == 0 && len(sampled) < 3 {
				sampled[minigameSurfaceHash(t, renderer, px)] = true
			}
		}
		// A game that ends during the second is restarted through the same
		// entry the card uses: this test is about frames, not skill.
		if !minigameStillRunning() {
			startGame(g.id)
		}
		next = next.Add(16 * time.Millisecond)
		if d := time.Until(next); d > 0 {
			time.Sleep(d)
		}
	}
	res.distinct = len(sampled)
	return res
}

// minigameSurfaceHash reads the frame the renderer holds and hashes it, so two
// frames can be told apart.
func minigameSurfaceHash(t *testing.T, renderer *sdl.Renderer, px []byte) uint64 {
	t.Helper()
	if err := renderer.ReadPixels(nil, sdl.PIXELFORMAT_ARGB8888, unsafe.Pointer(&px[0]), int(screenWidth*4)); err != nil {
		t.Fatalf("read the frame: %v", err)
	}
	h := fnv.New64a()
	_, _ = h.Write(px)
	return h.Sum64()
}

// minigameWorldMovesByItself is false for the two puzzles that change only on
// input: 2048 and Minesweeper sit still until a key is pressed, so identical
// frames there are the design, not a stopped tick.
func minigameWorldMovesByItself(id gameID) bool {
	return id != game2048 && id != gameMinesweeper
}

// minigameAnimatingSources names what dirtyFrameAnimated says is moving right
// now, for a failing idle-menu run: the screen's own frames are what this test
// is about, so a leftover animation from another test has to be told apart
// from a game that is still asking.
func minigameAnimatingSources() string {
	var on []string
	add := func(name string, v bool) {
		if v {
			on = append(on, name)
		}
	}
	add("player", playerPhase() == "playing")
	add("backdrop", frameRateCtrl != nil && frameRateCtrl.BackdropRequested())
	add("ambient", ambientIsActive())
	add("screensaver", ss.active)
	add("alarm", alarmFiringActive())
	add("game-assist", gameAssistOverlayActive())
	add("toast", toastOnScreen(sdl.GetTicks64()))
	add("saver-toast", saverToastShowing())
	add("install", installBarProgressing())
	add("busy", activityBusyActive(time.Now()))
	add("volume-hud", volumeHUDVisible())
	add("power-card", powerKeyCardRequested.Load())
	add("screenshot", screenshotRequested || companionScreenPending() || castUIFrameDue(time.Now()))
	add("still-frames", !stillFramesEnabled())
	return strings.Join(on, ",")
}

// TestTheGamesMenuDrawsNothingPerIteration drives the same loop with no game
// open: the Games screen is a page of cards, so a second of iterations must
// cost the safety redraw at most, not a frame each.
func TestTheGamesMenuDrawsNothingPerIteration(t *testing.T) {
	if !stillFramesEnabled() {
		t.Skip("Still frames is off: every iteration draws anyway")
	}
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Fatalf("initialize SDL video: %v", err)
	}
	if err := ttf.Init(); err != nil {
		t.Fatalf("initialize SDL_ttf: %v", err)
	}
	cfg := focusMenuConfig()
	currentSceneIndex = sceneIndexExact(cfg, "Games")
	appConfig = cfg

	// Another test's install bar is an animation of its own, and this pass
	// judges the Games screen's own frames: clear it rather than let a
	// leftover overlay decide what this test measures.
	resetInstallBar()

	oldCtrl := frameRateCtrl
	fc := NewFrameRateController()
	frameRateCtrl = fc
	t.Cleanup(func() {
		fc.SetGameActive(false)
		frameRateCtrl = oldCtrl
	})
	minigameMu.Lock()
	activeGame, gameOver = gameNone, false
	noteMinigameCadence()
	minigameMu.Unlock()

	surface, err := sdl.CreateRGBSurface(0, screenWidth, screenHeight, 32, 0, 0, 0, 0)
	if err != nil {
		t.Fatalf("create surface: %v", err)
	}
	defer surface.Free()
	renderer, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil {
		t.Fatalf("create renderer: %v", err)
	}
	defer func() {
		ClearTextCache()
		ClearShapeCache()
		ClearIconAtlas()
		renderer.Destroy()
	}()

	scene := gamesScene{}
	framesPresented = framePresented{}
	drawn, polls := 0, 0
	deadline := time.Now().Add(time.Second)
	next := time.Now()
	for time.Now().Before(deadline) {
		now := time.Now()
		animating := dirtyFrameAnimated(false, false)
		polls++
		if dirtyFrameDue(now, animating, false) {
			scene.render(renderer, cfg)
			renderer.Present()
			drawn++
		}
		next = next.Add(16 * time.Millisecond)
		if d := time.Until(next); d > 0 {
			time.Sleep(d)
		}
	}
	t.Logf("Games menu with no game open: %d frame(s) drawn in %d loop iterations", drawn, polls)
	// The Games screen's own frames are the ones a game asks for; with no
	// game open it must ask for none and hold no budget.
	if fc.GameActive() || frameRateCtrl.BackdropRequested() || realtimeAppActive(cfg) {
		t.Fatal("the idle Games menu asks for frames or holds the real-time budget")
	}
	// A second of iterations may still cost a frame or two to something else
	// on screen (a toast another test raised, an install bar finishing).
	// That is that feature's animation, not the Games screen's; say so
	// rather than pass silently, and fail when nothing else explains it.
	if sources := minigameAnimatingSources(); drawn > 1 {
		if sources == "" {
			t.Fatalf("the idle Games menu drew %d of %d iterations with nothing else animating", drawn, polls)
		}
		t.Logf("those frames came from another feature animating (%s), not from the Games screen", sources)
	}
}
