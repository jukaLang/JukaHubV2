package main

// machines_fun.go — the playful layer on top of the Machines sandbox: a
// basketball hoop that scores bodies passing through it (with confetti,
// floating text, sound and haptics), and a shelf of curated scenes that load
// with one press: Domino Run, Newton's Cradle, Seesaw, Catapult, Basketball,
// Pyramid, Bridge, Arch and Tower.

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	machinesHoopRimHalf  = 52.0
	machinesHoopNetH     = 34.0
	machinesMaxConfetti  = 140
	machinesMaxFloats    = 12
	machinesHighScoreKey = "machinesHighScore"
)

var (
	machinesHoopEnabled     = true
	machinesHoopFlash       float64
	machinesScore           int
	machinesHighScore       int
	machinesCombo           int
	machinesLastScoreMS     uint64
	machinesHighScoreDirty  bool
	machinesHighScoreSaveMS uint64
	machinesHighScoreConfig *Config
	machinesConfetti        []machinesConfettiPiece
	machinesFloats          []machinesFloatText
	machinesFunSceneIndex   = -1
	machinesPlaySfx         = func(kind bootSfxKind) {
		if audioAvailable {
			bootSfxPlay(kind)
		}
	}
)

// --- Hoop & scoring ---

// machinesHoopPos is the rim's centre on the board. It sits on the right side,
// below the HUD lines and clear of the action bar and footer.
func machinesHoopPos() (float64, float64) {
	if screenWidth <= 0 || screenHeight <= 0 {
		return 0, 0
	}
	ground := machinesGround()
	rim := machinesHoopRimHalf
	minX := rim + 26
	maxX := float64(screenWidth) - rim - 26
	if maxX < minX {
		maxX = minX
	}
	x := float64(screenWidth) - 190
	if x > maxX {
		x = maxX
	}
	if x < minX {
		x = minX
	}
	minY := float64(headerBarHeight()) + 118
	maxY := ground - 112
	if maxY < minY {
		maxY = minY
	}
	y := float64(headerBarHeight()) + 190
	if y > maxY {
		y = maxY
	}
	if y < minY {
		y = minY
	}
	return x, y
}

func machinesOnOff(v bool) string {
	if v {
		return "On"
	}
	return "Off"
}

func machinesToggleHoop() {
	machinesHoopEnabled = !machinesHoopEnabled
	if !machinesHoopEnabled {
		machinesHoopFlash = 0
	}
	ShowToast("Basketball hoop: "+machinesOnOff(machinesHoopEnabled), ToastKindInfo)
	playHaptic(hapticTogglePulse)
}

func machinesLoadHighScore(config *Config) {
	if config == nil || config.Variables.Custom == nil {
		return
	}
	raw, ok := customString(config.Variables.Custom, machinesHighScoreKey)
	if !ok {
		return
	}
	if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && n > machinesHighScore && n < 1000000 {
		machinesHighScore = n
	}
}

func machinesSaveHighScore(config *Config) {
	if config == nil {
		return
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	config.Variables.Custom[machinesHighScoreKey] = strconv.Itoa(machinesHighScore)
	saveConfigAsync(config)
}

// machinesFlushHighScore writes a pending best score to the config. The update
// loop throttles these writes so a streak of baskets does not hit the SD card
// on every shot; clearing the board or loading a scene flushes immediately.
func machinesFlushHighScore(config *Config) {
	if !machinesHighScoreDirty {
		return
	}
	if config == nil {
		config = appConfig
	}
	if config == nil {
		return
	}
	machinesHighScoreDirty = false
	machinesHighScoreSaveMS = sdl.GetTicks64()
	machinesSaveHighScore(config)
}

func machinesFlushHighScoreThrottled(config *Config) {
	if !machinesHighScoreDirty || config == nil {
		return
	}
	now := sdl.GetTicks64()
	if machinesHighScoreSaveMS != 0 && now >= machinesHighScoreSaveMS && now-machinesHighScoreSaveMS < 2000 {
		return
	}
	machinesFlushHighScore(config)
}

// machinesCheckHoopScores counts bodies that crossed the rim downwards during
// the last frame. It compares the frame's recorded centres with the current
// ones, so a body that is carried by the pointer (held) or pinned cannot score
// and a single pass scores once.
func machinesCheckHoopScores() {
	if !machinesHoopEnabled || len(machinesBodies) == 0 || len(machinesPrevPos) != len(machinesBodies)*2 {
		return
	}
	hoopX, hoopY := machinesHoopPos()
	for i := range machinesBodies {
		b := &machinesBodies[i]
		if b.pinned || b.held || b.age < 24 {
			continue
		}
		prevX, prevY := machinesPrevPos[2*i], machinesPrevPos[2*i+1]
		cx, cy := b.center()
		if !(prevY < hoopY && cy >= hoopY) || b.vy <= 0 {
			continue
		}
		t := (hoopY - prevY) / (cy - prevY)
		crossX := prevX + (cx-prevX)*t
		if math.Abs(crossX-hoopX) > machinesHoopRimHalf {
			continue
		}
		machinesOnHoopScore(cx, cy)
	}
}

func machinesOnHoopScore(cx, cy float64) {
	now := sdl.GetTicks64()
	if machinesLastScoreMS != 0 && now >= machinesLastScoreMS && now-machinesLastScoreMS <= 4000 {
		machinesCombo++
	} else {
		machinesCombo = 1
	}
	machinesLastScoreMS = now
	points := 1
	if machinesCombo > 1 {
		points = machinesCombo
		if points > 5 {
			points = 5
		}
	}
	machinesScore += points
	if machinesScore > machinesHighScore {
		machinesHighScore = machinesScore
		machinesHighScoreDirty = true
	}
	machinesHoopFlash = 1
	hx, hy := machinesHoopPos()
	text := ""
	if machinesCombo > 1 {
		text = fmt.Sprintf("+%d Combo x%d!", points, machinesCombo)
	} else {
		phrases := []string{"+1", "Swish!", "Bucket!", "Nothing but net!", "Nice shot!"}
		text = phrases[(machinesScore-1)%len(phrases)]
	}
	machinesAddFloatText(hx, hy-16, text, ColorWarning)
	machinesBurstConfetti(hx, hy, 24)
	machinesAddSparks(hx, hy, 6, 0, -1)
	playHaptic(hapticSuccessPulse)
	machinesPlaySfx(bootSfxSuccess)
	machinesMoving = true
}

// --- Confetti and floating score text ---

type machinesConfettiPiece struct {
	x, y, vx, vy float64
	rot, vr      float64
	life         float64
	color        sdl.Color
}

type machinesFloatText struct {
	x, y, vy  float64
	text      string
	age, life float64
	color     sdl.Color
}

// machinesFunRand is a tiny deterministic hash in [0,1), so confetti looks
// scattered without pulling in math/rand or making tests flaky.
func machinesFunRand(seed int) float64 {
	x := math.Sin(float64(seed)*12.9898+78.233) * 43758.5453
	return x - math.Floor(x)
}

func machinesConfettiColor(i int) sdl.Color {
	palette := []sdl.Color{
		machinesColorAt(0), machinesColorAt(1), machinesColorAt(2),
		machinesColorAt(3), machinesColorAt(4), ColorWarning,
	}
	if i < 0 {
		i = -i
	}
	return palette[i%len(palette)]
}

func machinesBurstConfetti(x, y float64, n int) {
	for i := 0; i < n && len(machinesConfetti) < machinesMaxConfetti; i++ {
		seed := len(machinesConfetti)*7 + i*13 + machinesScore*29
		angle := -math.Pi/2 + (machinesFunRand(seed)-0.5)*2.6
		speed := 120 + machinesFunRand(seed+1)*280
		machinesConfetti = append(machinesConfetti, machinesConfettiPiece{
			x:     x + (machinesFunRand(seed+2)-0.5)*22,
			y:     y + (machinesFunRand(seed+3)-0.5)*10,
			vx:    math.Cos(angle) * speed,
			vy:    math.Sin(angle) * speed,
			rot:   machinesFunRand(seed+4) * math.Pi * 2,
			vr:    (machinesFunRand(seed+5) - 0.5) * 14,
			life:  0.9 + machinesFunRand(seed+6)*0.5,
			color: machinesConfettiColor(len(machinesConfetti) + i),
		})
	}
}

func machinesAddFloatText(x, y float64, text string, color sdl.Color) {
	if len(machinesFloats) >= machinesMaxFloats {
		machinesFloats = machinesFloats[1:]
	}
	machinesFloats = append(machinesFloats, machinesFloatText{
		x: x, y: y, vy: -42, text: text, life: 0.95, color: color,
	})
}

// machinesAdvanceFunEffects ages the hoop flash, confetti and score text. It is
// called from machinesAdvanceEffects on wall-clock time, so the celebration
// stays brief even in slow motion.
func machinesAdvanceFunEffects(dt float64) {
	if dt <= 0 {
		return
	}
	if machinesHoopFlash > 0 {
		machinesHoopFlash -= dt * 1.6
		if machinesHoopFlash < 0 {
			machinesHoopFlash = 0
		}
	}
	if len(machinesConfetti) > 0 {
		kept := machinesConfetti[:0]
		for _, p := range machinesConfetti {
			p.life -= dt
			if p.life <= 0 {
				continue
			}
			p.vy += 430 * dt
			p.vx *= math.Max(0, 1-1.8*dt)
			p.vy *= math.Max(0, 1-0.5*dt)
			p.x += p.vx * dt
			p.y += p.vy * dt
			p.rot += p.vr * dt
			kept = append(kept, p)
		}
		machinesConfetti = kept
	}
	if len(machinesFloats) > 0 {
		kept := machinesFloats[:0]
		for _, f := range machinesFloats {
			f.age += dt
			if f.age >= f.life {
				continue
			}
			f.y += f.vy * dt
			kept = append(kept, f)
		}
		machinesFloats = kept
	}
}

func machinesDrawHoop(r *sdl.Renderer) {
	if r == nil || !machinesHoopEnabled || screenWidth <= 0 || screenHeight <= 0 {
		return
	}
	hx, hy := machinesHoopPos()
	rim := machinesHoopRimHalf
	flash := math.Max(0, math.Min(1, machinesHoopFlash))

	// Backboard and its support arm.
	board := machinesBlendColor(ColorTextSecondary(), ColorBackground, 0.35)
	if flash > 0 {
		board = machinesBlendColor(board, ColorWarning, flash*0.55)
	}
	r.SetDrawColor(board.R, board.G, board.B, 255)
	bbX := int32(hx + rim + 10)
	bbTop := int32(hy - 66)
	r.FillRect(&sdl.Rect{X: bbX, Y: bbTop, W: 7, H: 88})
	r.DrawLine(bbX, int32(hy), int32(hx+rim), int32(hy))

	// Rim: three stacked lines for weight, with small end caps.
	rimInk := machinesBlendColor(ColorWarning, ColorBackground, 0.05)
	if flash > 0 {
		rimInk = machinesBlendColor(ColorWarning, sdl.Color{R: 255, G: 255, B: 255, A: 255}, 1-flash)
	}
	r.SetDrawColor(rimInk.R, rimInk.G, rimInk.B, 255)
	y := int32(hy)
	x1, x2 := int32(hx-rim), int32(hx+rim)
	r.DrawLine(x1, y, x2, y)
	r.DrawLine(x1, y+1, x2, y+1)
	r.DrawLine(x1, y+2, x2, y+2)
	r.DrawLine(x1, y, x1, y+4)
	r.DrawLine(x2, y, x2, y+4)

	// Net: a zigzag mesh narrowing toward the bottom.
	netInk := machinesBlendColor(ColorTextSecondary(), ColorBackground, 0.42)
	if flash > 0 {
		netInk = machinesBlendColor(netInk, ColorWarning, flash*0.75)
	}
	r.SetDrawColor(netInk.R, netInk.G, netInk.B, 255)
	topY := hy + 3
	botY := hy + machinesHoopNetH
	leftTop, rightTop := hx-rim+2, hx+rim-2
	leftBot, rightBot := hx-rim*0.52, hx+rim*0.52
	const strands = 7
	for i := 0; i < strands; i++ {
		t := float64(i) / float64(strands-1)
		tx := leftTop + (rightTop-leftTop)*t
		r.DrawLine(int32(tx), int32(topY), int32(leftBot+(rightBot-leftBot)*(1-t)), int32(botY))
		r.DrawLine(int32(tx), int32(topY), int32(leftBot+(rightBot-leftBot)*t), int32(botY))
	}
	r.DrawLine(int32(leftBot), int32(botY), int32(rightBot), int32(botY))

	// A soft expanding ring on a score.
	if flash > 0 {
		glow := machinesBlendColor(ColorWarning, ColorBackground, 1-flash*0.7)
		r.SetDrawColor(glow.R, glow.G, glow.B, 255)
		rad := int32(rim + 6 + (1-flash)*22)
		machinesDrawCircle(r, int32(hx), int32(hy), rad)
	}
}

func machinesDrawConfetti(r *sdl.Renderer) {
	if r == nil || len(machinesConfetti) == 0 {
		return
	}
	for _, p := range machinesConfetti {
		c := p.color
		if p.life < 0.3 {
			c = machinesBlendColor(c, ColorBackground, 1-p.life/0.3)
		}
		r.SetDrawColor(c.R, c.G, c.B, 255)
		cos, sin := math.Cos(p.rot), math.Sin(p.rot)
		const half = 5.0
		// A short thick strip: two parallel strokes across the piece's angle.
		px, py := -sin*2.0, cos*2.0
		x0, y0 := int32(p.x-cos*half), int32(p.y-sin*half)
		x1, y1 := int32(p.x+cos*half), int32(p.y+sin*half)
		r.DrawLine(x0, y0, x1, y1)
		r.DrawLine(x0+int32(px), y0+int32(py), x1+int32(px), y1+int32(py))
	}
}

func machinesDrawFloatTexts(r *sdl.Renderer, config *Config) {
	if r == nil || len(machinesFloats) == 0 {
		return
	}
	font, _ := getCachedFont(config, "small")
	if font == nil {
		return
	}
	for _, f := range machinesFloats {
		t := f.age / f.life
		c := machinesBlendColor(f.color, ColorBackground, t)
		tw, _ := measureText(font, f.text)
		renderText(r, config, font, f.text, c, int32(f.x)-int32(tw)/2, int32(f.y)-int32(font.Height()))
	}
}

// --- Curated fun scenes ---

type machinesFunSceneDef struct {
	name   string
	short  string
	preset int // physics preset applied on load; -1 keeps the current tuning
	hoop   int // 1 turns the hoop on, 0 off, -1 leaves it as it is
	build  func() ([]machinesBody, []machinesJoint)
}

var machinesFunScenes []machinesFunSceneDef

func init() {
	machinesFunScenes = []machinesFunSceneDef{
		{name: "Domino Run", short: "Domino", preset: 0, hoop: -1, build: machinesBuildDominoRun},
		{name: "Newton's Cradle", short: "Cradle", preset: 0, hoop: -1, build: machinesBuildCradle},
		{name: "Seesaw", short: "Seesaw", preset: 0, hoop: -1, build: machinesBuildSeesaw},
		{name: "Catapult", short: "Catapult", preset: 0, hoop: -1, build: machinesBuildCatapult},
		{name: "Basketball", short: "Hoops", preset: 0, hoop: 1, build: machinesBuildBasketball},
		{name: "Pyramid", short: "Pyramid", preset: 0, hoop: -1, build: machinesBuildPyramid},
		{name: "Bridge", short: "Bridge", preset: 0, hoop: -1, build: machinesBuildBridge},
		{name: "Arch", short: "Arch", preset: 0, hoop: -1, build: machinesBuildArch},
		{name: "Tower", short: "Tower", preset: 0, hoop: -1, build: machinesBuildTower},
	}
}

// machinesFunSceneBounds returns the floor line and the highest y a scene
// should use, keeping clear of the header and the HUD plate.
func machinesFunSceneBounds() (ground, top float64) {
	ground = machinesGround()
	top = float64(headerBarHeight()) + 110
	if top > ground-120 {
		top = ground - 120
	}
	if top < 60 {
		top = 60
	}
	return ground, top
}

func machinesFunSceneName() string {
	if machinesFunSceneIndex >= 0 && machinesFunSceneIndex < len(machinesFunScenes) {
		return machinesFunScenes[machinesFunSceneIndex].name
	}
	return "Next scene"
}

func machinesFunSceneShort() string {
	if machinesFunSceneIndex >= 0 && machinesFunSceneIndex < len(machinesFunScenes) {
		return machinesFunScenes[machinesFunSceneIndex].short
	}
	return "Scenes"
}

func machinesNextFunSceneName() string {
	if len(machinesFunScenes) == 0 {
		return ""
	}
	next := (machinesFunSceneIndex + 1) % len(machinesFunScenes)
	return machinesFunScenes[next].name
}

func machinesNextFunScene() {
	machinesLoadFunScene(machinesFunSceneIndex + 1)
}

// machinesLoadFunScene replaces the board with the scene at index (wrapping
// around), resets the run's score, and leaves the previous board on the undo
// stack so Z brings it back.
func machinesLoadFunScene(index int) {
	n := len(machinesFunScenes)
	if n == 0 {
		return
	}
	index = ((index % n) + n) % n
	scene := machinesFunScenes[index]
	machinesFlushHighScore(nil)
	machinesPushUndo()
	machinesFunSceneIndex = index
	machinesBodies = nil
	machinesJoints = nil
	machinesSelected = 0
	machinesDragIndex = -1
	machinesMouseLeft = false
	machinesMouseRight = false
	machinesHeldMove = false
	machinesHeldRotate = false
	machinesWaves = nil
	machinesSparks = nil
	machinesConfetti = nil
	machinesFloats = nil
	machinesHoopFlash = 0
	machinesScore = 0
	machinesCombo = 0
	machinesLastScoreMS = 0
	if scene.preset >= 0 {
		machinesApplyPreset(scene.preset)
	}
	if scene.hoop == 1 {
		machinesHoopEnabled = true
	} else if scene.hoop == 0 {
		machinesHoopEnabled = false
	}
	bodies, joints := scene.build()
	machinesBodies = bodies
	machinesJoints = joints
	if len(machinesBodies) > 0 {
		machinesSelected = 0
	}
	machinesPaused = false
	machinesFitAllInBounds(machinesGround())
	machinesLastTick = 0
	machinesAccumMS = 0
	machinesEffectsTick = 0
	machinesMoving = len(machinesBodies) > 0
	ShowToast("Scene: "+scene.name, ToastKindInfo)
	machinesPlaySfx(bootSfxActivate)
}

func machinesBuildDominoRun() ([]machinesBody, []machinesJoint) {
	ground, _ := machinesFunSceneBounds()
	w, h := 16.0, 54.0
	gap := 20.0
	const count = 12
	span := float64(count)*w + float64(count-1)*gap
	if max := float64(screenWidth) - 80; span > max && max > 0 {
		scale := max / span
		w = math.Max(8, w*scale)
		h = math.Max(32, h*scale)
		gap = math.Max(8, gap*scale)
		span = float64(count)*w + float64(count-1)*gap
	}
	startX := (float64(screenWidth) - span) / 2
	if startX < 20 {
		startX = 20
	}
	bodies := make([]machinesBody, 0, count+1)
	for i := 0; i < count; i++ {
		cx := startX + float64(i)*(w+gap) + w/2
		bodies = append(bodies, machinesBody{
			x: cx - w/2, y: ground - h, w: w, h: h, box: true, color: machinesColorAt(i),
		})
	}
	// A ball dropping onto the first tile's top edge starts the chain.
	r := 16.0
	firstX := startX + w/2
	bodies = append(bodies, machinesBody{
		x: firstX + w*0.35, y: ground - h - 78 - r, r: r, box: false, vx: 0.6,
		color: machinesColorAt(count),
	})
	return bodies, nil
}

func machinesBuildCradle() ([]machinesBody, []machinesJoint) {
	ground, top := machinesFunSceneBounds()
	r := 18.0
	const count = 5
	spacing := 2*r + 0.5
	totalW := float64(count-1) * spacing
	centerX := float64(screenWidth) / 2
	startX := centerX - totalW/2
	anchorY := top + 8
	ropeLen := math.Min(250, ground-anchorY-120)
	if ropeLen < 80 {
		ropeLen = 80
	}
	ballY := anchorY + ropeLen
	if ballY > ground-r-40 {
		ballY = ground - r - 40
		ropeLen = math.Max(60, ballY-anchorY)
	}
	bodies := make([]machinesBody, 0, count*2)
	joints := make([]machinesJoint, 0, count)
	for i := 0; i < count; i++ {
		bx := startX + float64(i)*spacing
		bodies = append(bodies, machinesBody{
			x: bx - 5, y: anchorY - 5, w: 10, h: 10, box: true, pinned: true,
			color: machinesBlendColor(machinesColorAt(0), ColorBackground, 0.35),
		})
	}
	for i := 0; i < count; i++ {
		bx := startX + float64(i)*spacing
		ball := machinesBody{x: bx, y: ballY, r: r, box: false, color: machinesColorAt(i + 1)}
		if i == 0 {
			// Pull the end ball out along its arc so it swings into the row.
			angle := 0.72
			if minX := bx - (r + 12); minX < 0 {
				angle = 0
			}
			bx2 := bx - ropeLen*math.Sin(angle)
			by2 := anchorY + ropeLen*math.Cos(angle)
			if bx2 < r+12 && ropeLen > 0 {
				s := math.Max(-1, math.Min(1, (bx-(r+12))/ropeLen))
				angle = math.Asin(s)
				bx2 = bx - ropeLen*math.Sin(angle)
				by2 = anchorY + ropeLen*math.Cos(angle)
			}
			ball.x, ball.y = bx2, by2
		}
		bodies = append(bodies, ball)
	}
	for i := 0; i < count; i++ {
		joints = append(joints, machinesJoint{a: i, b: count + i, rest: ropeLen, rope: true})
	}
	return bodies, joints
}

func machinesBuildSeesaw() ([]machinesBody, []machinesJoint) {
	ground, _ := machinesFunSceneBounds()
	cx := float64(screenWidth) / 2
	const fulcrumW, fulcrumH = 36.0, 36.0
	plankW := math.Min(360, float64(screenWidth)-100)
	if plankW < 120 {
		plankW = 120
	}
	const plankH = 16.0
	bodies := []machinesBody{
		{x: cx - fulcrumW/2, y: ground - fulcrumH, w: fulcrumW, h: fulcrumH, box: true, pinned: true, color: machinesColorAt(0)},
		{x: cx - plankW/2, y: ground - fulcrumH - plankH, w: plankW, h: plankH, box: true, color: machinesColorAt(1)},
	}
	plankTop := ground - fulcrumH - plankH
	const r = 20.0
	for i := 0; i < 2; i++ {
		side := -1.0
		if i == 1 {
			side = 1
		}
		offset := (plankW/2 - 44) * side
		bodies = append(bodies, machinesBody{
			x: cx + offset, y: plankTop - r - 18, r: r, box: false, color: machinesColorAt(i + 2),
		})
	}
	return bodies, nil
}

func machinesBuildCatapult() ([]machinesBody, []machinesJoint) {
	ground, top := machinesFunSceneBounds()
	cx := float64(screenWidth) * 0.42
	const fulcrumW, fulcrumH = 34.0, 34.0
	plankW := math.Min(340, float64(screenWidth)*0.55)
	if plankW < 140 {
		plankW = 140
	}
	const plankH = 14.0
	bodies := []machinesBody{
		{x: cx - fulcrumW/2, y: ground - fulcrumH, w: fulcrumW, h: fulcrumH, box: true, pinned: true, color: machinesColorAt(0)},
		{x: cx - plankW/2, y: ground - fulcrumH - plankH, w: plankW, h: plankH, box: true, color: machinesColorAt(1)},
	}
	plankTop := ground - fulcrumH - plankH
	const weightW = 58.0
	dropY := plankTop - weightW - 220
	if dropY < top {
		dropY = top
	}
	bodies = append(bodies, machinesBody{
		x: cx - plankW/2 + 46 - weightW/2, y: dropY, w: weightW, h: weightW, box: true,
		material: machinesMatHeavy, color: machinesColorAt(2),
	})
	const r = 18.0
	bodies = append(bodies, machinesBody{
		x: cx + plankW/2 - 48, y: plankTop - r - 2, r: r, box: false,
		material: machinesMatBouncy, color: machinesColorAt(3),
	})
	return bodies, nil
}

func machinesBuildBasketball() ([]machinesBody, []machinesJoint) {
	ground, _ := machinesFunSceneBounds()
	const r = 20.0
	startX := math.Max(90, float64(screenWidth)*0.18)
	bodies := make([]machinesBody, 0, 3)
	for i := 0; i < 3; i++ {
		bodies = append(bodies, machinesBody{
			x: startX + float64(i)*(2*r+26), y: ground - r, r: r, box: false,
			color: machinesColorAt(i),
		})
	}
	return bodies, nil
}

func machinesBuildPyramid() ([]machinesBody, []machinesJoint) {
	ground, top := machinesFunSceneBounds()
	const rows = 4
	size := 48.0
	if max := (ground - top - 12) / float64(rows); max < size {
		size = math.Max(18, max)
	}
	if max := (float64(screenWidth) - 100) / float64(rows); max < size {
		size = math.Max(18, max)
	}
	cx := float64(screenWidth) / 2
	bodies := make([]machinesBody, 0, rows*(rows+1)/2)
	idx := 0
	for row := 0; row < rows; row++ {
		count := rows - row
		y := ground - size - float64(row)*size
		startX := cx - float64(count)*size/2
		for col := 0; col < count; col++ {
			bodies = append(bodies, machinesBody{
				x: startX + float64(col)*size, y: y, w: size, h: size, box: true, color: machinesColorAt(idx),
			})
			idx++
		}
	}
	return bodies, nil
}

func machinesBuildBridge() ([]machinesBody, []machinesJoint) {
	ground, top := machinesFunSceneBounds()
	cx := float64(screenWidth) / 2
	span := math.Min(float64(screenWidth)*0.55, 520)
	if span < 180 {
		span = 180
	}
	pillarW := 36.0
	pillarH := math.Min(86, ground-top-100)
	if pillarH < 40 {
		pillarH = 40
	}
	plankH := 14.0
	plankW := span + pillarW
	plankY := ground - pillarH - plankH
	bodies := []machinesBody{
		{x: cx - span/2 - pillarW/2, y: ground - pillarH, w: pillarW, h: pillarH, box: true, pinned: true, color: machinesColorAt(0)},
		{x: cx + span/2 - pillarW/2, y: ground - pillarH, w: pillarW, h: pillarH, box: true, pinned: true, color: machinesColorAt(1)},
		{x: cx - plankW/2, y: plankY, w: plankW, h: plankH, box: true, color: machinesColorAt(2)},
	}
	boxSize := math.Min(44, (plankY - top - 4))
	if boxSize < 18 {
		boxSize = 18
	}
	for i := 0; i < 3; i++ {
		bx := cx + float64(i-1)*boxSize*1.5
		bodies = append(bodies, machinesBody{
			x: bx - boxSize/2, y: plankY - boxSize, w: boxSize, h: boxSize, box: true,
			color: machinesColorAt(3 + i),
		})
	}
	return bodies, nil
}

func machinesBuildArch() ([]machinesBody, []machinesJoint) {
	ground, top := machinesFunSceneBounds()
	cx := float64(screenWidth) / 2
	const perSide = 3
	size := 44.0
	if max := (ground - top - 40) / float64(perSide+1); max < size {
		size = math.Max(18, max)
	}
	opening := math.Min(110, float64(screenWidth)*0.22)
	totalW := 2*size + opening
	startX := cx - totalW/2
	if startX < 16 {
		startX = 16
	}
	bodies := make([]machinesBody, 0, perSide*2+2)
	idx := 0
	for side := 0; side < 2; side++ {
		x := startX
		if side == 1 {
			x = startX + size + opening
		}
		for k := 0; k < perSide; k++ {
			bodies = append(bodies, machinesBody{
				x: x, y: ground - size - float64(k)*size, w: size, h: size, box: true,
				pinned: true, color: machinesColorAt(idx),
			})
			idx++
		}
	}
	lintelH := math.Max(18, size*0.8)
	lintelY := ground - float64(perSide)*size - lintelH
	bodies = append(bodies, machinesBody{
		x: startX, y: lintelY, w: totalW, h: lintelH, box: true, color: machinesColorAt(idx),
	})
	r := math.Min(18, size*0.4)
	bodies = append(bodies, machinesBody{
		x: cx, y: lintelY - r - 2, r: r, box: false, color: machinesColorAt(idx + 1),
	})
	return bodies, nil
}

func machinesBuildTower() ([]machinesBody, []machinesJoint) {
	ground, top := machinesFunSceneBounds()
	const count = 7
	size := 48.0
	if max := (ground - top - 10) / float64(count); max < size {
		size = math.Max(16, max)
	}
	cx := float64(screenWidth) / 2
	bodies := make([]machinesBody, 0, count+1)
	for i := 0; i < count; i++ {
		bodies = append(bodies, machinesBody{
			x: cx - size/2, y: ground - size - float64(i)*size, w: size, h: size,
			box: true, color: machinesColorAt(i),
		})
	}
	const r = 18.0
	bodies = append(bodies, machinesBody{
		x: math.Max(r+20, cx-size*1.6), y: ground - r, r: r, box: false, color: machinesColorAt(count),
	})
	return bodies, nil
}

// machinesFunScoreText is the panel row's summary of the run and the best.
func machinesFunScoreText() string {
	return fmt.Sprintf("%d  (best %d)", machinesScore, machinesHighScore)
}
