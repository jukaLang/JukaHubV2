package main

// gamediag_loader.go — a launcher that only hands over to the card's own
// loader.
//
// CrossMix gives a console one small stub that names no emulator itself:
//
//	#!/bin/ash
//	source /mnt/SDCARD/System/usr/trimui/scripts/load_launcher.sh
//
// load_launcher.sh picks the script that really runs: the game's own
// .games_config/<game>.cfg first, else the console folder's launchers.cfg (the
// emulator the player chose) — each a name of one config.json launchlist
// entry — else that launchlist's first entry with a launch, else launch.sh.
// Then it runs it with the game. JukaHub starts the stub exactly as the
// firmware does, so games run; but every check that looks for RetroArch in the
// script found none there: the core was never looked at, the BIOS check had no
// core to ask about, and no RetroArch log was set up for the launch. A report
// from such a start (JH-TR9NMQ: MTV Music Generator on CrossMix, exit status 1
// after 1.5 s) told the player "JukaHub found no missing BIOS, core or game
// file" about a launch whose core JukaHub had never seen.
//
// So the checks and the launch-time RetroArch hooks follow the loader's own
// steps and read the launcher that will really run. Nothing is started
// differently: the stub is still the program JukaHub runs, and the game still
// goes to it as the firmware passes it.

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	// firmwareLoaderMarker is the script a stub sources: the firmware's
	// launcher loader (CrossMix, and the stock OS's launch.sh uses it too).
	firmwareLoaderMarker = "load_launcher.sh"
	// firmwareLoaderCfgMax bounds a preset file's read. The loader reads one
	// with cat; its files are a name.
	firmwareLoaderCfgMax = 4 << 10
)

// firmwareLoaderResolve is a launcher's answer when it is a stub that only
// sources the card's loader: path is the script the loader will run ("" when it
// is not on the card), want the name it was told to run ("" when a preset names
// an emulator config.json no longer lists, which runs nothing), and stub
// whether launcher is such a stub at all.
func firmwareLoaderResolve(launcher, romPath string) (path, want string, stub bool) {
	if !firmwareLoaderStub(launcher) {
		return "", "", false
	}
	want, ok := firmwareLoaderWanted(launcher, romPath)
	if !ok {
		return "", "", true
	}
	folder := filepath.Dir(launcher)
	resolved, err := resolveWithinRoot(folder, want)
	if err != nil {
		// A name that leaves the folder ("../x.sh", an absolute path) is not
		// something the folder is missing: say nothing about it.
		return "", "", true
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return "", want, true
	}
	if strings.EqualFold(filepath.Clean(resolved), filepath.Clean(launcher)) {
		// A launchlist naming the stub itself: there is nothing to read
		// through, and saying it is missing would be wrong.
		return "", "", true
	}
	return resolved, want, true
}

// firmwareLoaderInspect is the launcher a check should read: the script the
// loader will run when launcher is a stub, launcher otherwise.
func firmwareLoaderInspect(launcher, romPath string) string {
	if resolved, _, _ := firmwareLoaderResolve(launcher, romPath); resolved != "" {
		return resolved
	}
	return launcher
}

// gameLaunchPrepLauncher is the script a launch's one-launch writers and its
// glibc plan read: the script a CrossMix stub's loader will run, else launcher
// itself. The launch still starts launcher, as the firmware does (JH-RPQSVP).
func gameLaunchPrepLauncher(launcher, romPath string) string {
	return firmwareLoaderInspect(launcher, romPath)
}

// firmwareLoaderStub reports whether launcher is a shell script that only
// sources the firmware's loader.
func firmwareLoaderStub(launcher string) bool {
	if !regularFile(launcher) || !strings.EqualFold(filepath.Ext(launcher), ".sh") {
		return false
	}
	head, err := gameDiagReadHead(launcher)
	return err == nil && strings.Contains(strings.ToLower(string(head)), firmwareLoaderMarker)
}

// firmwareLoaderWanted is the launch script name load_launcher.sh would run:
// the game's preset, else the console's, naming a launchlist entry; with neither,
// the launchlist's first entry with a launch; with no launchlist at all,
// launch.sh. ok is false when a preset names an emulator the config no longer
// lists and when a launchlist holds no launch — the loader runs nothing in both
// cases.
func firmwareLoaderWanted(launcher, romPath string) (string, bool) {
	folder := filepath.Dir(launcher)
	list, hasList := firmwareLoaderEntries(emuFolderConfig(folder))
	gameCfg := filepath.Join(firmwareLoaderRomsDir(romPath), ".games_config",
		firmwareLoaderGameStem(filepath.Base(romPath))+".cfg")
	preset := ""
	if regularFile(gameCfg) {
		// The loader reads the game's own file whenever it exists, so an empty
		// one (a write that stopped partway) means the first entry — not the
		// console's launchers.cfg, which the loader never gets to.
		preset = firmwareLoaderPreset(gameCfg)
	} else {
		preset = firmwareLoaderPreset(filepath.Join(folder, "launchers.cfg"))
	}
	if preset != "" {
		for _, alt := range list {
			if alt.Name == preset {
				if launch := strings.TrimSpace(alt.Launch); launch != "" {
					return launch, true
				}
				return "", false
			}
		}
		return "", false
	}
	if hasList {
		for _, alt := range list {
			if launch := strings.TrimSpace(alt.Launch); launch != "" {
				return launch, true
			}
		}
		// config.json names a launchlist with nothing to run: the loader
		// executes no script at all.
		return "", false
	}
	return "launch.sh", true
}

// firmwareLoaderEntries is a parsed config.json's launchlist as the loader reads
// it, jq's way: only object entries count (a plain string has no .launch, so the
// loader skips it), and a missing, null or non-array launchlist means no
// launchlist (the launch.sh fallback), while an array counts even when it is
// empty (the loader iterates nothing and runs no script).
func firmwareLoaderEntries(fields map[string]json.RawMessage) ([]emuFolderAlt, bool) {
	raw := bytes.TrimSpace(emuConfigField(fields, "launchlist"))
	if len(raw) == 0 || string(raw) == "null" {
		return nil, false
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil, false
	}
	var out []emuFolderAlt
	for _, item := range items {
		var entry map[string]json.RawMessage
		if json.Unmarshal(item, &entry) != nil {
			continue
		}
		var launch string
		if json.Unmarshal(emuConfigField(entry, "launch"), &launch) != nil {
			continue
		}
		var name string
		_ = json.Unmarshal(emuConfigField(entry, "name"), &name)
		out = append(out, emuFolderAlt{Name: name, Launch: launch})
	}
	return out, true
}

// firmwareLoaderPreset is the emulator name a preset file holds the way
// load_launcher.sh reads it: cat's text minus the trailing newlines, minus
// everything up to its first "=" (a saved "launcher=PCSX-ReArmed" and a bare
// "PCSX-ReArmed" both name it), with leading spaces kept as cat keeps them.
func firmwareLoaderPreset(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, firmwareLoaderCfgMax))
	if err != nil {
		return ""
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	text = strings.TrimRight(text, "\r\n")
	if i := strings.IndexByte(text, '='); i >= 0 {
		text = strings.TrimRight(text[i+1:], "\r\n")
	}
	return text
}

// firmwareLoaderRomsDir is the Roms/<system> folder the loader builds from the
// game's path — its sed takes the last "Roms/<name>/" that has a path after it
// — the folder whose .games_config holds this game's preset. The path keeps the
// separators it came with: the card's are POSIX even when this runs on Windows.
func firmwareLoaderRomsDir(romPath string) string {
	lower := strings.ToLower(romPath)
	for _, marker := range []string{"/roms/", `\roms\`} {
		if i := strings.LastIndex(lower, marker); i >= 0 {
			rest := romPath[i+len(marker):]
			if j := strings.IndexAny(rest, `/:\\`); j > 0 {
				return romPath[:i+len(marker)+j]
			}
		}
	}
	return filepath.Dir(romPath)
}

// firmwareLoaderGameStem is a game file's name without its extension, which is
// the name the loader gives its preset ("${GAME%.*}").
func firmwareLoaderGameStem(name string) string {
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		return name[:i]
	}
	return name
}

// gameDiagLoaderMissingIssue is the finding for a stub that only hands over to
// the loader and names a script the card does not have: the loader fails before
// starting anything, so nothing else on the card is the reason.
func gameDiagLoaderMissingIssue(launcher, want string) launchIssue {
	return launchIssue{
		Level:  int(gameDiagSure),
		Title:  "The emulator this launcher starts is gone",
		Files:  []string{want},
		Where:  filepath.Dir(launcher),
		Detail: filepath.Base(launcher) + " only hands over to the card's load_launcher.sh, which starts " + want + "; that script is not in this folder. Reinstall the emulator, or choose another one for this system in the firmware's menu.",
	}
}
