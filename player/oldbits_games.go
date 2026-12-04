package main

// oldbits_games.go — the games OldBits Hub installs, listed in JukaHub's
// OldBits console with their own names instead of only the Hub.
//
// The Hub keeps its games in a folder named "oldbits" next to the ports folder
// and installs each one into "<oldbits>/<dir>/<binary>" (OldBits' catalogue
// states "install": {"dir", "binary", "launcher_name"} for every game). To
// start one from Games, JukaHub writes a small launcher script per installed
// game under the ports folder's "OldBits" subfolder — "cd" into the game's
// folder and run its binary — and lists that script as the game. The launch
// then goes through the normal port path (ports.go), so a game gets the same
// screen hand-off, audio pin, pad mapping, log, playtime and in-game menu.
//
// A subfolder is deliberate: the Ports panel and the stock Ports menu list the
// top-level .sh scripts, so the games appear in Games → OldBits and nowhere
// else.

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

// oldBitsGamesRoots is where the Hub keeps its games: an "oldbits" folder next
// to a ports folder (ports_library.go's portRoots), and the card's root.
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
// (assets/catalog_snapshot.json): the folder it is installed in, and the name
// its own menu shows ("install": {"dir", "binary", "launcher_name"}).
type oldBitsCatalogEntry struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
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

// oldBitsCatalogCache keeps the names read from the catalogue snapshot with
// the file's identity, so every scan of the games folder does not parse it.
var oldBitsCatalogCache struct {
	mu    sync.Mutex
	path  string
	mod   time.Time
	size  int64
	names map[string]string
}

// oldBitsCatalogTitles names the games from the installed Hub's catalogue, by
// the folder each one is installed in (lower-cased): its "launcher_name", else
// its title. A game's folder is a short id ("gh"), so this is the name Games
// shows the way the Hub's own menu does. It is nil when the Hub is not
// installed or has no catalogue, and a game the catalogue does not name falls
// back to oldBitsGameTitle.
func oldBitsCatalogTitles() map[string]string {
	hub := oldBitsHubProgramDir(oldBitsPortScript())
	if hub == "" {
		return nil
	}
	path := filepath.Join(hub, "assets", "catalog_snapshot.json")
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	oldBitsCatalogCache.mu.Lock()
	defer oldBitsCatalogCache.mu.Unlock()
	if oldBitsCatalogCache.names != nil && oldBitsCatalogCache.path == path &&
		oldBitsCatalogCache.mod.Equal(info.ModTime()) && oldBitsCatalogCache.size == info.Size() {
		return oldBitsCatalogCache.names
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var snapshot oldBitsCatalogSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return nil
	}
	names := make(map[string]string, len(snapshot.Games))
	for _, game := range snapshot.Games {
		dir := strings.ToLower(strings.TrimSpace(game.Install.Dir))
		if dir == "" {
			dir = strings.ToLower(strings.TrimSpace(game.ID))
		}
		name := strings.Join(strings.Fields(game.Install.LauncherName), " ")
		if name == "" {
			name = strings.Join(strings.Fields(game.Title), " ")
		}
		if dir == "" || name == "" {
			continue
		}
		if _, ok := names[dir]; !ok {
			names[dir] = name
		}
	}
	oldBitsCatalogCache.path, oldBitsCatalogCache.mod, oldBitsCatalogCache.size = path, info.ModTime(), info.Size()
	oldBitsCatalogCache.names = names
	return names
}

// oldBitsLauncherStem is a game's title as a launcher file name: the title
// with the characters a file name cannot hold removed. The Hub names its own
// per-game launcher the same way.
func oldBitsLauncherStem(title string) string {
	safe := strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '\n', '\t':
			return -1
		}
		return r
	}, title)
	safe = strings.Join(strings.Fields(safe), " ")
	if safe == "" {
		safe = "Game"
	}
	if len(safe) > 80 {
		safe = strings.TrimSpace(safe[:80])
	}
	return safe
}

// oldBitsLauncherName is the script's file name for a game.
func oldBitsLauncherName(title string) string {
	return oldBitsLauncherPrefix + oldBitsLauncherStem(title) + ".sh"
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
	title, ok := oldBitsLauncherGame(script)
	if !ok {
		return ""
	}
	dir := oldBitsLauncherGameDir(script)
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

// oldBitsLauncherScript is the little script that starts a game: the Hub's own
// launcher when it is there, else the launcher the Hub would have written,
// else the same "cd" and run the Hub does, with the options file and the
// arguments the games require. A launcher the Hub owns runs the way OldBits
// Hub's own menu runs it — OldBits Hub.sh:142 is
//
//	LBHUB_WRAP=1 LB_NO_INTRO=$GAME_NOINTRO nice -n -19 bash "$GAME_SH"
//
// (the script as JH-AN6U7W's report quotes it) — with the intro video always
// skipped (LB_NO_INTRO=1), so Games → OldBits starts a game directly. Current
// Hub launchers ask for their own ticket. Older ones and the plain-binary
// fallback need JukaHub to ask for one. The reported Futurama launch asked
// three times before #5532 (JH-BQP3MY); one request matches successful Hub
// launches and avoids that unnecessary difference.
//
// The script stops no server itself. A game's launcher refuses to start while
// system SSH is on (JH-QH8R5Q), and JukaHub ends SSH before every start and
// starts exactly what it ended again afterwards: portreclaim.go beside JukaHub,
// launchroom.go's hand-off stop when JukaHub closes for the game
// (oldbits_handoff.go). The script's own pkill, its 0.3 s wait and its exit
// trap went on 2026-12-02: the trap started sshd and dropbear by bare name
// after every game, an SSH server the player had off included.
func oldBitsLauncherScript(game oldBitsInstalledGame) string {
	header := "#!/bin/bash\n" +
		oldBitsLauncherDirMark + game.Dir + "\n" +
		"# Written by JukaHub: Games → OldBits starts this game from its folder.\n" +
		// OldBits' launcher (lhbub) refuses a launch JukaHub wrapped in its own
		// bash and private PATH, so this script is started the firmware's own
		// way (ports_nowrap.go). The marker says so in the script itself, which
		// keeps that true even if the rest of this file changes.
		"# " + portNoWrapMark + " — start it with the firmware's own sh and PATH, not JukaHub's bash\n" +
		// The game runs at the priority OldBits Hub's menu gives it (nice -n
		// -19), where the system lets this shell raise one: BusyBox's nice
		// stops without running anything when it may not, so it is tried once
		// on true, not on the game.
		"NICE=\n" +
		"nice -n -19 true 2>/dev/null && NICE=\"nice -n -19\"\n"
	hub := oldBitsHubProgramDir(oldBitsPortScript())
	// hubData is the Hub's data folder, for the newest files a prep wrote.
	hubData := ""
	if hub != "" {
		hubData = filepath.Join(hub, "data")
	}
	// hubFolders are the Hub's three folders as it passes them: --sx-run
	// looks the game up through them, and so does a launcher the Hub owns.
	// hubEnv prefixes a command with them; hubExports also makes them
	// available to the prep fallback. The hand-off script exports the same
	// three (oldBitsHubFolders).
	hubFolders := oldBitsHubFolders(game.Dir)
	hubExports := ""
	if hub != "" {
		hubExports = "export " + strings.Join(hubFolders, "\nexport ") + "\n"
	}
	// LB_NO_INTRO=1 is the Hub's own switch for skipping the intro video,
	// which its launchers play through lbintro before the game starts.
	hubEnv := func() string {
		if hub == "" {
			return "LB_NO_INTRO=1 "
		}
		return strings.Join(hubFolders, " ") + " LB_NO_INTRO=1 "
	}
	log := filepath.Join(game.Dir, "log.txt")
	qLog := oldBitsShellQuote(log)
	tail := "[ -f " + qLog + " ] && tail -n 40 " + qLog + "\n"
	// hubRun is the Hub menu's own line for a launcher it owns (OldBits
	// Hub.sh:142): LBHUB_WRAP=1, the Hub's mark that its wrapper started the
	// launcher, so the launcher records no second from=menu session; and the
	// game's priority (NICE, set above). Juka, 2026-12-02: "LBHUB_WRAP continue
	// to use".
	hubRun := func(launcher string) string {
		// JH-59P4SK's report shows the Hub launcher had already run to
		// completion when the game refused (#5532), so which shell ran it,
		// its wrapper mark and the folders it got are the open questions
		// (`PM /bin/bash : BusyBox's sh (a link)`). The port log keeps
		// this line as the script's own output. Nothing else changes.
		return "echo \"JukaHub: OldBits launcher under ${BASH_VERSION:-sh $0}," +
			" LBHUB_WRAP=1, folders $LBHUB_ROOT $LBHUB_MENU $LB_HUBD," +
			" launcher " + launcher + "\" >&2\n" +
			hubEnv() + "LBHUB_WRAP=1 $NICE bash " + launcher + " \"$@\"\n"
	}
	// runLauncher runs a launcher the Hub owns: it hands it the Hub's
	// folders, LBHUB_WRAP=1, LB_NO_INTRO=1 and the game's priority, then
	// keeps the game's own output in log.txt, whose last lines follow.
	runLauncher := func(launcher string) string {
		return hubRun(oldBitsShellQuote(launcher)) + "rc=$?\n" + tail + "exit $rc\n"
	}
	// hubPrep is used only when the game's launcher cannot prepare its own
	// ticket. A prep the Hub cannot do is printed and the launch goes on; the
	// newest files in its data folder are named for the next report.
	hubPrep := func() string {
		if hub == "" {
			return ""
		}
		return "if ! timeout " + fmt.Sprint(handoffTicketTimeout) + " " + oldBitsShellQuote(filepath.Join(hub, "lbhub")) + " --sx-run " +
			oldBitsShellQuote(filepath.Base(game.Dir)) + "; then\n" +
			"  echo \"JukaHub: OldBits launch prep failed; open OldBits Hub once and try again\" >&2\n" +
			"else\n" +
			"  echo \"JukaHub: OldBits launch prep done: $(ls -t " + oldBitsShellQuote(hubData) +
			" 2>/dev/null | head -n 3 | tr '\\n' ' ')\" >&2\n" +
			"fi\n"
	}
	if launcher := oldBitsHubGameLauncher(game.Dir); launcher != "" {
		// The installed Futurama launcher asks the Hub itself. Older Hub
		// launchers without that call still get one prep from JukaHub.
		prep := ""
		if !oldBitsLauncherPreparesTicket(launcher) {
			prep = hubPrep()
		}
		return header + hubExports + prep + runLauncher(launcher)
	}
	script := header + hubExports
	// JukaHub installs the game's files itself, so the Hub has not written its
	// per-game launcher yet: the menu writes one when it opens the game. The
	// Hub ships the generator that writes it, so ask for the same file instead
	// of reimplementing that launcher here. Everything the Hub does on a
	// launch (ticket, intro, governors, log.txt) then happens exactly once,
	// and the next launch finds the file beside the games folder — so the
	// generator runs only while the file is not there yet, not on every start
	// until the library's next scan rewrites this script.
	if gen := oldBitsHubLauncherGenerator(hub); gen != "" {
		stem := oldBitsLauncherStem(game.Title)
		generated := filepath.Join(filepath.Dir(game.Dir), stem+".sh")
		qGenerated := oldBitsShellQuote(generated)
		// The generator is the Hub's own script: LB_NO_INTRO=1 skips its
		// intro. After it writes a launcher, ask for a ticket only if that
		// launcher's active lines do not already ask for one.
		ticketIfNeeded := ""
		if hub != "" {
			ticketIfNeeded = "  if ! awk '/^[[:space:]]*#/ { next } " +
				"{ if ($1 == \"echo\" || $1 == \"printf\" || $1 == \"grep\" || $1 == \"awk\" || $1 == \"sed\") next; " +
				"for (i = 2; i <= NF; i++) { if ($i ~ /^#/) break; " +
				"if ($i == \"--sx-run\" && $(i - 1) ~ /[lL][bB][hH][uU][bB]/) { found = 1; exit } } } " +
				"END { exit !found }' " + qGenerated + "; then\n" +
				"    " + strings.ReplaceAll(strings.TrimSuffix(hubPrep(), "\n"), "\n", "\n    ") + "\n" +
				"  fi\n"
		}
		script += "if [ ! -f " + qGenerated + " ]; then\n" +
			"  LB_ROOT=" + oldBitsShellQuote(filepath.Dir(game.Dir)) + " LB_NO_INTRO=1 bash " + oldBitsShellQuote(gen) + " " +
			oldBitsShellQuote(filepath.Base(game.Dir)) + " " + oldBitsShellQuote(stem) + " >/dev/null 2>&1\n" +
			"fi\n" +
			"if [ -f " + qGenerated + " ]; then\n" +
			ticketIfNeeded +
			"  " + hubRun(qGenerated) +
			"  rc=$?\n" +
			"  " + tail +
			"  exit $rc\n" +
			"fi\n"
	}
	// Without a Hub launcher the fallback runs the game's binary, so it
	// needs JukaHub's ticket. A player's own line in oldbits.env still wins
	// over the Hub folder exports.
	return script + hubPrep() +
		"cd " + oldBitsShellQuote(game.Dir) + " || exit 1\n" +
		"if [ -f oldbits.env ]; then set -a; . ./oldbits.env; set +a; fi\n" +
		"if [ -f oldbits.env.default ]; then\n" +
		"  while IFS= read -r line; do\n" +
		"    case \"$line\" in ''|'#'*) continue;; esac\n" +
		"    k=${line%%=*}\n" +
		"    case \"$k\" in *[!A-Za-z0-9_]*|'') continue;; esac\n" +
		"    grep -qE \"^[#[:space:]]*$k=\" oldbits.env 2>/dev/null && continue\n" +
		"    export \"$line\"\n" +
		"  done < oldbits.env.default\n" +
		"fi\n" +
		"export LB_GPU=gles\n" +
		"export LB_RENDER_THREAD=1\n" +
		"export LB_STALL_DUMP=1\n" +
		// The Hub's launchers play the intro video through lbintro; its own
		// switch skips it, so Games → OldBits starts the game directly.
		"export LB_NO_INTRO=1\n" +
		// The next report shows which disc the game is about to open; the
		// game takes the prefix ./disc and looks for disc.obd/disc.obo beside
		// it, so both files are named here rather than inferred.
		"{\n" +
		"  echo \"JukaHub: fallback launcher (the Hub has no launcher for this game)\"\n" +
		"  ls -l disc.obo disc.obd 2>&1 | sed 's/^/JukaHub: /'\n" +
		"} > " + qLog + "\n" +
		// At the Hub menu's priority too (NICE: nothing when it may not).
		"$NICE " + oldBitsShellQuote(game.Exe) + " ./disc \"$@\" >> " + qLog + " 2>&1\n" +
		"rc=$?\n" +
		tail +
		"exit $rc\n"
}

// oldBitsHubLaunchEnv is what JukaHub adds to a launch of OldBits Hub itself,
// or nil for any other port. The Hub plays its intro video before its menu
// unless its own LB_NO_INTRO switch is set; JukaHub opens the Hub to install
// and remove games, not to watch the intro, so the menu is there at once. The
// per-game launchers get the same switch in their script (oldBitsLauncherScript).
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

// oldBitsSyncLaunchers writes or refreshes one launcher per installed game and
// removes the ones whose game is gone. It returns the launchers, in the order
// the games are listed. Scan goroutine / port launch: it only touches files.
func oldBitsSyncLaunchers() []string {
	games := oldBitsScanInstalled()
	root := oldBitsLauncherFolderPick()
	dir := oldBitsLauncherDir(root)
	if len(games) == 0 {
		oldBitsRemoveStaleLaunchers(dir, nil)
		oldBitsRemoveLauncherBackups(dir)
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		logDebug("oldbits", "cannot create %s: %v", dir, err)
		return nil
	}
	paths := make([]string, 0, len(games))
	keep := map[string]bool{}
	for _, game := range games {
		p := filepath.Join(dir, oldBitsLauncherName(game.Title))
		want := oldBitsLauncherScript(game)
		keep[p] = true
		if raw, err := os.ReadFile(p); err != nil || string(raw) != want {
			if err := AtomicWrite(p, []byte(want), 0o755); err != nil {
				logDebug("oldbits", "cannot write %s: %v", p, err)
				delete(keep, p)
				continue
			}
		}
		paths = append(paths, p)
	}
	oldBitsRemoveStaleLaunchers(dir, keep)
	// AtomicWrite keeps the previous launcher as .bak; these scripts are
	// generated text JukaHub rewrites itself, so a backup beside each one only
	// doubles what the folder lists — and a removed game kept its .bak after
	// its .sh was gone (JH-W242BR).
	oldBitsRemoveLauncherBackups(dir)
	return paths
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

// ── For now every OldBits launch runs OldBits Hub ────────────────────────
//
// Juka, 2026-12-04: for now the games OldBits Hub installs and the Hub itself
// all launch OldBits Hub — the app — and nothing else. The launcher scripts on
// the card are left exactly as they are (oldBitsLauncherScript still writes
// them, and the sync still keeps them up to date), so the games' own launches
// come back by setting this false.
const oldBitsLaunchRunsHub = true

// oldBitsPressOpensHub reports whether a press on path opens OldBits Hub for
// now: true for a game's launcher, and false for the Hub's own script, an
// ordinary port and PortMaster, which start as they always have.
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
// writes the launchers again first, so the console holds the games the Hub
// just installed the moment it closes (oldbits_games.go's sync). Reaper
// goroutine: it touches files and its own state only.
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
	oldBitsSyncLaunchers()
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

// oldBitsCoverURL is the catalogue poster for the game in dir, or "".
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

// oldBitsEnsureCoverAsync downloads the catalogue poster for an installed game
// that has no picture anywhere. Scan goroutine.
func oldBitsEnsureCoverAsync(script string) {
	if script == "" || !IsOnline() {
		return
	}
	dir := oldBitsLauncherGameDir(script)
	url := oldBitsCoverURL(dir)
	if url == "" {
		return
	}
	root := libraryArtworkRoot()
	if root == "" {
		return
	}
	rom := scannedROM{Path: script, System: portsLibrarySystem}
	dst := romArtworkPath(rom, root)
	if dst == "" || artworkCoverPresent(dst) || artworkNoCover(rom, root) {
		return
	}
	now := time.Now()
	oldBitsCoverFetches.Lock()
	if oldBitsCoverFetches.active[script] || now.Sub(oldBitsCoverFetches.tried[script]) < 10*time.Minute {
		oldBitsCoverFetches.Unlock()
		return
	}
	oldBitsCoverFetches.active[script] = true
	oldBitsCoverFetches.tried[script] = now
	oldBitsCoverFetches.Unlock()
	go func() {
		defer func() {
			oldBitsCoverFetches.Lock()
			delete(oldBitsCoverFetches.active, script)
			oldBitsCoverFetches.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := oldBitsFetchCover(ctx, url, dst); err != nil {
			logDebug("oldbits", "cover for %s: %v", filepath.Base(script), err)
			return
		}
		tbxPost(func() { libraryCoverChanged(rom) })
	}()
}
