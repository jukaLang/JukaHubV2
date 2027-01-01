package main

// wpebrowser.go — the WPE browser as the handheld's alternative full-web
// browser.
//
// JukaHub's own Browser (browser.go) stays the default everywhere: it is what
// every link opens, and its reader draws what a small, deliberate engine can.
// Some pages need a real WebKit — Google's results, web apps, WebGL, video in
// the page — and on a TrimUI handheld the WPE Browser
// (github.com/matweew/wpe-tsp, WPE WebKit 2.54 built for the Smart Pro, Brick
// and Brick Pro) is that browser. JukaHub does not bundle it: it is a whole
// self-contained app, so a person chooses it once — from Settings → Browser,
// or from a page that needs it — JukaHub asks before it downloads anything,
// and the release is installed into Apps/WPE, where the firmware's own Apps
// menu lists it like any other app.
//
// The download follows the toolbox's rules (SECURITY.md, "Toolbox and
// helper-tool downloads"): the repo is on the approved list
// (allowedToolRepos), the release asset is matched on stable name tokens, the
// archive is checked against the SHA-256 the GitHub release API reports for
// it, staged on the SD card (never /tmp, which is a small tmpfs) and unpacked
// with the entry-checked extractor. Launching follows the Apps launcher: sh
// reads the app's own launch.sh (the absolute path is an operand, not code),
// and a page address goes to it as one argument, so no shell ever parses a
// URL. An update keeps the files the browser owns (its settings, its
// self-updated yt-dlp), the way the project's own deploy script does.
//
// Removing is a Settings row's confirm: the app folder and its browsing data
// on the internal storage both go.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// wpeRepo is the one release source the browser is ever downloaded from, and
// wpeVersionKey is the jukauser.json key that remembers which release JukaHub
// installed (a copy installed by hand has no version JukaHub knows).
const (
	wpeRepo       = "matweew/wpe-tsp"
	wpeVersionKey = "browserWPEVersion"
)

// wpeSDRoot is the SD card the launcher runs from, so Apps/WPE is the exact
// path the WPE package asks for (/mnt/SDCARD/Apps/WPE).
func wpeSDRoot() string {
	root := strings.TrimSpace(trimuiSDRootFn())
	if root == "" {
		root = "/mnt/SDCARD"
	}
	return root
}

// wpeDeviceDir is where an install lives, installed or not: the path the WPE
// package itself requires.
func wpeDeviceDir() string { return filepath.Join(wpeSDRoot(), "Apps", "WPE") }

// wpeLaunchScript is the installed browser's launcher, when what is in
// Apps/WPE really is the WPE browser: launch.sh and config.json from the
// package, and the browser binary they run.
func wpeLaunchScript() string {
	dir := wpeDeviceDir()
	for _, name := range []string{"launch.sh", "config.json", filepath.Join("bin", "wpe-tsp")} {
		st, err := os.Stat(filepath.Join(dir, name))
		if err != nil || !st.Mode().IsRegular() {
			return ""
		}
	}
	return filepath.Join(dir, "launch.sh")
}

// wpeBrowserInstalled reports whether the WPE browser is installed where the
// package installs it.
func wpeBrowserInstalled() bool { return wpeLaunchScript() != "" }

// wpeStoredVersion is the release tag JukaHub installed ("" when it was
// installed some other way), and wpeVersionLabel is what rows and sheets call
// it.
func wpeStoredVersion(c *Config) string { return brwSetting(c, wpeVersionKey) }

func wpeVersionLabel(c *Config) string {
	if v := strings.TrimPrefix(strings.TrimSpace(wpeStoredVersion(c)), "v"); v != "" {
		return "WPE " + v
	}
	return "Installed"
}

// wpeSameTag compares a stored tag with a release tag without their "v".
func wpeSameTag(stored, tag string) bool {
	trim := func(s string) string { return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "v") }
	return trim(stored) != "" && trim(stored) == trim(tag)
}

// wpeIsRunning reports whether the WPE browser is running now: its processes
// carry the app folder in their command line, or run a program from it (the
// browser, WebKit's helpers, the bundled mpv). An update or a removal refuses
// while it is, so a running browser is never deleted under itself.
func wpeIsRunning() bool {
	dir := wpeDeviceDir()
	prefix := dir + string(os.PathSeparator)
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		if target, lerr := os.Readlink("/proc/" + e.Name() + "/exe"); lerr == nil && strings.HasPrefix(target, prefix) {
			return true
		}
		if data, rerr := os.ReadFile("/proc/" + e.Name() + "/cmdline"); rerr == nil && bytes.Contains(data, []byte(dir)) {
			return true
		}
	}
	return false
}

// ── Asking, downloading, updating, removing ──────────────────────────────

// wpeBusy is one install at a time: a second press on Download while the
// first release is still arriving must not start a second download.
var wpeBusy atomic.Bool

// errWPEUpToDate is what an update reports when the installed release is
// already the newest one.
var errWPEUpToDate = errors.New("the WPE browser is already the latest release")

// wpeOfferDownload is the question before the download: Settings → Browser
// opens it when WPE is picked without being installed, and so does a page
// that needs a full browser. Nothing downloads until Download is pressed.
func wpeOfferDownload(c *Config) {
	if wpeBrowserInstalled() {
		wpeManageSheet(c)
		return
	}
	tbxOpenSheet(c, tbxSheetSpec{
		title:    "Download the WPE browser?",
		subtitle: "A full WebKit browser for this handheld",
		icon:     "globe",
		body: "WPE Browser (WPE WebKit 2.54) draws pages JukaHub's own Browser cannot: web apps, Google's results, WebGL, video in the page.\n\n" +
			"It is downloaded once (about 150 MB; keep about 500 MB free while it installs) from github.com/matweew/wpe-tsp and installed into Apps/WPE, " +
			"which the Apps menu lists like any other app. JukaHub's Browser stays the default until you switch Default browser, or press Switch to WPE browser in the Browser menu.",
		buttons: []tbxSheetButton{
			{label: "Not now"},
			{label: "Download", primary: true, run: func() { wpeInstallAsync(c, false, false) }},
		},
	})
}

// wpeOfferSwitch is the Browser's switch row's download question when WPE is
// not installed yet: Download installs it, makes it the default browser and
// opens it on the page on screen, so switching from Official to WPE is one
// choice.
func wpeOfferSwitch(c *Config) {
	if wpeBrowserInstalled() {
		wpeManageSheet(c)
		return
	}
	tbxOpenSheet(c, tbxSheetSpec{
		title:    "Download and switch to the WPE browser?",
		subtitle: "A full WebKit browser for this handheld",
		icon:     "globe",
		body: "WPE Browser (WPE WebKit 2.54) draws pages JukaHub's own Browser cannot: web apps, Google's results, WebGL, video in the page.\n\n" +
			"It is downloaded once (about 150 MB; keep about 500 MB free while it installs) from github.com/matweew/wpe-tsp and installed into Apps/WPE. " +
			"When it is installed, WPE becomes the default browser and opens the page on screen. Select → Switch to Official browser puts the built-in browser back.",
		buttons: []tbxSheetButton{
			{label: "Not now"},
			{label: "Download & switch", primary: true, run: func() { wpeInstallAsync(c, false, true) }},
		},
	})
}

// wpeManageSheet is the installed browser's row: open it, update it, remove
// it. The update and the removal refuse while the browser is running.
func wpeManageSheet(c *Config) {
	launch := wpeLaunchScript()
	if launch == "" {
		// Gone from under the sheet (uninstalled on a PC): the row is stale.
		wpeOfferDownload(c)
		return
	}
	tbxOpenSheet(c, tbxSheetSpec{
		title:    "WPE browser",
		subtitle: wpeVersionLabel(c) + " · Apps/WPE",
		icon:     "globe",
		body: "WPE WebKit for the Smart Pro, Brick and Brick Pro (github.com/matweew/wpe-tsp). " +
			"The browser has its own settings, under SELECT in its menu. Switch between the official browser and WPE in Settings → Browser → Default browser, or from the Browser menu's Switch row.",
		buttons: []tbxSheetButton{
			{label: "Open", primary: true, run: func() { wpeLaunch(c, "") }},
			{label: "Update", run: func() { wpeUpdateAsync(c) }},
			{label: "Remove", run: func() { wpeConfirmRemove(c) }},
		},
	})
}

// wpeUpdateAsync checks the latest release and installs it when it differs
// from the installed one. A copy JukaHub did not install has no stored
// version, so its update installs the latest release over it (its settings
// and its self-updated yt-dlp stay).
func wpeUpdateAsync(c *Config) {
	if !wpeBrowserInstalled() {
		wpeOfferDownload(c)
		return
	}
	if wpeIsRunning() {
		ShowToast("Close the WPE browser first, then update it", ToastKindWarning)
		return
	}
	wpeInstallAsync(c, true, false)
}

// wpeInstallAsync runs one install on a background goroutine behind the
// shared install card, and reports back on the main loop. switchAfter makes
// the installed WPE the default browser and opens it on the page on screen.
func wpeInstallAsync(c *Config, update, switchAfter bool) {
	if !wpeBusy.CompareAndSwap(false, true) {
		ShowToast("The WPE browser is already downloading — wait for it to finish", ToastKindInfo)
		return // one install at a time
	}
	if !IsOnline() {
		wpeBusy.Store(false)
		ShowToast(offlinePlainNotice, ToastKindWarning)
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logWarn("browser", "WPE install panicked: %v", r)
				tbxPost(func() {
					wpeBusy.Store(false)
					ShowToast("WPE browser: install crashed — try again", ToastKindError)
				})
			}
		}()
		err := wpeInstall(c, update)
		tbxPost(func() {
			wpeBusy.Store(false)
			switch {
			case errors.Is(err, context.Canceled):
				// The user cancelled the download: nothing to report.
			case errors.Is(err, errWPEUpToDate):
				ShowToast(wpeVersionLabel(c)+" is already the latest release", ToastKindInfo)
			case err != nil:
				ShowToast("WPE browser: "+plainNetworkError(err), ToastKindError)
			case update:
				PlaySuccessSound()
				ShowToast("WPE browser updated — your settings and yt-dlp stayed", ToastKindSuccess)
			default:
				PlaySuccessSound()
				// Drop the stale wall-card cache so "Get the WPE browser"
				// becomes "Open in WPE browser" after a successful install.
				for k := range brwWallButtonSets {
					delete(brwWallButtonSets, k)
				}
				if switchAfter {
					brwSetDefaultBrowser(c, brwBrowserWPE)
					if c != nil {
						saveUserConfigDebounced(userConfigFromVariables(c))
					}
					wpeLaunch(c, brwInfoPageURL(c))
					ShowToast("WPE browser installed · default browser: WPE", ToastKindSuccess)
				} else {
					ShowToast("WPE browser installed — it opens from Apps, and pages can hand off to it", ToastKindSuccess)
				}
			}
		})
	}()
}

// wpeInstall downloads the latest release of the WPE browser and installs it
// into Apps/WPE. Everything the browser owns (its settings.conf, its fonts
// cache file, its self-updated yt-dlp) survives an update; the package itself
// never carries them.
func wpeInstall(c *Config, update bool) (err error) {
	appsRoot := filepath.Join(wpeSDRoot(), "Apps")
	if err := os.MkdirAll(appsRoot, PermDir); err != nil {
		return fmt.Errorf("create the Apps folder: %w", err)
	}
	label := ""
	if update {
		label = "Updating"
	}
	gen, ctx := installBarBeginRunLabelled("WPE browser", label)
	defer func() {
		// "Already the latest" is not a failure: the run ended well before
		// this return, and its card must not turn red for it.
		if err != nil && !errors.Is(err, errWPEUpToDate) {
			installBarFailRun(gen, installCardDetail(err.Error()))
		}
	}()

	installBarPhase(installPhaseResolving)
	rel, err := toolboxReleaseFetch(ctx, wpeRepo)
	if err != nil {
		// GitHub's API limits anonymous requests, and a first install does
		// not depend on it: the release JukaHub knows downloads directly.
		if update || ctx.Err() != nil {
			return fmt.Errorf("find the release: %w", err)
		}
		logWarn("browser", "wpe: release lookup failed (%v); installing %s", err, wpePinnedRelease.Tag)
		rel, err = wpePinnedRelease, nil
	}
	asset, ok := pickToolAsset(rel.Assets, [][]string{{"wpe-", ".zip"}})
	if !ok {
		return fmt.Errorf("%s's latest release has no WPE archive", wpeRepo)
	}
	if update && wpeSameTag(wpeStoredVersion(c), rel.Tag) {
		installBarDoneRun(gen)
		return errWPEUpToDate
	}

	// The download keeps one name per release, so a try that Wi-Fi cut off
	// carries on from the bytes already on the card. Everything else an
	// earlier install left behind goes: only one runs at a time (wpeBusy).
	tmpName := filepath.Join(appsRoot, ".wpe-"+wpeFileTag(rel.Tag)+".zip")
	partName := tmpName + ".part"
	wpeSweep(appsRoot, partName)

	// The download and the unpacked folder both live on the card, so the free
	// space has to cover both; the unpack checks again, folder by folder.
	need := asset.Size + wpeExtractSlack
	if st, serr := os.Stat(partName); serr == nil {
		need -= st.Size()
	}
	if free, ferr := freeBytes(appsRoot); ferr == nil && free < need {
		return fmt.Errorf("the SD card needs %s free; it has %s", humanBytes(need), humanBytes(free))
	}
	defer os.Remove(tmpName)

	installBarPhase(installPhaseDownload)
	if err := wpeDownload(ctx, asset.URL, tmpName); err != nil {
		return fmt.Errorf("download: %w", err)
	}

	installBarPhase(installPhaseVerify)
	sum, verified := "", false
	if want := wpeAssetDigest(asset); want != "" {
		got, herr := hashFile(tmpName)
		if herr != nil {
			return fmt.Errorf("hash the download: %w", herr)
		}
		if got != want {
			return fmt.Errorf("the download does not match the SHA-256 GitHub reports for %s", asset.Name)
		}
		sum, verified = want, true
	} else if s, v, verr := toolboxVerifyDownload(ctx, rel.Assets, asset.Name, tmpName); verr != nil {
		return fmt.Errorf("%s: %w", asset.Name, verr)
	} else {
		sum, verified = s, v
	}

	installBarPhase(installPhaseExtract)
	stage, err := os.MkdirTemp(appsRoot, ".wpe-stage-*")
	if err != nil {
		return fmt.Errorf("stage the unpack: %w", err)
	}
	defer os.RemoveAll(stage)
	if err := feExtractZip(ctx, tmpName, stage, &feExtractStats{}, nil); err != nil {
		return fmt.Errorf("unpack: %w", err)
	}
	root := wpeStageRoot(stage)
	if root == "" {
		return errors.New("the archive did not contain the WPE browser")
	}
	if err := wpePlace(root); err != nil {
		return err
	}
	wpeStoreVersion(c, rel.Tag)
	installBarDoneRun(gen)
	logPatch("[TOOLS] wpe browser %s installed at %s (verified=%v, sha256=%s)", rel.Tag, wpeDeviceDir(), verified, sum)
	return nil
}

// wpePinnedRelease is installed when GitHub's release API cannot be reached:
// the same file, with the same SHA-256, the catalogue publishes.
var wpePinnedRelease = toolboxRelease{
	Tag: "v0.3.2",
	Assets: []releaseAsset{{
		Name:   "WPE-0.3.2.zip",
		URL:    "https://github.com/matweew/wpe-tsp/releases/download/v0.3.2/WPE-0.3.2.zip",
		Size:   146728642,
		Digest: "sha256:e3b7f555e5c2f8b7c0e2f459a9f74655481006c757826b6ee8867aedc1b46b1f",
	}},
}

// wpeDownloadTries is how often a dropped download is taken up again before
// the install gives up; wpeRetryWait is the pause between tries.
const wpeDownloadTries = 4

var (
	wpeRetryWait  = 3 * time.Second
	wpeDownloader = downloadFileWithProgressCtx
)

// wpeDownload fetches the release, resuming after a dropped connection. A
// cancel removes the partial file: the user asked for it to stop.
func wpeDownload(ctx context.Context, url, dest string) (err error) {
	for try := 1; ; try++ {
		err = wpeDownloader(ctx, url, dest, installBarProgress)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			_ = os.Remove(dest + ".part")
			return ctx.Err()
		}
		// The server refusing the range means the kept bytes are no use.
		if strings.Contains(err.Error(), "status 416") {
			_ = os.Remove(dest + ".part")
		}
		if try >= wpeDownloadTries {
			return err
		}
		logWarn("browser", "wpe: download try %d failed: %v", try, err)
		select {
		case <-ctx.Done():
			_ = os.Remove(dest + ".part")
			return ctx.Err()
		case <-time.After(wpeRetryWait):
		}
	}
}

// wpeFileTag is a release tag made safe for a file name.
func wpeFileTag(tag string) string {
	return strings.Map(func(r rune) rune {
		if r == '.' || r == '-' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return r
		}
		return '_'
	}, tag)
}

// wpeSweep deletes what earlier installs left on the card, keeping the
// partial download this one resumes.
func wpeSweep(appsRoot, keep string) {
	for _, pattern := range []string{".wpe-*.zip", ".wpe-*.zip.part", ".wpe-stage-*"} {
		stale, _ := filepath.Glob(filepath.Join(appsRoot, pattern))
		for _, p := range stale {
			if p != keep {
				_ = os.RemoveAll(p)
			}
		}
	}
}

// wpeIsStorePackage reports a Packages entry that is the WPE browser. It only
// runs from Apps/WPE (its program names that folder's loader), so the store
// installs it with wpeInstall instead of unpacking it under packages/.
func wpeIsStorePackage(p Package) bool {
	return IsTrimuiDevice() &&
		strings.Contains(strings.ToLower(p.Download), "github.com/"+wpeRepo+"/releases/")
}

// wpeStoreInstall is the Packages queue's install of the WPE browser. It runs
// on the queue's goroutine and reports whether the browser is now installed.
func wpeStoreInstall(c *Config) bool {
	if !wpeBusy.CompareAndSwap(false, true) {
		showToast("The WPE browser is already downloading — wait for it to finish", ToastInfo())
		return false
	}
	defer wpeBusy.Store(false)
	update := wpeBrowserInstalled()
	if update && wpeIsRunning() {
		showToast("Close the WPE browser first, then update it", ToastWarn())
		return false
	}
	err := wpeInstall(c, update)
	switch {
	case errors.Is(err, context.Canceled):
		return false
	case errors.Is(err, errWPEUpToDate):
		showToast("The WPE browser is already the latest release", ToastInfo())
		return true
	case err != nil:
		showToast("WPE browser: "+plainNetworkError(err), ToastError())
		return false
	}
	showToast("WPE browser installed in Apps · switch to it from Quick Settings or the Browser menu", ToastSuccess())
	return true
}

// wpeExtractSlack is the room the unpacked browser needs beyond the download:
// download and unpacked copy sit on the card together until the archive is
// deleted, and the unpack checks the space again itself.
const wpeExtractSlack = 350 << 20

// wpeAssetDigest reads the SHA-256 the GitHub release API reports for an
// asset ("sha256:<64 hex digits>"). Empty when the release carries none, so
// the download is then verified the toolbox's way or over TLS alone.
func wpeAssetDigest(asset releaseAsset) string {
	d := strings.TrimSpace(asset.Digest)
	if !strings.HasPrefix(d, "sha256:") {
		return ""
	}
	if want := strings.TrimPrefix(d, "sha256:"); toolboxIsSHA256(want) {
		return want
	}
	return ""
}

// wpeStageRoot finds the browser folder inside an unpacked release: the
// published zip carries one top-level WPE folder, and an archive without one
// (its files at the top) is accepted too.
func wpeStageRoot(stage string) string {
	complete := func(dir string) bool {
		for _, name := range []string{"launch.sh", "config.json", filepath.Join("bin", "wpe-tsp")} {
			if st, err := os.Stat(filepath.Join(dir, name)); err != nil || !st.Mode().IsRegular() {
				return false
			}
		}
		return true
	}
	if complete(stage) {
		return stage
	}
	entries, err := os.ReadDir(stage)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() && complete(filepath.Join(stage, e.Name())) {
			return filepath.Join(stage, e.Name())
		}
	}
	return ""
}

// wpePlace swaps the unpacked folder into Apps/WPE. An installed copy is
// renamed aside whole and put back if the new one cannot take its place, so a
// half-finished install never leaves a broken Apps/WPE behind.
func wpePlace(root string) (err error) {
	dest := wpeDeviceDir()
	old := dest + ".old"
	// An update cut off between its two renames left the only copy of the
	// user's settings in ".old": bring it back before clearing that name.
	if _, serr := os.Lstat(dest); errors.Is(serr, os.ErrNotExist) {
		_ = os.Rename(old, dest)
	}
	_ = os.RemoveAll(old)
	// A folder that is there but incomplete is moved aside too, or the new
	// copy could never be renamed over it.
	_, serr := os.Lstat(dest)
	existed := serr == nil
	if existed {
		if err := os.Rename(dest, old); err != nil {
			return fmt.Errorf("move the installed copy aside: %w", err)
		}
	}
	defer func() {
		if err != nil && existed {
			_ = os.Rename(old, dest)
		}
	}()
	if err := os.Rename(root, dest); err != nil {
		return fmt.Errorf("install into Apps/WPE: %w", err)
	}
	if existed {
		wpeRestoreKept(old, dest)
		if rerr := os.RemoveAll(old); rerr != nil {
			logWarn("browser", "wpe: the replaced copy could not be deleted: %v", rerr)
		}
	}
	return nil
}

// wpeRestoreKept moves the files of the replaced install that belong to the
// browser's own state — the user's settings, the fonts file the launcher
// writes each start and the log — into the new folder, and keeps the
// browser's self-updated yt-dlp. What stays is what the project's own deploy
// script keeps; everything else comes from the release.
func wpeRestoreKept(oldDir, newDir string) {
	for _, name := range []string{"settings.conf", "fonts.conf", "wpe-tsp.log"} {
		wpeMoveKept(filepath.Join(oldDir, name), filepath.Join(newDir, name))
	}
	oldBin, err := os.ReadDir(filepath.Join(oldDir, "bin"))
	if err != nil {
		return
	}
	for _, e := range oldBin {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "yt-dlp") {
			wpeMoveKept(filepath.Join(oldDir, "bin", e.Name()), filepath.Join(newDir, "bin", e.Name()))
		}
	}
}

// wpeMoveKept moves one kept file best effort: losing the log or an old
// yt-dlp must never fail an update.
func wpeMoveKept(src, dst string) {
	if err := os.Rename(src, dst); err == nil {
		return
	}
	in, err := os.Open(src)
	if err != nil {
		return
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), PermDir); err != nil {
		return
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(0o644))
	if err != nil {
		return
	}
	defer out.Close()
	_, _ = out.ReadFrom(in)
}

// wpeConfirmRemove asks before the browser and its browsing data are deleted.
func wpeConfirmRemove(c *Config) {
	if wpeBusy.Load() {
		ShowToast("Wait for the WPE download to finish, then remove it", ToastKindWarning)
		return
	}
	if wpeIsRunning() {
		ShowToast("Close the WPE browser first, then remove it", ToastKindWarning)
		return
	}
	tbxOpenSheet(c, tbxSheetSpec{
		title:    "Remove the WPE browser?",
		subtitle: "The app and its browsing data are deleted",
		icon:     "trash",
		body: "Apps/WPE goes, and so does the data the browser kept on the device's internal storage (sign-ins, history, cache). " +
			"JukaHub's own Browser and everything else on the card stay. You can install WPE again at any time.",
		buttons: []tbxSheetButton{
			{label: "Keep"},
			{label: "Remove", primary: true, run: func() {
				errs := wpeRemoveData()
				wpeStoreVersion(c, "")
				PlayBackSound()
				if err := errors.Join(errs...); err != nil {
					ShowToast("WPE browser: "+plainNetworkError(err), ToastKindError)
					return
				}
				ShowToast("WPE browser removed", ToastKindInfo)
			}},
		},
	})
}

// wpeRemoveData deletes the app folder and the browsing data on the internal
// storage, best effort per location.
func wpeRemoveData() []error {
	var errs []error
	if err := os.RemoveAll(wpeDeviceDir()); err != nil {
		errs = append(errs, fmt.Errorf("delete Apps/WPE: %w", err))
	}
	if err := os.RemoveAll("/mnt/UDISK/wpe-browser"); err != nil {
		errs = append(errs, fmt.Errorf("delete the browsing data: %w", err))
	}
	return errs
}

// ── Launching, and handing a page over ───────────────────────────────────

// wpeShortRun is the run too short to have been a person using the browser.
const wpeShortRun = 3 * time.Second

// wpeLaunch starts the WPE browser, on page when one is given. The screen
// hand-off is the game launchers' (gamesuspend.go): idle servers and helpers
// end for it, the sound device is released, the main loop stops presenting a
// frame until WPE is done, and everything comes back when it exits. It
// reports whether the browser started.
func wpeLaunch(c *Config, page string) bool {
	launch := wpeLaunchScript()
	if launch == "" {
		ShowToast("The WPE browser isn't installed · Settings → Browser downloads it", ToastKindWarning)
		return false
	}
	args := []string{"--", launch}
	if page = strings.TrimSpace(page); page != "" {
		args = append(args, page)
	}
	// sh reads the launcher script; the path and the page are operands, never
	// code, so an address with quotes or semicolons in it is just an address.
	cmd := hiddenCommand("sh", args...)
	cmd.Dir = filepath.Dir(launch)
	// The firmware's HOME, PATH and library path, as for any app: JukaHub's
	// own libraries would break the programs WPE bundles (mpv, yt-dlp).
	cmd.Env = childEnvWithPWD(screenChildEnv(os.Environ()), cmd.Dir)
	PlayActivateSound()
	screenChildGroupConfigure(cmd)
	if err := screenChildStart(cmd); err != nil {
		logWarn("browser", "WPE browser launch failed: %v", err)
		ShowToast("Couldn't start the WPE browser", ToastKindError)
		return false
	}
	trophyEvent(tkAppLaunch)
	noteGameChildStarted(cmd)
	started := time.Now()
	go func() {
		_ = cmd.Wait() // reap the launcher, keep JukaHub responsive
		screenChildReaped(cmd)
		// The launcher exits 0 even when the browser crashed at once, so a
		// very short run is what says it did not start.
		if time.Since(started) < wpeShortRun {
			tbxPost(func() {
				ShowToast("WPE closed right away · details in Apps/WPE/wpe-tsp.log", ToastKindWarning)
			})
		}
	}()
	logDebug("browser", "WPE browser launched (%s)", page)
	return true
}

// ── Settings → Browser ───────────────────────────────────────────────────

// wpeBrowserSettingsRow is the Settings → Browser row for the alternative
// full-web browser: the download question when it is not installed, open,
// update and remove when it is.
func wpeBrowserSettingsRow() setRow {
	return setRow{
		ID:    "wpeBrowser",
		Label: "WPE browser",
		Kind:  setKindAction,
		Detail: func(c *Config) string {
			if wpeBrowserInstalled() {
				return "Installed in Apps/WPE · a full WebKit for pages the built-in Browser can't draw · pages hand off to it from the Browser menu"
			}
			return "A full WebKit browser (github.com/matweew/wpe-tsp) as an alternative for pages the built-in Browser can't draw · asks before it downloads"
		},
		Value: func(c *Config) string {
			if wpeBrowserInstalled() {
				return wpeVersionLabel(c)
			}
			return "Download…"
		},
		Open: wpeOfferDownload,
	}
}

// wpeStoreVersion remembers which release JukaHub installed (an empty value
// forgets it, for a removal).
func wpeStoreVersion(c *Config, tag string) {
	brwStore(c, wpeVersionKey, strings.TrimSpace(tag))
}
