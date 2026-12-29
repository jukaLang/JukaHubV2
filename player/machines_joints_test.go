package main

import (
	"math"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func snapshotMachinesAll(t *testing.T) {
	t.Helper()
	snapshotMachinesConfig(t)
	oldBodies, oldJoints, oldUndo := machinesBodies, machinesJoints, machinesUndoStack
	oldRedo := machinesRedoStack
	oldPrompt, oldPrompts, oldIdx := machinesAIPrompt, machinesAIPrompts, machinesAIPromptIndex
	oldLast, oldTarget := machinesLastAIPrompt, vkTarget
	t.Cleanup(func() {
		machinesBodies, machinesJoints, machinesUndoStack = oldBodies, oldJoints, oldUndo
		machinesRedoStack = oldRedo
		machinesAIPrompt, machinesAIPrompts, machinesAIPromptIndex = oldPrompt, oldPrompts, oldIdx
		machinesLastAIPrompt, vkTarget = oldLast, oldTarget
	})
}

func TestMachinesSpringAndRopeBehavior(t *testing.T) {
	snapshotMachinesAll(t)
	ground := float64(screenHeight) - 80
	machinesConfigDefaults()
	machinesGravity = 0
	machinesDrag = 0
	machinesBodies = []machinesBody{
		{x: 200, y: 200, r: 20, pinned: true},
		{x: 400, y: 200, r: 20},
	}
	machinesJoints = []machinesJoint{{a: 0, b: 1, rest: 100, rope: false}}
	for i := 0; i < 60; i++ {
		machinesSimulate(ground)
	}
	if d := math.Hypot(machinesBodies[1].x-machinesBodies[0].x, machinesBodies[1].y-machinesBodies[0].y); d >= 190 {
		t.Fatalf("spring did not pull the free body closer: distance=%v", d)
	}

	// A rope slack at short distance exerts no push.
	machinesBodies = []machinesBody{
		{x: 200, y: 200, r: 20, pinned: true},
		{x: 260, y: 200, r: 20},
	}
	machinesJoints = []machinesJoint{{a: 0, b: 1, rest: 120, rope: true}}
	for i := 0; i < 20; i++ {
		machinesSimulate(ground)
	}
	if machinesBodies[1].x != 260 || machinesBodies[1].vx != 0 {
		t.Fatalf("slack rope pushed the body: x=%v vx=%v", machinesBodies[1].x, machinesBodies[1].vx)
	}
	// Past its rest length the same rope pulls back.
	machinesBodies[1].x = 400
	for i := 0; i < 30; i++ {
		machinesSimulate(ground)
	}
	if machinesBodies[1].x >= 400 {
		t.Fatalf("taut rope did not pull back: x=%v", machinesBodies[1].x)
	}
}

func TestMachinesLinkToggleUndoAndDelete(t *testing.T) {
	snapshotMachinesAll(t)
	oldSel := machinesSelected
	t.Cleanup(func() { machinesSelected = oldSel })
	machinesConfigDefaults()
	machinesBodies = []machinesBody{
		{x: 100, y: 200, r: 20},
		{x: 300, y: 200, r: 20},
		{x: 500, y: 200, r: 20},
	}
	machinesSelected = 0
	machinesJoints = nil
	if !machinesLinkSelected(false) || len(machinesJoints) != 1 {
		t.Fatalf("link = %d joints, want 1", len(machinesJoints))
	}
	// Links to the nearest neighbour (body 1) with its actual distance.
	if machinesJoints[0].a != 0 || machinesJoints[0].b != 1 || machinesJoints[0].rest != 200 {
		t.Fatalf("unexpected joint: %+v", machinesJoints[0])
	}
	if machinesLinkSelected(false) || len(machinesJoints) != 0 {
		t.Fatal("J did not toggle the existing link off")
	}
	if !machinesUndo() || len(machinesJoints) != 1 {
		t.Fatalf("undo did not restore the link: %d", len(machinesJoints))
	}
	if !machinesLinkSelected(true) || len(machinesJoints) != 1 || !machinesJoints[0].rope {
		t.Fatal("rope link did not replace the spring")
	}
	// Deleting body 0 removes its link; deleting body 2 re-indexes body 1.
	machinesSelected = 0
	machinesDeleteSelected()
	if len(machinesJoints) != 0 {
		t.Fatalf("deleting a linked body left %d joints", len(machinesJoints))
	}
	machinesSelected = 1 // original body 2
	machinesLinkSelected(false)
	if len(machinesJoints) != 1 || machinesJoints[0].a != 1 || machinesJoints[0].b != 0 {
		t.Fatalf("link after re-index = %+v", machinesJoints)
	}
	if !machinesUnlinkSelected() || len(machinesJoints) != 0 {
		t.Fatal("unlink did not clear the selected body's links")
	}
}

func TestMachinesJointsSurviveSaveAndUndo(t *testing.T) {
	snapshotMachinesAll(t)
	machinesConfigDefaults()
	machinesLinkMode = machinesLinkRope
	machinesBodies = []machinesBody{
		{x: 100, y: 200, r: 20, pinned: true, color: machinesColorAt(0)},
		{x: 300, y: 200, r: 20, color: machinesColorAt(1)},
	}
	machinesSelected = 0
	machinesJoints = nil
	machinesLinkSelected(true)
	wire, ok := machinesDecodeScene(machinesEncodeScene())
	if !ok || len(wire.Joints) != 1 || wire.LinkMode != machinesLinkRope {
		t.Fatalf("encoded joints = %+v, link mode %d", wire.Joints, wire.LinkMode)
	}
	machinesApplySavedScene(wire, false)
	if len(machinesJoints) != 1 || !machinesJoints[0].rope || machinesLinkMode != machinesLinkRope {
		t.Fatalf("restored joints = %+v, link mode %d", machinesJoints, machinesLinkMode)
	}
	// A bad joint index is dropped on decode.
	bad := []byte(`{"version":1,"bodies":[{"shape":"box","x":10,"y":10},{"shape":"box","x":90,"y":10}],"joints":[{"a":0,"b":9,"rest":80},{"a":0,"b":0,"rest":80},{"a":0,"b":1,"rest":-5}]}`)
	decoded, ok := machinesDecodeScene(bad)
	if !ok || len(decoded.Joints) != 1 || decoded.Joints[0].Rest != 10 {
		t.Fatalf("bad joints were not filtered/clamped: %+v", decoded.Joints)
	}
}

func TestMachinesDuplicateAndMass(t *testing.T) {
	snapshotMachinesAll(t)
	machinesConfigDefaults()
	machinesBodies = []machinesBody{{x: 100, y: 200, w: 50, h: 50, box: true, pinned: true}}
	machinesSelected = 0
	machinesDuplicateSelected()
	if len(machinesBodies) != 2 || machinesSelected != 1 || machinesBodies[1].pinned {
		t.Fatalf("duplicate = %d bodies, sel %d, pinned %v", len(machinesBodies), machinesSelected, machinesBodies[1].pinned)
	}
	if machinesBodies[1].x <= machinesBodies[0].x {
		t.Fatal("duplicate did not offset the copy")
	}
	if !machinesUndo() || len(machinesBodies) != 1 {
		t.Fatal("undo did not remove the duplicate")
	}
	// A bigger body has a smaller inverse mass than a small one.
	big := machinesBody{x: 0, y: 0, w: 100, h: 100, box: true}
	small := machinesBody{x: 0, y: 0, w: 30, h: 30, box: true}
	if big.invMass() >= small.invMass() {
		t.Fatalf("mass did not scale with size: big invMass=%v small invMass=%v", big.invMass(), small.invMass())
	}
}

func TestMachinesCustomPromptSubmit(t *testing.T) {
	snapshotMachinesAll(t)
	oldPrompts := append([]string(nil), machinesAIPrompts...)
	t.Cleanup(func() { machinesAIPrompts = oldPrompts })
	machinesPromptSubmit("a pyramid of 6 boxes")
	if machinesAIPrompt != "a pyramid of 6 boxes" || machinesLastAIPrompt != "a pyramid of 6 boxes" {
		t.Fatalf("prompt not applied: %q / %q", machinesAIPrompt, machinesLastAIPrompt)
	}
	boxes := 0
	for _, b := range machinesBodies {
		if b.box {
			boxes++
		}
	}
	if boxes != 6 {
		t.Fatalf("custom prompt generated %d boxes, want 6", boxes)
	}
	found := false
	for _, p := range machinesAIPrompts {
		if p == "a pyramid of 6 boxes" {
			found = true
		}
	}
	if !found {
		t.Fatal("custom prompt was not added to the O rotation")
	}
	vkTarget = machinesPromptVKTarget
	if got := vkCurrentText(); got != "a pyramid of 6 boxes" {
		t.Fatalf("keyboard text = %q", got)
	}
	if got := vkActionLabel(); !strings.EqualFold(got, "Generate") {
		t.Fatalf("keyboard action = %q", got)
	}
	if got := vkTitle(); !strings.Contains(got, "MACHINES") {
		t.Fatalf("keyboard title = %q", got)
	}
	if got := vkMaxLen(); got != machinesAIPromptMaxLen {
		t.Fatalf("keyboard max len = %d", got)
	}
}

func TestMachinesPanelLinkRows(t *testing.T) {
	snapshotMachinesAll(t)
	machinesConfigDefaults()
	if got := machinesPanelValue(machinesRowLinkMode); got != "Spring" {
		t.Fatalf("default link type = %q", got)
	}
	machinesPanelAdjust(machinesRowLinkMode, 1)
	if machinesLinkMode != machinesLinkRope || machinesPanelValue(machinesRowLinkMode) != "Rope" {
		t.Fatalf("link type toggle = %d / %q", machinesLinkMode, machinesPanelValue(machinesRowLinkMode))
	}
	machinesBodies = []machinesBody{{x: 100, y: 200, r: 20}, {x: 250, y: 200, r: 20}}
	machinesSelected = 0
	machinesJoints = nil
	machinesPanelOpen = true
	machinesPanelRow = machinesRowLink
	scene := machinesScene{}
	scene.handleController(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_A}, nil)
	if machinesPanelOpen || len(machinesJoints) != 1 || !machinesJoints[0].rope {
		t.Fatalf("panel Connect nearest: open=%v joints=%+v", machinesPanelOpen, machinesJoints)
	}
}
