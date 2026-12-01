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
)

// oldBitsInstalledGame is one game the Hub installed.
type oldBitsInstalledGame struct {
	Title string // what Games shows: "Ninja Gaiden Black"
	Dir   string // <oldbits>/<dir>
	Exe   string // <dir>/<binary>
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
			title := oldBitsGameTitle(item.Name())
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

// oldBitsGameTitle turns a game's folder name into the name Games shows:
// "ninja_gaiden_black" → "Ninja Gaiden Black".
func oldBitsGameTitle(dir string) string {
	name := strings.TrimSpace(dir)
	replacer := strings.NewReplacer("_", " ", "-", " ", ".", " ")
	name = strings.Join(strings.Fields(replacer.Replace(name)), " ")
	if name == "" {
		return dir
	}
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

// oldBitsLauncherName is the script's file name for a game.
func oldBitsLauncherName(title string) string {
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
	return oldBitsLauncherPrefix + safe + ".sh"
}

// oldBitsLauncherDir is the script named for a game, beside its folder.
func oldBitsLauncherDir(folder string) string {
	return filepath.Join(folder, oldBitsLauncherFolder)
}

// oldBitsLauncherScript is the little script that starts a game: the same
// "cd" the Hub does before it runs the game's binary.
func oldBitsLauncherScript(game oldBitsInstalledGame) string {
	return "#!/bin/bash\n" +
		oldBitsLauncherDirMark + game.Dir + "\n" +
		"# Written by JukaHub: Games → OldBits starts this game from its folder.\n" +
		"cd " + oldBitsShellQuote(game.Dir) + " || exit 1\n" +
		"exec " + oldBitsShellQuote(game.Exe) + " \"$@\"\n"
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
	return paths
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

// oldBitsCoverInDir looks for a cover image inside an OldBits game folder.
func oldBitsCoverInDir(dir string) string {
	for _, name := range []string{"cover.png", "cover.jpg", "cover.jpeg", "screenshot.png", "screenshot.jpg", "screenshot.jpeg"} {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && info.Size() > 8 && info.Size() <= portCoverMaxBytes {
			return p
		}
	}
	return ""
}
