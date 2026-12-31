package main

// autoemugate.go — download a compatible core when a game is started and
// either its console has no emulator or the core its script names is missing.
// The install is the ordinary checked one; when it finishes, the same game is
// started again automatically. It is opt-out with the autoEmuInstall setting,
// never runs for an unasked resume, and never retries a failed download in
// the same run.

import (
	"path/filepath"
	"strings"
	"time"
)

func init() {
	gameLaunchRegisterGate(autoEmuGate)
}

// autoEmuResume lets the automatic relaunch past this gate and Game Ready.
var autoEmuResume string

func autoEmuGate(game libraryGame, launcher string) (bool, error) {
	if autoEmuResume == game.Path {
		autoEmuResume = ""
		return false, nil
	}
	if !autoEmuEnabled(appConfig) || hakuxUnasked {
		return false, nil
	}
	if IsWindows() {
		// Windows auto-install of a missing core is handled by the desktop
		// emulator updater; nothing to gate here.
		return false, nil
	}
	// A desktop-only console's core is never published for these boards; the
	// console's own setup gate (Dolphin, ARMSX2) handles the ones that play.
	if _, desktop := emuDesktopSystemFor(game.System); desktop {
		return false, nil
	}
	if !IsTrimuiDevice() || IsWindows() || !IsOnline() || !emuCoreInstallSupported() {
		return false, nil
	}
	if emuInstallingName() != "" || installBarActive() {
		return false, nil
	}

	env := autoEmuEnv{
		Handheld:    IsTrimuiDevice(),
		Windows:     IsWindows(),
		Online:      IsOnline(),
		CoreInstall: emuCoreInstallSupported(),
		UserStart:   !hakuxUnasked,
	}
	gpuOK := func(core string) bool { return coreGPUNoBuildHere(core) == "" }
	refused := func(core, crc string) bool {
		_, bad := coreBuildRefused(core, crc)
		return bad
	}
	surveyOK := func(core string) bool { return coreSurveyMisfit(core) == "" }
	index := emuPublishedCores()
	installed := map[string]bool{}

	core, nextLauncher := "", strings.TrimSpace(launcher)
	if nextLauncher != "" && !regularFile(nextLauncher) {
		// A broken emulator folder (its launcher gone) is not a dead end: the
		// console's core is installed in its place and the game starts there.
		logInfo("emulators", "auto-install: %s names a launcher that is gone (%s); using a core instead", filepath.Base(game.Path), nextLauncher)
		nextLauncher = ""
	}
	if nextLauncher == "" {
		core = autoEmuPlanForSystem(game.System, emuMoreCoreCandidates(game.System), env, index, installed, gpuOK, refused, surveyOK)
	} else {
		coreFile := autoEmuCoreFileFromLauncher(nextLauncher)
		if coreFile == "" {
			return false, nil
		}
		name := filepath.Base(coreFile)
		candidate := normalizeCoreName(strings.TrimSuffix(name, filepath.Ext(name)))
		if coreActiveBinary(candidate, retroArchCoreDirs()) != "" {
			return false, nil
		}
		core = autoEmuPlanFor(game.System, coreFile, env, index, installed, gpuOK, refused, surveyOK)
	}
	if core == "" || !autoEmuTryOnce(game.Path, time.Now()) {
		return false, nil
	}

	label := coreConfigDisplayName(core)
	startEmulatorInstall(emuEntry{Name: label, Core: core})
	tbxPost(func() {
		showToast("Installing "+label+" for "+game.Label()+"; the game starts when it is ready", ToastInfo())
	})
	autoEmuWatch(game, core, nextLauncher)
	return true, nil
}

// autoEmuWatch waits for the checked install to land, then re-enters the
// launch on the main thread. If the player moved to another screen, or the
// install never produced a core, it leaves them alone.
func autoEmuWatch(game libraryGame, core, launcher string) {
	go func() {
		deadline := time.Now().Add(3 * time.Minute)
		for time.Now().Before(deadline) {
			time.Sleep(500 * time.Millisecond)
			if exitRequested.Load() || gameScreenSuspended() || emuInstallBusy() {
				return
			}
			path := coreActiveBinary(core, retroArchCoreDirs())
			if path == "" {
				continue
			}
			if launcher == "" {
				launcher = path
			}
			tbxPost(func() {
				if exitRequested.Load() || gameScreenSuspended() {
					return
				}
				autoEmuResume = game.Path
				err := launchLibraryGame(game, launcher)
				autoEmuResume = ""
				if err != nil {
					gameLaunchErrorToast(game.Label(), err)
				}
			})
			return
		}
	}()
}

// emuInstallBusy says whether an emulator install owns the install bar or a
// named slot right now. The launch gate uses the same guard.
func emuInstallBusy() bool {
	return installBarActive() || emuInstallingName() != ""
}

// autoEmuGateWindows is the launch gate's PC half: a game with no emulator at
// all downloads the one JukaHub installs for its console, then starts in it.
// A Windows emulator JukaHub installed whose executable is gone is reinstalled
// by the same path (the installer lays the release over the folder).
func autoEmuGateWindows(game libraryGame, launcher string) (bool, error) {
	if !emulatorAutoRecoveryEnabled || !IsOnline() || emuInstallBusy() {
		return false, nil
	}
	if !gameReadyApplies(game) {
		return false, nil
	}
	launcher = strings.TrimSpace(launcher)
	if launcher != "" && regularFile(launcher) {
		return false, nil
	}
	e, ok := windowsAutoInstallEntry(game, launcher)
	if !ok {
		return false, nil
	}
	if !autoEmuTryOnce(game.Path, time.Now()) {
		return false, nil
	}
	name := emuTileDisplayName(e.Name)
	if e.Core != "" {
		name = coreConfigDisplayName(e.Core)
	}
	if via := strings.TrimSpace(e.Via); via != "" {
		name = emuTileDisplayName(via)
	}
	logInfo("emulators", "auto-install: %s has no usable emulator; downloading %s", filepath.Base(game.Path), name)
	startEmulatorInstall(e)
	tbxPost(func() {
		ShowToast("Downloading "+name+" for "+game.Label()+"; the game starts when it is ready", ToastKindInfo)
	})
	autoEmuWatchWindows(game)
	return true, nil
}

// windowsAutoInstallEntry picks what JukaHub can install for a PC game with
// no usable launcher: the console's Windows emulator, its Roms/ row, or the
// default libretro core. ok is false when nothing installable matches or the
// launcher that failed is not JukaHub's to replace.
func windowsAutoInstallEntry(game libraryGame, launcher string) (emuEntry, bool) {
	if launcher != "" {
		if spec, ok := emuWinSpecForLauncher(launcher); ok && spec.installable() {
			return emuEntry{Name: spec.Name, Status: emuMissing}, true
		}
		if ext := strings.ToLower(filepath.Ext(launcher)); ext == ".dll" {
			if core, _ := parseCoreFile(filepath.Base(launcher)); normalizeCoreName(core) != "" {
				core = normalizeCoreName(core)
				return emuEntry{Name: coreConfigDisplayName(core), Core: core, Status: emuMissing}, true
			}
		}
		return emuEntry{}, false
	}
	system := strings.TrimSpace(game.System)
	if sys, desktop := emuDesktopSystemFor(system); desktop && sys.Emulator != "" {
		if spec, ok := emuWinSpecFor(sys.Emulator); ok && spec.installable() {
			return emuEntry{Name: spec.Name, Status: emuMissing}, true
		}
	}
	entries := emulatorEntries()
	if idx := emulatorEntryForSystem(entries, system); idx >= 0 {
		e := entries[idx]
		if e.Status == emuAvailable {
			return emuEntry{}, false
		}
		if e.Status == emuMissing && !e.Pinned {
			if name := emuWinStandaloneFor(e); name != "" {
				if spec, ok := emuWinSpecFor(name); ok && spec.installable() {
					return e, true
				}
			}
			if core := emuCoreForEntry(e); core != "" && emuCoreInstallSupported() {
				return e, true
			}
		}
	}
	core := normalizeCoreName(defaultCoreForSystem(system))
	if core == "" || !emuCoreInstallSupported() {
		return emuEntry{}, false
	}
	if index := emuPublishedCores(); len(index) > 0 {
		if _, ok := coreIndexEntryFor(index, core); !ok {
			return emuEntry{}, false
		}
	}
	return emuEntry{Name: coreConfigDisplayName(core), Core: core, Status: emuMissing}, true
}

// autoEmuWatchWindows waits for the launch's install to finish, then starts
// the game again in the emulator that landed. If the install never started or
// produced no launcher, it leaves the player where the installer left them.
func autoEmuWatchWindows(game libraryGame) {
	go func() {
		start := time.Now()
		deadline := start.Add(emuWinInstallTimeout + 2*time.Minute)
		sawBusy := false
		for time.Now().Before(deadline) {
			time.Sleep(500 * time.Millisecond)
			if exitRequested.Load() {
				return
			}
			if emuInstallBusy() {
				sawBusy = true
				continue
			}
			if !sawBusy && time.Since(start) < 2*time.Second {
				continue
			}
			if gameScreenSuspended() {
				return
			}
			launcher := strings.TrimSpace(resolveGameLauncherFor(game))
			if launcher == "" || !regularFile(launcher) {
				invalidateEmulatorCache()
				launcher = strings.TrimSpace(resolveGameLauncherFor(game))
			}
			if launcher == "" || !regularFile(launcher) {
				return
			}
			tbxPost(func() {
				if exitRequested.Load() || gameScreenSuspended() {
					return
				}
				autoEmuResume = game.Path
				err := launchLibraryGame(game, launcher)
				autoEmuResume = ""
				if err != nil {
					gameLaunchErrorToast(game.Label(), err)
				}
			})
			return
		}
	}()
}
