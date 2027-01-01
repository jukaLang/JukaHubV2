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
)

// pocketNativeRuntimePresent reports whether a Pocket Native program folder
// exists on the card, i.e. the runtime is installed. Current builds use the
// engine folder inside "Pocket Native"; older ones used pocket-native.
func pocketNativeRuntimePresent() bool {
	return pocketNativeRuntimePresentIn(pocketNativePortRoots())
}

// pocketNativeRuntimePresentIn is pocketNativeRuntimePresent over roots.
func pocketNativeRuntimePresentIn(roots []string) bool {
	for _, root := range roots {
		if pocketNativeProgramIn(filepath.Join(root, pocketNativeAppName)) {
			return true
		}
		// A frontend may put the program folder directly in Ports.
		if dirExists(filepath.Join(root, pocketNativeProgramFolder)) {
			return true
		}
		if fileExists(filepath.Join(root, pocketNativeAppName+".sh")) && pocketNativeProgramIn(root) {
			return true
		}
	}
	return false
}

// pocketNativeDownloadOffered reports whether Ports should offer the 0.7.5
// handheld download over roots: the 0.7.5 app is not on the card, or no
// runtime is present at all.
func pocketNativeDownloadOffered(roots []string) bool {
	return pocketNativeAppLauncher(roots) == "" || !pocketNativeRuntimePresentIn(roots)
}

type pocketNativeGitHubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type pocketNativeGitHubRelease struct {
	TagName string                           `json:"tag_name"`
	Assets  []pocketNativeGitHubReleaseAsset `json:"assets"`
}

// pocketNativePickRuntimeAsset chooses the handheld runtime asset from a
// release: pocket-native-handheld-<version>-aarch64.zip. The bin tar.gz is the
// kit's build tools, not the handheld runtime, so it is never chosen.
func pocketNativePickRuntimeAsset(assets []pocketNativeGitHubReleaseAsset) (string, bool) {
	var anyHandheld, legacy string
	for _, a := range assets {
		name := strings.ToLower(strings.TrimSpace(a.Name))
		if strings.HasSuffix(name, ".zip") && strings.Contains(name, "handheld") {
			if strings.Contains(name, "aarch64") || strings.Contains(name, "arm64") {
				return a.BrowserDownloadURL, true
			}
			if anyHandheld == "" {
				anyHandheld = a.BrowserDownloadURL
			}
		}
		if legacy == "" && strings.HasSuffix(name, "linux.tar.gz") && !strings.Contains(name, "bin") {
			legacy = a.BrowserDownloadURL
		}
	}
	if anyHandheld != "" {
		return anyHandheld, true
	}
	return legacy, legacy != ""
}

// pocketNativeLatestRuntimeURL asks GitHub for the latest release and returns
// the download URL of the handheld runtime, or "" when none is found.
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
	if url, ok := pocketNativePickRuntimeAsset(rel.Assets); ok {
		return url, rel.TagName, nil
	}
	return "", rel.TagName, fmt.Errorf("no handheld runtime asset in release %s", rel.TagName)
}

// pocketNativeDownloadRuntime fetches the latest handheld runtime and extracts
// it into the first Ports root. The current handheld zip holds "Pocket Native/"
// and "Pocket Native.sh" at its top, so it unpacks straight into Ports; an
// older tar.gz unpacks into the "Pocket Native" folder instead. It reports
// progress through progress (done, total bytes). Returns the folder it
// installed into, and an error when no runtime is present afterwards.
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
	dlURL, tag, err := pocketNativeLatestRuntimeURL(ctx)
	if err != nil {
		return "", err
	}
	isZip := strings.HasSuffix(strings.ToLower(dlURL), ".zip")
	pattern := "pocket-native-runtime-*.tar.gz"
	if isZip {
		pattern = "pocket-native-runtime-*.zip"
		dest = root
	}
	tmp, err := os.CreateTemp("", pattern)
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
	if isZip {
		if err := extractZipSafe(ctx, tmpPath, dest, 100000, 512<<20); err != nil {
			return "", fmt.Errorf("extract %s: %w", tag, err)
		}
	} else {
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return "", err
		}
		if err := extractTarGzSafe(ctx, tmpPath, dest, 100000, 512<<20); err != nil {
			return "", fmt.Errorf("extract %s: %w", tag, err)
		}
	}
	pocketNativeGameCountInvalidate()
	if isZip {
		// The 0.7.5 zip must leave the app beside its engine; an older runtime
		// folder alone is not enough for the app workflow.
		if pocketNativeAppLauncher(roots) == "" {
			return "", fmt.Errorf("%s did not install the %s app (%s/%s and %s.sh)", tag, pocketNativeAppName, pocketNativeAppName, pocketNativeEngineFolder, pocketNativeAppName)
		}
	} else if !pocketNativeRuntimePresent() {
		return "", fmt.Errorf("%s did not install the Pocket Native %s folder", tag, pocketNativeEngineFolder)
	}
	return filepath.Join(root, pocketNativeAppName), nil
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
		pocketNativeEnsureRomFolder(dest)
		installBarPhase(installPhaseDone)
		installBarDone()
		ShowToast("Pocket Native 0.7.5 installed in "+dest+" — open the Pocket Native row in Ports, or press Play again", ToastKindSuccess)
		logInfo("pocketnative", "runtime installed in %s", dest)
	}()
}

// pocketNativeCheckStatus is a short human-readable status string used by the
// hint and by Settings → Tools.
func pocketNativeCheckStatus() string {
	if pocketNativeAppLauncher(pocketNativePortRoots()) != "" {
		if n := pocketNativeGameCount(); n > 0 {
			return fmt.Sprintf("Pocket Native 0.7.5 app installed; %s ready.", pluralizeCount(n, "game", "games"))
		}
		return "Pocket Native 0.7.5 app installed; open it in Ports to add and build 3DS games."
	}
	if pocketNativeRuntimePresent() {
		return "Pocket Native needs the 0.7.5 update: press Play on a 3DS game or tap \"Download Pocket Native runtime\"."
	}
	return "Pocket Native runtime missing: download it or build games on a PC."
}
