package main

// gamediag_3ds_test.go — the JH-AE9STF card: a 3DS game named "Decrypted"
// whose NCSD header still says encrypted, which Azahar refuses at once.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGameDiagNamesEncrypted3DSROM(t *testing.T) {
	dir := t.TempDir()
	encrypted := filepath.Join(dir, "Bravely Default (USA) (En,Ja,Fr,De,Es,It) Decrypted.3ds")
	decrypted := filepath.Join(dir, "Decrypted Proper.3ds")
	pocketNativeTestNCSD(t, encrypted, 0x00)
	pocketNativeTestNCSD(t, decrypted, 0x04)

	issues := gameDiagROMIssues(emu3DSSystem, encrypted)
	if len(issues) != 1 || issues[0].Level != int(gameDiagSure) || !strings.Contains(issues[0].Title, "encrypted") {
		t.Fatalf("issues for the encrypted ROM = %+v, want one sure encrypted finding", issues)
	}
	if !strings.Contains(issues[0].Detail, "Decrypted") || !strings.Contains(issues[0].Detail, "Pocket Native") {
		t.Fatalf("detail = %q, want the flag note and the Pocket Native route", issues[0].Detail)
	}
	if got := gameDiagROMIssues(emu3DSSystem, decrypted); len(got) != 0 {
		t.Fatalf("issues for the decrypted ROM = %+v, want none", got)
	}
}

func TestGameDiagNamesEncrypted3DSROMFromAzaharLog(t *testing.T) {
	dir := t.TempDir()
	rom := filepath.Join(dir, "Game.3ds")
	if err := os.WriteFile(rom, []byte("placeholder"), 0o644); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		"[INFO] [Environ]: SET_MESSAGE: This ROM is encrypted and must be decrypted before use with Azahar.",
		"[ERROR] [Content]: Failed to load content",
	}
	issues, _, failed := gameDiagLogFindings(lines, rom, dir)
	if !failed {
		t.Fatal("the load failure line did not mark the log as failed")
	}
	found := false
	for _, is := range issues {
		if is.Level == int(gameDiagSure) && strings.Contains(is.Title, "encrypted") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("issues = %+v, want the encrypted 3DS finding", issues)
	}

	// The static check and the log line name the same file: the merged
	// report carries the finding once, not twice.
	static := []launchIssue{gameDiagEncrypted3DSIssue(rom)}
	merged := gameDiagMergeIssues(static, issues)
	count := 0
	for _, is := range merged {
		if strings.Contains(is.Title, "encrypted") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("merged report has %d encrypted findings, want 1: %+v", count, merged)
	}
}
