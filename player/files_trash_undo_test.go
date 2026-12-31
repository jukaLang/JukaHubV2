package main

// files_trash_undo_test.go — the trash's undo: a delete moves the item into
// the volume .trash, and "Undo trash" brings it back to where it was.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFETrashUndoRestores(t *testing.T) {
	withFEGlobals(t)
	feTrashUndoClear()
	t.Cleanup(feTrashUndoClear)
	root, sub := feTestTree(t)
	config := feTestConfig(root)
	config.Variables.Custom["fe_path"] = sub
	feListDirectory(config)
	target := filepath.Join(sub, "a-small.txt")
	if err := feDeleteEntry(config, target); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("the file is still there")
	}
	for _, a := range feActions(config) {
		if a.Kind == feActUndoTrash && !a.Enabled {
			t.Fatal("the Undo trash row must be enabled once something is trashed")
		}
	}
	if got := feTrashUndoCount(); got != 1 {
		t.Fatalf("the undo stack holds %d entries, want 1", got)
	}
	name, ok := feTrashUndoRestore()
	if !ok {
		t.Fatal("nothing to restore")
	}
	if name != "a-small.txt" {
		t.Fatalf("restored %q, want a-small.txt", name)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("the file was not restored: %v", err)
	}
	if got := feTrashUndoCount(); got != 0 {
		t.Fatalf("the undo stack holds %d entries, want 0", got)
	}
	if _, ok := feTrashUndoRestore(); ok {
		t.Fatal("a second restore found an entry")
	}
}

func TestFETrashUndoRowHiddenBeforeAnyDelete(t *testing.T) {
	withFEGlobals(t)
	root, sub := feTestTree(t)
	config := feTestConfig(root)
	config.Variables.Custom["fe_path"] = sub
	feListDirectory(config)
	for _, a := range feActions(config) {
		if a.Kind == feActUndoTrash && a.Enabled {
			t.Fatal("the Undo trash row must be hidden before anything is trashed")
		}
	}
}

func TestFETrashUndoClearAfterEmptyTrash(t *testing.T) {
	withFEGlobals(t)
	feTrashUndoClear()
	t.Cleanup(feTrashUndoClear)
	root, sub := feTestTree(t)
	config := feTestConfig(root)
	config.Variables.Custom["fe_path"] = sub
	feListDirectory(config)
	target := filepath.Join(sub, "a-small.txt")
	if err := feDeleteEntry(config, target); err != nil {
		t.Fatal(err)
	}
	if n, err := feEmptyTrash(config); err != nil || n != 1 {
		t.Fatalf("empty trash: %d, %v", n, err)
	}
	if got := feTrashUndoCount(); got != 0 {
		t.Fatalf("the undo stack holds %d entries after emptying, want 0", got)
	}
	if _, ok := feTrashUndoRestore(); ok {
		t.Fatal("restore after emptying found an entry")
	}
}

func TestFEBatchSizeSuffix(t *testing.T) {
	dir := t.TempDir()
	small := filepath.Join(dir, "small.txt")
	if err := os.WriteFile(small, make([]byte, 16), 0o644); err != nil {
		t.Fatal(err)
	}
	suffix := feBatchSizeSuffix([]string{small})
	if suffix != "" {
		t.Fatalf("a small batch got a size suffix %q", suffix)
	}
	large := filepath.Join(dir, "large.bin")
	if err := os.WriteFile(large, make([]byte, feOpLargeFileSize+1), 0o644); err != nil {
		t.Fatal(err)
	}
	suffix = feBatchSizeSuffix([]string{large})
	if suffix == "" {
		t.Fatal("a large batch got no size suffix")
	}
	t.Log(suffix)
}
