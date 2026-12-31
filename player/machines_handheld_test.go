package main

import (
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func snapshotMachinesHandheld(t *testing.T) {
	t.Helper()
	snapshotMachinesParts(t)
	oldDev, oldScene, oldCfg := brickKeysDevice, currentSceneIndex, appConfig
	oldBarOpen, oldBarIdx, oldHover := machinesQuickBarOpen, machinesQuickBarIndex, machinesBarHover
	oldW, oldH := screenWidth, screenHeight
	t.Cleanup(func() {
		brickKeysDevice, currentSceneIndex, appConfig = oldDev, oldScene, oldCfg
		machinesQuickBarOpen, machinesQuickBarIndex, machinesBarHover = oldBarOpen, oldBarIdx, oldHover
		screenWidth, screenHeight = oldW, oldH
	})
	brickKeysDevice = func() DeviceModel { return DeviceTrimuiSmartPro }
	screenWidth, screenHeight = 1280, 720
}

func TestMachinesSmartProFooterHints(t *testing.T) {
	snapshotMachinesHandheld(t)
	hints, ok := machinesFooterHints(machinesSceneName)
	if !ok || len(hints) == 0 {
		t.Fatal("no Machines footer hints")
	}
	joined := ""
	for _, h := range hints {
		joined += h.Button + " " + h.Label + " "
	}
	for _, want := range []string{"L2 Pin", "R2 Gravity", "Guide Actions", "Spawn", "Settings", "B Back"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("Smart Pro footer hints lack %q: %q", want, joined)
		}
	}
	if strings.Contains(joined, "L3") || strings.Contains(joined, "R3") {
		t.Fatalf("Smart Pro hints name stick clicks the device lacks: %q", joined)
	}
	// The whole hint row must fit the Smart Pro's footer band.
	band := sceneFooterBand()
	plan := planFooterHints(&Config{}, hints, band.W-32)
	if plan.font != nil && len(plan.hints) != len(hints) {
		t.Fatalf("footer dropped hints at %dx%d: got %d of %d", screenWidth, screenHeight, len(plan.hints), len(hints))
	}
	// A Brick has F1 / F2 instead of stick clicks.
	brickKeysDevice = func() DeviceModel { return DeviceTrimuiBrick }
	brickHints, ok := machinesFooterHints(machinesSceneName)
	if !ok {
		t.Fatal("no Brick hints")
	}
	brickJoined := ""
	for _, h := range brickHints {
		brickJoined += h.Button + " " + h.Label + " "
	}
	if !strings.Contains(brickJoined, "F1 Pin") || !strings.Contains(brickJoined, "F2 Gravity") {
		t.Fatalf("Brick hints did not name F1 / F2: %q", brickJoined)
	}
}

func TestMachinesShoulderPinAndGravity(t *testing.T) {
	snapshotMachinesHandheld(t)
	cfg := &Config{Scenes: []SceneConfig{{Name: machinesSceneName}}}
	cfg.Scenes = append(cfg.Scenes, SceneConfig{Name: "Home"})
	currentSceneIndex = 0
	appConfig = cfg
	machinesConfigDefaults()
	machinesBodies = []machinesBody{{x: 200, y: 200, r: 20}}
	machinesSelected = 0

	if !machinesShoulder(padL2, cfg) || !machinesBodies[0].pinned {
		t.Fatal("L2 did not pin the selected body")
	}
	machinesShoulder(padL2, cfg)
	if machinesBodies[0].pinned {
		t.Fatal("L2 did not unpin the selected body")
	}
	before := machinesGravity
	if !machinesShoulder(padR2, cfg) || machinesGravity != 0 {
		t.Fatal("R2 did not toggle gravity off")
	}
	machinesShoulder(padR2, cfg)
	if machinesGravity != before {
		t.Fatalf("R2 did not restore gravity: %v, want %v", machinesGravity, before)
	}
	// Another scene must not have its triggers stolen.
	currentSceneIndex = 1
	if machinesShoulder(padL2, cfg) {
		t.Fatal("Machines claimed L2 on another scene")
	}
}

func TestMachinesQuickBarLayoutFitsHandheldScreens(t *testing.T) {
	snapshotMachinesHandheld(t)
	for _, size := range []struct{ w, h int32 }{{1280, 720}, {1024, 768}, {640, 480}} {
		screenWidth, screenHeight = size.w, size.h
		rect, cols, rows, btnW, btnH, _ := machinesBarLayout()
		if rect.Y < int32(machinesGround()) || rect.Y+rect.H > int32(screenHeight)-footerBarHeight() {
			t.Fatalf("%dx%d: bar %+v overlaps ground %v or footer %v", size.w, size.h,
				rect, machinesGround(), screenHeight-footerBarHeight())
		}
		if btnW < 40 || btnH < 28 {
			t.Fatalf("%dx%d: buttons too small: %dx%d", size.w, size.h, btnW, btnH)
		}
		if cols*rows < len(machinesBarDefs()) {
			t.Fatalf("%dx%d: bar only holds %d of %d actions", size.w, size.h, cols*rows, len(machinesBarDefs()))
		}
		for i := range machinesBarDefs() {
			r, ok := machinesBarButtonRect(i)
			if !ok || r.X < rect.X || r.X+r.W > rect.X+rect.W || r.Y < rect.Y || r.Y+r.H > rect.Y+rect.H {
				t.Fatalf("%dx%d: button %d outside bar: %+v", size.w, size.h, i, r)
			}
			// Center of each button must hit-test back to that button.
			if got := machinesBarHit(r.X+r.W/2, r.Y+r.H/2); got != i {
				t.Fatalf("%dx%d: button %d center hit = %d", size.w, size.h, i, got)
			}
		}
		if machinesBarHit(rect.X, rect.Y-10) != -1 {
			t.Fatalf("%dx%d: above-bar tap hit a button", size.w, size.h)
		}
	}
}

func TestMachinesQuickBarPadAndActions(t *testing.T) {
	snapshotMachinesHandheld(t)
	cfg := &Config{}
	scene := machinesScene{}
	key := func(b uint8) {
		scene.handleController(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: b}, cfg)
	}
	machinesConfigDefaults()
	machinesBodies = []machinesBody{{x: 200, y: 200, w: 50, h: 50, box: true}}
	machinesSelected = 0
	machinesQuickBarOpen = false
	machinesQuickBarIndex = 0

	// Guide opens the action bar; D-pad picks a button; A activates it.
	key(sdl.CONTROLLER_BUTTON_GUIDE)
	if !machinesQuickBarOpen {
		t.Fatal("Guide did not open the action bar")
	}
	const wantMaterial = 4 // Material is the fifth button
	for i := 0; i < wantMaterial; i++ {
		key(sdl.CONTROLLER_BUTTON_DPAD_RIGHT)
	}
	if machinesQuickBarIndex != wantMaterial {
		t.Fatalf("bar index = %d, want %d", machinesQuickBarIndex, wantMaterial)
	}
	key(sdl.CONTROLLER_BUTTON_A)
	if machinesBodies[0].material != machinesMatBouncy {
		t.Fatalf("A on Material did not change the selected body: %d", machinesBodies[0].material)
	}
	// While the bar owns the D-pad, holding it must not push the body.
	beforeX := machinesBodies[0].x
	machinesPollHeld(cfg)
	if machinesBodies[0].x != beforeX || machinesHeldMove {
		t.Fatal("held D-pad moved a body while the action bar was focused")
	}
	// B closes the bar without leaving the scene.
	key(sdl.CONTROLLER_BUTTON_B)
	if machinesQuickBarOpen {
		t.Fatal("B did not close the action bar")
	}

	// Every bar action can be activated directly (touch / mouse tap).
	for i, def := range machinesBarDefs() {
		if def.value != nil {
			_ = def.value()
		}
		machinesBarActivate(i)
	}
	if !machinesPanelOpen {
		t.Fatal("More did not open the settings panel")
	}
}

func TestMachinesPanelExposesEveryKeyboardAction(t *testing.T) {
	snapshotMachinesHandheld(t)
	snapshotMachinesAll(t)
	oldVK := virtualKeyboardActive
	t.Cleanup(func() { virtualKeyboardActive = oldVK })
	machinesConfigDefaults()
	machinesBodies = []machinesBody{
		{x: 100, y: 200, w: 50, h: 50, box: true, color: machinesColorAt(0)},
		{x: 300, y: 200, w: 50, h: 50, box: true, color: machinesColorAt(1)},
	}
	machinesSelected = 0
	machinesJoints = nil

	machinesPanelOpen = true
	machinesPanelAdjust(machinesRowDuplicate, 1)
	if machinesPanelOpen || len(machinesBodies) != 3 || machinesSelected != 2 {
		t.Fatalf("panel Duplicate = open %v bodies %d sel %d", machinesPanelOpen, len(machinesBodies), machinesSelected)
	}
	machinesPanelOpen = true
	machinesPanelAdjust(machinesRowNext, 1)
	if machinesPanelOpen || machinesSelected != 0 {
		t.Fatalf("panel Next body = open %v sel %d", machinesPanelOpen, machinesSelected)
	}
	machinesPanelOpen = true
	machinesLinkSelected(false)
	machinesPanelOpen = true
	machinesPanelAdjust(machinesRowUnlink, 1)
	if machinesPanelOpen || len(machinesJoints) != 0 {
		t.Fatalf("panel Unlink = open %v joints %d", machinesPanelOpen, len(machinesJoints))
	}
	prompt := machinesAIPrompt
	machinesPanelOpen = true
	machinesPanelAdjust(machinesRowAIPromptNext, 1)
	if machinesAIPrompt == prompt {
		t.Fatal("Next AI prompt row did not rotate the prompt")
	}
	machinesPanelOpen = true
	machinesPanelAdjust(machinesRowAIPromptEdit, 1)
	if machinesPanelOpen || !virtualKeyboardActive || vkTarget != machinesPromptVKTarget {
		t.Fatal("Custom AI prompt row did not open the Machines keyboard")
	}
	virtualKeyboardActive = false
	machinesPanelOpen = true
	machinesPanelAdjust(machinesRowClear, 1)
	if machinesPanelOpen || len(machinesBodies) != 0 {
		t.Fatalf("Clear row = open %v bodies %d", machinesPanelOpen, len(machinesBodies))
	}
	machinesPanelOpen = true
	machinesPanelAdjust(machinesRowAI, 1)
	if machinesPanelOpen || len(machinesBodies) == 0 {
		t.Fatalf("AI design row = open %v bodies %d", machinesPanelOpen, len(machinesBodies))
	}
}

func TestMachinesQuickBarPointerDoesNotGrabBody(t *testing.T) {
	snapshotMachinesHandheld(t)
	machinesConfigDefaults()
	machinesBodies = []machinesBody{{x: 200, y: 200, r: 20}}
	machinesSelected = 0
	defs := machinesBarDefs()
	for i := range defs {
		r, _ := machinesBarButtonRect(i)
		if got := machinesBarHit(r.X+r.W/2, r.Y+r.H/2); got != i {
			t.Fatalf("button %d did not hit-test", i)
		}
	}
	// The bar sits below the ground, so taps there cannot collide with bodies.
	rect, _, _, _, _, _ := machinesBarLayout()
	if rect.Y <= int32(machinesGround()) {
		t.Fatal("action bar overlaps the physics board")
	}
}
