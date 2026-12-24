package main

// pocketnative_download.go — checks and downloads the Pocket Native handheld
// runtime on a TrimUI Smart Pro, so a 3DS game can start without a PC build.
//
// The kit that rebuilds a game dump runs on a PC. The handheld only needs the
// runtime (the pocket-native program folder) plus a build; this file fetches
// the runtime from the latest GitHub release when it is missing, and reports
// whether it is present.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)


const (
	pocketNativeGitHubOwner = "whovian64"
	pocketNativeGitHubRepo  = "pocket-native"
	// pocketNativeRuntimeAssetToken is part of the handheld runtime asset name.
	pocketNativeRuntimeAssetToken = "linux.tar.gz"
)

// pocketNativeRuntimePresent reports whether a Pocket Native program folder
// exists on the card, i.e. the runtime is installed.
func pocketNativeRuntimePresent() bool {
	for _, root := range pocketNativePortRoots() {
		if dirExists(filepath.Join(root, pocketNativeAppName, pocketNativeProgramFolder)) {
			return true
		}
		// A frontend may put the program folder directly in Ports.
		if dirExists(filepath.Join(root, pocketNativeProgramFolder)) {
			return true
		}
	}
	return false
}

type pocketNativeGitHubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type pocketNativeGitHubRelease struct {
	TagName string              `json:"tag_name"`
	Assets  []pocketNativeGitHubReleaseAsset `json:"assets"`
}

// pocketNativeLatestRuntimeURL asks GitHub for the latest release and returns
// the download URL of the handheld runtime tar.gz, or "" when none is found.
func pocketNativeLatestRuntimeURL(ctx context.Context) (string, string, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/latest",
		pocketNativeGitHubOwner, pocketNativeGitHubRepo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	client := &http.Client{Timeout: 30 * time.Second, Transport: ytTransport()}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("github release: status %d", resp.StatusCode)
	}
	var rel pocketNativeGitHubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", "", err
	}
	for _, a := range rel.Assets {
		name := strings.ToLower(a.Name)
		if strings.Contains(name, "bin") && strings.HasSuffix(name, pocketNativeRuntimeAssetToken) {
			return a.BrowserDownloadURL, rel.TagName, nil
		}
	}
	// Fall back to any tar.gz asset.
	for _, a := range rel.Assets {
		if strings.HasSuffix(strings.ToLower(a.Name), pocketNativeRuntimeAssetToken) {
			return a.BrowserDownloadURL, rel.TagName, nil
		}
	}
	return "", rel.TagName, fmt.Errorf("no handheld runtime asset in release %s", rel.TagName)
}

// pocketNativeDownloadRuntime fetches the latest handheld runtime and extracts
// it into the first Ports root's "Pocket Native" folder. It reports progress
// through progress (done, total bytes). Returns the folder it installed into.
func pocketNativeDownloadRuntime(ctx context.Context, progress func(done, total int64)) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	roots := pocketNativePortRoots()
	if len(roots) == 0 {
		return "", fmt.Errorf("no Ports folder on the card")
	}
	root := roots[0]
	dest := filepath.Join(root, pocketNativeAppName)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}
	dlURL, tag, err := pocketNativeLatestRuntimeURL(ctx)
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp("", "pocket-native-runtime-*.tar.gz")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	if err := downloadFileWithProgressCtx(ctx, dlURL, tmpPath, progress); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	defer os.Remove(tmpPath)
	if err := extractTarGzSafe(ctx, tmpPath, dest, 100000, 512<<20); err != nil {
		return "", fmt.Errorf("extract %s: %w", tag, err)
	}
	pocketNativeGameCountInvalidate()
	return dest, nil
}

// pocketNativeStartRuntimeDownload fetches the Pocket Native handheld runtime
// onto the card, reporting progress through the install bar, so a 3DS game
// can run without a PC build. It is the one-tap download offered when no
// runtime is present.
func pocketNativeStartRuntimeDownload() {
	if !IsOnline() {
		ShowToast("No internet connection — connect to download the Pocket Native runtime", ToastKindWarning)
		return
	}
	if !tryBeginPatchOp() {
		ShowToast("Another download is already running", ToastKindInfo)
		return
	}
	tbxCloseSheet()
	installBarBeginLabelled(pocketNativeAppName, "Downloading the Pocket Native runtime")
	installBarPhase(installPhaseResolving)
	go func() {
		defer endPatchOp()
		ctx, cancel := context.WithTimeout(installBarRunContext(), 10*time.Minute)
		defer cancel()
		dest, err := pocketNativeDownloadRuntime(ctx, func(done, total int64) {
			installBarProgress(done, total)
		})
		if err != nil {
			msg := pocketNativeShortError(err)
			installBarFail(installCardDetail(msg))
			ShowToast("Pocket Native: "+msg, ToastKindError)
			logWarn("pocketnative", "runtime download failed: %v", err)
			return
		}
		invalidatePortsCache()
		pocketNativeGameCountInvalidate()
		installBarPhase(installPhaseDone)
		installBarDone()
		ShowToast("Pocket Native runtime installed in "+dest+" — reopen the game to start it", ToastKindSuccess)
		logInfo("pocketnative", "runtime installed in %s", dest)
	}()
}

// pocketNativeCheckStatus is a short human-readable status string used by the
// hint and by Settings → Tools.
func pocketNativeCheckStatus() string {
	if pocketNativeRuntimePresent() {
		if n := pocketNativeGameCount(); n > 0 {
			return fmt.Sprintf("Pocket Native runtime installed; %d game(s) ready.", n)
		}
		return "Pocket Native runtime installed; build games on a PC or download more."
	}
	return "Pocket Native runtime missing: download it or build games on a PC."
}

