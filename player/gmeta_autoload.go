package main

// gmeta_autoload.go — the per-game "Load newest save state" switch.
//
// Every RetroArch launch from the library already turns on savestate_auto_load
// (savestate_resume.go), so the game comes back from its auto state. The auto
// state is only what RetroArch wrote when the game closed cleanly; a state the
// player saved to a slot after that — a quick save, or the in-game menu's save
// slot before a crash or a power cut — is newer but was never loaded.
//
// With the switch on (game-options.json "auto_load_newest"), the launch copies
// the game's newest state over the auto state before RetroArch starts
// (gmetaNewestState, gmetaStageState), as the game page's save strip does for a
// numbered slot the player picks. The player skips the strip: any start — Play,
// Resume, Continue or a power-on resume — continues from the newest moment. The
// old auto state becomes the previous auto save, and the stage mark
// (gmetaStaged) keeps prepareGameMenuStates from rotating the copy a second
// time.
//
// It follows the rules prepareSavestateResume already sets: RetroArch only,
// with savestateResume on. ARMSX2 (PS2), cores with no .info system id and
// RetroAchievements hardcore starts turn auto-load off, so nothing is staged
// there; a state the player picked on the game page is already staged and
// wins over the newest one.

import (
	"path/filepath"
	"strings"
	"time"
)

// gmetaNewestState picks the state auto-load starts from: the one written
// last among the auto state and the numbered slots. The previous auto save is
// a backup, not a candidate: starting from it trades the two dates
// (gmetaSwapPrevAuto), so picking it again would undo that choice at the next
// start. A tie keeps the auto state — it is already what RetroArch loads, so
// nothing is copied — and between two slots the lower slot number wins. Pure.
func gmetaNewestState(states []gmetaState) (gmetaState, bool) {
	var best gmetaState
	found := false
	for _, st := range states {
		if st.Slot == gmetaPrevAutoSlot {
			continue
		}
		if !found || gmetaStateNewer(st, best) {
			best, found = st, true
		}
	}
	return best, found
}

// gmetaStateNewer reports whether a is the state to prefer over b: newer
// first, then the auto state, then the lower slot number. Pure.
func gmetaStateNewer(a, b gmetaState) bool {
	if !a.Time.Equal(b.Time) {
		return a.Time.After(b.Time)
	}
	if (a.Slot == gmetaAutoSlot) != (b.Slot == gmetaAutoSlot) {
		return a.Slot == gmetaAutoSlot
	}
	return a.Slot < b.Slot
}

// prepareGameAutoLoad is the launch-time hook for the switch
// (gameLaunchPrepareAll, between prepareSavestateResume and
// prepareGameMenuStates, whose rotation consumes the stage mark).
// resumeConfigured is prepareSavestateResume's answer: only when it found a
// RetroArch config and wrote the launch's switches can auto-load happen. It
// returns true when it staged a state. It never blocks or fails a launch.
func prepareGameAutoLoad(launcher string, game libraryGame, resumeConfigured bool) bool {
	if !resumeConfigured || strings.TrimSpace(game.Path) == "" || !retroArchLauncher(launcher) {
		return false
	}
	if !gameOptionsFor(game.Path).AutoLoadNewest {
		return false
	}
	// The launch's own switches turn auto-load off for ARMSX2 (PCSX2
	// snapshots) and cores with no .info system id (prepareSavestateResume):
	// staging would replace the auto save for a load that cannot happen.
	if !savestateAutoLoadAllowed(launcher, game.System) {
		return false
	}
	// Hardcore play refuses save states; a staged copy would only replace the
	// auto save (raach_settings.go, gmetaPlayWith's own check).
	if raachHardcoreAhead(launcher) {
		return false
	}
	states := gmetaListStates(game.Path, gmetaStateDirs(game.Path))
	// A state the player picked on the game page is already staged for this
	// start (gmeta_ui.go gmetaPlayWith): it wins over the newest one.
	if staged := gmetaStagedPath(); staged != "" {
		for _, st := range states {
			if st.Slot == gmetaAutoSlot && strings.EqualFold(filepath.Clean(st.Path), staged) {
				return false
			}
		}
	}
	st, ok := gmetaNewestState(states)
	if !ok || st.Slot < 0 {
		return false
	}
	if err := gmetaStageState(st); err != nil {
		logWarn("resume", "cannot auto-load the newest save state of %s: %v", filepath.Base(game.Path), err)
		return false
	}
	logInfo("resume", "auto-loading the newest save state of %s (%s)", filepath.Base(game.Path), gmetaStateLabel(st))
	return true
}

// gameAutoLoadSheet caches the launcher the options sheet's game starts in,
// for the row's hint: finding a game's launcher reads the card, and the hint
// is drawn every frame. Main thread.
var gameAutoLoadSheet struct {
	path, emulator string
	at             time.Time
	ok             bool
}

// gameAutoLoadSheetOK reports whether the sheet's game can use the switch: the
// emulator it starts in is RetroArch or, when none resolves yet, one of its
// RetroArch choices is. Main thread.
func gameAutoLoadSheetOK(game libraryGame) bool {
	c := &gameAutoLoadSheet
	emulator := gameOptsUI.opts.Emulator
	if c.path == game.Path && c.emulator == emulator && time.Since(c.at) < 3*time.Second {
		return c.ok
	}
	c.path, c.emulator, c.at, c.ok = game.Path, emulator, time.Now(), false
	if launcher := resolveGameLauncherFor(game); launcher != "" {
		c.ok = retroArchLauncher(launcher)
		return c.ok
	}
	for _, e := range gameOptsUI.emulators {
		if retroArchLauncher(e.Launch) {
			c.ok = true
			break
		}
	}
	return c.ok
}

// gameAutoLoadSheetHint is the row's second line: what the switch does, or
// what it still needs.
func gameAutoLoadSheetHint(game libraryGame) string {
	if !gameAutoLoadSheetOK(game) {
		return "Needs a RetroArch emulator · pick it in the Emulator row"
	}
	return "RetroArch games start from their newest save state, not only the auto state"
}
