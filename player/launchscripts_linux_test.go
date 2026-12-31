//go:build linux

package main

// launchscripts_linux_test.go — the screenshot announce file a screen-taking
// child is given: JUKAHUB_SCREENSHOT_FLASH reaches the child's environment
// beside the request files, and announcing a saved picture writes exactly one
// line to exactly that path (launchscripts_linux.go shotFlashNotify, read by
// player/androidrt/src/shotflash.c).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShotRequestChildEnvAnnouncesTheFlashFile(t *testing.T) {
	env := shotRequestChildEnv([]string{"PATH=/bin"})

	var got string
	for _, kv := range env {
		if name, value, ok := strings.Cut(kv, "="); ok && name == "JUKAHUB_SCREENSHOT_FLASH" {
			got = value
		}
	}
	if got != shotFlashFile {
		t.Fatalf("JUKAHUB_SCREENSHOT_FLASH = %q, want %q", got, shotFlashFile)
	}
	if shotFlashFile == shotRequestLast || shotFlashFile == shotRequestFile {
		t.Fatalf("the flash file %q is one of the request files; only a request may write those", shotFlashFile)
	}

	// A child that already has its own announce file keeps it, like the other
	// two screenshot paths.
	own := shotRequestChildEnv([]string{"JUKAHUB_SCREENSHOT_FLASH=/somewhere/else"})
	count := 0
	for _, kv := range own {
		if strings.HasPrefix(kv, "JUKAHUB_SCREENSHOT_FLASH=") {
			count++
			if kv != "JUKAHUB_SCREENSHOT_FLASH=/somewhere/else" {
				t.Fatalf("the child's own announce file was replaced: %q", kv)
			}
		}
	}
	if count != 1 {
		t.Fatalf("JUKAHUB_SCREENSHOT_FLASH appears %d times, want 1", count)
	}
}

func TestShotFlashNotifyWritesTheSavedPath(t *testing.T) {
	dir := t.TempDir()
	orig := shotFlashFile
	shotFlashFile = filepath.Join(dir, "screenshot.flash")
	defer func() { shotFlashFile = orig }()

	// A failure costs only the confirmation, never the picture: the call
	// answers without panicking even where the folder cannot be made.
	shotFlashNotify("/shots/game_0001.png")

	got, err := os.ReadFile(shotFlashFile)
	if err != nil {
		t.Fatalf("the announce file was not written: %v", err)
	}
	if string(got) != "/shots/game_0001.png\n" {
		t.Fatalf("announce = %q, want the path and one newline", got)
	}

	// The next screenshot replaces the line rather than appending: the child
	// reads one path, and a stale one must not flash again.
	shotFlashNotify("/shots/game_0002.png")
	got, err = os.ReadFile(shotFlashFile)
	if err != nil {
		t.Fatalf("the announce file was not rewritten: %v", err)
	}
	if string(got) != "/shots/game_0002.png\n" {
		t.Fatalf("announce = %q, want only the newest path", got)
	}
}
