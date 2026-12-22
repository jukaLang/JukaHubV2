package main

// lightgun_aim.go — the device-free half of the light gun: the engine that
// turns the pad's evdev events into the gun mouse's events, and the aim maths
// the practice target in the settings uses too, so the speed and the area
// feel the same there as in the game.
//
// Two ways to aim:
//
//   - Move: the stick's tilt is the crosshair's speed, on the in-app
//     pointer's curve (vcursorCurve) up to the game's speed setting. A device
//     without sticks (the Brick family) aims this way with the D-pad and its
//     speed ramp.
//   - Point: the stick's position is a spot in the aim area — at rest the
//     middle, pushed all the way an edge (the round stick is stretched to the
//     area's square corners). The mouse is relative, so the engine keeps
//     where the pointer is: an anchor pushes it far past the top-left corner
//     (SDL keeps a pointer inside its window), and every move after that is
//     counted. A light smoothing takes the stick's jitter out.
//
// The trigger and reload are the left and right mouse buttons, from R1 / L1
// or R2 / L2 (a key on some pads, an axis on the TrimUI's: latched like the
// games mouse's wheel triggers). The R shoulder that does not fire (R2 when
// R1 fires, R1 when R2 does) asks for an anchor and the crosshair back in the
// middle of the area; so does R3 where the sticks click, which the original
// Smart Pro's do not (stickclicks.go).

import (
	"math"
	"time"
)

// The pad buttons the gun reads besides the ones vcursor_evdev.go names
// (input-event-codes.h).
const (
	lightgunBtnTL2    = 0x138
	lightgunBtnTR2    = 0x139
	lightgunBtnThumbR = 0x13e
	// lightgunAnchorPush is how far the anchor pushes up and left, in counts:
	// past the top-left corner from anywhere on any panel.
	lightgunAnchorPush = 8000
	// lightgunPointSmooth is the Point target's smoothing time constant.
	lightgunPointSmooth = 0.03
)

// lightgunRecoilPulse is the buzz of one shot (the game's and the practice
// target's): longer than a navigation tick, so it is never skipped as one.
var lightgunRecoilPulse = hapticPulse{strength: 0.55, ms: 32}

// lightgunSpeeds are the Move speeds at full tilt, panel pixels per second:
// the 1280-wide Smart Pro screen crossed in about 4, 2.7, 1.8, 1.35 and 1 s.
var lightgunSpeeds = [lightgunSpeedMax]float64{320, 480, 700, 950, 1280}

// lightgunSpeedPx is a speed setting in pixels per second.
func lightgunSpeedPx(speed int) float64 {
	if speed < lightgunSpeedMin || speed > lightgunSpeedMax {
		speed = lightgunSpeedDefault
	}
	return lightgunSpeeds[speed-1]
}

// lightgunAimParams is what the engine needs, read on the main thread when
// the gun is made: the game's settings, the right stick's calibration,
// whether the device has sticks, and the panel's size in pixels.
type lightgunAimParams struct {
	Set    lightgunSettings
	CalR   stickCal
	Sticks bool
	W, H   int
}

// lightgunSessionParams is one launch's gun.
type lightgunSessionParams struct {
	Path   string
	Recoil bool
	Aim    lightgunAimParams
}

// lightgunArea is the aim area for Point on a w × h screen: x, y, width and
// height in pixels. "picture" is a 4:3 picture as tall as the screen in its
// middle (narrower screens: as wide). Pure.
func lightgunArea(s lightgunSettings, w, h float64) (float64, float64, float64, float64) {
	switch s.Area {
	case "full":
		return 0, 0, w, h
	case "custom":
		aw, ah := w*float64(s.AreaW)/100, h*float64(s.AreaH)/100
		cx, cy := w/2+w*float64(s.AreaX)/100, h/2+h*float64(s.AreaY)/100
		x := clampFloat(cx-aw/2, 0, math.Max(0, w-aw))
		y := clampFloat(cy-ah/2, 0, math.Max(0, h-ah))
		return x, y, aw, ah
	}
	aw, ah := h*4/3, h
	if aw > w {
		aw, ah = w, w*3/4
	}
	return (w - aw) / 2, (h - ah) / 2, aw, ah
}

// lightgunSquare stretches a stick position inside the unit circle onto the
// unit square, so pushing a diagonal reaches the area's corner. Pure.
func lightgunSquare(x, y float64) (float64, float64) {
	m := math.Hypot(x, y)
	big := math.Max(math.Abs(x), math.Abs(y))
	if m == 0 || big == 0 {
		return 0, 0
	}
	k := m / big
	return clampFloat(x*k, -1, 1), clampFloat(y*k, -1, 1)
}

// lightgunPointSpot is where Point puts the crosshair for a calibrated stick
// position, in a w × h screen's pixels. Pure.
func lightgunPointSpot(s lightgunSettings, sx, sy, w, h float64) (float64, float64) {
	ax, ay, aw, ah := lightgunArea(s, w, h)
	qx, qy := lightgunSquare(sx, sy)
	x := ax + aw/2 + qx*aw/2
	y := ay + ah/2 + qy*ah/2
	return clampFloat(x, ax, ax+aw-1), clampFloat(y, ay, ay+ah-1)
}

// lightgunMoveVelocity is Move's velocity for a calibrated stick position,
// pixels per second. Pure.
func lightgunMoveVelocity(s lightgunSettings, sx, sy float64) (float64, float64) {
	m := math.Hypot(sx, sy)
	if m < vcursorCreep {
		return 0, 0
	}
	k := vcursorCurve(math.Min(m, 1)) / m * lightgunSpeedPx(s.Speed)
	return sx * k, sy * k
}

// lightgunDpadVelocity is Move's velocity from a held D-pad (dx, dy each -1,
// 0 or 1): the in-app pointer's ramp, scaled to the game's speed. Pure.
func lightgunDpadVelocity(s lightgunSettings, dx, dy int, held time.Duration) (float64, float64) {
	vx, vy := vcursorDpadVelocity(dx, dy, held)
	k := lightgunSpeedPx(s.Speed) / vcursorMaxSpeed
	return vx * k, vy * k
}

// lightgunEngine turns pad events into the gun mouse's events. It does no
// I/O: the session feeds it what it read and writes what it returns.
type lightgunEngine struct {
	p      lightgunAimParams
	ranges [18]evdevAbsRange
	abs    [18]int32
	keys   [16]bool
	// latch is the R2 / L2 axis read as a button (index 0 L2, 1 R2).
	latch [2]bool
	// btn is the mouse's left (trigger) and right (reload) button held.
	btn [2]bool
	// recenter: R3 or the spare R shoulder was pressed; the session anchors.
	// spare is that shoulder held at the last tick (a press is its going down).
	recenter bool
	spare    bool
	// shot: the trigger went down this tick (the recoil buzz).
	shot bool
	// pos is where the pointer is, once an anchor made it known; centre
	// asks the next tick to move it to the middle of the aim area.
	pos    [2]float64
	known  bool
	centre bool
	// aim is Point's smoothed target; acc the motion not sent yet.
	aim    [2]float64
	acc    [2]float64
	dpadAt time.Time
	last   time.Time
}

// lightgunSpareShoulder is the R shoulder the trigger leaves free ("r2" when
// R1 fires, "r1" when R2 does): it puts the crosshair back in the middle, the
// job R3 has where the sticks click. Pure.
func lightgunSpareShoulder(s lightgunSettings) string {
	if s.Trigger == "r2" {
		return "r1"
	}
	return "r2"
}
