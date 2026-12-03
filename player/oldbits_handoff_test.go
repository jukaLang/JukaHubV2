package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// A launcher an older JukaHub wrote has no launch-ticket step, and a game can
// refuse on a stale ticket: the hand-off asks the Hub for one then
// (JH-UHTUGD's 602-byte script, JH-59P4SK's 618-byte one).
func TestOldBitsHandoffTicketForAStaleLauncher(t *testing.T) {
	oldRoot := portMasterSDRoot
	portMasterSDRoot = t.TempDir()
	defer func() { portMasterSDRoot = oldRoot }()
	ports := filepath.Join(portMasterSDRoot, "Ports")
	hub := filepath.Join(ports, "oldbits-hub")
	if err := os.MkdirAll(hub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hub, "lbhub"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ports, oldBitsHubScriptName), []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(portMasterSDRoot, "oldbits", "desa")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	launchers := filepath.Join(ports, "OldBits")
	if err := os.MkdirAll(launchers, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(launchers, "OldBits - Disney's Extreme Skate Adventure.sh")
	if err := os.WriteFile(stale, []byte("#!/bin/bash\n"+oldBitsLauncherDirMark+dir+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The ticket step gets the Hub's folders, as its menu passes them, for the
	// game's own folder (not the launcher's).
	ticket, game, folders := oldBitsHandoffTicketSpec(stale)
	if ticket != filepath.Join(hub, "lbhub") || game != "desa" {
		t.Fatalf("ticket = %q for %q, want the Hub's launcher for desa", ticket, game)
	}
	if !reflect.DeepEqual(folders, []string{
		"LBHUB_ROOT=" + oldBitsShellQuote(filepath.Join(portMasterSDRoot, "oldbits")),
		"LBHUB_MENU=" + oldBitsShellQuote(filepath.Join(portMasterSDRoot, "Ports")),
		"LB_HUBD=" + oldBitsShellQuote(filepath.Join(hub, "data")),
	}) {
		t.Fatalf("the Hub's folders are %q", folders)
	}
	// The launcher this build writes asks for its ticket itself, and the
	// hand-off asks again: a prep that failed silently must not leave the game
	// on a stale ticket (JH-8Q7Y8S's #5532).
	current := filepath.Join(launchers, "OldBits - Futurama.sh")
	if err := os.WriteFile(current, []byte("#!/bin/bash\n"+oldBitsLauncherDirMark+dir+"\n"+
		"timeout 5 '"+filepath.Join(hub, "lbhub")+"' --sx-run 'desa'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if ticket, game, _ := oldBitsHandoffTicketSpec(current); ticket != filepath.Join(hub, "lbhub") || game != "desa" {
		t.Fatalf("a launcher that asks its own ticket got no ticket from the hand-off: %q for %q", ticket, game)
	}
	// Without the Hub there is nothing to ask.
	if err := os.RemoveAll(hub); err != nil {
		t.Fatal(err)
	}
	if ticket, game, folders := oldBitsHandoffTicketSpec(stale); ticket != "" || game != "" || folders != nil {
		t.Fatalf("a card without the Hub asked for a ticket: %q for %q %q", ticket, game, folders)
	}
}
