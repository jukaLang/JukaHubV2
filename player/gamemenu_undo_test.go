package main

import "testing"

// TestGameMenuUndoLoad checks the in-game Undo load state: it is only offered
// while the hidden undo slot has a state, it is listed as a hideable menu row,
// and a new launch clears it.
func TestGameMenuUndoLoad(t *testing.T) {
	gmStates.mu.Lock()
	oldRom, oldPort, oldAt, oldSlot, oldUndo := gmStates.rom, gmStates.port, gmStates.at, gmStates.slot, gmStates.undo
	gmStates.mu.Unlock()
	t.Cleanup(func() {
		gmStates.mu.Lock()
		gmStates.rom, gmStates.port, gmStates.at, gmStates.slot, gmStates.undo = oldRom, oldPort, oldAt, oldSlot, oldUndo
		gmStates.mu.Unlock()
	})

	gmStatesNoteLaunch("/roms/game.gba", 55355)
	if gmStatesUndoAvailable() {
		t.Fatal("undo load offered before any load")
	}
	gmStates.mu.Lock()
	gmStates.undo = true
	gmStates.mu.Unlock()
	if !gmStatesUndoAvailable() {
		t.Fatal("undo load not offered after a load")
	}
	gmStatesForget()
	if gmStatesUndoAvailable() {
		t.Fatal("a new launch kept the old game's undo load")
	}
	i := gmEntryIndex("undoload")
	if i < 0 || gmEntries[i].item != gmUndoLoad || gmEntryID(gmUndoLoad) != "undoload" {
		t.Fatalf("Undo load is not a hideable menu row: index=%d", i)
	}
}
