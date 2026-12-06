package main

// gamediag_tracks_test.go — a disc's index files are checked for what a core
// really needs: the tracks beside the .cue/.gdi, whole. A report on a card
// whose FAT was not shut down cleanly can name a track that exists but holds
// nothing, and "JukaHub found no missing … game file" was true and useless
// (JH-TR9NMQ).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGameDiagDiscTracksWholeAndEmpty(t *testing.T) {
	dir := t.TempDir()
	cue := filepath.Join(dir, "Game.cue")
	write := func(name, text string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if err := os.WriteFile(cue, []byte(
		"FILE \"Game (Track 1).bin\" BINARY\n"+
			"  TRACK 01 MODE2/2352\n"+
			"FILE \"Game (Track 2).bin\" BINARY\n"+
			"  TRACK 02 AUDIO\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	write("Game (Track 1).bin", "data")
	write("Game (Track 2).bin", "")

	issues := gameDiagROMIssues("PlayStation", cue)
	var empty, missing bool
	for _, is := range issues {
		switch {
		case strings.Contains(is.Title, "empty (0 bytes)"):
			empty = true
			if len(is.Files) != 1 || is.Files[0] != "Game (Track 2).bin" {
				t.Fatalf("the empty-track finding names %v", is.Files)
			}
			if !strings.Contains(is.Detail, "Copy the game onto the card again") {
				t.Fatalf("the finding does not say what to do: %q", is.Detail)
			}
		case strings.Contains(is.Title, "lists are missing"):
			missing = true
		}
	}
	if !empty {
		t.Fatalf("a 0-byte track the cue names got no finding: %v", issues)
	}
	if missing {
		t.Fatalf("a present track was reported missing: %v", issues)
	}

	// A named track that is not there at all keeps its own finding, and is not
	// called empty.
	if err := os.Remove(filepath.Join(dir, "Game (Track 2).bin")); err != nil {
		t.Fatal(err)
	}
	issues = gameDiagROMIssues("PlayStation", cue)
	for _, is := range issues {
		if strings.Contains(is.Title, "empty (0 bytes)") {
			t.Fatalf("a missing track was called empty: %v", issues)
		}
		if strings.Contains(is.Title, "lists are missing") {
			return
		}
	}
	t.Fatalf("a missing track got no finding: %v", issues)
}
