package main

import (
	"path/filepath"
	"testing"
	"time"
)

// TestXpackPlanStartSceneSkipsRelaunchAndUpdateRestart guards the pack start
// screen after an update: it belongs to a fresh start of the device, not to
// the restart the update makes (which left the player on the video screen
// instead of Home) or any other relaunch inside the boot.
func TestXpackPlanStartSceneSkipsRelaunchAndUpdateRestart(t *testing.T) {
	oldPath := startupStatePathOverride
	statePath := filepath.Join(t.TempDir(), "startup-state.json")
	startupStatePathOverride = statePath
	oldBootID, oldUptime := bootOSBootIDFn, bootOSUptimeFn
	bootOSUptimeFn = func() (time.Duration, bool) { return 0, false }
	oldApplied := updateAppliedThisStart
	oldTasks := deferredStartup.tasks
	t.Cleanup(func() {
		startupStatePathOverride = oldPath
		bootOSBootIDFn, bootOSUptimeFn = oldBootID, oldUptime
		updateAppliedThisStart = oldApplied
		deferredStartup.tasks = oldTasks
	})
	cfg := &Config{Variables: Variables{Custom: map[string]interface{}{xpackStartSceneKey: "Tube"}}}
	last := time.Now().Add(-time.Minute)

	// The last start was in the boot before this one: a fresh start opens
	// the pack's start screen once the first frame is up.
	if err := saveStartupState(statePath, startupState{Version: startupStateVersion, LastLaunch: last, BootID: "boot-before"}); err != nil {
		t.Fatal(err)
	}
	bootOSBootIDFn = func() string { return "boot-now" }
	updateAppliedThisStart = false
	deferredStartup.tasks = nil
	xpackPlanStartScene(cfg)
	if len(deferredStartup.tasks) != 1 || deferredStartup.tasks[0].name != "xpack-start" {
		t.Fatalf("fresh start queued %d tasks, want the pack start screen", len(deferredStartup.tasks))
	}

	// A relaunch in the same boot stays on Home.
	if err := saveStartupState(statePath, startupState{Version: startupStateVersion, LastLaunch: time.Now(), BootID: "boot-now"}); err != nil {
		t.Fatal(err)
	}
	deferredStartup.tasks = nil
	xpackPlanStartScene(cfg)
	if len(deferredStartup.tasks) != 0 {
		t.Fatal("same-boot relaunch queued the pack start screen")
	}

	// The first start after an update restart stays on Home too, wherever
	// the kernel's boot id is unknown and the old last launch is long ago.
	if err := saveStartupState(statePath, startupState{Version: startupStateVersion, LastLaunch: last, BootID: "boot-before"}); err != nil {
		t.Fatal(err)
	}
	updateAppliedThisStart = true
	deferredStartup.tasks = nil
	xpackPlanStartScene(cfg)
	if len(deferredStartup.tasks) != 0 {
		t.Fatal("first start after an update queued the pack start screen")
	}
}
