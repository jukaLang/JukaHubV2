package main

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// snapshotMachinesParts saves the globals touched by the contraption tests.
func snapshotMachinesParts(t *testing.T) {
	t.Helper()
	snapshotMachinesConfig(t)
	oldField, oldMat, oldSparks := machinesFieldMode, machinesSpawnMaterial, machinesShowSparks
	oldWaves, oldSparksList, oldHaptic := machinesWaves, machinesSparks, machinesImpactHaptic
	oldPointerX, oldPointerY, oldEffects := machinesPointerX, machinesPointerY, machinesEffectsTick
	oldHapticMS := machinesLastHapticMS
	t.Cleanup(func() {
		machinesFieldMode, machinesSpawnMaterial, machinesShowSparks = oldField, oldMat, oldSparks
		machinesWaves, machinesSparks, machinesImpactHaptic = oldWaves, oldSparksList, oldHaptic
		machinesPointerX, machinesPointerY, machinesEffectsTick = oldPointerX, oldPointerY, oldEffects
		machinesLastHapticMS = oldHapticMS
	})
}

func TestMachinesMaterialsChangePhysics(t *testing.T) {
	snapshotMachinesParts(t)
	ground := float64(screenHeight) - 80

	// A bouncy ball rebounds higher than a sticky one under the same gravity.
	apex := func(mat int) float64 {
		machinesConfigDefaults()
		machinesRest = 0.35
		startY := ground - 20 - 140
		machinesBodies = []machinesBody{{x: 200, y: startY, r: 20, box: false, material: mat}}
		hit, best, prevVy := false, ground-20, 0.0
		for i := 0; i < 240; i++ {
			machinesSimulate(ground)
			y, vy := machinesBodies[0].y, machinesBodies[0].vy
			if !hit && prevVy > 0 && vy <= 0 {
				hit = true
			}
			if hit && y < best {
				best = y
			}
			prevVy = vy
		}
		return best
	}
	bouncy, sticky := apex(machinesMatBouncy), apex(machinesMatSticky)
	if bouncy >= sticky-20 {
		t.Fatalf("materials did not change bounce: bouncy apex=%v sticky apex=%v", bouncy, sticky)
	}

	// Ice slides much farther along the ground than a sticky body.
	slide := func(mat int) float64 {
		machinesConfigDefaults()
		machinesGravity = 0
		machinesBodies = []machinesBody{{x: 100, y: ground - 19, r: 20, box: false, vx: 10, material: mat}}
		for i := 0; i < 40; i++ {
			machinesSimulate(ground)
		}
		return machinesBodies[0].x - 100
	}
	ice, grip := slide(machinesMatIce), slide(machinesMatSticky)
	if ice <= grip+20 {
		t.Fatalf("materials did not change ground grip: ice=%v sticky=%v", ice, grip)
	}

	// A heavy body has a higher mass (lower inverse mass) than a standard one.
	heavy := machinesBody{x: 0, y: 0, w: 50, h: 50, box: true, material: machinesMatHeavy}
	std := machinesBody{x: 0, y: 0, w: 50, h: 50, box: true}
	if heavy.invMass() >= std.invMass() {
		t.Fatalf("heavy material did not increase mass: heavy=%v standard=%v", heavy.invMass(), std.invMass())
	}
}

func TestMachinesMaterialCycleAndSpawn(t *testing.T) {
	snapshotMachinesParts(t)
	oldUndo, oldRedo := machinesUndoStack, machinesRedoStack
	machinesUndoStack, machinesRedoStack = nil, nil
	t.Cleanup(func() { machinesUndoStack, machinesRedoStack = oldUndo, oldRedo })
	machinesConfigDefaults()
	machinesBodies = nil
	machinesSelected = 0

	// With no selection N cycles the spawn material, and new bodies use it.
	machinesCycleMaterial(1)
	if machinesSpawnMaterial != machinesMatBouncy {
		t.Fatalf("spawn material = %d, want Bouncy", machinesSpawnMaterial)
	}
	machinesSpawn()
	if machinesBodies[0].material != machinesMatBouncy {
		t.Fatalf("spawned material = %d, want Bouncy", machinesBodies[0].material)
	}

	// With a selection N changes that body's material and is undoable.
	machinesCycleMaterial(1)
	if machinesBodies[0].material != machinesMatHeavy {
		t.Fatalf("selected material = %d, want Heavy", machinesBodies[0].material)
	}
	if !machinesUndo() || machinesBodies[0].material != machinesMatBouncy {
		t.Fatal("undo did not restore the selected body's material")
	}
	if !machinesRedo() || machinesBodies[0].material != machinesMatHeavy {
		t.Fatal("redo did not reapply the material")
	}
}

func TestMachinesForceFieldPullAndPush(t *testing.T) {
	snapshotMachinesParts(t)
	ground := float64(screenHeight) - 80
	run := func(mode int) (float64, float64) {
		machinesConfigDefaults()
		machinesGravity = 0
		machinesDrag = 0
		machinesFieldMode = mode
		machinesBodies = []machinesBody{
			{x: 300, y: 200, r: 20, pinned: true},
			{x: 420, y: 200, r: 20},
		}
		machinesSelected = 0
		for i := 0; i < 30; i++ {
			machinesSimulate(ground)
		}
		return machinesBodies[0].x, machinesBodies[1].x
	}
	srcOff, freeOff := run(machinesFieldOff)
	if srcOff != 300 || freeOff != 420 {
		t.Fatalf("field off moved bodies: %v %v", srcOff, freeOff)
	}
	srcPull, freePull := run(machinesFieldPull)
	if srcPull != 300 || freePull >= 420-5 {
		t.Fatalf("pull did not attract the free body (or moved the source): %v %v", srcPull, freePull)
	}
	srcPush, freePush := run(machinesFieldPushStrong)
	if srcPush != 300 || freePush <= 420+5 {
		t.Fatalf("push did not repel the free body: %v %v", srcPush, freePush)
	}
	if !(freePull < freeOff && freeOff < freePush) {
		t.Fatalf("field modes did not order correctly: pull=%v off=%v push=%v", freePull, freeOff, freePush)
	}
}

func TestMachinesBlastPushesAndWavesExpire(t *testing.T) {
	snapshotMachinesParts(t)
	machinesConfigDefaults()
	machinesPaused = true
	machinesBodies = []machinesBody{
		{x: 200, y: 200, r: 20},
		{x: 260, y: 200, r: 20},
		{x: 700, y: 200, r: 20},
	}
	machinesSelected = 0
	affected := machinesBlast(230, 200)
	if affected != 2 {
		t.Fatalf("blast affected %d bodies, want 2", affected)
	}
	if machinesPaused {
		t.Fatal("blast left the board paused")
	}
	if machinesBodies[0].vx >= 0 || machinesBodies[1].vx <= 0 {
		t.Fatalf("blast did not push bodies apart: vx=%v %v", machinesBodies[0].vx, machinesBodies[1].vx)
	}
	if machinesBodies[2].vx != 0 {
		t.Fatal("blast moved a body outside its radius")
	}
	if len(machinesWaves) != 1 {
		t.Fatalf("blast did not leave a wave: %d", len(machinesWaves))
	}
	for i := 0; i < 30; i++ {
		machinesAdvanceEffects(16)
	}
	if len(machinesWaves) != 0 {
		t.Fatalf("wave did not expire: %d", len(machinesWaves))
	}
	// Wave count stays bounded even when blasting repeatedly.
	for i := 0; i < 12; i++ {
		machinesBlast(230, 200)
	}
	if len(machinesWaves) > machinesMaxWaves {
		t.Fatalf("wave buffer grew to %d", len(machinesWaves))
	}
}

func TestMachinesImpactSparksAreBounded(t *testing.T) {
	snapshotMachinesParts(t)
	ground := float64(screenHeight) - 80
	machinesConfigDefaults()
	machinesRest = 0.5
	machinesShowSparks = true
	machinesSparks = nil
	machinesBodies = []machinesBody{{x: 200, y: ground - 120, r: 20, box: false}}
	for i := 0; i < 40; i++ {
		machinesSimulate(ground)
	}
	if len(machinesSparks) == 0 {
		t.Fatal("hard floor impact did not emit sparks")
	}
	if machinesImpactHaptic <= 0 {
		t.Fatal("hard impact did not queue haptic feedback")
	}
	// Sparks fade away and the pool never exceeds its cap.
	for i := 0; i < 100; i++ {
		machinesAddSparks(100, 100, 20, 0, 1)
	}
	if len(machinesSparks) > machinesMaxSparks {
		t.Fatalf("spark pool grew to %d", len(machinesSparks))
	}
	for i := 0; i < 30; i++ {
		machinesAdvanceEffects(20)
	}
	if len(machinesSparks) != 0 {
		t.Fatalf("sparks did not expire: %d", len(machinesSparks))
	}
	machinesShowSparks = false
	machinesAddSparks(100, 100, 20, 0, 1)
	if len(machinesSparks) != 0 {
		t.Fatal("turning sparks off did not suppress them")
	}
}

func TestMachinesRedoAndNewEditClearsIt(t *testing.T) {
	snapshotMachinesParts(t)
	oldUndo, oldRedo := machinesUndoStack, machinesRedoStack
	machinesUndoStack, machinesRedoStack = nil, nil
	t.Cleanup(func() { machinesUndoStack, machinesRedoStack = oldUndo, oldRedo })
	machinesConfigDefaults()
	machinesBodies = []machinesBody{{x: 100, y: 100, r: 20}}
	machinesSelected = 0
	machinesPushUndo()
	machinesSpawn()
	if len(machinesBodies) != 2 {
		t.Fatal("spawn failed")
	}
	if !machinesUndo() || len(machinesBodies) != 1 {
		t.Fatal("undo did not remove the spawn")
	}
	if !machinesRedo() || len(machinesBodies) != 2 {
		t.Fatal("redo did not restore the spawn")
	}
	if len(machinesUndoStack) == 0 {
		t.Fatal("redo did not put the pre-redo state back on the undo stack")
	}
	if !machinesUndo() || len(machinesBodies) != 1 {
		t.Fatal("second undo failed")
	}
	machinesSpawn()
	if len(machinesRedoStack) != 0 {
		t.Fatal("a new edit did not clear redo")
	}
}

func TestMachinesPartsSaveRoundTrip(t *testing.T) {
	snapshotMachinesParts(t)
	oldUndo, oldRedo := machinesUndoStack, machinesRedoStack
	machinesUndoStack, machinesRedoStack = nil, nil
	t.Cleanup(func() { machinesUndoStack, machinesRedoStack = oldUndo, oldRedo })
	machinesConfigDefaults()
	machinesFieldMode = machinesFieldPushStrong
	machinesSpawnMaterial = machinesMatSticky
	machinesShowSparks = false
	machinesBodies = []machinesBody{
		{x: 120, y: 140, w: 50, h: 50, box: true, material: machinesMatHeavy, color: machinesColorAt(1)},
		{x: 340, y: 220, r: 20, material: machinesMatBouncy, color: machinesColorAt(2)},
	}
	wire, ok := machinesDecodeScene(machinesEncodeScene())
	if !ok || len(wire.Bodies) != 2 || wire.Bodies[0].Material != machinesMatHeavy ||
		wire.Bodies[1].Material != machinesMatBouncy || wire.FieldMode != machinesFieldPushStrong ||
		wire.SpawnMaterial != machinesMatSticky || wire.ShowSparks == nil || *wire.ShowSparks {
		t.Fatalf("parts lost in encode/decode: %+v", wire)
	}
	machinesConfigDefaults()
	machinesBodies = nil
	machinesApplySavedScene(wire, true)
	if len(machinesBodies) != 2 || machinesBodies[0].material != machinesMatHeavy ||
		machinesBodies[1].material != machinesMatBouncy || machinesFieldMode != machinesFieldPushStrong ||
		machinesSpawnMaterial != machinesMatSticky || machinesShowSparks {
		t.Fatalf("parts not restored: bodies=%+v field=%d mat=%d sparks=%v",
			machinesBodies, machinesFieldMode, machinesSpawnMaterial, machinesShowSparks)
	}
	bad, ok := machinesDecodeScene([]byte(`{"version":1,"bodies":[{"x":10,"y":10,"material":99}],"fieldMode":-3,"spawnMaterial":42}`))
	if !ok || bad.Bodies[0].Material != machinesMatDefault || bad.FieldMode != machinesFieldOff ||
		bad.SpawnMaterial != machinesMatDefault {
		t.Fatalf("out-of-range parts were not clamped: %+v", bad)
	}
}

func TestMachinesPartsPanelAndKeys(t *testing.T) {
	snapshotMachinesParts(t)
	machinesConfigDefaults()
	scene := machinesScene{}
	key := func(sym sdl.Keycode) {
		scene.handleKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sym}}, nil)
	}
	if machinesPanelValue(machinesRowSparks) != "On" ||
		machinesPanelValue(machinesRowMaterial) != "Standard" ||
		machinesPanelValue(machinesRowField) != "Off" {
		t.Fatal("new panel rows have wrong defaults")
	}
	machinesPanelAdjust(machinesRowSparks, 1)
	if machinesShowSparks || machinesPanelValue(machinesRowSparks) != "Off" {
		t.Fatal("sparks row did not turn sparks off")
	}
	machinesPanelAdjust(machinesRowMaterial, 1)
	if machinesSpawnMaterial != machinesMatBouncy || machinesPanelValue(machinesRowMaterial) != "Bouncy" {
		t.Fatal("material row did not cycle")
	}
	for i := 1; i <= machinesFieldCount; i++ {
		machinesPanelAdjust(machinesRowField, 1)
		if machinesFieldMode != i%machinesFieldCount {
			t.Fatalf("field row step %d = %d", i, machinesFieldMode)
		}
	}
	// Panel blast closes the panel and wakes the board.
	machinesBodies = []machinesBody{{x: 200, y: 200, r: 20}}
	machinesSelected = 0
	machinesPaused = true
	machinesPanelOpen = true
	machinesPanelRow = machinesRowBlast
	key(sdl.K_RIGHT)
	if machinesPanelOpen || machinesPaused || (machinesBodies[0].vx == 0 && machinesBodies[0].vy == 0) {
		t.Fatal("panel Blast did not close the panel and fire")
	}
	// N cycles the selected body's material; H blasts; Y redoes.
	machinesConfigDefaults()
	machinesBodies = []machinesBody{{x: 200, y: 200, r: 20}}
	machinesSelected = 0
	key(sdl.K_n)
	if machinesBodies[0].material != machinesMatBouncy {
		t.Fatal("N did not change the selected body's material")
	}
	key(sdl.K_h)
	if machinesBodies[0].vx != 0 || machinesBodies[0].vy >= 0 {
		t.Fatalf("H did not blast away from the selected body: v=(%v,%v)", machinesBodies[0].vx, machinesBodies[0].vy)
	}
	if !machinesUndo() || machinesBodies[0].material != machinesMatDefault {
		t.Fatal("undo did not revert N's material change")
	}
	key(sdl.K_y)
	if machinesBodies[0].material != machinesMatBouncy {
		t.Fatal("Y did not redo the material change")
	}
	// Key repeat must not toggle materials repeatedly.
	before := machinesBodies[0].material
	scene.handleKey(&sdl.KeyboardEvent{
		Type: sdl.KEYDOWN, Repeat: 1, Keysym: sdl.Keysym{Sym: sdl.K_n},
	}, nil)
	if machinesBodies[0].material != before {
		t.Fatal("held N changed the material on key repeat")
	}
}

func TestMachinesLocalGeneratorDominoAndSeesaw(t *testing.T) {
	snapshotMachinesParts(t)
	ground := machinesGround()
	for _, c := range []struct {
		prompt     string
		boxes, bal int
		pinned     bool
	}{
		{"a row of 10 dominoes", 10, 0, false},
		{"a seesaw with 2 balls", 2, 2, true},
	} {
		machinesAIGenerateLocal(c.prompt)
		boxes, balls, pinned := 0, 0, 0
		for i := range machinesBodies {
			b := &machinesBodies[i]
			if b.box {
				boxes++
			} else {
				balls++
			}
			if b.pinned {
				pinned++
			}
			cx, cy := b.center()
			ex, ey := b.extents()
			if cx-ex < -0.1 || cx+ex > float64(screenWidth)+0.1 || cy-ey < -0.1 || cy+ey > ground+0.1 {
				t.Fatalf("%q: body %d outside board: c=(%v,%v) e=(%v,%v)", c.prompt, i, cx, cy, ex, ey)
			}
		}
		if boxes != c.boxes || balls != c.bal {
			t.Errorf("%q: got %d boxes and %d balls, want %d and %d", c.prompt, boxes, balls, c.boxes, c.bal)
		}
		if c.pinned && pinned < 1 {
			t.Errorf("%q: seesaw has no pinned fulcrum", c.prompt)
		}
	}
}
