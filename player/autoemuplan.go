package main

// autoemuplan.go — the decision to download a missing core when a game is
// started. Everything that can be decided without disk or network is in the
// pure planner below, so the test can pin exactly which cores are allowed on
// which board. The installer itself stays the ordinary checked path; this
// file never writes a core.

import (
	"os"
	"path/filepath"
	"strings"
)

const autoEmuSetting = "autoEmuInstall"

// autoEmuEnv is the runtime facts the planner needs, supplied by the gate so
// the planner has no device globals to read.
type autoEmuEnv struct {
	Handheld    bool
	Windows     bool
	Online      bool
	CoreInstall bool
	UserStart   bool // a game the player asked for, not an unasked resume
}

// autoEmuEnabled is the setting, on by default where core installs work: a
// player who starts a game should not have to go to the Emulators page first.
func autoEmuEnabled(c *Config) bool {
	if c == nil {
		return true
	}
	return customBool(c.Variables.Custom, autoEmuSetting, true)
}

// autoEmuPlanFor names a compatible core to download for a game whose launch
// script names one that is missing. It refuses anything not published for the
// device, not playable by the game's system, superseded on this board, or
// already installed. "" means "do not download anything".
func autoEmuPlanFor(system, coreFile string, env autoEmuEnv, index []coreIndexEntry, installed map[string]bool, gpuOK func(string) bool) string {
	if !env.Handheld || env.Windows || !env.Online || !env.CoreInstall || !env.UserStart {
		return ""
	}
	name := filepath.Base(strings.TrimSpace(coreFile))
	core := normalizeCoreName(strings.TrimSuffix(name, filepath.Ext(name)))
	if core == "" || installed[core] {
		return ""
	}
	if !emuCoreChoicePlays(core, system) {
		return ""
	}
	if why := coreTrimuiSuperseded(core, env.Handheld, false); why != "" {
		return ""
	}
	if gpuOK != nil && !gpuOK(core) {
		return ""
	}
	if _, ok := coreIndexEntryFor(index, core); !ok {
		return ""
	}
	return core
}

var autoEmuAttempted = struct {
	seen map[string]bool
}{seen: map[string]bool{}}

// autoEmuTryOnce records a download attempt for one game. A failed download
// must not turn every later start into another attempt; the player can still
// install by hand from the Emulators page or the Game Ready card.
func autoEmuTryOnce(path string) bool {
	if path == "" || autoEmuAttempted.seen[path] {
		return false
	}
	autoEmuAttempted.seen[path] = true
	return true
}

// autoEmuCoreFileFromLauncher reads just the head of a launch script for a
// literal <core>_libretro.so reference, the same cheap read Game Ready uses.
func autoEmuCoreFileFromLauncher(launcher string) string {
	head, err := os.ReadFile(launcher)
	if err != nil {
		return ""
	}
	names := coreNamesIn(string(head))
	if len(names) == 0 {
		return ""
	}
	return names[0]
}
