package main

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// ──────────────────────────────────────────────────────────────────────
// Games Collection — JukaHub's built-in games
// Accessible from Start Menu or the Games scene
// ──────────────────────────────────────────────────────────────────────

// Game selector
type gameID int

const (
	gameNone gameID = iota
	gameSnake
	gameTetris
	game2048
	gamePong
	gameMinesweeper
	gameFlappy
	gameBrickBreaker // brickbreaker.go
)

var (
	activeGame    gameID = gameNone
	gameOver      bool
	gameScore     int
	gameStartTime time.Time
)

// ──────────────────────────────────────────────────────────────────────
// Game selector menu
// ──────────────────────────────────────────────────────────────────────

type gameEntry struct {
	name  string
	icon  string
	desc  string
	id    gameID
	scene string // a standalone game scene, rather than an arcade minigame
}

var gameList = []gameEntry{
	{name: "JukaLand", icon: "[J]", desc: "Build and explore a block world", scene: "JukaLand"},
	{name: "Machines", icon: "[M]", desc: "Physics playground: build, throw, score", scene: machinesSceneName},
	{name: "Snake", icon: "🐍", desc: "Classic snake — eat, grow, survive", id: gameSnake},
	{name: "Tetris", icon: "[T]", desc: "Stack blocks, clear lines", id: gameTetris},
	{name: "2048", icon: "[2]", desc: "Merge tiles, reach 2048", id: game2048},
	{name: "Pong", icon: "[P]", desc: "Classic paddle ball", id: gamePong},
	{name: "Minesweeper", icon: "[M]", desc: "Flag mines, clear the board", id: gameMinesweeper},
	{name: "Flappy", icon: "[F]", desc: "Flap through the pipes", id: gameFlappy},
	{name: "Brick Breaker", icon: "[B]", desc: "Break the wall with paddle and ball", id: gameBrickBreaker},
	// The pocket groovebox (synth.go), also a tile in the Tools hub.
	{name: "Synth", icon: "[S]", desc: "Make beats on the groovebox", scene: synthSceneName},
	// Klondike with undo and a saved game (solitaire*.go), also on the Apps
	// screen.
	{name: "Solitaire", icon: "[S]", desc: "Klondike with undo and resume", scene: solitaireSceneName},
	// Race a friend's run of the arcade games, or your own best (ghost_ui.go).
	{name: "Ghost Challenges", icon: "[G]", desc: "Race a friend's run, or your best", scene: ghostSceneName},
}

var gameMenuCursor int

const gameMenuCols = 4

// A custom config can omit a scene game (JukaLand, Synth). Keep a card only
// when it can open.
func gameMenuEntries(config *Config) []gameEntry {
	out := make([]gameEntry, 0, len(gameList))
	for _, g := range gameList {
		if g.scene != "" && (config == nil || sceneIndexExact(config, g.scene) < 0) {
			continue
		}
		out = append(out, g)
	}
	return out
}

func openGameMenuEntry(config *Config, entry gameEntry) {
	if entry.scene != "" {
		if idx := sceneIndexExact(config, entry.scene); idx >= 0 {
			changeSceneTo(config, idx)
		}
		return
	}
	startGame(entry.id)
}

func renderGamesMenu(renderer *sdl.Renderer, config *Config) {
	// Background: Home's backdrop, the one every screen stands on.
	drawAppBackdrop(renderer, config, screenWidth, screenHeight)

	titleFont, _ := getCachedFont(config, "large")
	bodyFont, _ := getCachedFont(config, "medium")
	smallFont, _ := getCachedFont(config, "small")

	// Title
	title := "Games"
	tw, _, _ := measureUIText(titleFont, title)
	drawText(renderer, titleFont, title, (screenWidth-int32(tw))/2, 40, getAccentColor(config), textAlignLeft)

	games := gameMenuEntries(config)
	if gameMenuCursor >= len(games) {
		gameMenuCursor = len(games) - 1
	}
	const gameCols = gameMenuCols
	cardW := (screenWidth - 52 - 20*(gameCols-1)) / gameCols
	gap := int32(20)
	startX := (screenWidth - (cardW*gameCols + gap*(gameCols-1))) / 2
	startY := int32(142)
	// The cards share the height between the heading and the footer line, so
	// a third row (nine games and more) still ends above the footer instead
	// of running off a 720p screen at a fixed 190 px.
	rows := int32((len(games) + gameCols - 1) / gameCols)
	cardH := int32(190)
	if rows > 0 {
		cardH = min(cardH, max((screenHeight-56-startY-gap*(rows-1))/rows, 72))
	}
	// The line under the title describes the focused game in full; a card is
	// too narrow for it, and the band it needed hid half of the cover.
	if smallFont != nil && gameMenuCursor >= 0 && gameMenuCursor < len(games) {
		desc := ellipsize(smallFont, games[gameMenuCursor].desc, screenWidth-2*startX)
		dw, _, _ := measureUIText(smallFont, desc)
		drawText(renderer, smallFont, desc, (screenWidth-int32(dw))/2, 102, ColorTextSecondary(), textAlignLeft)
	}

	for i, g := range games {
		col := i % gameCols
		row := i / gameCols
		cx := startX + int32(col)*(cardW+gap)
		cy := startY + int32(row)*(cardH+gap)
		focused := i == gameMenuCursor

		// Card background
		bgColor := ColorCard
		if focused {
			bgColor = ColorCardFocus
		}
		fillRoundedRect(renderer, cx, cy, cardW, cardH, 12, bgColor)

		// Every game shows its embedded cover across the card (the arcade
		// minigames as well as JukaLand, the Synth and Solitaire;
		// builtin_games.go), its picture without the cover's title pill. The
		// name sits on a slim dark band along the bottom, so the picture above
		// stays clear; the band takes the place of the "Press A" hint.
		covered := false
		if tex := builtInCoverTexture(renderer, builtInMenuCover(g)); tex != nil {
			covered = drawCoverTopFill(renderer, tex, sdl.Rect{X: cx + 4, Y: cy + 4, W: cardW - 8, H: cardH - 8}, builtInCoverArtShare)
		}
		textY := cy + 24 // the name's top; the description sits 32 px lower
		if covered {
			bandH := int32(40)
			if bodyFont != nil {
				bandH = int32(bodyFont.Height()) + 10
			}
			bandH = min(bandH, cardH-8)
			bandY := cy + cardH - 4 - bandH
			fillRoundedRect(renderer, cx+4, bandY, cardW-8, bandH, 0, WithAlpha(ColorBackground, 200))
			textY = bandY + 5
		}

		if focused {
			strokeRoundedRect(renderer, cx, cy, cardW, cardH, 12, 2, getAccentColor(config))
		}

		// Icon: the card's fallback mark, without the placeholder brackets
		// the menu entries carry it in.
		if titleFont != nil && !covered {
			iconFont, _ := getCachedFont(config, "large")
			icon := strings.Trim(strings.TrimSpace(g.icon), "[]")
			if icon != "" {
				drawText(renderer, iconFont, icon, cx+20, cy+20, ColorTextPrimary(), textAlignLeft)
			}
		}

		// Name
		if bodyFont != nil {
			nameCol := ColorTextPrimary()
			nameX := cx + 80
			if covered {
				// The band's own ink, so the name still reads when the page
				// is light and the band a pale wash.
				nameCol, nameX = ColorTextPrimary(), cx+20
			}
			if focused {
				nameCol = getAccentColor(config)
			}
			drawText(renderer, bodyFont, g.name, nameX, textY, nameCol, textAlignLeft)
		}

		// A card without a cover has room for its own description.
		if smallFont != nil && !covered {
			desc := ellipsize(smallFont, g.desc, cardW-100)
			drawText(renderer, smallFont, desc, cx+80, textY+32, ColorTextSecondary(), textAlignLeft)
		}

		// "Press A to play" hint, on a card tall enough to keep it clear of
		// the description.
		if focused && smallFont != nil && !covered && cardH >= 120 {
			hint := hintSentence("Press %s to play", "A", "Play")
			hw, _, _ := measureUIText(smallFont, hint)
			drawText(renderer, smallFont, hint, cx+cardW-int32(hw)-20, cy+cardH-32, getAccentColor(config), textAlignLeft)
		}
	}

	// Footer
	if smallFont != nil {
		footer := hintLine(FooterHint{"D-Pad", "Navigate"}, FooterHint{"A", "Select"}, FooterHint{"B", "Back"})
		fw, _, _ := measureUIText(smallFont, footer)
		drawText(renderer, smallFont, footer, (screenWidth-int32(fw))/2, screenHeight-40, ColorTextTertiary(), textAlignLeft)
	}
}

func handleGamesMenuInput(event *sdl.KeyboardEvent, config *Config) bool {
	if activeGame != gameNone || gameOver {
		return false
	}
	games := gameMenuEntries(config)
	if gameMenuCursor >= len(games) {
		gameMenuCursor = len(games) - 1
	}
	switch event.Keysym.Sym {
	case sdl.K_UP:
		if gameMenuCursor >= gameMenuCols {
			gameMenuCursor -= gameMenuCols
		}
		PlayNavSound()
	case sdl.K_DOWN:
		if gameMenuCursor+gameMenuCols < len(games) {
			gameMenuCursor += gameMenuCols
		} else if gameMenuCursor/gameMenuCols < (len(games)-1)/gameMenuCols {
			// The row below is shorter: land on its last card.
			gameMenuCursor = len(games) - 1
		}
		PlayNavSound()
	case sdl.K_LEFT:
		if gameMenuCursor%gameMenuCols > 0 {
			gameMenuCursor--
		}
		PlayNavSound()
	case sdl.K_RIGHT:
		if gameMenuCursor%gameMenuCols < gameMenuCols-1 && gameMenuCursor+1 < len(games) {
			gameMenuCursor++
		}
		PlayNavSound()
	case sdl.K_RETURN, sdl.K_a:
		openGameMenuEntry(config, games[gameMenuCursor])
		PlayActivateSound()
	case sdl.K_ESCAPE, sdl.K_b:
		// Go back to previous scene
		if idx := findSceneIndex(appConfig, "Main"); idx >= 0 {
			changeSceneTo(appConfig, idx)
		}
		PlayBackSound()
	default:
		return false
	}
	return true
}

// minigameWake starts the tick loop (main.go) when a game opens; with no game
// open the loop waits here instead of ticking.
var minigameWake = make(chan struct{}, 1)

// minigameMu guards the arcade games' state between the UI thread (input,
// drawing, starting a game) and that tick goroutine. Without it a gravity
// tick could move or place a Tetris piece while a frame was drawing it, or
// place the same piece a second time when it met a hard drop.
var minigameMu sync.Mutex

// minigameFrameActive is whether a game is on screen and still moving, read
// with minigameMu held. A game over screen is still drawn (its score and its
// ghost), but nothing on it moves, so it may settle to the idle cadence.
func minigameFrameActive() bool { return activeGame != gameNone && !gameOver }

// noteMinigameCadence tells the frame governor whether a minigame is being
// played (adaptive.go's SetGameActive), which keeps the games at the active
// cadence and makes dirty-frame presentation draw every iteration. Called
// with minigameMu held: from the tick that moves the game, and from the
// places that open or leave one, because the tick parks while no game is open
// and would otherwise leave the last answer standing.
func noteMinigameCadence() {
	if frameRateCtrl != nil {
		frameRateCtrl.SetGameActive(minigameFrameActive())
	}
}

// minigameSceneDeparture clears a game the Games screen was playing when that
// screen is left any other way than the game's own Esc or B (the header's
// Back pill, the Start menu, a notification, core.go's transition). The tick
// would otherwise keep moving a game nobody can see and the loop would keep
// the real-time apps' 60 fps budget and clock class for it.
func minigameSceneDeparture(leaving string) {
	if leaving != "Games" {
		return
	}
	minigameMu.Lock()
	activeGame = gameNone
	gameOver = false
	noteMinigameCadence()
	minigameMu.Unlock()
}

// gameStartQueued is an arcade game the library opened
// (openBuiltInLibraryGame). It starts on the Games screen's first frame after
// the scene fade, so Flappy's bird does not fall and Snake does not crawl
// under the fade; gameStartQueuedAt drops a request whose switch never came.
var (
	gameStartQueued   gameID
	gameStartQueuedAt uint64
)

// queueGameStart opens id on the Games screen once the switch there has
// finished, with the cursor on its card for when the game is left.
func queueGameStart(config *Config, id gameID) {
	minigameMu.Lock()
	activeGame = gameNone
	gameOver = false
	noteMinigameCadence()
	minigameMu.Unlock()
	gameStartQueued, gameStartQueuedAt = id, sdl.GetTicks64()
	for i, g := range gameMenuEntries(config) {
		if g.scene == "" && g.id == id {
			gameMenuCursor = i
			break
		}
	}
}

// startQueuedGame runs on the Games screen's frames: a queued game starts
// once no fade is under way.
func startQueuedGame() {
	if gameStartQueued == gameNone || transitionPhase != "none" {
		return
	}
	id := gameStartQueued
	gameStartQueued = gameNone
	if sdl.GetTicks64()-gameStartQueuedAt < 5000 {
		startGame(id)
	}
}

func startGame(id gameID) {
	minigameMu.Lock()
	defer minigameMu.Unlock()
	gameStartQueued = gameNone
	activeGame = id
	select {
	case minigameWake <- struct{}{}:
	default:
	}
	gameOver = false
	noteMinigameCadence()
	gameScore = 0
	gameStartTime = time.Now()
	trophyEvent(tkArcadePlay)
	switch id {
	case gameSnake:
		trophyEventDistinct(tkArcadeGames, "snake")
		initSnake()
	case gameTetris:
		trophyEventDistinct(tkArcadeGames, "tetris")
		initTetris()
	case game2048:
		trophyEventDistinct(tkArcadeGames, "2048")
		init2048()
	case gamePong:
		trophyEventDistinct(tkArcadeGames, "pong")
		initPong()
	case gameMinesweeper:
		trophyEventDistinct(tkArcadeGames, "minesweeper")
		initMinesweeper()
	case gameFlappy:
		trophyEventDistinct(tkArcadeGames, "flappy")
		initFlappy()
	case gameBrickBreaker:
		trophyEventDistinct(tkArcadeGames, "brickbreaker")
		initBrickBreaker()
	}
}

func renderActiveGame(renderer *sdl.Renderer, config *Config) {
	if activeGame == gameNone {
		return
	}
	minigameMu.Lock()
	defer minigameMu.Unlock()

	// Background
	renderer.SetDrawColor(ColorBackground.R, ColorBackground.G, ColorBackground.B, 255)
	renderer.FillRect(&sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight})

	switch activeGame {
	case gameSnake:
		renderSnake(renderer, config)
	case gameTetris:
		renderTetris(renderer, config)
	case game2048:
		render2048(renderer, config)
	case gamePong:
		renderPong(renderer, config)
	case gameMinesweeper:
		renderMinesweeper(renderer, config)
	case gameFlappy:
		renderFlappy(renderer, config)
	case gameBrickBreaker:
		renderBrickBreaker(renderer, config)
	}
	// Ghost Challenges: the run ends with the game, and the race is drawn
	// over it (ghost.go).
	ghostFrame()
	ghostDraw(renderer, config)
}

func handleActiveGameInput(event *sdl.KeyboardEvent) bool {
	if activeGame == gameNone {
		return false
	}
	minigameMu.Lock()
	defer minigameMu.Unlock()
	switch event.Keysym.Sym {
	case sdl.K_ESCAPE, sdl.K_q:
		activeGame = gameNone
		noteMinigameCadence()
		PlayBackSound()
		return true
	case sdl.K_y:
		// After a run: send it to a friend as a Ghost Challenge (ghost_ui.go).
		if run, ok := ghostOfferRun(); ok && event.Type == sdl.KEYDOWN {
			ghostSendSheet(appConfig, run)
			return true
		}
	}
	switch activeGame {
	case gameSnake:
		return handleSnakeInput(event)
	case gameTetris:
		return handleTetrisInput(event)
	case game2048:
		return handle2048Input(event)
	case gamePong:
		return handlePongInput(event)
	case gameMinesweeper:
		return handleMinesweeperInput(event)
	case gameFlappy:
		return handleFlappyInput(event)
	case gameBrickBreaker:
		return handleBrickBreakerInput(event)
	}
	return true
}

func tickActiveGame() {
	minigameMu.Lock()
	defer minigameMu.Unlock()
	// The tick is the one place that knows a game over just ended the run, so
	// it is also what lets the governor idle down again.
	noteMinigameCadence()
	if activeGame == gameNone || gameOver {
		return
	}
	switch activeGame {
	case gameSnake:
		tickSnake()
	case gameTetris:
		tickTetris()
	case gamePong:
		tickPong()
	case gameMinesweeper:
		tickMinesweeper()
	case gameFlappy:
		tickFlappy()
	case gameBrickBreaker:
		tickBrickBreaker()
	}
	ghostTick() // the run's score and, in Flappy, the bird's height (ghost.go)
}

// ──────────────────────────────────────────────────────────────────────
// SNAKE
// ──────────────────────────────────────────────────────────────────────

const (
	snakeW      = 20
	snakeH      = 15
	snakeCellSz = 28
	snakeSpeed  = 120 // ms per tick
)

type snakeDir int

const (
	snakeUp snakeDir = iota
	snakeDown
	snakeLeft
	snakeRight
)

type snakePoint struct{ x, y int }

var (
	snakeBody    []snakePoint
	snakeCurDir  snakeDir
	snakeFood    snakePoint
	snakeNextDir snakeDir
	snakeTick    uint64
)

func initSnake() {
	ghostRunBegin(gameSnake) // the run's seed and recording (ghost.go)
	midX, midY := snakeW/2, snakeH/2
	snakeBody = []snakePoint{
		{midX, midY}, {midX - 1, midY}, {midX - 2, midY},
	}
	snakeCurDir = snakeRight
	snakeNextDir = snakeRight
	placeSnakeFood()
	snakeTick = 0
}

func placeSnakeFood() {
	for {
		food := snakePoint{arcadeRng.Intn(snakeW), arcadeRng.Intn(snakeH)}
		occupied := false
		for _, s := range snakeBody {
			if s == food {
				occupied = true
				break
			}
		}
		if !occupied {
			snakeFood = food
			return
		}
	}
}

func handleSnakeInput(event *sdl.KeyboardEvent) bool {
	switch event.Keysym.Sym {
	case sdl.K_UP, sdl.K_w:
		if snakeCurDir != snakeDown {
			snakeNextDir = snakeUp
		}
	case sdl.K_DOWN, sdl.K_s:
		if snakeCurDir != snakeUp {
			snakeNextDir = snakeDown
		}
	case sdl.K_LEFT, sdl.K_a:
		if snakeCurDir != snakeRight {
			snakeNextDir = snakeLeft
		}
	case sdl.K_RIGHT, sdl.K_d:
		if snakeCurDir != snakeLeft {
			snakeNextDir = snakeRight
		}
	case sdl.K_r:
		if gameOver {
			initSnake()
			gameOver = false
			gameScore = 0
		}
	default:
		return false
	}
	return true
}

func tickSnake() {
	now := sdl.GetTicks64()
	if now-snakeTick < uint64(snakeSpeed) {
		return
	}
	snakeTick = now
	snakeCurDir = snakeNextDir

	head := snakeBody[0]
	newHead := head
	switch snakeCurDir {
	case snakeUp:
		newHead.y--
	case snakeDown:
		newHead.y++
	case snakeLeft:
		newHead.x--
	case snakeRight:
		newHead.x++
	}

	// Wall collision
	if newHead.x < 0 || newHead.x >= snakeW || newHead.y < 0 || newHead.y >= snakeH {
		gameOver = true
		return
	}
	// Self collision
	for _, s := range snakeBody {
		if s == newHead {
			gameOver = true
			return
		}
	}

	snakeBody = append([]snakePoint{newHead}, snakeBody...)

	if newHead == snakeFood {
		gameScore += 10
		trophyEventPeak(tkSnakeBest, int64(gameScore))
		placeSnakeFood()
	} else {
		snakeBody = snakeBody[:len(snakeBody)-1]
	}
}

func renderSnake(renderer *sdl.Renderer, config *Config) {
	offsetX := (screenWidth - snakeW*snakeCellSz) / 2
	offsetY := (screenHeight - snakeH*snakeCellSz) / 2

	// Grid background
	fillRoundedRect(renderer, offsetX-8, offsetY-8,
		snakeW*snakeCellSz+16, snakeH*snakeCellSz+16, 8, ColorPanel)

	// Food
	foodX := offsetX + int32(snakeFood.x)*snakeCellSz
	foodY := offsetY + int32(snakeFood.y)*snakeCellSz
	fillRoundedRect(renderer, foodX+2, foodY+2, int32(snakeCellSz)-4, int32(snakeCellSz)-4, 6,
		FocusInk(ColorDanger))

	// Snake body
	for i, s := range snakeBody {
		sx := offsetX + int32(s.x)*snakeCellSz
		sy := offsetY + int32(s.y)*snakeCellSz
		var col sdl.Color
		if i == 0 {
			col = getAccentColor(config) // head
		} else {
			frac := float64(i) / float64(len(snakeBody))
			col = sdl.Color{
				R: uint8(float64(getAccentColor(config).R) * (1 - frac*0.5)),
				G: uint8(float64(getAccentColor(config).G) * (1 - frac*0.3)),
				B: uint8(float64(getAccentColor(config).B) * (1 - frac*0.3)),
				A: 255,
			}
		}
		fillRoundedRect(renderer, sx+1, sy+1, int32(snakeCellSz)-2, int32(snakeCellSz)-2, 4, col)
	}

	// Score
	font, _ := getCachedFont(config, "medium")
	if font != nil {
		scoreText := fmt.Sprintf("Score: %d", gameScore)
		sw, _, _ := measureUIText(font, scoreText)
		drawText(renderer, font, scoreText, (screenWidth-int32(sw))/2, 20, getAccentColor(config), textAlignLeft)
	}

	// Game over
	if gameOver {
		renderGameOver(renderer, config, "[S] Game Over!", gameScore)
	}
}

// ──────────────────────────────────────────────────────────────────────
// [T] TETRIS
// ──────────────────────────────────────────────────────────────────────

const (
	tetrisW     = 10
	tetrisH     = 20
	tetrisCell  = 28
	tetrisSpeed = 400
)

var (
	tetrisBoard [tetrisH][tetrisW]int
	tetrisPiece struct {
		shape [4][4]int
		x, y  int
		color sdl.Color
	}
	tetrisNextPiece [4][4]int
	tetrisNextColor sdl.Color
	tetrisTick      uint64
	tetrisLines     int
	tetrisDAS       int // delayed auto shift
)

var tetrisShapes = []struct {
	shape [4][4]int
	color sdl.Color
}{
	{[4][4]int{{0, 0, 0, 0}, {1, 1, 1, 1}, {0, 0, 0, 0}, {0, 0, 0, 0}},
		sdl.Color{R: 0, G: 240, B: 240, A: 255}}, // I
	{[4][4]int{{1, 0, 0}, {1, 1, 1}, {0, 0, 0}},
		sdl.Color{R: 0, G: 0, B: 240, A: 255}}, // J
	{[4][4]int{{0, 0, 1}, {1, 1, 1}, {0, 0, 0}},
		sdl.Color{R: 240, G: 160, B: 0, A: 255}}, // L
	{[4][4]int{{1, 1}, {1, 1}},
		sdl.Color{R: 240, G: 240, B: 0, A: 255}}, // O
	{[4][4]int{{0, 1, 1}, {1, 1, 0}, {0, 0, 0}},
		sdl.Color{R: 0, G: 240, B: 0, A: 255}}, // S
	{[4][4]int{{0, 1, 0}, {1, 1, 1}, {0, 0, 0}},
		sdl.Color{R: 160, G: 0, B: 240, A: 255}}, // T
	{[4][4]int{{1, 1, 0}, {0, 1, 1}, {0, 0, 0}},
		sdl.Color{R: 240, G: 0, B: 0, A: 255}}, // Z
}

func initTetris() {
	ghostRunBegin(gameTetris) // the run's seed and recording (ghost.go)
	for i := range tetrisBoard {
		for j := range tetrisBoard[i] {
			tetrisBoard[i][j] = 0
		}
	}
	tetrisLines = 0
	tetrisTick = 0
	tetrisDAS = 0
	// The preview comes first: spawnTetrisPiece takes it as the new piece. In
	// the other order the first piece after start-up was an empty shape, which
	// "fit" at every depth, so the ghost-piece loop in renderTetris never
	// ended and the UI froze the first time Tetris opened.
	tetrisNextPiece, tetrisNextColor = randomTetrisShape()
	spawnTetrisPiece()
}

func randomTetrisShape() ([4][4]int, sdl.Color) {
	s := tetrisShapes[arcadeRng.Intn(len(tetrisShapes))]
	return s.shape, s.color
}

func spawnTetrisPiece() {
	tetrisPiece.shape = tetrisNextPiece
	tetrisPiece.color = tetrisNextColor
	tetrisPiece.x = 3
	tetrisPiece.y = 0
	tetrisNextPiece, tetrisNextColor = randomTetrisShape()
}

// tetrisCanPlace reports whether shape fits at (px, py). An empty shape never
// fits: it would fit at every depth and the drop loops would never end.
func tetrisCanPlace(shape [4][4]int, px, py int) bool {
	cells := 0
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			if shape[y][x] != 0 {
				cells++
				bx := px + x
				by := py + y
				if bx < 0 || bx >= tetrisW || by >= tetrisH {
					return false
				}
				if by >= 0 && tetrisBoard[by][bx] != 0 {
					return false
				}
			}
		}
	}
	return cells > 0
}

func tetrisPlace() {
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			if tetrisPiece.shape[y][x] != 0 {
				bx := tetrisPiece.x + x
				by := tetrisPiece.y + y
				if by >= 0 && by < tetrisH && bx >= 0 && bx < tetrisW {
					tetrisBoard[by][bx] = 1
				}
			}
		}
	}
	// Clear full lines
	linesCleared := 0
	for y := tetrisH - 1; y >= 0; y-- {
		full := true
		for x := 0; x < tetrisW; x++ {
			if tetrisBoard[y][x] == 0 {
				full = false
				break
			}
		}
		if full {
			// Move everything above down
			for yy := y; yy > 0; yy-- {
				tetrisBoard[yy] = tetrisBoard[yy-1]
			}
			tetrisBoard[0] = [tetrisW]int{}
			linesCleared++
			y++ // recheck this row
		}
	}
	tetrisLines += linesCleared
	gameScore += linesCleared * linesCleared * 100
	trophyEventN(tkTetrisLines, int64(linesCleared))
	if linesCleared >= 4 {
		trophyEvent(tkTetrisQuad)
	}
	spawnTetrisPiece()
	if !tetrisCanPlace(tetrisPiece.shape, tetrisPiece.x, tetrisPiece.y) {
		gameOver = true
	}
}

// tetrisShapeSize is the side of the square a shape turns in: 2 for O, 3 for
// J L S T Z, 4 for I. Every shape starts in the top-left corner and turning
// inside that square keeps it touching the square's far edge.
func tetrisShapeSize(shape [4][4]int) int {
	n := 0
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			if shape[y][x] != 0 {
				n = max(n, x+1, y+1)
			}
		}
	}
	return n
}

// tetrisRotate turns the piece a quarter clockwise inside its own square.
// Turning the whole 4×4 grid walked the O block two columns sideways and the
// three-wide pieces a column or more on every turn.
func tetrisRotate() [4][4]int {
	n := tetrisShapeSize(tetrisPiece.shape)
	var rotated [4][4]int
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			rotated[x][n-1-y] = tetrisPiece.shape[y][x]
		}
	}
	return rotated
}

// tetrisTryRotate turns the piece when the turn fits, nudging it up to two
// columns away from a wall or the stack when it does not fit where it is.
func tetrisTryRotate() {
	rotated := tetrisRotate()
	for _, dx := range [...]int{0, -1, 1, -2, 2} {
		if tetrisCanPlace(rotated, tetrisPiece.x+dx, tetrisPiece.y) {
			tetrisPiece.shape = rotated
			tetrisPiece.x += dx
			return
		}
	}
}

func handleTetrisInput(event *sdl.KeyboardEvent) bool {
	switch event.Keysym.Sym {
	case sdl.K_LEFT:
		if tetrisCanPlace(tetrisPiece.shape, tetrisPiece.x-1, tetrisPiece.y) {
			tetrisPiece.x--
		}
	case sdl.K_RIGHT:
		if tetrisCanPlace(tetrisPiece.shape, tetrisPiece.x+1, tetrisPiece.y) {
			tetrisPiece.x++
		}
	case sdl.K_DOWN:
		if tetrisCanPlace(tetrisPiece.shape, tetrisPiece.x, tetrisPiece.y+1) {
			tetrisPiece.y++
			gameScore++
		}
	case sdl.K_UP:
		tetrisTryRotate()
	case sdl.K_SPACE:
		// Hard drop
		for tetrisCanPlace(tetrisPiece.shape, tetrisPiece.x, tetrisPiece.y+1) {
			tetrisPiece.y++
			gameScore += 2
		}
		tetrisPlace()
	case sdl.K_r:
		if gameOver {
			initTetris()
			gameOver = false
			gameScore = 0
		}
	default:
		return false
	}
	PlayNavSound()
	return true
}

func tickTetris() {
	now := sdl.GetTicks64()
	if now-tetrisTick < uint64(tetrisSpeed) {
		return
	}
	tetrisTick = now
	if tetrisCanPlace(tetrisPiece.shape, tetrisPiece.x, tetrisPiece.y+1) {
		tetrisPiece.y++
	} else {
		tetrisPlace()
	}
}

func renderTetris(renderer *sdl.Renderer, config *Config) {
	offsetX := (screenWidth - tetrisW*tetrisCell) / 2
	offsetY := (screenHeight - tetrisH*tetrisCell) / 2

	// Board background
	fillRoundedRect(renderer, offsetX-4, offsetY-4,
		tetrisW*tetrisCell+8, tetrisH*tetrisCell+8, 6, ColorPanel)

	// Placed blocks
	for y := 0; y < tetrisH; y++ {
		for x := 0; x < tetrisW; x++ {
			if tetrisBoard[y][x] != 0 {
				cx := offsetX + int32(x)*tetrisCell
				cy := offsetY + int32(y)*tetrisCell
				fillRoundedRect(renderer, cx+1, cy+1, int32(tetrisCell)-2, int32(tetrisCell)-2, 3,
					ColorSurfaceRaised)
			}
		}
	}

	// Current piece
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			if tetrisPiece.shape[y][x] != 0 {
				px := offsetX + int32(tetrisPiece.x+x)*tetrisCell
				py := offsetY + int32(tetrisPiece.y+y)*tetrisCell
				if py >= 0 {
					fillRoundedRect(renderer, px+1, py+1, int32(tetrisCell)-2, int32(tetrisCell)-2, 3,
						tetrisPiece.color)
				}
			}
		}
	}

	// Ghost piece
	ghostY := tetrisPiece.y
	for tetrisCanPlace(tetrisPiece.shape, tetrisPiece.x, ghostY+1) {
		ghostY++
	}
	if ghostY != tetrisPiece.y {
		for y := 0; y < 4; y++ {
			for x := 0; x < 4; x++ {
				if tetrisPiece.shape[y][x] != 0 {
					px := offsetX + int32(tetrisPiece.x+x)*tetrisCell
					py := offsetY + int32(ghostY+y)*tetrisCell
					if py >= 0 {
						renderer.SetDrawColor(tetrisPiece.color.R, tetrisPiece.color.G, tetrisPiece.color.B, 60)
						renderer.FillRect(&sdl.Rect{X: px + 2, Y: py + 2, W: int32(tetrisCell) - 4, H: int32(tetrisCell) - 4})
					}
				}
			}
		}
	}

	// Score & lines
	font, _ := getCachedFont(config, "medium")
	if font != nil {
		drawText(renderer, font, fmt.Sprintf("Score: %d", gameScore),
			offsetX+tetrisW*tetrisCell+16, offsetY, getAccentColor(config), textAlignLeft)
		drawText(renderer, font, fmt.Sprintf("Lines: %d", tetrisLines),
			offsetX+tetrisW*tetrisCell+16, offsetY+32, ColorTextSecondary(), textAlignLeft)
	}

	if gameOver {
		renderGameOver(renderer, config, "[T] Tetris Over!", gameScore)
	}
}

// ──────────────────────────────────────────────────────────────────────
// [2] 2048
// ──────────────────────────────────────────────────────────────────────

const (
	g2048Grid = 4
	g2048Cell = 80
)

var g2048Board [g2048Grid][g2048Grid]int

func init2048() {
	ghostRunBegin(game2048) // the run's seed and recording (ghost.go)
	for i := range g2048Board {
		for j := range g2048Board[i] {
			g2048Board[i][j] = 0
		}
	}
	place2048Tile()
	place2048Tile()
	gameOver = false
	gameScore = 0
}

func place2048Tile() {
	empty := [][2]int{}
	for y := 0; y < g2048Grid; y++ {
		for x := 0; x < g2048Grid; x++ {
			if g2048Board[y][x] == 0 {
				empty = append(empty, [2]int{x, y})
			}
		}
	}
	if len(empty) == 0 {
		return
	}
	pos := empty[arcadeRng.Intn(len(empty))]
	g2048Board[pos[1]][pos[0]] = 2
	if arcadeRng.Intn(10) == 0 {
		g2048Board[pos[1]][pos[0]] = 4
	}
}

func g2048SlideRow(row [g2048Grid]int) ([g2048Grid]int, int) {
	score := 0
	// Compact
	var compacted [g2048Grid]int
	idx := 0
	for _, v := range row {
		if v != 0 {
			compacted[idx] = v
			idx++
		}
	}
	// Merge
	for i := 0; i < g2048Grid-1; i++ {
		if compacted[i] != 0 && compacted[i] == compacted[i+1] {
			compacted[i] *= 2
			score += compacted[i]
			trophyEventPeak(tk2048Tile, int64(compacted[i])) // only real moves slide rows
			compacted[i+1] = 0
		}
	}
	// Compact again
	idx = 0
	var result [g2048Grid]int
	for _, v := range compacted {
		if v != 0 {
			result[idx] = v
			idx++
		}
	}
	return result, score
}

func g2048MoveLeft() int {
	score := 0
	for y := 0; y < g2048Grid; y++ {
		row := g2048Board[y]
		newRow, s := g2048SlideRow(row)
		g2048Board[y] = newRow
		score += s
	}
	return score
}

func g2048MoveRight() int {
	score := 0
	for y := 0; y < g2048Grid; y++ {
		row := g2048Board[y]
		// Reverse
		for i, j := 0, g2048Grid-1; i < j; i, j = i+1, j-1 {
			row[i], row[j] = row[j], row[i]
		}
		newRow, s := g2048SlideRow(row)
		// Reverse back
		for i, j := 0, g2048Grid-1; i < j; i, j = i+1, j-1 {
			newRow[i], newRow[j] = newRow[j], newRow[i]
		}
		g2048Board[y] = newRow
		score += s
	}
	return score
}

func g2048MoveUp() int {
	score := 0
	for x := 0; x < g2048Grid; x++ {
		var col [g2048Grid]int
		for y := 0; y < g2048Grid; y++ {
			col[y] = g2048Board[y][x]
		}
		newCol, s := g2048SlideRow(col)
		for y := 0; y < g2048Grid; y++ {
			g2048Board[y][x] = newCol[y]
		}
		score += s
	}
	return score
}

func g2048MoveDown() int {
	score := 0
	for x := 0; x < g2048Grid; x++ {
		var col [g2048Grid]int
		for y := 0; y < g2048Grid; y++ {
			col[y] = g2048Board[y][x]
		}
		// Reverse
		for i, j := 0, g2048Grid-1; i < j; i, j = i+1, j-1 {
			col[i], col[j] = col[j], col[i]
		}
		newCol, s := g2048SlideRow(col)
		// Reverse back
		for i, j := 0, g2048Grid-1; i < j; i, j = i+1, j-1 {
			newCol[i], newCol[j] = newCol[j], newCol[i]
		}
		for y := 0; y < g2048Grid; y++ {
			g2048Board[y][x] = newCol[y]
		}
		score += s
	}
	return score
}

func g2048HasMoves() bool {
	for y := 0; y < g2048Grid; y++ {
		for x := 0; x < g2048Grid; x++ {
			if g2048Board[y][x] == 0 {
				return true
			}
			if x < g2048Grid-1 && g2048Board[y][x] == g2048Board[y][x+1] {
				return true
			}
			if y < g2048Grid-1 && g2048Board[y][x] == g2048Board[y+1][x] {
				return true
			}
		}
	}
	return false
}

func handle2048Input(event *sdl.KeyboardEvent) bool {
	if gameOver {
		if event.Keysym.Sym == sdl.K_r {
			init2048()
		}
		return true
	}
	before := g2048Board
	switch event.Keysym.Sym {
	case sdl.K_LEFT:
		gameScore += g2048MoveLeft()
	case sdl.K_RIGHT:
		gameScore += g2048MoveRight()
	case sdl.K_UP:
		gameScore += g2048MoveUp()
	case sdl.K_DOWN:
		gameScore += g2048MoveDown()
	case sdl.K_r:
		init2048()
		return true
	default:
		return false
	}
	g2048AfterMove(before)
	return true
}

// g2048AfterMove adds the new tile after a move that changed the board. It
// used to follow only a move that scored, so a plain slide with no merge
// brought no tile and the game ran dry after a couple of turns.
func g2048AfterMove(before [g2048Grid][g2048Grid]int) {
	if g2048Board != before {
		place2048Tile()
		PlayNavSound()
		if !g2048HasMoves() {
			gameOver = true
		}
	}
}

var g2048Colors = map[int]sdl.Color{
	0:    {R: 20, G: 26, B: 42, A: 255},
	2:    {R: 238, G: 228, B: 218, A: 255},
	4:    {R: 237, G: 224, B: 200, A: 255},
	8:    {R: 242, G: 177, B: 121, A: 255},
	16:   {R: 245, G: 149, B: 99, A: 255},
	32:   {R: 246, G: 124, B: 95, A: 255},
	64:   {R: 246, G: 94, B: 59, A: 255},
	128:  {R: 237, G: 207, B: 114, A: 255},
	256:  {R: 237, G: 204, B: 97, A: 255},
	512:  {R: 237, G: 200, B: 80, A: 255},
	1024: {R: 237, G: 197, B: 63, A: 255},
	2048: {R: 237, G: 194, B: 46, A: 255},
}

func render2048(renderer *sdl.Renderer, config *Config) {
	totalW := g2048Grid * g2048Cell
	offsetX := (screenWidth - int32(totalW)) / 2
	offsetY := (screenHeight-int32(totalW))/2 + 20

	// Board
	fillRoundedRect(renderer, offsetX-8, offsetY-8, int32(totalW)+16, int32(totalW)+16, 12, ColorPanel)

	font, _ := getCachedFont(config, "large")
	bodyFont, _ := getCachedFont(config, "medium")

	for y := 0; y < g2048Grid; y++ {
		for x := 0; x < g2048Grid; x++ {
			cx := offsetX + int32(x)*int32(g2048Cell)
			cy := offsetY + int32(y)*int32(g2048Cell)
			val := g2048Board[y][x]

			bg := g2048Colors[val]
			if bg == (sdl.Color{}) {
				// An empty cell is the page's own raised surface rather than a
				// fixed brown, so the board sits in the theme like the rest.
				bg = ColorSurfaceRaised
			}
			fillRoundedRect(renderer, cx+2, cy+2, int32(g2048Cell)-4, int32(g2048Cell)-4, 6, bg)

			if val != 0 && font != nil {
				text := fmt.Sprintf("%d", val)
				tw, th, _ := font.SizeUTF8(text) // i18n-raw-content
				// The tile's own ink: dark on the pale low tiles, light on the
				// deep high ones, whichever way the palette runs.
				textCol := contrastText(bg)
				drawTextRaw(renderer, font, text,
					cx+(int32(g2048Cell)-int32(tw))/2,
					cy+(int32(g2048Cell)-int32(th))/2,
					textCol, textAlignLeft)
			}
		}
	}

	// Score
	if bodyFont != nil {
		drawText(renderer, bodyFont, fmt.Sprintf("Score: %d", gameScore),
			offsetX, offsetY-int32(g2048Cell), getAccentColor(config), textAlignLeft)
	}

	if gameOver {
		renderGameOver(renderer, config, "[2] Game Over!", gameScore)
	}
}

// ──────────────────────────────────────────────────────────────────────
// [P] PONG
// ──────────────────────────────────────────────────────────────────────

var (
	pongBall struct {
		x, y   float64
		vx, vy float64
	}
	pongPaddleY [2]float64 // player 0 (left), player 1 (right/AI)
	pongW       = int32(800)
	pongH       = int32(500)
	pongPaddleH = int32(80)
	pongPaddleW = int32(12)
	pongBallR   = int32(8)
	pongSpeed   = 4.0
)

func initPong() {
	pongBall.x = float64(pongW) / 2
	pongBall.y = float64(pongH) / 2
	pongBall.vx = pongSpeed
	pongBall.vy = pongSpeed * (arcadeRng.Float64()*0.6 - 0.3)
	pongPaddleY[0] = float64(pongH)/2 - float64(pongPaddleH)/2
	pongPaddleY[1] = float64(pongH)/2 - float64(pongPaddleH)/2
	gameScore = 0
}

func handlePongInput(event *sdl.KeyboardEvent) bool {
	switch event.Keysym.Sym {
	case sdl.K_UP:
		pongPaddleY[0] -= 30
		if pongPaddleY[0] < 0 {
			pongPaddleY[0] = 0
		}
	case sdl.K_DOWN:
		pongPaddleY[0] += 30
		if pongPaddleY[0] > float64(pongH)-float64(pongPaddleH) {
			pongPaddleY[0] = float64(pongH) - float64(pongPaddleH)
		}
	case sdl.K_r:
		initPong()
	default:
		return false
	}
	return true
}

func tickPong() {
	// Ball movement
	pongBall.x += pongBall.vx
	pongBall.y += pongBall.vy

	// Top/bottom bounce
	if pongBall.y <= 0 || pongBall.y >= float64(pongH) {
		pongBall.vy = -pongBall.vy
		pongBall.y = clampF64(pongBall.y, 0, float64(pongH))
	}

	// Left paddle collision
	if pongBall.x <= float64(pongPaddleW)+4 &&
		pongBall.y >= pongPaddleY[0] && pongBall.y <= pongPaddleY[0]+float64(pongPaddleH) {
		pongBall.vx = -pongBall.vx
		pongBall.x = float64(pongPaddleW) + 5
		// Add spin based on where it hit the paddle
		hitPos := (pongBall.y - pongPaddleY[0]) / float64(pongPaddleH)
		pongBall.vy = pongSpeed * (hitPos - 0.5) * 2
		gameScore++
	}

	// Right paddle collision (AI)
	if pongBall.x >= float64(pongW)-float64(pongPaddleW)-4 &&
		pongBall.y >= pongPaddleY[1] && pongBall.y <= pongPaddleY[1]+float64(pongPaddleH) {
		pongBall.vx = -pongBall.vx
		pongBall.x = float64(pongW) - float64(pongPaddleW) - 5
	}

	// AI paddle
	aiCenter := pongPaddleY[1] + float64(pongPaddleH)/2
	diff := pongBall.y - aiCenter
	if diff > 10 {
		pongPaddleY[1] += 3.5
	} else if diff < -10 {
		pongPaddleY[1] -= 3.5
	}
	pongPaddleY[1] = clampF64(pongPaddleY[1], 0, float64(pongH)-float64(pongPaddleH))

	// Score / reset
	if pongBall.x < -20 {
		// AI scored
		pongBall.x = float64(pongW) / 2
		pongBall.y = float64(pongH) / 2
		pongBall.vx = pongSpeed
		pongBall.vy = pongSpeed * (arcadeRng.Float64()*0.6 - 0.3)
	}
	if pongBall.x > float64(pongW)+20 {
		// Player scored
		pongBall.x = float64(pongW) / 2
		pongBall.y = float64(pongH) / 2
		pongBall.vx = -pongSpeed
		pongBall.vy = pongSpeed * (arcadeRng.Float64()*0.6 - 0.3)
		gameScore += 5
		trophyEvent(tkPongPoint)
	}
}

func renderPong(renderer *sdl.Renderer, config *Config) {
	offsetX := (screenWidth - pongW) / 2
	offsetY := (screenHeight - pongH) / 2

	// Court border
	strokeRoundedRect(renderer, offsetX-4, offsetY-4, pongW+8, pongH+8, 8, 2, ColorBorder)

	// Center line
	for y := int32(0); y < pongH; y += 20 {
		renderer.SetDrawColor(ColorBorder.R, ColorBorder.G, ColorBorder.B, 100)
		renderer.FillRect(&sdl.Rect{X: offsetX + pongW/2 - 1, Y: offsetY + y, W: 2, H: 10})
	}

	// Paddles
	paddleColor := getAccentColor(config)
	fillRoundedRect(renderer, offsetX+2, offsetY+int32(pongPaddleY[0]), pongPaddleW, pongPaddleH, 4, paddleColor)
	fillRoundedRect(renderer, offsetX+pongW-pongPaddleW-2, offsetY+int32(pongPaddleY[1]), pongPaddleW, pongPaddleH, 4,
		FocusInk(ColorDanger))

	// Ball
	bx := offsetX + int32(pongBall.x)
	by := offsetY + int32(pongBall.y)
	ball := ColorTextPrimary()
	renderer.SetDrawColor(ball.R, ball.G, ball.B, ball.A)
	renderer.FillRect(&sdl.Rect{X: bx - pongBallR, Y: by - pongBallR, W: pongBallR * 2, H: pongBallR * 2})

	// Score
	font, _ := getCachedFont(config, "large")
	if font != nil {
		scoreText := fmt.Sprintf("%d", gameScore)
		sw, _, _ := measureUIText(font, scoreText)
		drawText(renderer, font, scoreText, (screenWidth-int32(sw))/2, offsetY-40, getAccentColor(config), textAlignLeft)
	}

	// Instructions
	if !gameOver {
		smallFont, _ := getCachedFont(config, "small")
		if smallFont != nil {
			// "pad / key": B quits on the pad, Q on a keyboard (inputhints.go).
			hint := hintLine(FooterHint{"Up/Down", "Move Paddle"}, FooterHint{"B / Q", "Quit"})
			hw, _, _ := measureUIText(smallFont, hint)
			drawText(renderer, smallFont, hint, (screenWidth-int32(hw))/2, offsetY+pongH+16, ColorTextTertiary(), textAlignLeft)
		}
	}
}

// ──────────────────────────────────────────────────────────────────────
// Game Over overlay
// ──────────────────────────────────────────────────────────────────────

func renderGameOver(renderer *sdl.Renderer, config *Config, title string, score int) {
	// Same dim and corner radius as every other modal card. The accent border
	// stays: a finished run is the one card that celebrates rather than reports.
	drawOverlayScrim(renderer)

	cardW := int32(400)
	cardH := int32(200)
	cx := (screenWidth - cardW) / 2
	cy := (screenHeight - cardH) / 2
	fillRoundedRect(renderer, cx, cy, cardW, cardH, OverlayCardRadius, ColorPanelRaised)
	strokeRoundedRect(renderer, cx, cy, cardW, cardH, OverlayCardRadius, 2, getAccentColor(config))

	font, _ := getCachedFont(config, "large")
	bodyFont, _ := getCachedFont(config, "medium")
	smallFont, _ := getCachedFont(config, "small")

	if font != nil {
		tw, _, _ := font.SizeUTF8(title) // i18n-raw-content
		drawTextRaw(renderer, font, title, cx+(cardW-int32(tw))/2, cy+30, getAccentColor(config), textAlignLeft)
	}
	if bodyFont != nil {
		scoreText := fmt.Sprintf("Score: %d", score)
		sw, _, _ := measureUIText(bodyFont, scoreText)
		drawText(renderer, bodyFont, scoreText, cx+(cardW-int32(sw))/2, cy+80, ColorTextPrimary(), textAlignLeft)
	}
	if smallFont != nil {
		// Start restarts on the pad (ctrlActiveGame), R on a keyboard.
		hint := hintLine(FooterHint{"Start / R", "Restart"}, FooterHint{"B / Q", "Quit"})
		hw, _, _ := measureUIText(smallFont, hint)
		drawText(renderer, smallFont, hint, cx+(cardW-int32(hw))/2, cy+130, ColorTextTertiary(), textAlignLeft)
	}
}

// Scene controller mapping, moved here from controller.go so the scene owns
// its own input.

func ctrlGames(e *sdl.ControllerButtonEvent, config *Config) bool {
	if activeGame != gameNone {
		return ctrlActiveGame(e)
	}
	return ctrlGamesMenu(e, config)
}

func ctrlGamesMenu(e *sdl.ControllerButtonEvent, config *Config) bool {
	games := gameMenuEntries(config)
	if gameMenuCursor >= len(games) {
		gameMenuCursor = len(games) - 1
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		if gameMenuCursor >= gameMenuCols {
			gameMenuCursor -= gameMenuCols
		}
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		if gameMenuCursor+gameMenuCols < len(games) {
			gameMenuCursor += gameMenuCols
		} else if gameMenuCursor/gameMenuCols < (len(games)-1)/gameMenuCols {
			// The row below is shorter: land on its last card.
			gameMenuCursor = len(games) - 1
		}
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		if gameMenuCursor%gameMenuCols > 0 {
			gameMenuCursor--
		}
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		if gameMenuCursor%gameMenuCols < gameMenuCols-1 && gameMenuCursor+1 < len(games) {
			gameMenuCursor++
		}
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_A:
		openGameMenuEntry(config, games[gameMenuCursor])
		PlayActivateSound()
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		goBackScene(config) // plays the back sound itself
	default:
		return false
	}
	return true
}

func ctrlActiveGame(e *sdl.ControllerButtonEvent) bool {
	minigameMu.Lock()
	defer minigameMu.Unlock()
	// Universal game controls: B always leaves the game and returns to the
	// game list. It used to work only on the Game Over screen, so a running
	// game could not be exited with the back button at all.
	if e.Button == sdl.CONTROLLER_BUTTON_B || e.Button == sdl.CONTROLLER_BUTTON_BACK {
		activeGame = gameNone
		gameOver = false
		noteMinigameCadence()
		PlayBackSound()
		return true
	}
	// After a run Y sends it to a friend as a Ghost Challenge (ghost_ui.go).
	// Minesweeper's Y flags a mine; it records no runs.
	if e.Button == sdl.CONTROLLER_BUTTON_Y {
		if run, ok := ghostOfferRun(); ok {
			ghostSendSheet(appConfig, run)
			return true
		}
	}
	if e.Button == sdl.CONTROLLER_BUTTON_START && gameOver {
		switch activeGame {
		case gameSnake:
			initSnake()
		case gameTetris:
			initTetris()
		case game2048:
			init2048()
		case gamePong:
			initPong()
		case gameMinesweeper:
			initMinesweeper()
		case gameFlappy:
			initFlappy()
		case gameBrickBreaker:
			initBrickBreaker()
		}
		gameOver = false
		gameScore = 0
		return true
	}

	switch activeGame {
	case gameSnake:
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			if snakeCurDir != snakeDown {
				snakeNextDir = snakeUp
			}
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			if snakeCurDir != snakeUp {
				snakeNextDir = snakeDown
			}
		case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
			if snakeCurDir != snakeRight {
				snakeNextDir = snakeLeft
			}
		case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
			if snakeCurDir != snakeLeft {
				snakeNextDir = snakeRight
			}
		case sdl.CONTROLLER_BUTTON_A:
			if gameOver {
				initSnake()
				gameOver = false
				gameScore = 0
			}
		}
	case gameTetris:
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
			if tetrisCanPlace(tetrisPiece.shape, tetrisPiece.x-1, tetrisPiece.y) {
				tetrisPiece.x--
			}
		case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
			if tetrisCanPlace(tetrisPiece.shape, tetrisPiece.x+1, tetrisPiece.y) {
				tetrisPiece.x++
			}
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			if tetrisCanPlace(tetrisPiece.shape, tetrisPiece.x, tetrisPiece.y+1) {
				tetrisPiece.y++
				gameScore++
			}
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			tetrisTryRotate()
		case sdl.CONTROLLER_BUTTON_A:
			if gameOver {
				initTetris()
				gameOver = false
				gameScore = 0
			} else {
				for tetrisCanPlace(tetrisPiece.shape, tetrisPiece.x, tetrisPiece.y+1) {
					tetrisPiece.y++
					gameScore += 2
				}
				tetrisPlace()
			}
		case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
			if tetrisCanPlace(tetrisPiece.shape, tetrisPiece.x, tetrisPiece.y+1) {
				tetrisPiece.y++
				gameScore++
			}
		}
	case game2048:
		if gameOver {
			return true
		}
		before := g2048Board
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
			gameScore += g2048MoveLeft()
		case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
			gameScore += g2048MoveRight()
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			gameScore += g2048MoveUp()
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			gameScore += g2048MoveDown()
		default:
			return true
		}
		g2048AfterMove(before)
	case gamePong:
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			pongPaddleY[0] -= 30
			if pongPaddleY[0] < 0 {
				pongPaddleY[0] = 0
			}
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			pongPaddleY[0] += 30
			if pongPaddleY[0] > float64(pongH)-float64(pongPaddleH) {
				pongPaddleY[0] = float64(pongH) - float64(pongPaddleH)
			}
		case sdl.CONTROLLER_BUTTON_A:
			if gameOver {
				initPong()
			}
		}
	case gameMinesweeper:
		if gameOver {
			if e.Button == sdl.CONTROLLER_BUTTON_A || e.Button == sdl.CONTROLLER_BUTTON_START {
				initMinesweeper()
				gameOver = false
				gameScore = 0
			}
			return true
		}
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			msCursorY--
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			msCursorY++
		case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
			msCursorX--
		case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
			msCursorX++
		case sdl.CONTROLLER_BUTTON_A:
			msRevealAtCursor()
		case sdl.CONTROLLER_BUTTON_X, sdl.CONTROLLER_BUTTON_Y:
			msToggleFlagAtCursor()
		default:
			return true
		}
		msClampCursor()
		PlayNavSound()
	case gameFlappy:
		if e.Button == sdl.CONTROLLER_BUTTON_A || e.Button == sdl.CONTROLLER_BUTTON_START {
			flappyFlap()
		}
	case gameBrickBreaker:
		// The paddle follows the held D-pad (bbPoll); A launches, and after
		// the last life A starts again.
		if e.Button == sdl.CONTROLLER_BUTTON_A {
			if gameOver {
				initBrickBreaker()
				gameOver = false
			} else {
				bb.launch = true
			}
		}
	}
	return true
}

// ──────────────────────────────────────────────────────────────────────
// MINESWEEPER
// ──────────────────────────────────────────────────────────────────────

const (
	msW      = 12
	msH      = 9
	msMines  = 16
	msCellSz = 32
)

var (
	msMine     [msH][msW]bool
	msRevealed [msH][msW]bool
	msFlagged  [msH][msW]bool
	msCursorX  int
	msCursorY  int
	msWon      bool
)

func initMinesweeper() {
	msMine = [msH][msW]bool{}
	msRevealed = [msH][msW]bool{}
	msFlagged = [msH][msW]bool{}
	msCursorX, msCursorY = msW/2, msH/2
	msWon = false
	gameScore = 0
	// Keep the first move safe: no mine under the centre 3x3 area.
	for placed := 0; placed < msMines; {
		x, y := arcadeRng.Intn(msW), arcadeRng.Intn(msH)
		if msMine[y][x] || (msAbs(x-msCursorX) <= 1 && msAbs(y-msCursorY) <= 1) {
			continue
		}
		msMine[y][x] = true
		placed++
	}
}

func msAbs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func msClampCursor() {
	if msCursorX < 0 {
		msCursorX = 0
	}
	if msCursorX >= msW {
		msCursorX = msW - 1
	}
	if msCursorY < 0 {
		msCursorY = 0
	}
	if msCursorY >= msH {
		msCursorY = msH - 1
	}
}

func msNeighborMines(x, y int) int {
	n := 0
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if dx == 0 && dy == 0 {
				continue
			}
			nx, ny := x+dx, y+dy
			if nx >= 0 && nx < msW && ny >= 0 && ny < msH && msMine[ny][nx] {
				n++
			}
		}
	}
	return n
}

func msToggleFlagAtCursor() {
	if gameOver || msRevealed[msCursorY][msCursorX] {
		return
	}
	msFlagged[msCursorY][msCursorX] = !msFlagged[msCursorY][msCursorX]
}

func msRevealAtCursor() {
	if gameOver {
		return
	}
	msRevealCell(msCursorX, msCursorY)
	if gameOver {
		return
	}
	revealed := 0
	for y := 0; y < msH; y++ {
		for x := 0; x < msW; x++ {
			if msRevealed[y][x] {
				revealed++
			}
		}
	}
	gameScore = revealed
	if revealed == msW*msH-msMines {
		gameOver = true
		msWon = true
		trophyEvent(tkMinesWin)
	}
}

func msRevealCell(x, y int) {
	if x < 0 || x >= msW || y < 0 || y >= msH || msRevealed[y][x] || msFlagged[y][x] {
		return
	}
	msRevealed[y][x] = true
	if msMine[y][x] {
		gameOver = true
		msWon = false
		return
	}
	if msNeighborMines(x, y) != 0 {
		return
	}
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if dx != 0 || dy != 0 {
				msRevealCell(x+dx, y+dy)
			}
		}
	}
}

func handleMinesweeperInput(event *sdl.KeyboardEvent) bool {
	if gameOver {
		switch event.Keysym.Sym {
		case sdl.K_r, sdl.K_RETURN, sdl.K_SPACE:
			initMinesweeper()
			gameOver = false
		}
		return true
	}
	switch event.Keysym.Sym {
	case sdl.K_UP, sdl.K_w:
		msCursorY--
	case sdl.K_DOWN, sdl.K_s:
		msCursorY++
	case sdl.K_LEFT, sdl.K_a:
		msCursorX--
	case sdl.K_RIGHT, sdl.K_d:
		msCursorX++
	case sdl.K_RETURN, sdl.K_SPACE:
		msRevealAtCursor()
	case sdl.K_f:
		msToggleFlagAtCursor()
	case sdl.K_r:
		initMinesweeper()
	default:
		return false
	}
	msClampCursor()
	PlayNavSound()
	return true
}

func tickMinesweeper() {}

var msNumberColors = map[int]sdl.Color{
	1: {R: 90, G: 160, B: 255, A: 255},
	2: {R: 90, G: 200, B: 120, A: 255},
	3: {R: 240, G: 110, B: 110, A: 255},
	4: {R: 180, G: 120, B: 255, A: 255},
	5: {R: 240, G: 160, B: 70, A: 255},
	6: {R: 80, G: 210, B: 210, A: 255},
	7: {R: 230, G: 230, B: 230, A: 255},
	8: {R: 150, G: 160, B: 180, A: 255},
}

func renderMinesweeper(renderer *sdl.Renderer, config *Config) {
	boardW := int32(msW * msCellSz)
	boardH := int32(msH * msCellSz)
	offsetX := (screenWidth - boardW) / 2
	offsetY := (screenHeight-boardH)/2 + 18
	font, _ := getCachedFont(config, "medium")
	small, _ := getCachedFont(config, "small")

	fillRoundedRect(renderer, offsetX-10, offsetY-10, boardW+20, boardH+20, 12, ColorPanel)

	flags := 0
	revealed := 0
	for y := 0; y < msH; y++ {
		for x := 0; x < msW; x++ {
			if msFlagged[y][x] {
				flags++
			}
			if msRevealed[y][x] {
				revealed++
			}
			px := offsetX + int32(x*msCellSz)
			py := offsetY + int32(y*msCellSz)
			cell := sdl.Rect{X: px + 1, Y: py + 1, W: msCellSz - 2, H: msCellSz - 2}
			// Raised cells and opened ones are the theme's surfaces, so the
			// board reads on a light page instead of staying a navy grid.
			bg := ColorSurfaceRaised
			if msRevealed[y][x] {
				bg = ColorSurface
			}
			if (gameOver && msMine[y][x] && !msWon) || (msWon && msMine[y][x]) {
				bg = WithAlpha(ColorDanger, 140)
			}
			fillRoundedRect(renderer, cell.X, cell.Y, cell.W, cell.H, 5, bg)
			if msRevealed[y][x] && msMine[y][x] {
				fillCircle(renderer, px+msCellSz/2, py+msCellSz/2, 7, contrastText(bg))
			} else if msRevealed[y][x] {
				n := msNeighborMines(x, y)
				if n > 0 && font != nil {
					label := fmt.Sprintf("%d", n)
					lw, lh, _ := measureUIText(font, label)
					col := FocusInk(msNumberColors[n])
					if col == (sdl.Color{}) {
						col = ColorTextPrimary()
					}
					drawText(renderer, font, label, px+(msCellSz-int32(lw))/2, py+(msCellSz-int32(lh))/2, col, textAlignLeft)
				}
			} else if msFlagged[y][x] && small != nil {
				fw, fh, _ := measureUIText(small, "F")
				drawText(renderer, small, "F", px+(msCellSz-int32(fw))/2, py+(msCellSz-int32(fh))/2,
					FocusInk(ColorWarning), textAlignLeft)
			}
		}
	}

	// Cursor ring.
	cx := offsetX + int32(msCursorX*msCellSz)
	cy := offsetY + int32(msCursorY*msCellSz)
	strokeRoundedRect(renderer, cx-2, cy-2, msCellSz+4, msCellSz+4, 7, 2, getAccentColor(config))

	if font != nil {
		header := fmt.Sprintf("Minesweeper   %d/%d cleared   %d flags   %d mines", revealed, msW*msH-msMines, flags, msMines)
		hw, _, _ := measureUIText(font, header)
		drawText(renderer, font, header, (screenWidth-int32(hw))/2, offsetY-58, getAccentColor(config), textAlignLeft)
	}
	if small != nil {
		// The pad's buttons on a pad, the keys on a keyboard ("pad / key"
		// pairs); only a keyboard restarts mid-game (R).
		hints := []FooterHint{{"D-Pad", "Move"}, {"A / Enter", "Reveal"}, {"X / F", "Flag"}}
		if hintsUseKeyboard() {
			hints = append(hints, FooterHint{"R", "Restart"})
		}
		hint := hintLine(append(hints, FooterHint{"B / Q", "Quit"})...)
		hw, _, _ := measureUIText(small, hint)
		drawText(renderer, small, hint, (screenWidth-int32(hw))/2, offsetY+boardH+18, ColorTextTertiary(), textAlignLeft)
	}
	if gameOver {
		title := "Boom!"
		if msWon {
			title = "Board cleared!"
		}
		renderGameOver(renderer, config, title, gameScore)
	}
}

// ──────────────────────────────────────────────────────────────────────
// FLAPPY
// ──────────────────────────────────────────────────────────────────────

const (
	flappyW        = 760
	flappyH        = 500
	flappyGround   = 64
	flappyBirdX    = 190
	flappyBirdR    = 16
	flappyGap      = 150
	flappyPipeW    = 64
	flappyGravity  = 1500.0
	flappyFlapVel  = -500.0
	flappyPipeVel  = 190.0
	flappySpawnGap = 1.45
)

type flappyPipe struct {
	X      float64
	GapY   float64
	Passed bool
}

var (
	flappyY         float64
	flappyVy        float64
	flappyPipes     []flappyPipe
	flappyLastMs    uint64
	flappySpawnWait float64
	// flappyClock is the run's own time in seconds (the sum of its ticks),
	// the clock a Ghost Challenge's bird flies by (ghost.go).
	flappyClock float64
)

func initFlappy() {
	ghostRunBegin(gameFlappy) // the run's seed and recording (ghost.go)
	flappyY = float64(flappyH-flappyGround) / 2
	flappyVy = 0
	flappyPipes = nil
	flappySpawnWait = 0.9
	flappyLastMs = sdl.GetTicks64()
	flappyClock = 0
	gameScore = 0
	gameOver = false
}

func flappyFlap() {
	if gameOver {
		initFlappy()
		return
	}
	flappyVy = flappyFlapVel
}

func handleFlappyInput(event *sdl.KeyboardEvent) bool {
	switch event.Keysym.Sym {
	case sdl.K_SPACE, sdl.K_RETURN, sdl.K_UP, sdl.K_w:
		flappyFlap()
	case sdl.K_r:
		initFlappy()
	default:
		return false
	}
	return true
}

func tickFlappy() {
	if gameOver {
		return
	}
	now := sdl.GetTicks64()
	if flappyLastMs == 0 {
		flappyLastMs = now
		return
	}
	dt := float64(now-flappyLastMs) / 1000
	flappyLastMs = now
	if dt <= 0 {
		return
	}
	if dt > 0.1 {
		dt = 0.1
	}
	flappyClock += dt

	flappyVy += flappyGravity * dt
	flappyY += flappyVy * dt
	floor := float64(flappyH - flappyGround)
	if flappyY < float64(flappyBirdR) {
		flappyY = float64(flappyBirdR)
		flappyVy = 0
	}
	if flappyY+float64(flappyBirdR) >= floor {
		gameOver = true
		return
	}

	for i := range flappyPipes {
		flappyPipes[i].X -= flappyPipeVel * dt
		p := &flappyPipes[i]
		if !p.Passed && p.X+flappyPipeW < float64(flappyBirdX) {
			p.Passed = true
			gameScore++
			trophyEventPeak(tkFlappyBest, int64(gameScore))
			PlayNavSound()
		}
	}
	if len(flappyPipes) > 0 && flappyPipes[0].X+flappyPipeW < -40 {
		flappyPipes = flappyPipes[1:]
	}

	flappySpawnWait -= dt
	if flappySpawnWait <= 0 {
		gapMin := float64(80)
		gapMax := floor - flappyGap - 80
		gapY := gapMin + arcadeRng.Float64()*(gapMax-gapMin)
		flappyPipes = append(flappyPipes, flappyPipe{X: float64(flappyW) + 60, GapY: gapY})
		flappySpawnWait = flappySpawnGap
	}

	// Circle-vs-rectangle check, slightly forgiving on the pipe caps.
	bx, by := float64(flappyBirdX), flappyY
	for _, p := range flappyPipes {
		if bx+float64(flappyBirdR) < p.X || bx-float64(flappyBirdR) > p.X+flappyPipeW {
			continue
		}
		if by-float64(flappyBirdR) < p.GapY || by+float64(flappyBirdR) > p.GapY+flappyGap {
			gameOver = true
			return
		}
	}
}

func renderFlappy(renderer *sdl.Renderer, config *Config) {
	offsetX := (screenWidth - flappyW) / 2
	offsetY := (screenHeight - flappyH) / 2

	// Sky and horizon.
	fillRoundedRect(renderer, offsetX-4, offsetY-4, flappyW+8, flappyH+8, 14, sdl.Color{R: 60, G: 150, B: 215, A: 255})
	fillRoundedRect(renderer, offsetX, offsetY+flappyH-flappyGround, flappyW, flappyGround, 0, sdl.Color{R: 90, G: 180, B: 95, A: 255})
	renderer.SetDrawColor(255, 255, 255, 45)
	for i := int32(0); i < 5; i++ {
		x := offsetX + 60 + i*170
		fillCircle(renderer, x, offsetY+90+(i%2)*34, 34, sdl.Color{R: 255, G: 255, B: 255, A: 40})
	}

	// Pipes.
	for _, p := range flappyPipes {
		x := offsetX + int32(math.Round(p.X))
		gapTop := offsetY + int32(math.Round(p.GapY))
		gapBottom := gapTop + flappyGap
		pipeCol := sdl.Color{R: 70, G: 190, B: 90, A: 255}
		pipeDark := sdl.Color{R: 45, G: 145, B: 70, A: 255}
		fillRoundedRect(renderer, x, offsetY, flappyPipeW, gapTop-offsetY, 7, pipeCol)
		fillRoundedRect(renderer, x-4, gapTop-24, flappyPipeW+8, 24, 5, pipeDark)
		fillRoundedRect(renderer, x, gapBottom, flappyPipeW, offsetY+flappyH-flappyGround-gapBottom, 7, pipeCol)
		fillRoundedRect(renderer, x-4, gapBottom, flappyPipeW+8, 24, 5, pipeDark)
	}

	// Bird with wing and eye.
	bx := offsetX + flappyBirdX
	by := offsetY + int32(math.Round(flappyY))
	body := sdl.Color{R: 255, G: 215, B: 70, A: 255}
	fillCircle(renderer, bx, by, flappyBirdR, body)
	fillCircle(renderer, bx+6, by-5, 5, sdl.Color{R: 255, G: 255, B: 255, A: 255})
	fillCircle(renderer, bx+8, by-5, 2, sdl.Color{R: 25, G: 30, B: 40, A: 255})
	fillRoundedRect(renderer, bx-18, by+2, 14, 8, 4, sdl.Color{R: 245, G: 170, B: 45, A: 255})
	fillRoundedRect(renderer, bx+flappyBirdR-2, by+2, 12, 8, 4, sdl.Color{R: 250, G: 150, B: 40, A: 255})

	font, _ := getCachedFont(config, "large")
	small, _ := getCachedFont(config, "small")
	if font != nil {
		score := fmt.Sprintf("%d", gameScore)
		sw, _, _ := measureUIText(font, score)
		drawText(renderer, font, score, (screenWidth-int32(sw))/2, offsetY+18, sdl.Color{R: 255, G: 255, B: 255, A: 240}, textAlignLeft)
	}
	if small != nil {
		// Only a keyboard restarts mid-flight (R); B quits on the pad, Q on a
		// keyboard.
		hints := []FooterHint{{"A / Space", "Flap"}}
		if hintsUseKeyboard() {
			hints = append(hints, FooterHint{"R", "Restart"})
		}
		hint := hintLine(append(hints, FooterHint{"B / Q", "Quit"})...)
		hw, _, _ := measureUIText(small, hint)
		drawText(renderer, small, hint, (screenWidth-int32(hw))/2, offsetY+flappyH+12, ColorTextTertiary(), textAlignLeft)
	}
	if gameOver {
		renderGameOver(renderer, config, "Game Over", gameScore)
	}
}

// ensureGamesScene adds the collection to configs that predate it, so the Start
// menu always has a Games row even after a config reset or an old update.
func ensureGamesScene(config *Config) {
	// Ghost Challenges' screen rides along (ghost_ui.go).
	ghostEnsureScene(config)
	if config == nil || sceneByName(config, "Games") != nil {
		return
	}
	config.Scenes = append(config.Scenes, SceneConfig{
		Name:        "Games",
		Icon:        "G",
		Description: "Snake, Tetris, 2048, Minesweeper, Solitaire and more",
		Background:  "#0B0F17",
	})
}

// Scene registration. The menu and a running game share one scene name, so both
// paths are dispatched here.
type gamesScene struct{ sceneBase }

func (gamesScene) render(r *sdl.Renderer, c *Config) bool {
	startQueuedGame()
	if activeGame != gameNone {
		renderActiveGame(r, c)
	} else {
		if gameStartQueued == gameNone {
			// Back on the list: a Ghost Challenge raced is over (ghost.go).
			ghostLeft()
		}
		renderGamesMenu(r, c)
	}
	// Ghost Challenges' "send this run" sheet (ghost_ui.go).
	tbxRenderSheet(r, c)
	return true
}

func (gamesScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	if tbxSheetVisible(c) {
		tbxDispatch(c, tbxKeyAction(e), nil)
		return true
	}
	if activeGame != gameNone {
		handleActiveGameInput(e)
	} else {
		handleGamesMenuInput(e, c)
	}
	// Both handlers are void-ish; the old chain ignored their result and never
	// fell through to element navigation.
	return true
}

func (gamesScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	if tbxSheetVisible(c) {
		tbxDispatch(c, tbxPadAction(e), nil)
		return true
	}
	return ctrlGames(e, c)
}

func init() { registerScene(gamesScene{sceneBase{name: "Games"}}) }
