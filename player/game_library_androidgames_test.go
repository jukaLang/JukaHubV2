package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAndroidLibraryBusyLaunchIsRefusal: pressing Play again while the same
// Android game is still starting (or already running) is a refusal, not a
// launch failure — it stays a toast and never opens the launch-failure card
// with its bug report (JH-AUB6TP).
func TestAndroidLibraryBusyLaunchIsRefusal(t *testing.T) {
	dir := t.TempDir()
	dataDir := t.TempDir()
	prevDir, prevRoots := gameProfilesDirOverride, gameProfileRootsOverride
	gameProfilesDirOverride = dataDir
	gameProfileRootsOverride = []string{dir}
	invalidateGameProfileCache()
	t.Cleanup(func() {
		gameProfilesDirOverride, gameProfileRootsOverride = prevDir, prevRoots
		invalidateGameProfileCache()
		gameProfileReleaseStart("apk-testbusy")
		gameProfileSetRunning("apk-testbusy", 0)
	})

	apk := filepath.Join(dir, "game.apk")
	if err := os.WriteFile(apk, []byte("PK\x03\x04"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := GameProfile{
		SchemaVersion: gameProfileSchemaVersion,
		ID:            "apk-testbusy", Title: "Roblox", Runtime: gameRuntimeAndroidPak,
		Dir: dir, Executable: "game.apk", MainLib: "libgame.so",
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "local"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "local", apkStoreProfilePrefix+p.ID+".json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	game := libraryGame{Path: apk, System: androidLibrarySystem, Title: "Roblox"}

	if !gameProfileClaimStart(p.ID) {
		t.Fatal("could not claim the profile's start for the test")
	}
	err = launchAndroidLibraryGameAnyway(game, false)
	if err == nil || !strings.Contains(err.Error(), "already starting") {
		t.Fatalf("launch while starting = %v, want already starting", err)
	}
	var refused *launchRefusedError
	if !errors.As(err, &refused) {
		t.Fatalf("launch while starting returned %T (%v), want a launch refusal (a toast, not the failure card)", err, err)
	}
	// launchLibraryFailed leaves a refusal untouched: nothing is logged as
	// "did not start" and no card opens.
	rec := launchRecordForGame(game, androidLibraryLauncher)
	if got := launchLibraryFailed(rec, err); got != err {
		t.Fatalf("launchLibraryFailed changed a busy refusal: %v", got)
	}

	gameProfileReleaseStart(p.ID)
	gameProfileSetRunning(p.ID, 12345)
	err = launchAndroidLibraryGameAnyway(game, false)
	if err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("launch while running = %v, want already running", err)
	}
	if !errors.As(err, &refused) {
		t.Fatalf("launch while running returned %T (%v), want a launch refusal", err, err)
	}
}
