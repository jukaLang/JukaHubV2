package main

// fontmissing.go — repairs a missing bundled UI font and keeps text drawn.
//
// The UI draws in Inter-Regular.ttf next to the executable. If that file is
// gone (an unpacked build, a deleted asset), the first font open would fail and
// every label would be blank. Instead:
//
//   - the missing Inter file is fetched into the executable's folder from the
//     same google/fonts repositories the other font downloads use, and the UI
//     switches back to it as soon as it lands;
//   - until then, or if no download is possible (offline, read-only folder,
//     file no longer served), the UI draws in the best default face this
//     machine already has (Segoe UI, Arial, DejaVu Sans, Roboto, ...).
//
// Downloads never start under go test.

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/ttf"
)

// missingUIFontTimeout bounds the whole missing-font download, both mirrors.
const missingUIFontTimeout = 90 * time.Second

// missingUIFontState makes sure one repair runs per process.
var missingUIFontState struct {
	sync.Mutex
	started bool
}

// missingUIFontMirrors are the addresses of the bundled Inter regular cut, in
// the order they are tried. The file in google/fonts is the exact variable
// Inter cut JukaHub ships as Inter-Regular.ttf.
func missingUIFontMirrors(name string) []string {
	if !strings.EqualFold(filepath.Base(name), homeUIFontFile) {
		return nil
	}
	const path = "ofl/inter/Inter%5Bopsz,wght%5D.ttf"
	return []string{
		"https://raw.githubusercontent.com/" + uiFontRepoGoogle + "/main/" + path,
		"https://cdn.jsdelivr.net/gh/" + uiFontRepoGoogle + "@main/" + path,
	}
}

// missingUIFontEnsure starts repairing the bundled Inter when its file is not
// on disk. Main thread; safe to call more than once.
func missingUIFontEnsure() {
	if testing.Testing() {
		return
	}
	if uiFontFileExists(resolvePath(homeUIFontFile)) {
		return
	}
	missingUIFontState.Lock()
	if missingUIFontState.started {
		missingUIFontState.Unlock()
		return
	}
	missingUIFontState.started = true
	missingUIFontState.Unlock()
	go missingUIFontDownload()
}

// missingUIFontDownload fetches Inter-Regular.ttf into the executable's folder.
// On success the main loop drops the font caches so the next frame draws in
// Inter; on failure the default-face fallback stays in use.
func missingUIFontDownload() {
	dest := filepath.Join(exeDir(), homeUIFontFile)
	name := homeUIFontFile
	logWarn("font", "%s is missing; downloading it to %s", name, dest)

	uiFontDL.Lock()
	tookLock := false
	if uiFontDL.id == "" {
		uiFontDL.id, uiFontDL.percent = "inter", 0
		tookLock = true
	}
	uiFontDL.Unlock()
	if tookLock {
		defer func() {
			uiFontDL.Lock()
			uiFontDL.id, uiFontDL.percent = "", 0
			uiFontDL.Unlock()
		}()
	}

	ctx, cancel := context.WithTimeout(context.Background(), missingUIFontTimeout)
	defer cancel()
	client := uiFontHTTPClient()
	var lastErr error
	for _, address := range missingUIFontMirrors(name) {
		if ctx.Err() != nil {
			if lastErr == nil {
				lastErr = ctx.Err()
			}
			break
		}
		if err := uiFontDownloadTo(ctx, client, address, dest, "Inter", 0, 100); err != nil {
			lastErr = err
			logInfo("font", "Inter from %s: %v", address, err)
			continue
		}
		uiFontForgetCoverage(dest)
		homeUIFontSourceRetire(dest)
		logInfo("font", "downloaded missing %s to %s", name, dest)
		tbxPost(func() {
			a11yRefreshFonts()
			fontStyleCache = make(map[string]*ttf.Font)
			for size := range homeUIInterFonts {
				delete(homeUIInterFonts, size)
			}
			ShowToast("Downloaded missing font: Inter", ToastKindSuccess)
		})
		return
	}
	if lastErr == nil {
		lastErr = context.DeadlineExceeded
	}
	logWarn("font", "could not download missing %s: %v; using the default font", name, lastErr)
	tbxPost(func() {
		ShowToast("Could not download Inter · using the default font", ToastKindWarning)
	})
}

// defaultUIFontFallback is the default face for a missing UI font: the best
// face already on this machine that can draw the interface language.
var defaultUIFontFallback struct {
	sync.Mutex
	resolved bool
	path     string
}

func defaultUIFontFallbackReset() {
	defaultUIFontFallback.Lock()
	defaultUIFontFallback.resolved = false
	defaultUIFontFallback.path = ""
	defaultUIFontFallback.Unlock()
}

// defaultUIFontFallbackPath returns the fallback face's file, or "" when the
// machine has none.
func defaultUIFontFallbackPath() string {
	defaultUIFontFallback.Lock()
	defer defaultUIFontFallback.Unlock()
	if defaultUIFontFallback.resolved {
		return defaultUIFontFallback.path
	}
	defaultUIFontFallback.path = findDefaultUIFontFallback()
	defaultUIFontFallback.resolved = true
	return defaultUIFontFallback.path
}

func findDefaultUIFontFallback() string {
	dirs := defaultLegibleFontDirs()
	// Handheld and Android system font folders (harmless when absent).
	dirs = append(dirs, "/system/fonts", "/system/fonts/app")
	files := legibleScanDirs(dirs)
	defaults := []string{
		"segoeui.ttf", "arial.ttf", "dejavusans.ttf", "liberationsans-regular.ttf",
		"roboto-regular.ttf", "droidsans.ttf", "notosans-regular.ttf",
		"verdana.ttf", "tahoma.ttf", "calibri.ttf",
	}
	for _, name := range defaults {
		if path, ok := files[strings.ToLower(name)]; ok && uiFontLanguageGap(path) == 0 {
			return path
		}
	}
	for _, face := range legibleFontFaces {
		path := legibleFirstFile(files, legibleFaceNames(face, false))
		if path == "" || uiFontLanguageGap(path) != 0 {
			continue
		}
		return path
	}
	return ""
}
