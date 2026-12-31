package main

import (
	"path/filepath"
	"strings"
)

// emurepair.go — stubs. The full implementation was removed (it did not
// compile); recovery is a no-op until it is restored.

var emulatorAutoRecoveryEnabled = false

func emulatorRecoverAfterGame(diag *gameDiagLaunch, waitErr error) {}

func emulatorRepairAfterLaunchError(rec *launchRecord, err error) {}

func emuWinSpecForLauncher(launcher string) (emuWinSpec, bool) {
	launcher = strings.TrimSpace(launcher)
	if launcher == "" {
		return emuWinSpec{}, false
	}
	clean := filepath.Clean(launcher)
	for _, spec := range emuWinSpecs {
		if !spec.installable() {
			continue
		}
		if dir, _, ok := emuWinManaged(spec.Name); ok {
			if strings.HasPrefix(clean, filepath.Clean(dir)+string(filepath.Separator)) || clean == filepath.Clean(dir) {
				return spec, true
			}
		}
	}
	base := filepath.Base(clean)
	for _, spec := range emuWinSpecs {
		if !spec.installable() {
			continue
		}
		for _, name := range emuWinLauncherNames(spec.Name) {
			if strings.EqualFold(base, name) {
				return spec, true
			}
		}
	}
	return emuWinSpec{}, false
}
