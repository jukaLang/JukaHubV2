package main

// pocketnative_kit.go — the Pocket Native card: the PC kit, and the games.
//
// Pocket Native turns a player's own 3DS dump into a program for this chip on a
// PC (pocketnative.go), and the result lands on the card as one Ports folder.
// Two things were missing from JukaHub's side of that: getting the kit onto the
// card in the first place, and knowing which 3DS files on the card are ready to
// be rebuilt. This file is both — the kit's download, the card's own 3DS files,
// and the card (an Emulators tile and a sheet) that says what to do with them.
//
// The honesty the card owes the player: the kit is an x86_64 PC program and
// this handheld cannot run it. Nothing here pretends otherwise — the download
// puts the kit on the card so it travels to the PC with the game dumps, and the
// sheet gives the exact steps and the exact files. The build itself stays where
// it can happen.
//
// The games themselves are already first-class: pocketNativeLaunchers lists
// them as Ports rows, so an installed build starts like any other port.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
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
	// the card, so the card carries it to the PC.
	pocketNativeKitFolder = "pocket-native-kit"
	// pocketNativeKitMaxDownload bounds the kit download (the AppImage is well
	// under it; the Android app is not wanted here).
	pocketNativeKitMaxDownload = int64(300 << 20)
	// pocketNativeKitTimeout bounds one download on handheld Wi-Fi.
	pocketNativeKitTimeout = 15 * time.Minute
)

// pocketNativeKitDir is JukaHub's kit folder on the card, or "" when the data
// folder is unknown.
func pocketNativeKitDir() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, pocketNativeKitFolder)
}

// pocketNativeKitFile picks the kit out of a release: the Linux AppImage first
// (this is a Linux card and the AppImage is the one that runs anywhere), then
// the Windows .exe. Both are x86_64 PC builds — the Android app and the source
// archives are not a kit a PC player runs from the card.
func pocketNativeKitFile(rel githubRelease) (githubAsset, string, bool) {
	for _, a := range rel.Assets {
		name := strings.ToLower(a.Name)
		if strings.HasSuffix(name, ".appimage") && strings.Contains(name, "x86_64") {
			return a, "Linux kit (" + a.Name + ")", true
		}
	}
	for _, a := range rel.Assets {
		name := strings.ToLower(a.Name)
		if strings.HasSuffix(name, ".exe") && strings.Contains(name, "kit") {
			return a, "Windows kit (" + a.Name + ")", true
		}
	}
	return githubAsset{}, "", false
}

// pocketNativeKitOnCard is the kit already downloaded into dir (an .AppImage or
// an .exe), or "".
func pocketNativeKitOnCard(dir string) string {
	if dir == "" {
		return ""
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
		if strings.HasSuffix(name, ".appimage") || strings.HasSuffix(name, ".exe") {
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

// pocketNativeKitInstall downloads the kit into dir and returns its path. The
// digest GitHub publishes for the asset is checked when it is there: a kit that
// arrives truncated fails on the PC with a message nobody can act on.
func pocketNativeKitInstall(ctx context.Context, client *http.Client, dir string, progress emuWinProgress) (string, error) {
	if dir == "" {
		return "", fmt.Errorf("JukaHub's data folder is not writable, so the kit has nowhere to go")
	}
	rel, err := pocketNativeKitRelease(ctx, client)
	if err != nil {
		return "", err
	}
	asset, note, ok := pocketNativeKitFile(rel)
	if !ok {
		return "", fmt.Errorf("Pocket Native %s publishes no kit file this card can carry", rel.TagName)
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
	if want := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(asset.Digest)), "sha256:"); want != "" &&
		got != "" && !strings.EqualFold(want, got) {
		_ = os.Remove(dest)
		return "", fmt.Errorf("%s did not arrive whole (checksum mismatch)", asset.Name)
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

// pocketNativeRoms lists the 3DS files in dirs and their immediate subfolders
// (the extensions Azahar opens, emu_azahar.go), so the sheet can name the files
// to drop on the kit. Any goroutine: it reads the card.
func pocketNativeRoms(dirs []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(path string, item os.DirEntry) {
		if item.IsDir() || strings.HasPrefix(item.Name(), ".") {
			return
		}
		if !emu3DSExtensions[strings.ToLower(filepath.Ext(item.Name()))] {
			return
		}
		if seen[path] {
			return
		}
		seen[path] = true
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
		return strings.ToLower(filepath.Base(out[i])) < strings.ToLower(filepath.Base(out[j]))
	})
	return out
}

// pocketNativeSheetText is the card's text: what the kit is, what is on the
// card, and the steps that turn a dump into a game on this handheld. Pure, so
// the test is the text a player reads.
func pocketNativeSheetText(kit string, roms []string, installed int) string {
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
	sb.WriteString("• Drag a decrypted .3ds or .cci onto \"Build a game\" (a .cia needs your console's aes_keys.txt).\n")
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

// pocketNativeEntry is the tile: what the card holds, and whether a game is
// ready to start.
func pocketNativeEntry() emuEntry {
	kit := pocketNativeKitOnCard(pocketNativeKitDir())
	games := pocketNativeGameCount()
	status := emuMissing
	detail := "3DS games rebuilt for this chip by a PC kit — download the kit to the card"
	if games > 0 {
		status = emuAvailable
		detail = pluralizeCount(games, "game", "games") + " built and ready in Ports → " + pocketNativeAppName
	}
	if kit != "" {
		detail += " · kit on the card: " + filepath.Base(kit)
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
	if pocketNativeGameCount() > 0 {
		return "Games"
	}
	return "Set up"
}

// pocketNativeHintX is X on the tile: the kit's download.
func pocketNativeHintX(e emuEntry) string {
	if pocketNativeKitOnCard(pocketNativeKitDir()) != "" {
		return "Kit"
	}
	return "Get kit"
}

// pocketNativeActivate is A on the tile: the card, which lists the games that
// are built and the files that are not yet.
func pocketNativeActivate(e emuEntry) { pocketNativeOpenSheet() }

// pocketNativeOpenSheet shows the card's steps and what the card holds.
func pocketNativeOpenSheet() {
	kit := pocketNativeKitOnCard(pocketNativeKitDir())
	roms := pocketNativeRoms(pocketNativeRomDirs(portMasterSDRoot))
	body := pocketNativeSheetText(kit, roms, pocketNativeGameCount())
	label := "Download kit to the card"
	if kit != "" {
		label = "Download the kit again"
	}
	buttons := []tbxSheetButton{
		{label: "Convert a game…", primary: true, run: pocketNativeOpenRomSheet},
		{label: label, run: pocketNativeStartKitInstall},
		{label: "Close"},
	}
	tbxOpenSheet(appConfig, tbxSheetSpec{
		title:    pocketNativeTileName,
		subtitle: "3DS games rebuilt for this chip",
		body:     body,
		buttons:  buttons,
		tall:     true,
	})
}

// pocketNativeOpenRomSheet lists the 3DS files the card found, one per line,
// which is the whole of "convert a game" this device can honestly do: the
// build itself is the kit's, on a PC.
func pocketNativeOpenRomSheet() {
	roms := pocketNativeRoms(pocketNativeRomDirs(portMasterSDRoot))
	var sb strings.Builder
	if len(roms) == 0 {
		sb.WriteString("No 3DS files on the card yet.\n\n")
		sb.WriteString("Copy your own dumps into Roms/3DS (a .3ds or .cci; a .cia needs the console's aes_keys.txt) ")
		sb.WriteString("and open this card again.\n")
	} else {
		sb.WriteString("Drop " + pluralizeCount(len(roms), "file", "files") + " on the kit's \"Build a game\" on your PC:\n\n")
		for _, rom := range roms {
			sb.WriteString("• " + rom + "\n")
		}
		sb.WriteString("\nThe kit leaves a \"" + pocketNativeAppName + "\" folder: copy it into Roms/Ports, ")
		sb.WriteString("and the games appear in Ports → " + pocketNativeAppName + " and in this library.\n")
	}
	tbxOpenSheet(appConfig, tbxSheetSpec{
		title:   "Convert a 3DS game",
		body:    sb.String(),
		buttons: []tbxSheetButton{{label: "Close", primary: true}},
		tall:    true,
	})
}

// pocketNativeStartKitInstall downloads the kit to the card, reporting through
// the install bar and a toast. The build is not started: it cannot run here.
func pocketNativeStartKitInstall() {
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
		path, err := pocketNativeKitInstall(ctx, emuWinClient(), dir, emuInstallBarReport)
		if err != nil {
			msg := emuFriendlyError(err)
			installBarFail(installCardDetail(msg))
			ShowToast("Pocket Native: "+msg, ToastKindError)
			logWarn("pocketnative", "kit download failed: %v", err)
			return
		}
		installBarPhase(installPhaseDone)
		installBarDone()
		ShowToast("Kit on the card: "+filepath.Base(path)+" — run it on your PC to build a game", ToastKindSuccess)
	}()
}
