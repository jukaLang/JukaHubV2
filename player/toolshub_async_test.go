package main

import (
	"sync/atomic"
	"testing"
	"time"
)

// TestToolsHubReadsCardValuesOffTheRenderThread: the hub's card values (the
// toolbox and audit counts, which stat every tool path and walk PATH for every
// audit tool) are read on a background task. Opening the hub while that read
// is slow must return at once and keep the last values, then publish the new
// ones when the read finishes (toolshub.go). In tmp/scenes-final.log the old
// synchronous read held the UI thread for 1.6 s when Tools opened.
func TestToolsHubReadsCardValuesOffTheRenderThread(t *testing.T) {
	oldRead := toolsHubReadDiskFn
	toolsHubDisk.mu.Lock()
	oldVals, oldBusy := toolsHubDisk.values, toolsHubDisk.inFlight
	toolsHubDisk.values, toolsHubDisk.inFlight = toolsHubDiskValues{toolbox: "1 of 3 installed", toolboxReady: true}, false
	toolsHubDisk.mu.Unlock()
	t.Cleanup(func() {
		toolsHubReadDiskFn = oldRead
		toolsHubDisk.mu.Lock()
		toolsHubDisk.values, toolsHubDisk.inFlight = oldVals, oldBusy
		toolsHubDisk.mu.Unlock()
	})

	release := make(chan struct{})
	var calls atomic.Int32
	toolsHubReadDiskFn = func() toolsHubDiskValues {
		if calls.Add(1) == 1 {
			<-release
		}
		return toolsHubDiskValues{toolbox: "2 of 3 installed", toolboxReady: true, audit: "1 of 4 installed", auditReady: true}
	}
	waitIdle := func() bool {
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			toolsHubDisk.mu.Lock()
			busy := toolsHubDisk.inFlight
			toolsHubDisk.mu.Unlock()
			if !busy {
				return true
			}
		}
		return false
	}

	start := time.Now()
	toolsHubRefreshSlow(&Config{})
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("toolsHubRefreshSlow waited %s for the card read", d)
	}
	if v := toolsHubDiskSnapshot(); v.toolbox != "1 of 3 installed" {
		t.Fatalf("snapshot %+v, want the previous values while the read runs", v)
	}
	if s := toolsHub.slow; s.toolbox != "1 of 3 installed" || !s.toolboxReady {
		t.Fatalf("hub slow values %+v, want the previous card values", s)
	}
	// The background task starts on its own goroutine: wait until it is in
	// the stub, then check that a second look starts no second read.
	for deadline := time.Now().Add(2 * time.Second); calls.Load() == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the background card read did not start")
		}
	}
	toolsHubRefreshSlow(&Config{})
	time.Sleep(20 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		t.Fatalf("started %d card reads while one was running, want 1", got)
	}
	close(release)
	if !waitIdle() {
		t.Fatal("the background card read did not finish")
	}
	if v := toolsHubDiskSnapshot(); v.toolbox != "2 of 3 installed" || v.audit != "1 of 4 installed" || !v.auditReady || !v.toolboxReady {
		t.Fatalf("published %+v, want the new card values", v)
	}
	toolsHubRefreshSlow(&Config{})
	if s := toolsHub.slow; s.toolbox != "2 of 3 installed" || s.audit != "1 of 4 installed" || !s.auditReady {
		t.Fatalf("hub slow values %+v, want the new card values", s)
	}
	if !waitIdle() {
		t.Fatal("the refresh task did not finish")
	}
}
