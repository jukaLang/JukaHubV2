package main

// oldbits_games_test.go — the games OldBits Hub installs are found in its own
// folder and listed (and started) with their own names.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeOldBitsELF writes a file that starts with the ELF magic, so it counts
// as the game's program.
func writeOldBitsELF(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("\x7fELF\x02\x01\x01"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestOldBitsGameTitleReadsTheFolderName(t *testing.T) {
	cases := map[string]string{
		"ninja_gaiden_black": "Ninja Gaiden Black",
		"Guitar-Hero":        "Guitar Hero",
		"silenthill2":        "Silenthill2",
		"GTA3":               "GTA3",
	}
	for in, want := range cases {
		if got := oldBitsGameTitle(in); got != want {
			t.Fatalf("oldBitsGameTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOldBitsGameExeFindsTheProgram(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "black")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeOldBitsELF(t, filepath.Join(dir, "black"))
	for _, junk := range []string{"readme.txt", "settings.json", "libSDL2-2.0.so.0"} {
		if err := os.WriteFile(filepath.Join(dir, junk), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := oldBitsGameExe(dir); got != filepath.Join(dir, "black") {
		t.Fatalf("oldBitsGameExe = %q, want the game's own binary", got)
	}
}

func TestOldBitsGameExePrefersTheFolderNamedProgram(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "gh")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeOldBitsELF(t, filepath.Join(dir, "helper"))
	writeOldBitsELF(t, filepath.Join(dir, "gh"))
	if got := oldBitsGameExe(dir); got != filepath.Join(dir, "gh") {
		t.Fatalf("oldBitsGameExe = %q, want the folder's own binary", got)
	}
}

func TestOldBitsGameExeFallsBackToAStartScript(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "celdamage")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "start.sh"), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsGameExe(dir); got != filepath.Join(dir, "start.sh") {
		t.Fatalf("oldBitsGameExe = %q, want start.sh", got)
	}
}

func TestOldBitsSyncLaunchersWritesAndRemoves(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()

	ports := filepath.Join(portMasterSDRoot, "Ports")
	if err := os.MkdirAll(ports, 0o755); err != nil {
		t.Fatal(err)
	}
	games := filepath.Join(portMasterSDRoot, "oldbits")
	writeOldBitsELF(t, filepath.Join(games, "black", "black"))
	writeOldBitsELF(t, filepath.Join(games, "ty", "ty"))

	paths := oldBitsSyncLaunchers()
	if len(paths) != 2 {
		t.Fatalf("oldBitsSyncLaunchers = %v, want two launchers", paths)
	}
	for _, p := range paths {
		if filepath.Dir(p) != filepath.Join(ports, oldBitsLauncherFolder) {
			t.Fatalf("launcher %q is not in the OldBits subfolder", p)
		}
		if title, ok := oldBitsLauncherGame(p); !ok || title == "" {
			t.Fatalf("%q is not recognised as an OldBits game launcher", p)
		}
	}
	raw, err := os.ReadFile(filepath.Join(ports, oldBitsLauncherFolder, "OldBits - Black.sh"))
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	if !strings.Contains(script, "cd '"+filepath.Join(games, "black")+"'") ||
		!strings.Contains(script, "exec '"+filepath.Join(games, "black", "black")+"' \"$@\"") {
		t.Fatalf("launcher does not cd into the game and run its binary:\n%s", script)
	}

	// The game is uninstalled: its launcher goes with it.
	if err := os.RemoveAll(filepath.Join(games, "black")); err != nil {
		t.Fatal(err)
	}
	paths = oldBitsSyncLaunchers()
	if len(paths) != 1 || !strings.Contains(paths[0], "Ty") {
		t.Fatalf("after removing a game, launchers = %v", paths)
	}
	if _, err := os.Stat(filepath.Join(ports, oldBitsLauncherFolder, "OldBits - Black.sh")); !os.IsNotExist(err) {
		t.Fatalf("the removed game's launcher is still there: %v", err)
	}
}

// The Hub installs and removes games while it runs; its exit names what it
// changed, with one or two games by name.
func TestOldBitsGameDiffNote(t *testing.T) {
	cases := []struct {
		before, after []string
		want          string
	}{
		{nil, []string{"Black"}, "Black added to Games → OldBits"},
		{[]string{"Black"}, []string{"Black", "Ty"}, "Ty added to Games → OldBits"},
		{[]string{"Black", "Ty"}, []string{"Black"}, "Ty removed from Games → OldBits"},
		{nil, []string{"Black", "Ty"}, "Black and Ty added to Games → OldBits"},
		{nil, []string{"Black", "Ty", "Gh"}, "Black and 2 more added to Games → OldBits"},
		{[]string{"Black"}, []string{"Ty"}, "1 game added and 1 game removed in Games → OldBits"},
		{[]string{"Black"}, []string{"Black"}, ""},
		{nil, nil, ""},
	}
	for _, c := range cases {
		if got := oldBitsGameDiffNote(c.before, c.after); got != c.want {
			t.Errorf("oldBitsGameDiffNote(%v, %v) = %q, want %q", c.before, c.after, got, c.want)
		}
	}
}

// A launch of the Hub ends with the games it installed already listed: the
// launchers are written again and the new game is named.
func TestOldBitsHubExitListsTheGamesJustInstalled(t *testing.T) {
	old := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = old }()
	defer func() {
		oldBitsHubSession.mu.Lock()
		oldBitsHubSession.titles, oldBitsHubSession.at = nil, time.Time{}
		oldBitsHubSession.mu.Unlock()
	}()

	ports := filepath.Join(portMasterSDRoot, "Ports")
	if err := os.MkdirAll(ports, 0o755); err != nil {
		t.Fatal(err)
	}
	games := filepath.Join(portMasterSDRoot, "oldbits")
	writeOldBitsELF(t, filepath.Join(games, "black", "black"))
	hub := filepath.Join(ports, oldBitsHubScriptName)

	oldBitsNoteHubLaunch(hub)
	writeOldBitsELF(t, filepath.Join(games, "ty", "ty"))
	if got := oldBitsHubExit(hub); got != "Ty added to Games → OldBits" {
		t.Fatalf("hub exit note = %q", got)
	}
	if _, err := os.Stat(filepath.Join(ports, oldBitsLauncherFolder, "OldBits - Ty.sh")); err != nil {
		t.Fatalf("the new game got no launcher: %v", err)
	}
	if got := oldBitsHubExit(hub); got != "" {
		t.Fatalf("a second exit still reported %q", got)
	}
	if got := oldBitsHubExit(filepath.Join(ports, "Some Port.sh")); got != "" {
		t.Fatalf("a port's exit was read as the Hub's: %q", got)
	}
}

func TestOldBitsLauncherGameReadsTheTitle(t *testing.T) {
	if title, ok := oldBitsLauncherGame("/x/Ports/OldBits/OldBits - Ninja Gaiden Black.sh"); !ok || title != "Ninja Gaiden Black" {
		t.Fatalf("oldBitsLauncherGame = %q, %v", title, ok)
	}
	if _, ok := oldBitsLauncherGame("/x/Ports/OldBits Hub.sh"); ok {
		t.Fatal("the hub launcher must not be read as a game")
	}
}
