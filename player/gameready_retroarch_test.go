package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGameReadyRetroArchQuick(t *testing.T) {
	dir := t.TempDir()
	ra := filepath.Join(dir, "RetroArch")
	if err := os.MkdirAll(ra, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "fceumm.sh")
	body := "#!/bin/sh\nRA_DIR=./RetroArch\ncd $RA_DIR/\nHOME=$RA_DIR/ $RA_DIR/ra64.trimui -v -L $RA_DIR/.retroarch/cores/fceumm_libretro.so \"$@\"\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	issue, ok := gameReadyRetroArchQuick(script)
	if !ok {
		t.Fatal("a missing RetroArch was not found before the launch")
	}
	if issue.Title != "The launch script could not find RetroArch" || len(issue.Files) != 1 || issue.Files[0] != filepath.Join(ra, "ra64.trimui") {
		t.Fatalf("issue = %+v", issue)
	}

	// A real binary at the called path clears the finding.
	if err := os.WriteFile(filepath.Join(ra, "ra64.trimui"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := gameReadyRetroArchQuick(script); ok {
		t.Fatal("a script (the loader firmware uses) was refused as RetroArch")
	}
}

func TestGameReadyRetroArchFixInstallsBeforeLaunch(t *testing.T) {
	netMon.mu.Lock()
	wasChecked, wasOnline := netMon.checked, netMon.online
	netMon.checked, netMon.online = true, true
	netMon.mu.Unlock()
	defer func() {
		netMon.mu.Lock()
		netMon.checked, netMon.online = wasChecked, wasOnline
		netMon.mu.Unlock()
	}()

	issue := gameReadyIssue{
		launchIssue: launchIssue{Title: "The launch script could not find RetroArch"},
		kind:        gameReadyKindRetroArch,
		block:       true,
	}
	label, fix := gameReadyFixFor(libraryGame{}, gameReadyResult{}, []gameReadyIssue{issue})
	if !strings.Contains(strings.ToLower(label), "retroarch") || fix == nil {
		t.Fatalf("fix = %q, fix present = %v", label, fix != nil)
	}
}
