package main

// corebadgate.go — a launch never starts a core file that is proven not to be a
// program this device can run.
//
// JH-YP38MS: a PS2 game started in RetroArch with
// /mnt/SDCARD/RetroArch/.retroarch/cores/pcsx2_libretro.so, which was the
// Windows build (10.5 MB, first bytes "MZ"). RetroArch printed its own words
// for it ("invalid ELF header") and quit after 1.8s, and only then did the
// diagnosis card say what stopped it. The file cannot load, whichever game
// starts in it and whoever starts it, and the answer is known from its first
// four bytes — so the launch is held before anything starts, and said plainly.
//
// The answer for the PS2 on the handheld is ARMSX2 (ps2.go), not PCSX2: the
// launch goes the way a PS2 game with no emulator goes — the setup installs
// ARMSX2 and the game starts in it once it is in. Every other console gets the
// card's message: put a build for this device in its place.
//
// Only a launcher that is itself a core file is looked at here, and only the
// first bytes: this runs on the main thread before a game starts.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func init() {
	gameLaunchRegisterGate(coreFileLaunchGate)
}

// coreHeadsMustBeELF is true where a core file has to be a Linux program: the
// handheld. A PC's cores are Windows libraries that start with "MZ", so a PC
// never holds a launch. Tests set it to check both sides on one machine.
var coreHeadsMustBeELF = runtime.GOOS == "linux"

// coreFileNotProgramProblem is elfNotProgramProblem's words for a launcher that
// is itself a core file, or "" when the file can be a program here. The answer
// is positive evidence, not a guess, and comes from the first bytes only.
func coreFileNotProgramProblem(launcher string) string {
	if !coreHeadsMustBeELF {
		return ""
	}
	launcher = strings.TrimSpace(launcher)
	switch strings.ToLower(filepath.Ext(launcher)) {
	case ".so", ".dll":
	default:
		return ""
	}
	if core, _ := parseCoreFile(filepath.Base(launcher)); normalizeCoreName(core) == "" {
		return ""
	}
	f, err := os.Open(launcher)
	if err != nil {
		return ""
	}
	defer f.Close()
	return elfNotProgramProblem(f)
}

// coreFileLaunchGate holds a launch whose emulator is that kind of core file.
// Main thread, before the game starts.
func coreFileLaunchGate(game libraryGame, launcher string) (bool, error) {
	problem := coreFileNotProgramProblem(launcher)
	if problem == "" {
		return false, nil
	}
	core, _ := parseCoreFile(filepath.Base(launcher))
	label := coreConfigDisplayName(normalizeCoreName(core))
	if ps2IsSystem(game.System) && ps2LauncherForGame(game, func(next string) {
		// JukaHub plays PS2 games in ARMSX2 (ps2.go): start the game in it
		// once the setup has the core in, as a PS2 game with no emulator is
		// started. The pcsx2 file is not touched.
		if err := launchLibraryGame(game, next); err != nil {
			gameLaunchErrorToast(game.Title, err)
		}
	}) {
		logInfo("library", "%s: the %s core %s; PlayStation 2 games start in ARMSX2 instead",
			game.Label(), label, problem)
		return true, nil
	}
	return false, fmt.Errorf("the %s core cannot run on this device: %s. Install a build for this device on the Emulators page, then start the game again",
		label, problem)
}
