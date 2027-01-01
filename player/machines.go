package main

// machines.go — Machines, the physics sandbox: boxes and balls fall, stack,
// collide and can be picked up, thrown, rotated and pinned. The sandbox steps
// at a fixed 60 Hz and asks the frame loop for frames only while something
// moves, so it runs at the same speed on a 30 fps handheld and a 60 fps PC and
// goes quiet (no redraws) once every body has come to rest.

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

var (
	machinesAnaglyphTex *sdl.Texture
	machinesAnaglyphW   int32
	machinesAnaglyphH   int32
)

const machinesSceneName = "Machines"

// Tuning constants. machinesStepMS fixes the physics step to roughly 60 Hz.
const (
	machinesSlop         = 0.005
	machinesCorrect      = 0.85
	machinesIterations   = 8
	machinesStepMS       = 16   // one simulation step (~60 Hz)
	machinesMaxCatchUpMS = 64   // longest frame gap simulated in one go
	machinesMaxBodies    = 64   // keeps the O(n^2) solver fast on the handheld
	machinesGroundGap    = 80   // space under the floor line for the hints
	machinesMaxSpeed     = 30.0 // velocity cap for keyboard/pad nudges
)

type machinesBody struct {
	x, y   float64
	vx, vy float64
	w, h   float64
	r      float64
	angle  float64
	box    bool
	pinned bool
	// held is set while the pointer carries the body. A held body is
	// kinematic: it pushes others but collisions cannot move it.
	held     bool
	material int // 0 = follow global physics, see machines_parts.go
	age      int // physics steps since spawn/load; keeps fresh spawns from scoring
	color    sdl.Color
	trail    machinesTrail
}

var machinesBodies []machinesBody
var machinesSelected int

// machinesAIPrompt is the text used by the AI generate key (I).
var machinesAIPrompt = "a tower of 5 boxes and 2 balls"
var machinesAIPrompts = []string{
	"a tower of 5 boxes and 2 balls",
	"a pyramid of 6 boxes",
	"an arch of 4 boxes and 2 balls",
	"a bridge of 7 boxes",
	"a wall of 6 boxes",
	"4 boxes and 4 balls",
	"a stack of 8 boxes",
	"a row of 10 dominoes",
	"a seesaw with 2 balls",
}
var machinesAIPromptIndex int
var machinesLastAIPrompt = machinesAIPrompt
var machinesPaused bool
var machinesGravity = 0.5
var machinesRest = 0.25
var machinesFriction = 0.25

// Pointer state. A left press on a body grabs it and turns mouse motion into
// velocity, so a body can be picked up and thrown; a right press rotates the
// box under the pointer.
var (
	machinesMouseLeft  bool
	machinesMouseRight bool
	machinesDragIndex  = -1
	machinesDragOffX   float64
	machinesDragOffY   float64
	machinesDragX      int32
	machinesDragY      int32
	machinesDragTick   uint64
	machinesPointerX   int32
	machinesPointerY   int32
)

// Frame pacing, held input and the last frame's positions (render thread).
var (
	machinesLastTick    uint64
	machinesAccumMS     float64
	machinesEffectsTick uint64
	machinesMoving      bool
	machinesHeldMove    bool
	machinesHeldRotate  bool
	machinesPrevPos     []float64
)

// machinesPalette is the colour rotation for spawned and generated bodies.
var machinesPalette = []sdl.Color{
	{R: 120, G: 180, B: 255, A: 255},
	{R: 255, G: 180, B: 120, A: 255},
	{R: 180, G: 255, B: 160, A: 255},
	{R: 255, G: 160, B: 200, A: 255},
	{R: 255, G: 220, B: 120, A: 255},
}

func machinesColorAt(i int) sdl.Color {
	if len(machinesPalette) == 0 {
		return sdl.Color{R: 200, G: 200, B: 255, A: 255}
	}
	if i < 0 {
		i = -i
	}
	return machinesPalette[i%len(machinesPalette)]
}

// machinesGround is the y of the floor line; bodies rest above it. It leaves
// room for the touch/pad action bar and the footer band below the floor.
func machinesGround() float64 {
	g := float64(screenHeight) - float64(machinesBarHeight()) - float64(footerBarHeight()) - 20
	if g < 120 {
		g = 120
	}
	return g
}

func machinesSceneActive(config *Config) bool {
	return config != nil && currentSceneIndex >= 0 && currentSceneIndex < len(config.Scenes) &&
		config.Scenes[currentSceneIndex].Name == machinesSceneName
}

func machinesClear() {
	machinesFlushHighScore(nil)
	if len(machinesBodies) > 0 {
		machinesPushUndo()
	}
	machinesBodies = nil
	machinesJoints = nil
	machinesSelected = 0
	machinesDragIndex = -1
	machinesMouseLeft = false
	machinesMouseRight = false
	machinesMoving = false
	machinesHeldMove = false
	machinesDragTick = 0
	machinesWaves = nil
	machinesSparks = nil
	machinesImpactHaptic = 0
	machinesConfetti = nil
	machinesFloats = nil
	machinesHoopFlash = 0
	machinesScore = 0
	machinesCombo = 0
	machinesLastScoreMS = 0
}

func machinesReset() {
	machinesClear()
	machinesBodies = []machinesBody{
		{x: 120, y: 120, w: 60, h: 60, box: true, color: machinesColorAt(0)},
		{x: 260, y: 160, w: 40, h: 40, box: true, color: machinesColorAt(1)},
		{x: 420, y: 100, r: 24, box: false, color: machinesColorAt(2)},
		{x: 520, y: 140, r: 18, box: false, color: machinesColorAt(3)},
	}
	machinesSelected = 0
	machinesLastTick = 0
	machinesAccumMS = 0
	machinesEffectsTick = 0
}

func machinesEnsureScene(config *Config) {
	if config == nil || sceneIndexExact(config, machinesSceneName) >= 0 {
		return
	}
	config.Scenes = append(config.Scenes, SceneConfig{
		Name:        machinesSceneName,
		Icon:        "M",
		Description: "Physics playground with hoops and fun scenes",
	})
}

// center is the body's rotation pivot: the middle of a box, the centre of a
// circle.
func (b *machinesBody) center() (float64, float64) {
	if b.box {
		return b.x + b.w/2, b.y + b.h/2
	}
	return b.x, b.y
}

func (b *machinesBody) setCenter(cx, cy float64) {
	if b.box {
		b.x = cx - b.w/2
		b.y = cy - b.h/2
		return
	}
	b.x, b.y = cx, cy
}

// extents is half the axis-aligned box around the body, including a rotated
// box's corners. Floor and wall collision use it so no corner sinks through.
func (b *machinesBody) extents() (float64, float64) {
	if !b.box {
		return b.r, b.r
	}
	c, s := math.Abs(math.Cos(b.angle)), math.Abs(math.Sin(b.angle))
	return (c*b.w + s*b.h) / 2, (s*b.w + c*b.h) / 2
}

// movable reports whether the simulation moves the body. A pinned body stays
// fixed; a held (dragged) body follows the pointer instead.
func (b *machinesBody) movable() bool {
	return !b.pinned && !b.held
}

// invMass is inverse mass: heavier (larger) bodies push lighter ones around
// instead of bouncing off them as equals. 2500 px² (a 50×50 box) is mass 1.
func (b *machinesBody) invMass() float64 {
	if !b.movable() {
		return 0
	}
	area := math.Pi * b.r * b.r
	if b.box {
		area = b.w * b.h
	}
	if area < 100 {
		area = 100
	}
	scale := machinesBodyMassScale(b)
	lo := 0.2
	if scale > 1 {
		lo /= scale
	}
	return machinesClampFloat(2500/(area*scale), lo, 4)
}

// contains reports whether a point in scene space is on the body.
func (b *machinesBody) contains(px, py float64) bool {
	cx, cy := b.center()
	if !b.box {
		return math.Hypot(px-cx, py-cy) <= b.r+4
	}
	rx, ry := px-cx, py-cy
	c, s := math.Cos(b.angle), math.Sin(b.angle)
	lx := rx*c + ry*s
	ly := -rx*s + ry*c
	return math.Abs(lx) <= b.w/2+4 && math.Abs(ly) <= b.h/2+4
}

func machinesBodyAt(px, py float64) int {
	for i := len(machinesBodies) - 1; i >= 0; i-- {
		if machinesBodies[i].contains(px, py) {
			return i
		}
	}
	return -1
}

// machinesFitInBounds pushes a body back inside the board without changing
// its velocity. It is used after a rotation, when the new corners can reach
// past the floor or a wall.
func machinesFitInBounds(b *machinesBody, ground float64) {
	cx, cy := b.center()
	ex, ey := b.extents()
	if cx-ex < 0 {
		cx = ex
	}
	if cx+ex > float64(screenWidth) {
		cx = float64(screenWidth) - ex
	}
	if cx-ex < 0 {
		cx = 0
	}
	if cy-ey < 0 {
		cy = ey
	}
	if cy+ey > ground {
		cy = ground - ey
	}
	if cy-ey < 0 {
		cy = ey
	}
	b.setCenter(cx, cy)
}

// machinesRotatedCorners returns the four world-space corners of a box.
func machinesRotatedCorners(b *machinesBody) [4][2]float64 {
	cx, cy := b.center()
	hw, hh := b.w/2, b.h/2
	c, s := math.Cos(b.angle), math.Sin(b.angle)
	pts := [4][2]float64{{-hw, -hh}, {hw, -hh}, {hw, hh}, {-hw, hh}}
	var out [4][2]float64
	for i, p := range pts {
		out[i][0] = cx + p[0]*c - p[1]*s
		out[i][1] = cy + p[0]*s + p[1]*c
	}
	return out
}

// machinesClampBody resolves a body against the floor, walls and ceiling,
// reflecting the velocity that points into the surface. For rotated boxes it
// checks every corner, so no corner can sink through the floor or a wall.
func machinesClampBody(b *machinesBody, ground float64) {
	cx, cy := b.center()
	canMove := b.movable()
	bounce := machinesBodyBounce(b)
	hitGround := false
	groundImpact := 0.0
	if !b.box {
		// circle
		if cx-b.r < 0 {
			cx = b.r
			if canMove && b.vx < 0 {
				b.vx = -b.vx * bounce
			}
		}
		if cx+b.r > float64(screenWidth) {
			cx = float64(screenWidth) - b.r
			if canMove && b.vx > 0 {
				b.vx = -b.vx * bounce
			}
		}
		if cy-b.r < 0 {
			cy = b.r
			if canMove && b.vy < 0 {
				b.vy = -b.vy * bounce
			}
		}
		if cy+b.r > ground {
			cy = ground - b.r
			hitGround = true
			if canMove && b.vy > 0 {
				groundImpact = b.vy
				b.vy = -b.vy * bounce
				if math.Abs(b.vy) < 0.8 {
					b.vy = 0
				}
			}
		}
	} else {
		// rotated box: push out based on actual corners
		corners := machinesRotatedCorners(b)
		minX, maxX := corners[0][0], corners[0][0]
		minY, maxY := corners[0][1], corners[0][1]
		for _, c := range corners {
			if c[0] < minX {
				minX = c[0]
			}
			if c[0] > maxX {
				maxX = c[0]
			}
			if c[1] < minY {
				minY = c[1]
			}
			if c[1] > maxY {
				maxY = c[1]
			}
		}
		if minX < 0 {
			cx -= minX
			if canMove && b.vx < 0 {
				b.vx = -b.vx * bounce
			}
		}
		if maxX > float64(screenWidth) {
			cx -= maxX - float64(screenWidth)
			if canMove && b.vx > 0 {
				b.vx = -b.vx * bounce
			}
		}
		if minY < 0 {
			cy -= minY
			if canMove && b.vy < 0 {
				b.vy = -b.vy * bounce
			}
		}
		if maxY > ground {
			cy -= maxY - ground
			hitGround = true
			if canMove && b.vy > 0 {
				groundImpact = b.vy
				b.vy = -b.vy * bounce
				if math.Abs(b.vy) < 0.8 {
					b.vy = 0
				}
			}
		}
	}
	if hitGround && canMove {
		// Ground friction slows sliding: ice keeps a rolling body going,
		// high friction stops it quickly.
		b.vx *= math.Max(0, 1-machinesBodyFriction(b)*1.5)
		if math.Abs(b.vx) < 0.03 {
			b.vx = 0
		}
		if groundImpact >= machinesSparkThreshold {
			machinesAddSparks(cx, ground, groundImpact, 0, -1)
			if groundImpact >= machinesSparkHapticMin {
				machinesQueueHaptic(math.Min(1, 0.25+groundImpact/40))
			}
		}
	}
	b.setCenter(cx, cy)
}

// machinesPointerUpdate reads the mouse and updates selection, dragging and
// right-click rotation. A left drag grabs the body under the pointer and
// throws it with the pointer's velocity on release.
func machinesPointerUpdate() {
	ground := machinesGround()
	mx, my, state := sdl.GetMouseState()
	lx, ly := physicalToLogical(mx, my)
	machinesPointerX, machinesPointerY = lx, ly
	machinesBarHover = machinesBarHit(lx, ly)
	left := state&sdl.ButtonLMask() != 0
	right := state&sdl.ButtonRMask() != 0
	leftPress := left && !machinesMouseLeft
	rightPress := right && !machinesMouseRight
	machinesMouseLeft, machinesMouseRight = left, right

	// Release: the body keeps the pointer's velocity, unless the sandbox is
	// paused (then it stays exactly where it was put).
	if !left && machinesDragIndex >= 0 {
		if machinesDragIndex < len(machinesBodies) {
			b := &machinesBodies[machinesDragIndex]
			b.held = false
			if machinesPaused {
				b.vx, b.vy = 0, 0
			}
		}
		machinesDragIndex = -1
	}
	if leftPress {
		if bar := machinesBarHit(lx, ly); bar >= 0 {
			machinesQuickBarOpen = false
			machinesBarActivate(bar)
			return
		}
		if idx := machinesBodyAt(float64(lx), float64(ly)); idx >= 0 {
			machinesSelected = idx
			machinesDragIndex = idx
			b := &machinesBodies[idx]
			b.held = true
			cx, cy := b.center()
			machinesDragOffX = float64(lx) - cx
			machinesDragOffY = float64(ly) - cy
			machinesDragX, machinesDragY = lx, ly
			machinesDragTick = 0
			b.vx, b.vy = 0, 0
		}
	}
	if rightPress {
		if idx := machinesBodyAt(float64(lx), float64(ly)); idx >= 0 {
			machinesSelected = idx
			if machinesBodies[idx].box {
				machinesBodies[idx].angle += 0.2
				machinesFitInBounds(&machinesBodies[idx], ground)
			}
		}
	}
	if machinesDragIndex >= 0 && left {
		if machinesDragIndex >= len(machinesBodies) || !machinesBodies[machinesDragIndex].held {
			machinesDragIndex = -1
		} else {
			b := &machinesBodies[machinesDragIndex]
			dx := float64(lx - machinesDragX)
			dy := float64(ly - machinesDragY)
			machinesDragX, machinesDragY = lx, ly
			b.setCenter(float64(lx)-machinesDragOffX, float64(ly)-machinesDragOffY)
			// Scale the pointer's frame delta to one physics step, so a throw
			// carries the same speed at 30 fps and at 60 fps.
			now := sdl.GetTicks64()
			dt := now - machinesDragTick
			if machinesDragTick == 0 || dt < 1 || dt > 150 {
				dt = machinesStepMS
			}
			machinesDragTick = now
			scale := float64(machinesStepMS) / float64(dt)
			const maxV = 60.0
			b.vx = math.Max(-maxV, math.Min(maxV, dx*scale))
			b.vy = math.Max(-maxV, math.Min(maxV, dy*scale))
			machinesFitInBounds(b, ground)
		}
	}
}

// machinesManifold is a contact normal from a to b and how deep they overlap.
type machinesManifold struct {
	nx, ny float64
	pen    float64
}

func machinesBoxAxes(b *machinesBody) (ux, uy, vx, vy float64) {
	c, s := math.Cos(b.angle), math.Sin(b.angle)
	return c, s, -s, c
}

func machinesBoxBox(a, b *machinesBody) (machinesManifold, bool) {
	acx, acy := a.center()
	bcx, bcy := b.center()
	dx, dy := bcx-acx, bcy-acy
	aux, auy, avx, avy := machinesBoxAxes(a)
	bux, buy, bvx, bvy := machinesBoxAxes(b)
	axes := [4][2]float64{{aux, auy}, {avx, avy}, {bux, buy}, {bvx, bvy}}
	best := math.Inf(1)
	var nx, ny float64
	for _, ax := range axes {
		ra := math.Abs(ax[0]*aux+ax[1]*auy)*a.w/2 + math.Abs(ax[0]*avx+ax[1]*avy)*a.h/2
		rb := math.Abs(ax[0]*bux+ax[1]*buy)*b.w/2 + math.Abs(ax[0]*bvx+ax[1]*bvy)*b.h/2
		dist := dx*ax[0] + dy*ax[1]
		overlap := ra + rb - math.Abs(dist)
		if overlap <= 0 {
			return machinesManifold{}, false
		}
		if overlap < best {
			best = overlap
			if dist < 0 {
				nx, ny = -ax[0], -ax[1]
			} else {
				nx, ny = ax[0], ax[1]
			}
		}
	}
	return machinesManifold{nx: nx, ny: ny, pen: best}, true
}

// machinesCircleBox returns the normal from the box to the circle. A circle
// fully inside the box is pushed out through the nearest face instead of being
// ignored (the old closest-point test produced a zero vector there).
func machinesCircleBox(circ, box *machinesBody) (float64, float64, float64, bool) {
	cx, cy := circ.center()
	bx, by := box.center()
	ux, uy, vx, vy := machinesBoxAxes(box)
	rx, ry := cx-bx, cy-by
	lx := rx*ux + ry*uy
	ly := rx*vx + ry*vy
	hw, hh := box.w/2, box.h/2
	qx := math.Max(-hw, math.Min(hw, lx))
	qy := math.Max(-hh, math.Min(hh, ly))
	ddx, ddy := lx-qx, ly-qy
	dist2 := ddx*ddx + ddy*ddy
	if dist2 > circ.r*circ.r {
		return 0, 0, 0, false
	}
	var nlx, nly, pen float64
	if dist2 > 1e-12 {
		dist := math.Sqrt(dist2)
		nlx, nly = ddx/dist, ddy/dist
		pen = circ.r - dist
	} else {
		dxEdge := hw - math.Abs(lx)
		dyEdge := hh - math.Abs(ly)
		if dxEdge < dyEdge {
			nlx = 1
			if lx < 0 {
				nlx = -1
			}
			pen = circ.r + dxEdge
		} else {
			nly = 1
			if ly < 0 {
				nly = -1
			}
			pen = circ.r + dyEdge
		}
	}
	nx := nlx*ux + nly*vx
	ny := nlx*uy + nly*vy
	return nx, ny, pen, true
}

// machinesSolvePair separates two overlapping bodies and applies an impulse
// along the contact normal. Both bodies move in proportion to inverse mass, so
// a pinned or held body stays fixed while the other is pushed out.
func machinesSolvePair(a, b *machinesBody) {
	var m machinesManifold
	switch {
	case !a.box && !b.box:
		dx, dy := b.x-a.x, b.y-a.y
		dist := math.Hypot(dx, dy)
		min := a.r + b.r
		if dist >= min {
			return
		}
		if dist < 1e-9 {
			m = machinesManifold{nx: 0, ny: 1, pen: min}
		} else {
			m = machinesManifold{nx: dx / dist, ny: dy / dist, pen: min - dist}
		}
	case a.box && b.box:
		var ok bool
		m, ok = machinesBoxBox(a, b)
		if !ok {
			return
		}
	case a.box && !b.box:
		nx, ny, pen, ok := machinesCircleBox(b, a)
		if !ok {
			return
		}
		m = machinesManifold{nx: nx, ny: ny, pen: pen}
	default:
		nx, ny, pen, ok := machinesCircleBox(a, b)
		if !ok {
			return
		}
		m = machinesManifold{nx: -nx, ny: -ny, pen: pen}
	}

	invA, invB := a.invMass(), b.invMass()
	total := invA + invB
	if total <= 0 {
		return
	}
	corr := math.Max(m.pen-machinesSlop, 0) * machinesCorrect / total
	acx, acy := a.center()
	bcx, bcy := b.center()
	a.setCenter(acx-m.nx*corr*invA, acy-m.ny*corr*invA)
	b.setCenter(bcx+m.nx*corr*invB, bcy+m.ny*corr*invB)

	rvx := b.vx - a.vx
	rvy := b.vy - a.vy
	vn := rvx*m.nx + rvy*m.ny
	if vn >= 0 {
		return
	}
	e := (machinesBodyBounce(a) + machinesBodyBounce(b)) / 2
	if -vn < 1.2 {
		e = 0
	}
	j := -(1 + e) * vn / total
	a.vx -= m.nx * j * invA
	a.vy -= m.ny * j * invA
	b.vx += m.nx * j * invB
	b.vy += m.ny * j * invB

	// Tangential friction keeps stacked boxes from sliding off each other.
	tx, ty := -m.ny, m.nx
	vt := (b.vx-a.vx)*tx + (b.vy-a.vy)*ty
	jt := -vt / total
	mu := (machinesBodyFriction(a) + machinesBodyFriction(b)) / 2
	maxF := mu * math.Abs(j)
	jt = math.Max(-maxF, math.Min(maxF, jt))
	a.vx -= tx * jt * invA
	a.vy -= ty * jt * invA
	b.vx += tx * jt * invB
	b.vy += ty * jt * invB

	// Hard contacts throw a few sparks and ask for one throttled vibration.
	if impact := -vn; impact >= machinesSparkThreshold {
		machinesAddSparks((acx+bcx)/2, (acy+bcy)/2, impact, m.nx, m.ny)
		if impact >= machinesSparkHapticMin {
			machinesQueueHaptic(math.Min(1, 0.25+impact/40))
		}
	}
}

// machinesSimulate advances the sandbox by one fixed step. Fast bodies are
// split into substeps and contacts are solved repeatedly, so nothing can
// tunnel through another body or the floor.
func machinesSimulate(ground float64) {
	if len(machinesBodies) == 0 {
		return
	}
	for i := range machinesBodies {
		machinesBodies[i].age++
	}
	gx, gy := machinesGravityVector()
	ax := gx + machinesWind
	maxDisp := 0.0
	for i := range machinesBodies {
		b := &machinesBodies[i]
		if !b.movable() {
			continue
		}
		if d := math.Hypot(b.vx+ax, b.vy+gy); d > maxDisp {
			maxDisp = d
		}
	}
	// Smaller substeps keep fast bodies and rotated corners from tunneling.
	steps := int(math.Ceil(maxDisp / 2))
	if steps < 1 {
		steps = 1
	}
	if steps > 16 {
		steps = 16
	}
	sub := 1 / float64(steps)
	for s := 0; s < steps; s++ {
		machinesApplyField(sub)
		for i := range machinesBodies {
			b := &machinesBodies[i]
			if !b.movable() {
				continue
			}
			b.vx += ax * sub
			b.vy += gy * sub
			cx, cy := b.center()
			b.setCenter(cx+b.vx*sub, cy+b.vy*sub)
		}
		machinesSolveJoints(sub)
		for iter := 0; iter < machinesIterations; iter++ {
			for i := 0; i < len(machinesBodies); i++ {
				for j := i + 1; j < len(machinesBodies); j++ {
					machinesSolvePair(&machinesBodies[i], &machinesBodies[j])
				}
			}
			for i := range machinesBodies {
				machinesClampBody(&machinesBodies[i], ground)
			}
		}
	}
	for i := range machinesBodies {
		b := &machinesBodies[i]
		if !b.movable() {
			continue
		}
		b.vx *= 1 - machinesDrag
		// A fall keeps its speed in ordinary air; only thicker air than the
		// default slows it.
		b.vy *= 1 - math.Max(0, machinesDrag-0.01)
		if math.Abs(b.vx) < 0.02 {
			b.vx = 0
		}
		if math.Abs(b.vy) < 0.05 {
			b.vy = 0
		}
	}
	machinesRecordTrails()
}

// machinesSanitize recovers any body that picked up a non-finite value, so a
// bad number can never freeze the solver or the drawing code.
func machinesSanitize() {
	ground := machinesGround()
	for i := range machinesBodies {
		b := &machinesBodies[i]
		cx, cy := b.center()
		bad := math.IsNaN(cx) || math.IsNaN(cy) || math.IsInf(cx, 0) || math.IsInf(cy, 0) ||
			math.IsNaN(b.vx) || math.IsNaN(b.vy) || math.IsInf(b.vx, 0) || math.IsInf(b.vy, 0) ||
			math.IsNaN(b.angle) || math.IsInf(b.angle, 0)
		if bad {
			b.vx, b.vy = 0, 0
			b.angle = 0
			b.setCenter(float64(screenWidth)/2, ground-b.r)
			machinesFitInBounds(b, ground)
		}
	}
}

// machinesPollHeld reads the held direction on keyboard and pad, so a body
// keeps moving while the key or D-pad is held. While paused the same input
// places the selected body directly, which makes pause an editing mode.
func machinesPollHeld(config *Config) {
	// While the action bar has pad focus, held directions navigate it, not
	// the selected body.
	if machinesQuickBarOpen {
		machinesHeldMove = false
		machinesHeldRotate = false
		return
	}
	dx, dy, rot := 0.0, 0.0, 0.0
	if !virtualKeyboardActive {
		keys := sdl.GetKeyboardState()
		if len(keys) > int(sdl.SCANCODE_UP) {
			if keys[sdl.SCANCODE_LEFT] != 0 || keys[sdl.SCANCODE_A] != 0 {
				dx = -1
			}
			if keys[sdl.SCANCODE_RIGHT] != 0 || keys[sdl.SCANCODE_D] != 0 {
				dx = 1
			}
			if keys[sdl.SCANCODE_UP] != 0 || keys[sdl.SCANCODE_W] != 0 {
				dy = -1
			}
			if keys[sdl.SCANCODE_DOWN] != 0 || keys[sdl.SCANCODE_S] != 0 {
				dy = 1
			}
			if keys[sdl.SCANCODE_Q] != 0 {
				rot -= 1
			}
			if keys[sdl.SCANCODE_E] != 0 {
				rot += 1
			}
		}
		if pad := gameController; pad != nil {
			held := jlandPadHeld(config, pad)
			if held[sdl.CONTROLLER_BUTTON_DPAD_LEFT] {
				dx = -1
			}
			if held[sdl.CONTROLLER_BUTTON_DPAD_RIGHT] {
				dx = 1
			}
			if held[sdl.CONTROLLER_BUTTON_DPAD_UP] {
				dy = -1
			}
			if held[sdl.CONTROLLER_BUTTON_DPAD_DOWN] {
				dy = 1
			}
			if held[sdl.CONTROLLER_BUTTON_LEFTSHOULDER] {
				rot -= 1
			}
			if held[sdl.CONTROLLER_BUTTON_RIGHTSHOULDER] {
				rot += 1
			}
		}
	}
	valid := machinesSelected >= 0 && machinesSelected < len(machinesBodies)
	machinesHeldMove = (dx != 0 || dy != 0) && valid
	machinesHeldRotate = rot != 0 && valid
	if machinesHeldRotate {
		machinesRotateSelected(rot * 0.05)
	}
	if !machinesHeldMove {
		return
	}
	if machinesPaused {
		machinesMoveSelected(dx, dy)
		return
	}
	machinesMoveSelected(dx*0.5, dy*0.5)
}

// machinesRecordPositions snapshots the centres before a step, so the update
// can tell whether anything actually moved this frame.
func machinesRecordPositions() {
	machinesPrevPos = machinesPrevPos[:0]
	for i := range machinesBodies {
		cx, cy := machinesBodies[i].center()
		machinesPrevPos = append(machinesPrevPos, cx, cy)
	}
}

func machinesMovedSince() bool {
	if len(machinesPrevPos) != len(machinesBodies)*2 {
		return true
	}
	for i := range machinesBodies {
		cx, cy := machinesBodies[i].center()
		if math.Abs(cx-machinesPrevPos[2*i]) > 0.02 || math.Abs(cy-machinesPrevPos[2*i+1]) > 0.02 {
			return true
		}
	}
	return false
}

// machinesNeedsFrames reports whether the sandbox still needs frames: a
// pointer drag, held input, an AI request in flight or a moving body.
func machinesNeedsFrames() bool {
	if machinesPanelOpen {
		return machinesAIBusy.Load()
	}
	if machinesDragIndex >= 0 || machinesHeldMove || machinesHeldRotate || machinesAIBusy.Load() {
		return true
	}
	if len(machinesWaves) > 0 || len(machinesSparks) > 0 || machinesImpactHaptic > 0 ||
		len(machinesConfetti) > 0 || len(machinesFloats) > 0 || machinesHoopFlash > 0 {
		return true
	}
	if machinesPaused {
		return false
	}
	return machinesMoving
}

// machinesUpdate runs once per drawn frame on the render thread: input, AI
// results and the fixed-step physics.
func machinesUpdate(config *Config) {
	machinesAIDrain()
	if config != nil && config != machinesHighScoreConfig {
		machinesHighScoreConfig = config
		machinesLoadHighScore(config)
	}
	machinesFlushHighScoreThrottled(config)
	if machinesPanelOpen {
		// The settings panel freezes the scene and owns the input.
		machinesMoving = false
		machinesLastTick = 0
		machinesAccumMS = 0
		return
	}
	now := sdl.GetTicks64()
	if machinesEffectsTick == 0 || now <= machinesEffectsTick {
		machinesEffectsTick = now
	} else {
		machinesAdvanceEffects(float64(now - machinesEffectsTick))
		machinesEffectsTick = now
	}
	machinesFlushHaptic(now)
	machinesPointerUpdate()
	ground := machinesGround()
	machinesFitAllInBounds(ground)
	machinesPollHeld(config)
	if machinesPaused {
		machinesMoving = false
		// Keep the clock fresh so the first step after unpausing is one frame.
		machinesLastTick = 0
		machinesAccumMS = 0
		return
	}
	machinesRecordPositions()
	machinesAdvance(now, ground)
	machinesCheckHoopScores()
	machinesMoving = machinesMovedSince()
}

// machinesAdvance converts elapsed wall-clock milliseconds into fixed physics
// steps at the configured time scale. Slow motion consumes less of the clock
// and fast forward more, while the catch-up cap keeps long stalls bounded.
func machinesAdvance(now uint64, ground float64) {
	switch {
	case machinesLastTick == 0 || now <= machinesLastTick:
		machinesLastTick = now
		machinesSimulate(ground)
	default:
		machinesAccumMS += float64(now-machinesLastTick) * machinesTimeScale
		machinesLastTick = now
		if machinesAccumMS > machinesMaxCatchUpMS {
			machinesAccumMS = machinesMaxCatchUpMS
		}
		for machinesAccumMS >= float64(machinesStepMS) {
			machinesSimulate(ground)
			machinesAccumMS -= float64(machinesStepMS)
		}
	}
	machinesSanitize()
}

func machinesDrawCircle(renderer *sdl.Renderer, cx, cy int32, r int32) {
	for dy := -r; dy <= r; dy++ {
		dx := int32(math.Sqrt(float64(r*r - dy*dy)))
		renderer.DrawLine(cx-dx, cy+dy, cx+dx, cy+dy)
	}
}

// machinesFillRotatedBox fills a rotated rectangle with scanlines, so rotated
// boxes match the solid look of axis-aligned ones.
func machinesFillRotatedBox(renderer *sdl.Renderer, cx, cy, w, h, angle float64, color sdl.Color) {
	hw, hh := w/2, h/2
	cos := math.Cos(angle)
	sin := math.Sin(angle)
	ex := math.Abs(cos)*hw + math.Abs(sin)*hh
	ey := math.Abs(sin)*hw + math.Abs(cos)*hh
	minX := int(math.Floor(cx - ex))
	maxX := int(math.Ceil(cx + ex))
	minY := int(math.Floor(cy - ey))
	maxY := int(math.Ceil(cy + ey))
	renderer.SetDrawColor(color.R, color.G, color.B, color.A)
	for y := minY; y <= maxY; y++ {
		left := maxX + 1
		right := minX - 1
		for x := minX; x <= maxX; x++ {
			lx := (float64(x)-cx)*cos + (float64(y)-cy)*sin
			ly := -(float64(x)-cx)*sin + (float64(y)-cy)*cos
			if math.Abs(lx) <= hw && math.Abs(ly) <= hh {
				if x < left {
					left = x
				}
				if x > right {
					right = x
				}
			}
		}
		if left <= right {
			renderer.DrawLine(int32(left), int32(y), int32(right), int32(y))
		}
	}
}

func renderMachines(renderer *sdl.Renderer, config *Config) {
	machinesUpdate(config)
	if machinesNeedsFrames() {
		requestFrameEvery(machinesStepMS)
	}
	// The sandbox sits on the theme's page, with the grid and the ground line
	// drawn from its border tokens, so a light preset gets a light board with
	// dark rules instead of the fixed dark one.
	renderer.SetDrawColor(ColorBackground.R, ColorBackground.G, ColorBackground.B, 255)
	renderer.Clear()
	if machinesShowGrid {
		renderer.SetDrawColor(ColorBorderSubtle.R, ColorBorderSubtle.G, ColorBorderSubtle.B, 255)
		for x := int32(0); x <= int32(screenWidth); x += 40 {
			renderer.DrawLine(x, 0, x, int32(screenHeight))
		}
		for y := int32(0); y <= int32(screenHeight); y += 40 {
			renderer.DrawLine(0, y, int32(screenWidth), y)
		}
	}
	// Ground line.
	renderer.SetDrawColor(ColorBorderDefault.R, ColorBorderDefault.G, ColorBorderDefault.B, 255)
	ground := int32(machinesGround())
	renderer.DrawLine(0, ground, int32(screenWidth), ground)

	if len(machinesBodies) == 0 {
		if font, _ := getCachedFont(config, "small"); font != nil {
			msg := "No bodies. Space/A: spawn  1: fun scene  Drag a body into the hoop to score."
			tw, th := measureText(font, msg)
			renderText(renderer, config, font, msg, ColorTextSecondary(),
				(int32(screenWidth)-int32(tw))/2, (int32(screenHeight)-int32(th))/2)
		}
	}

	machinesDrawHoop(renderer)
	machinesDrawField(renderer)
	machinesDrawJoints(renderer)
	machinesDrawTrails(renderer)
	machinesDrawWaves(renderer)
	for i := range machinesBodies {
		b := machinesBodies[i]
		if i == machinesSelected {
			// Selection outline.
			renderer.SetDrawColor(FocusInk(ColorAccent).R, FocusInk(ColorAccent).G, FocusInk(ColorAccent).B, 255)
			if b.box {
				if b.angle == 0 {
					r := sdl.Rect{X: int32(b.x) - 3, Y: int32(b.y) - 3, W: int32(b.w) + 6, H: int32(b.h) + 6}
					renderer.DrawRect(&r)
				} else {
					// Rotated selection outline follows the same scanline box.
					machinesOutlineRotatedBox(renderer, b.x+b.w/2, b.y+b.h/2, b.w+6, b.h+6, b.angle)
				}
			} else {
				machinesDrawCircle(renderer, int32(b.x), int32(b.y), int32(b.r)+4)
			}
		}
		renderer.SetDrawColor(b.color.R, b.color.G, b.color.B, b.color.A)
		if b.box {
			if b.angle == 0 {
				r := sdl.Rect{X: int32(b.x), Y: int32(b.y), W: int32(b.w), H: int32(b.h)}
				renderer.FillRect(&r)
			} else {
				// Rotated box: fill it the same way as an axis-aligned box.
				machinesFillRotatedBox(renderer, b.x+b.w/2, b.y+b.h/2, b.w, b.h, b.angle, b.color)
			}
			if b.pinned {
				// Clearer pinned feedback: a bright outline around the whole body.
				renderer.SetDrawColor(FocusInk(ColorWarning).R, FocusInk(ColorWarning).G, FocusInk(ColorWarning).B, 255)
				if b.angle == 0 {
					r := sdl.Rect{X: int32(b.x) - 2, Y: int32(b.y) - 2, W: int32(b.w) + 4, H: int32(b.h) + 4}
					renderer.DrawRect(&r)
					r2 := sdl.Rect{X: int32(b.x) - 4, Y: int32(b.y) - 4, W: int32(b.w) + 8, H: int32(b.h) + 8}
					renderer.DrawRect(&r2)
				} else {
					machinesOutlineRotatedBox(renderer, b.x+b.w/2, b.y+b.h/2, b.w+4, b.h+4, b.angle)
					machinesOutlineRotatedBox(renderer, b.x+b.w/2, b.y+b.h/2, b.w+8, b.h+8, b.angle)
				}
				// Pin glyph: the ink that reads on the body's own colour.
				glyph := contrastText(b.color)
				renderer.SetDrawColor(glyph.R, glyph.G, glyph.B, glyph.A)
				cx := int32(b.x + b.w/2)
				cy := int32(b.y + b.h/2)
				renderer.DrawLine(cx-5, cy, cx+5, cy)
				renderer.DrawLine(cx, cy-5, cx, cy+5)
			}
		} else {
			machinesDrawCircle(renderer, int32(b.x), int32(b.y), int32(b.r))
			if b.pinned {
				// Clearer pinned feedback: a bright ring around the body.
				renderer.SetDrawColor(FocusInk(ColorWarning).R, FocusInk(ColorWarning).G, FocusInk(ColorWarning).B, 255)
				machinesDrawCircle(renderer, int32(b.x), int32(b.y), int32(b.r)+3)
				machinesDrawCircle(renderer, int32(b.x), int32(b.y), int32(b.r)+5)
				glyph := contrastText(b.color)
				renderer.SetDrawColor(glyph.R, glyph.G, glyph.B, glyph.A)
				renderer.DrawLine(int32(b.x-5), int32(b.y), int32(b.x+5), int32(b.y))
				renderer.DrawLine(int32(b.x), int32(b.y-5), int32(b.x), int32(b.y+5))
			}
		}
		machinesDrawMaterialMark(renderer, &b)
	}
	machinesDrawSparks(renderer)
	machinesDrawConfetti(renderer)
	machinesDrawFloatTexts(renderer, config)
	if machinesShowVectors {
		ink := ColorTextPrimary()
		renderer.SetDrawColor(ink.R, ink.G, ink.B, 255)
		for i := range machinesBodies {
			b := &machinesBodies[i]
			if !b.movable() || (b.vx == 0 && b.vy == 0) {
				continue
			}
			cx, cy := b.center()
			renderer.DrawLine(int32(cx), int32(cy), int32(cx+b.vx*4), int32(cy+b.vy*4))
		}
	}
	// Small HUD: state and controls summary.
	if font, _ := getCachedFont(config, "small"); font != nil {
		status := "Running"
		if machinesPaused {
			status = "Paused (move places the selected body)"
		}
		grav := "Gravity on"
		if machinesGravity == 0 {
			grav = "Gravity off"
		}
		hud := status + "  |  " + machinesPresetLabel() + "  |  " + grav + "  |  Bodies: " + strconv.Itoa(len(machinesBodies))
		if len(machinesJoints) > 0 {
			hud += "  |  Links: " + strconv.Itoa(len(machinesJoints))
		}
		if machinesHoopEnabled {
			hud += "  |  Score: " + strconv.Itoa(machinesScore)
			if machinesHighScore > 0 {
				hud += "  Best: " + strconv.Itoa(machinesHighScore)
			}
		} else {
			hud += "  |  Hoop off"
		}
		if machinesFieldAccel(machinesFieldMode) != 0 {
			hud += "  |  Field: " + machinesFieldName(machinesFieldMode)
		}
		if machinesSpawnMaterial != machinesMatDefault {
			hud += "  |  Material: " + machinesMaterialName(machinesSpawnMaterial)
		}
		if machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
			b := machinesBodies[machinesSelected]
			kind := "Ball"
			if b.box {
				kind = "Box"
			}
			pin := ""
			if b.pinned {
				pin = " (pinned)"
			}
			hud += "  |  Selected: " + kind + pin
			if b.material != machinesMatDefault {
				hud += " " + machinesMaterialName(b.material)
			}
		}
		// Below the header band, which is painted over the board's top.
		hudY := headerBarHeight() + 6
		aiLine := "AI: " + machinesAIPrompt
		if !hintOnHandheld() {
			aiLine += "  (I: make it, O: next prompt)"
		}
		if machinesAIBusy.Load() {
			aiLine = "AI: generating \"" + machinesAIPrompt + "\"…"
		}
		// A backing plate: the grid and the bodies ran through the letters.
		hudW, _ := measureText(font, hud)
		aiW, _ := measureText(font, aiLine)
		lineH := int32(font.Height())
		fillRoundedRect(renderer, 6, hudY-2, min32(max(hudW, aiW)+12, screenWidth-12), 2*lineH+8, 8, WithAlpha(ColorBackground, 210))
		renderText(renderer, config, font, hud, ColorTextPrimary(), 12, hudY)
		renderText(renderer, config, font, aiLine, ColorTextSecondary(), 12, hudY+lineH+4)
		// Keyboard and mouse help, for a PC. A handheld has neither, its footer
		// already names the buttons, and this block was printed across it.
		if !hintOnHandheld() {
			// Control hints, wrapped on narrow widths.
			hints := "Arrows/WASD: move  Mouse drag: grab/throw  Right-click/Q/E: rotate  Space: spawn  V: duplicate  N: material  H: blast  J/U: link  Z/Y: undo/redo  K: shake  F: pin  P: pause  G: gravity  1: fun scene  2: hoop  Tab: select  F5/F9: save/load  M: settings  Del/X: delete  C: clear  R: reset  I/O/T: AI  B: back\n" +
				"Pad: D-Pad move/bar  A spawn  X delete  Y pause  L1/R1 rotate  L2 pin  R2 gravity  Guide action bar  Start reset  Select settings  B back"
			lines := wrapTextLinesRaw(font, hints, int32(screenWidth)-24, 4)
			lh := int32(font.Height()) + 2
			// Anchor the block above the action bar and footer: from the
			// bottom of the screen, every wrapped line but the first was
			// painted under the bar and could not be read.
			bar, _, _, _, _, _ := machinesBarLayout()
			baseY := bar.Y - int32(len(lines))*lh - 8
			if baseY < hudY+2*lineH+12 {
				baseY = hudY + 2*lineH + 12
			}
			for i, line := range lines {
				tw, _ := measureText(font, line)
				renderText(renderer, config, font, line, ColorTextTertiary(), int32(screenWidth)-int32(tw)-12, baseY+int32(i)*lh)
			}
		}
	}
	renderStatusBar(renderer, config)
	machinesDrawBar(renderer, config)
	renderFooter(renderer, config)
	if machinesPanelOpen {
		machinesDrawPanel(renderer, config)
	}
}

// machinesOutlineRotatedBox outlines a rotated rectangle with scanline edges.
func machinesOutlineRotatedBox(renderer *sdl.Renderer, cx, cy, w, h, angle float64) {
	hw, hh := w/2, h/2
	cos := math.Cos(angle)
	sin := math.Sin(angle)
	pts := [4][2]float64{{-hw, -hh}, {hw, -hh}, {hw, hh}, {-hw, hh}}
	var world [4][2]int32
	for i, p := range pts {
		x := cx + p[0]*cos - p[1]*sin
		y := cy + p[0]*sin + p[1]*cos
		world[i] = [2]int32{int32(math.Round(x)), int32(math.Round(y))}
	}
	for i := 0; i < 4; i++ {
		j := (i + 1) % 4
		renderer.DrawLine(world[i][0], world[i][1], world[j][0], world[j][1])
	}
}

func machinesRotateSelected(delta float64) {
	if machinesSelected < 0 || machinesSelected >= len(machinesBodies) {
		return
	}
	b := &machinesBodies[machinesSelected]
	if !b.box {
		return
	}
	b.angle += delta
	machinesFitInBounds(b, machinesGround())
}

func machinesTogglePin() {
	if machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
		b := &machinesBodies[machinesSelected]
		b.pinned = !b.pinned
		if b.pinned {
			// A pinned body is still; don't resume an old fall when unpinned.
			b.vx, b.vy = 0, 0
		}
	}
}

func machinesToggleGravity() {
	if machinesGravity == 0 {
		machinesGravity = machinesGravityLast
	} else {
		machinesGravityLast = machinesGravity
		machinesGravity = 0
	}
	machinesMarkCustom()
}

// machinesMoveSelected nudges the selected body: a velocity change while the
// sandbox runs, a direct move while it is paused.
func machinesMoveSelected(dx, dy float64) {
	if machinesSelected < 0 || machinesSelected >= len(machinesBodies) {
		return
	}
	b := &machinesBodies[machinesSelected]
	if machinesPaused {
		cx, cy := b.center()
		b.setCenter(cx+dx*2, cy+dy*2)
		machinesFitInBounds(b, machinesGround())
		return
	}
	b.vx += dx
	b.vy += dy
	if sp := math.Hypot(b.vx, b.vy); sp > machinesMaxSpeed {
		b.vx, b.vy = b.vx*machinesMaxSpeed/sp, b.vy*machinesMaxSpeed/sp
	}
}

// machinesDeleteSelected removes the selected body and keeps the selection
// and any pointer drag index valid.
func machinesDeleteSelected() bool {
	if machinesSelected < 0 || machinesSelected >= len(machinesBodies) {
		return false
	}
	idx := machinesSelected
	machinesPushUndo()
	machinesBodies = append(machinesBodies[:idx], machinesBodies[idx+1:]...)
	machinesJointsAfterDelete(idx)
	if machinesDragIndex == idx {
		machinesDragIndex = -1
	} else if machinesDragIndex > idx {
		machinesDragIndex--
	}
	if machinesSelected >= len(machinesBodies) {
		machinesSelected = len(machinesBodies) - 1
	}
	if machinesSelected < 0 {
		machinesSelected = 0
	}
	machinesPlaySfx(bootSfxBack)
	return true
}

// machinesBodyDimensions returns the box side and the ball radius for the
// configured Body size setting.
func machinesBodyDimensions() (boxSize, ballR float64) {
	switch machinesSpawnSize {
	case 0:
		return 34, 14
	case 2:
		return 72, 30
	default:
		return 50, 20
	}
}

func machinesSpawn() {
	if len(machinesBodies) >= machinesMaxBodies {
		ShowToast("Scene is full ("+strconv.Itoa(machinesMaxBodies)+" bodies)", ToastKindInfo)
		return
	}
	machinesPushUndo()
	n := len(machinesBodies)
	boxSize, ballR := machinesBodyDimensions()
	b := machinesBody{color: machinesColorAt(n), material: machinesSpawnMaterial}
	if machinesSpawnMode == 1 || (machinesSpawnMode == 0 && n%2 == 0) {
		b.box = true
		b.w, b.h = boxSize, boxSize
	} else {
		b.r = ballR
	}
	ex, ey := b.extents()
	// Keep new bodies below the header and HUD card, and spread them out so
	// successive spawns never appear stacked on top of one another.
	minY := float64(headerBarHeight()) + 70 + ey
	maxY := machinesGround() - ey
	if maxY < minY {
		maxY = minY
	}
	const cols = 10
	margin := ex + 16
	span := float64(screenWidth) - 2*margin
	if span < 1 {
		span = 1
		margin = float64(screenWidth) / 2
	}
	bestX, bestY, bestDist := margin, minY, math.Inf(-1)
	for attempt := 0; attempt < 40; attempt++ {
		slot := (n + attempt*3) % (cols * 3)
		col := slot % cols
		row := slot / cols
		cx := margin + (float64(col)+0.5)*span/float64(cols)
		cy := minY + float64(row)*((maxY-minY)/3)
		cx = math.Max(ex, math.Min(float64(screenWidth)-ex, cx))
		cy = math.Max(minY, math.Min(maxY, cy))
		dist := math.Inf(1)
		for _, o := range machinesBodies {
			ox, oy := o.center()
			if d := math.Hypot(cx-ox, cy-oy); d < dist {
				dist = d
			}
		}
		if dist > bestDist {
			bestDist, bestX, bestY = dist, cx, cy
		}
		if dist >= 60 {
			break
		}
	}
	b.setCenter(bestX, bestY)
	machinesBodies = append(machinesBodies, b)
	machinesSelected = len(machinesBodies) - 1
	machinesPlaySfx(bootSfxPlace)
}

// machinesAIGenerate builds a scene from a short text description. It clears
// the current bodies and lays out boxes and balls according to the prompt.
var (
	machinesAIPending  = make(chan []machinesBody, 1)
	machinesAIFallback = make(chan struct{}, 1)
	machinesAIBusy     atomic.Bool
)

func machinesAIGenerate(prompt string) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		prompt = machinesAIPrompt
	}
	machinesLastAIPrompt = prompt
	// If no AI key, fall back to local parser immediately.
	provider := aiProviderNow()
	key := aiKeyFrom(appConfig, provider)
	if strings.TrimSpace(key) == "" {
		machinesAIGenerateLocal(prompt)
		return
	}
	if machinesAIBusy.Load() {
		ShowToast("AI design already generating…", ToastKindInfo)
		return
	}
	machinesAIBusy.Store(true)
	ShowToast("Generating AI design…", ToastKindInfo)
	go func() {
		bodies, ok := machinesAIGenerateAI(prompt)
		if ok && len(bodies) > 0 {
			select {
			case machinesAIPending <- bodies:
			default:
			}
		} else {
			select {
			case machinesAIFallback <- struct{}{}:
			default:
			}
		}
		machinesAIBusy.Store(false)
	}()
}

// machinesAIDrain applies a finished AI result on the main thread.
func machinesAIDrain() {
	select {
	case bodies := <-machinesAIPending:
		machinesPushUndo()
		machinesBodies = append([]machinesBody(nil), bodies...)
		machinesJoints = nil
		machinesSelected = 0
		machinesDragIndex = -1
		machinesFitAllInBounds(machinesGround())
		machinesLastTick = 0
		machinesAccumMS = 0
		ShowToast("AI design generated", ToastKindInfo)
	default:
	}
	select {
	case <-machinesAIFallback:
		machinesAIGenerateLocal(machinesLastAIPrompt)
	default:
	}
}

func machinesAIGenerateAI(prompt string) ([]machinesBody, bool) {
	p := strings.ToLower(strings.TrimSpace(prompt))
	if p == "" {
		p = machinesAIPrompt
	}
	provider := aiProviderNow()
	key := aiKeyFrom(appConfig, provider)
	if strings.TrimSpace(key) == "" {
		return nil, false
	}
	model := aiModelFrom(appConfig, provider)
	if strings.TrimSpace(model) == "" {
		model = provider.DefaultModel
	}

	system := "You design a 2D physics scene. Reply with ONLY a JSON object: {\"bodies\":[{\"shape\":\"box\"|\"circle\",\"x\":number,\"y\":number,\"w\":number,\"h\":number,\"r\":number,\"angle\":number,\"pinned\":boolean}]}. " +
		"Use a ground at y=" + strconv.Itoa(int(machinesGround())) + ". Keep bodies inside 0.." + strconv.Itoa(int(screenWidth)) + " x 0.." + strconv.Itoa(int(screenHeight)) + ". " +
		"Default box 50x50, circle radius 20. Use at most 40 bodies and sizes between 20 and 120. No markdown, no prose."

	messages := []map[string]string{
		{"role": "system", "content": system},
		{"role": "user", "content": prompt},
	}
	payload := map[string]any{
		"model":       model,
		"messages":    messages,
		"temperature": 0.7,
		"max_tokens":  1024,
		"stream":      false,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := aiChatPost(ctx, client, key, provider, body)
	if err != nil {
		logWarn("machines", "AI request failed: %v", err)
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		logWarn("machines", "AI status %d: %s", resp.StatusCode, string(raw))
		return nil, false
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, false
	}
	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &completion); err != nil || len(completion.Choices) == 0 {
		return nil, false
	}
	content := strings.TrimSpace(completion.Choices[0].Message.Content)
	// Extract JSON object.
	start := strings.Index(content, "{")
	end := strings.LastIndex(content, "}")
	if start < 0 || end <= start {
		return nil, false
	}
	content = content[start : end+1]

	return machinesParseScene(content)
}

// machinesParseScene turns the model's {"bodies": [...]} JSON into bodies.
// Counts, sizes and coordinates are bounded, so a bad answer cannot freeze
// the solver or the drawing code.
func machinesParseScene(content string) ([]machinesBody, bool) {
	var scene struct {
		Bodies []struct {
			Shape    string  `json:"shape"`
			X        float64 `json:"x"`
			Y        float64 `json:"y"`
			W        float64 `json:"w"`
			H        float64 `json:"h"`
			R        float64 `json:"r"`
			Angle    float64 `json:"angle"`
			Pinned   bool    `json:"pinned"`
			Color    string  `json:"color"`
			Material int     `json:"material"`
		} `json:"bodies"`
	}
	if err := json.Unmarshal([]byte(content), &scene); err != nil || len(scene.Bodies) == 0 {
		return nil, false
	}

	finite := func(v float64) float64 {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0
		}
		return v
	}
	clamp := func(v, lo, hi float64) float64 {
		return math.Max(lo, math.Min(hi, v))
	}

	bodies := make([]machinesBody, 0, len(scene.Bodies))
	for _, b := range scene.Bodies {
		if len(bodies) >= machinesMaxBodies {
			break
		}
		body := machinesBody{}
		shape := strings.ToLower(strings.TrimSpace(b.Shape))
		switch shape {
		case "circle", "ball", "sphere":
			body.box = false
			r := finite(b.R)
			if r <= 0 {
				r = 20
			}
			body.r = clamp(r, 4, 150)
			body.x, body.y = finite(b.X), finite(b.Y)
		default:
			body.box = true
			w, h := finite(b.W), finite(b.H)
			if w <= 0 {
				w = 50
			}
			if h <= 0 {
				h = 50
			}
			body.w, body.h = clamp(w, 10, 400), clamp(h, 10, 400)
			body.x, body.y = finite(b.X), finite(b.Y)
			body.angle = math.Mod(finite(b.Angle), 2*math.Pi)
		}
		body.pinned = b.Pinned
		body.material = machinesClampMaterial(b.Material)
		if b.Color != "" {
			body.color = machinesParseColor(b.Color)
		} else {
			body.color = machinesColorAt(len(bodies))
		}
		bodies = append(bodies, body)
	}
	if len(bodies) == 0 {
		return nil, false
	}
	return bodies, true
}

func machinesParseColor(s string) sdl.Color {
	// support #RRGGBB and RRGGBB
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "#")
	s = strings.TrimPrefix(s, "0x")
	s = strings.TrimPrefix(s, "0X")
	if len(s) == 6 {
		if v, err := strconv.ParseUint(s, 16, 32); err == nil {
			return sdl.Color{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}
		}
	}
	return sdl.Color{R: 120, G: 180, B: 255, A: 255}
}

var (
	machinesPromptCountRE  = lazyRegexp(`(\d+)\s*(boxes|box|cubes?|squares?|blocks?|balls?|circles?|spheres?)`)
	machinesPromptDigitsRE = lazyRegexp(`\d+`)
)

// machinesPromptCounts reads "5 boxes", "2 balls" and similar counts from a
// prompt. -1 means the prompt did not give a count for that shape.
func machinesPromptCounts(p string) (boxes, balls int) {
	boxes, balls = -1, -1
	for _, m := range machinesPromptCountRE.FindAllStringSubmatch(p, -1) {
		n, err := strconv.Atoi(m[1])
		if err != nil || n < 0 {
			continue
		}
		if n > machinesMaxBodies {
			n = machinesMaxBodies
		}
		switch w := m[2]; {
		case strings.HasPrefix(w, "box"), strings.HasPrefix(w, "cube"),
			strings.HasPrefix(w, "square"), strings.HasPrefix(w, "block"):
			boxes = n
		default:
			balls = n
		}
	}
	return boxes, balls
}

// machinesAIGenerateLocal builds a scene without an AI key: it reads the shape
// counts ("5 boxes and 2 balls") and the layout words (tower, stack, wall, row)
// from the prompt.
func machinesAIGenerateLocal(prompt string) {
	p := strings.ToLower(strings.TrimSpace(prompt))
	if p == "" {
		p = machinesAIPrompt
	}
	machinesClear()

	boxes, balls := machinesPromptCounts(p)
	mentionsBalls := strings.Contains(p, "ball") || strings.Contains(p, "circle") || strings.Contains(p, "sphere")
	mentionsBoxes := strings.Contains(p, "box") || strings.Contains(p, "square") || strings.Contains(p, "cube") || strings.Contains(p, "block")
	if boxes < 0 && balls < 0 {
		n := 4
		if m := machinesPromptDigitsRE.FindString(p); m != "" {
			if v, err := strconv.Atoi(m); err == nil && v > 0 && v <= machinesMaxBodies {
				n = v
			}
		}
		if mentionsBalls && !mentionsBoxes {
			balls = n
		} else {
			boxes = n
		}
	} else {
		if boxes < 0 {
			boxes = 0
		}
		if balls < 0 {
			balls = 0
		}
		if boxes == 0 && balls == 0 {
			boxes = 4
		}
	}
	if boxes > machinesMaxBodies {
		boxes = machinesMaxBodies
	}
	if balls > machinesMaxBodies-boxes {
		balls = machinesMaxBodies - boxes
	}
	if balls < 0 {
		balls = 0
	}

	tower := strings.Contains(p, "tower") || strings.Contains(p, "stack") || strings.Contains(p, "pile")
	wall := strings.Contains(p, "wall") || strings.Contains(p, "row") || strings.Contains(p, "line")
	pyramid := strings.Contains(p, "pyramid") || strings.Contains(p, "triangle")
	arch := strings.Contains(p, "arch") || strings.Contains(p, "gate")
	bridge := strings.Contains(p, "bridge")
	domino := strings.Contains(p, "domino")
	seesaw := strings.Contains(p, "seesaw") || strings.Contains(p, "balance")
	ground := machinesGround()
	boxSize := 50.0
	blockTop := ground
	plankW := 0.0

	if seesaw {
		// A pinned triangular-ish fulcrum and a loose plank: drop balls on
		// opposite ends to tip it.
		fulcrumW, fulcrumH := 36.0, 36.0
		plankW, plankH := math.Min(360.0, float64(screenWidth)-100), 16.0
		machinesBodies = append(machinesBodies, machinesBody{
			x: float64(screenWidth)/2 - fulcrumW/2, y: ground - fulcrumH,
			w: fulcrumW, h: fulcrumH, box: true, pinned: true, color: machinesColorAt(0),
		})
		machinesBodies = append(machinesBodies, machinesBody{
			x: float64(screenWidth)/2 - plankW/2, y: ground - fulcrumH - plankH,
			w: plankW, h: plankH, box: true, color: machinesColorAt(1),
		})
		blockTop = ground - fulcrumH - plankH
	}

	if boxes > 0 && !seesaw {
		switch {
		case domino:
			// Tall thin tiles spaced closer than their height, so a nudge
			// starts a chain reaction.
			w := 18.0
			h := 56.0
			gap := w * 0.45
			if max := (float64(screenWidth) - 60 - float64(boxes-1)*gap) / float64(boxes); max < w {
				w = math.Max(6, max)
				h = w * 3.1
				gap = w * 0.45
			}
			span := float64(boxes)*w + float64(boxes-1)*gap
			startX := (float64(screenWidth) - span) / 2
			if startX < 20 {
				startX = 20
			}
			for i := 0; i < boxes; i++ {
				machinesBodies = append(machinesBodies, machinesBody{
					x: startX + float64(i)*(w+gap), y: ground - h,
					w: w, h: h, box: true, color: machinesColorAt(i),
				})
			}
			blockTop = ground - h
		case pyramid:
			// Bottom row holds the widest count, each row above one shorter.
			rows := int(math.Ceil((math.Sqrt(1+8*float64(boxes)) - 1) / 2))
			if rows < 1 {
				rows = 1
			}
			bottomCount := rows
			if max := (ground - 20) / float64(rows); max < boxSize {
				boxSize = math.Max(18, max)
			}
			if max := (float64(screenWidth) - 80) / float64(bottomCount); max < boxSize {
				boxSize = math.Max(14, max)
			}
			placed := 0
			for row := 0; placed < boxes; row++ {
				count := bottomCount - row
				if count < 1 || placed+count > boxes {
					count = boxes - placed
				}
				if count <= 0 {
					break
				}
				startX := (float64(screenWidth) - float64(count)*boxSize) / 2
				y := ground - boxSize - float64(row)*boxSize
				for col := 0; col < count; col++ {
					machinesBodies = append(machinesBodies, machinesBody{
						x: startX + float64(col)*boxSize, y: y, w: boxSize, h: boxSize,
						box: true, color: machinesColorAt(placed),
					})
					placed++
				}
			}
			blockTop = ground - float64(rows)*boxSize
		case arch && boxes >= 4:
			perSide := boxes / 4
			if perSide < 1 {
				perSide = 1
			}
			lintel := boxes - 2*perSide
			if lintel < 1 {
				perSide = (boxes - 1) / 2
				lintel = boxes - 2*perSide
			}
			if perSide < 1 {
				perSide, lintel = 1, boxes-2
			}
			opening := 40.0
			totalW := float64(2*perSide+lintel)*boxSize + opening
			if max := (float64(screenWidth) - 80 - opening) / float64(2*perSide+lintel); max < boxSize {
				boxSize = math.Max(14, max)
				totalW = float64(2*perSide+lintel)*boxSize + opening
			}
			if max := (ground - 20) / float64(perSide+1); max < boxSize {
				boxSize = math.Max(14, max)
				totalW = float64(2*perSide+lintel)*boxSize + opening
			}
			startX := (float64(screenWidth) - totalW) / 2
			if startX < 20 {
				startX = 20
			}
			idx := 0
			for side := 0; side < 2; side++ {
				for k := 0; k < perSide; k++ {
					x := startX
					if side == 1 {
						x = startX + float64(perSide+lintel)*boxSize + opening
					}
					machinesBodies = append(machinesBodies, machinesBody{
						x: x, y: ground - boxSize - float64(k)*boxSize, w: boxSize, h: boxSize,
						box: true, pinned: true, color: machinesColorAt(idx),
					})
					idx++
				}
			}
			topY := ground - boxSize - float64(perSide)*boxSize
			for i := 0; i < lintel; i++ {
				machinesBodies = append(machinesBodies, machinesBody{
					x: startX + float64(perSide+i)*boxSize, y: topY, w: boxSize, h: boxSize,
					box: true, color: machinesColorAt(idx),
				})
				idx++
			}
			blockTop = topY
		case bridge && boxes >= 3:
			deck := boxes - 2
			if max := (float64(screenWidth) - 80) / float64(boxes); max < boxSize {
				boxSize = math.Max(14, max)
			}
			if max := (ground - 20) / 2; max < boxSize {
				boxSize = math.Max(14, max)
			}
			startX := (float64(screenWidth) - float64(boxes)*boxSize) / 2
			if startX < 20 {
				startX = 20
			}
			machinesBodies = append(machinesBodies, machinesBody{
				x: startX, y: ground - boxSize, w: boxSize, h: boxSize,
				box: true, pinned: true, color: machinesColorAt(0),
			})
			deckY := ground - 2*boxSize
			for i := 0; i < deck; i++ {
				machinesBodies = append(machinesBodies, machinesBody{
					x: startX + float64(i+1)*boxSize, y: deckY, w: boxSize, h: boxSize,
					box: true, color: machinesColorAt(i + 1),
				})
			}
			machinesBodies = append(machinesBodies, machinesBody{
				x: startX + float64(boxes-1)*boxSize, y: ground - boxSize, w: boxSize, h: boxSize,
				box: true, pinned: true, color: machinesColorAt(boxes - 1),
			})
			blockTop = deckY
		case tower:
			// Keep the tower below the ceiling.
			if max := (ground - 20) / float64(boxes); max < boxSize {
				boxSize = math.Max(18, max)
			}
			x := float64(screenWidth)/2 - boxSize/2
			for i := 0; i < boxes; i++ {
				machinesBodies = append(machinesBodies, machinesBody{
					x: x, y: ground - boxSize - float64(i)*boxSize, w: boxSize, h: boxSize,
					box: true, color: machinesColorAt(i),
				})
			}
			blockTop = ground - float64(boxes)*boxSize
		case wall:
			if max := (float64(screenWidth) - 80) / float64(boxes); max < boxSize {
				boxSize = math.Max(14, max)
			}
			totalW := float64(boxes) * boxSize
			startX := (float64(screenWidth) - totalW) / 2
			if startX < 20 {
				startX = 20
			}
			for i := 0; i < boxes; i++ {
				machinesBodies = append(machinesBodies, machinesBody{
					x: startX + float64(i)*boxSize, y: ground - boxSize, w: boxSize, h: boxSize,
					box: true, color: machinesColorAt(i),
				})
			}
			blockTop = ground - boxSize
		default:
			cols := int(math.Ceil(math.Sqrt(float64(boxes))))
			if cols > 6 {
				cols = 6
			}
			if cols < 1 {
				cols = 1
			}
			rows := (boxes + cols - 1) / cols
			const gap = 16.0
			totalW := float64(cols)*boxSize + float64(cols-1)*gap
			startX := (float64(screenWidth) - totalW) / 2
			if startX < 20 {
				startX = 20
			}
			for i := 0; i < boxes; i++ {
				col := i % cols
				row := i / cols
				machinesBodies = append(machinesBodies, machinesBody{
					x: startX + float64(col)*(boxSize+gap),
					y: ground - boxSize - float64(rows-1-row)*(boxSize+gap),
					w: boxSize, h: boxSize, box: true, color: machinesColorAt(i),
				})
			}
			blockTop = ground - float64(rows)*boxSize - float64(rows-1)*gap
		}
	}

	if balls > 0 && seesaw {
		const r = 20.0
		for i := 0; i < balls && len(machinesBodies) < machinesMaxBodies; i++ {
			side := -1.0
			if i%2 == 1 {
				side = 1
			}
			offset := (plankW/2 - 40) * side
			machinesBodies = append(machinesBodies, machinesBody{
				r: r, box: false, color: machinesColorAt(i + 1),
				x: float64(screenWidth)/2 + offset - r,
				y: blockTop - r - 24 - float64(i/2)*(2*r+12),
			})
		}
	} else if balls > 0 {
		const r = 20.0
		cols := balls
		if cols > 8 {
			cols = 8
		}
		spacing := 2*r + 12
		totalW := float64(cols-1)*spacing + 2*r
		startX := (float64(screenWidth) - totalW) / 2
		if startX < 20 {
			startX = 20
		}
		topY := blockTop - r
		for i := 0; i < balls; i++ {
			row := i / cols
			col := i % cols
			machinesBodies = append(machinesBodies, machinesBody{
				r: r, box: false, color: machinesColorAt(i + 1),
				x: startX + r + float64(col)*spacing,
				y: topY - float64(row)*spacing,
			})
		}
	}
	machinesFitAllInBounds(ground)
	machinesLastTick = 0
	machinesAccumMS = 0
}

// machinesFitAllInBounds keeps every body inside the board.
func machinesFitAllInBounds(ground float64) {
	for i := range machinesBodies {
		machinesFitInBounds(&machinesBodies[i], ground)
	}
}

type machinesScene struct{ sceneBase }

func (machinesScene) render(r *sdl.Renderer, c *Config) bool {
	// When the global (whole-UI) anaglyph is on, the whole frame is already
	// composited as red-cyan, so Machines just renders normally. Machines
	// does its own anaglyph only when the global is off but its own flag is on.
	if anaglyphEnabled(c) {
		renderMachines(r, c)
		return true
	}
	if !machinesAnaglyphEnabled(c) || screenWidth <= 0 || screenHeight <= 0 {
		renderMachines(r, c)
		return true
	}
	// Render the sandbox to a texture, then composite it as red-cyan.
	if machinesAnaglyphTex == nil || machinesAnaglyphW != screenWidth || machinesAnaglyphH != screenHeight {
		if machinesAnaglyphTex != nil {
			machinesAnaglyphTex.Destroy()
		}
		tex, err := r.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_TARGET, screenWidth, screenHeight)
		if err != nil {
			renderMachines(r, c)
			return true
		}
		machinesAnaglyphTex = tex
		machinesAnaglyphW = screenWidth
		machinesAnaglyphH = screenHeight
	}
	if err := r.SetRenderTarget(machinesAnaglyphTex); err != nil {
		renderMachines(r, c)
		return true
	}
	r.SetDrawColor(0, 0, 0, 255)
	r.Clear()
	renderMachines(r, c)
	if err := r.SetRenderTarget(nil); err != nil {
		return true
	}
	r.SetDrawColor(0, 0, 0, 255)
	r.Clear()
	off := anaglyphOffsetForConfig(screenWidth, c)
	eyeW := screenWidth - 2*off
	if eyeW < 1 {
		eyeW = 1
	}
	leftX := (screenWidth-eyeW)/2 - off
	rightX := (screenWidth-eyeW)/2 + off
	// Add both eyes onto black. The blend mode belongs to the texture: the
	// renderer's draw blend mode does not apply to Copy, so without this the
	// second eye overwrites the first.
	machinesAnaglyphTex.SetBlendMode(sdl.BLENDMODE_ADD)
	machinesAnaglyphTex.SetColorMod(255, 0, 0)
	r.Copy(machinesAnaglyphTex, nil, &sdl.Rect{X: leftX, Y: 0, W: eyeW, H: screenHeight})
	machinesAnaglyphTex.SetColorMod(0, 255, 255)
	r.Copy(machinesAnaglyphTex, nil, &sdl.Rect{X: rightX, Y: 0, W: eyeW, H: screenHeight})
	machinesAnaglyphTex.SetColorMod(255, 255, 255)
	return true
}

func (machinesScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN {
		return true
	}
	// Toggles, resets and navigation act once per press; holding the key must
	// not repeat them.
	if e.Repeat != 0 {
		switch e.Keysym.Sym {
		case sdl.K_p, sdl.K_g, sdl.K_r, sdl.K_c, sdl.K_f, sdl.K_i, sdl.K_o, sdl.K_m,
			sdl.K_z, sdl.K_y, sdl.K_k, sdl.K_j, sdl.K_u, sdl.K_v, sdl.K_n, sdl.K_h,
			sdl.K_t, sdl.K_F5, sdl.K_F9, sdl.K_1, sdl.K_2,
			sdl.K_TAB, sdl.K_ESCAPE, sdl.K_BACKSPACE, sdl.K_b:
			return true
		}
	}
	if machinesPanelOpen {
		machinesPanelKey(e)
		return true
	}
	switch e.Keysym.Sym {
	case sdl.K_m:
		machinesOpenPanel()
	case sdl.K_LEFT, sdl.K_a:
		machinesMoveSelected(-4, 0)
	case sdl.K_RIGHT, sdl.K_d:
		machinesMoveSelected(4, 0)
	case sdl.K_UP, sdl.K_w:
		machinesMoveSelected(0, -4)
	case sdl.K_DOWN, sdl.K_s:
		machinesMoveSelected(0, 4)
	case sdl.K_SPACE, sdl.K_RETURN:
		machinesSpawn()
	case sdl.K_p:
		machinesPaused = !machinesPaused
	case sdl.K_g:
		machinesToggleGravity()
	case sdl.K_DELETE, sdl.K_x:
		machinesDeleteSelected()
	case sdl.K_c:
		machinesClear()
	case sdl.K_q:
		machinesRotateSelected(-0.2)
	case sdl.K_e:
		machinesRotateSelected(0.2)
	case sdl.K_f:
		machinesTogglePin()
	case sdl.K_z:
		if !machinesUndo() {
			ShowToast("Nothing to undo", ToastKindInfo)
		}
	case sdl.K_y:
		if !machinesRedo() {
			ShowToast("Nothing to redo", ToastKindInfo)
		}
	case sdl.K_h:
		machinesBlastAtPointer()
	case sdl.K_1:
		machinesNextFunScene()
	case sdl.K_2:
		machinesToggleHoop()
	case sdl.K_n:
		dir := 1
		if e.Keysym.Mod&sdl.KMOD_SHIFT != 0 {
			dir = -1
		}
		machinesCycleMaterial(dir)
	case sdl.K_k:
		machinesShake()
	case sdl.K_j:
		rope := machinesLinkMode == machinesLinkRope || e.Keysym.Mod&sdl.KMOD_SHIFT != 0
		machinesLinkSelected(rope)
	case sdl.K_u:
		machinesUnlinkSelected()
	case sdl.K_v:
		machinesDuplicateSelected()
	case sdl.K_t:
		machinesOpenPromptKeyboard()
	case sdl.K_F5:
		if machinesSaveScene(c) {
			ShowToast("Machines scene saved", ToastKindInfo)
		} else {
			ShowToast("No config to save the scene to", ToastKindInfo)
		}
	case sdl.K_F9:
		if machinesLoadScene(c) {
			ShowToast("Machines scene loaded", ToastKindInfo)
		} else {
			ShowToast("No saved Machines scene yet", ToastKindInfo)
		}
	case sdl.K_TAB:
		if len(machinesBodies) > 0 {
			machinesSelected = (machinesSelected + 1) % len(machinesBodies)
		}
	case sdl.K_r:
		machinesReset()
	case sdl.K_i:
		machinesAIGenerate(machinesAIPrompt)
	case sdl.K_o:
		machinesAIPromptIndex = (machinesAIPromptIndex + 1) % len(machinesAIPrompts)
		machinesAIPrompt = machinesAIPrompts[machinesAIPromptIndex]
		ShowToast("AI prompt: "+machinesAIPrompt, ToastKindInfo)
	case sdl.K_ESCAPE, sdl.K_BACKSPACE, sdl.K_b:
		goBackScene(c)
	default:
		return true
	}
	return true
}

func (machinesScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return false
	}
	if machinesPanelOpen {
		machinesPanelPad(e.Button)
		return true
	}
	// The action bar has pad focus: D-pad picks a button, A activates it,
	// B or Guide hands the D-pad back to the board.
	if machinesQuickBarOpen {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_LEFT, sdl.CONTROLLER_BUTTON_DPAD_UP:
			machinesBarMove(-1)
			return true
		case sdl.CONTROLLER_BUTTON_DPAD_RIGHT, sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			machinesBarMove(1)
			return true
		case sdl.CONTROLLER_BUTTON_A:
			machinesBarActivate(machinesQuickBarIndex)
			return true
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_GUIDE:
			machinesQuickBarOpen = false
			return true
		}
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_BACK:
		machinesOpenPanel()
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		machinesMoveSelected(-4, 0)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		machinesMoveSelected(4, 0)
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		machinesMoveSelected(0, -4)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		machinesMoveSelected(0, 4)
	case sdl.CONTROLLER_BUTTON_A:
		machinesSpawn()
	case sdl.CONTROLLER_BUTTON_X:
		machinesDeleteSelected()
	case sdl.CONTROLLER_BUTTON_Y:
		machinesPaused = !machinesPaused
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		machinesRotateSelected(-0.2)
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		machinesRotateSelected(0.2)
	case sdl.CONTROLLER_BUTTON_LEFTSTICK:
		machinesTogglePin()
	case sdl.CONTROLLER_BUTTON_RIGHTSTICK:
		machinesToggleGravity()
	case sdl.CONTROLLER_BUTTON_GUIDE:
		machinesQuickBarOpen = true
	case sdl.CONTROLLER_BUTTON_START:
		machinesReset()
	case sdl.CONTROLLER_BUTTON_B:
		goBackScene(c)
	default:
		return false
	}
	return true
}

func init() {
	machinesReset()
	registerScene(machinesScene{sceneBase{name: machinesSceneName}})
}
