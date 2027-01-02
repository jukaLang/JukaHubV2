package main

// jland_input.go — the JukaLand session: one world shared by the JukaLand
// screen and the browser's offline page, the input that drives it and the
// saving that keeps it.
//
// Held input (walking, a held mine or build button, a held mouse button) is
// polled once per frame, because the event loop only forwards presses to a
// screen: the first JukaLand latched a D-pad press as "keep walking" and never
// saw the release, so the player walked off forever. Presses (jump, a single
// mine or build, a hotbar step, aim, back) still arrive as events through
// jlandHandlePad / jlandHandleKey, which every input path calls.
//
// The face buttons are polled through the same A/B swap and accessibility
// remap the events go through, so "hold Y" means the button the player sees as
// Y on a TrimUI too.

import (
	"fmt"
	"math"
	"time"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// jlandRuntime is the live session: the world, the camera, input state between
// frames and the render thread's scratch space. Only the main thread touches
// it.
type jlandRuntime struct {
	game *jlandGame

	// The camera's top-left in tiles, and the view it was last fitted to.
	camX     float64
	camY     float64
	camReady bool
	view     sdl.Rect
	tile     int32

	lastTick          uint64
	lastSave          uint64
	lastPlayerSync    uint64
	lastCloudSync     uint64
	lastCloudPresence uint64
	lastConnectTry    uint64
	// dayPhase is the part of the day and night cycle last seen, so a
	// change to sunrise or sundown can say so once.
	dayPhase string
	// adventureHinted reports that this world's Adventure goal toast was shown.
	adventureHinted bool

	// A jump press waiting for the next tick, and the hold-to-repeat clocks.
	jumpPressed bool
	mineNext    uint64
	buildNext   uint64

	// Pointer (mouse or finger) state between frames.
	ptrX        int32
	ptrY        int32
	ptrSeen     bool
	ptrMovedAt  uint64
	ptrLeft     bool
	ptrRight    bool
	ptrMid      bool
	ptrCaptured bool
	buildMode   bool
	walking     bool
	walkTargetX float64
	walkStuck   float64
	walkLastX   float64
	noPointer   sdl.Rect

	// Right-stick aim, accumulated between whole-cell steps.
	stickX float64
	stickY float64

	// keyboard is true when the last input came from the keyboard, so the
	// hints name keys instead of pad buttons.
	keyboard bool

	// l2Down is when the chat key (L2) went down, for telling a tap (open the
	// full chat box) from a hold (hide or show the feed). 0 when it is up.
	// r2Down is whether the session key (R2) was already down, so it opens once
	// per pull.
	l2Down uint64
	r2Down bool

	// The JukaLand screen's pause sheet.
	paused     bool
	pauseFocus int
	pauseRects [16]sdl.Rect
	newArmedAt uint64

	invalidUntil uint64
	slotShownAt  uint64

	// Critters near the player, the hurt cooldown and heart recovery
	// (jland_mobs.go).
	mobs       []jlandMob
	hurtUntil  uint64
	nextHealAt uint64
	mobSpawnAt uint64

	// Render-thread scratch, reused every frame.
	lights     []jlandLight
	lightGrid  []float32
	parts      [96]jlandParticle
	partNext   int
	burstSeed  int
	hotbar     sdl.Rect
	hotbarSlot int32
	hotbarGap  int32
	oreCounts  [4]int
	oreLabels  [4]string
	chestCount int
	chestLabel string
	skyCols    []int
	toolMine   sdl.Rect
	toolBuild  sdl.Rect

	// chipCache remembers the session chip's text and box: rebuilding the
	// text (and measuring it) every frame is wasted work while nothing about
	// the session or the view changed. font pins the face it was laid out in.
	chipValid   bool
	chipFont    *ttf.Font
	chipViewW   int32
	chipHosting bool
	chipJoined  bool
	chipRoom    string
	chipCode    string
	chipPlayers int
	chipShared  int
	chipRect    sdl.Rect
	chipText    string
}

var jlandRT jlandRuntime

// jlandOutcome is what a press asks of the screen that forwarded it.
type jlandOutcome int

const (
	jlandIgnored jlandOutcome = iota
	jlandHandled
	jlandWantsBack
	jlandWantsPause
)

// jlandSession returns the world, loading the saved one (or making a new one)
// the first time.
func jlandSession() *jlandGame {
	if jlandRT.game != nil {
		return jlandRT.game
	}
	var g *jlandGame
	if userConfigCache != nil {
		g = jlandFromState(userConfigCache.JukaLand)
	}
	if g == nil {
		g = newJlandGame(time.Now().UnixNano())
	}
	jlandRT.game = g
	jlandRT.camReady = false
	jlandSupabaseConnect()
	return g
}

// jlandPersist hands the world to the debounced jukauser.json writer when it
// changed. The save carries the live settings (userConfigFromVariables), not
// the copy loaded at boot: the first JukaLand saved userConfigCache and put
// back every setting changed since the app started.
func jlandPersist(config *Config) {
	g := jlandRT.game
	if g == nil || !g.dirty {
		return
	}
	// A joiner's screen world is the host's, not this device's own. Leaving
	// the session puts the own world back first (jlandNetLeave), and that is
	// the one saved; saving mid-session would overwrite it with the host's.
	if jlandNet.client != nil {
		return
	}
	snap := g.snapshot()
	if snap == nil {
		return
	}
	g.dirty = false
	jlandRT.lastSave = sdl.GetTicks64()
	if userConfigCache != nil {
		userConfigCache.JukaLand = snap
	}
	if config == nil {
		config = appConfig
	}
	if user := userConfigFromVariables(config); user != nil {
		user.JukaLand = snap
		if userConfigCache != nil {
			user.JukaLandArchive = userConfigCache.JukaLandArchive
		}
		saveUserConfigDebounced(user)
	}
}

// jlandNewWorld replaces the world with a fresh one and saves it. The world
// being replaced goes into the Worlds archive first, so nothing built is lost
// (jland_worlds.go).
func jlandNewWorld(config *Config) {
	// The community shared world is where everyone else is standing; leaving
	// it while online would put this device out of sync.
	if jlandCloudSharedActive() {
		ShowToast("The shared world stays in sync while online", ToastKindInfo)
		return
	}
	// A new world cannot be shared: everyone else is standing in the old one.
	if jlandNet.active() {
		jlandNetLeave()
	}
	jlandArchiveCurrent(config)
	jlandRT.game = newJlandGame(time.Now().UnixNano())
	jlandCloudClear()
	trophyEvent(tkJlandWorld) // only the pause sheet's New world calls this
	jlandRT.adventureHinted = false
	jlandRT.camReady = false
	jlandRT.parts = [96]jlandParticle{}
	jlandRT.mobs = jlandRT.mobs[:0]
	jlandRT.hurtUntil = 0
	jlandRT.nextHealAt = 0
	jlandRT.walking = false
	jlandPersist(config)
}

// pointerActive reports whether a mouse or a finger was used recently, which
// is when the Mine / Build switch is worth its space.
func (rt *jlandRuntime) pointerActive(now uint64) bool {
	return rt.ptrMovedAt != 0 && now >= rt.ptrMovedAt && now-rt.ptrMovedAt < 8000
}

// jlandInputBlocked reports whether something above the game owns the input:
// a menu, a panel, a keyboard or a scene fade. Polled input stops then, so the
// player does not walk while the D-pad is driving the Start menu.
func jlandInputBlocked() bool {
	return virtualKeyboardActive || jlandSheetOpen() || tb.startOpen || nc.open || qs.open || globalSearchOpen ||
		controlsLegend.open || shortcutsOpen || clipSearchOpen || homeCalendarOpen || weatherPopoverOpen ||
		imageViewerPath != "" || transitionPhase != "none" || modalPanelBlocksShoulders() ||
		browserLinkPanel.open || browserCookiePanel.open || browserBookmarkPanel.open || browserHistoryPanel.open || brwInfo.open || brwDev.open ||
		brwMenu.open
}

// jlandKeysCaptured reports whether JukaLand owns the keyboard and the touch
// screen, so the desktop's Q / E scene-switch keys (E builds in JukaLand) and
// the swipes core.go's handleSwipe hands to other screens must stay quiet (a
// swipe no screen claims does nothing).
func jlandKeysCaptured(config *Config) bool {
	if config == nil || currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) {
		return false
	}
	// The CHIP-8 player too: Q and E are hex keys 4 and 6 there (chip8_scene.go).
	name := config.Scenes[currentSceneIndex].Name
	return name == "JukaLand" || name == chip8SceneName || brwGameActive()
}

// jlandPadHeld is the set of logical buttons held on the pad, after the same
// A/B and X/Y swaps (padFaceButton) and remap the press events go through.
func jlandPadHeld(config *Config, pad *sdl.GameController) [32]bool {
	var held [32]bool
	if pad == nil {
		return held
	}
	handheld := P().IsHandheld()
	for phys := 0; phys < len(held) && phys < int(sdl.CONTROLLER_BUTTON_MAX); phys++ {
		if pad.Button(sdl.GameControllerButton(phys)) == 0 {
			continue
		}
		b := padFaceButton(config, normalizeHandheldBackButton(uint8(phys), handheld))
		if logical := a11yRemapButton(b); int(logical) < len(held) {
			held[logical] = true
		}
	}
	return held
}

// jlandPoll reads the held keys and pad: walking, a held jump (to swim) and a
// held mine or build.
func jlandPoll(config *Config, g *jlandGame, dt float64) (c jlandControls, mine, build bool) {
	rt := &jlandRT
	keys := sdl.GetKeyboardState()
	if len(keys) > 90 {
		if keys[sdl.SCANCODE_A] != 0 || keys[sdl.SCANCODE_LEFT] != 0 {
			c.MoveX--
		}
		if keys[sdl.SCANCODE_D] != 0 || keys[sdl.SCANCODE_RIGHT] != 0 {
			c.MoveX++
		}
		c.JumpHeld = keys[sdl.SCANCODE_SPACE] != 0 || keys[sdl.SCANCODE_W] != 0
		mine = keys[sdl.SCANCODE_F] != 0
		build = keys[sdl.SCANCODE_E] != 0
	}
	keyboardMove := c.MoveX != 0
	pad := gameController
	if pad == nil {
		return c, mine, build
	}
	dx, _ := a11yHeldNavDirection(func(b uint8) bool {
		return pad.Button(sdl.GameControllerButton(b)) != 0
	})
	c.MoveX += float64(dx)
	if ax := float64(pad.Axis(sdl.GameControllerAxis(sdl.CONTROLLER_AXIS_LEFTX))) / 32767; math.Abs(ax) > 0.35 {
		c.MoveX += ax
	}
	if c.MoveX != 0 && !keyboardMove {
		rt.keyboard = false
		// Walking with the pad hands aiming back to the dial unless the mouse
		// is still being used.
		if g.AimMode == jlandAimPointer && sdl.GetTicks64()-rt.ptrMovedAt > 1500 {
			g.AimMode = jlandAimArc
		}
	}
	held := jlandPadHeld(config, pad)
	c.JumpHeld = c.JumpHeld || held[sdl.CONTROLLER_BUTTON_A]
	mine = mine || held[sdl.CONTROLLER_BUTTON_Y]
	build = build || held[sdl.CONTROLLER_BUTTON_X]

	// The right stick moves a free cursor around the player.
	rx := float64(pad.Axis(sdl.GameControllerAxis(sdl.CONTROLLER_AXIS_RIGHTX))) / 32767
	ry := float64(pad.Axis(sdl.GameControllerAxis(sdl.CONTROLLER_AXIS_RIGHTY))) / 32767
	if math.Abs(rx) < 0.35 && math.Abs(ry) < 0.35 {
		rt.stickX, rt.stickY = 0, 0
		return c, mine, build
	}
	rt.stickX += rx * dt * 9
	rt.stickY += ry * dt * 9
	for rt.stickX >= 1 {
		g.nudgeRelative(1, 0)
		rt.stickX--
	}
	for rt.stickX <= -1 {
		g.nudgeRelative(-1, 0)
		rt.stickX++
	}
	for rt.stickY >= 1 {
		g.nudgeRelative(0, 1)
		rt.stickY--
	}
	for rt.stickY <= -1 {
		g.nudgeRelative(0, -1)
		rt.stickY++
	}
	return c, mine, build
}

// jlandPointer follows the mouse (or a finger): hovering aims at the cell under
// it, a left press mines (builds while the Build switch is on), a right press
// builds, a press out of reach walks the player there, and the hotbar and the
// switch take their own taps.
func jlandPointer(config *Config, g *jlandGame, view sdl.Rect, now uint64, mine, build *bool) {
	rt := &jlandRT
	px, py, state := sdl.GetMouseState()
	x, y := physicalToLogical(px, py)
	left := state&sdl.ButtonLMask() != 0
	right := state&sdl.ButtonRMask() != 0
	mid := state&sdl.ButtonMMask() != 0
	first := !rt.ptrSeen
	moved := x != rt.ptrX || y != rt.ptrY
	pressedL := left && !rt.ptrLeft
	pressedR := right && !rt.ptrRight
	pressedM := mid && !rt.ptrMid
	rt.ptrX, rt.ptrY, rt.ptrLeft, rt.ptrRight, rt.ptrMid, rt.ptrSeen = x, y, left, right, mid, true
	if first {
		return
	}
	inside := pointInRect(x, y, view) && !(rt.noPointer.W > 0 && pointInRect(x, y, rt.noPointer))
	if !left && !right {
		rt.ptrCaptured = false
	}
	if pressedL || pressedR {
		rt.ptrCaptured = inside
	}
	if !inside && !rt.ptrCaptured {
		return
	}
	if moved || pressedL || pressedR || pressedM {
		rt.ptrMovedAt = now
		rt.keyboard = true
	}

	// The HUD answers its own taps.
	if pressedL {
		switch {
		case rt.toolMine.W > 0 && pointInRect(x, y, rt.toolMine):
			rt.buildMode = false
			rt.ptrCaptured = false
			PlayNavSound()
			return
		case rt.toolBuild.W > 0 && pointInRect(x, y, rt.toolBuild):
			rt.buildMode = true
			rt.ptrCaptured = false
			PlayNavSound()
			return
		case rt.hotbar.W > 0 && pointInRect(x, y, rt.hotbar):
			for i := range jlandHotbar {
				if pointInRect(x, y, jlandSlotRect(rt.hotbar, rt.hotbarSlot, rt.hotbarGap, i)) {
					jlandSelectSlot(i)
				}
			}
			rt.ptrCaptured = false
			return
		}
	}

	vp := jlandViewportFor(view)
	tx := int(jlandFloorDiv(x-view.X+vp.camPX, vp.tile))
	ty := int(jlandFloorDiv(y-view.Y+vp.camPY, vp.tile))
	if moved || pressedL || pressedR || pressedM || g.AimMode == jlandAimPointer {
		g.pointAt(tx, ty)
	}
	if pressedM {
		// Middle click copies the aimed block into the selected slot.
		jlandPickAimedBlock()
		rt.ptrCaptured = false
		return
	}
	if pressedL || pressedR {
		buildPress := pressedR || rt.buildMode
		switch {
		case g.inBuildReach(tx, ty) && buildPress:
			jlandBuild(false)
			rt.buildNext = now + 260
		case g.inReach(tx, ty):
			jlandMine(false)
			rt.mineNext = now + 260
		case pressedL:
			// Out of reach: walk there, jumping the steps on the way.
			rt.walking = true
			rt.walkTargetX = float64(tx) + 0.5
			rt.walkStuck = 0
			rt.walkLastX = g.P.X
		}
	}
	if rt.ptrCaptured {
		if right || (left && rt.buildMode) {
			*build = true
		} else if left {
			*mine = true
		}
	}
}

// jlandTap is a click or a tap that arrived as an event. A finger never shows
// in the polled mouse state (the app replays a tap as a click, see
// pushTapClick), and a click shorter than a frame can slip between two polls;
// a press the poll is already following is left to it. It reports whether the
// point was the game's.
func jlandTap(view sdl.Rect, mx, my int32) bool {
	handled := false
	jlandGuardMain("JukaLand tap", func() { handled = jlandTapMain(view, mx, my) })
	return handled
}

func jlandTapMain(view sdl.Rect, mx, my int32) bool {
	rt := &jlandRT
	if !pointInRect(mx, my, view) || (rt.noPointer.W > 0 && pointInRect(mx, my, rt.noPointer)) {
		return false
	}
	if _, _, state := sdl.GetMouseState(); state&sdl.ButtonLMask() != 0 {
		return true
	}
	g := jlandSession()
	rt.ptrMovedAt = sdl.GetTicks64()
	rt.keyboard = true
	switch {
	case rt.toolMine.W > 0 && pointInRect(mx, my, rt.toolMine):
		rt.buildMode = false
		PlayNavSound()
		return true
	case rt.toolBuild.W > 0 && pointInRect(mx, my, rt.toolBuild):
		rt.buildMode = true
		PlayNavSound()
		return true
	case rt.hotbar.W > 0 && pointInRect(mx, my, rt.hotbar):
		for i := range jlandHotbar {
			if pointInRect(mx, my, jlandSlotRect(rt.hotbar, rt.hotbarSlot, rt.hotbarGap, i)) {
				jlandSelectSlot(i)
			}
		}
		return true
	}
	vp := jlandViewportFor(view)
	tx := int(jlandFloorDiv(mx-view.X+vp.camPX, vp.tile))
	ty := int(jlandFloorDiv(my-view.Y+vp.camPY, vp.tile))
	g.pointAt(tx, ty)
	switch {
	case g.inBuildReach(tx, ty) && rt.buildMode:
		jlandBuild(false)
	case g.inReach(tx, ty):
		jlandMine(false)
	default:
		rt.walking = true
		rt.walkTargetX = float64(tx) + 0.5
		rt.walkStuck = 0
		rt.walkLastX = g.P.X
	}
	return true
}

// jlandSceneClick takes a click or a tap on the JukaLand screen: a pause-sheet
// row while paused, the world otherwise. The header (its Back pill) is handled
// before this runs, and the footer band is not part of the world.
func jlandSceneClick(mx, my int32, config *Config) bool {
	// On a panic the click is consumed: JukaLand was the scene that failed.
	handled := true
	jlandGuardMain("JukaLand click", func() { handled = jlandSceneClickMain(mx, my, config) })
	return handled
}

func jlandSceneClickMain(mx, my int32, config *Config) bool {
	if config == nil || currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) ||
		config.Scenes[currentSceneIndex].Name != "JukaLand" {
		return false
	}
	if jlandSheetOpen() {
		return jlandSheetTap(config, mx, my)
	}
	if jlandRT.paused {
		for i := 0; i < len(jlandPauseItems) && i < len(jlandRT.pauseRects); i++ {
			rect := jlandRT.pauseRects[i]
			if rect.W > 0 && pointInRect(mx, my, rect) {
				jlandRT.pauseFocus = i
				jlandPauseActivate(config, i)
				break
			}
		}
		return true
	}
	jlandTap(jlandSceneView(), mx, my)
	return true
}

// jlandSyncPointer records where the pointer is and which buttons are down
// without acting on them.
func jlandSyncPointer() {
	px, py, state := sdl.GetMouseState()
	x, y := physicalToLogical(px, py)
	rt := &jlandRT
	rt.ptrX, rt.ptrY, rt.ptrSeen = x, y, true
	rt.ptrLeft = state&sdl.ButtonLMask() != 0
	rt.ptrRight = state&sdl.ButtonRMask() != 0
	rt.ptrMid = state&sdl.ButtonMMask() != 0
	rt.ptrCaptured = false
}

// jlandTick advances the session one frame: input, physics, camera, chips and
// autosave. paused freezes the world but keeps the input state current, so a
// button held across a pause does not fire as a fresh press afterwards.
func jlandTick(config *Config, view sdl.Rect, paused bool) {
	jlandGuardMain("JukaLand tick", func() { jlandTickMain(config, view, paused) })
}

func jlandTickMain(config *Config, view sdl.Rect, paused bool) {
	jlandAIDrainUI()
	g := jlandSession()
	// The community shared world may replace the world on screen, or bring
	// block edits from other people in it.
	g = jlandCloudApply(g, config)
	// The session may hand back another world (a joiner's first frame, or a
	// resync after an edit the host refused), so the tick uses what it returns.
	g = jlandNetTick(g)
	// A sheet owns the pad and the keys, and the world waits behind it.
	paused = paused || jlandSheetOpen()
	rt := &jlandRT
	now := sdl.GetTicks64()
	dt := 1.0 / 30
	// The first frame after the game was off screen: the click or tap that
	// opened it may still be held, and must not also dig a hole.
	fresh := rt.lastTick == 0 || now-rt.lastTick > 250
	if !fresh && now > rt.lastTick {
		dt = float64(now-rt.lastTick) / 1000
	}
	rt.lastTick = now
	rt.view = view
	rt.tile = jlandTileSize(view)

	var c jlandControls
	var mine, build bool
	switch {
	case paused || jlandInputBlocked():
		// Keep the pointer's button state so a release during the pause is
		// not read as a press when it ends.
		jlandSyncPointer()
		rt.jumpPressed = false
	case fresh:
		jlandSyncPointer()
		c, _, _ = jlandPoll(config, g, dt)
	default:
		c, mine, build = jlandPoll(config, g, dt)
		jlandPointer(config, g, view, now, &mine, &build)
		jlandPadTriggersTick(config, now)
	}
	if rt.jumpPressed {
		c.Jump = true
		rt.jumpPressed = false
	}

	if rt.walking {
		switch diff := rt.walkTargetX - g.P.X; {
		case c.MoveX != 0, paused:
			rt.walking = false
		case math.Abs(diff) < 0.2:
			rt.walking = false
		default:
			c.MoveX = math.Copysign(1, diff)
			if math.Abs(g.P.X-rt.walkLastX) < 0.01 {
				rt.walkStuck += dt
			} else {
				rt.walkStuck = 0
			}
			rt.walkLastX = g.P.X
			if rt.walkStuck > 0.12 && g.P.OnGround {
				c.Jump = true
			}
			if rt.walkStuck > 1.6 {
				rt.walking = false
			}
		}
	}

	if !paused {
		if !rt.adventureHinted {
			rt.adventureHinted = true
			ShowToast("Adventure: "+jlandAdventureGoal, ToastKindInfo)
		}
		g.advance(dt, c)
		if phase := jlandDayPhase(g.Clock); phase != rt.dayPhase {
			if rt.dayPhase != "" && (phase == "Sunrise" || phase == "Sundown") {
				ShowToast(phase, ToastKindInfo)
			}
			rt.dayPhase = phase
		}
		if g.P.Bounced {
			g.P.Bounced = false
			jlandBurst(int(math.Floor(g.P.X)), int(math.Floor(g.P.Y)), jlandBounce)
			jlandPlaySfx(bootSfxPlace)
		}
		jlandStepParticles(dt)
		jlandStepMobs(g, dt, now)
		if mine {
			if rt.mineNext == 0 || now >= rt.mineNext {
				jlandMine(rt.mineNext != 0)
				rt.mineNext = now + 170
			}
		} else {
			rt.mineNext = 0
		}
		if build {
			if rt.buildNext == 0 || now >= rt.buildNext {
				jlandBuild(rt.buildNext != 0)
				rt.buildNext = now + 170
			}
		} else {
			rt.buildNext = 0
		}
	}

	// The camera eases toward the player and stops at the world's edges.
	t := float64(rt.tile)
	viewW, viewH := float64(view.W)/t, float64(view.H)/t
	w := g.World
	cx := g.P.X - viewW/2
	cy := g.P.Y - jlandPlayerH/2 - viewH/2
	if float64(w.W) <= viewW {
		cx = (float64(w.W) - viewW) / 2
	} else {
		cx = math.Max(0, math.Min(cx, float64(w.W)-viewW))
	}
	if float64(w.H)+3 <= viewH {
		cy = (float64(w.H) - viewH) / 2
	} else {
		cy = math.Max(-3, math.Min(cy, float64(w.H)-viewH))
	}
	if !rt.camReady {
		rt.camX, rt.camY, rt.camReady = cx, cy, true
	} else if !paused {
		k := 1 - math.Exp(-dt*9)
		rt.camX += (cx - rt.camX) * k
		rt.camY += (cy - rt.camY) * k
	}

	if g.dirty && now-rt.lastSave > 5000 {
		jlandPersist(config)
	}
	cfg := config
	if cfg == nil {
		cfg = appConfig
	}
	jlandRealtimeTick(g, cfg, now)
	jlandNetSmoothStep(dt)
	if now-rt.lastPlayerSync > 2000 && jlandSupabaseEnabled.Load() {
		jlandCloudSyncSelf(cfg, g)
		rt.lastPlayerSync = now
	}
	if now-rt.lastCloudSync > 4000 && jlandSupabaseEnabled.Load() {
		rt.lastCloudSync = now
		jlandCloudSyncTick(g)
	}
	if !jlandSupabaseEnabled.Load() && now-rt.lastConnectTry > 15000 {
		rt.lastConnectTry = now
		jlandSupabaseConnect()
	}
}

// jlandPlaySfx is where the world's own feedback goes — digging, building and
// an ore find — through the sound device the interface uses (sound.go), so it
// follows the interface-sounds switch, the volume and Quiet Mode. It is a
// variable so the tests can listen instead of the speaker. No haptic: a dig
// repeats every sixth of a second, and a buzzing handheld is not the point.
var jlandPlaySfx = func(kind bootSfxKind) { bootSfxPlay(kind) }

// jlandMine breaks the aimed cell. A repeat (a held button) stays silent when
// it fails, so holding against bedrock is not a buzz.
func jlandMine(repeat bool) {
	g := jlandRT.game
	if g == nil {
		return
	}
	tx, ty := g.target()
	was, res := g.breakAt(tx, ty)
	if res == jlandOK {
		g.recordChange(tx, ty, was, jlandAir)
		jlandBurst(tx, ty, was)
		if was == jlandTNT {
			// The blast sends the charge and its hole as one batch.
			jlandBlast(g, tx, ty)
		} else {
			jlandNetLocalEdit(tx, ty, jlandAir)
		}
		if was == jlandChest {
			dungeon, sky := false, false
			for dy := -3; dy <= 3; dy++ {
				for dx := -3; dx <= 3; dx++ {
					switch g.World.at(tx+dx, ty+dy) {
					case jlandDungeonBrick:
						dungeon = true
					case jlandCloud:
						sky = true
					}
				}
			}
			if dungeon {
				ShowToast("Dungeon treasure! Diamond found", ToastKindSuccess)
				g.Stats.Ores[3]++
				jlandBurst(tx, ty, jlandDiamond)
			} else if sky {
				ShowToast("Sky treasure! Diamond found", ToastKindSuccess)
				g.Stats.Ores[3]++
				jlandBurst(tx, ty, jlandDiamond)
			} else {
				ShowToast("Treasure! Chest opened", ToastKindSuccess)
				jlandBurst(tx, ty, jlandGold)
			}
			if g.Health > 0 && g.Health < jlandMaxHearts {
				g.Health++
			}
		}
		if jlandDef(was).Ore > 0 || was == jlandChest {
			jlandPlaySfx(bootSfxOre)
		} else if was != jlandTNT {
			jlandPlaySfx(bootSfxDig)
		}
		return
	}
	jlandRT.invalidUntil = sdl.GetTicks64() + 250
	if !repeat {
		PlayBackSound()
	}
}

// jlandBlast removes the breakable blocks near a mined TNT block and knocks
// the player when they stand too close. Chests, water, air and bedrock are not
// touched. Every removed cell goes through undo and the session, so the hole
// matches for everyone.
func jlandBlast(g *jlandGame, cx, cy int) {
	if g == nil || g.World == nil {
		return
	}
	w := g.World
	now := sdl.GetTicks64()
	// The charge goes first: the host allows the rest of the hole because of it.
	// One batch, not one per block: a joiner's send queue holds only a few.
	edits := []jlandEdit{{X: cx, Y: cy, Tile: int(jlandAir)}}
	for dy := -2; dy <= 2; dy++ {
		for dx := -2; dx <= 2; dx++ {
			if !jlandInBlast(dx, dy) || (dx == 0 && dy == 0) {
				continue
			}
			x, y := cx+dx, cy+dy
			t := w.at(x, y)
			def := jlandDef(t)
			if !def.Breakable {
				continue
			}
			w.set(x, y, jlandAir)
			g.recordChange(x, y, t, jlandAir)
			jlandSupabaseSaveTile(g.Seed, x, y, jlandAir)
			edits = append(edits, jlandEdit{X: x, Y: y, Tile: int(jlandAir)})
			g.Stats.Mined++
			if def.Ore >= 1 && def.Ore <= len(g.Stats.Ores) {
				g.Stats.Ores[def.Ore-1]++
			}
			jlandBurst(x, y, t)
		}
	}
	jlandNetLocalEdits(edits)
	jlandBurst(cx, cy, jlandTNT)
	g.dirty = true
	px, py := g.P.X, g.P.Y-jlandPlayerH/2
	bx, by := float64(cx)+0.5, float64(cy)+0.5
	if math.Abs(px-bx) < 2.8 && math.Abs(py-by) < 2.8 {
		jlandHurtPlayer(g, &jlandMob{X: bx, Y: by}, now)
	}
	jlandPlaySfx(bootSfxOre)
}

// jlandInBlast reports whether the cell dx,dy from a charge is in its hole.
func jlandInBlast(dx, dy int) bool { return dx*dx+dy*dy <= 5 }

// jlandCycleBrush moves to the next building brush and clears any pending
// first point, so the next Build press starts fresh.
func jlandCycleBrush() {
	g := jlandSession()
	if g == nil {
		return
	}
	g.Brush = jlandNextBrush(g.Brush)
	g.BrushSet = false
	PlayNavSound()
	ShowToast("Build brush: "+jlandBrushName(g.Brush)+" — "+jlandBrushUse(g.Brush), ToastKindInfo)
}

// jlandBuild places the selected block on the aimed cell, or applies the
// current building brush. A line or rectangle uses two non-repeat Build
// presses: the first sets the start, the second fills the shape.
func jlandBuild(repeat bool) {
	g := jlandRT.game
	if g == nil || g.World == nil {
		return
	}
	tx, ty := g.target()
	if g.Brush != jlandBrushSingle {
		if repeat {
			return
		}
		jlandBrushBuild(g, tx, ty)
		return
	}
	before := g.World.at(tx, ty)
	if g.placeAt(tx, ty) == jlandOK {
		g.recordChange(tx, ty, before, g.selected())
		jlandNetLocalEdit(tx, ty, g.selected())
		jlandPlaySfx(bootSfxPlace)
		return
	}
	jlandRT.invalidUntil = sdl.GetTicks64() + 250
	if !repeat {
		PlayBackSound()
	}
}

// jlandBrushBuild handles one press of a line or rectangle brush.
func jlandBrushBuild(g *jlandGame, tx, ty int) {
	if g == nil || g.World == nil {
		return
	}
	w := g.World
	if !w.in(tx, ty) || !g.inBuildReach(tx, ty) {
		jlandRT.invalidUntil = sdl.GetTicks64() + 250
		PlayBackSound()
		return
	}
	if !g.BrushSet {
		g.BrushFromX, g.BrushFromY, g.BrushSet = tx, ty, true
		jlandRT.invalidUntil = 0
		PlayNavSound()
		return
	}
	cells := jlandBrushCells(g.Brush, g.BrushFromX, g.BrushFromY, tx, ty)
	tile := g.selected()
	edits := make([]jlandEdit, 0, len(cells))
	placed, tooFar := 0, 0
	for _, cell := range cells {
		bx, by := cell[0], cell[1]
		if w.in(bx, by) && !g.inBuildReach(bx, by) {
			tooFar++
		}
		before := w.at(bx, by)
		if g.placeAt(bx, by) != jlandOK {
			continue
		}
		g.recordChange(bx, by, before, tile)
		edits = append(edits, jlandEdit{X: bx, Y: by, Tile: int(tile)})
		placed++
	}
	g.BrushSet = false
	if tooFar > 0 {
		ShowToast(pluralizeCount(tooFar, "block", "blocks")+" out of reach", ToastKindInfo)
	}
	if placed == 0 {
		jlandRT.invalidUntil = sdl.GetTicks64() + 250
		PlayBackSound()
		return
	}
	jlandNetLocalEdits(edits)
	jlandRT.invalidUntil = 0
	jlandPlaySfx(bootSfxPlace)
}

// jlandUndo reverses this player's last block edit. Undo works alone and as
// host; a joiner's screen world belongs to the host, so it is refused there.
func jlandUndo() {
	g := jlandSession()
	if g == nil {
		return
	}
	if jlandNet.client != nil {
		ShowToast("Undo is for your own world — leave the session to undo", ToastKindInfo)
		return
	}
	ch, res := g.undoChange()
	switch res {
	case jlandOK:
		jlandNetLocalEdit(ch.X, ch.Y, ch.From)
		jlandSupabaseSaveTile(g.Seed, ch.X, ch.Y, ch.From)
		burst := ch.To
		if jlandDef(burst).Replace {
			burst = ch.From
		}
		jlandBurst(ch.X, ch.Y, burst)
		jlandRT.invalidUntil = 0
		PlayBackSound()
	case jlandInTheWay:
		ShowToast("Move out of the way before undoing that block", ToastKindInfo)
	default:
		ShowToast("Nothing to undo", ToastKindInfo)
	}
}

// jlandRedo applies the last undone edit again. Like undo, it is refused for a
// joiner.
func jlandRedo() {
	g := jlandSession()
	if g == nil {
		return
	}
	if jlandNet.client != nil {
		ShowToast("Redo is for your own world — leave the session to redo", ToastKindInfo)
		return
	}
	ch, res := g.redoChange()
	switch res {
	case jlandOK:
		jlandNetLocalEdit(ch.X, ch.Y, ch.To)
		jlandSupabaseSaveTile(g.Seed, ch.X, ch.Y, ch.To)
		burst := ch.From
		if jlandDef(burst).Replace {
			burst = ch.To
		}
		jlandBurst(ch.X, ch.Y, burst)
		jlandRT.invalidUntil = 0
		PlayActivateSound()
	case jlandOccupied:
		ShowToast("That cell changed since — redo is not possible", ToastKindInfo)
	case jlandInTheWay:
		ShowToast("Move out of the way before redoing that block", ToastKindInfo)
	default:
		ShowToast("Nothing to redo", ToastKindInfo)
	}
}

// jlandPickAimedBlock copies the aimed block into the selected hotbar slot
// (the pipette): the block under the cursor, if it is a block a player may
// build with and is in reach.
func jlandPickAimedBlock() bool {
	g := jlandSession()
	if g == nil || g.World == nil {
		return false
	}
	tx, ty := g.target()
	t := g.World.at(tx, ty)
	if !g.inReach(tx, ty) {
		ShowToast("Aim at a block in reach to pick it", ToastKindInfo)
		PlayBackSound()
		return false
	}
	if !jlandValidBlock(t) {
		ShowToast("That is not a block you can build with", ToastKindInfo)
		PlayBackSound()
		return false
	}
	if !g.setHotbarBlock(g.Slot, t) {
		return false
	}
	jlandRT.slotShownAt = sdl.GetTicks64()
	PlayActivateSound()
	ShowToast(fmt.Sprintf("Slot %d: %s", g.Slot+1, jlandDef(t).Name), ToastKindSuccess)
	return true
}

// jlandSwitchDayNight moves the world's clock to the next night (if it is day)
// or the next morning (if it is night), so the lamps and the sun can be seen
// without waiting out a whole ten-minute day.
func jlandSwitchDayNight() {
	g := jlandSession()
	if g == nil {
		return
	}
	g.Clock = jlandShiftDayNight(g.Clock)
	g.dirty = true
	PlayActivateSound()
	jlandRT.dayPhase = jlandDayPhase(g.Clock)
	if jlandRT.dayPhase == "Sunrise" {
		ShowToast("Morning comes", ToastKindInfo)
	} else {
		ShowToast("Night falls", ToastKindInfo)
	}
}

// jlandReturnToSpawn puts the player back at the world's spawn point.
func jlandReturnToSpawn() {
	g := jlandSession()
	if g == nil || g.World == nil {
		return
	}
	g.respawn()
	jlandRT.walking = false
	jlandRT.camReady = false
	PlayActivateSound()
	ShowToast("Back at the spawn point", ToastKindSuccess)
}

// jlandSelectSlot picks a hotbar slot and shows the block's name.
func jlandSelectSlot(i int) {
	g := jlandSession()
	if i < 0 || i >= len(jlandHotbar) || i == g.Slot {
		jlandRT.slotShownAt = sdl.GetTicks64()
		return
	}
	g.Slot = i
	g.dirty = true
	jlandRT.slotShownAt = sdl.GetTicks64()
	PlayNavSound()
}

// jlandStepSlot steps the hotbar.
func jlandStepSlot(delta int) {
	g := jlandSession()
	g.cycleSlot(delta)
	g.dirty = true
	jlandRT.slotShownAt = sdl.GetTicks64()
	PlayNavSound()
}

// jlandTurn faces the player one way (walking is polled; a tap only turns).
func jlandTurn(dir int) {
	g := jlandSession()
	g.P.Facing = dir
	jlandRT.walking = false
}

const (
	// jlandChatKeyHold is how long the chat key is held before it hides or
	// shows the feed instead of opening the chat box: long enough that a press
	// meant as a tap cannot hide the chat, short enough to feel like a hold.
	jlandChatKeyHold = 450
	// jlandTriggerDown is where a trigger counts as pulled. Triggers are axes
	// on these pads, not buttons, so L2 and R2 are read as values.
	jlandTriggerDown = 12000
)

// jlandPadTriggersTick reads L2 (chat) and R2 (session) from the pad.
// They are polled, not taken from events: a trigger is an axis, and polling
// sees a release even when the chat box or keyboard that a tap opened would
// now swallow the event. L2: a tap opens the full chat box, a hold hides or
// shows the always-on feed. R2 opens the session sheet once per pull.
func jlandPadTriggersTick(config *Config, now uint64) {
	rt := &jlandRT
	pad := gameController
	if pad == nil {
		rt.l2Down, rt.r2Down = 0, false
		return
	}
	l2 := pad.Axis(sdl.GameControllerAxis(sdl.CONTROLLER_AXIS_TRIGGERLEFT)) > jlandTriggerDown
	r2 := pad.Axis(sdl.GameControllerAxis(sdl.CONTROLLER_AXIS_TRIGGERRIGHT)) > jlandTriggerDown

	if r2 && !rt.r2Down {
		// R2, not R3: the handhelds have no stick click, and a hint naming a
		// button that is not there is worse than no hint (Juka, 2026-12-05).
		jlandOpenSessionSheet()
	}
	rt.r2Down = r2

	jlandChatTriggerTick(l2, now)
}

// jlandChatTriggerTick is L2's tap/hold state machine, split from the pad
// read above so a test can drive a tap and a hold without a controller: a
// tap (released inside jlandChatKeyHold) opens the full chat box — in or out
// of a session — and a hold shows or hides the always-on feed. The decision is
// made on release, not on the press, because the chat box or keyboard a tap
// opens would swallow the release event.
func jlandChatTriggerTick(l2 bool, now uint64) {
	rt := &jlandRT
	switch {
	case l2 && rt.l2Down == 0:
		rt.l2Down = now
	case l2:
		// Still held: the hold is decided on release.
	case rt.l2Down != 0:
		held := now - rt.l2Down
		rt.l2Down = 0
		if held >= jlandChatKeyHold {
			jlandToggleChatFeed()
		} else {
			jlandQuickChat()
		}
	}
}

// jlandHandlePad answers a pad press. B (and Select) and Start are left to the
// screen that forwarded the press: the JukaLand screen leaves or pauses, the
// browser goes back to its offline card.
func jlandHandlePad(config *Config, e *sdl.ControllerButtonEvent) jlandOutcome {
	out := jlandHandled
	jlandGuardMain("JukaLand pad button", func() { out = jlandHandlePadMain(config, e) })
	return out
}

func jlandHandlePadMain(config *Config, e *sdl.ControllerButtonEvent) jlandOutcome {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return jlandIgnored
	}
	rt := &jlandRT
	rt.keyboard = false
	if jlandSheetOpen() {
		return jlandSheetPad(config, e)
	}
	g := jlandSession()
	now := sdl.GetTicks64()
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		return jlandWantsBack
	case sdl.CONTROLLER_BUTTON_START:
		return jlandWantsPause
	case sdl.CONTROLLER_BUTTON_A:
		rt.jumpPressed = true
	case sdl.CONTROLLER_BUTTON_Y:
		jlandMine(false)
		rt.mineNext = now + 300
	case sdl.CONTROLLER_BUTTON_X:
		jlandBuild(false)
		rt.buildNext = now + 300
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		jlandStepSlot(-1)
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		jlandStepSlot(1)
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		g.stepAim(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		g.stepAim(1)
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		jlandTurn(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		jlandTurn(1)
	case sdl.CONTROLLER_BUTTON_LEFTSTICK:
		g.AimMode = jlandAimArc
		g.Aim = jlandArcDefault
	case sdl.CONTROLLER_BUTTON_RIGHTSTICK:
		jlandOpenBlockSheet()
	}
	return jlandHandled
}

// jlandHandleKey answers a key press. Esc / Backspace / B ask to leave and P
// asks to pause, as on the pad.
func jlandHandleKey(config *Config, e *sdl.KeyboardEvent) jlandOutcome {
	out := jlandHandled
	jlandGuardMain("JukaLand key", func() { out = jlandHandleKeyMain(config, e) })
	return out
}

func jlandHandleKeyMain(config *Config, e *sdl.KeyboardEvent) jlandOutcome {
	if e == nil || e.Type != sdl.KEYDOWN {
		return jlandIgnored
	}
	rt := &jlandRT
	rt.keyboard = true
	if jlandSheetOpen() {
		return jlandSheetKey(config, e)
	}
	g := jlandSession()
	now := sdl.GetTicks64()
	sym := e.Keysym.Sym
	switch {
	case sym == sdl.K_ESCAPE || sym == sdl.K_BACKSPACE || sym == sdl.K_b:
		return jlandWantsBack
	case sym == sdl.K_p:
		return jlandWantsPause
	case sym == sdl.K_SPACE || sym == sdl.K_w:
		if e.Repeat == 0 {
			rt.jumpPressed = true
		}
	case sym == sdl.K_UP:
		g.stepAim(-1)
	case sym == sdl.K_DOWN:
		g.stepAim(1)
	case sym == sdl.K_LEFT || sym == sdl.K_a:
		jlandTurn(-1)
	case sym == sdl.K_RIGHT || sym == sdl.K_d:
		jlandTurn(1)
	case sym == sdl.K_f:
		if e.Repeat == 0 {
			jlandMine(false)
			rt.mineNext = now + 300
		}
	case sym == sdl.K_e:
		if e.Repeat == 0 {
			jlandBuild(false)
			rt.buildNext = now + 300
		}
	case (e.Keysym.Mod&(sdl.KMOD_CTRL|sdl.KMOD_GUI)) != 0 && sym == sdl.K_z:
		if (e.Keysym.Mod & sdl.KMOD_SHIFT) != 0 {
			jlandRedo()
		} else {
			jlandUndo()
		}
	case (e.Keysym.Mod&(sdl.KMOD_CTRL|sdl.KMOD_GUI)) != 0 && sym == sdl.K_y:
		jlandRedo()
	case sym == sdl.K_q:
		jlandOpenBlockSheet()
	case sym == sdl.K_g:
		jlandPickAimedBlock()
	case sym == sdl.K_v:
		jlandCycleBrush()
	case sym == sdl.K_n:
		jlandSwitchDayNight()
	case sym == sdl.K_z || sym == sdl.K_LEFTBRACKET:
		jlandStepSlot(-1)
	case sym == sdl.K_c || sym == sdl.K_RIGHTBRACKET:
		jlandStepSlot(1)
	case sym == sdl.K_TAB:
		rt.buildMode = !rt.buildMode
		rt.ptrMovedAt = now
		PlayNavSound()
	case sym == sdl.K_0:
		jlandSelectSlot(9)
	case sym >= sdl.K_1 && sym <= sdl.K_9:
		jlandSelectSlot(int(sym - sdl.K_1))
	case sym == sdl.K_t:
		jlandQuickChat()
	case sym == sdl.K_h:
		jlandToggleChatFeed()
	case sym == sdl.K_m:
		jlandOpenSessionSheet()
	}
	return jlandHandled
}

// jlandPadHints / jlandKeyHints are the controls the footer names, in the
// order they are dropped from the end when the footer runs out of room.
var (
	jlandPadHints = []FooterHint{
		{Button: "D-Pad", Label: "Move"}, {Button: "A", Label: "Jump"}, {Button: "Y", Label: "Mine"},
		{Button: "X", Label: "Build"}, {Button: "L1/R1", Label: "Block"}, {Button: "B", Label: "Back"},
		// Blocks has no hint: it is a stick click, which the handhelds lack
		// (Start → Blocks… opens it there).
		{Button: "Up/Down", Label: "Aim"}, {Button: "Start", Label: "Pause"}, {Button: "L2", Label: "Discord chat"},
		{Button: "Hold L2", Label: "Hide chat"}, {Button: "R2", Label: "Session"},
	}
	jlandKeyHints = []FooterHint{
		{Button: "A/D", Label: "Move"}, {Button: "Space", Label: "Jump"}, {Button: "F", Label: "Mine"},
		{Button: "E", Label: "Build"}, {Button: "1-0", Label: "Block"}, {Button: "Esc", Label: "Back"},
		{Button: "Q", Label: "Blocks"}, {Button: "G", Label: "Pick block"}, {Button: "Ctrl+Z", Label: "Undo"},
		{Button: "Up/Down", Label: "Aim"}, {Button: "P", Label: "Pause"}, {Button: "T", Label: "Discord chat"},
		{Button: "H", Label: "Hide chat"}, {Button: "M", Label: "Session"},
	}
	jlandPauseHints = []FooterHint{
		{Button: "D-Pad", Label: "Choose"}, {Button: "A", Label: "Select"}, {Button: "B", Label: "Resume"},
	}
	jlandSheetHints = []FooterHint{
		{Button: "D-Pad", Label: "Choose"}, {Button: "A", Label: "Select"}, {Button: "B", Label: "Close"},
	}
)

// jlandSceneHints are the JukaLand screen's footer hints for the input in use,
// as a copy the footer may trim.
func jlandSceneHints() (hints []FooterHint) {
	jlandGuardMain("JukaLand footer hints", func() { hints = jlandSceneHintsMain() })
	return hints
}

func jlandSceneHintsMain() []FooterHint {
	hints := jlandPadHints
	switch {
	case jlandSheetOpen():
		hints = jlandSheetHints
	case jlandRT.paused:
		hints = jlandPauseHints
	case jlandRT.keyboard:
		hints = jlandKeyHints
	}
	return append([]FooterHint(nil), hints...)
}
