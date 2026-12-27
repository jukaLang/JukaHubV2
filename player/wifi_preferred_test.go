package main

// Tests for the preferred Wi-Fi order and its place in the keeper's pick. No
// test touches a radio: the store is pointed at a temp data folder and the pick
// is a pure function over saved and scanned lists.

import (
	"os"
	"path/filepath"
	"testing"
)

func resetPreferredWifiForTest(t *testing.T) {
	t.Helper()
	wifiPreferredState.mu.Lock()
	wifiPreferredState.loaded = true
	wifiPreferredState.ssids = nil
	wifiPreferredState.mu.Unlock()
	t.Cleanup(func() {
		wifiPreferredState.mu.Lock()
		wifiPreferredState.loaded = false
		wifiPreferredState.ssids = nil
		wifiPreferredState.mu.Unlock()
	})
}

func TestPreferredWifiOrderMemory(t *testing.T) {
	resetPreferredWifiForTest(t)
	oldDir := bkupDataDirOverride
	bkupDataDirOverride = t.TempDir()
	t.Cleanup(func() { bkupDataDirOverride = oldDir })

	if preferredWifiIs("HomeNet") {
		t.Fatal("fresh list must not contain HomeNet")
	}
	if !preferredWifiToggle("HomeNet") {
		t.Fatal("toggle on must report true")
	}
	if !preferredWifiSet("PhoneHotspot", true) {
		t.Fatal("set on must report true")
	}
	if got := preferredWifiOrder(); len(got) != 2 || got[0] != "HomeNet" || got[1] != "PhoneHotspot" {
		t.Fatalf("order = %v, want [HomeNet PhoneHotspot]", got)
	}
	if preferredWifiRank("HomeNet") != 1 || preferredWifiRank("PhoneHotspot") != 2 || preferredWifiRank("Cafe") != 0 {
		t.Fatalf("ranks = %d, %d, %d; want 1, 2, 0",
			preferredWifiRank("HomeNet"), preferredWifiRank("PhoneHotspot"), preferredWifiRank("Cafe"))
	}
	if preferredWifiMove("HomeNet", -1) {
		t.Fatal("first entry must not move up")
	}
	if !preferredWifiMove("HomeNet", 1) {
		t.Fatal("move down must report true")
	}
	if got := preferredWifiOrder(); got[0] != "PhoneHotspot" || got[1] != "HomeNet" {
		t.Fatalf("after move down order = %v, want [PhoneHotspot HomeNet]", got)
	}
	if preferredWifiMove("PhoneHotspot", -1) {
		t.Fatal("first entry must not move up after the swap")
	}
	if !preferredWifiMove("HomeNet", -1) {
		t.Fatal("move up must report true")
	}
	if got := preferredWifiOrder(); got[0] != "HomeNet" || got[1] != "PhoneHotspot" {
		t.Fatalf("after move up order = %v, want [HomeNet PhoneHotspot]", got)
	}
	if preferredWifiToggle("HomeNet") {
		t.Fatal("toggle off must report false")
	}
	if preferredWifiIs("HomeNet") || preferredWifiRank("PhoneHotspot") != 1 {
		t.Fatalf("after toggle off: HomeNet=%v, Phone rank=%d",
			preferredWifiIs("HomeNet"), preferredWifiRank("PhoneHotspot"))
	}
	preferredWifiForget("PhoneHotspot")
	if got := preferredWifiOrder(); len(got) != 0 {
		t.Fatalf("after forget order = %v, want empty", got)
	}
}

func TestPreferredWifiStoreRoundTrip(t *testing.T) {
	resetPreferredWifiForTest(t)
	oldDir := bkupDataDirOverride
	dir := t.TempDir()
	bkupDataDirOverride = dir
	t.Cleanup(func() { bkupDataDirOverride = oldDir })

	preferredWifiSet("HomeNet", true)
	preferredWifiSet("PhoneHotspot", true)
	if _, err := os.Stat(filepath.Join(dir, wifiPreferredFile)); err != nil {
		t.Fatalf("preferred list file not written: %v", err)
	}
	// Drop the memory copy and read the list back from disk.
	wifiPreferredState.mu.Lock()
	wifiPreferredState.loaded = false
	wifiPreferredState.ssids = nil
	wifiPreferredState.mu.Unlock()
	if got := preferredWifiOrder(); len(got) != 2 || got[0] != "HomeNet" || got[1] != "PhoneHotspot" {
		t.Fatalf("reloaded order = %v, want [HomeNet PhoneHotspot]", got)
	}
}

func TestWifiKeeperPickPreferredOrder(t *testing.T) {
	saved := []savedNetwork{
		{ID: 0, SSID: "HomeNet", Flags: "[CURRENT]"},
		{ID: 1, SSID: "PhoneHotspot"},
		{ID: 2, SSID: "Cafe"},
	}
	scanned := []wifiNetwork{
		{SSID: "PhoneHotspot", Signal: -40, Secured: true},
		{SSID: "HomeNet", Signal: -72, Secured: true},
		{SSID: "Cafe", Signal: -55},
	}
	pick, ok, _ := wifiKeeperPick(saved, scanned, nil, nil)
	if !ok || pick.SSID != "PhoneHotspot" {
		t.Fatalf("without preference pick = %q, want strongest PhoneHotspot", pick.SSID)
	}
	pick, ok, _ = wifiKeeperPick(saved, scanned, nil, []string{"HomeNet", "PhoneHotspot"})
	if !ok || pick.SSID != "HomeNet" {
		t.Fatalf("preferred pick = %q, want HomeNet (first preferred in range)", pick.SSID)
	}
	pick, ok, _ = wifiKeeperPick(saved, scanned, nil, []string{"Cafe", "HomeNet"})
	if !ok || pick.SSID != "Cafe" {
		t.Fatalf("preferred pick = %q, want Cafe (earlier in the preferred list)", pick.SSID)
	}
	// A preferred network out of range falls through to the next preferred one.
	pick, ok, _ = wifiKeeperPick(saved, scanned, nil, []string{"Gone", "PhoneHotspot", "HomeNet"})
	if !ok || pick.SSID != "PhoneHotspot" {
		t.Fatalf("out-of-range preference pick = %q, want PhoneHotspot", pick.SSID)
	}
	// A preferred network held back after failed joins is skipped.
	failed := map[string]int{"HomeNet": wifiKeeperMaxFails}
	pick, ok, heldCount := wifiKeeperPick(saved, scanned, failed, []string{"HomeNet", "PhoneHotspot"})
	if !ok || pick.SSID != "PhoneHotspot" || heldCount != 1 {
		t.Fatalf("failed preference pick = %q held=%d, want PhoneHotspot held=1", pick.SSID, heldCount)
	}
	// A disabled preferred network is skipped while others are enabled.
	disabled := []savedNetwork{
		{ID: 0, SSID: "HomeNet", Flags: "[DISABLED]"},
		{ID: 1, SSID: "PhoneHotspot"},
	}
	pick, ok, _ = wifiKeeperPick(disabled, scanned, nil, []string{"HomeNet", "PhoneHotspot"})
	if !ok || pick.SSID != "PhoneHotspot" {
		t.Fatalf("disabled preference pick = %q, want PhoneHotspot", pick.SSID)
	}
	// A temp-disabled preferred network is held back too.
	tempDisabled := []savedNetwork{
		{ID: 0, SSID: "HomeNet", Flags: "[TEMP-DISABLED]"},
		{ID: 1, SSID: "PhoneHotspot"},
	}
	pick, ok, heldCount = wifiKeeperPick(tempDisabled, scanned, nil, []string{"HomeNet", "PhoneHotspot"})
	if !ok || pick.SSID != "PhoneHotspot" || heldCount != 1 {
		t.Fatalf("temp-disabled preference pick = %q held=%d, want PhoneHotspot held=1", pick.SSID, heldCount)
	}
}
