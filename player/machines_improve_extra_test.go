package main

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestMachinesFooterHintsWired checks that the shared footer dispatches to the
// Machines-specific binding row.
func TestMachinesFooterHintsWired(t *testing.T) {
	hints, ok := machinesFooterHints(machinesSceneName)
	if !ok || len(hints) == 0 {
		t.Fatal("Machines footer hints missing")
	}
	shared := footerHints(nil, SceneConfig{Name: machinesSceneName})
	if len(shared) != len(hints) {
		t.Fatalf("shared footer returned %d hints, want %d", len(shared), len(hints))
	}
}

// TestMachinesUndoAndShakeBindings pins the keyboard and pad shortcuts.
func TestMachinesUndoAndShakeBindings(t *testing.T) {
	snapshotMachinesConfig(t)
	oldUndo := machinesUndoStack
	machinesUndoStack = nil
	t.Cleanup(func() { machinesUndoStack = oldUndo })
	machinesConfigDefaults()
	machinesBodies = []machinesBody{{x: 100, y: 100, r: 20, box: false}}
	machinesSelected = 0
	machinesPaused = false
	scene := machinesScene{}

	scene.handleKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_k}}, nil)
	if machinesPaused || machinesBodies[0].vy == 0 {
		t.Fatal("K did not shake the board")
	}
	scene.handleController(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_GUIDE}, nil)
	if len(machinesBodies) != 1 {
		t.Fatal("Guide changed the board")
	}
	machinesPushUndo()
	machinesBodies = nil
	scene.handleKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_z}}, nil)
	if len(machinesBodies) != 1 {
		t.Fatalf("Z did not undo the clear: bodies=%d", len(machinesBodies))
	}
}

// TestMachinesPanelNewRows pins the Body size, Motion trails, Undo and Shake
// rows added to the settings panel.
func TestMachinesPanelNewRows(t *testing.T) {
	snapshotMachinesConfig(t)
	machinesConfigDefaults()
	if got := machinesPanelValue(machinesRowSize); got != "Normal" {
		t.Fatalf("default body size = %q, want Normal", got)
	}
	machinesPanelAdjust(machinesRowSize, 1)
	if machinesSpawnSize != 2 || machinesPanelValue(machinesRowSize) != "Large" {
		t.Fatalf("size right = %d / %q, want 2 / Large", machinesSpawnSize, machinesPanelValue(machinesRowSize))
	}
	machinesPanelAdjust(machinesRowSize, -1)
	machinesPanelAdjust(machinesRowSize, -1)
	if machinesSpawnSize != 0 || machinesPanelValue(machinesRowSize) != "Small" {
		t.Fatalf("size left = %d / %q, want 0 / Small", machinesSpawnSize, machinesPanelValue(machinesRowSize))
	}
	if !machinesShowTrails || machinesPanelValue(machinesRowTrails) != "On" {
		t.Fatal("trails should start on")
	}
	machinesPanelAdjust(machinesRowTrails, 1)
	if machinesShowTrails || machinesPanelValue(machinesRowTrails) != "Off" {
		t.Fatal("trails row did not turn them off")
	}
	machinesPanelAdjust(machinesRowReset, 1)
	if !machinesShowTrails || machinesSpawnSize != 1 {
		t.Fatal("reset did not restore trails and normal body size")
	}
}
