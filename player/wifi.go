package main

// wifi.go — the Wi-Fi control layer behind the network picker.
//
// The firmware ships wpa_supplicant and wpa_cli but no network manager this app
// can call, so joining a new network meant leaving JukaHub for a settings
// screen some images do not even include. This file owns the backend; the
// panel lives in wifi_ui.go.
//
// The same rules as systemcontrol.go apply:
//
//   - every binary comes from a fixed set (wpa_cli, udhcpc, dhcpcd, dhclient)
//     and no config value is ever used as a command name or a path;
//   - every call is bounded, and a failure is returned to the caller instead of
//     being swallowed;
//   - the passphrase is never an argument. wpa_cli re-parses the whole command
//     line, so the PSK is written to its stdin: it cannot show up in `ps`, in
//     the log, or in this app's error messages;
//   - missing hardware is a normal state. "No wireless interface" and "wpa_cli
//     is not installed" are answers, not errors to retry.
//
// Parsing, validation and the signal mapping are pure functions so the picker's
// behaviour can be tested on a machine that has no Wi-Fi at all.

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// wifiJoining counts the joins waiting for association right now
// (wifiWaitForAssociation). The header's Wi-Fi meter pulses while it is
// above zero, the way Mosaik's icon does while Wi-Fi connects
// (drawStatusWiFiChip). A counter rather than a bool: a join from the picker
// and one from the companion may overlap.
var wifiJoining atomic.Int32

// wifiJoinInProgress reports whether any join is waiting for association.
func wifiJoinInProgress() bool { return wifiJoining.Load() > 0 }

const (
	// wifiCompleteState is the wpa_supplicant state that means associated.
	wifiCompleteState = "COMPLETED"

	// wifiCommandTimeout bounds one wpa_cli call. A call that has not answered
	// by then is a stuck supplicant, not a slow network.
	wifiCommandTimeout = 5 * time.Second
	// wifiAssociatePoll is the interval between association checks.
	wifiAssociatePoll = 400 * time.Millisecond
	// wifiScanWaitTimeout is how long the picker waits for scan_results after
	// requesting a scan. A scan that returns nothing by then gets a message.
	wifiScanWaitTimeout  = 8 * time.Second
	wifiScanPoll         = 400 * time.Millisecond
	wifiDHCPTimeout      = 18 * time.Second
	wifiMaxSSIDBytes     = 32
	wifiMinPassphraseLen = 8
	wifiMaxPassphraseLen = 63

	// wifiProbeTimeout bounds one discovery call. Discovery is read while the
	// status bar draws, so the supplicant probe must fail fast rather than hold
	// a frame for the five seconds a join is allowed.
	wifiProbeTimeout = 2 * time.Second
	// wifiProbeBudget bounds the whole probe, listing and sweep together: the
	// answer is cached, but the one call that fills the cache still happens on
	// the caller's thread.
	wifiProbeBudget = 3 * time.Second
	// wifiProbeMaxCandidates bounds the netdev sweep the probe falls back to.
	wifiProbeMaxCandidates = 4
	// wifiDrivenTTL is how long the supplicant's answer is trusted. It has to be
	// long enough that the status bar never forks a process per frame and short
	// enough that a hot-plugged adapter is noticed without a restart.
	wifiDrivenTTL = time.Minute
)

// wifiAssociateTimeout is how long association may take before the join is
// reported as failed. WPA2 on a weak handheld radio is slow, not broken: the
// TrimUI's SDIO radio scans the whole 2.4 GHz band before it associates, and 15 s
// timed out joins that were still in the handshake. It is
// a variable only so a test can prove the failure paths (rejected password,
// stuck supplicant) without waiting out the real seconds.
var wifiAssociateTimeout = 25 * time.Second

// wifiAssociateScanWait is the second wait after a join that timed out while
// the supplicant was still SCANNING. The scan is ended and the association
// asked for again first (wifiClearStuckScan); this is how long that second try
// gets. A variable for the same reason as wifiAssociateTimeout.
var wifiAssociateScanWait = 15 * time.Second

// The supplicant probe's cached answer. Discovery runs on the render thread (the
// status bar asks for the interface), so the probe behind it is remembered: a
// per-frame caller must never fork wpa_cli once a frame.
var (
	wifiDrivenMu    sync.Mutex
	wifiDrivenName  string
	wifiDrivenAt    time.Time
	wifiDrivenKnown bool
	// wifiDrivenRefreshing marks a background re-probe of an expired answer;
	// wifiDrivenGen is bumped by a reset so a re-probe that started before it
	// does not store its answer over the reset.
	wifiDrivenRefreshing bool
	wifiDrivenGen        uint64
	// wifiDrivenNow is the cache clock, swappable so a test can age the answer
	// without sleeping a minute.
	wifiDrivenNow = time.Now
)

// wifiNetwork is one visible access point after merging the scan with the
// saved-network list and the current status.
type wifiNetwork struct {
	SSID    string
	BSSID   string
	Signal  int // dBm, negative
	Secured bool
	Saved   bool
	Active  bool
	SaveID  int // network id in wpa_supplicant, 0 when not saved
}

// wifiConnectedSSIDCache holds the connected network's name so the Quick
// Settings footer (and any other reader) does not have to query the radio on
// the render path. wifiReadStatus refreshes it; callers that change the
// network ask for a refresh through wifiRefreshConnectedSSID.
var (
	wifiConnectedSSIDMu    sync.Mutex
	wifiConnectedSSIDCache string
)

// wifiConnectedSSID returns the connected network's name, or "" when none is
// known or the radio is down.
func wifiConnectedSSID() string {
	wifiConnectedSSIDMu.Lock()
	defer wifiConnectedSSIDMu.Unlock()
	return wifiConnectedSSIDCache
}

// wifiRefreshConnectedSSID reads the radio once and updates the cache. It is
// safe to call from any goroutine; network-changing code calls it after the
// change has settled.
func wifiRefreshConnectedSSID() {
	// wifiReadStatus updates the cache itself.
	wifiReadStatus()
}

// wifiSetConnectedSSID updates the cache from one status reading.
func wifiSetConnectedSSID(st wifiStatus, err error) {
	wifiConnectedSSIDMu.Lock()
	defer wifiConnectedSSIDMu.Unlock()
	if err != nil || !st.Connected {
		wifiConnectedSSIDCache = ""
		return
	}
	wifiConnectedSSIDCache = strings.TrimSpace(st.SSID)
}

// wifiStatus is the part of `wpa_cli status` the picker shows.
type wifiStatus struct {
	State     string
	SSID      string
	IP        string
	Connected bool
}

// savedNetwork is one row of `wpa_cli list_networks`.
type savedNetwork struct {
	ID    int
	SSID  string
	Flags string
}

// wifiJoinResult reports what happened after a join, so the panel can say that
// a network works for this session but could not be saved.
type wifiJoinResult struct {
	SSID  string
	IP    string
	Saved bool
	Warn  string
}

// ── Command execution ──────────────────────────────────────────────────────

// wifiRunner runs one allowlisted command. Tests replace it, so no Wi-Fi
// hardware is ever touched by a test run.
var wifiRunner = func(timeout time.Duration, stdin, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := hiddenCommandContext(ctx, name, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return string(out), fmt.Errorf("%s timed out after %s", name, timeout)
	}
	return string(out), err
}

// wifiToolDirs are the standard binary locations a launcher's inherited PATH
// can miss. Firmware images keep wpa_cli, udhcpc and rfkill in sbin directories
// that a minimal PATH may not include, and the result would be "wpa_cli is not
// installed" for a tool that is on the card.
var wifiToolDirs = []string{"/sbin", "/usr/sbin", "/usr/local/sbin", "/bin", "/usr/bin"}

// wifiToolCommand is the argv0 a Wi-Fi tool runs from: the bare allowlisted
// name when PATH has it, the absolute path when PATH misses it but a system
// directory has it, and the bare name when it exists nowhere (the caller's
// existence check decides that; the runner's own error stays the truth for
// stubbed tests).
func wifiToolCommand(name string) string {
	if _, err := exec.LookPath(name); err == nil {
		return name
	}
	if name == "" || strings.ContainsAny(name, `/\\`) {
		return name
	}
	for _, dir := range wifiToolDirs {
		cand := filepath.Join(dir, name)
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			return cand
		}
	}
	return name
}

// wifiToolAvailable reports whether a firmware tool exists on this device,
// whether or not the process PATH lists the directory it lives in.
func wifiToolAvailable(name string) bool {
	if name == "" {
		return false
	}
	if _, err := exec.LookPath(name); err == nil {
		return true
	}
	return wifiToolCommand(name) != name
}

// wifiToolExists is the presence probe behind a variable so tests can pretend
// the firmware tools are present (or absent) deterministically.
var wifiToolExists = wifiToolAvailable

// wifiRadioState reads the radio through systemcontrol behind a variable: the
// scan uses it to explain a soft-blocked adapter instead of surfacing wpa_cli's
// bare FAIL, and tests can set the state without rfkill hardware.
var wifiRadioState = wifiEnabled

// wifiSysfsNetRoot, wifiProcWirelessPath and wifiSupplicantDirs are the three
// places an interface can be named. They are variables so a test can point the
// probe at a fixture tree: /sys and /proc are not writable, and a desktop has
// neither a radio nor a supplicant.
var (
	wifiSysfsNetRoot     = "/sys/class/net"
	wifiProcWirelessPath = "/proc/net/wireless"
	// wpa_supplicant's control directory, wherever a firmware build put it.
	// Embedded images with a read-only root often point ctrl_interface at /tmp,
	// and an older image uses /var/run directly. /etc/wifi/sockets is where
	// TrimUI's TG5040 images (Brick and Smart Pro) put it: their init writes
	// `ctrl_interface=/etc/wifi/sockets` into /etc/wifi/wpa_supplicant.conf.
	wifiSupplicantDirs = []string{
		"/run/wpa_supplicant",
		"/var/run/wpa_supplicant",
		"/etc/wifi/sockets",
		"/tmp/wpa_supplicant",
		"/tmp/run/wpa_supplicant",
	}
	// wpa_supplicant's config, which is the authoritative answer to where its
	// control socket lives: ctrl_interface=DIR=... can name a directory none of
	// the guesses above cover. wpa_cli defaults to /var/run/wpa_supplicant, so on
	// an image that points the socket somewhere else every call fails with
	// "Failed to connect to non-global ctrl_ifname" and exit status 255.
	wifiSupplicantConfigs = []string{
		"/etc/wpa_supplicant.conf",
		"/etc/wpa_supplicant/wpa_supplicant.conf",
		"/etc/wifi/wpa_supplicant.conf",
		"/tmp/wpa_supplicant.conf",
	}
)

// The resolved control directory, cached like the interface itself: it is read
// on the path that opens the picker and from the status bar's signal poll, and
// it must not cost a stat of every candidate on a per-frame read.
var (
	wifiCtrlDirMu    sync.Mutex
	wifiCtrlDirName  string
	wifiCtrlDirAt    time.Time
	wifiCtrlDirKnown bool
)

// sysfsNetdevs lists the entry names under a sysfs net root, sorted so a device
// exposing two radios always resolves to the same one.
func sysfsNetdevs(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names, nil
}

// isWirelessNetdev reports whether one entry under a sysfs net root is a
// wireless device.
//
// The directory test goes through os.Stat on purpose: /sys/class/net/<name> is a
// symlink into the device tree on every kernel that exposes netdevs the normal
// way, and DirEntry.IsDir reports the *link*, not its target. Testing the entry
// itself therefore called every real radio a non-directory, which is why the
// picker answered "No wireless network interface on this device" on a handheld
// that was online.
//
// "wireless" is the wireless-extensions marker an older or vendor driver
// creates; "phy80211" is the cfg80211 one. Accepting both keeps the probe
// honest across firmware generations.
func isWirelessNetdev(root, name string) bool {
	base := filepath.Join(root, name)
	info, err := os.Stat(base)
	if err != nil || !info.IsDir() {
		return false
	}
	for _, marker := range []string{"wireless", "phy80211"} {
		if _, err := os.Stat(filepath.Join(base, marker)); err == nil {
			return true
		}
	}
	return false
}

// parseWirelessProcIfaces returns the interface names listed in
// /proc/net/wireless. That file is the kernel's own list of interfaces with
// wireless extensions, so it names the radio even when the driver creates
// neither a "wireless" nor a "phy80211" attribute — the case a vendor SDIO
// driver built without cfg80211 produces. The header lines carry no colon, so
// only data lines are read.
func parseWirelessProcIfaces(out string) []string {
	var names []string
	for _, line := range strings.Split(out, "\n") {
		colon := strings.Index(line, ":")
		if colon <= 0 {
			continue
		}
		name := strings.TrimSpace(line[:colon])
		if !validIfaceName(name) {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// stationSocketName reports whether one entry of a supplicant control directory
// can be the station interface. wpa_supplicant also publishes a P2P-device
// socket (`p2p-dev-wlan0`) and, for the global control interface,
// `<iface>_global`; both pass a plain interface-name check, and both sort ahead
// of `wlan0`, so taking the first entry by name put every command — and the
// interface discovery — on an object that cannot scan. The supplicant's own
// config file is a directory entry too, and validIfaceName filters it out (its
// name is longer than an interface name can be).
func stationSocketName(name string) bool {
	if strings.HasPrefix(name, "p2p-dev-") || strings.HasSuffix(name, "_global") {
		return false
	}
	return validIfaceName(name)
}

// supplicantInterfaceNames reads the interfaces wpa_supplicant is managing. The
// control directory holds one socket per interface; it names a radio the
// supplicant can actually drive, whatever sysfs says about the driver. Names
// that look like a station interface come first, so the socket route resolves
// to `wlan0` rather than to a neighbour that cannot scan.
func supplicantInterfaceNames(dirs []string) []string {
	seen := map[string]bool{}
	var names []string
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if !stationSocketName(name) || seen[name] {
				continue
			}
			info, err := os.Stat(filepath.Join(dir, name))
			if err != nil || info.IsDir() {
				continue
			}
			seen[name] = true
			names = append(names, name)
		}
	}
	sort.Strings(names)
	// Stable partition: station-looking names keep their order and move first.
	stations := make([]string, 0, len(names))
	others := make([]string, 0, len(names))
	for _, name := range names {
		if looksLikeWirelessName(name) {
			stations = append(stations, name)
			continue
		}
		others = append(others, name)
	}
	return append(stations, others...)
}

// parseWpaCliInterfaceList reads the interfaces wpa_cli reports. The
// supplicant answers the global INTERFACE command with one "IFNAME=<name>" line
// per interface; wpa_cli's interactive listing prints "Available interfaces
// are: <name> [<name>...]" and, once one is selected, "Selected interface
// '<name>'". Both shapes are read, and anything that is not a valid interface
// name is ignored, so a FAIL line or a sentence cannot become a device name.
func parseWpaCliInterfaceList(out string) []string {
	seen := map[string]bool{}
	var names []string
	add := func(candidate string) {
		name := strings.Trim(strings.TrimSpace(candidate), "'\"")
		if !validIfaceName(name) || seen[name] {
			return
		}
		seen[name] = true
		names = append(names, name)
	}
	for _, line := range strings.Split(out, "\n") {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "IFNAME="):
			add(strings.TrimPrefix(t, "IFNAME="))
		case strings.HasPrefix(t, "Available interfaces are:"):
			for _, f := range strings.Fields(strings.TrimPrefix(t, "Available interfaces are:")) {
				add(f)
			}
		case strings.HasPrefix(t, "Selected interface"):
			for _, f := range strings.Fields(strings.TrimPrefix(t, "Selected interface")) {
				add(f)
			}
		}
	}
	sort.Strings(names)
	return names
}

// wpaCliDrivesInterface reports whether the supplicant answers for one netdev.
// A status reply is a `key=value` list and always names a state; wpa_cli prints
// FAIL, without one, for an interface that is not its own.
func wpaCliDrivesInterface(wpa, name string) bool {
	out, err := wifiRunner(wifiProbeTimeout, "", wpa, "-i", name, "status")
	if err != nil {
		return false
	}
	return strings.Contains(out, "wpa_state=")
}

// wpaCliDrivenInterface asks the supplicant which netdev it is actually
// driving. It is the fifth source, and the only one that is ground truth: an
// image can point ctrl_interface at a directory none of wifiSupplicantDirs cover
// and still name a radio in neither sysfs nor /proc, and then the tool that owns
// the radio is the one thing that knows its name.
//
// The listing comes first because it is one call and answers outright. Its
// output shape differs between wpa_cli builds, and on an image whose supplicant
// does not serve a global control socket the command answers nothing usable at
// all, so the fallback sweeps the netdevs in turn asking each for its status: a
// bounded number of them, since a desktop can list several.
func wpaCliDrivenInterface() string {
	if !wifiToolExists("wpa_cli") {
		return ""
	}
	wpa := wifiToolCommand("wpa_cli")
	if out, err := wifiRunner(wifiProbeTimeout, "", wpa, "interface"); err == nil {
		if names := parseWpaCliInterfaceList(out); len(names) > 0 {
			return names[0]
		}
	}
	names, _ := sysfsNetdevs(wifiSysfsNetRoot)
	tried := 0
	started := time.Now()
	for _, name := range names {
		if name == "lo" || !validIfaceName(name) {
			continue
		}
		if tried >= wifiProbeMaxCandidates || time.Since(started) > wifiProbeBudget {
			break
		}
		tried++
		if wpaCliDrivesInterface(wpa, name) {
			return name
		}
	}
	return ""
}

// parseSupplicantCtrlDir reads ctrl_interface out of wpa_supplicant's config and
// returns the directory its control sockets live in. The value is either
// "DIR=/run/wpa_supplicant GROUP=netdev" or, on older builds, a bare path.
func parseSupplicantCtrlDir(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != "ctrl_interface" {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"`)
		for _, field := range strings.Fields(value) {
			if dir, ok := strings.CutPrefix(field, "DIR="); ok {
				return strings.Trim(dir, `"`)
			}
		}
		if strings.HasPrefix(value, "/") {
			return value
		}
	}
	return ""
}

// supplicantControlDirs lists every directory a control socket may live in,
// the ones the supplicant's own config declares first and the conventional
// guesses after. Discovery and command resolution both read this one list: they
// used to disagree, because the config's ctrl_interface was only consulted when
// building a command, while the socket that *names the interface* was looked for
// in the conventional directories alone. An image whose ctrl_interface points
// somewhere none of those cover then had a radio the app could not name — and a
// radio it cannot name is a picker that never opens.
func supplicantControlDirs() []string {
	dirs := make([]string, 0, len(wifiSupplicantConfigs)+len(wifiSupplicantDirs))
	for _, path := range wifiSupplicantConfigs {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if dir := parseSupplicantCtrlDir(string(data)); dir != "" {
			dirs = append(dirs, dir)
		}
	}
	dirs = append(dirs, wifiSupplicantDirs...)
	seen := map[string]bool{}
	out := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		out = append(out, dir)
	}
	return out
}

// supplicantCtrlDir finds the directory holding the control socket for one
// interface: the supplicant's own config first, then the conventional places.
// It returns "" when nothing was found, and the caller then leaves wpa_cli on its
// default rather than guessing a -p that could be wrong.
func supplicantCtrlDir(iface string) string {
	for _, dir := range supplicantControlDirs() {
		if iface == "" {
			if len(supplicantInterfaceNames([]string{dir})) > 0 {
				return dir
			}
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, iface)); err == nil && !info.IsDir() {
			return dir
		}
	}
	return ""
}

// wifiCtrlDirCached is supplicantCtrlDir behind the same TTL as the interface
// answer, and reset with it: a hot-plugged adapter invalidates both.
func wifiCtrlDirCached(iface string) string {
	wifiCtrlDirMu.Lock()
	defer wifiCtrlDirMu.Unlock()
	if wifiCtrlDirKnown && wifiDrivenNow().Sub(wifiCtrlDirAt) < wifiDrivenTTL {
		return wifiCtrlDirName
	}
	wifiCtrlDirName = supplicantCtrlDir(iface)
	wifiCtrlDirAt = wifiDrivenNow()
	wifiCtrlDirKnown = true
	return wifiCtrlDirName
}

// supplicantDrivenInterfaceCached is wpaCliDrivenInterface behind a TTL cache.
// Discovery is read while the status bar draws, so an uncached probe would fork
// wpa_cli on every frame — and a negative answer has to be remembered too, or a
// device with no radio would pay for a process per frame forever.
//
// Only the first answer (and the first after a reset) is probed in line. An
// expired answer is re-probed on a goroutine while the old one is returned:
// the probe forks wpa_cli up to five times (seconds on a slow card), and it
// used to run here, on the render thread, once a minute — with the lock
// held, so every other caller waited too.
func supplicantDrivenInterfaceCached() string {
	wifiDrivenMu.Lock()
	if wifiDrivenKnown {
		name := wifiDrivenName
		if wifiDrivenNow().Sub(wifiDrivenAt) >= wifiDrivenTTL && !wifiDrivenRefreshing {
			wifiDrivenRefreshing = true
			gen := wifiDrivenGen
			go func() {
				fresh := wpaCliDrivenInterface()
				wifiDrivenMu.Lock()
				if gen == wifiDrivenGen {
					wifiDrivenName = fresh
					wifiDrivenAt = wifiDrivenNow()
				}
				wifiDrivenRefreshing = false
				wifiDrivenMu.Unlock()
			}()
		}
		wifiDrivenMu.Unlock()
		return name
	}
	gen := wifiDrivenGen
	wifiDrivenMu.Unlock()
	fresh := wpaCliDrivenInterface()
	wifiDrivenMu.Lock()
	if gen == wifiDrivenGen {
		wifiDrivenName = fresh
		wifiDrivenAt = wifiDrivenNow()
		wifiDrivenKnown = true
	}
	wifiDrivenMu.Unlock()
	return fresh
}

// resetSupplicantInterfaceCache forgets the remembered answer so the next
// lookup asks the supplicant again. Opening the picker calls it, which is when a
// person would have plugged an adapter in; tests call it to keep fixtures apart.
func resetSupplicantInterfaceCache() {
	wifiDrivenMu.Lock()
	wifiDrivenName = ""
	wifiDrivenAt = time.Time{}
	wifiDrivenKnown = false
	wifiDrivenGen++
	wifiDrivenMu.Unlock()

	// The control directory is resolved from the same moment's facts.
	wifiCtrlDirMu.Lock()
	wifiCtrlDirName = ""
	wifiCtrlDirAt = time.Time{}
	wifiCtrlDirKnown = false
	wifiCtrlDirMu.Unlock()

	// Windows remembers the adapter separately, and opening the picker is when
	// a dongle may have been plugged in there too.
	resetWinWifiIfaceCache()
}

// looksLikeWirelessName is the last resort: no marker, no proc entry, no
// control socket, and the netdev is named the way a Wi-Fi interface is. An image
// whose vendor driver is built without wireless extensions and without cfg80211
// attributes still has a radio that `wpa_cli -i wlan0` drives; nothing in sysfs
// says which one it is, but the name does.
func looksLikeWirelessName(name string) bool {
	for _, prefix := range []string{"wlan", "wlp", "wlx", "ra0", "rai", "ath", "p2p"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// stationIfacesFirst orders radio names so the station interface leads: wlan*
// (and the systemd wlp*/wlx* names) first, a P2P or soft-AP companion last,
// each group keeping its sorted order. Vendor full-MAC drivers such as the
// Smart Pro S's AIC8800 can register a "p2p0" beside "wlan0", both with the
// cfg80211 marker, and "p2p0" sorts first — every command would have gone to
// an interface that cannot scan or join. Pure.
func stationIfacesFirst(names []string) []string {
	rank := func(name string) int {
		switch {
		case strings.HasPrefix(name, "wlan"), strings.HasPrefix(name, "wlp"), strings.HasPrefix(name, "wlx"):
			return 0
		case strings.HasPrefix(name, "p2p"), strings.HasPrefix(name, "ap"):
			return 2
		}
		return 1
	}
	out := make([]string, 0, len(names))
	for r := 0; r <= 2; r++ {
		for _, name := range names {
			if rank(name) == r {
				out = append(out, name)
			}
		}
	}
	return out
}

// wirelessInterfaceNames names every candidate radio, strongest evidence first:
// a sysfs wireless marker, then the kernel's own /proc list, then a
// wpa_supplicant control socket, then the supplicant's own answer, then the
// naming convention. Each source is sorted, station names first
// (stationIfacesFirst), so a device with two radios always resolves to the
// same one.
func wirelessInterfaceNames() []string {
	names, _ := sysfsNetdevs(wifiSysfsNetRoot)
	var marked, conventional []string
	for _, name := range names {
		if isWirelessNetdev(wifiSysfsNetRoot, name) {
			marked = append(marked, name)
			continue
		}
		if looksLikeWirelessName(name) {
			conventional = append(conventional, name)
		}
	}
	if len(marked) > 0 {
		return stationIfacesFirst(marked)
	}
	if data, err := os.ReadFile(wifiProcWirelessPath); err == nil {
		if listed := parseWirelessProcIfaces(string(data)); len(listed) > 0 {
			return stationIfacesFirst(listed)
		}
	}
	if viaSupplicant := supplicantInterfaceNames(supplicantControlDirs()); len(viaSupplicant) > 0 {
		return viaSupplicant
	}
	// Nothing on the card named the radio. Ask the tool that drives it: this is
	// the only source that cannot be wrong about which netdev the supplicant
	// holds, and it is cached, so a per-frame reader pays for it once a minute.
	if driven := supplicantDrivenInterfaceCached(); driven != "" {
		return []string{driven}
	}
	return conventional
}

// validIfaceName keeps an environment override from becoming an option or a
// second argument to wpa_cli.
func validIfaceName(name string) bool {
	if name == "" || len(name) > 15 || name[0] == '-' || name[0] == '.' {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '_' || r == '-' || r == '.':
		default:
			return false
		}
	}
	return true
}

// wifiInterface is the netdev to control. JUKAHUB_WIFI_IFACE exists for images
// whose radio is not named wlan* and for the desktop test rig.
func wifiInterface() string {
	if winWifiActive() {
		return winWifiInterface()
	}
	if override := strings.TrimSpace(os.Getenv("JUKAHUB_WIFI_IFACE")); validIfaceName(override) {
		return override
	}
	names := wirelessInterfaceNames()
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

// resetWiFiInterfaceCache forgets the cached interface answer, so the next
// caller asks the platform again instead of trusting a minute-old reply. The
// picker calls it when it opens: that is the moment a person may have just
// plugged an adapter in, and on Windows a radio that was still coming up at
// boot would otherwise keep answering "no interface" for the rest of the TTL.
func resetWiFiInterfaceCache() {
	if winWifiActive() {
		resetWinWifiIfaceCache()
		return
	}
	resetSupplicantInterfaceCache()
}

// Backend names, as wifiCommandBackend reports them.
const (
	wifiBackendCli    = "wpa_cli"
	wifiBackendSocket = "wpa_supplicant socket"
)

// wifiCommandBackend names how a command reaches the supplicant: the CLI when
// the image ships it, the supplicant's own control socket when it does not, and
// "" when neither is there. The socket is the fallback on purpose — wpa_cli is
// the better-known path, and a command that works today should not start taking
// a different route because a socket happens to exist.
func wifiCommandBackend() string {
	iface := wifiInterface()
	if iface == "" {
		return ""
	}
	if wifiToolExists("wpa_cli") {
		return wifiBackendCli
	}
	if dir := wifiCtrlDirCached(iface); dir != "" && wpaCtrlSocketExists(dir, iface) {
		return wifiBackendSocket
	}
	return ""
}

// wifiControlAvailable reports whether this device can be driven at all: a
// radio plus either the CLI or the supplicant's socket.
func wifiControlAvailable() bool {
	if winWifiActive() {
		return winWifiControlAvailable()
	}
	// The hotspot holds the radio in AP mode (hotspot.go): no station to
	// drive until it is off, and wifiUnavailableReason says so.
	if hotspotHoldsRadio() {
		return false
	}
	return wifiCommandBackend() != ""
}

// wifiRadioSwitchable reports whether the firmware exposes a radio switch
// (nmcli or rfkill), which is what lets the picker turn Wi-Fi on by itself.
var wifiRadioSwitchable = func() bool {
	if winWifiActive() {
		return winWifiControlAvailable()
	}
	return wifiRadioBackend() != ""
}

// wifiSupplicantConfigPath returns the supplicant config this image keeps, or
// "" when there is none. It is the file the supplicant itself reads, so its
// presence is the clearest evidence that the image has a Wi-Fi stack even while
// nothing is up.
func wifiSupplicantConfigPath() string {
	for _, path := range wifiSupplicantConfigs {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return ""
}

// wifiHardwarePresent reports whether this image has Wi-Fi hardware and stack,
// with no process started to find out: a netdev the driver already created, the
// kernel's own wireless list, a supplicant control socket, or the supplicant's
// binary and config. Every TrimUI handheld ships a radio, so that counts too.
func wifiHardwarePresent() bool {
	if names, err := sysfsNetdevs(wifiSysfsNetRoot); err == nil {
		for _, name := range names {
			if isWirelessNetdev(wifiSysfsNetRoot, name) || looksLikeWirelessName(name) {
				return true
			}
		}
	}
	if data, err := os.ReadFile(wifiProcWirelessPath); err == nil {
		if len(parseWirelessProcIfaces(string(data))) > 0 {
			return true
		}
	}
	if len(supplicantInterfaceNames(supplicantControlDirs())) > 0 {
		return true
	}
	if wifiSupplicantConfigPath() != "" && wifiToolExists("wpa_supplicant") {
		return true
	}
	return IsTrimuiDevice()
}

// wifiEntryReachable reports whether the picker is worth opening: a live backend,
// or hardware whose radio can still be switched on from inside it. The start
// menu dropped the entry whenever no backend was live — which is exactly the
// state a device is in before Wi-Fi has been turned on there once, so the one
// control that could create the backend disappeared with it.
func wifiEntryReachable() bool {
	if wifiControlAvailable() {
		return true
	}
	if winWifiActive() {
		return false
	}
	return wifiRadioSwitchable() && wifiHardwarePresent()
}

// supplicantStartTimeout bounds the one-time `wpa_supplicant -B` start. The
// daemon forks, so the call itself is quick; a stuck one is a stuck supplicant.
const supplicantStartTimeout = 10 * time.Second

// The supplicant is started at most once per interface per process, so a
// backend that cannot come up is reported rather than retried on every frame or
// every visit.
var (
	supplicantStartMu    sync.Mutex
	supplicantStartTried = map[string]bool{}
)

// beginSupplicantStart claims the one attempt for an interface.
func beginSupplicantStart(iface string) bool {
	supplicantStartMu.Lock()
	defer supplicantStartMu.Unlock()
	if supplicantStartTried[iface] {
		return false
	}
	supplicantStartTried[iface] = true
	return true
}

// resetSupplicantStart forgets the attempt, so turning the radio off and on
// again inside one session can start the supplicant a second time.
func resetSupplicantStart(iface string) {
	supplicantStartMu.Lock()
	delete(supplicantStartTried, iface)
	supplicantStartMu.Unlock()
}

// supplicantStartDir picks the control directory to hand to a supplicant we
// start: the one its config names, else the TrimUI image's own when it is
// writable, else a /tmp directory this process can create.
func supplicantStartDir() string {
	for _, dir := range supplicantControlDirs() {
		if dir == "" {
			continue
		}
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	return tempSupplicantDir()
}

// tempSupplicantDir is the writable control directory a supplicant we start
// falls back to when the image's own is missing or root-owned. It is on the
// conventional list, so discovery looks there too.
func tempSupplicantDir() string { return filepath.Join(os.TempDir(), "wpa_supplicant") }

// startSupplicantFor starts wpa_supplicant for one interface with the arguments
// the TG5040 images use: daemonise, nl80211, this interface, this config, this
// control directory. It is the same command MinUI's own Wi-Fi
// packages run on this hardware. "nl80211,wext" is a list the supplicant tries
// in order: nl80211 wins wherever it did before (the XR829's and the Smart Pro
// S's AIC8800 drivers are cfg80211 ones), and a build or vendor driver without
// it falls back to wireless extensions instead of refusing to start.
func startSupplicantFor(iface, config, ctrlDir string) (string, error) {
	args := []string{"-B", "-D", "nl80211,wext", "-i", iface, "-c", config, "-O", ctrlDir}
	return wifiRunner(supplicantStartTimeout, "", wifiToolCommand("wpa_supplicant"), args...)
}

// ensureWifiBackend creates the supplicant route when the image has a supplicant
// but nothing is listening. A Brick that has never had Wi-Fi switched on in the
// stock firmware has a radio and no control socket — the supplicant is started
// by the firmware's own menu — so the socket the picker looks for only exists
// after something starts it. It reports whether it ran the start command.
func ensureWifiBackend() bool { return ensureWifiBackendRetry(false) }

// ensureWifiBackendMu makes the whole check-then-start one step: the Home
// tile, the Wi-Fi page and the keeper can all ask at once, and two starts on
// one radio leave two supplicants fighting over it.
var ensureWifiBackendMu sync.Mutex

// ensureWifiBackendRetry is ensureWifiBackend; again lifts the one start per
// session (the keeper's later tries), which is safe here because it happens
// under the lock and after the running-process check.
func ensureWifiBackendRetry(again bool) bool {
	if winWifiActive() {
		return false
	}
	// The hotspot holds the radio in AP mode (hotspot.go); a supplicant now
	// would fight hostapd for it. Turning the hotspot off starts it again.
	if hotspotHoldsRadio() {
		return false
	}
	ensureWifiBackendMu.Lock()
	defer ensureWifiBackendMu.Unlock()
	// Again under the lock: the hotspot takes it around its station-off step
	// (hotspot_linux.go), so a start that began first finishes before the
	// hotspot looks, and one that waited here sees the hotspot now.
	if hotspotHoldsRadio() {
		return false
	}
	// wpa_cli counts as a backend whether or not a supplicant is running, so
	// on the TrimUI the supplicant itself is asked; without this a dead
	// supplicant there was never started again (wifi_keeper.go). Elsewhere a
	// wpa_cli image may have a supplicant reached only over D-Bus
	// (NetworkManager), which must not get a second one.
	switch wifiCommandBackend() {
	case wifiBackendSocket:
		return false
	case wifiBackendCli:
		if !IsTrimuiDevice() || wifiSupplicantAnswers() {
			return false
		}
	}
	iface := wifiInterface()
	if iface == "" {
		return false
	}
	// A supplicant that runs but does not answer (hung, slow, or a local
	// socket problem) is reported, not doubled.
	if pid := supplicantPIDFor(iface); pid > 0 {
		recordSupplicantStart(iface, fmt.Sprintf("running (pid %d) but not answering — not starting a second one", pid))
		return false
	}
	// Never start a supplicant against a radio the firmware has switched off:
	// the first thing it would do is fail, and the picker's radio switch owns
	// that decision.
	if on, ok := wifiRadioState(); ok && !on {
		return false
	}
	config := wifiSupplicantConfigPath()
	if config == "" || !wifiToolExists("wpa_supplicant") {
		return false
	}
	if again {
		resetSupplicantStart(iface)
	}
	if !beginSupplicantStart(iface) {
		return false
	}
	dir := supplicantStartDir()
	out, err := startSupplicantFor(iface, config, dir)
	// "ctrl_iface exists" is a supplicant already holding the socket, and any
	// process on the radio by now is one: the /tmp fallback would be a second.
	if err != nil && dir != tempSupplicantDir() && !strings.Contains(out, "ctrl_iface exists") && supplicantPIDFor(iface) == 0 {
		// The image's control directory can be root-owned and read-only for this
		// process; a socket in a temporary directory is still reachable, and
		// discovery reads the same list this start was given.
		alt := tempSupplicantDir()
		if out2, err2 := startSupplicantFor(iface, config, alt); err2 == nil {
			dir, out, err = alt, out2, nil
		}
	}
	if err != nil {
		reason := firstLine(err.Error())
		if extra := firstLine(strings.TrimSpace(out)); extra != "" {
			reason += ": " + extra
		}
		recordSupplicantStart(iface, "failed: "+reason)
		recordWiFiError("supplicant start", errors.New(reason))
		logPatch("wifi: starting wpa_supplicant for %s failed: %v %s", iface, err, firstLine(strings.TrimSpace(out)))
		return true
	}
	recordSupplicantStart(iface, "started by JukaHub (ctrl_interface "+dir+")")
	logPatch("wifi: started wpa_supplicant for %s (ctrl_interface %s)", iface, dir)
	// The daemon creates the socket as it initialises; a fresh dial is cheap and
	// the answer is what the picker needs before it scans.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		resetWiFiInterfaceCache()
		if wifiCommandBackend() == wifiBackendSocket || wifiSupplicantAnswers() {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	recordSupplicantStart(iface, "started, but no control socket appeared in "+dir)
	return true
}

// wifiSupplicantAnswers reports whether a supplicant answers STATUS for the
// radio (wifiResumeStatus: the socket where it is known, else wpa_cli).
func wifiSupplicantAnswers() bool {
	_, _, ok := wifiResumeStatus()
	return ok
}

// wifiUnavailableReason explains an unavailable backend in one line.
func wifiUnavailableReason() string {
	if winWifiActive() {
		return winWifiUnavailableReason()
	}
	switch {
	case hotspotHoldsRadio():
		return "The hotspot is using the radio — turn it off in Tools → Hotspot to use Wi-Fi"
	case wifiInterface() == "":
		if wifiHardwarePresent() {
			return "Wi-Fi is off — turn the radio on, then reopen this list"
		}
		return "No wireless network interface on this device"
	case !wifiToolExists("wpa_cli"):
		return "Wi-Fi control needs wpa_cli or a wpa_supplicant control socket, and this image has neither"
	}
	return ""
}

// wifiFailureMessage turns wpa_cli's FAIL output into the line the user sees.
func wifiFailureMessage(out string) string {
	for _, line := range strings.Split(out, "\n") {
		t := strings.TrimSpace(line)
		if t == "FAIL" || strings.HasPrefix(t, "FAIL-") {
			return t
		}
	}
	return "wpa_cli reported a failure"
}

// wifiCommandFailed reports whether wpa_cli printed a failure for a command.
// wpa_cli exits 0 even when the supplicant rejects a command, so the output is
// the only reliable signal.
func wifiCommandFailed(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		t := strings.TrimSpace(line)
		if t == "FAIL" || strings.HasPrefix(t, "FAIL-") {
			return true
		}
	}
	return false
}

// wifiScanBusy reports whether wpa_cli refused a scan because one is already
// running. The supplicant scans on its own schedule and the picker asks as soon
// as it opens, so this is an ordinary answer on a handheld — the results
// already on their way are what the caller wanted. Some builds exit non-zero for
// it, which used to reach the panel as a bare "exit status 255".
func wifiScanBusy(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "FAIL-BUSY" {
			return true
		}
	}
	return false
}

// wifiWPA runs one wpa_cli command against the detected interface.
func wifiWPA(args ...string) (string, error) {
	return wifiWPAInput("", args...)
}

// wifiWPAInput is wifiWPA with a command script on stdin. argv is built here so
// every call reaches the same control socket: `-p <dir>` is passed only when the
// socket for this interface was actually found, because a wrong -p fails where
// the default would have worked.
func wifiWPAInput(stdin string, args ...string) (string, error) {
	iface := wifiInterface()
	if iface == "" {
		return "", errors.New(wifiUnavailableReason())
	}
	switch wifiCommandBackend() {
	case wifiBackendCli:
		full := make([]string, 0, len(args)+4)
		if dir := wifiCtrlDirCached(iface); dir != "" {
			full = append(full, "-p", dir)
		}
		full = append(full, "-i", iface)
		full = append(full, args...)
		return wifiRunner(wifiCommandTimeout, stdin, wifiToolCommand("wpa_cli"), full...)
	case wifiBackendSocket:
		// The same commands over the supplicant's own socket, for an image
		// that ships no wpa_cli.
		return wifiSocketScript(wifiCtrlDirCached(iface), iface, stdin, args...)
	}
	return "", errors.New(wifiUnavailableReason())
}

// wifiWPAChecked is wifiWPA that also treats a printed FAIL as an error, and
// that turns a non-zero exit into the reason wpa_cli printed rather than Go's
// own "exit status 255".
func wifiWPAChecked(args ...string) (string, error) {
	out, err := wifiWPA(args...)
	if err == nil && !wifiCommandFailed(out) {
		return out, nil
	}
	return out, wifiCommandError(out, err)
}

// wifiCommandError is the reason the panel shows for a failed call. wpa_cli
// exits non-zero *and* prints why — a bare "exit status 255" was the whole
// message a person got on a device whose supplicant lives somewhere wpa_cli's
// default does not look, which names nothing and suggests nothing.
func wifiCommandError(out string, err error) error {
	// A FAIL is a failure whether or not the CLI also exited non-zero: some
	// builds exit 0 for a refused command, and the output is the only signal
	// that is the same everywhere.
	// Every command failure passes through here, so this is also where the
	// diagnostics sheet's "last error" is kept: one choke point, and the sheet
	// cannot disagree with what the panel was told.
	if wifiCommandFailed(out) {
		e := errors.New(wifiFailureMessage(out))
		recordWiFiError("command", e)
		return e
	}
	if err == nil {
		return nil
	}
	if line := wifiFirstOutputLine(out); line != "" {
		e := errors.New(wifiExplainWPAOutput(line))
		recordWiFiError("command", e)
		return e
	}
	e := fmt.Errorf("wpa_cli did not answer (%w)", err)
	recordWiFiError("command", e)
	return e
}

// wifiExplainWPAOutput turns wpa_cli's own prose into a sentence the picker can
// show. Unrecognised output is passed through: it is already the tool's words,
// and inventing a friendlier paraphrase would drop the detail a bug report
// needs.
func wifiExplainWPAOutput(line string) string {
	low := strings.ToLower(line)
	switch {
	case strings.Contains(low, "permission denied"):
		return "Wi-Fi is not permitted for this app (" + line + ")"
	case strings.Contains(low, "failed to connect") || strings.Contains(low, "ctrl_ifname") || strings.Contains(low, "ctrl_iface"):
		return "Wi-Fi control is unreachable — wpa_supplicant is not answering"
	}
	return line
}

// wifiFirstOutputLine is the first non-empty line of a command's output, which
// is where wpa_cli puts the reason it gives for a failure.
func wifiFirstOutputLine(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}

// ── Parsing ────────────────────────────────────────────────────────────────

// parseWPAStatus reads `wpa_cli status` output. Values may contain '=' (an SSID
// can), so each line is split on the first one only.
func parseWPAStatus(out string) wifiStatus {
	st := wifiStatus{}
	for _, line := range strings.Split(out, "\n") {
		// Only the line ending and the key are trimmed: an SSID may legally
		// start or end with a space, and trimming the value would turn it into
		// a different network.
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "wpa_state":
			st.State = v
		case "ssid":
			st.SSID = wpaUnescape(v)
		case "ip_address":
			st.IP = v
		}
	}
	st.Connected = st.State == wifiCompleteState && st.SSID != ""
	return st
}

// parseWPANetworks reads `wpa_cli list_networks`. The first line is the header;
// a row is id, ssid, bssid, flags. A flags field may be absent on old builds.
func parseWPANetworks(out string) []savedNetwork {
	nets := make([]savedNetwork, 0, 4)
	for i, line := range strings.Split(out, "\n") {
		if i == 0 || strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		id, err := strconv.Atoi(strings.TrimSpace(fields[0]))
		if err != nil {
			continue
		}
		n := savedNetwork{ID: id, SSID: wpaUnescape(fields[1])}
		if len(fields) > 3 {
			n.Flags = fields[3]
		}
		nets = append(nets, n)
	}
	return nets
}

// parseWPAScanResults reads `wpa_cli scan_results`. Rows are tab-separated:
// bssid, frequency, signal level, flags, ssid. Hidden networks (empty SSID) are
// dropped: the picker cannot show a name for them, and offering a blank row the
// user cannot distinguish from another blank row would be worse than omitting
// them.
func parseWPAScanResults(out string) []wifiNetwork {
	nets := make([]wifiNetwork, 0, 16)
	for i, line := range strings.Split(out, "\n") {
		if i == 0 || strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 5 {
			continue
		}
		ssid := wpaUnescape(strings.TrimRight(fields[4], "\r\x00"))
		// A hidden network is printed as an empty name or as \x00 padding.
		if strings.TrimSpace(strings.Trim(ssid, "\x00")) == "" {
			continue
		}
		signal, err := strconv.Atoi(strings.TrimSpace(fields[2]))
		if err != nil {
			continue
		}
		nets = append(nets, wifiNetwork{
			SSID:    ssid,
			BSSID:   strings.TrimSpace(fields[0]),
			Signal:  signal,
			Secured: wifiNeedsPassphrase(fields[3]),
		})
	}
	return nets
}

// wifiNeedsPassphrase classifies the flags column. OWE is deliberately treated
// as open: it needs no shared secret, and the picker must not ask for a
// password that does not exist.
func wifiNeedsPassphrase(flags string) bool {
	f := strings.ToUpper(flags)
	for _, tag := range []string{"WPA", "RSN", "SAE", "PSK", "WEP"} {
		if strings.Contains(f, tag) {
			return true
		}
	}
	return false
}

// mergeWiFiNetworks marks saved and current networks on the scan result and
// keeps one row per SSID (the strongest BSSID). Two rows with the same name
// would be indistinguishable to the user.
func mergeWiFiNetworks(scanned []wifiNetwork, saved []savedNetwork, st wifiStatus) []wifiNetwork {
	bySSID := make(map[string]wifiNetwork, len(scanned))
	for _, n := range scanned {
		if prev, ok := bySSID[n.SSID]; ok && prev.Signal >= n.Signal {
			continue
		}
		bySSID[n.SSID] = n
	}
	for _, s := range saved {
		n, ok := bySSID[s.SSID]
		if !ok || s.SSID == "" {
			continue
		}
		n.Saved = true
		n.SaveID = s.ID
		if s.SSID == st.SSID && st.Connected {
			n.Active = true
		}
		bySSID[s.SSID] = n
	}
	if st.Connected && st.SSID != "" {
		if n, ok := bySSID[st.SSID]; ok {
			n.Active = true
			bySSID[st.SSID] = n
		}
	}
	nets := make([]wifiNetwork, 0, len(bySSID))
	for _, n := range bySSID {
		nets = append(nets, n)
	}
	sort.Slice(nets, func(i, j int) bool {
		if nets[i].Active != nets[j].Active {
			return nets[i].Active
		}
		if nets[i].Signal != nets[j].Signal {
			return nets[i].Signal > nets[j].Signal
		}
		return nets[i].SSID < nets[j].SSID
	})
	return nets
}

// wifiSignalBars maps dBm to a 1..4 bar reading. 0 is "unknown" and shows one
// bar rather than a full-strength lie.
func wifiSignalBars(rssi int) int {
	if rssi >= 0 {
		// 0 means the scan did not report a level; do not draw full bars.
		return 1
	}
	switch {
	case rssi >= -55:
		return 4
	case rssi >= -67:
		return 3
	case rssi >= -78:
		return 2
	default:
		return 1
	}
}

// wifiRowBars is the bar count for one picker row. The connected row is the one
// link the app can measure directly, so it takes the status meter's reading
// through the same seam the meter uses — /proc/net/wireless, then
// `wpa_cli signal_poll` — instead of the scan's level for our own AP, which can
// be absent, stale, or a driver's 0. That is what makes a /proc-less image show
// real bars on its own network in the picker, not just in the corner meter.
// Every other row keeps the scan's RSSI, and a meter that reports "unknown" or
// "no link" leaves the scan value alone rather than drawing a state the row has
// no room to explain.
func wifiRowBars(n wifiNetwork, meterLevel func() int) int {
	if n.Active && meterLevel != nil {
		if level := meterLevel(); level >= 1 && level <= 4 {
			return level
		}
	}
	return wifiSignalBars(n.Signal)
}

// wifiSignalSample is what `wpa_cli signal_poll` says about the associated
// link. It is the supplicant's own view, so it stays available on images whose
// kernel was built without wireless extensions and therefore has no
// /proc/net/wireless at all.
type wifiSignalSample struct {
	// RSSI is the signal level in dBm: always negative, -50 is strong and
	// below -85 is barely usable.
	RSSI int
	// LinkKbps is the negotiated link rate in kbit/s, 0 when not reported.
	LinkKbps int
	// Noise is the noise floor in dBm when the driver reports it.
	Noise int
	// FreqMHz is the channel centre frequency in MHz.
	FreqMHz int
}

// wifiSignalPoll asks wpa_supplicant for the current signal strength. It errors
// with the reason a caller can show (no interface, no wpa_cli, FAIL, or a
// report without a usable RSSI).
func wifiSignalPoll() (wifiSignalSample, error) {
	if winWifiActive() {
		return winWifiSignalPoll()
	}
	out, err := wifiWPA("signal_poll")
	if err := wifiCommandError(out, err); err != nil {
		return wifiSignalSample{}, err
	}
	return parseWPASignalPoll(out)
}

// parseWPASignalPoll reads `wpa_cli signal_poll` output. The report is
// key=value lines (some builds prefix a "Selected interface 'wlan0'" line), and
// a non-negative RSSI is not a measurement: the supplicant prints 0 or -1 when
// it has no number, and drawing bars from that is the lie this parser exists to
// avoid.
func parseWPASignalPoll(out string) (wifiSignalSample, error) {
	var sample wifiSignalSample
	sawRSSI := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "RSSI":
			if n, err := strconv.Atoi(value); err == nil {
				sample.RSSI = n
				sawRSSI = true
			}
		case "LINKSPEED":
			if n, err := strconv.Atoi(value); err == nil {
				sample.LinkKbps = n
			}
		case "NOISE":
			if n, err := strconv.Atoi(value); err == nil {
				sample.Noise = n
			}
		case "FREQUENCY":
			if n, err := strconv.Atoi(value); err == nil {
				sample.FreqMHz = n
			}
		}
	}
	if !sawRSSI || sample.RSSI >= 0 || sample.RSSI < -110 {
		return sample, errors.New("signal_poll reported no usable RSSI")
	}
	return sample, nil
}

// sameWiFiScan reports whether two scans saw the same access points with the
// same strengths. It is how the scan wait tells a fresh result from the stale
// list that is still on the supplicant.
func sameWiFiScan(a, b []wifiNetwork) bool {
	if len(a) != len(b) {
		return false
	}
	key := func(nets []wifiNetwork) []string {
		out := make([]string, 0, len(nets))
		for _, n := range nets {
			out = append(out, n.BSSID+"|"+strconv.Itoa(n.Signal))
		}
		sort.Strings(out)
		return out
	}
	ka, kb := key(a), key(b)
	for i := range ka {
		if ka[i] != kb[i] {
			return false
		}
	}
	return true
}

// ── Validation ─────────────────────────────────────────────────────────────

// validateWiFiSSID enforces the 802.11 limits and keeps control characters out
// of the supplicant configuration.
func validateWiFiSSID(ssid string) error {
	if ssid == "" {
		return errors.New("the network name is empty")
	}
	if len(ssid) > wifiMaxSSIDBytes {
		return fmt.Errorf("the network name is longer than %d bytes", wifiMaxSSIDBytes)
	}
	for _, r := range ssid {
		if r < 0x20 || r == 0x7f {
			return errors.New("the network name contains a control character")
		}
	}
	return nil
}

// validateWiFiPassphrase accepts the WPA2 rules: 8..63 characters, or exactly
// 64 hexadecimal digits (the raw-key form).
func validateWiFiPassphrase(pass string) error {
	if pass == "" {
		return errors.New("enter the network password")
	}
	if len(pass) == 64 {
		for _, r := range pass {
			if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
				return errors.New("a 64-character password must be hexadecimal")
			}
		}
		return nil
	}
	if len(pass) < wifiMinPassphraseLen || len(pass) > wifiMaxPassphraseLen {
		return fmt.Errorf("the password must be %d–%d characters", wifiMinPassphraseLen, wifiMaxPassphraseLen)
	}
	for _, r := range pass {
		if r < 0x20 || r == 0x7f {
			return errors.New("the password contains a control character")
		}
	}
	return nil
}

// wpaSSIDArg is the ssid value for set_network: the name's raw bytes in hex.
//
// wpa_supplicant reads a quoted value verbatim — everything between the first
// and the last quote, with no escape processing — so the old backslash-escaping
// configured `Home\"Net` for a network called Home"Net, and a name the
// supplicant itself prints with \xNN escapes (anything non-ASCII, see
// wpaUnescape) could not be written back at all. Hex is the one form every byte
// survives, in wpa_cli's argv and over the control socket alike.
func wpaSSIDArg(ssid string) string {
	return hex.EncodeToString([]byte(ssid))
}

// wifiRawPSK reports whether a password is the 64-hex-digit raw-key form.
func wifiRawPSK(pass string) bool {
	if len(pass) != 64 {
		return false
	}
	for i := 0; i < len(pass); i++ {
		if strings.IndexByte("0123456789abcdefABCDEF", pass[i]) < 0 {
			return false
		}
	}
	return true
}

// wpaPSKArg is the psk value for set_network. A raw 64-digit key goes unquoted:
// quoted, the supplicant counts 64 characters and refuses it as a passphrase
// longer than 63, so a raw key could never be used. A passphrase goes between
// quotes exactly as typed — the supplicant (and wpa_cli's stdin tokenizer)
// takes everything up to the last quote verbatim, so escaping a quote or a
// backslash changed the password and the router rejected it. Validation has
// already kept newlines, which would end the command, out.
func wpaPSKArg(pass string) string {
	if wifiRawPSK(pass) {
		return pass
	}
	return `"` + pass + `"`
}

// wpaUnescape decodes the escapes wpa_supplicant uses when it prints an SSID
// (printf_encode: \\ \" \e \n \r \t and \xNN for every other byte outside
// printable ASCII). Without it a café's network read as "Caf\xc3\xa9" in the
// picker, and status, scan and saved lists could only ever be compared in their
// escaped forms. Unknown escapes keep their backslash, so a decoder mismatch
// shows up as text rather than as a silently different name.
func wpaUnescape(s string) string {
	if strings.IndexByte(s, '\\') < 0 {
		return s
	}
	hexVal := func(c byte) int {
		switch {
		case c >= '0' && c <= '9':
			return int(c - '0')
		case c >= 'a' && c <= 'f':
			return int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			return int(c-'A') + 10
		}
		return -1
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			out = append(out, c)
			continue
		}
		switch next := s[i+1]; next {
		case '\\', '"':
			out = append(out, next)
			i++
		case 'e':
			out = append(out, 0x1b)
			i++
		case 'n':
			out = append(out, '\n')
			i++
		case 'r':
			out = append(out, '\r')
			i++
		case 't':
			out = append(out, '\t')
			i++
		case 'x':
			if i+3 < len(s) && hexVal(s[i+2]) >= 0 && hexVal(s[i+3]) >= 0 {
				out = append(out, byte(hexVal(s[i+2])<<4|hexVal(s[i+3])))
				i += 3
			} else {
				out = append(out, c)
			}
		default:
			out = append(out, c)
		}
	}
	return string(out)
}

// ── Reads ──────────────────────────────────────────────────────────────────

// wifiReadStatus returns the current association state.
func wifiReadStatus() (wifiStatus, error) {
	var st wifiStatus
	var err error
	if winWifiActive() {
		st, err = winWifiStatus()
	} else {
		out, werr := wifiWPA("status")
		if werr2 := wifiCommandError(out, werr); werr2 != nil {
			wifiSetConnectedSSID(wifiStatus{}, werr2)
			return wifiStatus{}, werr2
		}
		st = parseWPAStatus(out)
	}
	wifiSetConnectedSSID(st, err)
	return st, err
}

// wifiReadSavedNetworks returns the networks wpa_supplicant remembers.
func wifiReadSavedNetworks() ([]savedNetwork, error) {
	if winWifiActive() {
		return winWifiSavedNetworks()
	}
	out, err := wifiWPA("list_networks")
	if err := wifiCommandError(out, err); err != nil {
		return nil, err
	}
	return parseWPANetworks(out), nil
}

// wifiReadScanResults returns the last scan without starting a new one.
func wifiReadScanResults() ([]wifiNetwork, error) {
	if winWifiActive() {
		return winWifiScanResults()
	}
	out, err := wifiWPA("scan_results")
	if err := wifiCommandError(out, err); err != nil {
		return nil, err
	}
	return parseWPAScanResults(out), nil
}

// wifiScanNetworks asks for a fresh scan and waits until scan_results differs
// from the stale list. A supplicant that answers "OK" but never refreshes is
// common enough that returning the old list silently would be misleading.
func wifiScanNetworks() ([]wifiNetwork, error) {
	if winWifiActive() {
		return winWifiScanNetworks()
	}
	before, _ := wifiReadScanResults()
	if out, err := wifiWPAChecked("scan"); err != nil && !wifiScanBusy(out) {
		// A soft-blocked radio is the common "Wi-Fi stopped working" state
		// and wpa_cli's only answer is FAIL — name it instead.
		if radioOn, radioOK := wifiRadioState(); radioOK && !radioOn {
			return nil, errors.New("Wi-Fi is turned off")
		}
		return nil, err
	}
	deadline := time.Now().Add(wifiScanWaitTimeout)
	for {
		nets, err := wifiReadScanResults()
		if err == nil && len(nets) > 0 && !sameWiFiScan(before, nets) {
			return nets, nil
		}
		if time.Now().After(deadline) {
			if len(nets) > 0 {
				return nets, nil
			}
			return nil, errors.New("the scan found no networks")
		}
		time.Sleep(wifiScanPoll)
	}
}

// wifiSnapshot is everything the panel needs for one refresh.
type wifiSnapshot struct {
	Status   wifiStatus
	Networks []wifiNetwork
	Saved    []savedNetwork
	RadioOn  bool
	RadioOK  bool
}

// wifiReadSnapshot merges status, saved networks and the last scan. It does not
// trigger a scan, so it is cheap enough to call after a join.
func wifiReadSnapshot() (wifiSnapshot, error) {
	if winWifiActive() {
		return winWifiReadSnapshot()
	}
	st, err := wifiReadStatus()
	if err != nil {
		return wifiSnapshot{}, err
	}
	saved, _ := wifiReadSavedNetworks()
	scanned, _ := wifiReadScanResults()
	snap := wifiSnapshot{
		Status:   st,
		Saved:    saved,
		Networks: mergeWiFiNetworks(scanned, saved, st),
	}
	snap.RadioOn, snap.RadioOK = wifiRadioState()
	return snap, nil
}

// ── Writes ─────────────────────────────────────────────────────────────────

// wifiNextNetworkID returns the id of the network just added. `add_network`
// prints it, but the number is also the highest id in list_networks; using the
// list avoids depending on the CLI's output format across versions.
func wifiNextNetworkID(addOutput string) (int, error) {
	nets, err := wifiReadSavedNetworks()
	if err == nil && len(nets) > 0 {
		maxID := -1
		for _, n := range nets {
			if n.ID > maxID {
				maxID = n.ID
			}
		}
		if maxID >= 0 {
			return maxID, nil
		}
	}
	// Fallback: the last integer printed by add_network.
	for _, tok := range strings.Fields(addOutput) {
		if id, err := strconv.Atoi(strings.TrimSpace(tok)); err == nil && id >= 0 {
			return id, nil
		}
	}
	return 0, errors.New("could not determine the new network id")
}

// wifiSetPassphrase sends the PSK on stdin. This is the one call that must not
// put the secret in argv: `ps` lists every argument of every process.
func wifiSetPassphrase(id int, pass string) (string, error) {
	script := fmt.Sprintf("set_network %d psk %s\n", id, wpaPSKArg(pass))
	out, err := wifiWPAInput(script)
	return out, wifiCommandError(out, err)
}

// wifiWaitForAssociation polls until the supplicant reports COMPLETED on the
// SSID that was requested. Checking the SSID matters: a failed join leaves the
// previous network COMPLETED, which would otherwise read as success.
func wifiWaitForAssociation(ssid string, timeout time.Duration) (wifiStatus, error) {
	wifiJoining.Add(1)
	defer wifiJoining.Add(-1)
	deadline := time.Now().Add(timeout)
	last := wifiStatus{}
	lastErr := error(nil)
	// handshakeFails counts handshakes that fell back to scanning: two in a
	// row is a key the router refuses, and waiting out the rest of the timeout
	// would only delay the password prompt. A join still in the handshake at
	// the deadline with none failed gets a little longer instead: on the slow
	// handheld radio that is a join about to finish, not a wrong password.
	handshakeFails := 0
	extended := false
	// scanRetried: a join that ends in SCANNING is not a refusal — the
	// supplicant is busy with a scan (this page's, the keeper's, or one a
	// previous attempt queued) and never got to the association. Ending the
	// scan and asking again is worth one more wait; without it a saved network
	// with excellent signal failed with "could not join … (scanning)".
	scanRetried := false
	for {
		st, err := wifiReadStatus()
		if err == nil {
			if wifiInHandshake(last.State) && !wifiInHandshake(st.State) && st.State != wifiCompleteState {
				handshakeFails++
			}
			last = st
			if st.Connected && st.SSID == ssid {
				return st, nil
			}
			if handshakeFails >= 2 {
				break
			}
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			if !scanRetried && last.State == "SCANNING" {
				scanRetried = true
				logInfo("wifi", "join of %s is stuck scanning; ending the scan and asking again", ssid)
				wifiClearStuckScan()
				deadline = time.Now().Add(wifiAssociateScanWait)
				continue
			}
			if !extended && handshakeFails == 0 && (wifiInHandshake(last.State) || last.State == "ASSOCIATING" || last.State == "ASSOCIATED" || last.State == "AUTHENTICATING") {
				extended = true
				deadline = time.Now().Add(8 * time.Second)
				logInfo("wifi", "join of %s still %s at the timeout; waiting 8 s more", ssid, strings.ToLower(last.State))
				continue
			}
			break
		}
		time.Sleep(wifiAssociatePoll)
	}
	logInfo("wifi", "join of %s failed: last state %q, %s", ssid, last.State, pluralizeCount(handshakeFails, "failed handshake", "failed handshakes"))
	if handshakeFails >= 2 || wifiInHandshake(last.State) {
		return last, fmt.Errorf("could not join %s: the password was rejected", ssid)
	}
	if last.State == "" && lastErr != nil {
		return last, fmt.Errorf("could not join %s: %s", ssid, firstLine(lastErr.Error()))
	}
	state := last.State
	if state == "" {
		state = "no association"
	}
	if state == "SCANNING" {
		// Even the second wait ended in a scan: the supplicant is not moving on
		// by itself, and the page's Reset is what clears it.
		return last, fmt.Errorf("could not join %s: the radio kept scanning — press Reset on the Wi-Fi page, or turn Wi-Fi off and on again", ssid)
	}
	return last, fmt.Errorf("could not join %s (%s)", ssid, strings.ToLower(state))
}

// wifiClearStuckScan ends a scan that is holding the radio past the join
// timeout and asks the supplicant to associate with the network it was told to
// join. Both are best-effort: an image whose supplicant has no abort_scan
// answers FAIL, and the join's second wait then reports the truth.
func wifiClearStuckScan() {
	if _, err := wifiWPA("abort_scan"); err != nil {
		logInfo("wifi", "abort_scan: %v", err)
	}
	if out, err := wifiWPA("reassociate"); err != nil || wifiCommandFailed(out) {
		logWarn("wifi", "reassociate after a stuck scan failed: %v %s", err, firstLine(out))
	}
}

// wifiInHandshake reports whether a supplicant state is the WPA key exchange.
// Pure.
func wifiInHandshake(state string) bool {
	return state == "4WAY_HANDSHAKE" || state == "GROUP_HANDSHAKE"
}

// wifiObtainAddress asks the firmware's DHCP client for a lease when the
// supplicant did not already get one. It is best-effort: a connected network
// without an address is still worth reporting as connected.
//
// The address the supplicant reports is only trusted when the radio was already
// on this same network before the join (prevSSID) and still has the default
// route: on the TrimUI the firmware's DHCP runs inside MainUI, which JukaHub
// stops, so an address left from the previous network or from before a drop
// used to be taken as the new lease and the join ended with no working network.
func wifiObtainAddress(iface, prevSSID string) (string, error) {
	// A join just finished: the connectivity probe looks now rather than at
	// its next turn, so Chat and Juka see the network at once (netmon.go),
	// and DHCP may just have rewritten resolv.conf (dnschanger_linux.go).
	defer netNudge()
	defer dnsWake()
	// Elsewhere the system's own DHCP client already serves the join, and a
	// second one is only in its way.
	if st, err := wifiReadStatus(); err == nil && st.IP != "" && (!IsTrimuiDevice() || (st.SSID == prevSSID && wifiIfaceRouted(iface))) {
		return st.IP, nil
	}
	// A udhcpc already serving the radio (the firmware's, or the keeper's
	// one-shot) is asked to renew instead of a second client being started
	// beside it. Not over an old network's address and route: that would
	// read as the answer at once.
	if !wifiIfaceRouted(iface) && wifiSignalRenew(iface) {
		for end := time.Now().Add(8 * time.Second); time.Now().Before(end); {
			time.Sleep(500 * time.Millisecond)
			if wifiIfaceRouted(iface) {
				if st, err := wifiReadStatus(); err == nil && st.IP != "" {
					logInfo("wifi", "DHCP on %s after the join: %s (running udhcpc renewed)", iface, st.IP)
					return st.IP, nil
				}
			}
		}
	}
	ip, err := wifiRunDHCP(iface)
	if err != nil {
		logWarn("wifi", "DHCP on %s after the join: %v", iface, err)
	} else {
		logInfo("wifi", "DHCP on %s after the join: %s", iface, ip)
	}
	return ip, err
}

// wifiDHCPMu serialises wifiRunDHCP.
var wifiDHCPMu sync.Mutex

// wifiRunDHCP runs the firmware's one-shot DHCP client for iface and returns
// the address the supplicant then reports. The wake watcher calls it too
// (wifi_resume.go), where "the supplicant has an address" is not the question:
// a link that went down and up keeps its address but loses its route.
func wifiRunDHCP(iface string) (string, error) {
	// One client at a time: a join and the keeper asking together would run
	// two, and both rewrite the address and the routes.
	wifiDHCPMu.Lock()
	defer wifiDHCPMu.Unlock()
	type dhcpClient struct {
		name string
		args []string
	}
	attempts := make([]dhcpClient, 0, 3)
	if wifiToolExists("udhcpc") {
		// Five discovers two seconds apart fit inside wifiDHCPTimeout, with
		// room for an offer to the last one and its request; with
		// busybox's default three seconds the fifth was still unanswered when
		// the runner killed the client.
		attempts = append(attempts, dhcpClient{"udhcpc", []string{"-i", iface, "-n", "-q", "-t", "5", "-T", "2"}})
	}
	if wifiToolExists("dhcpcd") {
		attempts = append(attempts, dhcpClient{"dhcpcd", []string{"-n", "-t", "8", iface}})
	}
	// dhclient is the lease-seeker of standard distributions; an image that
	// ships only it used to end in "no IP address was assigned".
	if wifiToolExists("dhclient") {
		attempts = append(attempts, dhcpClient{"dhclient", []string{"-1", iface}})
	}
	for _, c := range attempts {
		if _, err := wifiRunner(wifiDHCPTimeout, "", wifiToolCommand(c.name), c.args...); err != nil {
			continue
		}
		if st, err := wifiReadStatus(); err == nil && st.IP != "" {
			return st.IP, nil
		}
	}
	return "", errors.New("no IP address was assigned")
}

// wifiJoin creates a network, optionally sets its PSK, selects it and saves it.
// secured tells key_mgmt what to use, so an open network is not asked for a
// password and a WPA network is never configured as open.
func wifiJoin(ssid, passphrase string, secured bool) (wifiJoinResult, error) {
	res := wifiJoinResult{SSID: ssid}
	if err := validateWiFiSSID(ssid); err != nil {
		return res, err
	}
	if secured {
		if err := validateWiFiPassphrase(passphrase); err != nil {
			return res, err
		}
	}
	defer wifiRefreshConnectedSSID()
	if winWifiActive() {
		return winWifiJoin(ssid, passphrase, secured)
	}
	if !wifiControlAvailable() {
		return res, errors.New(wifiUnavailableReason())
	}
	// The keeper (wifi_keeper.go) stands aside while the user drives the radio.
	defer wifiUserOpBegin()()
	wifiKeeperUserAction(false)
	// The network the radio was on decides whether its address can be kept
	// (wifiObtainAddress).
	prevSSID := ""
	if before, err := wifiReadStatus(); err == nil && before.Connected {
		prevSSID = before.SSID
	}
	// The supplicant may already hold an entry for this SSID with a password
	// the router no longer accepts. Joining must not leave both: the stale
	// entry would win every later lookup. It is remembered here and removed
	// only after the new join works, so a failed attempt keeps the old key.
	preSaved, _ := wifiReadSavedNetworks()
	prevID, hadPrev := wifiSavedID(ssid, preSaved)

	addOut, err := wifiWPAChecked("add_network")
	if err != nil {
		return res, err
	}
	id, err := wifiNextNetworkID(addOut)
	if err != nil {
		return res, err
	}
	// Any failure from here on removes the half-configured entry, so repeated
	// failed attempts cannot fill the supplicant's list with duplicates (and a
	// later save_config cannot write them to disk).
	committed := false
	defer func() {
		if !committed {
			_, _ = wifiWPA("remove_network", strconv.Itoa(id))
		}
	}()
	if _, err := wifiWPAChecked("set_network", strconv.Itoa(id), "ssid", wpaSSIDArg(ssid)); err != nil {
		return res, err
	}
	if secured {
		if _, err := wifiSetPassphrase(id, passphrase); err != nil {
			return res, err
		}
		// WPA3-personal routers will not join with the default WPA-PSK-only
		// key management, and a router that requires protected management
		// frames will not join without them. Offering SAE alongside WPA-PSK
		// covers transition and WPA3-only networks; optional PMF keeps every
		// WPA2 network working. A supplicant built without either answers
		// FAIL — that is not an error here: the default configuration stays,
		// which is exactly what shipped before.
		_, _ = wifiWPAChecked("set_network", strconv.Itoa(id), "key_mgmt", "WPA-PSK SAE")
		_, _ = wifiWPAChecked("set_network", strconv.Itoa(id), "ieee80211w", "1")
	} else if _, err := wifiWPAChecked("set_network", strconv.Itoa(id), "key_mgmt", "NONE"); err != nil {
		return res, err
	}
	// select_network disables every other saved network (in memory, and on
	// disk at the next save_config); wifiReenableNetworks gives them back on
	// both outcomes below.
	if _, err := wifiWPAChecked("select_network", strconv.Itoa(id)); err != nil {
		_, _ = wifiWPA("remove_network", strconv.Itoa(id))
		committed = true
		wifiReenableNetworks(preSaved, -1)
		return res, err
	}

	st, err := wifiWaitForAssociation(ssid, wifiAssociateTimeout)
	if err != nil {
		// The new entry goes first (committed then stops the deferred remove
		// from repeating it); the networks the select disabled are enabled
		// again so the handheld falls back to one it knows instead of staying
		// offline until a reboot. Nothing was saved yet, so the file on disk
		// never saw the failed attempt.
		_, _ = wifiWPA("remove_network", strconv.Itoa(id))
		committed = true
		wifiReenableNetworks(preSaved, -1)
		return res, err
	}
	committed = true
	// The entry this join replaced goes now that the new one works: removing
	// it earlier would trade a working (if stale) key for a failed attempt.
	skip := -1
	if hadPrev && prevID != id {
		skip = prevID
	}
	wifiReenableNetworks(preSaved, skip)
	if skip >= 0 {
		_, _ = wifiWPA("remove_network", strconv.Itoa(prevID))
	}
	// Saved only now, after the join worked and the other networks are enabled
	// again: saving straight after select_network wrote every other network as
	// disabled=1, so the handheld never rejoined home after one visit to a
	// friend's Wi-Fi. save_config fails when the supplicant runs with
	// update_config=0; the connection still works, so that is a warning.
	saved := wifiSaveConfig()
	res.Saved = saved
	warnings := make([]string, 0, 2)
	if !saved {
		logWarn("wifi", "save_config failed: %s will not be rejoined after a reboot", ssid)
		warnings = append(warnings, "this network could not be saved for the next boot")
	}
	if ip, ipErr := wifiObtainAddress(wifiInterface(), prevSSID); ipErr == nil {
		res.IP = ip
	} else if st.IP != "" {
		res.IP = st.IP
	} else {
		warnings = append(warnings, "no IP address was assigned; check DHCP on this network")
	}
	res.Warn = strings.Join(warnings, "; ")
	return res, nil
}

// wifiSaveConfig writes the saved networks to the supplicant's config file and
// reports whether it could.
func wifiSaveConfig() bool {
	if out, err := wifiWPA("save_config"); err == nil && !wifiCommandFailed(out) {
		return true
	}
	// A config without update_config=1 refuses every save, so a network
	// joined here was gone after a reboot; the supplicant lets the switch be
	// flipped at run time, and the file then keeps it.
	if out, err := wifiWPA("set", "update_config", "1"); err != nil || wifiCommandFailed(out) {
		return false
	}
	if out, err := wifiWPA("save_config"); err != nil || wifiCommandFailed(out) {
		return false
	}
	logInfo("wifi", "save_config needed update_config=1; set it and saved")
	return true
}

// wifiNetworkDisabled reports whether list_networks flagged an entry as
// disabled on purpose. [TEMP-DISABLED] (a back-off after failed attempts) is
// not that and does not match.
func wifiNetworkDisabled(n savedNetwork) bool {
	return strings.Contains(n.Flags, "[DISABLED]")
}

// wifiReenableNetworks undoes select_network's side effect. select_network
// marks every other saved network disabled; left that way they never auto-join
// again (and a save_config makes that permanent). The networks that were
// enabled before the select are enabled again — which does not move the current
// association — while one the user or the image disabled on purpose stays
// disabled. skip is an entry about to be removed (-1 for none).
func wifiReenableNetworks(before []savedNetwork, skip int) {
	if len(before) == 0 {
		// Nothing known about the list before the select (none saved, or
		// the read failed): enabling everything is the safe answer — on a
		// failed read, doing nothing let the save after a join write every
		// other network as disabled.
		_, _ = wifiWPA("enable_network", "all")
		return
	}
	anyDisabled := false
	for _, n := range before {
		if wifiNetworkDisabled(n) {
			anyDisabled = true
			break
		}
	}
	if !anyDisabled {
		// One call instead of one per network: on the handheld each wpa_cli
		// call is a fork.
		_, _ = wifiWPA("enable_network", "all")
		return
	}
	for _, n := range before {
		if n.ID == skip || wifiNetworkDisabled(n) {
			continue
		}
		_, _ = wifiWPA("enable_network", strconv.Itoa(n.ID))
	}
}

// wifiSelectSaved reconnects a saved network without asking for its password
// again. The supplicant already holds the PSK.
func wifiSelectSaved(id int) (wifiJoinResult, error) {
	if winWifiActive() {
		return winWifiSelectSaved(id)
	}
	res := wifiJoinResult{Saved: true}
	if !wifiControlAvailable() {
		return res, errors.New(wifiUnavailableReason())
	}
	// First, so an early failure below cannot leave a Disconnect (Reconnect's
	// own) blocking the keeper: the user asked to join.
	defer wifiUserOpBegin()()
	wifiKeeperUserAction(false)
	nets, err := wifiReadSavedNetworks()
	if err != nil {
		return res, err
	}
	ssid := ""
	for _, n := range nets {
		if n.ID == id {
			ssid = n.SSID
			break
		}
	}
	if ssid == "" {
		return res, fmt.Errorf("network %d is no longer saved", id)
	}
	res.SSID = ssid
	prevSSID := ""
	if before, err := wifiReadStatus(); err == nil && before.Connected {
		prevSSID = before.SSID
	}
	// select_network disables every other saved network; they are enabled
	// again whatever happens, so a reconnect that fails does not leave the
	// handheld unable to fall back to another network it knows.
	defer wifiReenableNetworks(nets, -1)
	if _, err := wifiWPAChecked("select_network", strconv.Itoa(id)); err != nil {
		return res, err
	}
	if _, err := wifiWaitForAssociation(ssid, wifiAssociateTimeout); err != nil {
		return res, err
	}
	if ip, ipErr := wifiObtainAddress(wifiInterface(), prevSSID); ipErr == nil {
		res.IP = ip
	} else {
		res.Warn = "no IP address was assigned; check DHCP on this network"
	}
	return res, nil
}

// wifiDisconnect drops the current association but keeps the saved network.
func wifiDisconnect() error {
	defer wifiRefreshConnectedSSID()
	if winWifiActive() {
		return winWifiDisconnect()
	}
	// The hotspot holds the radio: nothing to disconnect, and tearing it down
	// here would be behind the user's back (Tools → Hotspot turns it off).
	if hotspotHoldsRadio() {
		return errors.New(wifiUnavailableReason())
	}
	// The keeper must not undo a Disconnect the user pressed; the next join
	// lifts this.
	defer wifiUserOpBegin()()
	wifiKeeperUserAction(true)
	_, err := wifiWPAChecked("disconnect")
	return err
}

// wifiReconnect drops the current association and joins the same network again.
// select_network on its own is a no-op while the supplicant still believes it
// is connected, which is exactly the stale-link case a reconnect is for
// (associated but no address after a suspend, or a router that rebooted), so
// the association is dropped first and the saved key does the joining.
func wifiReconnect() (wifiJoinResult, error) {
	defer wifiRefreshConnectedSSID()
	if winWifiActive() {
		return winWifiReconnect()
	}
	if !wifiControlAvailable() {
		return wifiJoinResult{}, errors.New(wifiUnavailableReason())
	}
	defer wifiUserOpBegin()()
	status, err := wifiReadStatus()
	if err != nil {
		return wifiJoinResult{}, err
	}
	if !status.Connected || status.SSID == "" {
		return wifiJoinResult{}, errors.New("not connected to a network")
	}
	saved, err := wifiReadSavedNetworks()
	if err != nil {
		return wifiJoinResult{}, err
	}
	id, ok := wifiSavedID(status.SSID, saved)
	if !ok {
		return wifiJoinResult{}, fmt.Errorf("%s is not saved, so it needs its password again", status.SSID)
	}
	// Not wifiDisconnect: this is no Disconnect for the keeper to respect.
	if _, err := wifiWPAChecked("disconnect"); err != nil {
		return wifiJoinResult{}, err
	}
	// Give the driver a moment to leave the old association; selecting a
	// network while the disconnect is still settling re-associates to the
	// link we just dropped.
	time.Sleep(300 * time.Millisecond)
	return wifiSelectSaved(id)
}

// wifiForget removes a saved network. The caller confirms first; this function
// only refuses when the name is not actually saved.
func wifiForget(ssid string) error {
	defer wifiRefreshConnectedSSID()
	if winWifiActive() {
		if err := winWifiForget(ssid); err != nil {
			return err
		}
		preferredWifiForget(ssid)
		return nil
	}
	if hotspotHoldsRadio() {
		return errors.New(wifiUnavailableReason())
	}
	// The keeper's minute of hands-off starts here too.
	defer wifiUserOpBegin()()
	nets, err := wifiReadSavedNetworks()
	if err != nil {
		return err
	}
	id := -1
	for _, n := range nets {
		if n.SSID == ssid {
			id = n.ID
			break
		}
	}
	if id < 0 {
		return fmt.Errorf("%s is not saved on this device", ssid)
	}
	if _, err := wifiWPAChecked("remove_network", strconv.Itoa(id)); err != nil {
		return err
	}
	if !wifiSaveConfig() {
		return errors.New("the network was removed for this session but the saved list could not be rewritten")
	}
	// Removing the network that is currently associated does not drop the
	// connection by itself; the key is gone, so leaving it up would be a lie.
	if st, err := wifiReadStatus(); err == nil && st.SSID == ssid {
		_, _ = wifiWPA("disconnect")
	}
	preferredWifiForget(ssid)
	return nil
}

// wifiSavedID returns the supplicant id for a saved SSID.
func wifiSavedID(ssid string, saved []savedNetwork) (int, bool) {
	for _, n := range saved {
		if n.SSID == ssid {
			return n.ID, true
		}
	}
	return 0, false
}
