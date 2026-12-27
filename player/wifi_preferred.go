package main

// wifi_preferred.go — the preferred order of saved Wi-Fi networks.
//
// A saved network can be marked preferred on the Wi-Fi page (details → Prefer),
// and preferred networks can be moved up and down the list (Move up / Move
// down). When several saved networks are in range, the keeper joins the first
// preferred one instead of the strongest, so the home network wins over a phone
// hotspot; networks without a preference keep the strongest-signal order.
//
// The list lives in data/preferred-wifi.json so it follows the card and the
// backup/restore path, like metered-wifi.json.

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
)

// wifiPreferredFile is the file under the data folder that holds the order.
const wifiPreferredFile = "preferred-wifi.json"

type wifiPreferredStore struct {
	Version int      `json:"version"`
	SSIDs   []string `json:"ssids"`
}

// wifiPreferredState is the preferred list in memory, in join order. Loaded
// lazily from disk.
var wifiPreferredState struct {
	mu     sync.Mutex
	loaded bool
	ssids  []string
}

func wifiPreferredPath() string {
	dir := bkupDataDir()
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, wifiPreferredFile)
}

// preferredWifiLoad reads the list once.
func preferredWifiLoad() {
	wifiPreferredState.mu.Lock()
	defer wifiPreferredState.mu.Unlock()
	if wifiPreferredState.loaded {
		return
	}
	wifiPreferredState.loaded = true
	wifiPreferredState.ssids = nil
	path := wifiPreferredPath()
	if path == "" {
		return
	}
	var store wifiPreferredStore
	if _, err := readJSONWithBackup(path, &store); err != nil {
		return
	}
	seen := map[string]bool{}
	for _, ssid := range store.SSIDs {
		ssid = strings.TrimSpace(ssid)
		if ssid == "" || seen[ssid] {
			continue
		}
		seen[ssid] = true
		wifiPreferredState.ssids = append(wifiPreferredState.ssids, ssid)
	}
}

// preferredWifiSaveLocked writes the list through the crash-safe path.
func preferredWifiSaveLocked() {
	path := wifiPreferredPath()
	if path == "" {
		return
	}
	store := wifiPreferredStore{Version: 1, SSIDs: append([]string(nil), wifiPreferredState.ssids...)}
	payload, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return
	}
	_ = AtomicWrite(path, payload, 0o644)
}

// preferredWifiOrder returns a copy of the preferred SSIDs, first to join
// first.
func preferredWifiOrder() []string {
	preferredWifiLoad()
	wifiPreferredState.mu.Lock()
	defer wifiPreferredState.mu.Unlock()
	return append([]string(nil), wifiPreferredState.ssids...)
}

// preferredWifiRank returns the 1-based place of ssid in the preferred list,
// or 0 when it is not preferred.
func preferredWifiRank(ssid string) int {
	ssid = strings.TrimSpace(ssid)
	if ssid == "" {
		return 0
	}
	preferredWifiLoad()
	wifiPreferredState.mu.Lock()
	defer wifiPreferredState.mu.Unlock()
	for i, s := range wifiPreferredState.ssids {
		if s == ssid {
			return i + 1
		}
	}
	return 0
}

// preferredWifiIs reports whether ssid is in the preferred list.
func preferredWifiIs(ssid string) bool {
	return preferredWifiRank(ssid) > 0
}

// preferredWifiSet adds ssid at the end of the preferred list (on) or removes
// it (off), and returns its new state.
func preferredWifiSet(ssid string, on bool) bool {
	ssid = strings.TrimSpace(ssid)
	if ssid == "" {
		return false
	}
	preferredWifiLoad()
	wifiPreferredState.mu.Lock()
	defer wifiPreferredState.mu.Unlock()
	idx := -1
	for i, s := range wifiPreferredState.ssids {
		if s == ssid {
			idx = i
			break
		}
	}
	if on {
		if idx < 0 {
			wifiPreferredState.ssids = append(wifiPreferredState.ssids, ssid)
		}
	} else if idx >= 0 {
		wifiPreferredState.ssids = append(wifiPreferredState.ssids[:idx], wifiPreferredState.ssids[idx+1:]...)
	}
	preferredWifiSaveLocked()
	return on
}

// preferredWifiToggle flips ssid and returns its new state.
func preferredWifiToggle(ssid string) bool {
	return preferredWifiSet(ssid, !preferredWifiIs(ssid))
}

// preferredWifiMove moves a preferred ssid delta places (negative is up, toward
// the first choice) and reports whether it moved.
func preferredWifiMove(ssid string, delta int) bool {
	ssid = strings.TrimSpace(ssid)
	if ssid == "" || delta == 0 {
		return false
	}
	preferredWifiLoad()
	wifiPreferredState.mu.Lock()
	defer wifiPreferredState.mu.Unlock()
	idx := -1
	for i, s := range wifiPreferredState.ssids {
		if s == ssid {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	to := idx + delta
	if to < 0 {
		to = 0
	}
	if last := len(wifiPreferredState.ssids) - 1; to > last {
		to = last
	}
	if to == idx {
		return false
	}
	list := wifiPreferredState.ssids
	ssidAt := list[idx]
	if delta < 0 {
		copy(list[to+1:idx+1], list[to:idx])
	} else {
		copy(list[idx:to], list[idx+1:to+1])
	}
	list[to] = ssidAt
	preferredWifiSaveLocked()
	return true
}

// preferredWifiForget drops ssid from the preferred list, for a network that
// was forgotten.
func preferredWifiForget(ssid string) {
	ssid = strings.TrimSpace(ssid)
	if ssid == "" {
		return
	}
	preferredWifiLoad()
	wifiPreferredState.mu.Lock()
	defer wifiPreferredState.mu.Unlock()
	for i, s := range wifiPreferredState.ssids {
		if s == ssid {
			wifiPreferredState.ssids = append(wifiPreferredState.ssids[:i], wifiPreferredState.ssids[i+1:]...)
			preferredWifiSaveLocked()
			return
		}
	}
}
