package main

import "context"

// game_library.go — the console-by-console game front end.
//
// romsetup.go already scans Roms/<system>/ folders and can download box art
// from the libretro thumbnail set. This file turns that scan into a library:
// games grouped by console, sorted by title, with the emulator that owns each
// system resolved from the same catalog the Emulators panel shows. Launching a
// game runs the system's launcher with the ROM path, which is the convention
// stock TrimUI and CrossMix launchers follow, and records the game in a small
// recents file so "Continue" survives a restart.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// gamesLibraryEntryName is the pinned Emulators row that opens the library.
const gamesLibraryEntryName = "Games Library"

// The built-in games (JukaLand, the Synth) and their covers live in
// builtin_games.go.

// libraryGame is one playable file.
type libraryGame struct {
	Path   string
	System string
	// Title is the title derived from the ROM's file name. It stays the key
	// for metadata and playtime even when the user gives the game a display
	// title, so a rename here never moves its tags or hours.
	Title string
	Art   string
	// DisplayTitle is what the user asked the library to call the game. Empty
	// means Title. ContentKey keys the view state by the cartridge's bytes, not
	// its path, so renaming the file keeps the display title and hidden flag.
	DisplayTitle string
	ContentKey   string
	Hidden       bool
	LastPlayed   time.Time
	AddedAt      time.Time
	Playtime     int64
	Rating       int
	Year         int
	// JournalStatus is the game's status from the game page's tags (Playing,
	// Backlog, Completed or Favorite), "" when it has none. It is a copy of the
	// tag, so the library and the automatic status folders never disagree.
	JournalStatus string
	// HasArt is true when the cover file exists right now. It is filled at
	// scan time and recounted after a download, so the completeness figures
	// describe the card rather than the intent.
	HasArt bool
}

// Label is the name every library surface shows: the display title when the
// user set one, otherwise the title derived from the file.
func (g libraryGame) Label() string {
	if title := strings.TrimSpace(g.DisplayTitle); title != "" {
		return title
	}
	return g.Title
}

// librarySystem is one console row with its games.
type librarySystem struct {
	Name    string
	Games   []libraryGame
	WithArt int
	// Collection is the collection id this row is a view of, empty for a
	// console (game_library_collections.go): the Games library lists Home's
	// collections as rows of the same grid, so a collection opens, browses and
	// launches through the console page's own code.
	Collection string
}

// gameLibraryReport is the built library. Total counts every game, including
// systems that only appear in the recents list.
type gameLibraryReport struct {
	Systems []librarySystem
	Total   int
	WithArt int
	Roots   []string
}

// consoleOrder keeps the list in the order people usually look for consoles
// rather than alphabetical, which would put "Dreamcast" first.
var consoleOrder = map[string]int{
	builtInLibrarySystem:   -1,
	"NES":                  0,
	"SNES":                 1,
	"Game Boy":             2,
	"Game Boy Color":       3,
	"Game Boy Advance":     4,
	"Nintendo DS":          5,
	"Nintendo 64":          6,
	"Mega Drive":           7,
	"Saturn":               8,
	"Dreamcast":            9,
	"PlayStation":          10,
	"PlayStation Portable": 11,
	"OldBits":              12,
}

// gameDisplayTitle turns a ROM filename into something readable: the extension
// goes, underscores become spaces, and trailing release tags such as (USA) or
// [!] are dropped so the same game does not appear under four names.
func gameDisplayTitle(path string) string {
	base := filepath.Base(strings.TrimSpace(path))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return ""
	}
	// An extracted Xbox 360 game's default.xex is titled after its folder.
	stem := romGameStem(strings.TrimSpace(path))
	// A PICO-8 cart picture has two extensions: "celeste.p8.png" is Celeste.
	if strings.EqualFold(filepath.Ext(stem), ".p8") && strings.EqualFold(filepath.Ext(base), ".png") {
		stem = stem[:len(stem)-len(".p8")]
	}
	stem = strings.ReplaceAll(stem, "_", " ")
	stem = strings.TrimSpace(stem)
	for {
		trimmed := strings.TrimSpace(stem)
		if trimmed == "" {
			return ""
		}
		switch trimmed[len(trimmed)-1] {
		case ')', ']':
			open := strings.LastIndexAny(trimmed, "([")
			if open < 0 {
				return trimmed
			}
			stem = strings.TrimSpace(trimmed[:open])
			continue
		}
		return trimmed
	}
}

// buildGameLibrary groups a scan by system, sorts it for browsing and attaches
// the artwork path romsetup.go uses for downloaded box art.
func buildGameLibrary(report romScanReport, artRoot string) gameLibraryReport {
	return buildGameLibraryWith(report, artRoot, nil)
}

// buildGameLibraryWith is buildGameLibrary with a playtime snapshot. A
// background scan passes a copy taken on the render thread; nil reads the live
// ledger (the main-thread path used by tests and non-panel callers).
func buildGameLibraryWith(report romScanReport, artRoot string, playtimeSeconds map[string]int64) gameLibraryReport {
	lib := gameLibraryReport{Roots: append([]string(nil), report.Roots...)}
	grouped := make(map[string][]libraryGame)
	for _, rom := range report.Games {
		title := gameDisplayTitle(rom.Path)
		if title == "" || strings.TrimSpace(rom.System) == "" {
			continue
		}
		art := romCoverPath(rom, artRoot)
		var addedAt time.Time
		if info, err := os.Stat(rom.Path); err == nil {
			addedAt = info.ModTime()
		}
		grouped[rom.System] = append(grouped[rom.System], libraryGame{
			Path:    rom.Path,
			System:  rom.System,
			Title:   title,
			Art:     art,
			AddedAt: addedAt,
			HasArt:  artworkCoverPresent(art),
		})
	}
	// A bare-title playtime entry joins at most one console of this scan.
	playtimeSeconds = libraryPlaytimeForTitles(playtimeSeconds, libraryScanTitleConsoles(report.Games))
	for name, games := range grouped {
		// Sort, display title, hidden flag and the rating/year/playtime the
		// chosen sort reads all come from the existing stores (game_library_view.go).
		libraryDecorateGames(games, playtimeSeconds)
		// map.txt names (NextUI/MinUI) for games the user has not renamed.
		if nextuiApplyMapTitles(games) {
			sortLibraryGames(games, librarySortMode())
		}
		withArt := countCoveredGames(games)
		lib.Systems = append(lib.Systems, librarySystem{Name: name, Games: games, WithArt: withArt})
		lib.Total += len(games)
		lib.WithArt += withArt
	}
	// PortMaster's ports join as one more console (LIB-9, ports_library.go).
	libraryAddPortGames(&lib, playtimeSeconds)
	// OldBits Hub runs as a PortMaster port but is presented as its own
	// console so it shows up in Games (ports_library.go).
	libraryAddOldBitsGames(&lib, playtimeSeconds)
	// The ROM organizer's list, names only: its duplicate check reads the
	// files when asked, never on a build (romorganize.go, JH-8V5CP8).
	romOrganizeNoteScan(report.Games)
	sortLibrarySystems(lib.Systems)
	libraryApplyConsoleOrder(lib.Systems)
	return lib
}

// sortLibrarySystems puts the consoles in browsing order: the well-known ones
// in consoleOrder first, the rest alphabetically (the Android row of
// game_library_androidgames.go joins after the build and is sorted the same way).
func sortLibrarySystems(systems []librarySystem) {
	sort.SliceStable(systems, func(i, j int) bool {
		ri, iKnown := consoleOrder[systems[i].Name]
		rj, jKnown := consoleOrder[systems[j].Name]
		switch {
		case iKnown && jKnown:
			return ri < rj
		case iKnown != jKnown:
			return iKnown
		default:
			return strings.ToLower(systems[i].Name) < strings.ToLower(systems[j].Name)
		}
	})
}

// countCoveredGames is the number of games in a list whose cover exists.
func countCoveredGames(games []libraryGame) int {
	n := 0
	for _, game := range games {
		if game.HasArt {
			n++
		}
	}
	return n
}

// The built-in games carry their own covers, not downloadable box art, so
// cover progress is measured only across the consoles' games.
func libraryCoverTotals(lib gameLibraryReport) (withArt, total int) {
	for _, system := range lib.Systems {
		if system.Name == builtInLibrarySystem {
			continue
		}
		withArt += system.WithArt
		total += len(system.Games)
	}
	return
}

// coverPercent is the share of a list that has box art, rounded to the nearest
// whole percent. An empty list reads as 0 rather than dividing by zero.
func coverPercent(withArt, total int) int {
	if total <= 0 || withArt <= 0 {
		return 0
	}
	if withArt >= total {
		return 100
	}
	return (withArt*200 + total) / (2 * total)
}

// ── Emulator resolution ──────────────────────────────────────────────────

// systemLauncherAliases maps a library system to the folder or core names the
// firmware gives its launchers. Names are compared after normalisation, so
// "mGBA" and "mgba" are the same candidate.
var systemLauncherAliases = map[string][]string{
	"NES":              {"nes", "fc", "fceux", "fceumm", "famicom"},
	"SNES":             {"snes", "sfc", "snes9x", "bsnes"},
	"Game Boy":         {"gb", "gameboy", "gambatte"},
	"Game Boy Color":   {"gbc", "gameboycolor"},
	"Game Boy Advance": {"gba", "mgba"},
	"Nintendo DS":      {"nds", "melonds", "drastic", "desmume"},
	// The 3DS is desktop-only unless Azahar's libretro core is on the card
	// (azahar_handheld.go): the aliases are the two 3DS cores' names, so an
	// installed core is found for the shelf's games.
	"Nintendo 3DS":         {"3ds", "n3ds", "azahar", "citra"},
	"Nintendo 64":          {"n64", "mupen64plus", "mupen64"},
	"Mega Drive":           {"md", "megadrive", "genesis", "genesisplusgx"},
	"Saturn":               {"sat", "saturn", "yabause", "kronos", "beetlesaturn"},
	"Dreamcast":            {"dc", "dreamcast", "flycast"},
	"PlayStation":          {"ps", "psx", "pcsxrearmed", "duckstation", "pcsx"},
	"PlayStation Portable": {"psp", "ppsspp"},
	"Xbox":                 {"xbox", "xemu"},
	"Xbox 360":             {"xbox360", "x360", "xenia", "xeniacanary"},
	"Master System":        {"ms", "sms", "mastersystem", "smsplus", "gearsystem"},
	"Game Gear":            {"gg", "gamegear"},
	"PC Engine":            {"pce", "pcengine", "tg16", "turbografx16"},
	"PlayStation 2":        {"ps2", "pcsx2", "aethersx2", "nethersx2", "armsx2"},
	"J2ME":                 {"j2me", "freej2me_plus", "freej2me"},
	"Neo Geo":              {"neogeo", "fbneo", "fbalpha"},
	"GameCube":             {"gc", "gamecube", "ngc", "dolphin"},
	"Wii":                  {"wii", "dolphin"},
}

func normaliseLauncherName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// gameLauncherCandidates returns the normalised names worth matching for a
// system, most specific first.
func gameLauncherCandidates(system string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		n := normaliseLauncherName(s)
		if n == "" || seen[n] {
			return
		}
		seen[n] = true
		out = append(out, n)
	}
	for _, alias := range systemLauncherAliases[system] {
		add(alias)
	}
	add(system)
	return out
}

// gameLauncherFolders is every Roms folder name the scanner files under
// system (romSystemAliases' keys), sorted so the order is the same on every
// run. On the card each is also the name of that system's Emus folder (MainUI
// pairs them through config.json's rompath): Roms/WS, NGP, LYNX, CPS1, FBNEO…
// had games but "no launcher", as no alias named Emus/WS and the rest.
// findGameLaunchersFor matches them by exact name only: the game's own folder
// first, the rest when no alias found anything. Arcade has nine of them, so
// they must not all be offered beside the aliases' match on every launch.
func gameLauncherFolders(system string) []string {
	var out []string
	for folder, s := range romSystemAliases {
		if s.Name == system {
			out = append(out, folder)
		}
	}
	sort.Strings(out)
	return out
}

// gameRomsFolder is the normalised name of the folder right under the "Roms"
// folder that holds romPath (…/Roms/CPS2/sf2.zip is "cps2"), or "".
func gameRomsFolder(romPath string) string {
	parts := strings.FieldsFunc(romPath, func(r rune) bool { return r == '/' || r == '\\' })
	for i := len(parts) - 3; i >= 0; i-- {
		if strings.EqualFold(parts[i], "roms") {
			return normaliseLauncherName(parts[i+1])
		}
	}
	return ""
}

// launcherNameGroups splits a catalog name at brackets and separators and
// normalises each part: "Game Boy (Gambatte)" is "gameboy" and "gambatte".
func launcherNameGroups(name string) []string {
	parts := strings.FieldsFunc(name, func(r rune) bool {
		return strings.ContainsRune("()[]{}-–—:/|,+", r)
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if n := normaliseLauncherName(p); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// launcherNameTokens is every word of a catalog name, normalised.
func launcherNameTokens(name string) []string {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
	return words
}

// findGameLauncher returns the launcher path for a system from the emulator
// catalog. An exact alias match wins; then a bracketed part of the name ("GBA
// (mGBA)", "Game Boy (Gambatte)"), then a whole word ("RetroArch GBA").
//
// The fallback used to be a plain substring test on the squashed name, and the
// aliases are short: "nes" is inside "snes", "gb" inside "gba", "ps" inside
// "psp", and "gameboy" inside "Game Boy Color" — so NES games went to the SNES
// core and PlayStation games to PPSSPP whenever the exact name was missing.
func findGameLauncher(system string, entries []emuEntry) string {
	if all := findGameLaunchers(system, entries); len(all) > 0 {
		// Of several, the one recommended for this hardware (emubest.go).
		if i := emuBestPick(system, all); i > 0 {
			return all[i].Launch
		}
		return all[0].Launch
	}
	return ""
}

// findGameLaunchers is every usable catalog entry that plays system, best
// match first (findGameLauncher's order), one entry per launcher file: the
// emulator picker (emupicker.go) offers them when there is more than one.
func findGameLaunchers(system string, entries []emuEntry) []emuEntry {
	// The user's own PICO-8 leads PICO-8's list when it is here (pico8native.go).
	return pico8NativeLaunchers(system, findGameLaunchersFor(system, "", entries))
}

// findGameLaunchersFor is findGameLaunchers for the game at romPath. The Emus
// folder named exactly like the game's own Roms folder (one of the system's,
// gameLauncherFolders) is the one MainUI would start it with: when there is
// one, it is the only answer, so a Roms/CPS2 set goes to Emus/CPS2 without a
// question rather than to the first arcade folder. A folder that is also an
// alias of the system (Roms/GBA) keeps the usual list, so the picker still
// offers GBA beside mGBA. With no romPath this is findGameLaunchers.
func findGameLaunchersFor(system, romPath string, entries []emuEntry) []emuEntry {
	// CHIP-8 plays in JukaHub's own player: its stand-in is the console's
	// only emulator, and a launch gate opens the player (chip8_library.go).
	if own, ok := chip8LauncherEntries(system); ok {
		return own
	}
	// On NextUI a game in a "Name (TAG)" folder starts through that TAG's
	// pak, as from NextUI's own menu, with no question (nextui.go); another
	// emulator can still be pinned in the game's options.
	if romPath != "" && nextuiPakFor(romPath) != "" {
		return nextuiWithPakFirst(romPath, nil)
	}
	// A cartridge on the Game Boy shelf whose header asks for the Color gets
	// the Game Boy Color shelf's emulators, so it plays in colour; with none
	// on the card it keeps the Game Boy's (gbcsort.go).
	if gbcLaunchAsColor(system, romPath) {
		if out := findGameLaunchersFor(gbcLibrarySystem, "", entries); len(out) > 0 {
			return out
		}
	}
	candidates := gameLauncherCandidates(system)
	if len(candidates) == 0 {
		return nil
	}
	usable := func(e emuEntry) bool {
		return e.Status == emuAvailable && strings.TrimSpace(e.Launch) != ""
	}
	contains := func(list []string, want string) bool {
		for _, v := range list {
			if v == want {
				return true
			}
		}
		return false
	}
	passes := []func(e emuEntry, want string) bool{
		func(e emuEntry, want string) bool { return normaliseLauncherName(e.Name) == want },
		func(e emuEntry, want string) bool { return contains(launcherNameGroups(e.Name), want) },
		func(e emuEntry, want string) bool { return contains(launcherNameTokens(e.Name), want) },
	}
	// A row whose whole name is another console's ("PlayStation 2", "Xbox
	// 360") is that console's emulator, even though a word of it ("playstation",
	// "xbox") names this one: the looser passes leave it out.
	// The other consoles' names, built on first use: each one's candidates
	// walk the whole folder table.
	var otherNames map[string]bool
	otherConsole := func(e emuEntry) bool {
		name := normaliseLauncherName(e.Name)
		if contains(candidates, name) {
			return false
		}
		if otherNames == nil {
			otherNames = map[string]bool{}
			for other := range systemLauncherAliases {
				if other == system {
					continue
				}
				for _, n := range gameLauncherCandidates(other) {
					otherNames[n] = true
				}
			}
		}
		return otherNames[name]
	}
	var out []emuEntry
	seen := map[string]bool{}
	collect := func(pass int, wants []string) {
		match := passes[pass]
		for _, want := range wants {
			for _, e := range entries {
				if !usable(e) || !match(e, want) {
					continue
				}
				if pass > 0 && otherConsole(e) {
					continue
				}
				// "GBA (mGBA)" and "mGBA" may be one executable: offered once.
				key := strings.ToLower(filepath.Clean(strings.TrimSpace(e.Launch)))
				if seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, e)
			}
		}
	}
	// Folder names are matched whole (pass 0) only, so NES/SNES, GB/GBC/GBA
	// and PS/PSP stay apart.
	var folders []string
	for _, f := range gameLauncherFolders(system) {
		folders = append(folders, normaliseLauncherName(f))
	}
	if own := gameRomsFolder(romPath); own != "" && !contains(candidates, own) && contains(folders, own) {
		collect(0, []string{own})
		if len(out) > 0 {
			return out
		}
	}
	for pass := range passes {
		collect(pass, candidates)
	}
	if len(out) == 0 {
		collect(0, folders)
	}
	// Then every other emulator the card has for the console: the folders'
	// launchlist alternatives and, on the handheld, installed RetroArch cores
	// no launcher starts (emuchoices.go). They follow, never lead, and they
	// count for the question: two choices of any kind ask (emuPickAsks).
	return emuWithExtras(system, out, entries, !IsWindows())
}

// gameLauncherOverridesPath is where a user can pin a launcher per system when
// the folder names on the card do not match the catalog.
func gameLauncherOverridesPath() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "game-launchers.json")
}

// loadGameLauncherOverrides reads {"SNES": "/mnt/SDCARD/Emus/SNES/launch.sh"}.
// Missing or broken files are not an error: the catalog fallback still works.
// It is the read itself, and it counts it: the memoized reader below
// (gameLauncherOverrides) asks it once per cache generation, and the count is
// what the hot-path test watches (emuhotpath_test.go).
func loadGameLauncherOverrides(path string) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(path) == "" {
		return out
	}
	gameLauncherCache.mu.Lock()
	gameLauncherCache.overrideReads++
	gameLauncherCache.mu.Unlock()
	raw, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	parsed := map[string]string{}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		logWarn("library", "ignoring %s: %v", path, err)
		return out
	}
	for system, launcher := range parsed {
		key := strings.ToLower(strings.TrimSpace(system))
		if key == "" || strings.TrimSpace(launcher) == "" {
			continue
		}
		out[key] = strings.TrimSpace(launcher)
	}
	return out
}

// configuredGameLauncher returns an override only when the file it names still
// exists, so a stale entry falls back to the detected launcher.
func configuredGameLauncher(system string, overrides map[string]string) string {
	if len(overrides) == 0 {
		return ""
	}
	path := overrides[strings.ToLower(strings.TrimSpace(system))]
	if path == "" || !regularFile(path) {
		return ""
	}
	return path
}

// ── The launcher memo ────────────────────────────────────────────────────
//
// The library asks which emulator every console starts in (homeTabsLaunchers,
// every homeTabsLaunchEvery) and every start resolves one, and each ask used to
// read game-launchers.json — once per console per refresh, ~100 card reads a
// round — and a cold catalog used to be built by whichever start came first.
// Both answers change only when an install or a launcher choice does, which are
// exactly the paths that already call invalidateEmulatorCache (emulators.go).
// So they are memoized here, dropped by invalidateGameLauncherCache, and read
// at most once between two invalidations.
var gameLauncherCache struct {
	mu            sync.Mutex
	overrides     map[string]string
	overridesPath string
	overridesOK   bool
	resolved      map[string]string
	overrideReads int // the file reads, counted at loadGameLauncherOverrides
}

// gameLauncherOverrides is the overrides file, read once per cache generation.
// Any goroutine: it is the library's and the options sheet's reader.
func gameLauncherOverrides() map[string]string {
	path := gameLauncherOverridesPath()
	c := &gameLauncherCache
	c.mu.Lock()
	if c.overridesOK && c.overridesPath == path {
		out := c.overrides
		c.mu.Unlock()
		if out != nil {
			return out
		}
		return map[string]string{}
	}
	c.mu.Unlock()
	// The read happens outside the lock (it is a card read); a concurrent
	// caller may do the same once, not once per frame.
	out := loadGameLauncherOverrides(path)
	c.mu.Lock()
	c.overrides, c.overridesPath, c.overridesOK = out, path, true
	c.mu.Unlock()
	return out
}

// gameLauncherRemembered is a launcher resolved since the last invalidation.
func gameLauncherRemembered(system string) (string, bool) {
	c := &gameLauncherCache
	c.mu.Lock()
	defer c.mu.Unlock()
	launcher, ok := c.resolved[system]
	return launcher, ok
}

// gameLauncherRemember keeps one answer until the next invalidation.
func gameLauncherRemember(system, launcher string) {
	c := &gameLauncherCache
	c.mu.Lock()
	if c.resolved == nil {
		c.resolved = map[string]string{}
	}
	c.resolved[system] = launcher
	c.mu.Unlock()
}

// invalidateGameLauncherCache drops both memos: the overrides file was written
// (emuchoices.go) or the catalog changed (an install), and the next ask must
// see it.
func invalidateGameLauncherCache() {
	c := &gameLauncherCache
	c.mu.Lock()
	c.overridesOK = false
	c.resolved = nil
	c.mu.Unlock()
}

// gameLauncherOverrideReads is how many times the overrides file was read, for
// the hot-path test. Any goroutine.
func gameLauncherOverrideReads() int {
	c := &gameLauncherCache
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.overrideReads
}

// resolveGameLauncher picks the launcher for a system exactly the way the
// library screen does: an explicit override from the launcher file wins, then a
// detected emulator. Shared so Continue and the library cannot disagree about
// which emulator a system should use. Memoized (gameLauncherCache), so the
// library's round and a start do not read the card or rebuild the catalog
// again.
func resolveGameLauncher(system string) string {
	// An Android game starts through its game profile, not an emulator
	// (game_library_androidgames.go); the stand-in keeps "no emulator" from showing.
	if system == androidLibrarySystem {
		return androidLibraryLauncher
	}
	if system == html5LibrarySystem {
		return html5LibraryLauncher
	}
	if system == portsLibrarySystem || system == oldBitsLibrarySystem {
		return portsLibraryLauncher // a port is its own launcher (ports_library.go)
	}
	if launcher, ok := gameLauncherRemembered(system); ok {
		return launcher
	}
	launcher := configuredGameLauncher(system, gameLauncherOverrides())
	if launcher == "" {
		launcher = findGameLauncher(system, emulatorEntries())
	}
	gameLauncherRemember(system, launcher)
	return launcher
}

// ── Launching ────────────────────────────────────────────────────────────

// gameLaunchCommand builds the command and arguments used to start a game.
// Tested separately from exec so the handheld/Windows differences are pinned.
func gameLaunchCommand(launcher, romPath string) (string, []string) {
	return gameLaunchCommandArgs(launcher, romPath, nil)
}

// gameLaunchCommandArgs is gameLaunchCommand plus a game's own arguments. They
// go after the ROM path, which is where a stock launch.sh stops reading and a
// direct emulator binary (PPSSPP, RetroArch) starts parsing its options.
func gameLaunchCommandArgs(launcher, romPath string, extra []string) (string, []string) {
	// The official PICO-8 is a program, not a script: the cart goes after
	// -run, with the folders JukaHub chose for it (pico8native.go).
	if own, ok := pico8NativeGameArgs(launcher, romPath); ok {
		return launcher, append(own, extra...)
	}
	ext := strings.ToLower(filepath.Ext(launcher))
	var name string
	var args []string
	switch ext {
	case ".sh", "":
		// Stock and CrossMix launchers take the ROM path as their first
		// argument and work out the core themselves.
		name, args = "sh", []string{launcher, romPath}
	case ".bat", ".cmd":
		// The batch file itself, with the ROM as its argument: gameLaunchExec
		// starts it through cmd.exe with every piece quoted (winBatchCommand).
		name, args = launcher, []string{romPath}
	case ".dll":
		// A libretro core on Windows (the Emulators page installs RetroArch
		// and its cores): the RetroArch beside it loads it with -L.
		name, args = emuRetroArchForCore(launcher), []string{"-L", launcher, romPath}
	case ".so":
		// A core picked on the handheld that no launch script starts
		// (emuchoices.go): the RetroArch that owns its cores folder loads it
		// with -L, as the firmware's scripts do. launchLibraryGame refuses
		// the launch first when there is none (emuCoreLaunchCheck).
		name, args = coreRetroArchBinary(filepath.Dir(launcher)), []string{"-L", launcher, romPath}
	default:
		name, args = launcher, []string{romPath}
		// xemu boots a disc image only through -dvd_path, and xemu and Xenia
		// start full screen only when asked: their documented command lines
		// (emuStandaloneGameArgs).
		if own, ok := emuStandaloneGameArgs(launcher, romPath); ok {
			args = own
		}
	}
	if len(extra) == 0 {
		return name, args
	}
	return name, append(args, extra...)
}

// gameLaunchArgv is the program and the arguments a game's start runs for
// launcher, from the ROM path as the library holds it (gameLaunchExec turns it
// into the exec argv). A firmware launcher, a CrossMix stub included, gets the
// path in MainUI's form, <card>/Emus/<system>/../../Roms/…, as one argument:
// the stub passes it on to the script its loader runs, which hands it to
// RetroArch as the content. The path is never joined into a command line or
// split on its spaces, so a game in a folder with spaces still arrives whole.
func gameLaunchArgv(launcher, romArg string, game libraryGame, extra []string) (string, []string) {
	if !IsWindows() {
		// Keep the ASCII-extracted path (when the archive's entry names were
		// non-ASCII) instead of reverting to the original non-ASCII path, which
		// RetroArch cannot open.
		romArg = firmwareROMArg(launcher, romArg)
		// A PS2 CD game's .cue goes to the ARMSX2 core as its data track,
		// which the core reads as the disc (ps2.go).
		romArg = ps2ContentArg(launcher, game, romArg)
	}
	name, args := gameLaunchCommandArgs(launcher, romArg, extra)
	if !IsWindows() {
		// And with the interpreter its "#!" line names, as MainUI's queued
		// command runs it: bash for a bash script (gamelaunch_firmware.go).
		name, args = firmwareScriptCommand(launcher, name, args)
	}
	return name, args
}

// gameLauncherIsBatch reports whether launcher is a Windows batch file.
func gameLauncherIsBatch(launcher string) bool {
	switch strings.ToLower(filepath.Ext(launcher)) {
	case ".bat", ".cmd":
		return true
	}
	return false
}

// gameLaunchExec is the process for a gameLaunchCommandArgs result. A batch
// launcher runs through winBatchCommand (SEC-12): hiddenCommand("cmd", "/c", …)
// quoted the ROM path and the game's own arguments for CommandLineToArgvW, not
// for cmd.exe, so a ROM named "Tom&calc&.sfc" started calc (BatBadBut), a
// launcher path with spaces made cmd.exe strip the quotes that remained, and
// RetroArch's "--appendconfig=a|b" became a pipe. A name or option cmd.exe
// cannot take literally (% or ") is refused with a message instead.
func gameLaunchExec(launcher, name string, args []string) (*exec.Cmd, error) {
	if !gameLauncherIsBatch(launcher) {
		return hiddenCommand(name, args...), nil
	}
	cmd, err := winBatchCommand(name, args...)
	if errors.Is(err, errWinBatchUnsafe) {
		return nil, fmt.Errorf("%s cannot be given a %% or a quote safely — rename the game or its folder, or change its options", filepath.Base(launcher))
	}
	if err != nil {
		return nil, fmt.Errorf("cannot start %s: %w", filepath.Base(launcher), err)
	}
	return cmd, nil
}

// launchLibraryGame starts the game detached, records it in the recents list
// and returns an error instead of toasting so the caller can pick the message.
// A launch that fails before its program runs opens the launch card with its
// bug report (launchreport.go), and its error comes back marked as shown: the
// caller's toast (gameLaunchErrorToast) leaves it out. A launch that stops
// within seconds gets the card from its diagnosis (gamediag.go).
func launchLibraryGame(game libraryGame, launcher string) error {
	// Remember the console behind this launch so the next boot can play its
	// linked boot animation (bootconsolelink.go).
	bootStyleConsoleOverrideSet(game.System)
	rec := launchRecordForGame(game, launcher)
	outer := launchAttempt
	launchAttempt = rec
	err := launchLibraryGameRun(game, launcher)
	launchAttempt = outer
	return launchLibraryFailed(rec, err)
}

// gameLaunchPrepareAll is the list of one-launch writers a start runs before
// the emulator is spawned, in order: the RetroArch config the game is about to
// read, then the per-game switches. launchLibraryGameRun calls it, and a test
// that wants the real sequence calls it too rather than copying the list.
func gameLaunchPrepareAll(launcher string, game libraryGame) {
	shaderSpeedCancel()
	resumeConfigured := prepareSavestateResume(launcher, game.System)
	// The newest save state for a game with Load newest save state on
	// (gmeta_autoload.go), before the rotation below consumes its mark.
	prepareGameAutoLoad(launcher, game, resumeConfigured)
	// The previous auto save, and the in-game menu's save slots (savestate_resume.go).
	prepareGameMenuStates(launcher, game.Path)
	prepareRetroTransport(launcher, game.Path, game.System)
	// A multi-disc game's start disc, and its discs for the in-game menu (discpage.go).
	prepareDiscStart(launcher, game)
	// The in-game OSD is the emulator's, so its preset is written to the same
	// config just before the launch, beside the save-state switches.
	prepareOSDPreset(launcher)
	prepareRecordings(launcher)
	// Spatial audio in games: the DSP preset for this launch (spatial_games.go).
	prepareSpatialAudio(launcher)
	// The picture mode (sharp, smooth, scanlines…) for this launch (videofilter.go).
	if prepareVideoFilter(launcher, game.Path) {
		prepareShaderSpeedCheck(launcher, game.Path)
	}
	// No look: a PS2 or GameCube start still gets a command-port reading of its
	// own, for the frameskip its next launch may need (frameskip_auto.go).
	prepareFrameskipProbe(launcher, game)
	// A core started directly that never ran here gets the handheld's speed
	// settings for N64, Dreamcast and PSP (emuchoices.go).
	emuCoreChoiceSeedOptions(launcher, game)
	// Emulation settings for this launch: audio quality, latency, overlay,
	// rumble strength, arcade rotation, PAL (ratuning.go).
	prepareRATuning(launcher, game)
	// Per-game performance profile: governor and vsync for this launch.
	preparePerfProfile(launcher, game.Path)
	// The cheats switched on for this game in its options sheet (cheats.go).
	prepareCheats(launcher, game)
	// Buttons and turbo for this launch, and the in-game menu's cheat list (racontrols.go).
	prepareGameControls(launcher, game)
	// The one-launch settings of the features that register for it: shelves,
	// control layouts, Game Lab (gamelaunch_hooks.go).
	gameLaunchRunPrepares(launcher, game)
	// Save-state screenshots for the game switcher (gameswitcher.go).
	prepareGameSwitcher(launcher, game)
}

// launchLibraryGameRun is launchLibraryGame's launch; launchAttempt is its
// record. An answer that is not a failure — a gate holding the launch, a time
// limit, "one moment", a console this device does not run — is marked as a
// refusal (launchRefusal), which stays a toast.
func launchLibraryGameRun(game libraryGame, launcher string) error {
	rec := launchAttempt
	if uiModeLaunchHeld(game) { // Kid mode: kids' games only, ports and Android too (uimode_kids.go)
		return nil
	}
	// The Android row's games run through their game profile (AND-16).
	if game.System == androidLibrarySystem {
		return launchAndroidLibraryGame(game)
	}
	if game.System == html5LibrarySystem {
		return launchHTML5Game(game)
	}
	if game.System == portsLibrarySystem || game.System == oldBitsLibrarySystem {
		return launchPortLibraryGame(game) // PortMaster ports (LIB-9, ports_library.go)
	}
	if strings.TrimSpace(game.Path) == "" {
		return fmt.Errorf("no ROM selected")
	}
	// Any game gets the swap switched on before its working set needs it, not
	// only the boosted consoles: a 1 GB handheld benefits from swap for every
	// emulator. Only what is ready goes on here (memSwapLaunch): a swap file
	// still to be written would compete with the game for the card.
	if memSwapEnabled(appConfig) {
		go memSwapLaunch()
	}
	if !regularFile(game.Path) {
		// A game on a network drive says where it is (nas_download.go).
		if err := nasLaunchMissingError(game); err != nil {
			return launchRefusal(err)
		}
		return fmt.Errorf("ROM is missing: %s", filepath.Base(game.Path))
	}
	// A 3DS file whose Pocket Native build is on the card starts that build:
	// the game's code is already recompiled for this chip, which is the fast
	// route, and the port start gives it the handheld, the boost and the
	// return to the library (pocketnative.go). Before the ROM gates and the
	// emulator machinery, as a Ports row's own start bypasses them, and
	// before the advice this start would otherwise end in.
	if !IsWindows() && azaharIsSystem(game.System) {
		if build := pocketNativeBuildForRom(game.Path); build != "" {
			if problem := pocketNativeLaunchProblem(build); problem != "" {
				// The game folder is here but its program folder is missing:
				// offer to download the runtime instead of only saying "copy again".
				if !pocketNativeRuntimePresent() && IsOnline() {
					pocketNativeStartRuntimeDownload()
					return launchRefusal(errors.New("Downloading the Pocket Native runtime — when it finishes, reopen this game"))
				}
				return launchRefusal(errors.New(problem))
			}
			title := strings.TrimSuffix(filepath.Base(build), filepath.Ext(build))
			logInfo("pocketnative", "starting %s through its Pocket Native build %s", filepath.Base(game.Path), build)
			launchPortScript(title, build)
			return nil
		}
		// On a TrimUI with box64 registered, kick off the build for this dump
		// instead of leaving the player with a "not supported" message.
		if pocketNativeTrimui() {
			// 0.7.5's engine carries its own recompiler for this chip: run it
			// on this dump from Roms/3DS directly, without opening the app
			// (pocketnative_engine.go). It starts the game when the build ends.
			app := pocketNativeAppLauncher(pocketNativePortRoots())
			if root := pocketNativeEngineRootIn(pocketNativePortRoots()); root != "" {
				// The recompiler in the app's engine builds the dump directly.
				// A copy missing parts (an unfinished update or unpack) falls
				// back to the app itself, which can repair its tools; with no
				// app, the build is still tried and names the missing file.
				if pocketNativeEngineBuildReady(root) == nil || app == "" {
					if started := pocketNativeStartEngineBuild(game.Path, root); started {
						logInfo("pocketnative", "building %s with the headless recompiler in %s", filepath.Base(game.Path), root)
						return launchRefusal(errors.New("Building " + filepath.Base(game.Path) + " for the handheld from " + filepath.Dir(game.Path) + " — it will start when the build finishes"))
					}
					return nil
				}
			}
			// No usable recompiler on the card: open the 0.7.5 app, when there is one.
			if app != "" {
				logInfo("pocketnative", "opening %s to add %s", app, filepath.Base(game.Path))
				launchPortScript(pocketNativeAppName, app)
				return nil
			}
			// No 0.7.5 app on the card yet: nothing installed, or an older
			// install left its folders behind. Fetch the handheld zip; it
			// unpacks over what is there and moves old games into the new
			// folders. The PC kit needs Box64 here and used to loop instead.
			if IsOnline() {
				pocketNativeStartRuntimeDownload()
				return launchRefusal(errors.New("Downloading the Pocket Native 0.7.5 app — when it finishes, press Play again or open the Pocket Native row in Ports"))
			}
			if !pocketNativeRuntimePresent() {
				return launchRefusal(errors.New("Pocket Native is missing and there is no internet connection"))
			}
			// Offline with an older runtime: the PC kit on the card can still
			// run the build here when Box64 is ready.
			if kitDir := pocketNativeKitDir(); kitDir != "" {
				buildDir := pocketNativeKitBuildDir(kitDir)
				if err := pocketNativeKitBuildReady(buildDir); err == nil {
					pocketNativePendingStartRom = game.Path
					pocketNativeStartBuild([]string{game.Path})
					return launchRefusal(errors.New("Building this 3DS game for the handheld now — it will start when the build finishes → " + pocketNativeAppName))
				} else {
					msg := pocketNativeShortError(err)
					if !strings.Contains(strings.ToLower(msg), "kit") {
						// box64 or binfmt missing: don't re-download the kit
						// Auto-download the Windows app runtime (Box64 + Wine) on ARM Linux.
						if pocketNativeIsARMLinux() && windowsRuntimeInstallable() && strings.Contains(strings.ToLower(msg), "box64") {
							go func() {
								ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
								defer cancel()
								if err := installWindowsRuntimeCore(ctx, nil, false, func(line string) {
									setWindowsRuntimeStatus(line, "", true)
								}); err != nil {
									ShowToast("Box64 download failed: "+err.Error(), ToastKindError)
									return
								}
								_ = pocketNativeRegisterBox64Binfmt()
								ShowToast("Box64 ready — reopen the game to build", ToastKindSuccess)
							}()
							return launchRefusal(errors.New("Downloading Box64 + Wine runtime now — reopen the game when it finishes"))
						}
						return launchRefusal(errors.New(msg + " — install Box64 via Windows Apps → Setup, or PortMaster, then reopen this game"))
					}
				}
			}
		}
	}
	// A check that may hold the launch with a card of its own, such as Game
	// Ready (gamelaunch_hooks.go). launcher may still be "" here.
	if held, err := gameLaunchRunGates(game, launcher); held || err != nil {
		return launchRefusal(err)
	}
	if strings.TrimSpace(launcher) == "" {
		// The Xbox, the Xbox 360 and the other consoles only a desktop runs
		// have a specific, actionable answer: what to install, or why this
		// device cannot run them (emuLibraryLauncherHint).
		if hint := emuLibraryLauncherHint(game.System); hint != "" {
			return launchRefusal(errors.New(hint))
		}
		// A NextUI folder whose TAG has no pak says which pak (nextui.go).
		if hint := nextuiMissingPakHint(game.Path); hint != "" {
			return launchRefusal(errors.New(hint))
		}
		// Which names were looked for, and where, so a report says why. The
		// card's own folder names (WS, CPS2) come first, as on the card; the
		// collection names ("nintendo - game boy") are no folder anyone makes.
		var names []string
		named := map[string]bool{}
		for _, f := range gameLauncherFolders(game.System) {
			if !strings.Contains(f, " ") {
				names = append(names, strings.ToUpper(f))
				named[normaliseLauncherName(f)] = true
			}
		}
		sort.SliceStable(names, func(i, j int) bool { return len(names[i]) < len(names[j]) })
		for _, n := range gameLauncherCandidates(game.System) {
			if !named[n] {
				names = append(names, n)
			}
		}
		where, what := "", "emulator"
		if IsTrimuiDevice() {
			where, what = " (emulator folders in "+strings.Join(deviceEmuRoots, ", ")+")", "emulator folder"
		}
		logWarn("library", "no launcher for %s: no usable emulator named any of %s%s", game.System, strings.Join(names, ", "), where)
		if len(names) > 3 {
			names = names[:3]
		}
		return fmt.Errorf("no launcher for %s — no %s named %s", game.System, what, strings.Join(names, ", "))
	}
	if !regularFile(launcher) {
		return fmt.Errorf("launcher is missing: %s", filepath.Base(launcher))
	}
	// A core started directly needs the RetroArch beside it, built for the
	// same chip (emuchoices.go).
	if err := emuCoreLaunchCheck(launcher); err != nil {
		return err
	}
	// A start in the Dolphin core without its system files, or in a core
	// from before its dual-core freeze fix, fetches what it lacks first and
	// runs again from the main loop (dolphin.go).
	if deferred, err := dolphinPrepareLibraryLaunch(game, launcher); err != nil || deferred {
		return err
	}
	// A start in the ARMSX2 core without a core that loads here, its
	// resources folder or a BIOS where it reads one gets them first and runs
	// again from the main loop (ps2.go).
	if deferred, err := ps2PrepareLibraryLaunch(game, launcher); err != nil || deferred {
		return err
	}
	// A start in Dolphin Rt:Core (the Knulli Scarab standalone build) whose kit
	// is missing or incomplete sets it up again first and runs again from the
	// main loop (dolphinrt.go).
	if deferred, err := dolphinRTPrepareLibraryLaunch(game, launcher); err != nil || deferred {
		return err
	}
	// The emulator the loader picks names a core file that is not on the card,
	// and another emulator the same folder lists has one that is there: start
	// that one rather than dying in RetroArch's own menu (emucore_target.go).
	// The record names the swap, so the card and the report say why the game did
	// not run the emulator the loader chose. It is resolved before the glibc
	// plan, so the plan wraps the emulator that really starts.
	launcher = launchCoreFallback(game, launcher)
	// A CrossMix stub names no emulator itself: follow the card's loader to the
	// script it will run (gamediag_loader.go), so the one-launch prep and the
	// glibc plan are for the RetroArch this launch really starts. The stub stays
	// the program JukaHub runs, as the firmware runs it.
	prepLauncher := gameLaunchPrepLauncher(launcher, game.Path)
	// A core that needs a newer glibc than the firmware's starts RetroArch on
	// JukaHub's private one (ra_glibc.go); when that is not installed yet, it is
	// fetched first and the launch runs again from the main loop.
	ragPlan, ragDeferred := raGlibcPrepareLibraryLaunch(game, prepLauncher)
	if ragDeferred {
		return nil
	}
	// The game's saves come down from Google Drive / RomM first: off this
	// (render) thread, and the launch runs again once they are here
	// (savesync_auto.go). Its only error is "one moment".
	if deferred, err := saveSyncDeferLaunch(game, launcher); err != nil || deferred {
		return launchRefusal(err)
	}
	// xemu without the Xbox firmware opens a window that cannot boot the
	// disc: what it lacks is said here instead, and files the setup found
	// but never applied are written into xemu.toml first.
	if err := emuStandaloneLaunchCheck(launcher); err != nil {
		return err
	}
	if parentalActiveProfile != "" {
		if parentalTimeRemaining(parentalActiveProfile) <= 0 {
			return launchRefusal(errors.New("daily time limit reached for this profile"))
		}
	}
	if err := playtimeAllowGameLaunch(game.Title); err != nil {
		return err
	}
	// An Xbox game gets the handheld to itself: JukaHub quits for it and
	// launch.sh starts JukaHub again when the game ends (hakux_handoff.go).
	// So does a PSP game whose picture needs the panel alone
	// (ppsspp_picture.go).
	if hakuxHandoffLaunch(game, launcher) {
		return nil
	}
	// Faster game starts (faststart.go): the RetroArch settings below are
	// written as they come and synced once, just before the game starts
	// (racfgscope.go), and the card reads ahead for the game's first seconds.
	defer fastStartPrepare(game, prepLauncher)()
	// DraStic, Flycast and Mednafen save a state as they quit only when their
	// own option is on; turn it on for this launch and put it back after the
	// game (standalonesave.go).
	prepareStandaloneSaveOnExit(prepLauncher, nil)
	// A RetroArch launcher gets the two cfg switches that make the next boot
	// continue from the auto state, plus the folder its own record toggle
	// writes captures to, so the Recordings screen can list them. Standalone
	// emulators are left alone.
	gameLaunchPrepareAll(prepLauncher, game)
	// RetroArch's log for this launch, read if the game quits at once (gamediag.go).
	diag := prepareGameDiag(game, launcher)
	// Which core build the game is about to run, where it came from and the
	// GPU library it links, for the device log (corebuilds_probation.go).
	if retroArchLauncher(prepLauncher) {
		go coreLaunchNote(prepLauncher, game.System)
	}
	// Per-game options are read here, at launch time, so an edit made in the
	// options sheet applies to the very next start without a rescan.
	options := gameOptionsFor(game.Path)
	// Per-game environment variables, validated in the options sheet.
	gameEnv, _ := parseGameEnv(options.Env)
	// With two or more players in Local play, a RetroArch launch gets their
	// controller order as a one-launch --appendconfig (hotseat.go).
	extra := hotseatLaunchArgs(launcher, parseGameArgs(options.Args))
	if len(extra) > 0 && !hotseatLauncherForwards(launcher) {
		// The stock and CrossMix scripts pass "$*", which joins the ROM path and
		// every option into one argument: an option there makes RetroArch look
		// for a ROM that does not exist. A script reading only "$1" ignores them
		// anyway, so they are dropped rather than passed.
		logWarn("library", "%s does not forward options; ignoring %q", filepath.Base(launcher), extra)
		extra = nil
	}
	// A game on a handheld's card in this computer plays with the card's
	// saves and BIOS files (libportable.go).
	extra = portableCardLaunchArgs(launcher, game, extra)
	// A firmware script gets the game the way MainUI passes it,
	// Emus/<system>/../../Roms/...: CrossMix's RetroArch launchers read their
	// folders from it (gamelaunch_firmware.go).
	// RetroArch cannot extract archives whose entry names are not ASCII. The
	// helper extracts only those ZIPs, records the cleanup on the launch
	// record, and always returns a path we can hand to the emulator.
	romArg, romCleanup := romArgForLaunch(game.Path, game.System, rec)
	abortROM := func() {
		romCleanup()
		if rec != nil {
			rec.ROMCleanup = nil
		}
	}
	// The program and its arguments: the ROM path in MainUI's form, as one
	// argument, then the interpreter the script's "#!" line names.
	name, args := gameLaunchArgv(launcher, romArg, game, extra)
	cmd, err := gameLaunchExec(launcher, name, args)
	if err != nil {
		if rec != nil {
			rec.Program, rec.Args = name, append([]string{name}, args...)
		}
		abortROM()
		return err
	}
	ppssppPrepareManagedLaunch(launcher, cmd)
	// JukaHub's PPSSPP build can save the game for a power off, and the next
	// start begins from that state (ppsspp_resume.go).
	ppssppPrepareResumeLaunch(launcher, game.Path, cmd)
	// The official PICO-8: its home folder and environment (pico8native.go).
	pico8NativePrepareLaunch(launcher, cmd)
	// A Godot game's engine version, and the port's, into the log (godot.go).
	godotLaunchNote(launcher, game.Path)
	// A NextUI pak gets NextUI's environment and resume flag (nextui.go).
	nextuiPrepareLaunch(launcher, game.Path, cmd)
	cmd.Dir = filepath.Dir(launcher)
	if ext := strings.ToLower(filepath.Ext(launcher)); (ext == ".dll" || ext == ".so") && name != "" {
		// A core starts the RetroArch that owns it: run from its folder.
		cmd.Dir = filepath.Dir(name)
	}
	// Video over games: the launch's sound plan (built in the next line, from
	// the child's environment) keeps the shared mix ready for a video when
	// this launch gets a hook that draws one (videopip.go).
	ingameHUDArmVideoOverGame(launcher, game.System)
	defer ingameHUDDisarmVideoOverGame()
	// Own process group: a stock launch.sh that starts RetroArch and returns
	// must not hand the framebuffer back while the game is still drawing.
	screenChildGroupConfigure(cmd)
	// A handheld core started directly: HOME at RetroArch's folder, as the
	// firmware's scripts start it (emuchoices.go). After the line above, which
	// gives the child the firmware's environment.
	emuCoreChoicePrepareLaunch(launcher, cmd)
	// A J2ME game's core runs `java` by name: Java's bin folder first on
	// RetroArch's PATH (j2me.go).
	if err := j2mePrepareLaunch(launcher, cmd); err != nil {
		rec.noteCommand(cmd)
		abortROM()
		return err
	}
	// In-game indicators: the hook library and its file, with the child's
	// environment settled (ingamehud.go).
	ingameHUDPrepareLaunch(launcher, game.System, cmd)
	// The Smart Pro's EGL omits core GLES symbols from eglGetProcAddress.
	// Dolphin's RetroArch launch gets the small fallback library, whether the
	// core is started directly or through a firmware launcher script (the
	// loader the script hands over to is read from its stub).
	eglLauncher := launcher
	if script := firmwareLoaderInspect(launcher, game.Path); script != "" {
		eglLauncher = script
	}
	if err := dolphinEGLPrepareLaunch(eglLauncher, game.System, cmd); err != nil {
		if rec != nil {
			rec.noteCommand(cmd)
		}
		abortROM()
		return err
	}
	// Last before the start: the game in a mount namespace of its own whose
	// RetroArch runs on JukaHub's C library, when the plan above said so.
	onRuntime := raGlibcApply(cmd, ragPlan)
	if onRuntime && rec != nil {
		rec.Glibc = "JukaHub's glibc " + privateGlibcVersion + ", in a mount namespace of its own (" + ragPlan.why + ")"
	}
	// JukaHub's Vulkan loader and the firmware's PowerVR driver, for a direct
	// PS2 core start that runs on that C library (ps2_vulkan_env.go): only the
	// environment changes, which the step above leaves alone. Which loader the
	// start got goes on the card and into its report.
	if note := ps2VulkanPrepareLaunch(launcher, cmd, onRuntime); note != "" && rec != nil {
		rec.Notes = append(rec.Notes, note)
	}
	// The child's PWD names the folder it starts in, not JukaHub's: a firmware
	// launch script that builds a path from "$PWD" otherwise looks in
	// JukaHub's own folder (childenv.go, JH-XXJVHM). Last, after every step
	// that rewrites the environment.
	if cmd.Env == nil {
		cmd.Env = screenChildEnv(os.Environ())
	}
	cmd.Env = childEnvWithPWD(cmd.Env, cmd.Dir)
	// Keep a launcher's own output for a crash that happens after the short
	// diagnosis window too: the saved crash report reads it at exit.
	diag.captureAny = true
	// The script's own output, for the card when the game stops at once.
	output := diag.captureLauncherOutput(cmd)
	// The launch as it runs, for the card's bug report if it fails: the
	// command as it is now, the logs it writes (launchreport.go).
	diag.rec = rec
	if rec != nil {
		rec.RALog = diag.logPath
		rec.OutPath = diag.outPath
		rec.noteCommand(cmd)
	}
	// An Xbox game gets the whole handheld: cores, GPU, JukaHub's memory and
	// the CPU first (xboxboost.go). Before the power profile, which it sets.
	boost := xboxBoostBegin(xboxBoostKindForGame(game), game.Path, game.Title, game.System)
	restoreProfile := beginLaunchPowerProfile(appConfig, game.Path)
	// Per-game environment variables are merged last, so they override anything a
	// prepare step set for the same name.
	if len(gameEnv) > 0 {
		if cmd.Env == nil {
			cmd.Env = screenChildEnv(os.Environ())
		}
		cmd.Env = mergeGameProfileEnv(cmd.Env, gameEnv)
	}
	// The emulator's logo and the game's name stay on the panel while the
	// child takes the screen, so the hand-over reads as a start and not as
	// JukaHub freezing on its last menu frame (launchsplash.go).
	launchSplashBeforeChild(launchSplashForLibraryGame(game, launcher, prepLauncher))
	if err := screenChildStart(cmd); err != nil {
		output.started(false)
		restoreProfile()
		boost.end()
		abortROM()
		return err
	}
	noteGameChildStarted(cmd)
	rec.noteStarted(cmd, diag.memFreeMB())
	boost.started(cmd.Process.Pid)
	gameLaunchRunStarted(game, launcher, cmd)
	// A NextUI pak's minarch owns the power key while it plays (nextui.go).
	nextuiPakStarted(launcher, cmd)
	output.started(true)
	// A line in JukaHub's log for the start and one for the end, and the stops
	// JukaHub sends told apart from the game ending by itself
	// (gamelaunch_watch.go).
	launchedAt := time.Now()
	gameLaunchWatchStart(cmd)
	gameLaunchLogStart(game, cmd, diag.memFreeMB())
	if !IsWindows() && launcherShellScript(launcher) {
		// What a launch script that "cannot find RetroArch" was given: the
		// evidence the next report needs.
		home, _ := childEnvLookup(cmd.Env, "HOME")
		path, _ := childEnvLookup(cmd.Env, "PATH")
		libs, _ := childEnvLookup(cmd.Env, "LD_LIBRARY_PATH")
		// The sound routes JukaHub adds (spatial audio, a Bluetooth headset)
		// too: a standalone emulator with its own libasound may not open them.
		audioDev, _ := childEnvLookup(cmd.Env, "AUDIODEV")
		alsaConf, _ := childEnvLookup(cmd.Env, "ALSA_CONFIG_PATH")
		logInfo("library", "launch script environment: HOME=%q PATH=%q LD_LIBRARY_PATH=%q AUDIODEV=%q ALSA_CONFIG_PATH=%q", home, path, libs, audioDev, alsaConf)
	}
	// The time-lapse covers exactly this child's life: it starts when the game
	// does and is assembled when the game exits. A machine with no readable
	// framebuffer returns nil here and the launch is unchanged.
	recorder := startTimelapse(appConfig, game.Title)
	if options.MaxFreqKHz > 0 {
		logInfo("library", "%s starts under its own CPU limit: %s", game.Title, formatGameCeiling(options.MaxFreqKHz))
	}
	go func() {
		waitErr := cmd.Wait()
		screenChildReaped(cmd)
		output.stopped()
		stopped := gameLaunchWatchEnd(cmd)
		diag.noteEnd(time.Now(), stopped)
		gameLaunchLogEnd(game, waitErr, time.Since(launchedAt), stopped)
		// A clean exit means the player is done with this game; a failed wait or
		// a stop is exactly the crash/power-loss case resume-anywhere is for.
		if waitErr == nil && !stopped {
			resumeAnywhereClear()
		}
		if parentalActiveProfile != "" {
			parentalRecordUsage(parentalActiveProfile, time.Since(launchedAt))
		}
		restoreProfile()
		boost.end()
		recorder.Stop()
		// The game and its process group are gone: its saves go up to Google
		// Drive / RomM in the background (savesync_auto.go).
		saveSyncAfterExit(game.Path, game.System)
		gameLaunchRunExited(game, launcher, time.Since(launchedAt), waitErr)
		// A game that quit within seconds is diagnosed: what is missing, where
		// it goes (gamediag.go).
		diag.exited(waitErr)
		// A crash after the quick-diagnosis window still leaves a durable
		// report, with the launcher's last lines and how the process ended.
		emulatorCrashSave(diag, waitErr)
		abortROM()
		// A crash or failed start checks the emulator that ran it for an
		// update, or reinstalls it when it is broken (emurepair.go).
		emulatorRecoverAfterGame(diag, waitErr)
		// The game's own CPU limit, said where it can be read: the main loop
		// presents nothing from the moment the child starts (gamesuspend.go),
		// so a toast raised at launch expired unseen under the game. This one
		// is raised once the screen is JukaHub's again.
		if options.MaxFreqKHz > 0 {
			ShowToast(gameCeilingToast(game, options.MaxFreqKHz), ToastKindInfo)
		}
		// minarch powered off in the game: JukaHub powers off, as NextUI's
		// own loop would (nextui.go).
		nextuiPakExited(cmd)
	}()
	// Two or more Local play seats make this a local multiplayer session.
	if len(hotseat.players) >= 2 {
		trophyEvent(tkLocalPlay)
	}
	// Before the recents learn about it: a game that is not there yet is
	// starting for the first time, which is a milestone (gmeta_store.go).
	gmetaNoteLaunch(game)
	// Resume-anywhere: remember this game for crash/power-loss recovery.
	resumeAnywhereSave(ResumeAnywhereMarker{GamePath: game.Path, System: game.System, Title: game.Title,
		StatePath: resumeAnywhereResumeStatePath(game.Path), CrashSafe: true})
	// Per-game performance profile: apply/log (governor/vsync handled by launcher env where supported).
	if p, ok := perfProfileFor(game.Path); ok {
		logInfo("perf", "applying profile for %s: governor=%s vsync=%v", game.Title, p.Governor, p.VSync)
	}
	recordGameLaunch(game)
	return nil
}

// ── Recents ──────────────────────────────────────────────────────────────

const maxRecentGames = 12

// recentGame is one entry of game-recents.json.
type recentGame struct {
	Path     string    `json:"path"`
	System   string    `json:"system"`
	Title    string    `json:"title"`
	PlayedAt time.Time `json:"played_at"`
	Hidden   bool      `json:"-"`
}

var (
	gameRecentsMu     sync.Mutex
	gameRecents       []recentGame
	gameRecentsLoaded bool
	// Indirection for tests: the data directory is not available in a unit
	// test, and the clock has to be pinned to compare ordering.
	gameRecentsFile = defaultGameRecentsFile
	gameClock       = time.Now
)

func defaultGameRecentsFile() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "game-recents.json")
}

// loadGameRecentsFile reads the recents list. A missing file is an empty list;
// an unreadable one is logged and replaced on the next launch. The atomic save
// leaves a .bak, so a damaged list comes back from it instead of starting over.
func loadGameRecentsFile(path string) []recentGame {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	var items []recentGame
	if _, err := readJSONWithBackup(path, &items); err != nil {
		if !os.IsNotExist(err) {
			logWarn("library", "ignoring %s: %v", path, err)
		}
		return nil
	}
	clean := items[:0]
	for _, it := range items {
		if strings.TrimSpace(it.Path) == "" {
			continue
		}
		clean = append(clean, it)
	}
	return clean
}

// saveGameRecentsFile writes through AtomicWrite: temp file, fsync, rename and
// a .bak of the previous list, so a power loss leaves the previous recents
// rather than half a document.
func saveGameRecentsFile(path string, items []recentGame) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	data, err := marshalStoreJSON(items)
	if err != nil {
		return err
	}
	// Through the same writer as the launch's own save, so an older
	// background write can never land after this one (asyncwrite.go).
	return atomicWriteLatest(path, data, true, nil)
}

// recentGames returns the recents list, loading it once.
func recentGames() []recentGame {
	gameRecentsMu.Lock()
	defer gameRecentsMu.Unlock()
	if !gameRecentsLoaded {
		gameRecents = loadGameRecentsFile(gameRecentsFile())
		gameRecentsLoaded = true
	}
	return append([]recentGame(nil), gameRecents...)
}

// recordGameLaunch puts a game at the top of the recents list, removes the
// older duplicate and caps the list, then persists it.
func recordGameLaunch(game libraryGame) []recentGame {
	// Every ROM launch that started ends here (launchLibraryGame, netplayLaunch).
	trophyEvent(tkGameLaunch)
	trophyEventDistinct(tkGameTitles, game.Title)
	trophyEventDistinct(tkGameSystems, game.System)
	recent := recordGameRecent(game)
	if !incognitoOn(appConfig) && appConfig != nil && playtime.loaded && len(recent) > 0 && game.System != html5LibrarySystem {
		gameHistoryLaunch(game, recent[0].PlayedAt)
	}
	return recent
}

// recordGameRecent is recordGameLaunch without the trophy events: an Android
// game's launch is counted where every game profile's is
// (startGameProfileCommand), so its library launch only joins the recents.
func recordGameRecent(game libraryGame) []recentGame {
	if incognitoOn(appConfig) {
		gameRecentsMu.Lock()
		if !gameRecentsLoaded {
			gameRecents = loadGameRecentsFile(gameRecentsFile())
			gameRecentsLoaded = true
		}
		out := append([]recentGame{}, gameRecents...)
		gameRecentsMu.Unlock()
		return out
	}
	gameRecentsMu.Lock()
	if !gameRecentsLoaded {
		gameRecents = loadGameRecentsFile(gameRecentsFile())
		gameRecentsLoaded = true
	}
	entry := recentGame{
		Path:     game.Path,
		System:   game.System,
		Title:    game.Title,
		PlayedAt: gameClock(),
	}
	next := make([]recentGame, 0, maxRecentGames)
	next = append(next, entry)
	for _, it := range gameRecents {
		if it.Path == entry.Path {
			continue
		}
		next = append(next, it)
		if len(next) == maxRecentGames {
			break
		}
	}
	gameRecents = next
	// A launch is on the UI thread: the list is written by a goroutine
	// (asyncwrite.go), newest save wins.
	if path := gameRecentsFile(); strings.TrimSpace(path) != "" {
		if data, err := marshalStoreJSON(next); err != nil {
			logWarn("library", "cannot save recents: %v", err)
		} else {
			_ = atomicWriteLatest(path, data, false, func(err error) {
				logWarn("library", "cannot save recents: %v", err)
			})
		}
	}
	gameRecentsMu.Unlock()
	homeConsoleRecordGame(game.Path)
	return append([]recentGame(nil), next...)
}
