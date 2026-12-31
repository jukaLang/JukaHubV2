package main

// pocketnative_kit.go — the Pocket Native card: the PC kit, and the games.
//
// Pocket Native turns a player's own 3DS dump into a program for this chip on a
// PC (pocketnative.go), and the result lands on the card as one Ports folder.
// This file is the kit's download, the card's own 3DS files, and the card (an
// Emulators tile and a sheet) that says what to do with them. On Windows JukaHub
// also runs the kit's own build tools for the player (pocketnative_build.go):
// the kit is unpacked on the PC and builds the dumps straight into the card's
// Roms/Ports when the card is mounted.
//
// The honesty the card owes the player: the kit is an x86_64 PC program and the
// handheld cannot run it. Nothing here pretends otherwise — on the handheld the
// download puts the kit on the card so it travels to the PC with the game dumps,
// and the sheet gives the exact steps and the exact files. The build itself
// stays where it can happen: on the PC, either run by JukaHub there or by the
// player with the kit's own window.
//
// The games themselves are already first-class: pocketNativeLaunchers lists
// them as Ports rows, so an installed build starts like any other port.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	// pocketNativeRepo is the upstream the kit comes from.
	pocketNativeRepo = "whovian64/pocket-native"
	// pocketNativeReleaseURL is its latest release, which names the kit files.
	pocketNativeReleaseURL = "https://api.github.com/repos/" + pocketNativeRepo + "/releases/latest"
	// pocketNativeTileName is the tile in the Emulators page.
	pocketNativeTileName = "Pocket Native (3DS)"
	// pocketNativeKitFolder is the kit's folder in JukaHub's data folder: on
	// the card on the handheld, and on the PC where the build tools run.
	pocketNativeKitFolder = "pocket-native-kit"
	// pocketNativeKitMaxDownload bounds the kit download (the AppImage, the .exe
	// and the folder zip are well under it; the Android app is not wanted here).
	pocketNativeKitMaxDownload = int64(300 << 20)
	// pocketNativeKitTimeout bounds one download on handheld Wi-Fi or a PC line.
	pocketNativeKitTimeout = 15 * time.Minute
)

// pocketNativeInputExts are the 3DS files the kit can rebuild: the same five
// extensions its build scripts and window accept. A .3dsx, .cxi or archive is
// not one of them, so the card does not promise to build it.
var pocketNativeInputExts = map[string]bool{
	".3ds":  true,
	".cci":  true,
	".cia":  true,
	".zcci": true,
	".zcia": true,
}

// pocketNativeKitKind is which release file is wanted: the handheld's card can
// carry a Linux AppImage or a Windows .exe for the player to run on a PC, and
// the PC itself downloads the folder zip so JukaHub can run its build tools.
type pocketNativeKitKind int

const (
	pocketNativeKitAuto pocketNativeKitKind = iota
	pocketNativeKitLinuxAppImage
	pocketNativeKitWindowsExe
	pocketNativeKitWindowsZip
)

// pocketNativeKitDir is JukaHub's kit folder on the card on the handheld, or in
// the data folder on a PC, or "" when the data folder is unknown.
func pocketNativeKitDir() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, pocketNativeKitFolder)
}

// pocketNativeKitAsset picks one kind of kit out of a release. Both .exe and
// AppImage are single-file x86_64 PC builds; the folder zip carries the build
// tools and scripts JukaHub's Windows build runs. The Android app and the
// source archives are not a kit a PC player builds with.
func pocketNativeKitAsset(rel githubRelease, kind pocketNativeKitKind) (githubAsset, string, bool) {
	switch kind {
	case pocketNativeKitLinuxAppImage:
		for _, a := range rel.Assets {
			name := strings.ToLower(a.Name)
			if strings.HasSuffix(name, ".appimage") && strings.Contains(name, "x86_64") {
				return a, "Linux kit (" + a.Name + ")", true
			}
		}
	case pocketNativeKitWindowsExe:
		for _, a := range rel.Assets {
			name := strings.ToLower(a.Name)
			if strings.HasSuffix(name, ".exe") && strings.Contains(name, "kit") {
				return a, "Windows kit (" + a.Name + ")", true
			}
		}
	case pocketNativeKitWindowsZip:
		for _, a := range rel.Assets {
			name := strings.ToLower(a.Name)
			// The release also carries pocket-native-bin-<version>-windows.zip
			// (only the recompiler). The folder kit has "kit" in its name.
			if strings.HasSuffix(name, ".zip") && strings.Contains(name, "pocket-native-kit") && !strings.Contains(name, "bin") {
				return a, "Windows kit folder (" + a.Name + ")", true
			}
		}
	}
	return githubAsset{}, "", false
}

// pocketNativeKitFile picks the kit out of a release for the card: the Linux
// AppImage first, then the Windows .exe. It stays the handheld's order so a card
// carrying the kit to a PC has a kit the card can name.
func pocketNativeKitFile(rel githubRelease) (githubAsset, string, bool) {
	if a, note, ok := pocketNativeKitAsset(rel, pocketNativeKitLinuxAppImage); ok {
		return a, note, true
	}
	if a, note, ok := pocketNativeKitAsset(rel, pocketNativeKitWindowsExe); ok {
		return a, note, true
	}
	return githubAsset{}, "", false
}

// pocketNativeKitPick chooses the release file for the current platform, or for
// an explicit choice from the handheld's kit sheet. On Windows it wants the
// folder zip (so the build can run here), falling back to the .exe window; on
// the handheld it prefers the Linux AppImage, falling back to the Windows .exe.
func pocketNativeKitPick(rel githubRelease, want pocketNativeKitKind) (githubAsset, string, pocketNativeKitKind, bool) {
	if want == pocketNativeKitAuto {
		if IsWindows() {
			want = pocketNativeKitWindowsZip
		} else {
			want = pocketNativeKitLinuxAppImage
		}
	}
	if a, note, ok := pocketNativeKitAsset(rel, want); ok {
		return a, note, want, true
	}
	if want == pocketNativeKitWindowsZip || want == pocketNativeKitLinuxAppImage {
		if a, note, ok := pocketNativeKitAsset(rel, pocketNativeKitWindowsExe); ok {
			return a, note, pocketNativeKitWindowsExe, true
		}
	}
	return githubAsset{}, "", 0, false
}

// pocketNativeKitHasScripts reports whether dir is an unpacked kit folder with
// the build script its PC build runs.
func pocketNativeKitHasScripts(dir string) bool {
	return fileExists(filepath.Join(dir, "scripts", "build.ps1")) ||
		fileExists(filepath.Join(dir, "scripts", "build.sh"))
}

// pocketNativeKitDirs lists unpacked kit folders directly inside dir, newest
// version name first. Any goroutine: it reads the data folder.
func pocketNativeKitDirs(dir string) []string {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, item := range items {
		if !item.IsDir() || strings.HasPrefix(item.Name(), ".") {
			continue
		}
		child := filepath.Join(dir, item.Name())
		if pocketNativeKitHasScripts(child) {
			dirs = append(dirs, child)
		}
	}
	sort.Slice(dirs, func(i, j int) bool {
		return strings.ToLower(filepath.Base(dirs[i])) > strings.ToLower(filepath.Base(dirs[j]))
	})
	return dirs
}

// pocketNativeKitBuildDir is the unpacked kit folder whose scripts/build.ps1 or
// build.sh this PC can run, or "". dir itself counts when it is already a kit
// folder (tests and a hand-unpacked kit).
func pocketNativeKitBuildDir(dir string) string {
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	if pocketNativeKitHasScripts(dir) {
		return dir
	}
	if dirs := pocketNativeKitDirs(dir); len(dirs) > 0 {
		return dirs[0]
	}
	// On an ARM Linux handheld (Trimui) the kit arrives as an x86_64 AppImage.
	// Extract it once so its build.sh and bin/ are available; the x86 binaries
	// inside run through box64 (binfmt_misc must route x86_64 to box64).
	if pocketNativeIsARMLinux() {
		if app := pocketNativeAppImageInDir(dir); app != "" {
			if extracted, err := pocketNativeExtractAppImage(app, dir); err == nil && pocketNativeKitHasScripts(extracted) {
				return extracted
			}
		}
	}
	return ""
}

// pocketNativeKitOnCard is the kit already downloaded into dir: an .AppImage or
// .exe on the card, the kit's .exe inside an unpacked PC folder, or the folder
// itself when it holds no named executable. "" when dir has no kit.
// pocketNativeIsARMLinux reports whether JukaHub runs on an ARM Linux device
// (such as a Trimui handheld) where x86_64 kit binaries need box64.
func pocketNativeIsARMLinux() bool {
	return runtime.GOOS == "linux" && (runtime.GOARCH == "arm64" || runtime.GOARCH == "arm")
}

// pocketNativeBox64Path returns the path to box64, or "" when it is missing.
// It checks the common TrimUI install locations (PortMaster, Apps/Box64) and
// JukaHub's own pack, not just PATH, so a handheld that has box64 installed
// but not on PATH is still detected.
func pocketNativeBox64Path() string {
	if p, err := resolveBox64(nil); err == nil && p != "" {
		return p
	}
	if p, err := exec.LookPath("box64"); err == nil {
		return p
	}
	return ""
}

// pocketNativeAppImageInDir returns the first x86_64 AppImage in dir, or "".
func pocketNativeAppImageInDir(dir string) string {
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	items, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, it := range items {
		if it.IsDir() {
			continue
		}
		name := strings.ToLower(it.Name())
		if strings.HasSuffix(name, ".appimage") && strings.Contains(name, "x86_64") {
			return filepath.Join(dir, it.Name())
		}
	}
	return ""
}

// pocketNativeExtractAppImage extracts appImage into parentDir/squashfs-root
// using --appimage-extract, and returns that folder. It skips extraction when
// the folder already has the kit's build scripts.
func pocketNativeExtractAppImage(appImage, parentDir string) (string, error) {
	if pocketNativeIsARMLinux() && !pocketNativeBinfmtMiscOK() {
		return "", errors.New("box64 is not registered with binfmt_misc, so the kit's AppImage cannot be extracted")
	}
	extracted := filepath.Join(parentDir, "squashfs-root")
	if pocketNativeKitHasScripts(extracted) {
		return extracted, nil
	}
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return "", err
	}
	_ = os.RemoveAll(extracted)
	cmd := exec.Command(appImage, "--appimage-extract")
	cmd.Dir = parentDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("appimage extract failed: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if !pocketNativeKitHasScripts(extracted) {
		return "", errors.New("extracted kit has no build scripts")
	}
	return extracted, nil
}

func pocketNativeKitOnCard(dir string) string {
	if dir == "" {
		return ""
	}
	if build := pocketNativeKitBuildDir(dir); build != "" {
		for _, name := range []string{"pocket-native-kit.exe", "pocket-native-kit"} {
			if p := filepath.Join(build, name); fileExists(p) {
				return p
			}
		}
		return build
	}
	items, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, item := range items {
		if item.IsDir() {
			continue
		}
		name := strings.ToLower(item.Name())
		if strings.HasSuffix(name, ".appimage") ||
			(strings.HasSuffix(name, ".exe") && strings.Contains(name, "kit")) {
			return filepath.Join(dir, item.Name())
		}
	}
	return ""
}

// pocketNativeKitRelease is the repository's latest release.
func pocketNativeKitRelease(ctx context.Context, client *http.Client) (githubRelease, error) {
	data, err := fetchUpdateBytes(ctx, client, pocketNativeReleaseURL, patchMaxMetadata)
	if err != nil {
		return githubRelease{}, fmt.Errorf("Pocket Native's release on GitHub: %w", err)
	}
	var rel githubRelease
	if err := json.Unmarshal(data, &rel); err != nil {
		return githubRelease{}, fmt.Errorf("Pocket Native's release on GitHub: %w", err)
	}
	if len(rel.Assets) == 0 {
		return githubRelease{}, fmt.Errorf("Pocket Native's release names no files")
	}
	return rel, nil
}

// pocketNativeKitExtract unpacks a downloaded folder kit into dir, replacing an
// older unpacked kit, and returns the new kit folder. It unpacks into a hidden
// temporary folder first so a broken archive leaves no half kit in place.
func pocketNativeKitExtract(ctx context.Context, dir, archive string, progress emuWinProgress) (string, error) {
	tmp, err := os.MkdirTemp(dir, ".kit-unpack-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if err := emuExtractZip(ctx, archive, tmp, func(done, total int64) {
		if progress != nil {
			progress(installPhaseExtract, done, total)
		}
	}); err != nil {
		return "", err
	}
	extracted := pocketNativeKitBuildDir(tmp)
	if extracted == "" {
		return "", fmt.Errorf("%s did not contain the kit's build scripts", filepath.Base(archive))
	}
	name := filepath.Base(extracted)
	if filepath.Clean(extracted) == filepath.Clean(tmp) {
		// A zip that holds the kit files at its root: keep a versioned name.
		name = strings.TrimSuffix(filepath.Base(archive), filepath.Ext(archive))
		if name == "" {
			name = pocketNativeKitFolder
		}
	}
	final := filepath.Join(dir, name)
	old := pocketNativeKitDirs(dir)
	if dirExists(final) || fileExists(final) {
		if err := os.RemoveAll(final); err != nil {
			return "", err
		}
	}
	if err := os.Rename(extracted, final); err != nil {
		return "", err
	}
	for _, d := range old {
		if strings.EqualFold(filepath.Clean(d), filepath.Clean(final)) {
			continue
		}
		if isPathWithin(d, dir) {
			_ = os.RemoveAll(d)
		}
	}
	return final, nil
}

// pocketNativeKitInstallTo downloads the chosen kit into dir and returns its
// path: the kit folder for a folder zip, the downloaded file for a single-file
// kit. The digest GitHub publishes for the asset is checked when it is there: a
// kit that arrives truncated fails on the PC with a message nobody can act on.
func pocketNativeKitInstallTo(ctx context.Context, client *http.Client, dir string, want pocketNativeKitKind, progress emuWinProgress) (string, error) {
	if dir == "" {
		return "", fmt.Errorf("JukaHub's data folder is not writable, so the kit has nowhere to go")
	}
	rel, err := pocketNativeKitRelease(ctx, client)
	if err != nil {
		return "", err
	}
	asset, note, kind, ok := pocketNativeKitPick(rel, want)
	if !ok {
		return "", fmt.Errorf("Pocket Native %s publishes no kit file this PC can use", rel.TagName)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dest := filepath.Join(dir, asset.Name)
	got, err := emuDownload(ctx, client, asset.BrowserDownloadURL, dest, pocketNativeKitMaxDownload, func(done, total int64) {
		if progress != nil {
			progress(installPhaseDownload, done, total)
		}
	})
	if err != nil {
		_ = os.Remove(dest)
		return "", err
	}
	wantDigest := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(asset.Digest)), "sha256:")
	if wantDigest != "" && got != "" && !strings.EqualFold(wantDigest, got) {
		_ = os.Remove(dest)
		return "", fmt.Errorf("%s did not arrive whole (checksum mismatch)", asset.Name)
	}
	if kind == pocketNativeKitWindowsZip {
		if progress != nil {
			progress(installPhaseExtract, 0, 0)
		}
		buildDir, err := pocketNativeKitExtract(ctx, dir, dest, progress)
		if err != nil {
			_ = os.Remove(dest)
			return "", fmt.Errorf("unpacking %s: %w", asset.Name, err)
		}
		_ = os.Remove(dest)
		logInfo("pocketnative", "kit on this PC: %s (%s, %s)", buildDir, note, rel.TagName)
		return buildDir, nil
	}
	logInfo("pocketnative", "kit on the card: %s (%s, %s)", dest, note, rel.TagName)
	return dest, nil
}

// pocketNativeRomDirs are the folders this card keeps 3DS games in, in the order
// the frontends name them.
func pocketNativeRomDirs(sdRoot string) []string {
	if strings.TrimSpace(sdRoot) == "" {
		return nil
	}
	return []string{
		filepath.Join(sdRoot, "Roms", "3DS"),
		filepath.Join(sdRoot, "roms", "3ds"),
		filepath.Join(sdRoot, "Roms", "Nintendo 3DS"),
	}
}

// pocketNativeInputDirs are the folders Pocket Native looks for 3DS dumps in:
// on the handheld the card's own 3DS folders, on a PC the Roms folders of the
// library and every mounted handheld card.
func pocketNativeInputDirs() []string {
	if !IsWindows() {
		return pocketNativeRomDirs(portMasterSDRoot)
	}
	var dirs []string
	seen := map[string]bool{}
	add := func(path string) {
		path = filepath.Clean(strings.TrimSpace(path))
		if path == "" || path == "." {
			return
		}
		key := strings.ToLower(path)
		if seen[key] {
			return
		}
		seen[key] = true
		dirs = append(dirs, path)
	}
	for _, root := range romLibraryRoots() {
		for _, sub := range []string{"3DS", "3ds", "Nintendo 3DS", "Nintendo3DS", "n3ds"} {
			add(filepath.Join(root, sub))
		}
	}
	return dirs
}

// pocketNativeRoms lists the 3DS files the kit can build in dirs and their
// immediate subfolders: .3ds, .cci, .cia, .zcci and .zcia. Any goroutine: it
// reads the card or the PC's Roms folder.
func pocketNativeRoms(dirs []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(path string, item os.DirEntry) {
		if item.IsDir() || strings.HasPrefix(item.Name(), ".") {
			return
		}
		if !pocketNativeInputExts[strings.ToLower(filepath.Ext(item.Name()))] {
			return
		}
		key := filepath.Clean(path)
		if IsWindows() {
			key = strings.ToLower(key)
		}
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, path)
	}
	for _, dir := range dirs {
		items, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, item := range items {
			path := filepath.Join(dir, item.Name())
			if !item.IsDir() {
				add(path, item)
				continue
			}
			sub, err := os.ReadDir(path)
			if err != nil {
				continue
			}
			for _, inner := range sub {
				add(filepath.Join(path, inner.Name()), inner)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(filepath.Base(out[i])), strings.ToLower(filepath.Base(out[j]))
		if a == b {
			return strings.ToLower(out[i]) < strings.ToLower(out[j])
		}
		return a < b
	})
	return out
}

// pocketNativeSheetText is the handheld card's text: what the kit is, what is
// on the card, and the steps that turn a dump into a game on this handheld.
// Pure, so the test is the text a player reads.
func pocketNativeSheetText(kit string, roms []string, installed int) string {
	return pocketNativeSheetTextFor(false, kit, roms, installed)
}

// pocketNativeSheetTextFor is the sheet's text for a PC (desktop true) or the
// handheld (desktop false).
func pocketNativeSheetTextFor(desktop bool, kit string, roms []string, installed int) string {
	if desktop {
		return pocketNativeDesktopSheetText(kit, roms, installed)
	}
	var sb strings.Builder
	sb.WriteString("## What this is\n")
	sb.WriteString(pocketNativeAppName + " rebuilds your own 3DS game dump into a program for this chip. ")
	sb.WriteString("The rebuild happens on a PC; the game it leaves starts here from Ports → ")
	sb.WriteString(pocketNativeAppName + ".\n\n")
	sb.WriteString("## The kit\n")
	if kit != "" {
		sb.WriteString("On the card: " + kit + "\n")
		sb.WriteString("Run it on your PC (Windows: the .exe, Linux: the AppImage) — this handheld cannot run it: the kit is an x86_64 program and needs a PC's memory.\n")
	} else {
		sb.WriteString("Not on the card yet. It is a PC program (x86_64: a Linux AppImage or a Windows .exe), ")
		sb.WriteString("kept on the card so it travels to the PC with your games — this handheld cannot run it.\n")
	}
	sb.WriteString("\n## Converting a game\n")
	sb.WriteString("• Run the kit on your PC, from this card.\n")
	sb.WriteString("• Drag a decrypted .3ds or .cci, or a compressed .zcci/.zcia, onto \"Build a game\" (a .cia needs your console's aes_keys.txt).\n")
	sb.WriteString("• Tick Precache shaders if the kit offers it, so shaders build on the PC and the first start here is faster.\n")
	sb.WriteString("• Copy the \"" + pocketNativeAppName + "\" folder the kit leaves into the card's Roms/Ports.\n")
	sb.WriteString("• Its launchers appear in Ports → " + pocketNativeAppName + " and in this library.\n")
	sb.WriteString("\n## 3DS files on the card\n")
	switch {
	case len(roms) == 0:
		sb.WriteString("None found in Roms/3DS. Put your dumps there and this card lists them.\n")
	default:
		sb.WriteString(pluralizeCount(len(roms), "file", "files") + ", ready to drop on the kit:\n")
		for i, rom := range roms {
			if i >= 6 {
				sb.WriteString("• …and " + pluralizeCount(len(roms)-6, "more", "more") + "\n")
				break
			}
			sb.WriteString("• " + rom + "\n")
		}
	}
	if installed > 0 {
		sb.WriteString("\n## Built here\n")
		sb.WriteString(pluralizeCount(installed, pocketNativeAppName+" game is", pocketNativeAppName+" games are") +
			" on the card already; they start from Ports → " + pocketNativeAppName + ".\n")
	}
	return sb.String()
}

// pocketNativeDesktopSheetText is the PC's version: the kit runs here, and
// JukaHub builds the games straight onto a mounted card or into its data
// folder.
func pocketNativeDesktopSheetText(kit string, roms []string, installed int) string {
	var sb strings.Builder
	sb.WriteString("## What this is\n")
	sb.WriteString(pocketNativeAppName + " rebuilds your own 3DS game dump into a program for the handheld's chip. ")
	sb.WriteString("The build runs on this PC; the game it leaves starts on the handheld from Ports → " + pocketNativeAppName + ".\n\n")
	sb.WriteString("## The kit\n")
	if kit != "" {
		sb.WriteString("On this PC: " + kit + "\n")
		sb.WriteString("JukaHub runs its build tools for the files below (or open the kit folder to use its own window).\n")
	} else {
		sb.WriteString("Not on this PC yet. Download it here (about 23 MB): JukaHub unpacks the Windows kit and runs its build tools. ")
		sb.WriteString("The kit is an x86_64 PC program.\n")
	}
	sb.WriteString("\n## Building a game\n")
	sb.WriteString("• Put your own dumps in Roms/3DS on the handheld's card (or this PC's Roms folder).\n")
	sb.WriteString("• Press \"Build games\" and JukaHub runs the kit on the files below.\n")
	sb.WriteString("• A .3ds/.cci may be decrypted or encrypted; a .cia, .zcia or encrypted dump needs aes_keys.txt beside it or in the kit folder.\n")
	sb.WriteString("• When the dump is on a mounted card, the build goes to the card's Roms/Ports/" + pocketNativeAppName + " ready to start on the handheld.\n")
	sb.WriteString("• Otherwise it goes to " + pocketNativeLocalBuildFolder + " in JukaHub's data folder; copy its " + pocketNativeAppName + " folder to the card's Roms/Ports.\n")
	sb.WriteString("\n## 3DS files found\n")
	switch {
	case len(roms) == 0:
		sb.WriteString("None found in Roms/3DS. Put your dumps there and open this card again.\n")
	default:
		sb.WriteString(pluralizeCount(len(roms), "file", "files") + ", ready to build:\n")
		for i, rom := range roms {
			if i >= 6 {
				sb.WriteString("• …and " + pluralizeCount(len(roms)-6, "more", "more") + "\n")
				break
			}
			sb.WriteString("• " + rom + "\n")
		}
	}
	if installed > 0 {
		sb.WriteString("\n## Built games\n")
		sb.WriteString(pluralizeCount(installed, pocketNativeAppName+" game is", pocketNativeAppName+" games are") +
			" built; on the handheld they start from Ports → " + pocketNativeAppName + ".\n")
	}
	return sb.String()
}

// pocketNativeEntry is the tile: what the card or PC holds, and whether a game
// is ready to start.
func pocketNativeEntry() emuEntry {
	dir := pocketNativeKitDir()
	kit := pocketNativeKitOnCard(dir)
	games := pocketNativeGameCount()
	status := emuMissing
	if IsWindows() {
		detail := "3DS games rebuilt for the handheld by the PC kit — download the kit to build your dumps"
		if kit != "" {
			detail = "PC kit on this PC — build your 3DS dumps in Roms/3DS for the handheld"
		}
		if games > 0 {
			status = emuAvailable
			detail = pluralizeCount(games, "game", "games") + " built for the handheld — Ports → " + pocketNativeAppName
		}
		if kit != "" {
			detail += " · kit: " + filepath.Base(kit)
		}
		return emuEntry{
			Name:   pocketNativeTileName,
			Detail: detail,
			Status: status,
			Glyph:  emuGlyphFor(emu3DSSystem, ""),
		}
	}
	detail := "3DS games rebuilt for this chip by a PC kit — download the kit to the card"
	if games > 0 {
		status = emuAvailable
		detail = pluralizeCount(games, "game", "games") + " built and ready in Ports → " + pocketNativeAppName
	}
	if kit != "" {
		detail += " · kit on the card: " + filepath.Base(kit)
	}
	if run := systemRunShort(emu3DSSystem); run != "" {
		// How well 3DS games run on this chip (compat.go's hardware tiers).
		detail += " · " + run
	}
	return emuEntry{
		Name:   pocketNativeTileName,
		Detail: detail,
		Status: status,
		Glyph:  emuGlyphFor(emu3DSSystem, ""),
	}
}

// pocketNativeTile reports whether e is this tile.
func pocketNativeTile(e emuEntry) bool { return e.Name == pocketNativeTileName }

// pocketNativeHintA is A on the tile: the card, always (it is where the steps
// and the kit live).
func pocketNativeHintA(e emuEntry) string {
	if IsWindows() {
		if pocketNativeGameCount() > 0 {
			return "Open"
		}
		if pocketNativeKitBuildDir(pocketNativeKitDir()) != "" {
			return "Build"
		}
		return "Set up"
	}
	if pocketNativeGameCount() > 0 {
		return "Games"
	}
	return "Set up"
}

// pocketNativeHintX is X on the tile: the kit's download on the handheld or a
// PC without the kit, and the kit's folder once it is on this PC.
func pocketNativeHintX(e emuEntry) string {
	if pocketNativeKitOnCard(pocketNativeKitDir()) != "" {
		return "Kit"
	}
	return "Get kit"
}

// pocketNativeActivate is A on the tile: the card, which lists the games that
// are built and the files that are not yet.
func pocketNativeActivate(e emuEntry) { pocketNativeOpenSheet() }

// pocketNativeKitActivate is X on the tile: on a PC, opens the kit's folder
// once it is downloaded (the .exe window is inside) or fetches it; on the
// handheld, offers the Linux and Windows kits.
func pocketNativeKitActivate() {
	if IsWindows() {
		if pocketNativeKitOnCard(pocketNativeKitDir()) != "" {
			pocketNativeOpenKitFolder()
			return
		}
		pocketNativeStartKitInstall()
		return
	}
	pocketNativeOpenKitChoiceSheet()
}

// pocketNativeOpenKitFolder opens the unpacked kit folder (or the kit's data
// folder) in the PC's file manager.
func pocketNativeOpenKitFolder() {
	dir := pocketNativeKitDir()
	if build := pocketNativeKitBuildDir(dir); build != "" {
		dir = build
	}
	if dir == "" {
		ShowToast("Pocket Native: JukaHub's data folder is not available", ToastKindError)
		return
	}
	if err := P().OpenFile(dir); err != nil {
		ShowToast("Pocket Native: could not open the kit folder — "+firstLine(err.Error()), ToastKindError)
	}
}

// pocketNativeOpenKitGUI opens the single-file kit (a release without the
// folder zip) in the PC's default application.
func pocketNativeOpenKitGUI() {
	kit := pocketNativeKitOnCard(pocketNativeKitDir())
	if kit == "" {
		pocketNativeOpenKitFolder()
		return
	}
	if err := P().OpenFile(kit); err != nil {
		ShowToast("Pocket Native: could not open the kit — "+firstLine(err.Error()), ToastKindError)
	}
}

// pocketNativeOpenSheet shows the card's steps and what the card or PC holds.
func pocketNativeOpenSheet() {
	dir := pocketNativeKitDir()
	kit := pocketNativeKitOnCard(dir)
	buildDir := pocketNativeKitBuildDir(dir)
	roms := pocketNativeRoms(pocketNativeInputDirs())
	installed := pocketNativeGameCount()
	desktop := IsWindows()
	body := pocketNativeSheetTextFor(desktop, kit, roms, installed)
	var buttons []tbxSheetButton
	if desktop {
		switch {
		case buildDir != "":
			buttons = []tbxSheetButton{
				{label: "Build games…", primary: true, run: pocketNativeOpenBuildSheet},
				{label: "Kit folder", run: pocketNativeOpenKitFolder},
				{label: "Close"},
			}
		case kit != "":
			buttons = []tbxSheetButton{
				{label: "Open kit", primary: true, run: pocketNativeOpenKitGUI},
				{label: "Kit folder", run: pocketNativeOpenKitFolder},
				{label: "Close"},
			}
		default:
			buttons = []tbxSheetButton{
				{label: "Download kit", primary: true, run: pocketNativeStartKitInstall},
				{label: "3DS files…", run: pocketNativeOpenRomSheet},
				{label: "Close"},
			}
		}
	} else {
		if buildDir != "" && len(roms) > 0 {
			batch := append([]string(nil), roms...)
			buttons = append(buttons, tbxSheetButton{label: "Build games…", primary: true, run: func() { pocketNativeStartBuild(batch) }})
		}
		buttons = append(buttons, tbxSheetButton{label: "Convert a game…", run: pocketNativeOpenRomSheet})
		buttons = append(buttons, tbxSheetButton{label: "Get kit…", run: pocketNativeOpenKitChoiceSheet})
		buttons = append(buttons, tbxSheetButton{label: "Close"})
	}
	tbxOpenSheet(appConfig, tbxSheetSpec{
		title:    pocketNativeTileName,
		subtitle: "3DS games rebuilt for this chip",
		body:     body,
		buttons:  buttons,
		tall:     true,
	})
}

// pocketNativeOpenRomSheet lists the 3DS files the card or PC found, one per
// line, which is the whole of "convert a game" the handheld can honestly do:
// the build itself is the kit's, on a PC.
func pocketNativeOpenRomSheet() {
	roms := pocketNativeRoms(pocketNativeInputDirs())
	var sb strings.Builder
	if len(roms) == 0 {
		sb.WriteString("No 3DS files found yet.\n\n")
		sb.WriteString("Copy your own dumps into Roms/3DS (a .3ds, .cci, .cia, .zcci or .zcia; a .cia needs the console's aes_keys.txt) ")
		sb.WriteString("and open this card again.\n")
	} else if IsWindows() {
		sb.WriteString("3DS files found in Roms/3DS:\n\n")
		for _, rom := range roms {
			sb.WriteString("• " + rom + "\n")
		}
		sb.WriteString("\nPress Build games on the Pocket Native card to build them for the handheld.\n")
	} else {
		sb.WriteString("Drop " + pluralizeCount(len(roms), "file", "files") + " on the kit's \"Build a game\" on your PC:\n\n")
		for _, rom := range roms {
			sb.WriteString("• " + rom + "\n")
		}
		sb.WriteString("\nThe kit leaves a \"" + pocketNativeAppName + "\" folder: copy it into Roms/Ports, ")
		sb.WriteString("and the games appear in Ports → " + pocketNativeAppName + " and in this library.\n")
		sb.WriteString("\nOn an ARM handheld with box64 installed, JukaHub can also extract the kit's AppImage and build here: press \"Build games\" on the Pocket Native card.\n")
	}
	tbxOpenSheet(appConfig, tbxSheetSpec{
		title:   "Convert a 3DS game",
		body:    sb.String(),
		buttons: []tbxSheetButton{{label: "Close", primary: true}},
		tall:    true,
	})
}

// pocketNativeOpenKitChoiceSheet is the handheld's choice of PC kit: the
// handheld cannot run either file, so it carries the one for the PC the player
// builds on.
func pocketNativeOpenKitChoiceSheet() {
	dir := pocketNativeKitDir()
	kit := pocketNativeKitOnCard(dir)
	var sb strings.Builder
	sb.WriteString("## Kit for your PC\n")
	if kit != "" {
		sb.WriteString("On the card: " + kit + "\n\n")
	} else {
		sb.WriteString("Not on the card yet.\n\n")
	}
	sb.WriteString("The kit is a PC program and this handheld cannot run it. Pick the computer you build on:\n")
	sb.WriteString("• Linux kit — the AppImage, one file for most x86_64 Linux PCs.\n")
	sb.WriteString("• Windows kit — the .exe, one file for an x86_64 Windows PC.\n\n")
	sb.WriteString("The kit stays on the card so it travels to the PC with your game dumps. ")
	sb.WriteString("On a Windows PC, JukaHub can also download the kit folder itself and build the games for you.\n")
	buttons := []tbxSheetButton{
		{label: "Linux kit", primary: true, run: func() { pocketNativeStartKitInstallChoice(pocketNativeKitLinuxAppImage) }},
		{label: "Windows kit", run: func() { pocketNativeStartKitInstallChoice(pocketNativeKitWindowsExe) }},
		{label: "Close"},
	}
	tbxOpenSheet(appConfig, tbxSheetSpec{
		title:    "Pocket Native kit",
		subtitle: "For your PC",
		body:     sb.String(),
		buttons:  buttons,
		tall:     true,
	})
}

// pocketNativePendingBuildRom is the 3DS game waiting on a kit download on a
// handheld: when the kit finishes downloading, the build starts for it.
var pocketNativePendingBuildRom string

// pocketNativeStartKitInstall downloads the kit this platform wants, reporting
// through the install bar and a toast. On a PC the kit folder is unpacked so
// the build can run there; on the handheld it is only carried to a PC.
func pocketNativeStartKitInstall() {
	pocketNativeStartKitInstallChoice(pocketNativeKitAuto)
}

// pocketNativeStartKitInstallChoice downloads one chosen kit kind.
func pocketNativeStartKitInstallChoice(choice pocketNativeKitKind) {
	if !IsOnline() {
		ShowToast("No internet connection — connect to download the Pocket Native kit", ToastKindWarning)
		return
	}
	dir := pocketNativeKitDir()
	if dir == "" {
		ShowToast("Pocket Native: JukaHub's data folder is not writable", ToastKindError)
		return
	}
	if !tryBeginPatchOp() {
		ShowToast("Another download is already running", ToastKindInfo)
		return
	}
	tbxCloseSheet()
	installBarBeginLabelled(pocketNativeAppName, "Downloading the Pocket Native kit")
	installBarPhase(installPhaseResolving)
	go func() {
		defer endPatchOp()
		ctx, cancel := context.WithTimeout(installBarRunContext(), pocketNativeKitTimeout)
		defer cancel()
		path, err := pocketNativeKitInstallTo(ctx, emuWinClient(), dir, choice, emuInstallBarReport)
		if err != nil {
			msg := emuFriendlyError(err)
			installBarFail(installCardDetail(msg))
			ShowToast("Pocket Native: "+msg, ToastKindError)
			logWarn("pocketnative", "kit download failed: %v", err)
			return
		}
		invalidateEmulatorCache()
		installBarPhase(installPhaseDone)
		installBarDone()
		// On a handheld, if a game was waiting on the kit, start building it now.
		// End the kit download's patch op first, so the build can take its own.
		if pocketNativeIsARMLinux() && pocketNativePendingBuildRom != "" {
			rom := pocketNativePendingBuildRom
			pocketNativePendingBuildRom = ""
			buildDir := pocketNativeKitBuildDir(dir)
			if err := pocketNativeKitBuildReady(buildDir); err == nil {
				endPatchOp()
				pocketNativeStartBuild([]string{rom})
				ShowToast("Building this 3DS game for the handheld now — watch the install bar, then start it from Ports → " + pocketNativeAppName, ToastKindSuccess)
				return
			}
		}
		if IsWindows() && pocketNativeKitBuildDir(dir) != "" {
			ShowToast("Pocket Native kit on this PC — press Build games to make your 3DS dumps", ToastKindSuccess)
		} else if pocketNativeIsARMLinux() {
			if pocketNativeBox64Path() == "" {
				ShowToast("Kit on the card — install Box64 via Windows Apps → Setup or PortMaster, then reopen the game to build it here", ToastKindWarning)
			} else {
				ShowToast("Kit on the card — reopen the game to build it here", ToastKindSuccess)
			}
		} else {
			ShowToast("Kit on the card: "+filepath.Base(path)+" — run it on your PC to build a game", ToastKindSuccess)
		}
	}()
}
