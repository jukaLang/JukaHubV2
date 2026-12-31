package main

// jukaland.go — the JukaLand screen.
//
// JukaLand is drawn under the shared header with the shared footer band
// floating over its bottom edge; the world, its rules and its input live in
// jland_world.go, jland_render.go and jland_input.go, which the browser's
// offline page uses too. B (or Esc) leaves like it does on every other screen,
// Start (or P) opens a small pause sheet with Resume, New world and Leave.
//
// The world is saved while you play (every few seconds after a change), when
// you leave the screen and when the app shuts down, through the same debounced
// jukauser.json writer the rest of the app uses.

import (
	"github.com/veandco/go-sdl2/sdl"
)

// jukalandInited and initJukaLand answer the "jukaland_init" trigger older
// configs still carry on an Exit Game button: the world loads itself on the
// first frame, so the trigger only makes sure it is there.
var jukalandInited bool

func initJukaLand() {
	jlandSession()
	jukalandInited = true
}

// jlandPauseItems are the pause sheet's rows. Multiplayer stays at index 1
// (the session sheet returns here when closed); the builder tools and creative
// tools follow the world rows, before Leave.
var jlandPauseItems = [...]string{
	"Resume", "Multiplayer", "New world", "Worlds…",
	"Blocks…", "Undo last change", "Redo last change", "Tools…", "Leave JukaLand",
}

// jlandAdventureGoal is the Adventure update's one-line goal: shown once as
// a toast when a world opens, and kept in the Tools sheet for later reference.
const jlandAdventureGoal = "Find cabins and cave chests, and watch for night slimes"

// jlandSceneView is the game's rectangle on the JukaLand screen: everything
// under the header.
func jlandSceneView() sdl.Rect {
	top := headerBarHeight()
	return sdl.Rect{X: 0, Y: top, W: screenWidth, H: screenHeight - top}
}

type jukaScene struct{ sceneBase }

func (jukaScene) render(r *sdl.Renderer, c *Config) bool {
	// The world runs on the main thread: a fault in it must not end the app
	// (jland_guard.go).
	jlandGuardMain("JukaLand screen draw", func() { jukaSceneRender(r, c) })
	return true
}

func jukaSceneRender(r *sdl.Renderer, c *Config) {
	view := jlandSceneView()
	band := sceneFooterBand()
	// The footer band floats over the world's bottom edge; a click on it is
	// not a click on the ground under it.
	jlandRT.noPointer = band
	// The world moves by itself — the sky's daylight clock, the camera's
	// glide, falling blocks, another player's avatar — so the screen asks for
	// a frame every tick at the active cadence (adaptive.go). Without this
	// dirty-frame presentation fell back to its 1 Hz idle redraw whenever
	// nothing was pressed, and the world moved in slow motion between presses
	// (2026-12-05). Paused, the world is still.
	if !jlandRT.paused {
		requestFrameEveryPastLowPower(1)
	}
	jlandTick(c, view, jlandRT.paused)
	jlandDraw(r, c, view, band.Y-12)
	renderStatusBar(r, c)
	renderFooter(r, c)
	// The chat feed and the sheets go over the footer band, not under it:
	// the band is drawn after the world (above), so anything painted inside
	// jlandDraw sits beneath it.
	jlandDrawOverlays(r, c, view, band.Y-12)
	if jlandRT.paused {
		jlandDrawPause(r, c)
	}
}

func (jukaScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	jlandGuardMain("JukaLand key input", func() { jukaSceneKey(e, c) })
	return true
}

func jukaSceneKey(e *sdl.KeyboardEvent, c *Config) {
	if e == nil || e.Type != sdl.KEYDOWN {
		return
	}
	if jlandRT.paused {
		jlandPauseKey(e, c)
		return
	}
	switch jlandHandleKey(c, e) {
	case jlandWantsBack:
		jlandLeave(c)
	case jlandWantsPause:
		jlandSetPaused(true)
	}
}

func (jukaScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	jlandGuardMain("JukaLand pad input", func() { jukaScenePad(e, c) })
	return true
}

func jukaScenePad(e *sdl.ControllerButtonEvent, c *Config) {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return
	}
	if jlandRT.paused {
		jlandPausePad(e, c)
		return
	}
	switch jlandHandlePad(c, e) {
	case jlandWantsBack:
		jlandLeave(c)
	case jlandWantsPause:
		jlandSetPaused(true)
	}
}

func init() {
	registerScene(jukaScene{sceneBase{name: "JukaLand"}})
	// A panic or a forced exit that skips the shutdown card still puts the
	// world away through the cleanup hooks.
	Cleanup = append(Cleanup, func() { jlandShutdownSave(appConfig) })
}

// jlandSceneWheel scrolls the open chat box's log under the mouse wheel, on
// the JukaLand screen and on the Browser's offline JukaLand page. A notch up
// (away from the user) goes to older lines, as L1 / Page Up does.
func jlandSceneWheel(dy int32) bool {
	handled := false
	jlandGuardMain("JukaLand wheel", func() { handled = jlandSceneWheelMain(dy) })
	return handled
}

func jlandSceneWheelMain(dy int32) bool {
	if dy == 0 || virtualKeyboardActive || jlandUI.sheet != jlandSheetChat {
		return false
	}
	jlandChatScrollBy(int(dy))
	return true
}

// jlandLeave saves and goes back to the screen JukaLand was opened from
// (goBackScene plays the back sound).
func jlandLeave(config *Config) {
	jlandForgetUI()
	// Leaving the game leaves the session first: a host stops listening, a
	// joiner takes its own world back, and the world that stays is the one
	// saved (a joiner's own world, never the host's over it).
	jlandNetLeave()
	jlandPersist(config)
	goBackScene(config)
}

// jlandForgetUI puts the game's screen state away when JukaLand is left: the
// session or chat sheet closes, the pause state clears and discovery stops.
// Left up, a sheet would sit over the next screen on return and keep
// jlandSheetOpen true, which blocks the game's input elsewhere (CHIP-8).
func jlandForgetUI() {
	jlandUI.sheet = jlandSheetNone
	jlandUI.rows = nil
	jlandUI.count = 0
	jlandUI.resumePause = false
	if !jlandNet.active() {
		jlandStopDiscovery()
	}
	jlandRT.paused = false
	jlandRT.pauseFocus = 0
	jlandRT.newArmedAt = 0
	jlandRT.walking = false
	jlandRT.jumpPressed = false
	jlandRT.l2Down = 0
	jlandRT.r2Down = false
	jlandRT.mobs = jlandRT.mobs[:0]
}

// jlandSceneDeparture runs when any scene is left (core.go's transition): the
// world is saved and the session ended however the JukaLand screen was left —
// B, the header's Back pill, the Start menu, a notification.
func jlandSceneDeparture(config *Config, leaving string) {
	if leaving == "JukaLand" {
		jlandForgetUI()
		jlandNetLeave()
		jlandPersist(config)
	}
}

// jlandShutdownSave ends any JukaLand session and saves the world when the
// app quits (shutdown.go's state step, and the cleanup hooks as a backstop).
// The session ends first, so a joiner's own world is back — never the host's
// world over it — and that world is what is saved. Runs on the main thread.
func jlandShutdownSave(config *Config) {
	if jlandRT.game == nil && !jlandNet.active() {
		return
	}
	jlandForgetUI()
	jlandNetLeave()
	jlandPersist(config)
}

func jlandSetPaused(on bool) {
	jlandRT.paused = on
	jlandRT.pauseFocus = 0
	jlandRT.newArmedAt = 0
	if on && jlandSheetOpen() {
		jlandUI.sheet = jlandSheetNone
		jlandUI.rows = nil
		jlandUI.count = 0
		jlandUI.resumePause = false
	}
	if on {
		PlayActivateSound()
	} else {
		PlayBackSound()
	}
}

// jlandPauseActivate runs a pause-sheet row. New world asks twice: the world is
// the player's work (it now goes to the Worlds archive first).
func jlandPauseActivate(config *Config, i int) {
	switch i {
	case 0:
		jlandSetPaused(false)
	case 1:
		// The session sheet opens over the game; closing it brings the pause
		// sheet back.
		jlandSetPaused(false)
		jlandOpenSessionSheet()
		jlandUI.resumePause = true
	case 2:
		now := sdl.GetTicks64()
		if jlandRT.newArmedAt == 0 || now-jlandRT.newArmedAt > 4000 {
			jlandRT.newArmedAt = now
			PlayNavSound()
			return
		}
		jlandNewWorld(config)
		jlandSetPaused(false)
		ShowToast("A new world is ready — the old one stays in Worlds", ToastKindSuccess)
	case 3:
		jlandSetPaused(false)
		jlandOpenWorldsSheet()
		jlandUI.resumePause = true
	case 4:
		jlandSetPaused(false)
		jlandOpenBlockSheet()
		jlandUI.resumePause = true
	case 5:
		jlandSetPaused(false)
		jlandUndo()
	case 6:
		jlandSetPaused(false)
		jlandRedo()
	case 7:
		jlandSetPaused(false)
		jlandOpenToolsSheet()
		jlandUI.resumePause = true
	case 8:
		jlandLeave(config)
	}
}

func jlandPauseMove(delta int) {
	n := len(jlandPauseItems)
	jlandRT.pauseFocus = ((jlandRT.pauseFocus+delta)%n + n) % n
	jlandRT.newArmedAt = 0
	PlayNavSound()
}

func jlandPausePad(e *sdl.ControllerButtonEvent, config *Config) {
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		jlandPauseMove(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		jlandPauseMove(1)
	case sdl.CONTROLLER_BUTTON_A:
		jlandPauseActivate(config, jlandRT.pauseFocus)
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_START:
		jlandSetPaused(false)
	}
}

func jlandPauseKey(e *sdl.KeyboardEvent, config *Config) {
	switch e.Keysym.Sym {
	case sdl.K_UP:
		jlandPauseMove(-1)
	case sdl.K_DOWN:
		jlandPauseMove(1)
	case sdl.K_RETURN, sdl.K_SPACE:
		jlandPauseActivate(config, jlandRT.pauseFocus)
	case sdl.K_ESCAPE, sdl.K_BACKSPACE, sdl.K_p, sdl.K_b:
		jlandSetPaused(false)
	}
}

// jlandDrawPause draws the pause sheet: the shared overlay card with four glass
// rows and a hint line on what the buttons do.
func jlandDrawPause(r *sdl.Renderer, config *Config) {
	if r == nil || config == nil {
		return
	}
	font := FontForRole(config, TypeBody)
	hintFont, _ := getCachedFont(config, "small")
	if font == nil || hintFont == nil {
		return
	}
	header := UIPanelHeader("Paused", "Your world is saved as you play", "gamepad")
	headerH := UIPanelHeaderBand(config, header, 14)
	hintH := int32(hintFont.Height()) + 20
	cardW := min(int32(560), screenWidth-48)
	// The rows shrink on a short screen (or with large accessibility text)
	// instead of the card running past the bottom edge.
	n := int32(len(jlandPauseItems))
	rowH, gap := int32(56), int32(12)
	if avail := screenHeight - 24 - headerH - hintH - 8; n > 0 {
		if fit := (avail - gap*(n-1)) / n; fit < rowH {
			gap = 8
			rowH = max(int32(32), (avail-gap*(n-1))/n)
		}
	}
	cardH := headerH + n*rowH + (n-1)*gap + hintH + 8
	if cardH > screenHeight-16 {
		cardH = screenHeight - 16
	}
	card := sdl.Rect{X: (screenWidth - cardW) / 2, Y: (screenHeight - cardH) / 2, W: cardW, H: cardH}

	drawOverlayScrim(r)
	drawOverlayCard(r, card)
	drawOverlayCardAccent(r, card.X, card.Y, card.W)
	UIPageHeaderDraw(r, config, overlayHeaderOnCard(header, card))

	y := card.Y + headerH
	armed := jlandRT.newArmedAt != 0 && sdl.GetTicks64()-jlandRT.newArmedAt <= 4000
	for i, label := range jlandPauseItems {
		if i >= len(jlandRT.pauseRects) {
			break
		}
		rect := sdl.Rect{X: card.X + OverlayPadX, Y: y, W: card.W - 2*OverlayPadX, H: rowH}
		text := label
		tint := sdl.Color{}
		if i == 2 && armed {
			text = "Press again to replace this world"
			tint = glassButtonTint(ColorDanger)
		}
		drawGlassButton(r, config, rect, text, font, tint, glassState{Focused: i == jlandRT.pauseFocus})
		jlandRT.pauseRects[i] = rect
		y += rowH + gap
	}
	hint := hintLine(FooterHint{Button: "A", Label: "Select"}, FooterHint{Button: "B / Start", Label: "Resume"})
	hw, _ := measureText(hintFont, hint)
	renderText(r, config, hintFont, hint, ColorTextSecondary(), card.X+(card.W-hw)/2, card.Y+card.H-hintH+6)
}
