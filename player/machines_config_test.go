package main

import (
	"math"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// snapshotMachinesConfig saves every setting the tests touch and puts it back
// when the test ends, so one test cannot tune another's physics.
func snapshotMachinesConfig(t *testing.T) {
	t.Helper()
	oldBodies, oldSel, oldPaused := machinesBodies, machinesSelected, machinesPaused
	oldGrav, oldRest, oldFric := machinesGravity, machinesRest, machinesFriction
	oldDrag, oldWind, oldTime := machinesDrag, machinesWind, machinesTimeScale
	oldDir, oldGravLast := machinesGravityDir, machinesGravityLast
	oldSpawn, oldGrid, oldVectors := machinesSpawnMode, machinesShowGrid, machinesShowVectors
	oldPreset, oldOpen, oldRow := machinesPreset, machinesPanelOpen, machinesPanelRow
	oldMoving, oldAccum := machinesMoving, machinesAccumMS
	oldSparks, oldField, oldMat := machinesShowSparks, machinesFieldMode, machinesSpawnMaterial
	oldUndo, oldRedo := machinesUndoStack, machinesRedoStack
	oldWaves, oldSparksList := machinesWaves, machinesSparks
	t.Cleanup(func() {
		machinesBodies, machinesSelected, machinesPaused = oldBodies, oldSel, oldPaused
		machinesGravity, machinesRest, machinesFriction = oldGrav, oldRest, oldFric
		machinesDrag, machinesWind, machinesTimeScale = oldDrag, oldWind, oldTime
		machinesGravityDir, machinesGravityLast = oldDir, oldGravLast
		machinesSpawnMode, machinesShowGrid, machinesShowVectors = oldSpawn, oldGrid, oldVectors
		machinesPreset, machinesPanelOpen, machinesPanelRow = oldPreset, oldOpen, oldRow
		machinesMoving, machinesAccumMS = oldMoving, oldAccum
		machinesShowSparks, machinesFieldMode, machinesSpawnMaterial = oldSparks, oldField, oldMat
		machinesUndoStack, machinesRedoStack = oldUndo, oldRedo
		machinesWaves, machinesSparks = oldWaves, oldSparksList
	})
}

func TestMachinesPresetsConfigurePhysics(t *testing.T) {
	snapshotMachinesConfig(t)
	for i, p := range machinesPresets {
		if p.Gravity < 0 || p.Gravity > 1.2 || p.Bounce < 0 || p.Bounce > 1 ||
			p.Friction < 0 || p.Friction > 1 || p.Drag < 0 || p.Drag > 0.25 ||
			p.Wind < -0.6 || p.Wind > 0.6 || p.Dir < 0 || p.Dir > 3 {
			t.Fatalf("preset %q is out of range: %+v", p.Name, p)
		}
		machinesApplyPreset(i)
		if machinesGravity != p.Gravity || machinesRest != p.Bounce || machinesFriction != p.Friction ||
			machinesDrag != p.Drag || machinesWind != p.Wind || machinesGravityDir != p.Dir {
			t.Fatalf("preset %q applied grav=%v rest=%v fric=%v drag=%v wind=%v dir=%d; want %+v",
				p.Name, machinesGravity, machinesRest, machinesFriction, machinesDrag, machinesWind, machinesGravityDir, p)
		}
		if machinesPresetLabel() != p.Name {
			t.Fatalf("label after preset %q = %q", p.Name, machinesPresetLabel())
		}
		if machinesTimeScale != 1 {
			t.Fatalf("preset %q changed time speed to %v, want 1", p.Name, machinesTimeScale)
		}
	}
	// An out-of-range index changes nothing.
	machinesApplyPreset(1)
	before := machinesGravity
	machinesApplyPreset(99)
	if machinesGravity != before {
		t.Fatal("a bad preset index changed gravity")
	}
}

func TestMachinesPanelAdjustAndClamp(t *testing.T) {
	snapshotMachinesConfig(t)
	machinesConfigDefaults()
	if machinesPresetLabel() != "Earth" || machinesGravity != 0.5 || machinesTimeScale != 1 {
		t.Fatalf("defaults = label %q gravity %v time %v", machinesPresetLabel(), machinesGravity, machinesTimeScale)
	}
	// Gravity clamps at both ends and the preset becomes Custom.
	for i := 0; i < 40; i++ {
		machinesPanelAdjust(machinesRowGravity, 1)
	}
	if machinesGravity != 1.2 {
		t.Fatalf("gravity after many right steps = %v, want 1.2", machinesGravity)
	}
	for i := 0; i < 60; i++ {
		machinesPanelAdjust(machinesRowGravity, -1)
	}
	if machinesGravity != 0 {
		t.Fatalf("gravity after many left steps = %v, want 0", machinesGravity)
	}
	if machinesPresetLabel() != "Custom" {
		t.Fatalf("hand-tuned gravity shows preset %q, want Custom", machinesPresetLabel())
	}
	// Every bounded physics row clamps in range.
	checks := []struct {
		row      int
		dir      int
		min, max float64
		get      func() float64
	}{
		{machinesRowBounce, 1, 0, 1, func() float64 { return machinesRest }},
		{machinesRowFriction, -1, 0, 1, func() float64 { return machinesFriction }},
		{machinesRowDrag, 1, 0, 0.25, func() float64 { return machinesDrag }},
		{machinesRowWind, 1, -0.6, 0.6, func() float64 { return machinesWind }},
		{machinesRowTime, 1, 0.25, 2, func() float64 { return machinesTimeScale }},
	}
	for _, c := range checks {
		for i := 0; i < 80; i++ {
			machinesPanelAdjust(c.row, c.dir)
		}
		got := c.get()
		if got < c.min-1e-9 || got > c.max+1e-9 {
			t.Fatalf("row %d after many steps = %v, want %v..%v", c.row, got, c.min, c.max)
		}
		// One step back must move away from the bound.
		machinesPanelAdjust(c.row, -c.dir)
		next := c.get()
		if c.dir > 0 && next >= got || c.dir < 0 && next <= got {
			t.Fatalf("row %d did not move back from its bound: %v -> %v", c.row, got, next)
		}
	}
	// Gravity direction cycles through the four quarter turns and wraps.
	machinesConfigDefaults()
	for i := 0; i < 4; i++ {
		if machinesGravityDir != i {
			t.Fatalf("direction = %d, want %d", machinesGravityDir, i)
		}
		want := []string{"Down", "Left", "Up", "Right"}[i]
		if got := machinesPanelValue(machinesRowGravityDir); got != want {
			t.Fatalf("direction name at %d = %q, want %q", i, got, want)
		}
		machinesPanelAdjust(machinesRowGravityDir, 1)
	}
	if machinesGravityDir != 0 {
		t.Fatalf("direction after four steps = %d, want 0", machinesGravityDir)
	}
	// The preset row cycles presets; from Custom, right starts at Earth and
	// left lands on the last preset.
	machinesApplyPreset(0)
	machinesPanelAdjust(machinesRowPreset, -1)
	if machinesPresetLabel() != machinesPresets[len(machinesPresets)-1].Name {
		t.Fatalf("preset after one left = %q, want last preset", machinesPresetLabel())
	}
	machinesPanelAdjust(machinesRowPreset, 1)
	if machinesPresetLabel() != "Earth" {
		t.Fatalf("preset after wrapping right = %q, want Earth", machinesPresetLabel())
	}
	machinesPanelAdjust(machinesRowBounce, 1)
	if machinesPresetLabel() != "Custom" {
		t.Fatalf("manual bounce shows %q, want Custom", machinesPresetLabel())
	}
	machinesPanelAdjust(machinesRowPreset, 1)
	if machinesPresetLabel() != "Earth" {
		t.Fatalf("preset row from Custom = %q, want Earth", machinesPresetLabel())
	}
	// Spawn cycles Alternate, Box, Ball; Grid and Vectors toggle.
	if machinesSpawnMode != 0 {
		t.Fatalf("spawn mode default = %d, want 0", machinesSpawnMode)
	}
	for _, want := range []int{1, 2, 0} {
		machinesPanelAdjust(machinesRowSpawn, 1)
		if machinesSpawnMode != want {
			t.Fatalf("spawn mode = %d, want %d", machinesSpawnMode, want)
		}
	}
	if !machinesShowGrid {
		t.Fatal("grid is off by default")
	}
	machinesPanelAdjust(machinesRowGrid, 1)
	if machinesShowGrid {
		t.Fatal("grid toggle did not turn the grid off")
	}
	if machinesShowVectors {
		t.Fatal("velocity arrows are on by default")
	}
	machinesPanelAdjust(machinesRowVectors, 1)
	if !machinesShowVectors {
		t.Fatal("vector toggle did not turn the arrows on")
	}
	// The reset row puts Earth and every default back.
	machinesPanelAdjust(machinesRowReset, 1)
	if machinesPresetLabel() != "Earth" || machinesGravity != 0.5 || machinesRest != 0.25 ||
		machinesFriction != 0.25 || machinesDrag != 0.01 || machinesWind != 0 || machinesTimeScale != 1 ||
		machinesGravityDir != 0 || machinesSpawnMode != 0 || !machinesShowGrid || machinesShowVectors {
		t.Fatalf("reset left non-default settings: preset %q grav %v rest %v fric %v drag %v wind %v time %v dir %d spawn %d grid %v vectors %v",
			machinesPresetLabel(), machinesGravity, machinesRest, machinesFriction, machinesDrag, machinesWind, machinesTimeScale,
			machinesGravityDir, machinesSpawnMode, machinesShowGrid, machinesShowVectors)
	}
}

func TestMachinesWindAndGravityDirection(t *testing.T) {
	snapshotMachinesConfig(t)
	ground := float64(screenHeight) - 80
	// Wind pushes a free body to the right.
	machinesConfigDefaults()
	machinesGravity = 0
	machinesWind = 0.4
	machinesBodies = []machinesBody{{x: 300, y: 150, r: 20, box: false}}
	for i := 0; i < 60; i++ {
		machinesSimulate(ground)
	}
	if machinesBodies[0].vx <= 0 || machinesBodies[0].x <= 300 {
		t.Fatalf("wind did not push right: x=%v vx=%v", machinesBodies[0].x, machinesBodies[0].vx)
	}
	// Left gravity pulls a free body left.
	machinesWind = 0
	machinesGravity = 0.5
	machinesGravityDir = 1
	machinesBodies = []machinesBody{{x: 300, y: 150, r: 20, box: false}}
	for i := 0; i < 20; i++ {
		machinesSimulate(ground)
	}
	if machinesBodies[0].vx >= 0 || machinesBodies[0].x >= 300 {
		t.Fatalf("left gravity did not pull left: x=%v vx=%v", machinesBodies[0].x, machinesBodies[0].vx)
	}
	// Up gravity lifts a free body.
	machinesGravityDir = 2
	machinesBodies = []machinesBody{{x: 300, y: 300, r: 20, box: false}}
	for i := 0; i < 20; i++ {
		machinesSimulate(ground)
	}
	if machinesBodies[0].vy >= 0 || machinesBodies[0].y >= 300 {
		t.Fatalf("up gravity did not lift: y=%v vy=%v", machinesBodies[0].y, machinesBodies[0].vy)
	}
}

func TestMachinesDragAndBounceSettings(t *testing.T) {
	snapshotMachinesConfig(t)
	ground := float64(screenHeight) - 80
	// More air drag means less travel for the same push.
	run := func(drag float64) float64 {
		machinesConfigDefaults()
		machinesGravity = 0
		machinesDrag = drag
		machinesBodies = []machinesBody{{x: 100, y: 150, r: 20, box: false, vx: 10}}
		for i := 0; i < 30; i++ {
			machinesSimulate(ground)
		}
		return machinesBodies[0].x - 100
	}
	light, heavy := run(0), run(0.2)
	if light <= heavy+20 {
		t.Fatalf("drag did not shorten travel: drag 0 moved %v, drag 0.2 moved %v", light, heavy)
	}
	// More bounce sends the ball higher after it hits the floor.
	drop := func(bounce float64) float64 {
		machinesConfigDefaults()
		machinesRest = bounce
		startY := ground - 20 - 120
		machinesBodies = []machinesBody{{x: 200, y: startY, r: 20, box: false}}
		// Start the apex at the resting centre, so the value is how high the
		// ball climbs back above the floor after its first hit.
		hit, apex := false, ground-20
		for i := 0; i < 300; i++ {
			machinesSimulate(ground)
			y := machinesBodies[0].y
			if !hit && y >= ground-20-0.5 {
				hit = true
			}
			if hit && y < apex {
				apex = y
			}
		}
		return apex
	}
	lowBounce, highBounce := drop(0.05), drop(0.8)
	if highBounce >= lowBounce-10 {
		t.Fatalf("bounce did not raise the rebound apex: springy %v, dead %v", highBounce, lowBounce)
	}
}

func TestMachinesSpawnMode(t *testing.T) {
	snapshotMachinesConfig(t)
	count := func() (boxes, balls int) {
		for i := range machinesBodies {
			if machinesBodies[i].box {
				boxes++
			} else {
				balls++
			}
		}
		return boxes, balls
	}
	machinesConfigDefaults()
	machinesBodies = nil
	machinesSpawn()
	machinesSpawn()
	if b, l := count(); b != 1 || l != 1 {
		t.Fatalf("alternate spawn = %d boxes, %d balls; want 1 and 1", b, l)
	}
	machinesPanelAdjust(machinesRowSpawn, 1) // Box
	machinesBodies = nil
	machinesSpawn()
	machinesSpawn()
	if b, l := count(); b != 2 || l != 0 {
		t.Fatalf("box spawn = %d boxes, %d balls; want 2 and 0", b, l)
	}
	machinesPanelAdjust(machinesRowSpawn, 1) // Ball
	machinesBodies = nil
	machinesSpawn()
	machinesSpawn()
	if b, l := count(); b != 0 || l != 2 {
		t.Fatalf("ball spawn = %d boxes, %d balls; want 0 and 2", b, l)
	}
}

func TestMachinesPanelInput(t *testing.T) {
	snapshotMachinesConfig(t)
	machinesConfigDefaults()
	machinesPanelOpen = false
	scene := machinesScene{}
	key := func(sym sdl.Keycode) {
		scene.handleKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sym}}, nil)
	}
	pad := func(button uint8) {
		scene.handleController(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: button}, nil)
	}

	key(sdl.K_m)
	if !machinesPanelOpen || machinesPanelRow != 0 {
		t.Fatalf("M: open=%v row=%d, want open on row 0", machinesPanelOpen, machinesPanelRow)
	}
	key(sdl.K_DOWN)
	if machinesPanelRow != 1 {
		t.Fatalf("Down: row=%d, want 1", machinesPanelRow)
	}
	key(sdl.K_UP)
	key(sdl.K_UP)
	if machinesPanelRow != int(machinesRowCount)-1 {
		t.Fatalf("Up from row 0 = %d, want wrap to %d", machinesPanelRow, machinesRowCount-1)
	}
	// Row 1 is gravity: Right raises it.
	machinesPanelRow = machinesRowGravity
	before := machinesGravity
	key(sdl.K_RIGHT)
	if machinesGravity != before+0.05 {
		t.Fatalf("Right on gravity = %v, want %v", machinesGravity, before+0.05)
	}
	key(sdl.K_LEFT)
	// B and Esc close the panel instead of leaving the app.
	key(sdl.K_ESCAPE)
	if machinesPanelOpen {
		t.Fatal("Esc did not close the panel")
	}
	key(sdl.K_m)
	key(sdl.K_b)
	if machinesPanelOpen {
		t.Fatal("B closed the panel check failed, or B left the app")
	}
	// Pad: Select opens, D-pad picks and changes, A activates, B closes.
	pad(sdl.CONTROLLER_BUTTON_BACK)
	if !machinesPanelOpen || machinesPanelRow != 0 {
		t.Fatalf("Select: open=%v row=%d, want open on row 0", machinesPanelOpen, machinesPanelRow)
	}
	pad(sdl.CONTROLLER_BUTTON_DPAD_DOWN)
	if machinesPanelRow != 1 {
		t.Fatalf("pad Down: row=%d, want 1", machinesPanelRow)
	}
	machinesPanelRow = machinesRowSpawn
	pad(sdl.CONTROLLER_BUTTON_A)
	if machinesSpawnMode != 1 {
		t.Fatalf("pad A on spawn = %d, want 1", machinesSpawnMode)
	}
	// X resets to Earth defaults from anywhere in the panel.
	machinesPanelRow = machinesRowGravity
	machinesPanelAdjust(machinesRowBounce, 1)
	pad(sdl.CONTROLLER_BUTTON_X)
	if machinesPresetLabel() != "Earth" || machinesSpawnMode != 0 {
		t.Fatalf("pad X reset left preset %q spawn %d", machinesPresetLabel(), machinesSpawnMode)
	}
	pad(sdl.CONTROLLER_BUTTON_B)
	if machinesPanelOpen {
		t.Fatal("pad B did not close the panel")
	}
	// While the panel is open, the scene does not step.
	machinesBodies = []machinesBody{{x: 100, y: 100, r: 20}}
	machinesGravity = 0.5
	machinesPaused = false
	machinesPanelOpen = true
	for i := 0; i < 5; i++ {
		machinesUpdate(nil)
	}
	if machinesBodies[0].y != 100 || machinesBodies[0].vy != 0 {
		t.Fatalf("scene moved under the open panel: y=%v vy=%v", machinesBodies[0].y, machinesBodies[0].vy)
	}
}

func TestMachinesGravityVectorMatchesStrength(t *testing.T) {
	snapshotMachinesConfig(t)
	machinesConfigDefaults()
	machinesGravity = 0.4
	for dir, want := range [][2]float64{{0, 0.4}, {-0.4, 0}, {0, -0.4}, {0.4, 0}} {
		machinesGravityDir = dir
		gx, gy := machinesGravityVector()
		if math.Abs(gx-want[0]) > 1e-9 || math.Abs(gy-want[1]) > 1e-9 {
			t.Fatalf("dir %d vector = (%v,%v), want (%v,%v)", dir, gx, gy, want[0], want[1])
		}
	}
}
