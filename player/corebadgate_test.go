package main

// corebadgate_test.go — a core file that is proven not to be a program this
// device can run holds the launch (JH-YP38MS: the Windows pcsx2 build saved as
// pcsx2_libretro.so started and quit after 1.8s).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// handheldCoreRule makes the handheld's rule hold on the machine running the
// test: a core file has to be a Linux program there.
func handheldCoreRule(t *testing.T) {
	old := coreHeadsMustBeELF
	coreHeadsMustBeELF = true
	t.Cleanup(func() { coreHeadsMustBeELF = old })
}

// The gate JH-YP38MS needed: a game whose emulator is that file does not start
// it, and the card says why.
func TestCoreFileLaunchGateHoldsAWindowsCore(t *testing.T) {
	handheldCoreRule(t)
	p := filepath.Join(t.TempDir(), "pcsx2_libretro.so")
	if err := os.WriteFile(p, append([]byte("MZ"), make([]byte, 64)...), 0o644); err != nil {
		t.Fatal(err)
	}
	held, err := coreFileLaunchGate(libraryGame{Path: "game.iso", System: "Mega Drive"}, p)
	if held || err == nil {
		t.Fatalf("the gate did not refuse the Windows core: held=%v err=%v", held, err)
	}
	for _, want := range []string{"pcsx2", "not a program this device can run", "Windows"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the message does not say %q: %v", want, err)
		}
	}
}

func TestCoreFileNotProgramProblem(t *testing.T) {
	handheldCoreRule(t)
	dir := t.TempDir()
	write := func(name string, head []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, head, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// A Windows program or library saved under a .so name.
	windows := write("pcsx2_libretro.so", append([]byte("MZ"), make([]byte, 64)...))
	// An empty copy.
	empty := write("mgba_libretro.so", nil)
	// A real ELF head is not refused by this quick read.
	elf := write("snes9x_libretro.so", append([]byte("\x7fELF"), make([]byte, 64)...))
	// Not a core file, whatever its bytes.
	script := write("launch.sh", []byte("#!/bin/sh\n"))
	for _, tc := range []struct {
		path string
		want bool
	}{
		{windows, true},
		{empty, true},
		{elf, false},
		{script, false},
		{filepath.Join(dir, "missing_libretro.so"), false},
	} {
		if got := coreFileNotProgramProblem(tc.path) != ""; got != tc.want {
			t.Errorf("coreFileNotProgramProblem(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
	// A PC's cores are Windows libraries: nothing is refused there.
	coreHeadsMustBeELF = false
	if got := coreFileNotProgramProblem(windows); got != "" {
		t.Errorf("a PC held a launch: %q", got)
	}
}
