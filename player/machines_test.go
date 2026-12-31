package main

import (
	"math"
	"strings"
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

func TestMachinesPromptCountsParsesShapes(t *testing.T) {
	cases := []struct {
		prompt      string
		boxes, ball int
	}{
		{"a tower of 5 boxes and 2 balls", 5, 2},
		{"a wall of 6 boxes", 6, -1},
		{"4 boxes and 4 balls", 4, 4},
		{"a stack of 8 boxes", 8, -1},
		{"3 circles", -1, 3},
		{"something", -1, -1},
	}
	for _, c := range cases {
		boxes, balls := machinesPromptCounts(c.prompt)
		if boxes != c.boxes || balls != c.ball {
			t.Errorf("counts(%q) = %d boxes, %d balls; want %d, %d", c.prompt, boxes, balls, c.boxes, c.ball)
		}
	}
}

func TestMachinesLocalGeneratorHonoursCounts(t *testing.T) {
	oldBodies, oldSel := machinesBodies, machinesSelected
	defer func() { machinesBodies, machinesSelected = oldBodies, oldSel }()
	machinesAIGenerateLocal("a tower of 5 boxes and 2 balls")
	boxes, balls := 0, 0
	ground := machinesGround()
	for i := range machinesBodies {
		b := &machinesBodies[i]
		if b.box {
			boxes++
		} else {
			balls++
		}
		cx, cy := b.center()
		ex, ey := b.extents()
		if cx-ex < -0.1 || cx+ex > float64(screenWidth)+0.1 {
			t.Fatalf("body %d left the side bounds: cx=%v ex=%v", i, cx, ex)
		}
		if cy-ey < -0.1 || cy+ey > ground+0.1 {
			t.Fatalf("body %d left the vertical bounds: cy=%v ey=%v ground=%v", i, cy, ey, ground)
		}
	}
	if boxes != 5 || balls != 2 {
		t.Fatalf("generated %d boxes and %d balls, want 5 and 2", boxes, balls)
	}
}

func TestMachinesParseSceneBoundsBadValues(t *testing.T) {
	bodies, ok := machinesParseScene(`{"bodies":[
		{"shape":"box","x":100,"y":200,"w":1000000,"h":-5},
		{"shape":"circle","x":50,"y":50,"r":99999}]}`)
	if !ok || len(bodies) != 2 {
		t.Fatalf("parse: ok=%v bodies=%d", ok, len(bodies))
	}
	if b := bodies[0]; b.w != 400 || b.h != 50 {
		t.Errorf("huge box = w%v h%v, want 400 and default 50", b.w, b.h)
	}
	if b := bodies[1]; b.r != 150 {
		t.Errorf("huge circle r = %v, want 150", b.r)
	}
	big := strings.Builder{}
	big.WriteString(`{"bodies":[`)
	for i := 0; i < machinesMaxBodies+10; i++ {
		if i > 0 {
			big.WriteString(",")
		}
		big.WriteString(`{"shape":"box","x":10,"y":10}`)
	}
	big.WriteString(`]}`)
	bodies, ok = machinesParseScene(big.String())
	if !ok || len(bodies) != machinesMaxBodies {
		t.Fatalf("body cap: ok=%v bodies=%d, want %d", ok, len(bodies), machinesMaxBodies)
	}
}

func TestMachinesPausedMovePlacesBody(t *testing.T) {
	oldBodies, oldSel, oldPaused := machinesBodies, machinesSelected, machinesPaused
	defer func() { machinesBodies, machinesSelected, machinesPaused = oldBodies, oldSel, oldPaused }()
	machinesPaused = true
	machinesBodies = []machinesBody{{x: 100, y: 100, r: 20, box: false}}
	machinesSelected = 0
	machinesMoveSelected(3, 0)
	if machinesBodies[0].x != 106 || machinesBodies[0].vx != 0 {
		t.Fatalf("paused move = x%v vx%v, want x106 and no velocity", machinesBodies[0].x, machinesBodies[0].vx)
	}
	machinesPaused = false
	machinesMoveSelected(3, 0)
	if machinesBodies[0].vx <= 0 {
		t.Fatalf("running move did not add velocity: vx=%v", machinesBodies[0].vx)
	}
	machinesBodies[0].pinned = true
	machinesBodies[0].vx = 5
	machinesSelected = 0
	machinesTogglePin()
	if machinesBodies[0].pinned || machinesBodies[0].vx != 5 {
		t.Fatalf("unpin = pinned%v vx%v, want unpinned with velocity 5", machinesBodies[0].pinned, machinesBodies[0].vx)
	}
	machinesTogglePin()
	if !machinesBodies[0].pinned || machinesBodies[0].vx != 0 {
		t.Fatalf("pin = pinned%v vx%v, want pinned with zero velocity", machinesBodies[0].pinned, machinesBodies[0].vx)
	}
}

func TestMachinesDeleteKeepsSelectionValid(t *testing.T) {
	oldBodies, oldSel, oldDrag := machinesBodies, machinesSelected, machinesDragIndex
	defer func() { machinesBodies, machinesSelected, machinesDragIndex = oldBodies, oldSel, oldDrag }()
	machinesBodies = []machinesBody{{x: 1, y: 1, r: 5}, {x: 2, y: 2, r: 5}, {x: 3, y: 3, r: 5}}
	machinesSelected = 2
	machinesDragIndex = 2
	machinesDeleteSelected()
	if len(machinesBodies) != 2 || machinesSelected != 1 || machinesDragIndex != -1 {
		t.Fatalf("after delete: n=%d sel=%d drag=%d", len(machinesBodies), machinesSelected, machinesDragIndex)
	}
	machinesSelected = 1
	machinesDragIndex = 0
	machinesDeleteSelected()
	if machinesSelected != 0 || machinesDragIndex != 0 {
		t.Fatalf("after deleting below the drag: sel=%d drag=%d", machinesSelected, machinesDragIndex)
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
