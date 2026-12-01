package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The firmware keeps its own folders in Emus/ beside the emulators: TrimUI's
// "_theme" and "_sample" hold theme pictures and a sample launcher script, not
// an emulator. They are never tiles on the Emulators page, while a real
// emulator folder beside them still is.
func TestDeviceEmulatorEntriesSkipsFirmwareTemplateFolders(t *testing.T) {
	emus := t.TempDir()
	for _, name := range []string{"GBA", "_theme", "_sample"} {
		dir := filepath.Join(emus, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "launch.sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(emus, ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}

	entries := deviceEmulatorEntries([]string{emus}, "", t.TempDir())
	have := map[string]bool{}
	for _, e := range entries {
		have[strings.ToLower(e.Name)] = true
	}
	if !have["gba"] {
		t.Fatalf("GBA emulator folder is not a tile: %+v", entries)
	}
	for _, name := range []string{"_theme", "_sample", ".hidden"} {
		if have[name] {
			t.Fatalf("%q became an emulator tile", name)
		}
	}
}

func TestEmuFolderIsEmulator(t *testing.T) {
	for name, want := range map[string]bool{
		"GBA":     true,
		"PPSSPP":  true,
		"_theme":  false,
		"_sample": false,
		".media":  false,
		"":        false,
	} {
		if got := emuFolderIsEmulator(name); got != want {
			t.Errorf("emuFolderIsEmulator(%q) = %v, want %v", name, got, want)
		}
	}
}
