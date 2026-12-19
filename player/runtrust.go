package main

// runtrust.go — second-press warnings for programs that may have come from
// the chat, the browser or another untrusted source.
//
// JukaHub does not sandbox scripts, Java programs or Windows/Wine programs.
// They run with the app's own account and rights — full system rights when
// JukaHub runs as root on the handheld. These helpers only show a warning and
// ask for a second press; they do not isolate the program.

import (
	"path/filepath"
	"strings"
	"time"
)

// runTrustArmWindow is how long a first press waits for its second one.
const runTrustArmWindow = 6 * time.Second

// runTrustArm is one press waiting for its second press.
type runTrustArm struct {
	path string
	at   time.Time
}

// runTrustArmReady reports whether path was armed within the window.
func runTrustArmReady(a *runTrustArm, path string, now time.Time) bool {
	return a != nil && a.path != "" && filesSamePath(a.path, path) && now.Sub(a.at) <= runTrustArmWindow
}

// runTrustStep handles one press on path at now. start is true when this is
// the second press and the program may run; armed is true when this press
// only armed the warning and the caller must show it.
func runTrustStep(a *runTrustArm, path string, now time.Time) (start, armed bool) {
	if runTrustArmReady(a, path, now) {
		a.path = ""
		return true, false
	}
	if a == nil {
		return false, false
	}
	a.path, a.at = path, now
	return false, true
}

// runTrustAsk asks for a second press on path. warning is the full toast text.
// It returns true when the second press may start the program now.
func runTrustAsk(a *runTrustArm, path, warning string) bool {
	start, armed := runTrustStep(a, path, time.Now())
	if armed {
		PlayNavSound()
		showToast(warning, ToastWarn())
	}
	return start
}

// pathInDownloads reports whether path is inside the folder chat and browser
// downloads are saved to.
func pathInDownloads(path string) bool {
	path = strings.TrimSpace(path)
	dir := strings.TrimSpace(chatSaveDir())
	return path != "" && dir != "" && isPathWithin(filepath.Clean(path), dir)
}

// downloadedProgramExts are extensions that can start code when opened.
var downloadedProgramExts = map[string]bool{
	".exe": true, ".bat": true, ".cmd": true, ".com": true, ".ps1": true,
	".vbs": true, ".vbe": true, ".js": true, ".jse": true, ".wsf": true, ".wsh": true,
	".msi": true, ".msp": true, ".scr": true, ".pif": true, ".cpl": true, ".hta": true,
	".reg": true, ".lnk": true, ".url": true, ".application": true, ".appref-ms": true,
	".jnlp": true, ".msc": true, ".sh": true, ".desktop": true, ".jar": true,
	".py": true, ".pyw": true,
}

// downloadedProgramExt reports whether path's extension can start code.
func downloadedProgramExt(path string) bool {
	return downloadedProgramExts[strings.ToLower(filepath.Ext(path))]
}

// downloadedProgramNeedsConfirm reports whether opening path can start a
// program that may have come from the chat or a web download.
func downloadedProgramNeedsConfirm(path string) bool {
	return pathInDownloads(path) && downloadedProgramExt(path)
}
