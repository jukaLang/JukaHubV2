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
// Only a launcher that is itself a core file is looked at here (the core
// started directly), and only the first bytes: this runs on the main thread
// before a game starts, so it must stay a four-byte read.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func init() {
	gameLaunchRegisterGate(coreFileLaunchGate)
}

// coreFileIsNotProgramQuick reports whether launcher is a core file whose first
// bytes are not a program this device can run (a Windows DLL saved as .so, an
// empty copy, a script). The answer is positive evidence, not a guess: the load
// check (elfNotProgramProblem) only refuses a file that is not an ELF at all.
func coreFileIsNotProgramQuick(launcher string) bool {
	launcher = strings.TrimSpace(launcher)
	if launcher == "" {
		return false
	}
	switch strings.ToLower(filepath.Ext(launcher)) {
	case ".so", ".dll":
	default:
		return false
	}
	core, _ := parseCoreFile(filepath.Base(launcher))
	if normalizeCoreName(core) == "" {
		return false
	}
	f, err := os.Open(launcher)
	if err != nil {
		return false
	}
	defer f.Close()
	return elfNotProgramProblem(f) != ""
}

// coreFileLaunchGate holds a launch whose emulator is that kind of core file.
// Main thread, before the game starts.
func coreFileLaunchGate(game libraryGame, launcher string) (bool, error) {
	if !coreFileIsNotProgramQuick(launcher) {
		return false, nil
	}
	core, _ := parseCoreFile(filepath.Base(launcher))
	label := coreConfigDisplayName(normalizeCoreName(core))
	if ps2IsSystem(game.System) && ps2PlaysHere() && ps2FetchSupported() {
		// JukaHub plays PS2 games in ARMSX2 (ps2.go): set it up and start the
		// game in it, as a PS2 game with no emulator is started.
		started := ps2LauncherForGame(game, func(next string) {
			if err := launchLibraryGame(game, next); err != nil {
				gameLaunchErrorToast(game.Title, err)
			}
		})
		if started {
			logInfo("library", "%s: the %s core cannot run here (its file is not a program this device can run); PlayStation 2 games start in ARMSX2 instead",
				game.Label(), label)
			return true, nil
		}
	}
	return false, fmt.Errorf("the %s core cannot run on this device: its file is not a program this device can run (it is a Windows program or library). Install a build for this device on the Emulators page, then start the game again", label)
}
