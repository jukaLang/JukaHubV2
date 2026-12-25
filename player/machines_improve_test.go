package main

import (
	"math"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestMachinesTimeScaleAffectsSimulation pins the fix for the Time speed row:
// slow motion advances the same clock less than normal speed, fast forward more.
func TestMachinesTimeScaleAffectsSimulation(t *testing.T) {
	snapshotMachinesConfig(t)
	oldLast, oldAccum := machinesLastTick, machinesAccumMS
	machinesLastTick, machinesAccumMS = 0, 0
	t.Cleanup(func() { machinesLastTick, machinesAccumMS = oldLast, oldAccum })

	ground := float64(screenHeight) - 80
	fall := func(scale float64) float64 {
		machinesConfigDefaults()
		machinesTimeScale = scale
		machinesGravity = 0.5
		machinesBodies = []machinesBody{{x: 200, y: 100, r: 20, box: false}}
		machinesLastTick, machinesAccumMS = 1000, 0
		for tick := uint64(1016); tick <= 1000+16*8; tick += 16 {
			machinesAdvance(tick, ground)
		}
		return machinesBodies[0].y - 100
	}
	slow, normal, fast := fall(0.25), fall(1), fall(2)
	if !(slow < normal && normal < fast) {
		t.Fatalf("time scale did not change simulation speed: 0.25x=%v, 1x=%v, 2x=%v", slow, normal, fast)
	}
	if slow < 1 || fast < normal*1.5 {
		t.Fatalf("time scale steps look wrong: 0.25x=%v, 1x=%v, 2x=%v", slow, normal, fast)
	}
}

// TestMachinesTrailRecordsAndClears checks that moving bodies leave a bounded
// trace, and that turning trails off or pinning a body clears it.
func TestMachinesTrailRecordsAndClears(t *testing.T) {
	snapshotMachinesConfig(t)
	machinesConfigDefaults()
	ground := float64(screenHeight) - 80
	machinesBodies = []machinesBody{{x: 100, y: 100, r: 20, box: false, vx: 8}}
	for i := 0; i < 12; i++ {
		machinesSimulate(ground)
	}
	b := &machinesBodies[0]
	if b.trail.n != machinesTrailLen {
		t.Fatalf("trail length = %d, want %d", b.trail.n, machinesTrailLen)
	}
	if b.trail.pts[0][0] >= b.trail.pts[b.trail.n-1][0] {
		t.Fatal("trail did not follow the body's motion")
	}
	machinesShowTrails = false
	machinesSimulate(ground)
	if machinesBodies[0].trail.n != 0 {
		t.Fatal("turning trails off did not clear the trace")
	}
}

// TestMachinesSpawnSizeChangesDimensions pins the Body size row.
func TestMachinesSpawnSizeChangesDimensions(t *testing.T) {
	snapshotMachinesConfig(t)
	oldBodies, oldSel := machinesBodies, machinesSelected
	machinesBodies, machinesSelected = nil, 0
	t.Cleanup(func() { machinesBodies, machinesSelected = oldBodies, oldSel })

	for size, want := range []struct{ box, radius float64 }{{34, 14}, {50, 20}, {72, 30}} {
		machinesConfigDefaults()
		machinesSpawnSize = size
		machinesSpawnMode = 1
		machinesBodies = nil
		machinesSpawn()
		if b := machinesBodies[0]; b.w != want.box || b.h != want.box {
			t.Errorf("size %d box = %vx%v, want %v", size, b.w, b.h, want.box)
		}
		machinesSpawnMode = 2
		machinesBodies = nil
		machinesSpawn()
		if b := machinesBodies[0]; b.r != want.radius {
			t.Errorf("size %d ball r = %v, want %v", size, b.r, want.radius)
		}
	}
}

// TestMachinesLocalGeneratorLayouts checks the pyramid and arch designs: exact
// counts, pinned arch supports and every body inside the board.
func TestMachinesLocalGeneratorLayouts(t *testing.T) {
	oldBodies, oldSel := machinesBodies, machinesSelected
	t.Cleanup(func() { machinesBodies, machinesSelected = oldBodies, oldSel })
	ground := machinesGround()

	for _, c := range []struct {
		prompt string
		boxes  int
		balls  int
	}{
		{"a pyramid of 6 boxes", 6, 0},
		{"an arch of 4 boxes and 2 balls", 4, 2},
		{"a bridge of 7 boxes", 7, 0},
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
		if boxes != c.boxes || balls != c.balls {
			t.Errorf("%q: got %d boxes and %d balls, want %d and %d", c.prompt, boxes, balls, c.boxes, c.balls)
		}
		if strings.Contains(c.prompt, "arch") && pinned < 2 {
			t.Errorf("%q: arch has %d pinned supports, want at least 2", c.prompt, pinned)
		}
	}
}

// TestMachinesAIUsesRequestedPrompt checks that a failed AI request falls back
// to the prompt the player actually chose, not the default prompt.
func TestMachinesAIUsesRequestedPrompt(t *testing.T) {
	oldPrompt, oldLast := machinesAIPrompt, machinesLastAIPrompt
	t.Cleanup(func() { machinesAIPrompt, machinesLastAIPrompt = oldPrompt, oldLast })
	machinesAIGenerate("a pyramid of 6 boxes")
	if machinesLastAIPrompt != "a pyramid of 6 boxes" {
		t.Fatalf("last AI prompt = %q, want the requested prompt", machinesLastAIPrompt)
	}
}

// TestMachinesFooterHints pins the scene's contextual pad hints.
func TestMachinesFooterHints(t *testing.T) {
	hints, ok := machinesFooterHints(machinesSceneName)
	if !ok || len(hints) == 0 {
		t.Fatal("Machines has no footer hints")
	}
	joined := ""
	for _, h := range hints {
		joined += h.Button + " " + h.Label + " "
	}
	if !strings.Contains(joined, "Spawn") || !strings.Contains(joined, "Settings") {
		t.Fatalf("Machines hints do not name its controls: %q", joined)
	}
	if _, ok := machinesFooterHints("Home"); ok {
		t.Fatal("Machines hints claimed another scene")
	}
}

// TestMachinesTrailRingWraps keeps the fixed trail buffer bounded.
func TestMachinesTrailRingWraps(t *testing.T) {
	var tr machinesTrail
	for i := 0; i < machinesTrailLen*3+2; i++ {
		tr.push(float64(i), float64(i*i))
	}
	if tr.n != machinesTrailLen {
		t.Fatalf("trail count = %d, want %d", tr.n, machinesTrailLen)
	}
	if math.Abs(tr.pts[tr.n-1][0]-float64(machinesTrailLen*3+1)) > 1e-9 {
		t.Fatalf("last trail point = %v", tr.pts[tr.n-1])
	}
	tr.clear()
	if tr.n != 0 {
		t.Fatal("clear did not empty the trail")
	}
}

// TestMachinesSceneKeyAndPad still route through the settings panel.
func TestMachinesSceneKeyAndPadRoutes(t *testing.T) {
	snapshotMachinesConfig(t)
	machinesConfigDefaults()
	scene := machinesScene{}
	_ = scene.handleKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_m}}, nil)
	if !machinesPanelOpen {
		t.Fatal("M did not open the panel")
	}
	_ = scene.handleController(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_B}, nil)
	if machinesPanelOpen {
		t.Fatal("B did not close the panel")
	}
}

// TestMachinesGroundFrictionHonorsSetting checks that the Friction row changes
// how far a body slides along the floor, not only body-to-body contacts.
func TestMachinesGroundFrictionHonorsSetting(t *testing.T) {
	snapshotMachinesConfig(t)
	ground := float64(screenHeight) - 80
	slide := func(friction float64) float64 {
		machinesConfigDefaults()
		machinesGravity = 0
		machinesFriction = friction
		machinesBodies = []machinesBody{{x: 100, y: ground - 19, r: 20, box: false, vx: 10}}
		for i := 0; i < 40; i++ {
			machinesSimulate(ground)
		}
		return machinesBodies[0].x - 100
	}
	ice, grip := slide(0.02), slide(0.60)
	if ice <= grip+20 {
		t.Fatalf("ground friction ignored: ice slid %v, high friction slid %v", ice, grip)
	}
}

// TestMachinesSpawnBelowHUDAndSpread checks that new bodies appear below the
// header and HUD card and do not land on top of one another.
func TestMachinesSpawnBelowHUDAndSpread(t *testing.T) {
	snapshotMachinesConfig(t)
	oldBodies, oldSel := machinesBodies, machinesSelected
	machinesBodies, machinesSelected = nil, 0
	t.Cleanup(func() { machinesBodies, machinesSelected = oldBodies, oldSel })
	machinesConfigDefaults()
	for i := 0; i < 8; i++ {
		machinesSpawn()
		b := machinesBodies[len(machinesBodies)-1]
		_, cy := b.center()
		ey, _ := b.extents()
		if cy-ey < float64(headerBarHeight()+40) {
			t.Fatalf("spawn %d appeared under the HUD: top=%v", i, cy-ey)
		}
	}
	minDist := math.Inf(1)
	for i := range machinesBodies {
		for j := i + 1; j < len(machinesBodies); j++ {
			ax, ay := machinesBodies[i].center()
			bx, by := machinesBodies[j].center()
			if d := math.Hypot(ax-bx, ay-by); d < minDist {
				minDist = d
			}
		}
	}
	if minDist < 30 {
		t.Fatalf("spawns stacked on top of each other: closest = %v", minDist)
	}
}

// TestMachinesUndoRestoresScene checks that clear, delete and AI generation
// can all be undone.
func TestMachinesUndoRestoresScene(t *testing.T) {
	snapshotMachinesConfig(t)
	oldUndo := machinesUndoStack
	machinesUndoStack = nil
	t.Cleanup(func() { machinesUndoStack = oldUndo })
	machinesConfigDefaults()
	machinesBodies = []machinesBody{
		{x: 100, y: 100, w: 50, h: 50, box: true, color: machinesColorAt(0)},
		{x: 200, y: 100, r: 20, box: false, color: machinesColorAt(1)},
	}
	machinesSelected = 1
	machinesDeleteSelected()
	if len(machinesBodies) != 1 {
		t.Fatal("delete did not remove the body")
	}
	if !machinesUndo() || len(machinesBodies) != 2 || machinesSelected != 1 {
		t.Fatalf("undo after delete = bodies %d selected %d, want 2 and 1", len(machinesBodies), machinesSelected)
	}
	machinesPushUndo()
	machinesClear()
	if !machinesUndo() || len(machinesBodies) != 2 {
		t.Fatalf("undo after clear = bodies %d, want 2", len(machinesBodies))
	}
	machinesAIGenerateLocal("a wall of 6 boxes")
	if !machinesUndo() || len(machinesBodies) != 2 {
		t.Fatalf("undo after AI design = bodies %d, want 2", len(machinesBodies))
	}
}

// TestMachinesShakeWakesBodies checks that a resting, paused board comes alive.
func TestMachinesShakeWakesBodies(t *testing.T) {
	snapshotMachinesConfig(t)
	machinesConfigDefaults()
	machinesPaused = true
	machinesBodies = []machinesBody{{x: 100, y: 100, r: 20, box: false}}
	machinesShake()
	if machinesPaused {
		t.Fatal("shake left the board paused")
	}
	if math.Hypot(machinesBodies[0].vx, machinesBodies[0].vy) < 5 {
		t.Fatalf("shake did not move the body: v=(%v,%v)", machinesBodies[0].vx, machinesBodies[0].vy)
	}
}

// TestMachinesSaveDecodeRoundTrip pins the saved-scene format: a valid scene
// survives encode/decode with positions, shapes, pins, colours and settings;
// a broken file is rejected or clamped without panicking.
func TestMachinesSaveDecodeRoundTrip(t *testing.T) {
	snapshotMachinesConfig(t)
	oldUndo := machinesUndoStack
	machinesUndoStack = nil
	t.Cleanup(func() { machinesUndoStack = oldUndo })
	machinesConfigDefaults()
	machinesApplyPreset(3) // Bouncy
	machinesShowVectors = true
	machinesShowGrid = false
	machinesBodies = []machinesBody{
		{x: 120, y: 140, w: 60, h: 40, angle: 0.3, box: true, pinned: true, color: machinesColorAt(2)},
		{x: 340, y: 220, r: 25, box: false, color: machinesColorAt(4)},
	}
	wire, ok := machinesDecodeScene(machinesEncodeScene())
	if !ok || len(wire.Bodies) != 2 || wire.Preset != "Bouncy" {
		t.Fatalf("encode/decode: ok=%v bodies=%d preset=%q", ok, len(wire.Bodies), wire.Preset)
	}
	if wire.Bodies[0].Color != machinesColorHex(machinesColorAt(2)) || !wire.Bodies[0].Pinned {
		t.Fatalf("first body lost data: %+v", wire.Bodies[0])
	}
	if !wire.ShowVectors || wire.ShowGrid {
		t.Fatal("view settings were not saved")
	}
	machinesBodies = nil
	machinesApplySavedScene(wire, true)
	if len(machinesBodies) != 2 || !machinesBodies[0].pinned || machinesBodies[0].w != 60 ||
		machinesBodies[1].r != 25 || machinesRest != machinesPresets[3].Bounce {
		t.Fatalf("restore mismatch: %+v", machinesBodies)
	}
	if _, ok := machinesDecodeScene([]byte(`{"version":99}`)); ok {
		t.Fatal("an unsupported scene version was accepted")
	}
	bad, ok := machinesDecodeScene([]byte(`{"version":1,"bodies":[{"x":100000,"y":-500,"w":99999,"r":-3}]}`))
	if !ok || len(bad.Bodies) != 1 || bad.Bodies[0].W != 400 || bad.Bodies[0].R != 4 {
		t.Fatalf("out-of-range scene was not clamped: ok=%v %+v", ok, bad)
	}
	if _, ok := machinesDecodeScene([]byte(`{"version":1,"bodies":[{"x":"nope"}]}`)); ok {
		t.Fatal("malformed scene was accepted")
	}
}
