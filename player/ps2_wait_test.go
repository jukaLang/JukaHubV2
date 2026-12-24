package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A press on a PS2 game while an ARMSX2 setup is already running waits for
// that setup and then starts the game, instead of failing with "ARMSX2 is
// still being set up".
func TestPS2PressDuringSetupStartsWhenSetupEnds(t *testing.T) {
	prevSoC, prevApp, prevBusy := emuSpeedTestSoC, appConfig, ps2Busy.Load()
	emuSpeedTestSoC = socA133P
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{ps2Setting: true}}}
	ps2WaitDrop()
	ps2Busy.Store(true)
	t.Cleanup(func() {
		ps2WaitDrop()
		ps2Busy.Store(prevBusy)
		emuSpeedTestSoC = prevSoC
		appConfig = prevApp
		ps2SyncMode(appConfig)
	})

	rom := filepath.Join(t.TempDir(), "GTA San Andreas [!].7z")
	if err := os.WriteFile(rom, []byte("game"), 0o644); err != nil {
		t.Fatal(err)
	}
	game := libraryGame{Title: "GTA San Andreas", System: ps2SystemName, Path: rom}
	started := ""
	launch := func(launcher string) { started = launcher }
	if !ps2LauncherForGame(game, launch) {
		t.Fatal("ps2LauncherForGame did not take the launch")
	}
	if started != "" {
		t.Fatal("game started while the setup was still running")
	}
	// The setup ends: the waiting press starts in the core the setup left.
	ps2Busy.Store(false)
	if !ps2WaitRun("/mnt/SDCARD/RetroArch/.retroarch/cores/armsx2_libretro.so") {
		t.Fatal("the launch pressed during the setup was not kept")
	}
	if started != "/mnt/SDCARD/RetroArch/.retroarch/cores/armsx2_libretro.so" {
		t.Fatalf("waiting launch got core %q, want the setup's core", started)
	}
	if ps2WaitRun("again") {
		t.Fatal("waiting launch ran twice")
	}
}
