package main

// autoemugate.go — download a compatible core when a game is started and the
// core its launch script names is missing. The gate holds that one launch;
// the player starts the game again when the checked install finishes. It is
// opt-out with the autoEmuInstall setting and never runs for an unasked resume.

import (
	"path/filepath"
	"strings"
)

func init() {
	gameLaunchRegisterGate(autoEmuGate)
}

func autoEmuGate(game libraryGame, launcher string) (bool, error) {
	if !autoEmuEnabled(appConfig) || strings.TrimSpace(launcher) == "" || hakuxUnasked {
		return false, nil
	}
	if !IsTrimuiDevice() || IsWindows() || !IsOnline() || !emuCoreInstallSupported() {
		return false, nil
	}
	if emuInstallingName() != "" || installBarActive() {
		return false, nil
	}
	coreFile := autoEmuCoreFileFromLauncher(launcher)
	if coreFile == "" {
		return false, nil
	}
	name := filepath.Base(coreFile)
	core := normalizeCoreName(strings.TrimSuffix(name, filepath.Ext(name)))
	if coreActiveBinary(core, retroArchCoreDirs()) != "" {
		return false, nil
	}
	plan := autoEmuPlanFor(game.System, coreFile, autoEmuEnv{
		Handheld:    IsTrimuiDevice(),
		Windows:     IsWindows(),
		Online:      IsOnline(),
		CoreInstall: emuCoreInstallSupported(),
		UserStart:   !hakuxUnasked,
	}, emuPublishedCores(), map[string]bool{}, func(candidate string) bool {
		return coreGPUNoBuildHere(candidate) == ""
	})
	if plan == "" || !autoEmuTryOnce(game.Path) {
		return false, nil
	}
	label := coreConfigDisplayName(plan)
	startEmulatorInstall(emuEntry{Name: label, Core: plan})
	tbxPost(func() {
		showToast("Installing "+label+" for "+game.Label()+"; start it again when the install finishes", ToastInfo())
	})
	return true, nil
}
