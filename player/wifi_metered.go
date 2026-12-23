package main

// wifi_metered.go — metered Wi-Fi networks and the session data counter.
//
// A saved network can be marked metered (Wi-Fi page → details → Mark metered).
// While the handheld is connected to a metered network, the background
// downloads that already respect Download quiet hours (automatic box art, the
// community theme updater, the emulator/core/runtime updater and PPSSPP) also
// wait for another network: they stop mid-pass the same way and resume at the
// next look once the handheld is on an unmetered network, a game is not
// holding the screen and the normal conditions are met.
//
// The Quick Settings Wi-Fi row and the Wi-Fi details sheet show the connected
// link's signal quality and the bytes this session sent and received on the
// wireless interface (read from /proc/net/dev against the baseline taken when
// the first reading is asked for). The counter is JukaHub's own session view:
// it resets when JukaHub starts.
//
// The metered list lives in data/metered-wifi.json so it follows the card and
// the backup/restore path, like the other small stores.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// wifiMeteredFile is the file under the data folder that holds metered SSIDs.
const wifiMeteredFile = "metered-wifi.json"

type wifiMeteredStore struct {
	Version int      `json:"version"`
	SSIDs   []string `json:"ssids"`
}

// wifiMeteredState is the metered list in memory. Loaded lazily from disk.
var wifiMeteredState struct {
	mu     sync.Mutex
	loaded bool
	ssids  map[string]bool
}

func wifiMeteredPath() string {
	dir := bkupDataDir()
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, wifiMeteredFile)
}

// meteredWifiLoad reads the list once.
func meteredWifiLoad() {
	wifiMeteredState.mu.Lock()
	defer wifiMeteredState.mu.Unlock()
	if wifiMeteredState.loaded {
		return
	}
	wifiMeteredState.loaded = true
	wifiMeteredState.ssids = map[string]bool{}
	path := wifiMeteredPath()
	if path == "" {
		return
	}
	var store wifiMeteredStore
	if _, err := readJSONWithBackup(path, &store); err != nil {
		return
	}
	for _, ssid := range store.SSIDs {
		if ssid = strings.TrimSpace(ssid); ssid != "" {
			wifiMeteredState.ssids[ssid] = true
		}
	}
}

// meteredWifiSave writes the list through the crash-safe path.
func meteredWifiSaveLocked() {
	path := wifiMeteredPath()
	if path == "" {
		return
	}
	store := wifiMeteredStore{Version: 1, SSIDs: make([]string, 0, len(wifiMeteredState.ssids))}
	for ssid := range wifiMeteredState.ssids {
		store.SSIDs = append(store.SSIDs, ssid)
	}
	sort.Strings(store.SSIDs)
	payload, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return
	}
	_ = AtomicWrite(path, payload, 0o644)
}

// meteredWifiIs reports whether ssid is marked metered.
func meteredWifiIs(ssid string) bool {
	ssid = strings.TrimSpace(ssid)
	if ssid == "" {
		return false
	}
	meteredWifiLoad()
	wifiMeteredState.mu.Lock()
	defer wifiMeteredState.mu.Unlock()
	return wifiMeteredState.ssids[ssid]
}

// meteredWifiSet marks or unmarks ssid and returns its new state.
func meteredWifiSet(ssid string, on bool) bool {
	ssid = strings.TrimSpace(ssid)
	if ssid == "" {
		return false
	}
	meteredWifiLoad()
	wifiMeteredState.mu.Lock()
	defer wifiMeteredState.mu.Unlock()
	if on {
		wifiMeteredState.ssids[ssid] = true
	} else {
		delete(wifiMeteredState.ssids, ssid)
	}
	meteredWifiSaveLocked()
	return on
}

// meteredWifiToggle flips ssid and returns its new state.
func meteredWifiToggle(ssid string) bool {
	return meteredWifiSet(ssid, !meteredWifiIs(ssid))
}

// ── The connected link, cached off the UI thread ───────────────────────────

var wifiLinkCache struct {
	mu        sync.Mutex
	ssid      string
	connected bool
	at        time.Time
	busy      bool
}

const wifiLinkCacheEvery = 15 * time.Second

// wifiMeteredNoteStatus records a status the Wi-Fi page already read.
func wifiMeteredNoteStatus(st wifiStatus) {
	wifiLinkCache.mu.Lock()
	wifiLinkCache.ssid = strings.TrimSpace(st.SSID)
	wifiLinkCache.connected = st.Connected && wifiLinkCache.ssid != ""
	wifiLinkCache.at = time.Now()
	wifiLinkCache.mu.Unlock()
}

// wifiCurrentSSID returns the connected SSID from the cache, refreshing it in
// the background when it is old. It never runs wpa_cli on the caller's thread.
func wifiCurrentSSID() string {
	wifiLinkCache.mu.Lock()
	due := wifiLinkCache.at.IsZero() || time.Since(wifiLinkCache.at) >= wifiLinkCacheEvery
	if due && !wifiLinkCache.busy {
		wifiLinkCache.busy = true
		go func() {
			st, err := wifiReadStatus()
			wifiLinkCache.mu.Lock()
			wifiLinkCache.busy = false
			wifiLinkCache.at = time.Now()
			if err == nil {
				wifiLinkCache.ssid = strings.TrimSpace(st.SSID)
				wifiLinkCache.connected = st.Connected && wifiLinkCache.ssid != ""
			}
			wifiLinkCache.mu.Unlock()
		}()
	}
	ssid := ""
	if wifiLinkCache.connected {
		ssid = wifiLinkCache.ssid
	}
	wifiLinkCache.mu.Unlock()
	return ssid
}

// backgroundMeteredPause reports whether the connected network is marked
// metered, which holds the background downloads the way quiet hours do. It
// never blocks: an unknown connection is not paused.
func backgroundMeteredPause() bool {
	ssid := wifiCurrentSSID()
	return ssid != "" && meteredWifiIs(ssid)
}

// ── Session data counter ───────────────────────────────────────────────────

var wifiDataCache struct {
	mu       sync.Mutex
	at       time.Time
	base     uint64
	haveBase bool
	total    uint64
	ok       bool
}

// wifiDataSizeText writes a byte count in the compact form the details sheet
// and the Quick Settings row use: "820 KB", "12.4 MB", "1.2 GB".
func wifiDataSizeText(n int64) string {
	if n < 0 {
		n = 0
	}
	const (
		kb = int64(1024)
		mb = kb * 1024
		gb = mb * 1024
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.1f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	case n >= kb:
		return strconv.FormatInt(n/kb, 10) + " KB"
	}
	return strconv.FormatInt(n, 10) + " B"
}

// wifiProcNetDevBytes sums the received and transmitted bytes of the wireless
// interfaces named in /proc/net/dev. ok is false when no interface matched.
func wifiProcNetDevBytes(data string, names []string) (uint64, bool) {
	want := make(map[string]bool, len(names))
	for _, name := range names {
		want[name] = true
	}
	var total uint64
	found := false
	for _, line := range strings.Split(data, "\n") {
		colon := strings.Index(line, ":")
		if colon <= 0 {
			continue
		}
		iface := strings.TrimSpace(line[:colon])
		if !want[iface] {
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 9 {
			continue
		}
		rx, err1 := strconv.ParseUint(fields[0], 10, 64)
		tx, err2 := strconv.ParseUint(fields[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		total += rx + tx
		found = true
	}
	return total, found
}

// wifiReadNetDevBytes reads the wireless interfaces' bytes on Linux; other
// systems have no /proc/net/dev.
func wifiReadNetDevBytes() (uint64, bool) {
	if IsWindows() {
		return 0, false
	}
	data, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return 0, false
	}
	return wifiProcNetDevBytes(string(data), wirelessInterfaceNames())
}

// wifiSessionDataBytes returns the bytes sent and received on the wireless
// interface since JukaHub first asked (its base reading), cached for a couple
// of seconds. ok is false where the counter cannot be read.
func wifiSessionDataBytes() (int64, bool) {
	wifiDataCache.mu.Lock()
	defer wifiDataCache.mu.Unlock()
	if !wifiDataCache.at.IsZero() && time.Since(wifiDataCache.at) < 2*time.Second {
		if !wifiDataCache.ok {
			return 0, false
		}
		return int64(wifiDataCache.total - wifiDataCache.base), true
	}
	wifiDataCache.at = time.Now()
	total, ok := wifiReadNetDevBytes()
	if !ok {
		wifiDataCache.ok = false
		return 0, false
	}
	wifiDataCache.ok = true
	if !wifiDataCache.haveBase || total < wifiDataCache.base {
		wifiDataCache.haveBase = true
		wifiDataCache.base = total
	}
	wifiDataCache.total = total
	return int64(total - wifiDataCache.base), true
}

// ── Where it is shown ──────────────────────────────────────────────────────

// wifiMeteredDetail is the connected link on one line for Quick Settings:
// "HomeNet · Metered · 3/4 bars · 12.4 MB this session".
func wifiMeteredDetail() string {
	ssid := wifiCurrentSSID()
	if ssid == "" {
		return ""
	}
	parts := []string{ssid}
	if meteredWifiIs(ssid) {
		parts = append(parts, "Metered")
	}
	if bars := statusWiFiSignal(); bars >= 1 && bars <= 4 {
		parts = append(parts, strconv.Itoa(bars)+"/4 bars")
	}
	if b, ok := wifiSessionDataBytes(); ok {
		parts = append(parts, wifiDataSizeText(b)+" this session")
	}
	return strings.Join(parts, " · ")
}

// qsRefreshWiFiDetail updates the Quick Settings Wi-Fi row with the current
// link's name, metered state, signal and session data use.
func qsRefreshWiFiDetail() {
	detail := wifiMeteredDetail()
	for i := range qs.links {
		if qs.links[i].Action != qsLinkWiFi || !qs.links[i].Available {
			continue
		}
		if detail != "" {
			qs.links[i].Detail = detail
		}
	}
}
