package main

// setupfolders.go — first-run folder check.
//
// A copy of JukaHub that lost a folder on the way to the SD card (a partial
// extract, a card that was tidied by hand, an older archive) used to fail
// quietly: the tools were "missing", settings would not save, and nothing said
// why. This check runs once at startup, creates every folder the app needs
// (data/ for settings, saves and caches; required/ for yt-dlp, ffmpeg and
// ffprobe) when it is absent, and announces what it did through a toast once
// the first frame is up — so no folder ever has to be created by hand.
//
// DataDir() itself calls MkdirAll, so it cannot be used to detect a missing
// folder: by the time it returns, the folder exists whether or not it did
// before. dataDirPath() below reproduces its path resolution without creating
// anything, so the check sees the real on-disk state first.

import (
	"os"
	"path/filepath"
	"strings"
)

var (
	appFoldersNoticePending bool
	appFoldersNoticeText    string
)

// dataDirPath returns where DataDir() would put user data, without creating it.
func dataDirPath() string {
	if IsWindows() {
		if p := sdlGetPrefPath("uk.co.jukahub", "JukaHub"); strings.TrimSpace(p) != "" {
			return p
		}
		appData := os.Getenv("APPDATA")
		if strings.TrimSpace(appData) == "" {
			appData = filepath.Join(os.Getenv("USERPROFILE"), "AppData", "Roaming")
		}
		return filepath.Join(appData, "JukaHub")
	}
	exeDir, err := P().ExecutableDir()
	if err != nil {
		return ""
	}
	return filepath.Join(exeDir, "data")
}

// ensureAppFolders creates the folders JukaHub needs to run and reports which
// ones it had to create. It is safe to call on every start: existing folders
// are left untouched, and a failure to create one is recorded but does not
// stop the app.
func ensureAppFolders() []string {
	candidates := []string{dataDirPath(), strings.TrimSpace(P().RequiredDir())}
	var created []string
	seen := map[string]bool{}
	for _, dir := range candidates {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		clean := filepath.Clean(dir)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		if _, err := os.Stat(clean); err == nil {
			continue // already on disk
		}
		if err := P().MkdirAll(clean, 0o755); err != nil {
			logWarn("setup", "could not create folder %s: %v", clean, err)
			continue
		}
		created = append(created, filepath.Base(clean))
	}
	if len(created) > 0 {
		appFoldersNoticePending = true
		appFoldersNoticeText = "Created missing folders: " + strings.Join(created, ", ")
		logInfo("setup", "%s", appFoldersNoticeText)
	}
	return created
}

// appFoldersShowPendingNotice announces the created folders on a frame the user
// can see, the same way the auto-start default is announced.
func appFoldersShowPendingNotice() {
	if !appFoldersNoticePending {
		return
	}
	if onboarding.active || gameScreenSuspended() {
		return
	}
	appFoldersNoticePending = false
	if appFoldersNoticeText != "" {
		showToast(appFoldersNoticeText, ToastInfo())
	}
}
