package main

// prelaunch_test.go — what the prelaunch cleanup reports and what the port's
// exit says about the hub being stopped (prelaunch.go).

import (
	"strings"
	"testing"
	"time"
)

func TestPrelaunchAfterLineStatesWhatWasFreed(t *testing.T) {
	m := &portLaunchMemory{
		before: portMemReading{RSSMB: 137, FreeMB: 572},
		after:  portMemReading{RSSMB: 61, FreeMB: 703},
		kernel: true,
	}
	if got, want := m.beforeLine(), "before: JukaHub 137 MB resident, 572 MB free"; got != want {
		t.Fatalf("before line = %q, want %q", got, want)
	}
	if got, want := m.afterLine(), "after: JukaHub 61 MB resident, 703 MB free (freed 76 MB resident, 131 MB page cache)"; got != want {
		t.Fatalf("after line = %q, want %q", got, want)
	}
	if m.tight() {
		t.Fatal("703 MB free was reported as tight")
	}
}

func TestPrelaunchTightBelowThePortBudget(t *testing.T) {
	// Three hundred MB left is under the 500 MB a port is given plus the
	// 150 MB of headroom: the launch has to say so rather than promise.
	m := &portLaunchMemory{after: portMemReading{RSSMB: 120, FreeMB: 300}}
	if !m.tight() {
		t.Fatal("300 MB free was not reported as tight")
	}
	// A rise the other way (a cache rebuilt during the cleanup) is not
	// reported as memory freed.
	m = &portLaunchMemory{
		before: portMemReading{RSSMB: 80, FreeMB: 700},
		after:  portMemReading{RSSMB: 92, FreeMB: 650},
	}
	if got := m.afterLine(); strings.Contains(got, "freed 9223372036854775") || !strings.Contains(got, "freed 0 MB resident, 0 MB page cache") {
		t.Fatalf("a setback was reported as a gain: %q", got)
	}
}

func TestWakeFreezeNoticeOnlyAfterALongStall(t *testing.T) {
	defer wakeFreezesReset()
	wakeFreezesReset()
	for i := 0; i < 8; i++ {
		wakeFreezeNote(9 * time.Second)
	}
	wakeFreezeNote(77 * time.Second)
	msg, ok := wakeFreezePortNotice("StreetsOfRage4")
	if !ok {
		t.Fatal("eight freezes, one of 1m17s, made no notice")
	}
	for _, want := range []string{"9 times", "StreetsOfRage4", "1m17s", "StreetsOfRage4 kept the screen", "gives its caches back"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("notice %q does not say %q", msg, want)
		}
	}
	if got, want := wakeFreezesSummary(), "9 during the last port launch (longest 1m17s)"; got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
}

func TestWakeFreezeQuietWhenTheHubWasBarelyStopped(t *testing.T) {
	defer wakeFreezesReset()
	wakeFreezesReset()
	wakeFreezeNote(3 * time.Second)
	if msg, ok := wakeFreezePortNotice("Futura"); ok {
		t.Fatalf("a 3 s stall raised a card: %q", msg)
	}
	if got := wakeFreezesSummary(); got != "1 during the last port launch (longest 3s)" {
		t.Fatalf("summary = %q", got)
	}
}

func TestPortLaunchDiagnosticsWithoutALaunch(t *testing.T) {
	old := portLaunchMemoryLast.Swap(nil)
	defer portLaunchMemoryLast.Store(old)
	if lines := portLaunchDiagnosticsLines(); lines != nil {
		t.Fatalf("no launch should add no lines, got %v", lines)
	}
}

func TestPortLaunchDiagnosticsAfterALaunch(t *testing.T) {
	old := portLaunchMemoryLast.Swap(&portLaunchMemory{
		before: portMemReading{RSSMB: 137, FreeMB: 572},
		after:  portMemReading{RSSMB: 61, FreeMB: 703},
	})
	oldPeak := portLaunchPeakMB.Swap(137)
	defer func() {
		portLaunchMemoryLast.Store(old)
		portLaunchPeakMB.Store(oldPeak)
		wakeFreezesReset()
	}()
	text := strings.Join(portLaunchDiagnosticsLines(), "\n")
	for _, want := range []string{"before 572 MB free / hub 137 MB", "after cleanup 703 MB free / hub 61 MB"} {
		if !strings.Contains(text, want) {
			t.Fatalf("diagnostics %q do not say %q", text, want)
		}
	}
	if !strings.Contains(text, "Peak resident: 137 MB during the last port") {
		t.Fatalf("peak missing from %q", text)
	}
}

func TestSDLImgShowShimSkipsTheSplashAndSaysSo(t *testing.T) {
	script := portSDLImageShowShimScript()
	for _, want := range []string{"#!/bin/sh", "sdl2imgshow is not installed", ">&2", "exit 0"} {
		if !strings.Contains(script, want) {
			t.Fatalf("shim %q does not contain %q", script, want)
		}
	}
}
