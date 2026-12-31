package main

import (
	"path/filepath"
	"testing"
)

// TestPPSSPPMenuSignalBinary: only JukaHub's PPSSPP 2.0 build (the fork,
// PPSSPPSDL_TrimUI on tg5040) takes its pause menu from SIGUSR2; the 1.20.3
// builds (minui-psp's, JukaHub's save-on-request build: PPSSPPSDL_tg5040) read
// the Menu button themselves through controls.ini, and SIGUSR2 would end them.
func TestPPSSPPMenuSignalBinary(t *testing.T) {
	root, _ := ppssppTestEnv(t)
	forkDir := filepath.Join(root, "builds", "jukahub-2.0.1-test")
	fork := ppssppBuild{Tag: "jukahub-2.0.1-test", Version: "2.0.1", Platform: "tg5040", Dir: forkDir,
		Layout: ppssppLayout{Binary: "Emu/PSP/PPSSPPSDL_TrimUI"}}
	oldDir := filepath.Join(root, "builds", "jukahub-resume-1.20.3-test")
	old := ppssppBuild{Tag: "jukahub-resume-1.20.3-test", Version: "1.20.3", Platform: "tg5040", Dir: oldDir,
		Layout: ppssppLayout{Binary: "PSP.pak/PPSSPP/PPSSPPSDL_tg5040"}}
	st := ppssppState{Builds: []ppssppBuild{old, fork}, Active: fork.Tag}
	got, ok := ppssppMenuSignalBinary(st)
	if !ok || got != filepath.Join(forkDir, "Emu", "PSP", "PPSSPPSDL_TrimUI") {
		t.Fatalf("fork build: got %q, %v", got, ok)
	}
	st.Active = old.Tag
	if bin, ok := ppssppMenuSignalBinary(st); ok || bin != "" {
		t.Fatalf("the 1.20.3 build was taken for one that takes SIGUSR2: %q", bin)
	}
	st.Active = ""
	if bin, ok := ppssppMenuSignalBinary(st); ok || bin != "" {
		t.Fatalf("no active build: got %q, %v", bin, ok)
	}
}

// TestPPSSPPProcIsProgram: a /proc/<pid>/exe link names the build's program,
// also with the kernel's " (deleted)" mark after an update replaced it.
func TestPPSSPPProcIsProgram(t *testing.T) {
	bin := "/mnt/SDCARD/Apps/JukaHub/data/emulators/ppsspp/builds/jukahub-2.0.1-x/Emu/PSP/PPSSPPSDL_TrimUI"
	for _, exe := range []string{bin, bin + " (deleted)", bin + " (deleted) "} {
		if !ppssppProcIsProgram(exe, bin) {
			t.Errorf("%q was not taken for the program", exe)
		}
	}
	for _, exe := range []string{"", bin + ".old", "/mnt/SDCARD/Emus/PSP/PPSSPPSDL_tg5040", bin + "x"} {
		if ppssppProcIsProgram(exe, bin) {
			t.Errorf("%q was taken for the program", exe)
		}
	}
}
