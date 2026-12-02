package main

// pocketnative_test.go covers the 3DS route on the card: Pocket Native's games
// sit one folder down from a Ports root, where the Ports panel's own scan does
// not look, and their launchers must be told apart from every other port's so a
// start skips PortMaster's files (pocketnative.go).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pocketNativeTestCard writes a Ports root with a Pocket Native install: one
// game launcher, the program folder beside it, and an ordinary port.
func pocketNativeTestCard(t *testing.T) (root, game, plain string) {
	t.Helper()
	root = t.TempDir()
	dir := filepath.Join(root, pocketNativeAppName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	game = filepath.Join(dir, "Pokémon Omega Ruby.sh")
	body := "#!/bin/sh\ncd \"$(dirname \"$0\")/pocket-native\" || exit 1\nexec ./pocket-native run\n"
	if err := os.WriteFile(game, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	// The build's notes, not a game: only the .sh files directly in the folder
	// are launchers.
	if err := os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, pocketNativeProgramFolder, "games"), 0o755); err != nil {
		t.Fatal(err)
	}
	plain = filepath.Join(root, "Sonic Robo Blast 2.sh")
	if err := os.WriteFile(plain, []byte("#!/bin/bash\n./sonic\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, game, plain
}

func TestPocketNativeLaunchersArePortsRows(t *testing.T) {
	root, game, _ := pocketNativeTestCard(t)
	rows := pocketNativeLaunchers([]string{root})
	if len(rows) != 1 {
		t.Fatalf("%d rows, want the one 3DS game: %+v", len(rows), rows)
	}
	row := rows[0]
	if row.Name != "Pokémon Omega Ruby" || row.Launch != game {
		t.Fatalf("row = %q at %q, want the game's name and script", row.Name, row.Launch)
	}
	if !strings.Contains(row.Detail, "Nintendo 3DS") || strings.Contains(row.Detail, "is missing") {
		t.Fatalf("row detail = %q, want it named as a 3DS game with its program there", row.Detail)
	}
	// The scan of top-level launchers never saw it: that is why this exists.
	if got := scanPortLaunchers([]string{root}); len(got) != 1 || got[0].Name != "Sonic Robo Blast 2" {
		t.Fatalf("top-level scan = %+v, want only the ordinary port", got)
	}
}

func TestPocketNativeHalfInstallSaysWhatIsMissing(t *testing.T) {
	root, _, _ := pocketNativeTestCard(t)
	if err := os.RemoveAll(filepath.Join(root, pocketNativeAppName, pocketNativeProgramFolder)); err != nil {
		t.Fatal(err)
	}
	rows := pocketNativeLaunchers([]string{root})
	if len(rows) != 1 {
		t.Fatalf("%d rows, want the game listed anyway", len(rows))
	}
	if !strings.Contains(rows[0].Detail, "missing") || !strings.Contains(rows[0].Detail, pocketNativeProgramFolder) {
		t.Fatalf("row detail = %q, want the missing program folder named", rows[0].Detail)
	}
}

func TestPocketNativeLauncherSkipsPortMasterGates(t *testing.T) {
	root, game, plain := pocketNativeTestCard(t)
	if !pocketNativeLauncher(game) {
		t.Fatal("a launcher in the Pocket Native folder was not recognised")
	}
	if pocketNativeLauncher(plain) {
		t.Fatal("an ordinary port was taken for a Pocket Native build")
	}
	// Its START_HERE.md's fallback: the launchers moved directly into Ports,
	// beside the program. They start it, so they are told apart by the file.
	moved := filepath.Join(root, "Mario Kart 7.sh")
	body := "#!/bin/sh\nHERE=\"$(dirname \"$0\")\"\nexec \"$HERE/" + pocketNativeProgramFolder + "/pocket-native\" run\n"
	if err := os.WriteFile(moved, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if !pocketNativeLauncher(moved) {
		t.Fatal("a launcher moved into Ports was not recognised")
	}
}

func TestPocketNativeHintNamesTheRouteOnTheHandheld(t *testing.T) {
	if hint := pocketNativeLauncherHint("Xbox"); hint != "" {
		t.Fatalf("another console got the 3DS hint: %q", hint)
	}
	if IsWindows() {
		// On a PC the answer is Azahar (emu_azahar.go): nothing to add.
		if hint := pocketNativeLauncherHint(emu3DSSystem); hint != "" {
			t.Fatalf("Windows got the handheld's hint: %q", hint)
		}
		return
	}
	hint := pocketNativeLauncherHint(emu3DSSystem)
	if !strings.Contains(hint, pocketNativeAppName) || !strings.Contains(hint, "Ports") {
		t.Fatalf("hint = %q, want the Pocket Native route and where its games are", hint)
	}
}
