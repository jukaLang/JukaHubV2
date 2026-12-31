package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A launcher an older JukaHub wrote may lack the ticket step. The hand-off
// asks for one only when the vendor launcher also lacks it.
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
	if err := os.WriteFile(stale, []byte("#!/bin/bash\n"+oldBitsLauncherDirMark+dir+"\n"+
		"# A comment about --sx-run is not a ticket request.\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The ticket step gets the Hub's folders, as its menu passes them, for the
	// game's own folder (not the launcher's).
	ticket, game, folders := oldBitsHandoffTicketSpec(stale)
	if ticket != filepath.Join(hub, "lbhub") || game != "desa" {
		t.Fatalf("ticket = %q for %q, want the Hub's launcher for desa", ticket, game)
	}
	expectedFolders := []string{
		"LBHUB_ROOT=" + oldBitsShellQuote(filepath.Join(portMasterSDRoot, "oldbits")),
		"LBHUB_MENU=" + oldBitsShellQuote(filepath.Join(portMasterSDRoot, "Ports")),
		"LB_HUBD=" + oldBitsShellQuote(filepath.Join(hub, "data")),
	}
	if !reflect.DeepEqual(folders, expectedFolders) {
		t.Fatalf("the Hub's folders are %q", folders)
	}
	// The launcher this build writes asks for its ticket itself, so the
	// hand-off must not add another request.
	current := filepath.Join(launchers, "OldBits - Futurama.sh")
	if err := os.WriteFile(current, []byte("#!/bin/bash\n"+oldBitsLauncherDirMark+dir+"\n"+
		"timeout 5 '"+filepath.Join(hub, "lbhub")+"' --sx-run 'desa'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if ticket, game, folders := oldBitsHandoffTicketSpec(current); ticket != "" || game != "" || !reflect.DeepEqual(folders, expectedFolders) {
		t.Fatalf("the hand-off duplicated the wrapper's ticket request: %q for %q %q", ticket, game, folders)
	}
	// An old JukaHub wrapper can also rely on the vendor's current launcher.
	// The reported Futurama.sh contains the call below.
	vendor := filepath.Join(filepath.Dir(dir), "Desa.sh")
	if err := os.WriteFile(vendor, []byte("#!/bin/bash\ncd \""+dir+"\" || exit 1\n"+
		"LB_RENDER_THREAD=1\ntimeout 5 \"$LBHUB\" --sx-run \"desa\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if ticket, game, folders := oldBitsHandoffTicketSpec(stale); ticket != "" || game != "" || !reflect.DeepEqual(folders, expectedFolders) {
		t.Fatalf("the hand-off duplicated the vendor launcher's ticket request: %q for %q %q", ticket, game, folders)
	}
	// The folder exports still reach an older wrapper even without a
	// separate hand-off ticket request.
	handoff := hakuxHandoffScript(hakuxHandoffSpec{Folders: expectedFolders})
	for _, folder := range expectedFolders {
		if !strings.Contains(handoff, "export "+folder+"\n") {
			t.Fatalf("the hand-off omitted %q without a ticket", folder)
		}
	}
	// The fallback remains for a legacy vendor launcher with no ticket step.
	if err := os.WriteFile(vendor, []byte("#!/bin/bash\ncd \""+dir+"\" || exit 1\n"+
		"LB_RENDER_THREAD=1\n# --sx-run was not available in this version\n"+
		"echo 'old lbhub --sx-run was not used' >/dev/null\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if ticket, game, _ := oldBitsHandoffTicketSpec(stale); ticket != filepath.Join(hub, "lbhub") || game != "desa" {
		t.Fatalf("the hand-off lost the legacy ticket fallback: %q for %q", ticket, game)
	}
	// Without the Hub there is nothing to ask.
	if err := os.RemoveAll(hub); err != nil {
		t.Fatal(err)
	}
	if ticket, game, folders := oldBitsHandoffTicketSpec(stale); ticket != "" || game != "" || folders != nil {
		t.Fatalf("a card without the Hub asked for a ticket: %q for %q %q", ticket, game, folders)
	}
}
