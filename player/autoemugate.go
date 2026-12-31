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
