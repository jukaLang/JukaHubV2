package main

// wifi_resume.go — helping the handheld's radio back after a wake.
//
// The stock TrimUI firmware turns Wi-Fi off for a sleep (firmware 1.0.4: "Turn
// off Wi-Fi when suspend") and brings it back on the way up. On the TG5040
// family that means wpa_supplicant is stopped and started again and wlan0 goes
// down and up — which drops the default route even though the address stays.
// Usually the supplicant joins again by itself within a few seconds. When it is
// slow, this watcher nudges it without interrupting a join the firmware is
// already making:
//
//   - 2 s after the wake, if the supplicant is not COMPLETED: RECONNECT. The
//     supplicant only acts on it when it was told to disconnect; for one that
//     is already scanning or joining it changes nothing.
//   - 10 s after the wake, if it is still idle (DISCONNECTED, INACTIVE,
//     SCANNING): REASSOCIATE, a fresh scan-and-join. Never in the middle of a
//     handshake.
//   - If it stays in SCANNING for 40 s despite those nudges, restart that one
//     unjoined supplicant once. This is only for a wake that began online, with
//     the radio still on, saved networks, no route and no user Wi-Fi operation.
//     The firmware sometimes leaves its supplicant scanning for minutes, then
//     drops it; waiting for the keeper's scan back-off delayed this device's
//     return by nine minutes. A completed link is never restarted.
//   - If it is still not connected after those gentle nudges — 12 s when the
//     supplicant is idle or scanning, 22 s while a handshake is still running —
//     the watcher does what the Wi-Fi page's Reset does, once for this wake:
//     stops the supplicant, takes the link down and up, starts it again and
//     joins the preferred saved network in range (wifiResetAndRejoin). It needs
//     saved networks and the same ownership checks as the stuck-scan restart.
//     A completed link is never reset; if the reset fails, the keeper
//     (wifi_keeper.go) tries it once more after this watcher ends.
//   - 3 s after COMPLETED with no IPv4 address or no default route on the
//     interface: the DHCP client is asked again — SIGUSR1 to a udhcpc already
//     serving the interface (busybox's "renew now"), else the one-shot client a
//     join runs (wifiRunDHCP).
//
// A supplicant that is not running at all is reported, not started: the
// firmware starts its own on the way up, and two on one radio fight over it.
// The Wi-Fi page can still start one, as it always could (ensureWifiBackend),
// and the keeper (wifi_keeper.go) does once this watcher is done and none came.
//
// Status is read over the supplicant's control socket where there is one (no
// fork per second), once a second for the minute after a wake and only until
// the internet answers. The supplicant's ATTACH events are not used: the
// firmware stops and restarts the supplicant around every sleep, so a monitor
// socket would die with it each time, and the minute after a wake is exactly
// when polling costs nothing that matters.
//
// It runs on the TrimUI only. On Windows (and a Linux desktop with a network
// manager of its own) the operating system reconnects, and JukaHub only probes
// fast (netmon.go).

import (
	"path"
	"strings"
	"sync"
	"time"
)

const (
	wifiResumePoll        = time.Second
	wifiResumeReconnectAt = 2 * time.Second
	wifiResumeReassocAt   = 10 * time.Second
	// wifiResumeResetIdle is when the wake watcher gives an unjoined, idle or
	// scanning supplicant the same full reset the Wi-Fi page's Reset button
	// does; wifiResumeResetBusy waits longer while a handshake is still running.
	wifiResumeResetIdle = 12 * time.Second
	wifiResumeResetBusy = 22 * time.Second
	wifiResumeDHCPAfter = 5 * time.Second
	wifiResumeMissingAt = 20 * time.Second
	wifiResumeStuckScan = 40 * time.Second
	wifiResumeStopWait  = 2 * time.Second
	// wifiResumeBootQuiet is how long after JukaHub starts a "wake" never
	// touches the radio: a stall while the device boots reads like a short
	// sleep, and the supplicant is still on its first scan then.
	wifiResumeBootQuiet = 30 * time.Second
	// wifiStateDisabled is the supplicant's word for an interface that is down.
	wifiStateDisabled = "INTERFACE_DISABLED"
)

// wifiResume is the watcher of the latest wake. gen tells a watcher a newer
// wake has started its own; actions is what it did, for the "back online" log
// line (netmon.go).
var wifiResume struct {
	mu      sync.Mutex
	gen     uint64
	ran     bool
	actions []string
}

// wifiResumeKicks reports whether the radio is JukaHub's to nudge: a TrimUI
// whose Wi-Fi the firmware drives through wpa_supplicant.
func wifiResumeKicks() bool {
	return !winWifiActive() && IsTrimuiDevice() && startupElapsed() >= wifiResumeBootQuiet
}

// wifiResumeAfterWake starts the watcher for a sleep (wake_resume.go). A
// process that was only stopped keeps its radio, so it never calls this; if it
// did, a supplicant that is merely slow to answer while the app is starved
// would be reported as "the firmware has not started it again".
func wifiResumeAfterWake() {
	// The supplicant may be a new process with a new socket, and the cached
	// answers are from before the sleep, or from a read while it was gone.
	resetWiFiInterfaceCache()
	// A failure noted for the previous wake is over: a new wake starts over.
	wifiKeeperResetWanted.Store(false)
	// The hotspot holds the radio: there is no station link to bring back,
	// and its own monitor notices an access point the sleep took down.
	kicks := wifiResumeKicks() && !hotspotHoldsRadio()
	wifiResume.mu.Lock()
	wifiResume.gen++
	gen := wifiResume.gen
	wifiResume.ran = kicks
	wifiResume.actions = nil
	wifiResume.mu.Unlock()
	if kicks {
		// Counted here, not in the goroutine, so the keeper cannot slip in
		// between the wake and the watcher's first line.
		wifiResumeRunning.Add(1)
		go wifiResumeWatch(gen)
	}
	// The keeper (wifi_keeper.go) starts over with a fresh back-off; it waits
	// while this watcher runs and covers what the watcher does not: a device
	// that was offline before it slept (no wake window), and everything after
	// the window's minute.
	wifiKeeperKick()
}

// wifiResumeCurrent reports whether gen is still the latest wake.
func wifiResumeCurrent(gen uint64) bool {
	wifiResume.mu.Lock()
	defer wifiResume.mu.Unlock()
	return wifiResume.gen == gen
}

// wifiResumeNote records what the watcher of wake gen did.
func wifiResumeNote(gen uint64, action string) {
	if action == "" {
		return
	}
	wifiResume.mu.Lock()
	if wifiResume.gen == gen {
		wifiResume.actions = append(wifiResume.actions, action)
	}
	wifiResume.mu.Unlock()
}

// wifiResumeSummary is the bracketed part of the log line after a wake: what
// was done to the radio, "no kick needed" when it came back by itself, or
// "probe only" where JukaHub does not touch the radio.
func wifiResumeSummary() string {
	wifiResume.mu.Lock()
	defer wifiResume.mu.Unlock()
	switch {
	case len(wifiResume.actions) > 0:
		return strings.Join(wifiResume.actions, ", ")
	case wifiResume.ran:
		return "no kick needed"
	}
	return "probe only"
}

// wifiResumeScanRecovery counts one continuous spell of SCANNING. A short
// transition into a join or an unavailable supplicant starts its clock over;
// once due, it can ask for at most one restart in this wake. The watcher only
// constructs this state after a real suspend of an online handheld.
type wifiResumeScanRecovery struct {
	since     time.Time
	attempted bool
}

func (r *wifiResumeScanRecovery) due(now time.Time, state string) bool {
	if state != "SCANNING" {
		r.since = time.Time{}
		return false
	}
	if r.since.IsZero() {
		r.since = now
	}
	if r.attempted || now.Sub(r.since) < wifiResumeStuckScan {
		return false
	}
	r.attempted = true
	return true
}

// wifiResumeResetDue reports whether an unjoined radio has had the wake
// watcher's gentle nudges and is now due for the same full reset the Wi-Fi
// page's Reset does: 12 s when idle or scanning, 22 s while a handshake is
// still running. A completed or disabled interface is never reset. Pure.
func wifiResumeResetDue(elapsed time.Duration, state string) bool {
	if state == wifiCompleteState || state == wifiStateDisabled {
		return false
	}
	if wifiResumeIdle(state) {
		return elapsed >= wifiResumeResetIdle
	}
	return elapsed >= wifiResumeResetBusy
}

// wifiResumeWatch follows the supplicant for the minute after a wake and
// nudges it when it is slow (see the top of the file). It stops as soon as the
// internet answers (the wake window closes) or a newer wake takes over.
func wifiResumeWatch(gen uint64) {
	defer wifiResumeRunning.Add(-1)
	defer func() {
		if r := recover(); r != nil {
			logWarn("wifi", "wake watcher stopped: %v", r)
		}
	}()
	start := time.Now()
	ticker := time.NewTicker(wifiResumePoll)
	defer ticker.Stop()
	var (
		completedAt, lastReset                                 time.Time
		lastState                                              string
		reconnected, reassociated, renewed, told, radioChecked bool
		resetTried                                             bool
		scanRecovery                                           wifiResumeScanRecovery
	)
	for range ticker.C {
		elapsed := time.Since(start)
		if !wifiResumeCurrent(gen) || !netReconnecting() || elapsed >= netWakeWindowLen {
			return
		}
		st, iface, ok := wifiResumeStatus()
		if !ok {
			completedAt, lastState = time.Time{}, ""
			scanRecovery.due(time.Now(), "")
			if !told && elapsed >= wifiResumeMissingAt {
				told = true
				if iface == "" {
					logWarn("wifi", "no Wi-Fi interface %.0f s after the wake — the firmware has not brought the driver back", elapsed.Seconds())
					wifiResumeNote(gen, "no interface")
				} else {
					logWarn("wifi", "wpa_supplicant is not answering on %s %.0f s after the wake — the firmware has not started it again", iface, elapsed.Seconds())
					wifiResumeNote(gen, "supplicant not running")
				}
			}
			// It comes back with a new socket: look for it afresh now and
			// then, not once a second.
			if time.Since(lastReset) >= 3*time.Second {
				lastReset = time.Now()
				resetWiFiInterfaceCache()
			}
			continue
		}
		if st.State != lastState {
			logDebug("wifi", "after wake: %s at %.1f s", st.State, elapsed.Seconds())
			lastState = st.State
		}
		if scanRecovery.due(time.Now(), st.State) {
			wifiResumeRecoverStuckScan(gen, iface)
		}
		if st.State == wifiCompleteState {
			if completedAt.IsZero() {
				completedAt = time.Now()
				// Joined: the internet is probably one DHCP answer away, so the
				// probe looks now rather than at its next turn.
				netNudge()
			}
			if !renewed && time.Since(completedAt) >= wifiResumeDHCPAfter && !wifiIfaceRouted(iface) {
				renewed = true
				result := wifiRenewLease(iface)
				if result == "DHCP failed" {
					logWarn("wifi", "after wake: %s on %s", result, iface)
				} else {
					logInfo("wifi", "after wake: %s on %s", result, iface)
				}
				wifiResumeNote(gen, result)
				netNudge()
			}
			continue
		}
		completedAt = time.Time{}
		if st.State == wifiStateDisabled {
			// The interface is down: the firmware's to bring up, or Wi-Fi
			// was switched off.
			continue
		}
		if !radioChecked {
			radioChecked = true
			if on, known := wifiRadioState(); known && !on {
				logInfo("wifi", "after wake: the radio is switched off — leaving it alone")
				return
			}
		}
		if wifiKeeperUserOff.Load() {
			// The user pressed Disconnect before the sleep: a wake does not
			// undo it (the keeper waits for the same flag).
			continue
		}
		if !reconnected && elapsed >= wifiResumeReconnectAt {
			reconnected = true
			if wifiResumeCommand("reconnect") {
				wifiResumeNote(gen, "reconnect sent")
			}
		}
		if !reassociated && elapsed >= wifiResumeReassocAt && wifiResumeIdle(st.State) {
			reassociated = true
			if wifiResumeCommand("reassociate") {
				wifiResumeNote(gen, "reassociate sent")
			}
		}
		if !resetTried && wifiResumeResetDue(elapsed, st.State) {
			resetTried = true
			wifiResumeAutoReset(gen, iface)
		}
	}
}

// wifiResumeRecoveryConditions holds the safety decision separately from the
// live radio probes, so a slow scan can never reset a working or user-owned
// connection merely because its elapsed time was long enough.
type wifiResumeRecoveryConditions struct {
	current, reconnecting, online bool
	userOff, userBusy, hotspot    bool
	firmwareOn, routed            bool
	radioKnown, radioOn           bool
}

func (c wifiResumeRecoveryConditions) safe() bool {
	return c.current && c.reconnecting && !c.online && !c.userOff && !c.userBusy &&
		!c.hotspot && c.firmwareOn && !c.routed && c.radioKnown && c.radioOn
}

// wifiResumeMayRecover checks that this is still the same wake, that the radio
// is wanted, and that neither a user operation nor a working route owns it now.
// The caller checks again immediately before changing the supplicant.
func wifiResumeMayRecover(gen uint64, iface string) bool {
	on, known := wifiRadioState()
	return (wifiResumeRecoveryConditions{
		current:      wifiResumeCurrent(gen),
		reconnecting: netReconnecting(),
		online:       IsOnline(),
		userOff:      wifiKeeperUserOff.Load(),
		userBusy:     wifiUserOps.Load() > 0 || wifiKeeperHandsOffNow() || wifiJoinInProgress(),
		hotspot:      hotspotHoldsRadio(),
		firmwareOn:   wifiKeeperFirmwareAllows(),
		routed:       wifiIfaceRouted(iface),
		radioKnown:   known,
		radioOn:      on,
	}).safe()
}

// wifiResumeAutoReset does the Wi-Fi page's Reset automatically when the wake
// watcher's gentle nudges have not joined a saved network after a few seconds.
// Reading the saved list and the status can each wait for a slow supplicant,
// so the ownership checks and the state are read again before the reset. It
// leaves a radio that joined, a user's own operation, the hotspot, and a card
// without saved networks alone. The watcher calls it at most once per wake.
func wifiResumeAutoReset(gen uint64, iface string) {
	if !wifiResumeMayRecover(gen, iface) {
		return
	}
	state, ready := wifiResetReady(iface)
	if !ready {
		return
	}
	if !wifiResumeMayRecover(gen, iface) {
		return
	}
	logWarn("wifi", "after wake: %s did not join (%s); resetting the Wi-Fi stack and joining a saved network", iface, state)
	res, joined, err := wifiResetAndRejoin()
	switch {
	case err != nil:
		logWarn("wifi", "after wake: automatic Wi-Fi reset failed: %s", firstLine(err.Error()))
		wifiResumeNote(gen, "auto reset failed")
		wifiKeeperResetWanted.Store(true)
	case joined:
		logInfo("wifi", "after wake: automatic Wi-Fi reset joined %q", res.SSID)
		wifiResumeNote(gen, "auto reset + joined")
	default:
		logInfo("wifi", "after wake: automatic Wi-Fi reset found no saved network in range")
		wifiResumeNote(gen, "auto reset (no saved network in range)")
	}
	netNudge()
}

// wifiResumeRecoverStuckScan resets a supplicant that still says SCANNING after
// the wake's gentle reconnect/reassociate. The final status and every ownership
// check are repeated under wifiOpMu: a Wi-Fi page operation that starts at the
// same instant wins, and a network that joined meanwhile is left alone. The
// process is asked to exit through its own control socket, never killed, and a
// replacement is started only after it is gone. The scan tracker calls this at
// most once per wake.
func wifiResumeRecoverStuckScan(gen uint64, iface string) {
	wifiOpMu.Lock()
	defer wifiOpMu.Unlock()
	if !wifiResumeMayRecover(gen, iface) {
		return
	}
	if wifiSupplicantConfigPath() == "" || !wifiToolExists("wpa_supplicant") {
		return
	}
	st, serving, ok := wifiResumeStatus()
	if !ok || serving != iface || st.State != "SCANNING" {
		return
	}
	if saved, err := wifiReadSavedNetworks(); err != nil || len(saved) == 0 {
		return
	}
	if supplicantPIDFor(iface) == 0 {
		// A process we cannot identify must not be replaced by a second one.
		logWarn("wifi", "after wake: %s stayed scanning, but its supplicant process could not be identified", iface)
		return
	}
	// STATUS and the saved-list read can each wait for a slow supplicant.
	// A newer wake, a radio switch or a join during them must win.
	if !wifiResumeMayRecover(gen, iface) {
		return
	}
	st, serving, ok = wifiResumeStatus()
	if !ok || serving != iface || st.State != "SCANNING" {
		return
	}
	logWarn("wifi", "after wake: %s stayed scanning for %s; restarting its unjoined supplicant once", iface, wifiResumeStuckScan)
	if _, err := wifiWPAChecked("terminate"); err != nil {
		logWarn("wifi", "after wake: the scanning supplicant would not stop: %v", err)
		wifiResumeNote(gen, "stuck scan restart refused")
		return
	}
	deadline := time.Now().Add(wifiResumeStopWait)
	for supplicantPIDFor(iface) != 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if supplicantPIDFor(iface) != 0 {
		logWarn("wifi", "after wake: the scanning supplicant did not exit; leaving it alone")
		wifiResumeNote(gen, "stuck scan restart refused")
		return
	}
	resetWiFiInterfaceCache()
	ensureWifiBackendRetry(true)
	if wifiSupplicantAnswers() {
		logInfo("wifi", "after wake: the supplicant answers again on %s", iface)
		wifiResumeNote(gen, "stuck scan reset")
	} else {
		logWarn("wifi", "after wake: the supplicant has not answered after the restart on %s", iface)
		wifiResumeNote(gen, "stuck scan restart incomplete")
	}
	netNudge()
}

// wifiResumeStatus reads the supplicant's state: over its control socket when
// the socket is where discovery found it (no fork), else through wpa_cli when
// the socket's directory is unknown — the CLI may know a path the guesses do
// not. A socket that is missing from a known directory means the supplicant is
// not running, and no CLI is forked to be told so.
func wifiResumeStatus() (wifiStatus, string, bool) {
	iface := wifiInterface()
	if iface == "" {
		return wifiStatus{}, "", false
	}
	dir := wifiCtrlDirCached(iface)
	if dir != "" {
		if !wpaCtrlSocketExists(dir, iface) {
			return wifiStatus{}, iface, false
		}
		out, err := wpaCtrlRequest(wpaCtrlSocketPath(dir, iface), "STATUS", wifiProbeTimeout)
		if st := parseWPAStatus(out); err == nil && st.State != "" {
			return st, iface, true
		}
		return wifiStatus{}, iface, false
	}
	if !wifiToolExists("wpa_cli") {
		return wifiStatus{}, iface, false
	}
	out, err := wifiWPA("status")
	if st := parseWPAStatus(out); err == nil && !wifiCommandFailed(out) && st.State != "" {
		return st, iface, true
	}
	return wifiStatus{}, iface, false
}

// wifiResumeCommand sends one command (wifiWPA picks wpa_cli or the socket) and
// reports whether the supplicant took it.
func wifiResumeCommand(cmd string) bool {
	out, err := wifiWPA(cmd)
	if err != nil || wifiCommandFailed(out) {
		reason := firstLine(strings.TrimSpace(out))
		if reason == "" && err != nil {
			reason = err.Error()
		}
		logDebug("wifi", "after wake: %s not taken: %s", cmd, reason)
		return false
	}
	logInfo("wifi", "after wake: %s sent", cmd)
	return true
}

// wifiResumeIdle reports whether a supplicant state is one where nothing is
// being joined, so a REASSOCIATE interrupts nothing. Pure.
func wifiResumeIdle(state string) bool {
	switch state {
	case "DISCONNECTED", "INACTIVE", "SCANNING":
		return true
	}
	return false
}

// procRouteHasDefault reports whether the kernel's IPv4 route table, as
// /proc/net/route prints it, has a default route through iface. The table is
// tab-separated under a header: Iface, Destination, Gateway, Flags, RefCnt,
// Use, Metric, Mask, … with addresses in hex; a default route has destination
// and mask 00000000. Pure.
func procRouteHasDefault(table, iface string) bool {
	for i, line := range strings.Split(table, "\n") {
		if i == 0 {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 8 {
			continue
		}
		if f[0] == iface && f[1] == "00000000" && f[7] == "00000000" {
			return true
		}
	}
	return false
}

// supplicantServes reports whether a process command line (argv, from
// /proc/<pid>/cmdline) is wpa_supplicant for iface: "-i wlan0", "-iwlan0" or
// "--interface=wlan0" anywhere in it. Pure.
func supplicantServes(argv []string, iface string) bool {
	if len(argv) == 0 || iface == "" || path.Base(argv[0]) != "wpa_supplicant" {
		return false
	}
	args := argv[1:]
	for i, a := range args {
		switch a {
		case "-i", "--interface":
			if i+1 < len(args) && args[i+1] == iface {
				return true
			}
		case "-i" + iface, "--interface=" + iface:
			return true
		}
	}
	return false
}

// udhcpcServes reports whether a process command line (argv, from
// /proc/<pid>/cmdline) is busybox's udhcpc for iface: "udhcpc -i wlan0 …",
// "busybox udhcpc -iwlan0 …" or "--interface=wlan0". Pure.
func udhcpcServes(argv []string, iface string) bool {
	if len(argv) == 0 || iface == "" {
		return false
	}
	args := argv[1:]
	switch path.Base(argv[0]) {
	case "udhcpc":
	case "busybox":
		if len(args) == 0 || path.Base(args[0]) != "udhcpc" {
			return false
		}
		args = args[1:]
	default:
		return false
	}
	for i, a := range args {
		switch a {
		case "-i", "--interface":
			if i+1 < len(args) && args[i+1] == iface {
				return true
			}
		case "-i" + iface, "--interface=" + iface:
			return true
		}
	}
	return false
}
