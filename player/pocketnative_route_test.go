package main

// pocketnative_route_test.go proves the 3DS route over a simulated Pocket
// Native install, through the functions the app itself calls: the Ports panel's
// buildPortEntries over a card's real Ports roots, the launch route
// portLaunchNeedsPortMaster (which every PortMaster gate in startPortScript
// asks), portBuildLaunchPlan (what the launch then runs), and startPortScript's
// own refusal of a half-installed game. No game data: the launcher and the
// program folder are dummies, as a Pocket Native build is one .sh per game
// beside its pocket-native folder (pocketnative.go).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pocketNativeRouteCard builds a card's Ports root as Pocket Native's
// START_HERE.md leaves it: one .sh per game, directly in the Pocket Native
// folder, with the pocket-native folder beside it.
func pocketNativeRouteCard(t *testing.T) (card, launcher, plain string) {
	t.Helper()
	card = t.TempDir()
	ports := filepath.Join(card, "Ports")
	dir := filepath.Join(ports, pocketNativeAppName)
	if err := os.MkdirAll(filepath.Join(dir, pocketNativeProgramFolder, "games"), 0o755); err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(dir, "Pokémon Omega Ruby.sh")
	body := "#!/bin/sh\nHERE=\"$(dirname \"$0\")\"\nexec \"$HERE/" + pocketNativeProgramFolder + "/pocket-native\" run\n"
	if err := os.WriteFile(game, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	plain = filepath.Join(ports, "Sonic Robo Blast 2.sh")
	if err := os.WriteFile(plain, []byte("#!/bin/bash\n./sonic\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return card, game, plain
}

// TestPortsPanelListsPocketNativeWithoutPortMaster: the panel's own builder,
// over the card's real Ports roots, shows the 3DS game as a row both with no
// PortMaster on the card and with one.
func TestPortsPanelListsPocketNativeWithoutPortMaster(t *testing.T) {
	card, launcher, _ := pocketNativeRouteCard(t)
	roots := portRoots(card)
	find := func(entries []portEntry) (portEntry, bool) {
		for _, e := range entries {
			if e.Name == "Pokémon Omega Ruby" {
				return e, true
			}
		}
		return portEntry{}, false
	}

	bare := buildPortEntries("", roots)
	if len(bare) == 0 || !bare[0].Install || bare[0].Name != portMasterAppName {
		t.Fatalf("no PortMaster on the card: the install row is not first: %+v", bare)
	}
	row, ok := find(bare)
	if !ok {
		t.Fatalf("no PortMaster on the card: the 3DS game is not a Ports row: %+v", bare)
	}
	if row.Status != emuAvailable || row.Launch != launcher {
		t.Fatalf("row = %+v, want it startable and launched from %s", row, launcher)
	}
	if !strings.Contains(row.Detail, "Nintendo 3DS") {
		t.Fatalf("row detail = %q, want it named as a 3DS game", row.Detail)
	}

	installed := buildPortEntries(filepath.Join(card, "Apps", "PortMaster", "PortMaster.sh"), roots)
	rows, first := 0, portEntry{}
	for _, e := range installed {
		if e.Name == "Pokémon Omega Ruby" {
			if rows == 0 {
				first = e
			}
			rows++
		}
	}
	if rows != 1 {
		t.Fatalf("with PortMaster installed the 3DS game has %d rows, want one: %+v", rows, installed)
	}
	if first.Launch != launcher {
		t.Fatalf("with PortMaster installed the 3DS row launches %q, want %q", first.Launch, launcher)
	}
}

// TestPocketNativeStartSkipsPortMasterInstallPath: the route the launch takes,
// and the command it would run. A Pocket Native launcher asks for none of
// PortMaster's gates — so no PortMaster install, no runtime download — and the
// plan is the game's own .sh under the shell, in its own folder.
func TestPocketNativeStartSkipsPortMasterInstallPath(t *testing.T) {
	card, launcher, plain := pocketNativeRouteCard(t)
	if portLaunchNeedsPortMaster("Pokémon Omega Ruby", launcher) {
		t.Fatal("a Pocket Native game would go through PortMaster's files and runtimes")
	}
	if !portLaunchNeedsPortMaster("Sonic Robo Blast 2", plain) {
		t.Fatal("an ordinary port skipped PortMaster's files and runtimes")
	}
	if !portLaunchNeedsPortMaster(portMasterAppName, filepath.Join(card, "Apps", "PortMaster", "PortMaster.sh")) {
		t.Fatal("PortMaster's own app skipped PortMaster's files")
	}

	// The launch's plan, with the route set to direct as a card can set it
	// (ports_env.go's portLaunchVia): the .sh it points at is the game.
	config := &Config{}
	config.Variables.Custom = map[string]interface{}{portLaunchViaKey: "direct"}
	plan := portBuildLaunchPlan(config, launcher, false)
	if plan.Mode != portLaunchDirect {
		t.Fatalf("plan mode = %v, want the script started directly", plan.Mode)
	}
	if plan.Dir != filepath.Dir(launcher) {
		t.Fatalf("plan dir = %q, want the Pocket Native folder %q", plan.Dir, filepath.Dir(launcher))
	}
	if got := plan.Args[len(plan.Args)-1]; got != launcher {
		t.Fatalf("plan runs %q, want the game's launcher %q (args %v)", got, launcher, plan.Args)
	}
}

// TestPocketNativeHalfInstallCannotStart: with the pocket-native folder gone,
// the panel row says what is missing and the launch itself is refused by
// startPortScript, before the card or the library is touched.
func TestPocketNativeHalfInstallCannotStart(t *testing.T) {
	card, launcher, _ := pocketNativeRouteCard(t)
	if err := os.RemoveAll(filepath.Join(filepath.Dir(launcher), pocketNativeProgramFolder)); err != nil {
		t.Fatal(err)
	}
	entries := buildPortEntries(filepath.Join(card, "Apps", "PortMaster", "PortMaster.sh"), portRoots(card))
	var row portEntry
	found := false
	for _, e := range entries {
		if e.Name == "Pokémon Omega Ruby" {
			row, found = e, true
		}
	}
	if !found || !strings.Contains(row.Detail, "missing") || !strings.Contains(row.Detail, pocketNativeProgramFolder) {
		t.Fatalf("half install: row = %+v, want it flagging the missing %s folder", row, pocketNativeProgramFolder)
	}
	err := startPortScript("Pokémon Omega Ruby", launcher)
	if err == nil {
		t.Fatal("startPortScript started a half-installed Pocket Native game")
	}
	if !strings.Contains(err.Error(), "missing") || !strings.Contains(err.Error(), pocketNativeProgramFolder) {
		t.Fatalf("refusal = %q, want it naming the missing program folder", err)
	}
}
