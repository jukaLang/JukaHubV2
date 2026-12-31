package main

import (
	"strings"
	"testing"
)

func TestGameReadyNamedCoreInstallable(t *testing.T) {
	index := []coreIndexEntry{
		{Core: "tgbdual", File: "tgbdual_libretro.so.zip", Date: "2026-11-29", CRC32: "157d64f6"},
	}
	for _, file := range []string{"tgbdual_libretro.so", "/mnt/SDCARD/RetroArch/.retroarch/cores/tgbdual_libretro.so"} {
		got, ok := gameReadyNamedCoreInstallable(file, index)
		if !ok || got != "tgbdual" {
			t.Fatalf("%q = %q, %v", file, got, ok)
		}
	}
	for _, file := range []string{"", "not_a_core.so", "windows_only_libretro.so"} {
		if _, ok := gameReadyNamedCoreInstallable(file, index); ok {
			t.Errorf("%q was offered without an index entry", file)
		}
	}
	if _, ok := gameReadyNamedCoreInstallable("gambatte_libretro.so", index); ok {
		t.Fatal("a core missing from the index was offered")
	}
}

func TestGameReadyFixForMissingCore(t *testing.T) {
	netMon.mu.Lock()
	wasChecked, wasOnline := netMon.checked, netMon.online
	netMon.checked, netMon.online = true, true
	netMon.mu.Unlock()
	defer func() {
		netMon.mu.Lock()
		netMon.checked, netMon.online = wasChecked, wasOnline
		netMon.mu.Unlock()
	}()

	prev := emuUpdateState.indexed
	emuUpdateState.indexed = map[string]coreIndexEntry{
		"tgbdual": {Core: "tgbdual", File: "tgbdual_libretro.so.zip", Date: "2026-11-29"},
	}
	defer func() { emuUpdateState.indexed = prev }()

	issue := gameReadyIssue{
		launchIssue: launchIssue{Title: "The tgbdual core is not installed", Files: []string{"tgbdual_libretro.so"}},
		kind:        gameReadyKindCore,
		block:       true,
	}
	label, fix := gameReadyFixFor(libraryGame{}, gameReadyResult{}, []gameReadyIssue{issue})
	if !strings.HasPrefix(label, "Install ") {
		t.Fatalf("fix label = %q", label)
	}
	if fix == nil {
		t.Fatal("the install fix is missing")
	}
}
