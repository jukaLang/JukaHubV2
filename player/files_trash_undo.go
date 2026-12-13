package main

// files_trash_undo.go — Undo for the volume trash.
//
// Deleting an entry moves it into the volume's .trash folder, bounded by age
// and size. The move is remembered in a small stack, so the Files sheet's
// "Undo trash" row brings the most recent move back to where it was.

import (
	"os"
	"path/filepath"
	"sync"
)

// feTrashUndoEntry is one trashed item: where it was, and where it is now.
type feTrashUndoEntry struct {
	orig  string
	trash string
}

// feTrashUndoMax bounds the stack: the trash itself is bounded by size and
// age, so a long undo list would only run out of room.
const feTrashUndoMax = 20

var (
	feTrashUndoMu   sync.Mutex
	feTrashUndoList []feTrashUndoEntry
)

func feTrashUndoCount() int {
	feTrashUndoMu.Lock()
	defer feTrashUndoMu.Unlock()
	return len(feTrashUndoList)
}

// feTrashUndoAdd remembers a move into the trash.
func feTrashUndoAdd(orig, trash string) {
	feTrashUndoMu.Lock()
	defer feTrashUndoMu.Unlock()
	feTrashUndoList = append(feTrashUndoList, feTrashUndoEntry{orig: orig, trash: trash})
	for len(feTrashUndoList) > feTrashUndoMax {
		feTrashUndoList = feTrashUndoList[1:]
	}
}

// feTrashUndoRestore brings the most recent trashed item back to where it
// was. It reports the item's name.
func feTrashUndoRestore() (string, bool) {
	feTrashUndoMu.Lock()
	if len(feTrashUndoList) == 0 {
		feTrashUndoMu.Unlock()
		return "", false
	}
	e := feTrashUndoList[len(feTrashUndoList)-1]
	feTrashUndoMu.Unlock()
	// The item is already gone when the trash was emptied or pruned, so
	// there is nothing to restore for it.
	if _, err := os.Lstat(e.trash); err != nil {
		return "", false
	}
	feTrashUndoMu.Lock()
	feTrashUndoList = feTrashUndoList[:len(feTrashUndoList)-1]
	feTrashUndoMu.Unlock()
	if err := os.Rename(e.trash, e.orig); err != nil {
		// The folder the item came from may be gone too; make it and move.
		if mkdirErr := os.MkdirAll(filepath.Dir(e.orig), 0o755); mkdirErr != nil {
			return "", false
		}
		if err := os.Rename(e.trash, e.orig); err != nil {
			return "", false
		}
	}
	return filepath.Base(e.orig), true
}

func feTrashUndoClear() {
	feTrashUndoMu.Lock()
	feTrashUndoList = nil
	feTrashUndoMu.Unlock()
}
