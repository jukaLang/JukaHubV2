package main

// ppsspp_menu_signal.go — Menu opens PPSSPP's own pause menu in JukaHub's
// PPSSPP 2.0 build.
//
// PPSSPP's SDL front end turns SDL's Guide button (the handheld's Menu key)
// into NKCODE_BACK, which controls.ini's Pause = 10-4 maps to the pause menu
// (ppsspp_trimui_setup.go). That holds for the 1.20.3 builds: minui-psp's and
// JukaHub's own save-on-request build. JukaHub's PPSSPP 2.0 build
// (JuggyMcNutty's ppsspp-powervr-handhelds, ppssppIsForkBuild) is compiled with
// its HANDHELD_SIGNALS option: its SDL front end drops the Guide button ("the
// gamepad Guide button is left to the OS") and SIGUSR2 opens the pause menu
// instead (SIGUSR1 saves a state and quits). So when Menu goes down in a game
// while that build runs, JukaHub — which started PPSSPP itself — sends it
// SIGUSR2. No other build is ever signalled: SIGUSR2 ends a program that does
// not handle it.

import (
	"path/filepath"
	"strings"
)

// ppssppMenuSignalBinary is the program of the build that takes its pause menu
// from SIGUSR2: the active build when it is JukaHub's PPSSPP 2.0 build, and
// false for every other build (minui-psp's, JukaHub's 1.20.3 save-on-request
// build) and when none is active.
func ppssppMenuSignalBinary(st ppssppState) (string, bool) {
	b, ok := st.build(st.Active)
	if !ok || !ppssppIsForkBuild(b) {
		return "", false
	}
	bin := strings.TrimSpace(b.binary())
	if bin == "" {
		return "", false
	}
	return filepath.Clean(bin), true
}

// ppssppProcIsProgram reports whether a /proc/<pid>/exe link (as readlink
// gives it) is program: the path itself, or the same with the kernel's
// " (deleted)" mark when an update replaced the file.
func ppssppProcIsProgram(exe, program string) bool {
	exe = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(exe), " (deleted)"))
	return exe != "" && filepath.Clean(exe) == filepath.Clean(program)
}
