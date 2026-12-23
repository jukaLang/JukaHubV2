package main

import (
	"math"
	"testing"
)

func TestMachinesRotatedBoxStaysOnFloor(t *testing.T) {
	oldBodies, oldSel, oldPaused, oldGrav := machinesBodies, machinesSelected, machinesPaused, machinesGravity
	defer func() {
		machinesBodies, machinesSelected, machinesPaused, machinesGravity = oldBodies, oldSel, oldPaused, oldGrav
	}()
	machinesPaused = false
	machinesGravity = 0.5
	machinesBodies = []machinesBody{{x: 100, y: 100, w: 60, h: 60, box: true, angle: math.Pi / 4}}
	ground := float64(screenHeight) - 80
	for i := 0; i < 600; i++ {
		machinesSimulate(ground)
	}
	b := &machinesBodies[0]
	cx, cy := b.center()
	ex, ey := b.extents()
	if cx-ex < -0.1 || cx+ex > float64(screenWidth)+0.1 {
		t.Fatalf("rotated box left the side bounds: cx=%v ex=%v", cx, ex)
	}
	if cy+ey > ground+0.05 {
		t.Fatalf("rotated corner went through the floor: bottom=%v ground=%v", cy+ey, ground)
	}
}

func TestMachinesFastBodiesDoNotTunnel(t *testing.T) {
	oldBodies, oldSel, oldPaused, oldGrav := machinesBodies, machinesSelected, machinesPaused, machinesGravity
	defer func() {
		machinesBodies, machinesSelected, machinesPaused, machinesGravity = oldBodies, oldSel, oldPaused, oldGrav
	}()
	machinesBodies = []machinesBody{
		{x: 100, y: 100, r: 20, box: false, vx: 45},
		{x: 300, y: 100, r: 20, box: false},
	}
	ground := float64(screenHeight) - 80
	for i := 0; i < 20; i++ {
		machinesSimulate(ground)
	}
	a, b := machinesBodies[0], machinesBodies[1]
	if a.x > b.x {
		t.Fatalf("fast body tunneled through the other: a.x=%v b.x=%v", a.x, b.x)
	}
	if math.Hypot(a.x-b.x, a.y-b.y) < a.r+b.r-0.5 {
		t.Fatalf("bodies ended up overlapping after impact: dist=%v", math.Hypot(a.x-b.x, a.y-b.y))
	}
}

func TestMachinesCircleInsideBoxIsPushedOut(t *testing.T) {
	oldBodies := machinesBodies
	defer func() { machinesBodies = oldBodies }()
	machinesBodies = []machinesBody{
		{x: 100, y: 100, w: 100, h: 100, box: true, pinned: true},
		{x: 150, y: 150, r: 15, box: false},
	}
	ground := float64(screenHeight) - 80
	for i := 0; i < 30; i++ {
		machinesSimulate(ground)
	}
	box, circ := &machinesBodies[0], &machinesBodies[1]
	nx, ny, pen, hit := machinesCircleBox(circ, box)
	if hit && pen > 0.1 {
		t.Fatalf("circle stayed inside box: n=(%v,%v) pen=%v", nx, ny, pen)
	}
}
