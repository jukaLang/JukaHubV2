package main

// pocketnative.go — Nintendo 3DS games on the handheld, through Pocket Native.
//
// No 3DS emulator runs on a TrimUI chip. Citra and Lime3DS want a desktop GPU
// and 2 GB of RAM; Azahar's own minimum is a core scoring 1,800 on PassMark with
// OpenGL 4.3 (or Vulkan 1.1) and 2 GB, where the A133P has four A53s sharing
// 1 GB of LPDDR4x and a PowerVR GE8300 on OpenGL ES 3.2; Panda3DS is HLE but
// still desktop-class. That is why emusystems.go lists the 3DS as a desktop
// console and coretrimui.go refuses its libretro cores.
//
// Pocket Native (github.com/whovian64/pocket-native, a Zakuro fork) is the one
// route that fits: instead of translating a game's code while it plays, its kit
// on a PC recompiles the player's own dump once, ahead of time, into an ARM64
// program, and the handheld runs that plus the parts of the console a game
// still needs — the system services, a GPU redone in OpenGL ES 3.1, ALSA sound,
// a frontend made for handhelds. Its handhelds table names the TrimUI machines
// (PowerVR, TrimUI's own firmware) and it draws on that GPU since 0.6.0, and
// the TrimUI Smart Pro's pad is read. Pokémon Omega Ruby and Alpha Sapphire,
// Animal Crossing: New Leaf and Mario Kart 7 are the tested ones; X and Y, Sun
// and Moon, Smash, A Link Between Worlds and others are playable.
//
// It is not something JukaHub installs or builds: the build is on a PC, and no
// game data ships with it (each player brings their own dump). What lands on
// the card is one folder, Ports/Pocket Native, holding a .sh launcher per game
// and the pocket-native program folder beside them (its START_HERE.md):
//
//	roms/ports/Pocket Native/Pokémon Omega Ruby.sh
//	roms/ports/Pocket Native/pocket-native/
//
// The launcher starts the copy of the program beside it, so the two parts stay
// together. Until now JukaHub's Ports panel could not see any of it: the panel
// lists the .sh files sitting directly in a Ports root (ports.go's
// scanPortLaunchers), and these sit one folder down, so an installed Pocket
// Native was invisible and a 3DS game could only be started from another
// frontend. This file lists them as ports, names them as the 3DS games they
// are, and marks their launchers so a start skips PortMaster's gates — a
// Pocket Native build brings its own program and needs none of PortMaster's
// files, and starting a 3DS game must never install PortMaster to do it.
//
// The rest of the launch is the port launch every other port gets: the screen,
// audio and input hand-over, the heavy-game boost (xboxboost.go — on a 1 GB
// device that is what a 3DS game's memory needs), the in-game menu, the log,
// the diagnosis and the return to the library.

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// pocketNativeAppName is what the folder is called in the Ports panel
	// rows, and its name on the card as its START_HERE.md writes it.
	pocketNativeAppName = "Pocket Native"
	// pocketNativeProgramFolder is the program folder the build puts beside
	// the launchers; neither part works on its own.
	pocketNativeProgramFolder = "pocket-native"
	// pocketNativeRowNote is what a Ports row for one of its games says.
	pocketNativeRowNote = pocketNativeAppName + " · Nintendo 3DS"
)

// pocketNativeFolderNames are the folder names a Pocket Native install is
// found under, lower case: its own, and the program folder when a frontend
// asked for the launchers to sit directly in Ports (its START_HERE.md's
// fallback).
var pocketNativeFolderNames = []string{
	"pocket native", "pocketnative", "pocket-native", "pocket native 3ds",
}

// pocketNativeFolderName reports whether name is one of them, ignoring case
// and surrounding spaces.
func pocketNativeFolderName(name string) bool {
	key := strings.ToLower(strings.TrimSpace(name))
	for _, candidate := range pocketNativeFolderNames {
		if key == candidate {
			return true
		}
	}
	return false
}

// pocketNativeLaunchers are the Pocket Native games on the card, one port row
// each, from a Ports root per game folder. A row's Name is the game's .sh file
// without its extension (the build names it after the game), its Launch the
// script, and its Detail says what starts it. A copy that lost the program
// folder beside it says so instead of starting with nothing to run: the build's
// own troubleshooting calls that out (the folder arrived in pieces). Any
// goroutine: it reads the card.
func pocketNativeLaunchers(roots []string) []portEntry {
	var rows []portEntry
	seen := map[string]bool{}
	for _, root := range roots {
		items, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, item := range items {
			if !item.IsDir() || !pocketNativeFolderName(item.Name()) {
				continue
			}
			dir := filepath.Join(root, item.Name())
			games, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			program := dirExists(filepath.Join(dir, pocketNativeProgramFolder))
			for _, game := range games {
				name := game.Name()
				if game.IsDir() || !strings.EqualFold(filepath.Ext(name), ".sh") ||
					strings.HasPrefix(name, ".") {
					continue
				}
				path := filepath.Join(dir, name)
				if !regularFile(path) {
					continue
				}
				title := strings.TrimSuffix(name, filepath.Ext(name))
				key := strings.ToLower(strings.TrimSpace(title))
				if key == "" || seen[key] {
					continue
				}
				seen[key] = true
				detail := path + " · " + pocketNativeRowNote
				if !program {
					detail = path + " · " + pocketNativeAppName + ": the " + pocketNativeProgramFolder +
						" folder beside it is missing, so the game cannot start: copy the whole Pocket Native folder again"
				}
				rows = append(rows, portEntry{
					Name:   title,
					Detail: detail,
					Status: emuAvailable,
					Launch: path,
				})
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		return strings.ToLower(rows[i].Name) < strings.ToLower(rows[j].Name)
	})
	return rows
}

// pocketNativeLaunchProblem names why a Pocket Native launcher cannot start, or
// "" when it can: the pocket-native program folder the build puts beside the
// launchers is gone, and neither part works on its own (its START_HERE.md's "the
// folder arrived in pieces"). A launcher the frontend asked to move directly
// into Ports is left alone: its own script says where the program is. Any
// goroutine: it looks at the card.
func pocketNativeLaunchProblem(path string) string {
	dir := filepath.Dir(path)
	if !pocketNativeFolderName(filepath.Base(dir)) {
		return "" // not one of its folders: nothing of ours to check
	}
	if dirExists(filepath.Join(dir, pocketNativeProgramFolder)) {
		return ""
	}
	return pocketNativeAppName + " game cannot start: the " + pocketNativeProgramFolder +
		" folder beside its launcher is missing. Copy the whole " + pocketNativeAppName +
		" folder to the card again"
}

// pocketNativeLauncher reports whether path is a Pocket Native game's launcher,
// so its start skips PortMaster's files and runtimes: the build carries its own
// program. True for a script in a Pocket Native folder, and for one a frontend
// asked to move directly into Ports (its START_HERE.md's fallback), which is
// told apart by the program it starts — the file is a few hundred bytes. Any
// goroutine: it reads the script.
func pocketNativeLauncher(path string) bool {
	if pocketNativeFolderName(filepath.Base(filepath.Dir(path))) {
		return true
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > 64<<10 {
		return false
	}
	return strings.Contains(string(data), pocketNativeProgramFolder)
}

// pocketNativeCountTTL is how long the games count stands before the card is
// read again. The hints are asked for every frame the tile or a 3DS game is on
// screen, and each answer used to walk every Ports root: on the handheld that
// is a card read per frame for a number that changes when a build is copied in.
const pocketNativeCountTTL = 5 * time.Second

// pocketNativeCountCache memoizes the count. The panel's own refresh
// (invalidateEmulatorCache) drops it too, so a game copied in shows up as soon
// as the page is opened again.
var pocketNativeCountCache struct {
	mu    sync.Mutex
	n     int
	at    time.Time
	ok    bool
	scans int // how many times the card was read, for the test
}

// pocketNativeGameCount is how many Pocket Native games the card holds, for
// the 3DS card's hint and the tile's. Any goroutine: the first ask reads the
// card, the next ones answer from the count for a few seconds.
func pocketNativeGameCount() int {
	cache := &pocketNativeCountCache
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.ok && time.Since(cache.at) < pocketNativeCountTTL {
		return cache.n
	}
	cache.scans++
	cache.n = len(pocketNativeLaunchers(portRoots(portMasterSDRoot)))
	cache.at = time.Now()
	cache.ok = true
	return cache.n
}

// pocketNativeGameCountInvalidate drops the memo, so the next ask reads the
// card: a page opened, a build copied in, a port that ended.
func pocketNativeGameCountInvalidate() {
	pocketNativeCountCache.mu.Lock()
	pocketNativeCountCache.ok = false
	pocketNativeCountCache.mu.Unlock()
}

// pocketNativeCardReads is how many times the count read the card, for the
// test that a hint drawn every frame does not. Any goroutine.
func pocketNativeCardReads() int {
	pocketNativeCountCache.mu.Lock()
	defer pocketNativeCountCache.mu.Unlock()
	return pocketNativeCountCache.scans
}

// pocketNativeLauncherHint is what the library says when a Nintendo 3DS game
// is started on the handheld with nothing to play it: the 3DS files open in
// Azahar on a PC (emu_azahar.go), and on the card the console's games play as
// Pocket Native builds. "" for any other console, and on Windows, where the
// desktop route is the answer (emusystems.go's emuDesktopSystems).
//
// Azahar's libretro core is the other way — a hand-installed build whose
// launch is a real launcher (azahar_handheld.go), so this hint is only asked
// when that core is not on the card — and it is named here, after the hint's
// own route, so a player who wants an emulator knows what to install.
func pocketNativeLauncherHint(system string) string {
	if IsWindows() || !strings.EqualFold(strings.TrimSpace(system), emu3DSSystem) {
		return ""
	}
	if n := pocketNativeGameCount(); n > 0 {
		return "3DS games play on this handheld through " + pocketNativeAppName + ": " +
			pluralizeCount(n, "game", "games") + " in Ports → " + pocketNativeAppName + ", ready to start. " +
			"Build another with " + pocketNativeAppName + "'s kit on a PC, then copy its folder to the card again. " +
			azaharInstallHint()
	}
	return "3DS games play on this handheld through " + pocketNativeAppName +
		" (github.com/whovian64/pocket-native): its kit on a PC rebuilds your own game dump into a program for this " +
		"chip, and the " + pocketNativeAppName + " folder it leaves in Ports shows up here once copied to the card. " +
		azaharInstallHint()
}
