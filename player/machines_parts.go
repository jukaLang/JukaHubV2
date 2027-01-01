package main

// machines_parts.go — contraption parts and tactile feedback for Machines:
// per-body materials, a movable attract/repel field, blast impulses, impact
// sparks and throttled haptics. The solver and drawing live in machines.go;
// the settings panel lives in machines_config.go.

import (
	"math"

	"github.com/veandco/go-sdl2/sdl"
)

// --- Materials ---

// Each body carries a material. The default (0) follows the global physics
// settings, so existing scenes keep behaving exactly as before; the other
// materials override bounce, grip and mass individually.
const (
	machinesMatDefault = iota
	machinesMatBouncy
	machinesMatHeavy
	machinesMatIce
	machinesMatSticky
	machinesMatCount
)

var (
	machinesMaterialNames = []string{"Standard", "Bouncy", "Heavy", "Ice", "Sticky"}
	machinesSpawnMaterial = machinesMatDefault
)

func machinesMaterialName(m int) string {
	if m < 0 || m >= len(machinesMaterialNames) {
		return machinesMaterialNames[0]
	}
	return machinesMaterialNames[m]
}

func machinesClampMaterial(m int) int {
	if m < 0 || m >= machinesMatCount {
		return machinesMatDefault
	}
	return m
}

// machinesBodyBounce returns the restitution this body brings to a contact.
func machinesBodyBounce(b *machinesBody) float64 {
	switch b.material {
	case machinesMatBouncy:
		return math.Min(0.98, machinesRest*1.7+0.15)
	case machinesMatHeavy:
		return machinesRest * 0.4
	case machinesMatSticky:
		return machinesRest * 0.15
	default:
		return machinesRest
	}
}

// machinesBodyFriction returns the surface grip this body brings to a contact.
func machinesBodyFriction(b *machinesBody) float64 {
	switch b.material {
	case machinesMatIce:
		return machinesFriction * 0.15
	case machinesMatSticky:
		return math.Min(1, machinesFriction*2+0.3)
	case machinesMatHeavy:
		return math.Min(1, machinesFriction+0.2)
	default:
		return machinesFriction
	}
}

// machinesBodyMassScale is > 1 for heavy bodies (lower inverse mass).
func machinesBodyMassScale(b *machinesBody) float64 {
	if b.material == machinesMatHeavy {
		return 3.0
	}
	if b.material == machinesMatBouncy {
		return 0.65
	}
	return 1.0
}

// machinesDrawMaterialMark adds a small, low-cost cue inside a body so its
// material is legible without opening a menu. Standard bodies get no mark.
func machinesDrawMaterialMark(r *sdl.Renderer, b *machinesBody) {
	if b.material == machinesMatDefault {
		return
	}
	ink := contrastText(b.color)
	r.SetDrawColor(ink.R, ink.G, ink.B, ink.A)
	cx, cy := b.center()
	ix, iy := int32(cx), int32(cy)
	switch b.material {
	case machinesMatBouncy:
		// Hollow ring: a springy ball.
		machinesDrawCircle(r, ix, iy, 4)
	case machinesMatHeavy:
		// Solid riveted core: an anvil.
		box := sdl.Rect{X: ix - 5, Y: iy - 5, W: 10, H: 10}
		r.FillRect(&box)
	case machinesMatIce:
		// Diagonal shine.
		r.DrawLine(ix-5, iy+5, ix+5, iy-5)
		r.DrawLine(ix-1, iy+6, ix+6, iy-1)
	case machinesMatSticky:
		// Four grip dots.
		for _, d := range [4][2]int32{{-5, -5}, {5, -5}, {-5, 5}, {5, 5}} {
			r.DrawLine(ix+d[0], iy+d[1], ix+d[0]+1, iy+d[1])
		}
	}
}

// --- Force field ---

// The field is a 0..4 cycle: off, weak pull, strong pull, weak push, strong
// push. It follows the selected body, so a pinned body becomes a fixed magnet
// and a free body becomes a moving one. With no selection it sits at board
// centre. The source body never feels its own field.
const (
	machinesFieldOff = iota
	machinesFieldPull
	machinesFieldPullStrong
	machinesFieldPush
	machinesFieldPushStrong
	machinesFieldCount
)

const machinesFieldRadius = 185.0

var machinesFieldMode = machinesFieldOff

func machinesClampFieldMode(mode int) int {
	if mode < 0 || mode >= machinesFieldCount {
		return machinesFieldOff
	}
	return mode
}

func machinesFieldName(mode int) string {
	switch mode {
	case machinesFieldPull:
		return "Pull"
	case machinesFieldPullStrong:
		return "Pull ++"
	case machinesFieldPush:
		return "Push"
	case machinesFieldPushStrong:
		return "Push ++"
	default:
		return "Off"
	}
}

// machinesFieldAccel is signed radial acceleration: positive pulls inward,
// negative pushes outward, zero means the field is off.
func machinesFieldAccel(mode int) float64 {
	switch mode {
	case machinesFieldPull:
		return 0.22
	case machinesFieldPullStrong:
		return 0.44
	case machinesFieldPush:
		return -0.22
	case machinesFieldPushStrong:
		return -0.44
	default:
		return 0
	}
}

// machinesFieldCenter returns the field's centre and the body that owns it
// (-1 when no body is selected).
func machinesFieldCenter() (float64, float64, int) {
	if machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
		cx, cy := machinesBodies[machinesSelected].center()
		return cx, cy, machinesSelected
	}
	return float64(screenWidth) / 2, (float64(headerBarHeight()) + machinesGround()) / 2, -1
}

// machinesApplyField accelerates movable bodies inside the field's radius.
// It is called once per physics substep with the substep fraction.
func machinesApplyField(sub float64) {
	accel := machinesFieldAccel(machinesFieldMode)
	if accel == 0 || len(machinesBodies) == 0 {
		return
	}
	fx, fy, source := machinesFieldCenter()
	for i := range machinesBodies {
		if i == source {
			continue
		}
		b := &machinesBodies[i]
		if !b.movable() {
			continue
		}
		cx, cy := b.center()
		dx, dy := cx-fx, cy-fy
		dist := math.Hypot(dx, dy)
		if dist >= machinesFieldRadius || dist < 1e-6 {
			continue
		}
		falloff := 1 - dist/machinesFieldRadius
		// Positive accel pulls inward (against the outward radius vector).
		a := -accel * falloff * sub / math.Sqrt(machinesBodyMassScale(b))
		b.vx += (dx / dist) * a
		b.vy += (dy / dist) * a
	}
}

func machinesDrawDashedCircle(r *sdl.Renderer, cx, cy, radius float64, seg int) {
	const dash = 10.0
	for i := 0; i < seg; i++ {
		a0 := float64(i) * 2 * math.Pi / float64(seg)
		a1 := a0 + dash/radius
		r.DrawLine(int32(cx+math.Cos(a0)*radius), int32(cy+math.Sin(a0)*radius),
			int32(cx+math.Cos(a1)*radius), int32(cy+math.Sin(a1)*radius))
	}
}

func machinesDrawField(r *sdl.Renderer) {
	accel := machinesFieldAccel(machinesFieldMode)
	if accel == 0 {
		return
	}
	fx, fy, _ := machinesFieldCenter()
	base := ColorAccent
	if accel < 0 {
		base = ColorWarning
	}
	ink := machinesBlendColor(base, ColorBackground, 0.45)
	r.SetDrawColor(ink.R, ink.G, ink.B, ink.A)
	for _, rad := range []float64{60, 120, machinesFieldRadius} {
		machinesDrawDashedCircle(r, fx, fy, rad, int(rad/3))
	}
	// Four cardinal arrows show the pull/push direction at a glance.
	sign := 1.0
	if accel < 0 {
		sign = -1.0
	}
	ix, iy := int32(fx), int32(fy)
	for k := 0; k < 4; k++ {
		a := float64(k)*math.Pi/2 + math.Pi/4
		cx, s := math.Cos(a), math.Sin(a)
		outer, inner := 112.0, 96.0
		if sign < 0 {
			outer, inner = 96.0, 112.0
		}
		ox, oy := int32(fx+cx*outer), int32(fy+s*outer)
		tx, ty := int32(fx+cx*inner), int32(fy+s*inner)
		r.DrawLine(ox, oy, tx, ty)
		r.DrawLine(tx, ty, int32(float64(tx)-cx*6-s*4), int32(float64(ty)-s*6+cx*4))
		r.DrawLine(tx, ty, int32(float64(tx)-cx*6+s*4), int32(float64(ty)-s*6-cx*4))
	}
	r.DrawLine(ix-3, iy, ix+3, iy)
	r.DrawLine(ix, iy-3, ix, iy+3)
}

// --- Blast ---

const (
	machinesBlastRadius = 175.0
	machinesBlastForce  = 18.0
	machinesMaxWaves    = 4
)

type machinesWave struct {
	x, y, age float64
}

var machinesWaves []machinesWave

// machinesBlast pushes every movable body away from (x, y), wakes a paused
// board and adds a visible shockwave. It returns the number of bodies pushed.
func machinesBlast(x, y float64) int {
	machinesPaused = false
	affected := 0
	for i := range machinesBodies {
		b := &machinesBodies[i]
		if !b.movable() {
			continue
		}
		cx, cy := b.center()
		dx, dy := cx-x, cy-y
		dist := math.Hypot(dx, dy)
		if dist >= machinesBlastRadius {
			continue
		}
		nx, ny := 0.0, -1.0
		if dist >= 1e-6 {
			nx, ny = dx/dist, dy/dist
		}
		falloff := 1 - dist/machinesBlastRadius
		impulse := machinesBlastForce * falloff / math.Sqrt(machinesBodyMassScale(b))
		b.vx += nx * impulse
		b.vy += ny * impulse
		affected++
	}
	machinesWaves = append(machinesWaves, machinesWave{x: x, y: y})
	if len(machinesWaves) > machinesMaxWaves {
		machinesWaves = machinesWaves[len(machinesWaves)-machinesMaxWaves:]
	}
	machinesMoving = true
	machinesLastTick = 0
	machinesAccumMS = 0
	if affected > 0 {
		machinesQueueHaptic(0.75)
		machinesPlaySfx(bootSfxDig)
	}
	return affected
}

// machinesBlastSelected fires at the selected body (or board centre).
func machinesBlastSelected() int {
	x, y, _ := machinesFieldCenter()
	return machinesBlast(x, y)
}

// machinesBlastAtPointer fires where the mouse last was, falling back to the
// selected body or board centre if the pointer is outside the board.
func machinesBlastAtPointer() int {
	x, y := float64(machinesPointerX), float64(machinesPointerY)
	if machinesPointerX <= 0 || machinesPointerX >= int32(screenWidth) ||
		machinesPointerY <= int32(headerBarHeight()) || machinesPointerY >= int32(machinesGround()) {
		return machinesBlastSelected()
	}
	return machinesBlast(x, y)
}

// machinesCycleMaterial steps the selected body's material, or the material
// used for new bodies when nothing is selected.
func machinesCycleMaterial(dir int) {
	if dir == 0 {
		return
	}
	step := 1
	if dir < 0 {
		step = machinesMatCount - 1
	}
	if machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
		b := &machinesBodies[machinesSelected]
		next := (b.material + step) % machinesMatCount
		if next == b.material {
			return
		}
		machinesPushUndo()
		b.material = next
		ShowToast("Material: "+machinesMaterialName(next), ToastKindInfo)
	} else {
		machinesSpawnMaterial = (machinesSpawnMaterial + step) % machinesMatCount
		ShowToast("Spawn material: "+machinesMaterialName(machinesSpawnMaterial), ToastKindInfo)
	}
	playHaptic(hapticTogglePulse)
}

func machinesDrawWaves(r *sdl.Renderer) {
	if len(machinesWaves) == 0 {
		return
	}
	ink := machinesBlendColor(ColorWarning, ColorBackground, 0.35)
	for _, w := range machinesWaves {
		t := w.age / 0.45
		if t < 0 || t > 1 {
			continue
		}
		c := machinesBlendColor(ink, ColorBackground, t*0.8)
		r.SetDrawColor(c.R, c.G, c.B, c.A)
		machinesDrawCircle(r, int32(w.x), int32(w.y), int32(12+t*machinesBlastRadius))
	}
}

// --- Impact sparks and haptics ---

const (
	machinesMaxSparks      = 64
	machinesSparkThreshold = 3.5
	machinesSparkLife      = 0.30
	machinesSparkHapticMin = 5.5
	machinesHapticGapMS    = 130
)

type machinesSpark struct {
	x, y, vx, vy, life float64
}

var (
	machinesSparks       []machinesSpark
	machinesImpactHaptic float64
	machinesLastHapticMS uint64
	machinesShowSparks   = true
)

// machinesQueueHaptic remembers the strongest impact of the current frame, so
// the render thread can fire at most one vibration per frame.
func machinesQueueHaptic(strength float64) {
	if strength > machinesImpactHaptic {
		machinesImpactHaptic = strength
	}
}

// machinesFlushHaptic plays one throttled pulse for the frame's strongest
// impact or blast. It is called from the frame loop, never from the solver.
func machinesFlushHaptic(now uint64) {
	if machinesImpactHaptic <= 0 {
		return
	}
	strength := machinesImpactHaptic
	machinesImpactHaptic = 0
	if machinesLastHapticMS != 0 && now-machinesLastHapticMS < machinesHapticGapMS {
		return
	}
	machinesLastHapticMS = now
	playHaptic(hapticPulse{strength: float32(strength), ms: 28})
}

// machinesAddSparks emits a few short-lived sparks at a hard contact. Angles
// come from the impact itself rather than rand, so tests stay deterministic.
func machinesAddSparks(x, y, speed, nx, ny float64) {
	if !machinesShowSparks {
		return
	}
	n := int(speed / 3)
	if n < 2 {
		n = 2
	}
	if n > 5 {
		n = 5
	}
	for k := 0; k < n && len(machinesSparks) < machinesMaxSparks; k++ {
		a := math.Atan2(ny, nx) + float64(k)*2.399963 - float64(n)*1.2
		v := 45 + speed*5 + float64(k)*12
		machinesSparks = append(machinesSparks, machinesSpark{
			x: x, y: y,
			vx: math.Cos(a) * v, vy: math.Sin(a) * v,
			life: machinesSparkLife,
		})
	}
}

// machinesAdvanceEffects ages sparks and shockwaves. Effects run on wall-clock
// time so they stay brief even in slow motion.
func machinesAdvanceEffects(dtMS float64) {
	if dtMS <= 0 || dtMS > 250 {
		dtMS = 16
	}
	dt := dtMS / 1000
	kept := machinesSparks[:0]
	for _, s := range machinesSparks {
		s.life -= dt
		if s.life <= 0 {
			continue
		}
		s.x += s.vx * dt
		s.y += s.vy * dt
		s.vy += 120 * dt
		kept = append(kept, s)
	}
	machinesSparks = kept
	waves := machinesWaves[:0]
	for _, w := range machinesWaves {
		w.age += dt
		if w.age <= 0.45 {
			waves = append(waves, w)
		}
	}
	machinesWaves = waves
	machinesAdvanceFunEffects(dt)
}

func machinesDrawSparks(r *sdl.Renderer) {
	if !machinesShowSparks || len(machinesSparks) == 0 {
		return
	}
	for _, s := range machinesSparks {
		fade := 1 - s.life/machinesSparkLife
		c := machinesBlendColor(sdl.Color{R: 255, G: 225, B: 150, A: 255}, ColorBackground, fade)
		r.SetDrawColor(c.R, c.G, c.B, c.A)
		x, y := int32(s.x), int32(s.y)
		r.DrawLine(x, y, int32(s.x-s.vx*0.025), int32(s.y-s.vy*0.025))
	}
}
