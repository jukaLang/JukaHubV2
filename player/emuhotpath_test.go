package main

// emuhotpath_test.go — the emulator layer's shared paths must not read the card
// per frame or per launch.
//
// Two of them did: the OpenBOR hint's engine-folder lookup stat'ed every Ports
// root on each call, and the launch path's resolved launcher read
// game-launchers.json per console and built the whole emulator catalog the
// first time. Both are memoized until invalidateEmulatorCache, which every
// install, every launcher choice and every panel refresh calls
// (extra_systems.go, game_library.go, emulators.go). These tests are what fails
// if that memoization is removed: the counters are raised at the filesystem
// calls themselves, so a regression shows up as 60 reads instead of one.

import "testing"

// TestOpenBORHintLookupReadsTheCardOnce is 60 frames of the OpenBOR hint's
// engine-folder lookup: one pass over the Ports roots, then one more after an
// explicit invalidation — never one per frame.
func TestOpenBORHintLookupReadsTheCardOnce(t *testing.T) {
	invalidateOpenBORPortDir()
	before := openBORPortDirStats()
	for i := 0; i < 60; i++ {
		_ = extraOpenBORPortDir()
	}
	first := openBORPortDirStats() - before
	if first == 0 {
		t.Fatal("the lookup never read the card, so this test exercises nothing")
	}
	if first > 8 {
		t.Fatalf("60 frames of the OpenBOR lookup made %d stats, want one pass over the Ports roots", first)
	}

	invalidateOpenBORPortDir()
	_ = extraOpenBORPortDir()
	if got := openBORPortDirStats() - before; got != 2*first {
		t.Fatalf("after an invalidation the lookup made %d stats in total, want %d (one more pass)", got, 2*first)
	}
}

// TestLaunchPathDoesNotRebuildTheCatalogPerLaunch resolves the same console 60
// times — the library's round and every start do — and asserts the catalog was
// built once and the launcher overrides read once, then once more each after
// an invalidation.
func TestLaunchPathDoesNotRebuildTheCatalogPerLaunch(t *testing.T) {
	invalidateEmulatorCache()
	buildsBefore, readsBefore := emuCatalogBuilds(), gameLauncherOverrideReads()

	for i := 0; i < 60; i++ {
		resolveGameLauncher(gameLauncherTestSystem())
	}
	if got := emuCatalogBuilds() - buildsBefore; got != 1 {
		t.Fatalf("60 starts built the emulator catalog %d times, want 1", got)
	}
	if got := gameLauncherOverrideReads() - readsBefore; got != 1 {
		t.Fatalf("60 starts read game-launchers.json %d times, want 1", got)
	}

	// An install or a launcher choice drops both memos; the next ask sees the
	// change with exactly one more read each.
	invalidateEmulatorCache()
	resolveGameLauncher(gameLauncherTestSystem())
	if got := emuCatalogBuilds() - buildsBefore; got != 2 {
		t.Fatalf("after an invalidation the catalog was built %d times, want 2", got)
	}
	if got := gameLauncherOverrideReads() - readsBefore; got != 2 {
		t.Fatalf("after an invalidation game-launchers.json was read %d times, want 2", got)
	}

	// And the memo holds again: more starts stay at the same counts.
	for i := 0; i < 60; i++ {
		resolveGameLauncher(gameLauncherTestSystem())
	}
	if got := emuCatalogBuilds() - buildsBefore; got != 2 {
		t.Fatalf("60 more starts built the catalog %d times in total, want 2", got)
	}
	if got := gameLauncherOverrideReads() - readsBefore; got != 2 {
		t.Fatalf("60 more starts read game-launchers.json %d times in total, want 2", got)
	}
}

// gameLauncherTestSystem is a console resolveGameLauncher has to look up — one
// of the emulated ones, not a stand-in that returns before the memo.
func gameLauncherTestSystem() string { return "Nintendo 3DS" }

// TestCatalogIsBuiltOnceForSixtyLooks is the catalog's own memo, which the
// launch path and the page share: many looks, one build from the card, and one
// more only when something invalidates it. It fails if the memo in
// emulatorEntries is removed (60 builds), which the launch-path test above
// could not see through its own launcher memo.
func TestCatalogIsBuiltOnceForSixtyLooks(t *testing.T) {
	invalidateEmulatorCache()
	before := emuCatalogBuilds()
	for i := 0; i < 60; i++ {
		_ = emulatorEntries()
	}
	if got := emuCatalogBuilds() - before; got != 1 {
		t.Fatalf("60 looks built the emulator catalog %d times, want 1", got)
	}
	invalidateEmulatorCache()
	_ = emulatorEntries()
	if got := emuCatalogBuilds() - before; got != 2 {
		t.Fatalf("after an invalidation the catalog was built %d times, want 2", got)
	}
}
