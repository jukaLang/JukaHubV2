package main

import (
	"context"
	"encoding/json"
	"fmt"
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
	machinesAnaglyphW  int32
	machinesAnaglyphH  int32
)

const machinesSceneName = "Machines"

type machinesBody struct {
	x, y   float64
	vx, vy float64
	w, h   float64
	r      float64
	angle  float64
	box    bool
	pinned bool
	color  sdl.Color
}

var machinesBodies []machinesBody
var machinesSelected int
// machinesAIPrompt is the text used by the AI generate key (I).
var machinesAIPrompt = "a tower of 5 boxes and 2 balls"
var machinesAIPrompts = []string{
	"a tower of 5 boxes and 2 balls",
	"a wall of 6 boxes",
	"4 boxes and 4 balls",
	"a stack of 8 boxes",
}
var machinesAIPromptIndex int
var machinesPaused bool
var machinesGravity = 0.5

// Pointer state. A left press on a body grabs it and turns mouse motion into
// velocity, so a body can be picked up and thrown; a right press rotates the
// box under the pointer.
var (
	machinesMouseSeen  bool
	machinesMouseLeft  bool
	machinesMouseRight bool
	machinesDragIndex  = -1
	machinesDragOffX   float64
	machinesDragOffY   float64
	machinesDragX      int32
	machinesDragY      int32
)

const (
	machinesRest       = 0.25
	machinesFriction   = 0.25
	machinesSlop       = 0.005
	machinesCorrect    = 0.85
	machinesIterations = 5
)

func machinesReset() {
	machinesBodies = []machinesBody{
		{x: 120, y: 120, w: 60, h: 60, box: true, color: sdl.Color{R: 120, G: 180, B: 255, A: 255}},
		{x: 260, y: 160, w: 40, h: 40, box: true, color: sdl.Color{R: 255, G: 180, B: 120, A: 255}},
		{x: 420, y: 100, r: 24, box: false, color: sdl.Color{R: 180, G: 255, B: 160, A: 255}},
		{x: 520, y: 140, r: 18, box: false, color: sdl.Color{R: 255, G: 160, B: 200, A: 255}},
	}
	machinesSelected = 0
	machinesDragIndex = -1
}

func machinesEnsureScene(config *Config) {
	if config == nil || sceneIndexExact(config, machinesSceneName) >= 0 {
		return
	}
	config.Scenes = append(config.Scenes, SceneConfig{
		Name:        machinesSceneName,
		Icon:        "M",
		Description: "Physics sandbox with boxes and balls",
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

func (b *machinesBody) invMass() float64 {
	if b.pinned {
		return 0
	}
	return 1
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
	if cy-ey < 0 {
		cy = ey
	}
	if cy+ey > ground {
		cy = ground - ey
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
	ex, ey := b.extents()
	hitGround := false
	if !b.box {
		// circle
		if cx-b.r < 0 {
			cx = b.r
			if !b.pinned && b.vx < 0 {
				b.vx = -b.vx * machinesRest
			}
		}
		if cx+b.r > float64(screenWidth) {
			cx = float64(screenWidth) - b.r
			if !b.pinned && b.vx > 0 {
				b.vx = -b.vx * machinesRest
			}
		}
		if cy-b.r < 0 {
			cy = b.r
			if !b.pinned && b.vy < 0 {
				b.vy = -b.vy * machinesRest
			}
		}
		if cy+b.r > ground {
			cy = ground - b.r
			hitGround = true
			if !b.pinned && b.vy > 0 {
				b.vy = -b.vy * machinesRest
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
			if !b.pinned && b.vx < 0 {
				b.vx = -b.vx * machinesRest
			}
		}
		if maxX > float64(screenWidth) {
			cx -= maxX - float64(screenWidth)
			if !b.pinned && b.vx > 0 {
				b.vx = -b.vx * machinesRest
			}
		}
		if minY < 0 {
			cy -= minY
			if !b.pinned && b.vy < 0 {
				b.vy = -b.vy * machinesRest
			}
		}
		if maxY > ground {
			cy -= maxY - ground
			hitGround = true
			if !b.pinned && b.vy > 0 {
				b.vy = -b.vy * machinesRest
				if math.Abs(b.vy) < 0.8 {
					b.vy = 0
				}
			}
		}
		_ = ex
		_ = ey
	}
	if hitGround && !b.pinned {
		b.vx *= 0.94
		if math.Abs(b.vx) < 0.03 {
			b.vx = 0
		}
	}
	b.setCenter(cx, cy)
}

// machinesPointerUpdate reads the mouse and updates selection, dragging and
// right-click rotation. A left drag grabs the body under the pointer and
// throws it with the pointer's velocity on release.
func machinesPointerUpdate() {
	ground := float64(screenHeight) - 80
	mx, my, state := sdl.GetMouseState()
	lx, ly := physicalToLogical(mx, my)
	left := state&sdl.ButtonLMask() != 0
	right := state&sdl.ButtonRMask() != 0
	leftPress := left && !machinesMouseLeft
	rightPress := right && !machinesMouseRight
	machinesMouseSeen = true
	machinesMouseLeft, machinesMouseRight = left, right

	if !left && machinesDragIndex >= 0 {
		machinesDragIndex = -1
	}
	if leftPress {
		if idx := machinesBodyAt(float64(lx), float64(ly)); idx >= 0 {
			machinesSelected = idx
			machinesDragIndex = idx
			cx, cy := machinesBodies[idx].center()
			machinesDragOffX = float64(lx) - cx
			machinesDragOffY = float64(ly) - cy
			machinesDragX, machinesDragY = lx, ly
			machinesBodies[idx].vx, machinesBodies[idx].vy = 0, 0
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
		if machinesDragIndex >= len(machinesBodies) {
			machinesDragIndex = -1
		} else {
			b := &machinesBodies[machinesDragIndex]
			dx := float64(lx - machinesDragX)
			dy := float64(ly - machinesDragY)
			machinesDragX, machinesDragY = lx, ly
			b.setCenter(float64(lx)-machinesDragOffX, float64(ly)-machinesDragOffY)
			const maxV = 60.0
			b.vx = math.Max(-maxV, math.Min(maxV, dx))
			b.vy = math.Max(-maxV, math.Min(maxV, dy))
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
// a pinned body stays fixed while the other is pushed out.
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
	e := machinesRest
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
	maxF := machinesFriction * math.Abs(j)
	jt = math.Max(-maxF, math.Min(maxF, jt))
	a.vx -= tx * jt * invA
	a.vy -= ty * jt * invA
	b.vx += tx * jt * invB
	b.vy += ty * jt * invB
}

// machinesSimulate advances the sandbox in small substeps and solves contacts
// repeatedly, so fast bodies cannot tunnel through each other or the floor.
func machinesSimulate(ground float64) {
	if len(machinesBodies) == 0 {
		return
	}
	maxDisp := 0.0
	for i := range machinesBodies {
		b := &machinesBodies[i]
		if b.pinned || i == machinesDragIndex {
			continue
		}
		if d := math.Hypot(b.vx, b.vy+machinesGravity); d > maxDisp {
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
		for i := range machinesBodies {
			b := &machinesBodies[i]
			if b.pinned || i == machinesDragIndex {
				continue
			}
			b.vy += machinesGravity * sub
			cx, cy := b.center()
			b.setCenter(cx+b.vx*sub, cy+b.vy*sub)
		}
		for iter := 0; iter < 8; iter++ {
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
		if b.pinned || i == machinesDragIndex {
			continue
		}
		b.vx *= 0.99
		if math.Abs(b.vx) < 0.02 {
			b.vx = 0
		}
		if math.Abs(b.vy) < 0.05 {
			b.vy = 0
		}
	}
}

func machinesUpdate() {
	machinesAIDrain()
	machinesPointerUpdate()
	if machinesPaused {
		return
	}
	machinesSimulate(float64(screenHeight) - 80)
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
	minX := int(cx - (hw + hh))
	maxX := int(cx + (hw + hh))
	minY := int(cy - (hw + hh))
	maxY := int(cy + (hw + hh))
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
	machinesUpdate()
	// The sandbox sits on the theme's page, with the grid and the ground line
	// drawn from its border tokens, so a light preset gets a light board with
	// dark rules instead of the fixed dark one.
	renderer.SetDrawColor(ColorBackground.R, ColorBackground.G, ColorBackground.B, 255)
	renderer.Clear()
	renderer.SetDrawColor(ColorBorderSubtle.R, ColorBorderSubtle.G, ColorBorderSubtle.B, 255)
	for x := int32(0); x <= int32(screenWidth); x += 40 {
		renderer.DrawLine(x, 0, x, int32(screenHeight))
	}
	for y := int32(0); y <= int32(screenHeight); y += 40 {
		renderer.DrawLine(0, y, int32(screenWidth), y)
	}
	// Ground line.
	renderer.SetDrawColor(ColorBorderDefault.R, ColorBorderDefault.G, ColorBorderDefault.B, 255)
	ground := int32(screenHeight) - 80
	renderer.DrawLine(0, ground, int32(screenWidth), ground)

	if len(machinesBodies) == 0 {
		if font, _ := getCachedFont(config, "small"); font != nil {
			msg := "No bodies. Press Space or A to spawn one."
			tw, th := measureText(font, msg)
			renderText(renderer, config, font, msg, ColorTextSecondary(),
				(int32(screenWidth)-int32(tw))/2, (int32(screenHeight)-int32(th))/2)
		}
	}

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
	}
	// Small HUD: state and controls summary.
	if font, _ := getCachedFont(config, "small"); font != nil {
		status := "Running"
		if machinesPaused {
			status = "Paused"
		}
		grav := "Gravity on"
		if machinesGravity == 0 {
			grav = "Gravity off"
		}
		hud := status + "  |  " + grav + "  |  Bodies: " + strconv.Itoa(len(machinesBodies))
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
		}
		renderText(renderer, config, font, hud, ColorTextPrimary(), 12, 12)
		// Control hints, wrapped on narrow widths.
		hints := "Arrows/WASD: move  Drag: pick up  Right-click/Q/E: rotate  Space: spawn  I: AI design  Tab: select  F: pin  P: pause  G: gravity  Del/X: delete  C: clear  R: reset  B: back\n" +
			"Pad: D-Pad move  A spawn  X delete  Y pause  L1/R1 rotate  L3 pin  R3 gravity  Start reset  B back"
		lines := wrapTextLinesRaw(font, hints, int32(screenWidth)-24, 4)
		lh := int32(font.Height()) + 2
		baseY := int32(screenHeight) - int32(len(lines))*lh - 16
		for i, line := range lines {
			tw, _ := measureText(font, line)
			renderText(renderer, config, font, line, ColorTextTertiary(), int32(screenWidth)-int32(tw)-12, baseY+int32(i)*lh)
		}
	}
	renderStatusBar(renderer, config)
	renderFooter(renderer, config)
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
	machinesFitInBounds(b, float64(screenHeight)-80)
}

func machinesTogglePin() {
	if machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
		machinesBodies[machinesSelected].pinned = !machinesBodies[machinesSelected].pinned
	}
}

func machinesToggleGravity() {
	if machinesGravity == 0 {
		machinesGravity = 0.5
	} else {
		machinesGravity = 0
	}
}

func machinesMoveSelected(dx, dy float64) {
	if machinesSelected < 0 || machinesSelected >= len(machinesBodies) {
		return
	}
	b := &machinesBodies[machinesSelected]
	b.vx += dx
	b.vy += dy
}

func machinesSpawn() {
	if len(machinesBodies)%2 == 0 {
		machinesBodies = append(machinesBodies, machinesBody{
			x: 100, y: 60, w: 50, h: 50, box: true, color: sdl.Color{R: 200, G: 200, B: 255, A: 255},
		})
	} else {
		machinesBodies = append(machinesBodies, machinesBody{
			x: 100, y: 60, r: 20, box: false, color: sdl.Color{R: 255, G: 220, B: 120, A: 255},
		})
	}
}

// machinesAIGenerate builds a scene from a short text description. It clears the
// current bodies and lays out boxes and balls according to the prompt.
var (
	machinesAIPending   = make(chan []machinesBody, 1)
	machinesAIFallback  = make(chan struct{}, 1)
	machinesAIBusy      atomic.Bool
)

func machinesAIGenerate(prompt string) {
	p := strings.ToLower(strings.TrimSpace(prompt))
	if p == "" {
		p = machinesAIPrompt
	}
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
		if ok {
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
		machinesBodies = machinesBodies[:0]
		machinesSelected = 0
		machinesDragIndex = -1
		machinesBodies = append(machinesBodies, bodies...)
		ground := float64(screenHeight) - 80
		machinesFitAllInBounds(ground)
		ShowToast("AI design generated", ToastKindInfo)
	default:
	}
	select {
	case <-machinesAIFallback:
		machinesAIGenerateLocal(machinesAIPrompt)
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
		"Use a ground at y=" + strconv.Itoa(int(screenHeight)-80) + ". Keep bodies inside 0.." + strconv.Itoa(int(screenWidth)) + " x 0.." + strconv.Itoa(int(screenHeight)) + ". " +
		"Default box 50x50, circle radius 20. No markdown, no prose."

	messages := []map[string]string{
		{"role": "system", "content": system},
		{"role": "user", "content": prompt},
	}
	payload := map[string]any{
		"model":       model,
		"messages":    messages,
		"temperature": 0.7,
		"max_tokens":  1024,
		"stream":       false,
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
func machinesParseScene(content string) ([]machinesBody, bool) {
	var scene struct {
		Bodies []struct {
			Shape  string  `json:"shape"`
			X      float64 `json:"x"`
			Y      float64 `json:"y"`
			W      float64 `json:"w"`
			H      float64 `json:"h"`
			R      float64 `json:"r"`
			Angle  float64 `json:"angle"`
			Pinned bool    `json:"pinned"`
			Color  string  `json:"color"`
		} `json:"bodies"`
	}
	if err := json.Unmarshal([]byte(content), &scene); err != nil || len(scene.Bodies) == 0 {
		return nil, false
	}

	bodies := make([]machinesBody, 0, len(scene.Bodies))
	ground := float64(screenHeight) - 80
	_ = ground
	for _, b := range scene.Bodies {
		body := machinesBody{}
		shape := strings.ToLower(strings.TrimSpace(b.Shape))
		if shape == "circle" || shape == "ball" {
			body.box = false
			if b.R <= 0 {
				b.R = 20
			}
			body.r = b.R
			body.x = b.X
			body.y = b.Y
		} else {
			body.box = true
			if b.W <= 0 {
				b.W = 50
			}
			if b.H <= 0 {
				b.H = 50
			}
			body.w = b.W
			body.h = b.H
			body.x = b.X
			body.y = b.Y
			body.angle = b.Angle
		}
		body.pinned = b.Pinned
		if b.Color != "" {
			body.color = machinesParseColor(b.Color)
		} else if body.box {
			body.color = sdl.Color{R: 120, G: 180, B: 255, A: 255}
		} else {
			body.color = sdl.Color{R: 255, G: 220, B: 120, A: 255}
		}
		bodies = append(bodies, body)
	}
	return bodies, true
}

func machinesParseColor(s string) sdl.Color {
	// support #RRGGBB
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "#") {
		s = s[1:]
	}
	if len(s) == 6 {
		var r, g, b int
		fmt.Sscanf(s, "%02x%02x%02x", &r, &g, &b)
		return sdl.Color{R: uint8(r), G: uint8(g), B: uint8(b), A: 255}
	}
	return sdl.Color{R: 120, G: 180, B: 255, A: 255}
}

func machinesAIGenerateLocal(prompt string) {
	p := strings.ToLower(strings.TrimSpace(prompt))
	if p == "" {
		p = machinesAIPrompt
	}
	machinesBodies = machinesBodies[:0]
	machinesSelected = 0
	machinesDragIndex = -1

	// Extract a count (default 4).
	n := 4
	for i := 0; i < len(p); i++ {
		if p[i] >= '0' && p[i] <= '9' {
			j := i
			for j < len(p) && p[j] >= '0' && p[j] <= '9' {
				j++
			}
			if v, err := strconv.Atoi(p[i:j]); err == nil && v > 0 && v <= 20 {
				n = v
			}
			break
		}
	}

	tower := strings.Contains(p, "tower") || strings.Contains(p, "stack")
	wall := strings.Contains(p, "wall") || strings.Contains(p, "row")
	balls := strings.Contains(p, "ball") || strings.Contains(p, "circle")
	boxes := strings.Contains(p, "box") || strings.Contains(p, "square") || !balls

	ground := float64(screenHeight) - 80
	boxSize := 50.0
	if tower {
		for i := 0; i < n; i++ {
			machinesBodies = append(machinesBodies, machinesBody{
				x: 200, y: ground - boxSize - float64(i)*boxSize, w: boxSize, h: boxSize,
				box: true, color: sdl.Color{R: 120, G: 180, B: 255, A: 255},
			})
		}
	} else if wall {
		for i := 0; i < n; i++ {
			machinesBodies = append(machinesBodies, machinesBody{
				x: 60 + float64(i)*boxSize, y: ground - boxSize, w: boxSize, h: boxSize,
				box: true, color: sdl.Color{R: 200, G: 160, B: 120, A: 255},
			})
		}
	} else {
		// mixed playground
		cols := 3
		for i := 0; i < n; i++ {
			if boxes && (i%2 == 0 || !balls) {
				machinesBodies = append(machinesBodies, machinesBody{
					x: 80 + float64(i%cols)*70, y: ground - boxSize - float64(i/cols)*70,
					w: boxSize, h: boxSize, box: true,
					color: sdl.Color{R: 120, G: 180, B: 255, A: 255},
				})
			} else {
				machinesBodies = append(machinesBodies, machinesBody{
					x: 80 + float64(i%cols)*70, y: ground - 30 - float64(i/cols)*70,
					r: 20, box: false,
					color: sdl.Color{R: 255, G: 220, B: 120, A: 255},
				})
			}
		}
	}
	// add balls if requested and not already added
	if balls && !strings.Contains(p, "box") && !tower && !wall {
		for i := 0; i < n; i++ {
			machinesBodies = append(machinesBodies, machinesBody{
				x: 80 + float64(i)*50, y: ground - 30, r: 18, box: false,
				color: sdl.Color{R: 180, G: 255, B: 160, A: 255},
			})
		}
	}
	machinesFitAllInBounds(ground)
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
	switch e.Keysym.Sym {
	case sdl.K_LEFT, sdl.K_a:
		machinesMoveSelected(-4, 0)
	case sdl.K_RIGHT, sdl.K_d:
		machinesMoveSelected(4, 0)
	case sdl.K_UP, sdl.K_w:
		machinesMoveSelected(0, -4)
	case sdl.K_DOWN, sdl.K_s:
		machinesMoveSelected(0, 4)
	case sdl.K_SPACE:
		machinesSpawn()
	case sdl.K_p:
		machinesPaused = !machinesPaused
	case sdl.K_g:
		machinesToggleGravity()
	case sdl.K_DELETE, sdl.K_x:
		if len(machinesBodies) > 0 && machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
			machinesBodies = append(machinesBodies[:machinesSelected], machinesBodies[machinesSelected+1:]...)
			machinesDragIndex = -1
			if machinesSelected >= len(machinesBodies) {
				machinesSelected = len(machinesBodies) - 1
			}
			if machinesSelected < 0 {
				machinesSelected = 0
			}
		}
	case sdl.K_c:
		machinesBodies = machinesBodies[:0]
		machinesSelected = 0
		machinesDragIndex = -1
	case sdl.K_q:
		machinesRotateSelected(-0.2)
	case sdl.K_e:
		machinesRotateSelected(0.2)
	case sdl.K_f:
		machinesTogglePin()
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
	if e == nil {
		return false
	}
	switch e.Button {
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
		if len(machinesBodies) > 0 && machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
			machinesBodies = append(machinesBodies[:machinesSelected], machinesBodies[machinesSelected+1:]...)
			machinesDragIndex = -1
			if machinesSelected >= len(machinesBodies) {
				machinesSelected = len(machinesBodies) - 1
			}
			if machinesSelected < 0 {
				machinesSelected = 0
			}
		}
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
	case sdl.CONTROLLER_BUTTON_START:
		machinesReset()
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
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
