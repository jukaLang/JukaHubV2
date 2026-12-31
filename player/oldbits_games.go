package main

// oldbits_games.go — the games OldBits Hub installs, listed in JukaHub's
// OldBits console with their own names instead of only the Hub.
//
// The Hub keeps its games in a folder named "oldbits" next to the ports folder
// and installs each one into "<oldbits>/<dir>/<binary>" (OldBits' catalogue
// states "install": {"dir", "binary", "launcher_name"} for every game). Games →
// OldBits lists each installed game as a row over its own folder, with its own
// title and cover, and a press on one opens OldBits Hub: the Hub starts the
// game the official way, from its own menu, and nothing of the game is run from
// JukaHub (Juka, 2026-12-04: "we should not launch ports directly but rather
// run through OldBits Hub officially... so for OldBits games just launch
// OldBits directly").
//
// An earlier version wrote a launcher script per game into the ports folder's
// "OldBits" subfolder and started that; oldBitsRemoveLaunchers takes those
// scripts off the card, and only their readers stay, for a card that still
// holds one.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// oldBitsLauncherPrefix names a game's launcher script in the library.
	oldBitsLauncherPrefix = "OldBits - "
	// oldBitsLauncherFolder is the ports subfolder the launchers live in.
	oldBitsLauncherFolder = "OldBits"
	// oldBitsFolderName is the folder the Hub creates for its games.
	oldBitsFolderName = "oldbits"
	// oldBitsLauncherDirMark records the game folder in a launcher script, so
	// a game that is removed takes its launcher with it.
	oldBitsLauncherDirMark = "# OldBits game folder: "
	// oldBitsCoverBaseURL is where the catalogue's posters live. The .jpg
	// beside each .webp is the same picture in a codec the card can draw.
	oldBitsCoverBaseURL = "https://oldbits.net/media/covers"
	// oldBitsSiteBaseURL is the site the catalogue snapshot's own cover paths
	// are relative to ("/media/covers/…").
	oldBitsSiteBaseURL = "https://oldbits.net"
)

// oldBitsInstalledGame is one game the Hub installed.
type oldBitsInstalledGame struct {
	Title string // what Games shows: "Ninja Gaiden Black"
	Dir   string // <oldbits>/<dir>
	Exe   string // <dir>/<binary>
}

// oldBitsManifest is the oldbits.json the Hub writes into every game folder.
// It names the real program (a dubbed RE4 uses the shared "re4" binary) and
// the disc file the game reads when it starts.
type oldBitsManifest struct {
	ID       string `json:"id"`
	Binary   string `json:"binary"`
	WithDisc bool   `json:"with_disc"`
	DiscFile string `json:"disc_file"`
	DiscSize int64  `json:"disc_size"`
}

// oldBitsGameManifest reads a game's oldbits.json, or reports that it is not
// there (a folder still copying, or one not installed by the Hub).
func oldBitsGameManifest(dir string) (oldBitsManifest, bool) {
	raw, err := os.ReadFile(filepath.Join(dir, "oldbits.json"))
	if err != nil {
		return oldBitsManifest{}, false
	}
	var m oldBitsManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return oldBitsManifest{}, false
	}
	return m, true
}

// oldBitsHubRecordedGamesRoot is the games folder the Hub itself last used,
// read from its data folder: data/games_root.txt, then the "games=" line its
// launcher writes to data/launcher.log. The Hub lets a card keep its games
// away from the default <card>/Roms/oldbits (for example <card>/oldbits, as
// the launcher log on such a card says); JukaHub follows that folder so the
// console lists those games and picks the Hub copy they belong to.
func oldBitsHubRecordedGamesRoot(hub string) string {
	if hub == "" {
		return ""
	}
	data := filepath.Join(hub, "data")
	clean := func(line string) string {
		p := strings.TrimSpace(line)
		if p == "" || p == "." || p == ".." {
			return ""
		}
		p = filepath.Clean(p)
		if !dirExists(p) {
			return ""
		}
		return p
	}
	if raw, err := os.ReadFile(filepath.Join(data, "games_root.txt")); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if p := clean(line); p != "" {
				return p
			}
		}
	}
	raw, err := os.ReadFile(filepath.Join(data, "launcher.log"))
	if err != nil {
		return ""
	}
	root := ""
	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "games="); ok {
			if p := clean(v); p != "" {
				root = p
			}
		}
	}
	return root
}

// oldBitsGamesRoots is where the Hub keeps its games: the folder the installed
// Hub records, an "oldbits" folder next to a ports folder (ports_library.go's
// portRoots), and the card's root.
func oldBitsGamesRoots() []string {
	seen := map[string]bool{}
	var roots []string
	add := func(p string) {
		p = filepath.Clean(p)
		if p == "" || p == "." || seen[p] || !dirExists(p) {
			return
		}
		seen[p] = true
		roots = append(roots, p)
	}
	if hub := oldBitsHubProgramDir(oldBitsPortScript()); hub != "" {
		add(oldBitsHubRecordedGamesRoot(hub))
	}
	for _, root := range portRoots(portMasterSDRoot) {
		add(filepath.Join(filepath.Dir(root), oldBitsFolderName))
	}
	add(filepath.Join(portMasterSDRoot, oldBitsFolderName))
	return roots
}

// oldBitsScanInstalled lists the installed games, sorted by title.
func oldBitsScanInstalled() []oldBitsInstalledGame {
	var games []oldBitsInstalledGame
	seen := map[string]bool{}
	catalogTitles := oldBitsCatalogTitles()
	for _, root := range oldBitsGamesRoots() {
		items, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, item := range items {
			if !item.IsDir() || strings.HasPrefix(item.Name(), ".") {
				continue
			}
			dir := filepath.Join(root, item.Name())
			exe := oldBitsGameExe(dir)
			if exe == "" {
				continue // not a finished install (or files still copying)
			}
			if oldBitsIsIntroHelper(dir, exe) {
				continue // the Hub's intro player, not a game
			}
			// The Hub's catalogue names the game (its folder is a short id: "gh"
			// is "Guitar Hero"), so Games reads the catalogue's name rather
			// than one made from the folder or a launcher's .sh file.
			title := oldBitsGameTitle(item.Name())
			if name, ok := catalogTitles[strings.ToLower(item.Name())]; ok {
				title = name
			}
			if seen[strings.ToLower(title)] {
				continue
			}
			seen[strings.ToLower(title)] = true
			games = append(games, oldBitsInstalledGame{Title: title, Dir: dir, Exe: exe})
		}
	}
	sort.Slice(games, func(i, j int) bool {
		return strings.ToLower(games[i].Title) < strings.ToLower(games[j].Title)
	})
	return games
}

// oldBitsGameExe finds the program to start in a game's folder: the binary
// named like the folder, else the folder's only ELF executable, else a start
// script.
func oldBitsGameExe(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	// The Hub runs the "binary" its manifest names, which is not always the
	// folder's name: the dubbed RE4 folder runs the shared re4 program.
	if m, ok := oldBitsGameManifest(dir); ok {
		if name := filepath.Base(strings.TrimSpace(m.Binary)); name != "" && name != "." && name != ".." {
			p := filepath.Join(dir, name)
			if regularFile(p) {
				return p
			}
		}
	}
	base := filepath.Base(dir)
	var elf, scripts []string
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if !regularFile(p) {
			continue
		}
		switch strings.ToLower(filepath.Ext(e.Name())) {
		case ".so", ".json", ".txt", ".md", ".png", ".jpg", ".jpeg", ".webp", ".cfg", ".ini",
			".log", ".db", ".zip", ".tar", ".gz", ".obd", ".pak":
			continue
		case ".sh":
			scripts = append(scripts, p)
			continue
		}
		if oldBitsIsELF(p) {
			elf = append(elf, p)
		}
	}
	for _, p := range elf {
		if strings.EqualFold(filepath.Base(p), base) {
			return p
		}
	}
	if len(elf) == 1 {
		return elf[0]
	}
	for _, p := range scripts {
		switch strings.ToLower(strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))) {
		case "start", "run", "launch", strings.ToLower(base):
			return p
		}
	}
	if len(elf) > 1 {
		// Several programs: the one that sorts first is the game's own, the
		// others are helpers shipped beside it.
		sort.Strings(elf)
		return elf[0]
	}
	return ""
}

// oldBitsIsELF reports whether path starts with the ELF magic, the one sure
// sign of a program worth starting (a README or a config is not).
func oldBitsIsELF(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 4)
	n, _ := f.Read(head)
	return n == 4 && head[0] == 0x7f && head[1] == 'E' && head[2] == 'L' && head[3] == 'F'
}

// oldBitsSplitCamel inserts a space at a camelCase boundary: a capital that
// follows a lower-case letter or a digit, and the last capital of a run that
// is followed by a lower-case letter ("HTTPRequest" → "HTTP Request"). An
// all-caps run with no following lower-case letter stays together.
func oldBitsSplitCamel(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		if i > 0 && r >= 'A' && r <= 'Z' {
			prev := runes[i-1]
			lowerPrev := prev >= 'a' && prev <= 'z'
			digitPrev := prev >= '0' && prev <= '9'
			if lowerPrev || digitPrev {
				b.WriteRune(' ')
			} else if i+1 < len(runes) {
				next := runes[i+1]
				if prev >= 'A' && prev <= 'Z' && next >= 'a' && next <= 'z' {
					b.WriteRune(' ')
				}
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

// oldBitsGameTitle turns a game's folder name into the name Games shows:
// "ninja_gaiden_black" → "Ninja Gaiden Black", and a camelCase folder such
// as "NinjaGaidenBlack" is split the same way, so a game's tile reads as a
// name rather than one run-together word.
func oldBitsGameTitle(dir string) string {
	name := strings.TrimSpace(dir)
	replacer := strings.NewReplacer("_", " ", "-", " ", ".", " ")
	name = strings.Join(strings.Fields(replacer.Replace(name)), " ")
	if name == "" {
		return dir
	}
	// Split camelCase boundaries ("NinjaGaiden" → "Ninja Gaiden") so a
	// folder named without separators still becomes a readable title. An
	// all-caps run such as "GTA3" stays one word.
	var split []string
	for _, w := range strings.Fields(name) {
		split = append(split, strings.Fields(oldBitsSplitCamel(w))...)
	}
	name = strings.Join(split, " ")
	words := strings.Split(name, " ")
	for i, w := range words {
		if w == strings.ToUpper(w) && len(w) > 1 {
			continue // an acronym or a number stays as written
		}
		r := []rune(strings.ToLower(w))
		if len(r) > 0 && r[0] >= 'a' && r[0] <= 'z' {
			r[0] -= 'a' - 'A'
		}
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}

// oldBitsIsIntroHelper reports whether an entry in the games folder is the Hub's
// intro player rather than a game. The Hub copies its intro videos and the
// "lbintro" player into "<games>/intro" beside the games; the player has the
// ELF shape a game's program has, so the scan listed it as a game ("Intro"),
// and starting it only played one of the videos.
func oldBitsIsIntroHelper(dir, exe string) bool {
	name := strings.ToLower(strings.TrimSpace(filepath.Base(dir)))
	if strings.TrimSuffix(name, ".sh") == "intro" {
		return true
	}
	return strings.EqualFold(filepath.Base(exe), "lbintro")
}

// oldBitsCatalogEntry is one game of the Hub's catalogue snapshot
// (assets/catalog_snapshot.json): the folder it is installed in, the name its
// own menu shows ("install": {"dir", "binary", "launcher_name"}), and the
// poster path its own menu downloads ("cover").
type oldBitsCatalogEntry struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Cover   string `json:"cover"`
	Install struct {
		Dir          string `json:"dir"`
		LauncherName string `json:"launcher_name"`
	} `json:"install"`
}

// oldBitsCatalogSnapshot is the catalogue the installed Hub keeps in its assets
// folder.
type oldBitsCatalogSnapshot struct {
	Games []oldBitsCatalogEntry `json:"games"`
}

// oldBitsCatalogCache keeps the names and cover URLs read from the catalogue
// snapshot with the file's identity, so every scan of the games folder does
// not parse it.
var oldBitsCatalogCache struct {
	mu     sync.Mutex
	path   string
	mod    time.Time
	size   int64
	names  map[string]string
	covers map[string]string
}

// oldBitsCatalogTitles names the games from the installed Hub's catalogue, by
// the folder each one is installed in and its catalogue id (lower-cased):
// its "launcher_name", else its title. A game's folder is a short id ("gh")
// that differs from the catalogue id ("gh1") for a few games, and the Hub's
// session files name the game by its catalogue id, so both keys map to the
// name Games shows the way the Hub's own menu does. It is nil when the Hub is
// not installed or has no catalogue, and a game the catalogue does not name
// falls back to oldBitsGameTitle.
func oldBitsCatalogTitles() map[string]string {
	return oldBitsCatalogTitlesForHub(oldBitsHubProgramDir(oldBitsPortScript()))
}

// oldBitsCatalogTitlesForHub is oldBitsCatalogTitles for a hub folder the
// caller already found, so a worker goroutine never reads the card's layout
// globals. The file read is safe off the render thread.
func oldBitsCatalogTitlesForHub(hub string) map[string]string {
	names, _ := oldBitsCatalogForHub(hub)
	return names
}

// oldBitsCatalogCoversForHub maps each game's folder and catalogue id to the
// poster URL the catalogue snapshot names. A few games' posters are not named
// "<id>_lb.jpg" (RE4's is "re4_ps2.jpg", JSRF's is a .png), so the catalogue's
// own path is the reliable one.
func oldBitsCatalogCoversForHub(hub string) map[string]string {
	_, covers := oldBitsCatalogForHub(hub)
	return covers
}

// oldBitsCatalogForHub reads the catalogue snapshot's titles and cover URLs,
// cached by the file's identity. Both maps are nil when the Hub is not
// installed or has no usable catalogue.
func oldBitsCatalogForHub(hub string) (names, covers map[string]string) {
	if hub == "" {
		return nil, nil
	}
	path := filepath.Join(hub, "assets", "catalog_snapshot.json")
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil
	}
	oldBitsCatalogCache.mu.Lock()
	defer oldBitsCatalogCache.mu.Unlock()
	if oldBitsCatalogCache.names != nil && oldBitsCatalogCache.path == path &&
		oldBitsCatalogCache.mod.Equal(info.ModTime()) && oldBitsCatalogCache.size == info.Size() {
		return oldBitsCatalogCache.names, oldBitsCatalogCache.covers
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil
	}
	var snapshot oldBitsCatalogSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return nil, nil
	}
	names = make(map[string]string, len(snapshot.Games)*2)
	covers = make(map[string]string, len(snapshot.Games)*2)
	for _, game := range snapshot.Games {
		name := strings.Join(strings.Fields(game.Install.LauncherName), " ")
		if name == "" {
			name = strings.Join(strings.Fields(game.Title), " ")
		}
		cover := strings.TrimSpace(game.Cover)
		if cover != "" && !strings.HasPrefix(cover, "http://") && !strings.HasPrefix(cover, "https://") {
			if !strings.HasPrefix(cover, "/") {
				cover = "/" + cover
			}
			cover = oldBitsSiteBaseURL + cover
		}
		for _, key := range []string{
			strings.ToLower(strings.TrimSpace(game.Install.Dir)),
			strings.ToLower(strings.TrimSpace(game.ID)),
		} {
			if key == "" {
				continue
			}
			if name != "" {
				if _, ok := names[key]; !ok {
					names[key] = name
				}
			}
			if cover != "" {
				if _, ok := covers[key]; !ok {
					covers[key] = cover
				}
			}
		}
	}
	oldBitsCatalogCache.path, oldBitsCatalogCache.mod, oldBitsCatalogCache.size = path, info.ModTime(), info.Size()
	oldBitsCatalogCache.names, oldBitsCatalogCache.covers = names, covers
	return names, covers
}

// oldBitsHubLauncherGenerator finds the Hub's own per-game launcher generator.
// The Hub ships it in its assets folder and runs it when its menu installs or
// opens a game; JukaHub runs the same file instead of keeping a copy of the
// long launcher it writes.
func oldBitsHubLauncherGenerator(hub string) string {
	if hub == "" {
		return ""
	}
	p := filepath.Join(hub, "assets", "r36_launcher.bash")
	if regularFile(p) {
		return p
	}
	return ""
}

// oldBitsLauncherDir is the script named for a game, beside its folder.
func oldBitsLauncherDir(folder string) string {
	return filepath.Join(folder, oldBitsLauncherFolder)
}

// oldBitsGameMissingData names the disc file a launch needs but the download
// has not finished writing, or "" when the game's files are complete. The
// launcher passes ./disc as the game's disc and the game opens disc.obo and
// disc.obd beside it, so a download that stopped leaves a game that leaves
// with status 1 and only a "#<code>" line on stderr; this has to be said
// before the launch.
func oldBitsGameMissingData(dir string) string {
	m, ok := oldBitsGameManifest(dir)
	if !ok || !m.WithDisc {
		return ""
	}
	name := filepath.Base(strings.TrimSpace(m.DiscFile))
	if name == "" || name == "." || name == ".." {
		return ""
	}
	p := filepath.Join(dir, name)
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() {
		return name + " is missing from the game folder"
	}
	if m.DiscSize > 0 && info.Size() != m.DiscSize {
		return name + " is incomplete; its download did not finish"
	}
	return ""
}

// oldBitsGameLaunchProblem is the sentence a launch shows when a game's
// download did not finish, or "" when the launcher can start it.
func oldBitsGameLaunchProblem(script string) string {
	// Games → OldBits rows are the game's own folder now; a card that still
	// holds one of the launchers an earlier version wrote is read too.
	title, dir := "", ""
	if info, err := os.Stat(script); err == nil && info.IsDir() {
		dir = script
		base := filepath.Base(script)
		title = oldBitsGameTitle(base)
		if name := oldBitsCatalogTitles()[strings.ToLower(base)]; name != "" {
			title = name
		}
	} else if t, ok := oldBitsLauncherGame(script); ok {
		title, dir = t, oldBitsLauncherGameDir(script)
	}
	if dir == "" {
		return ""
	}
	missing := oldBitsGameMissingData(dir)
	if missing == "" {
		return ""
	}
	return title + " cannot start: " + missing + ". Open OldBits Hub and finish downloading it"
}

// oldBitsHubGameLauncher finds the launcher the Hub wrote beside the games
// folder for this game. Running it is what the Hub itself does: it sets the
// game's options, checks its launch ticket, plays the intro (JukaHub skips it
// through LB_NO_INTRO=1) and runs ./disc.
func oldBitsHubGameLauncher(dir string) string {
	entries, err := os.ReadDir(filepath.Dir(dir))
	if err != nil {
		return ""
	}
	needle := "cd \"" + dir + "\""
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".sh") {
			continue
		}
		p := filepath.Join(filepath.Dir(dir), e.Name())
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		body := string(raw)
		if strings.Contains(body, needle) && strings.Contains(body, "LB_RENDER_THREAD=1") {
			return p
		}
	}
	return ""
}

// oldBitsLauncherPreparesTicket reports whether a launcher's active shell
// lines already ask the Hub for a ticket. The game's own launcher does this
// on current Hub installs; a comment mentioning the option does not count.
func oldBitsLauncherPreparesTicket(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if comment := strings.Index(line, " #"); comment >= 0 {
			line = line[:comment]
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "echo", "printf", "grep", "awk", "sed":
			continue
		}
		for i := 1; i < len(fields); i++ {
			if strings.HasPrefix(fields[i], "#") {
				break
			}
			if fields[i] == "--sx-run" && strings.Contains(strings.ToLower(fields[i-1]), "lbhub") {
				return true
			}
		}
	}
	return false
}

// oldBitsHubLaunchEnv is what JukaHub adds to a launch of OldBits Hub itself,
// or nil for any other port. The Hub plays its intro video before its menu
// unless its own LB_NO_INTRO switch is set; JukaHub opens the Hub to install
// and remove games, not to watch the intro, so the menu is there at once.
func oldBitsHubLaunchEnv(script string) map[string]string {
	if !oldBitsIsHubScript(script) {
		return nil
	}
	return map[string]string{"LB_NO_INTRO": "1"}
}

// oldBitsShellQuote quotes a path for the launcher's shell.
func oldBitsShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// oldBitsLauncherFolderPick is the ports folder the launchers are written in:
// the card's own Ports folder when there is one.
func oldBitsLauncherFolderPick() string {
	for _, root := range portRoots(portMasterSDRoot) {
		if dirExists(root) {
			return root
		}
	}
	return filepath.Join(portMasterSDRoot, "Roms", "PORTS")
}

// oldBitsRemoveLaunchers deletes the per-game launcher scripts an earlier
// version wrote into the ports folder, and the .bak copies beside them. A game
// is launched by OldBits Hub itself now (Juka, 2026-12-04: "for OldBits games
// just launch OldBits directly"), so nothing writes one again: a game is a row
// in Games → OldBits that opens the Hub, and the Hub lists and starts its own
// games the official way.
//
// Only a file that still carries the mark this file wrote is removed, so a
// script of the player's own in that folder stays, and the subfolder goes once
// it is empty. Scan goroutine / port launch: it only touches files.
func oldBitsRemoveLaunchers() {
	dir := oldBitsLauncherDir(oldBitsLauncherFolderPick())
	oldBitsRemoveStaleLaunchers(dir, nil)
	oldBitsRemoveLauncherBackups(dir)
	if left, err := os.ReadDir(dir); err == nil && len(left) == 0 {
		_ = os.Remove(dir)
	}
}

// oldBitsLibraryRow is one installed game in Games → OldBits. The game's folder
// is the row's path, so its cover, playtime, recents and tags stay that game's,
// and a press opens OldBits Hub, which starts it (ports_library.go).
func oldBitsLibraryRow(game oldBitsInstalledGame) libraryGame {
	rom := scannedROM{Path: game.Dir, System: portsLibrarySystem}
	art := romCoverPath(rom, libraryArtworkRoot())
	oldBitsAdoptGameCover(game.Dir, art)
	oldBitsEnsureCoverAsync(game.Dir)
	return libraryGame{
		Path:   game.Dir,
		System: oldBitsLibrarySystem,
		Title:  game.Title,
		Art:    art,
		HasArt: artworkCoverPresent(art),
	}
}

// oldBitsAdoptGameCover imports the picture the game's folder or the installed
// Hub already holds as the row's library cover, so the grid draws without a
// download; the catalogue poster still arrives in the background when there is
// none (oldBitsEnsureCoverAsync). Scan goroutine.
func oldBitsAdoptGameCover(dir, art string) {
	if dir == "" || art == "" || artworkCoverPresent(art) {
		return
	}
	src := oldBitsCoverInDir(dir)
	if src == "" {
		return
	}
	if err := portImportCover(src, art); err != nil {
		logDebug("oldbits", "cover for %s: %v", filepath.Base(dir), err)
	}
}

// oldBitsAdoptHubCover imports the Hub's own logo as the library cover for the
// Hub row, so Games → OldBits does not show a blank tile for it. Scan goroutine.
func oldBitsAdoptHubCover(hub string) {
	if hub == "" {
		return
	}
	program := oldBitsHubProgramDir(hub)
	if program == "" {
		return
	}
	src := filepath.Join(program, "assets", "logo.png")
	if info, err := os.Stat(src); err != nil || !info.Mode().IsRegular() || info.Size() <= 8 || info.Size() > portCoverMaxBytes {
		return
	}
	root := libraryArtworkRoot()
	if root == "" {
		return
	}
	rom := scannedROM{Path: hub, System: portsLibrarySystem}
	dst := romArtworkPath(rom, root)
	if dst == "" || artworkCoverPresent(dst) || artworkNoCover(rom, root) {
		return
	}
	if err := portImportCover(src, dst); err != nil {
		logDebug("oldbits", "Hub cover: %v", err)
	}
}

// oldBitsRemoveLauncherBackups removes the .bak copies an earlier version left
// beside its launchers. Only a file that still carries the mark this file
// writes is removed, so a backup of anything else in the folders stays.
func oldBitsRemoveLauncherBackups(dir string) {
	items, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, item := range items {
		name := item.Name()
		if item.IsDir() || !strings.HasPrefix(name, oldBitsLauncherPrefix) ||
			!strings.HasSuffix(strings.ToLower(name), ".bak") {
			continue
		}
		p := filepath.Join(dir, name)
		raw, err := os.ReadFile(p)
		if err != nil || !strings.Contains(string(raw), oldBitsLauncherDirMark) {
			continue
		}
		if err := os.Remove(p); err != nil {
			logDebug("oldbits", "cannot remove %s: %v", p, err)
		}
	}
}

// oldBitsRemoveStaleLaunchers deletes launchers whose game is no longer there.
func oldBitsRemoveStaleLaunchers(dir string, keep map[string]bool) {
	items, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, item := range items {
		if item.IsDir() || !strings.HasSuffix(strings.ToLower(item.Name()), ".sh") {
			continue
		}
		p := filepath.Join(dir, item.Name())
		if keep[p] {
			continue
		}
		raw, err := os.ReadFile(p)
		if err != nil || !strings.Contains(string(raw), oldBitsLauncherDirMark) {
			continue // not written by this file
		}
		if err := os.Remove(p); err != nil {
			logDebug("oldbits", "cannot remove %s: %v", p, err)
		}
	}
}

// oldBitsLauncherGame reports whether a library entry is one of the launchers,
// and its title.
func oldBitsLauncherGame(path string) (string, bool) {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if !strings.HasPrefix(base, oldBitsLauncherPrefix) {
		return "", false
	}
	title := strings.TrimSpace(strings.TrimPrefix(base, oldBitsLauncherPrefix))
	if title == "" {
		return "", false
	}
	return title, true
}

// oldBitsLauncherGameDir reads the game folder recorded in a launcher script.
func oldBitsLauncherGameDir(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, oldBitsLauncherDirMark) {
			dir := strings.TrimSpace(strings.TrimPrefix(line, oldBitsLauncherDirMark))
			if dir != "" {
				return dir
			}
		}
	}
	return ""
}

// ── Every OldBits launch runs OldBits Hub ────────────────────────────────
//
// Juka, 2026-12-04: "we should not launch ports directly but rather run through
// OldBits Hub officially... so for OldBits games just launch OldBits directly."
// A Games → OldBits row opens the Hub (ports_library.go), and the launcher
// scripts an earlier version wrote are taken off the card
// (oldBitsRemoveLaunchers). What stays here is the reader for a card that has
// not been scanned since: a press on one of those scripts still opens the Hub.
const oldBitsLaunchRunsHub = true

// oldBitsPressOpensHub reports whether a press on path opens OldBits Hub: true
// for one of the launcher scripts an earlier version left on the card, and
// false for the Hub's own script, an ordinary port and PortMaster, which start
// as they always have.
func oldBitsPressOpensHub(path string) bool {
	if !oldBitsLaunchRunsHub {
		return false
	}
	_, ok := oldBitsLauncherGame(path)
	return ok
}

// oldBitsRedirectToHub is where a press on path starts for now: an OldBits
// game's launcher opens the installed Hub's own script, the app, instead of the
// game. ok is false when the start is not redirected, including a card without
// the Hub.
func oldBitsRedirectToHub(path string) (string, bool) {
	if !oldBitsPressOpensHub(path) {
		return path, false
	}
	hub := oldBitsPortScript()
	if hub == "" || !regularFile(hub) {
		return path, false
	}
	return hub, true
}

// oldBitsHubOrInstallPath is what the library's press on an OldBits game opens
// for now: the installed Hub's launcher, or the Hub's install row when it is
// not on the card yet, which downloads it on that press (oldbits_install.go).
func oldBitsHubOrInstallPath() string {
	if hub := oldBitsPortScript(); hub != "" && regularFile(hub) {
		return hub
	}
	return oldBitsInstallEntryPath
}

// ── What the Hub changed while it ran ────────────────────────────────────

// oldBitsHubSession remembers the games installed when the Hub was started, so
// the ones it installs or removes while it runs can be named when it closes.
var oldBitsHubSession struct {
	mu     sync.Mutex
	titles []string
	at     time.Time
}

// oldBitsIsHubScript reports whether a launcher is OldBits Hub's own.
func oldBitsIsHubScript(script string) bool {
	return strings.EqualFold(filepath.Base(script), oldBitsHubScriptName)
}

// oldBitsNoteHubLaunch records the games installed when the Hub starts. Any
// other script is ignored, so a port launch costs nothing. Main thread.
func oldBitsNoteHubLaunch(script string) {
	if !oldBitsIsHubScript(script) {
		return
	}
	titles := make([]string, 0, 8)
	for _, game := range oldBitsScanInstalled() {
		titles = append(titles, game.Title)
	}
	oldBitsHubSession.mu.Lock()
	oldBitsHubSession.titles = titles
	oldBitsHubSession.at = time.Now()
	oldBitsHubSession.mu.Unlock()
}

// oldBitsHubExit is what a launch of the Hub added or removed, said for a
// toast, and "" when nothing changed or the launch was not the Hub's. It
// takes an earlier version's launchers off the card first and reads the games
// the Hub just installed, so the console holds them the moment it closes
// (oldbits_games.go). Reaper goroutine: it touches files and its own state
// only.
func oldBitsHubExit(script string) string {
	if !oldBitsIsHubScript(script) {
		return ""
	}
	oldBitsHubSession.mu.Lock()
	before, at := oldBitsHubSession.titles, oldBitsHubSession.at
	oldBitsHubSession.titles, oldBitsHubSession.at = nil, time.Time{}
	oldBitsHubSession.mu.Unlock()
	if at.IsZero() {
		return ""
	}
	// The game sessions the Hub wrote while it ran are read off the render
	// thread and credited to each OldBits game at the next playtime tick.
	if hub := oldBitsHubProgramDir(script); hub != "" {
		oldBitsSessionsKickAt(hub)
	}
	oldBitsRemoveLaunchers()
	after := make([]string, 0, len(before)+2)
	for _, game := range oldBitsScanInstalled() {
		after = append(after, game.Title)
	}
	return oldBitsGameDiffNote(before, after)
}

// oldBitsGameDiffNote words what the Hub changed: "Black added to Games →
// OldBits", "Ty removed from Games → OldBits", or a count when both happened.
func oldBitsGameDiffNote(before, after []string) string {
	had := make(map[string]bool, len(before))
	for _, title := range before {
		had[strings.ToLower(title)] = true
	}
	now := make(map[string]bool, len(after))
	var added, removed []string
	for _, title := range after {
		key := strings.ToLower(title)
		now[key] = true
		if !had[key] {
			added = append(added, title)
		}
	}
	for _, title := range before {
		if !now[strings.ToLower(title)] {
			removed = append(removed, title)
		}
	}
	switch {
	case len(added) > 0 && len(removed) > 0:
		return pluralizeCount(len(added), "game", "games") + " added and " +
			pluralizeCount(len(removed), "game", "games") + " removed in Games → OldBits"
	case len(added) > 0:
		return oldBitsGameNames(added) + " added to Games → OldBits"
	case len(removed) > 0:
		return oldBitsGameNames(removed) + " removed from Games → OldBits"
	}
	return ""
}

// oldBitsGameNames names one or two games, and counts the rest.
func oldBitsGameNames(titles []string) string {
	switch len(titles) {
	case 1:
		return titles[0]
	case 2:
		return titles[0] + " and " + titles[1]
	}
	return titles[0] + " and " + pluralizeCount(len(titles)-1, "more", "more")
}

// oldBitsCoverInDir finds a game's artwork: a picture copied into its folder,
// else the cover the installed Hub keeps for it (assets/covers/<id>.png). The
// game packs themselves carry no cover, which is why tiles were blank.
func oldBitsCoverInDir(dir string) string {
	for _, name := range []string{"cover.png", "cover.jpg", "cover.jpeg", "screenshot.png", "screenshot.jpg", "screenshot.jpeg"} {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && info.Size() > 8 && info.Size() <= portCoverMaxBytes {
			return p
		}
	}
	m, ok := oldBitsGameManifest(dir)
	if !ok {
		return ""
	}
	id := filepath.Base(strings.TrimSpace(m.ID))
	if id == "" || id == "." || id == ".." {
		return ""
	}
	hub := oldBitsHubProgramDir(oldBitsPortScript())
	if hub == "" {
		return ""
	}
	for _, ext := range []string{".png", ".jpg", ".jpeg"} {
		p := filepath.Join(hub, "assets", "covers", id+ext)
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && info.Size() > 8 && info.Size() <= portCoverMaxBytes {
			return p
		}
	}
	return ""
}

// oldBitsCoverURL is the catalogue poster for the game in dir, or "". The
// catalogue snapshot's own path wins; the "<id>_lb.jpg" guess is the fallback
// for a Hub without a snapshot.
func oldBitsCoverURL(dir string) string {
	if dir == "" {
		return ""
	}
	m, ok := oldBitsGameManifest(dir)
	if !ok {
		return ""
	}
	id := filepath.Base(strings.TrimSpace(m.ID))
	if id == "" || id == "." || id == ".." {
		return ""
	}
	if hub := oldBitsHubProgramDir(oldBitsPortScript()); hub != "" {
		covers := oldBitsCatalogCoversForHub(hub)
		for _, key := range []string{strings.ToLower(filepath.Base(dir)), strings.ToLower(id)} {
			if u := covers[key]; u != "" {
				return u
			}
		}
	}
	return strings.TrimRight(oldBitsCoverBaseURL, "/") + "/" + id + "_lb.jpg"
}

// oldBitsFetchCover downloads one poster and imports it as a library cover.
// Off the render thread.
func oldBitsFetchCover(ctx context.Context, url, dst string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the cover answered %s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, int64(portCoverMaxBytes)+1))
	if err != nil {
		return err
	}
	if len(raw) > portCoverMaxBytes {
		return fmt.Errorf("the cover is too large")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".oldbits-cover-*.jpg")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return portImportCover(tmp.Name(), dst)
}

// oldBitsCoverFetches keeps one download per game in flight, and remembers a
// miss so every library scan does not ask again.
var oldBitsCoverFetches = struct {
	sync.Mutex
	active map[string]bool
	tried  map[string]time.Time
}{active: map[string]bool{}, tried: map[string]time.Time{}}

// oldBitsEnsureCoverAsync downloads the catalogue poster for an installed
// game's folder that has no picture anywhere. Scan goroutine.
func oldBitsEnsureCoverAsync(dir string) {
	if dir == "" || !IsOnline() {
		return
	}
	url := oldBitsCoverURL(dir)
	if url == "" {
		return
	}
	root := libraryArtworkRoot()
	if root == "" {
		return
	}
	rom := scannedROM{Path: dir, System: portsLibrarySystem}
	dst := romArtworkPath(rom, root)
	if dst == "" || artworkCoverPresent(dst) || artworkNoCover(rom, root) {
		return
	}
	now := time.Now()
	oldBitsCoverFetches.Lock()
	if oldBitsCoverFetches.active[dir] || now.Sub(oldBitsCoverFetches.tried[dir]) < 10*time.Minute {
		oldBitsCoverFetches.Unlock()
		return
	}
	oldBitsCoverFetches.active[dir] = true
	oldBitsCoverFetches.tried[dir] = now
	oldBitsCoverFetches.Unlock()
	go func() {
		defer func() {
			oldBitsCoverFetches.Lock()
			delete(oldBitsCoverFetches.active, dir)
			oldBitsCoverFetches.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := oldBitsFetchCover(ctx, url, dst); err != nil {
			logDebug("oldbits", "cover for %s: %v", filepath.Base(dir), err)
			return
		}
		tbxPost(func() { libraryCoverChanged(rom) })
	}()
}
