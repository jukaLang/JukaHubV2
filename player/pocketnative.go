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
//
// Two TrimUI Smart Pro details sit on top of that (this file's end):
//
//   - The PowerVR GE8300's framebuffer driver takes no window for the screen
//     and faults on the size a Mali driver takes, so on a TrimUI a Pocket
//     Native start carries ZAKURO_FBDEV_NULL_WINDOW=1, which upstream added
//     for exactly this chip: its engine then creates the fbdev surface with
//     no window instead of offering the panel's size first.
//   - Starting the game's own .3ds file in the library starts its Pocket
//     Native build when one is on the card (pocketNativeBuildForRom): the
//     match is the ROM header's title ID against the ID the build's launcher
//     passes to run.sh, with the normalized game name as the fallback. The
//     build is the fast route — the game's code is already ARM64 — so the
//     shelf runs it instead of refusing the file.

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	// pocketNativeAppName is what the folder is called in the Ports panel
	// rows, and its name on the card as its START_HERE.md writes it.
	pocketNativeAppName = "Pocket Native"
	// pocketNativeProgramFolder is the program folder older builds put beside
	// the launchers; neither part works on its own.
	pocketNativeProgramFolder = "pocket-native"
	// pocketNativeEngineFolder is the program folder current builds (0.7.0+)
	// put beside the launchers.
	pocketNativeEngineFolder = "engine"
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
			if !item.IsDir() {
				continue
			}
			dir := filepath.Join(root, item.Name())
			// Its usual folder names, or any folder holding the engine: a copy
			// unpacked under another name still lists its games.
			if !pocketNativeFolderName(item.Name()) && !pocketNativeEngineDir(dir) {
				continue
			}
			games, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			program := pocketNativeProgramIn(dir)
			for _, game := range games {
				name := game.Name()
				if game.IsDir() || !strings.EqualFold(filepath.Ext(name), ".sh") ||
					strings.HasPrefix(name, ".") || strings.EqualFold(name, pocketNativeAppName+".sh") {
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
					detail = path + " · " + pocketNativeAppName + ": the " + pocketNativeEngineFolder +
						" folder beside it is missing (" + pocketNativeProgramFolder + " in older builds), so the game cannot start: copy the whole Pocket Native folder again"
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
	if pocketNativeProgramIn(dir) {
		return ""
	}
	return pocketNativeAppName + " game cannot start: the " + pocketNativeEngineFolder +
		" folder beside its launcher is missing (" + pocketNativeProgramFolder +
		" in older builds). Copy the whole " + pocketNativeAppName +
		" folder to the card again"
}

// pocketNativeProgramIn reports whether dir holds a Pocket Native program:
// the current engine folder or the pre-0.7 pocket-native folder.
func pocketNativeProgramIn(dir string) bool {
	return dirExists(filepath.Join(dir, pocketNativeEngineFolder)) ||
		dirExists(filepath.Join(dir, pocketNativeProgramFolder))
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
	return strings.Contains(string(data), pocketNativeProgramFolder) ||
		strings.Contains(string(data), pocketNativeEngineFolder+"/run")
}

// pocketNativeAppLauncher returns the Pocket Native app's script when the app
// is on the card: "Pocket Native.sh" beside the "Pocket Native" folder (the
// 0.7.5 zip puts it in Ports), inside the folder, or beside a program folder
// at Ports itself. "" when the card has none. Any goroutine: it reads the card.
func pocketNativeAppLauncher(roots []string) string {
	for _, root := range roots {
		dir := filepath.Join(root, pocketNativeAppName)
		rootApp := filepath.Join(root, pocketNativeAppName+".sh")
		if pocketNativeProgramIn(dir) {
			if regularFile(rootApp) {
				return rootApp
			}
			if inner := filepath.Join(dir, pocketNativeAppName+".sh"); regularFile(inner) {
				return inner
			}
		}
		if regularFile(rootApp) && pocketNativeProgramIn(root) {
			return rootApp
		}
	}
	// Its folder was unpacked under another name or case: look beside the
	// engine that was found for its "Pocket Native.sh".
	if root := pocketNativeEngineRootIn(roots); root != "" {
		dirs := []string{root}
		if parent := filepath.Dir(root); parent != "" && parent != root && parent != "." {
			dirs = append(dirs, parent)
		}
		for _, dir := range dirs {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".sh") {
					continue
				}
				if !strings.EqualFold(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())), pocketNativeAppName) {
					continue
				}
				path := filepath.Join(dir, e.Name())
				if regularFile(path) {
					return path
				}
			}
		}
	}
	return ""
}

// pocketNativeAppEntry is the Ports row that opens the Pocket Native app
// (0.7.5's "open Pocket Native in your list"): the place to add, update and
// start games on the handheld.
func pocketNativeAppEntry(roots []string) (portEntry, bool) {
	path := pocketNativeAppLauncher(roots)
	if path == "" {
		return portEntry{}, false
	}
	return portEntry{
		Name:   pocketNativeAppName,
		Detail: path + " · Open the " + pocketNativeAppName + " app to add and start 3DS games",
		Status: emuAvailable,
		Launch: path,
	}, true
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
	cache.n = len(pocketNativeLaunchers(pocketNativePortRoots()))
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
	if IsWindows() || !azaharIsSystem(system) {
		return ""
	}
	if n := pocketNativeGameCount(); n > 0 {
		return "3DS games play on this handheld through " + pocketNativeAppName + ": " +
			pluralizeCount(n, "game", "games") + " in Ports → " + pocketNativeAppName + ", ready to start. " +
			"Press Play on a 3DS file in this library and JukaHub builds it from Roms/3DS with Pocket Native's own recompiler, without opening the app. " +
			pocketNativeAzaharHint()
	}
	if pocketNativeEngineRootIn(pocketNativePortRoots()) != "" {
		return "3DS games play on this handheld through " + pocketNativeAppName + ": press Play on a 3DS file in this library and JukaHub builds it from Roms/3DS with its own recompiler, without opening the app; built games also start from Ports → " + pocketNativeAppName + ". " +
			pocketNativeAzaharHint()
	}
	if pocketNativeAppLauncher(pocketNativePortRoots()) != "" {
		return "3DS games play on this handheld through " + pocketNativeAppName + ": open Ports → " +
			pocketNativeAppName + ", tick your games and press Start to add them. " +
			pocketNativeAzaharHint()
	}
	return "3DS games play on this handheld through " + pocketNativeAppName +
		" (github.com/whovian64/pocket-native). Open Ports → " + pocketNativeAppName +
		" to add and build your 3DS games; tap \"Download Pocket Native runtime\" in Ports if the app is missing. " +
		pocketNativeAzaharHint()
}

// pocketNativeAzaharHint is the optional pointer to Azahar's libretro core,
// which is not offered on a TrimUI handheld (the 3DS route there is Pocket
// Native), so it stays empty there. On a PC or a non-TrimUI handheld it names
// the core and where to get it.
func pocketNativeAzaharHint() string {
	if IsTrimuiDevice() {
		return ""
	}
	return azaharInstallHint()
}

// pocketNativeTrimui is IsTrimuiDevice behind a seam, for the plan test: the
// PowerVR framebuffer setting below is TrimUI-only, and a development machine
// is not one.
var pocketNativeTrimui = IsTrimuiDevice

// pocketNativePreparePlan gives a Pocket Native start on a TrimUI the one
// setting its PowerVR driver needs: ZAKURO_FBDEV_NULL_WINDOW=1. Upstream's
// fbdev path offers the panel's size as the EGL native window, which the
// Smart Pro's PowerVR driver faults on; with the setting it creates the
// surface with no window, as the driver wants. The setting is read only on
// that fbdev path (the KMS path is tried first and falls through to fbdev
// where there is no GBM, as on TrimUI's firmware), so it is harmless
// anywhere else, and it is set only for a Pocket Native launcher on a
// TrimUI, never for another port. Main thread or any: it reads the launcher.
func pocketNativePreparePlan(plan *portLaunchPlan, path string) {
	if plan == nil || !pocketNativeTrimui() || !pocketNativeLauncher(path) {
		return
	}
	plan.Env = mergeGameProfileEnv(plan.Env, map[string]string{"ZAKURO_FBDEV_NULL_WINDOW": "1"})
	plan.Notes = append(plan.Notes, "Pocket Native on this TrimUI's PowerVR screen: ZAKURO_FBDEV_NULL_WINDOW=1 (its fbdev driver takes no window for the screen)")
}

// pocketNativeRomTitleIDs are the ROM header's title ID in the two spellings
// a build's launcher may carry: the ID as the kit formats it (%016X of the
// little-endian value at offset 264) and the header bytes in file order, as
// upstream's own 3ds.sh prints them with od. "" entries are dropped by the
// caller. A file too short to hold the header, or unreadable, gives none.
func pocketNativeRomTitleIDs(romPath string) []string {
	f, err := os.Open(romPath)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	var raw [8]byte
	if _, err := f.ReadAt(raw[:], 264); err != nil {
		return nil
	}
	value := binary.LittleEndian.Uint64(raw[:])
	return []string{
		fmt.Sprintf("%016X", value),
		strings.ToUpper(fmt.Sprintf("%x", raw)),
	}
}

// pocketNativeNameKey reduces a game file or launcher name to the words a
// match is made on: lower case, no extension, no "(region)" or "[tag]"
// groups, punctuation gone. "Pokémon Omega Ruby (USA).3ds" and the build's
// "Pokémon Omega Ruby.sh" give the same key.
func pocketNativeNameKey(name string) string {
	name = strings.TrimSpace(name)
	if ext := filepath.Ext(name); ext != "" {
		name = strings.TrimSuffix(name, ext)
	}
	var b strings.Builder
	depth := 0
	for _, r := range name {
		switch {
		case r == '(' || r == '[':
			depth++
		case r == ')' || r == ']':
			if depth > 0 {
				depth--
			}
		case depth == 0 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(unicode.ToLower(r))
		case depth == 0 && unicode.IsSpace(r):
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// pocketNativeBuildForRomIn finds the Pocket Native build of romPath among
// the launchers in roots, or "". The title ID decides first — the build's
// launcher hands its game's ID to run.sh as its argument, and the ROM
// header carries the same ID — because two dumps of one game share a name
// part but never an ID with another game. A ROM whose header cannot be read
// (a .cia, a truncated copy) falls back to the normalized name. A launcher
// whose program folder is missing still matches: the caller names that
// problem rather than starting it. Any goroutine: it reads the card.
func pocketNativeBuildForRomIn(romPath string, roots []string) string {
	rows := pocketNativeLaunchers(roots)
	if len(rows) == 0 {
		return ""
	}
	ids := pocketNativeRomTitleIDs(romPath)
	for _, id := range ids {
		if id == "" {
			continue
		}
		for _, row := range rows {
			// A build with no game profile names its launcher after the title ID.
			if strings.EqualFold(strings.TrimSpace(row.Name), id) {
				return row.Launch
			}
			data, err := os.ReadFile(row.Launch)
			if err != nil || len(data) > 64<<10 {
				continue
			}
			if strings.Contains(strings.ToUpper(string(data)), id) {
				return row.Launch
			}
		}
	}
	key := pocketNativeNameKey(filepath.Base(romPath))
	if key == "" {
		return ""
	}
	for _, row := range rows {
		if pocketNativeNameKey(row.Name) == key {
			return row.Launch
		}
	}
	return ""
}

// pocketNativeBuildForRom is pocketNativeBuildForRomIn over this card's
// Ports roots, for a 3DS file the library is about to start.
func pocketNativeBuildForRom(romPath string) string {
	return pocketNativeBuildForRomIn(romPath, pocketNativePortRoots())
}
