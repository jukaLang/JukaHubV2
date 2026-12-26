package main

// machines_joints.go — springs and ropes between bodies, so the Machines
// sandbox can build pendulums, suspensions, slingshots and cable-stayed
// bridges instead of only piles of loose shapes.

import (
	"math"
	"strconv"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	machinesMaxJoints     = 64
	machinesJointSpringK  = 0.09
	machinesJointRopeK    = 0.14
	machinesJointDamping  = 0.18
	machinesJointMaxForce = 8.0
	machinesLinkSpring    = 0
	machinesLinkRope      = 1
)

// machinesJoint connects two bodies by index. A spring pulls and pushes toward
// rest; a rope only pulls when the bodies are further apart than rest.
type machinesJoint struct {
	a, b  int
	rest  float64
	rope  bool
}

var (
	machinesJoints   []machinesJoint
	machinesLinkMode = machinesLinkSpring
)

func machinesLinkModeName(mode int) string {
	if mode == machinesLinkRope {
		return "Rope"
	}
	return "Spring"
}

// machinesSolveJoints applies spring/rope forces during one physics substep.
// Body indices are validated every step so a stale joint can never panic.
func machinesSolveJoints(sub float64) {
	for _, j := range machinesJoints {
		if j.a < 0 || j.b < 0 || j.a >= len(machinesBodies) || j.b >= len(machinesBodies) || j.a == j.b {
			continue
		}
		a, b := &machinesBodies[j.a], &machinesBodies[j.b]
		ia, ib := a.invMass(), b.invMass()
		total := ia + ib
		if total <= 0 {
			continue
		}
		ax, ay := a.center()
		bx, by := b.center()
		dx, dy := bx-ax, by-ay
		dist := math.Hypot(dx, dy)
		rest := math.Max(1, j.rest)
		if j.rope && dist <= rest || dist < 1e-6 {
			continue
		}
		nx, ny := dx/dist, dy/dist
		k := machinesJointSpringK
		if j.rope {
			k = machinesJointRopeK
		}
		vn := (b.vx-a.vx)*nx + (b.vy-a.vy)*ny
		force := k*(dist-rest) + machinesJointDamping*vn
		force = math.Max(-machinesJointMaxForce, math.Min(machinesJointMaxForce, force))
		impulse := force * sub
		a.vx += nx * impulse * ia
		a.vy += ny * impulse * ia
		b.vx -= nx * impulse * ib
		b.vy -= ny * impulse * ib
	}
}

// machinesLinkSelected joins the selected body to its nearest neighbour. If the
// same link already exists it is removed (J toggles); a different link type
// replaces it.
func machinesLinkSelected(rope bool) bool {
	if machinesSelected < 0 || machinesSelected >= len(machinesBodies) || len(machinesBodies) < 2 {
		return false
	}
	ax, ay := machinesBodies[machinesSelected].center()
	nearest, best := -1, math.Inf(1)
	for i := range machinesBodies {
		if i == machinesSelected {
			continue
		}
		bx, by := machinesBodies[i].center()
		if d := math.Hypot(bx-ax, by-ay); d < best {
			best, nearest = d, i
		}
	}
	if nearest < 0 {
		return false
	}
	// An existing link of the same type toggles off; a different type replaces it.
	kept := machinesJoints[:0]
	sameType := false
	for _, j := range machinesJoints {
		if (j.a == machinesSelected && j.b == nearest) || (j.a == nearest && j.b == machinesSelected) {
			sameType = j.rope == rope
			continue
		}
		kept = append(kept, j)
	}
	machinesPushUndo()
	machinesJoints = append([]machinesJoint(nil), kept...)
	if sameType {
		return false
	}
	if len(machinesJoints) >= machinesMaxJoints {
		ShowToast("Too many links ("+strconv.Itoa(machinesMaxJoints)+")", ToastKindInfo)
		return false
	}
	machinesJoints = append(machinesJoints, machinesJoint{
		a: machinesSelected, b: nearest, rest: math.Max(10, best), rope: rope,
	})
	machinesMoving = true
	machinesLastTick = 0
	return true
}

// machinesUnlinkSelected removes every link attached to the selected body.
func machinesUnlinkSelected() bool {
	if machinesSelected < 0 || machinesSelected >= len(machinesBodies) {
		return false
	}
	kept := machinesJoints[:0]
	changed := false
	for _, j := range machinesJoints {
		if j.a == machinesSelected || j.b == machinesSelected {
			changed = true
			continue
		}
		kept = append(kept, j)
	}
	if !changed {
		return false
	}
	machinesPushUndo()
	machinesJoints = append([]machinesJoint(nil), kept...)
	return true
}

// machinesJointsAfterDelete drops links to a deleted body and shifts the
// remaining indices so they still name the right bodies.
func machinesJointsAfterDelete(idx int) {
	kept := machinesJoints[:0]
	for _, j := range machinesJoints {
		if j.a == idx || j.b == idx {
			continue
		}
		if j.a > idx {
			j.a--
		}
		if j.b > idx {
			j.b--
		}
		kept = append(kept, j)
	}
	machinesJoints = kept
}

// machinesDrawJoints draws springs as coils and ropes as dashed lines behind
// the bodies they connect.
func machinesDrawJoints(renderer *sdl.Renderer) {
	if len(machinesJoints) == 0 {
		return
	}
	c := machinesBlendColor(ColorAccent, ColorBackground, 0.15)
	ropeInk := machinesBlendColor(ColorWarning, ColorBackground, 0.15)
	for _, j := range machinesJoints {
		if j.a < 0 || j.b < 0 || j.a >= len(machinesBodies) || j.b >= len(machinesBodies) || j.a == j.b {
			continue
		}
		ax, ay := machinesBodies[j.a].center()
		bx, by := machinesBodies[j.b].center()
		dx, dy := bx-ax, by-ay
		dist := math.Hypot(dx, dy)
		if dist < 1 {
			continue
		}
		ink := c
		if j.rope {
			ink = ropeInk
		}
		renderer.SetDrawColor(ink.R, ink.G, ink.B, ink.A)
		if j.rope {
			// Dashed segment along the axis; only taut ropes pull.
			const dash = 8.0
			for t := 0.0; t < dist; t += dash * 2 {
				t2 := math.Min(dist, t+dash)
				renderer.DrawLine(int32(ax+dx*t/dist), int32(ay+dy*t/dist),
					int32(ax+dx*t2/dist), int32(ay+dy*t2/dist))
			}
			continue
		}
		// Six-zigzag spring coil perpendicular to the axis.
		nx, ny := -dy/dist, dx/dist
		const coils = 6
		const amp = 5.0
		px, py := ax, ay
		for i := 1; i <= coils*2; i++ {
			t := float64(i) / float64(coils*2+1) * dist
			off := amp
			if i%2 == 0 {
				off = -amp
			}
			x := ax + dx*t/dist + nx*off
			y := ay + dy*t/dist + ny*off
			renderer.DrawLine(int32(px), int32(py), int32(x), int32(y))
			px, py = x, y
		}
		renderer.DrawLine(int32(px), int32(py), int32(bx), int32(by))
	}
}
