package main

// wifi_reset.go — "Reset" on the Wi-Fi page: the last step for a radio that
// will not join a saved network in range, or that answers "the radio kept
// scanning" again and again.
//
// A join goes wrong in two places this can fix: the supplicant holds the radio
// in a scan it never finishes, and the driver firmware keeps an association
// state the supplicant cannot clear. The reset stops the supplicant, takes the
// link down and up (the ioctl ifconfig uses, which makes the driver re-run its
// own start-up), starts the supplicant again and joins the strongest saved
// network in range.
//
// The driver module itself is not unloaded: a module that does not load back
// would leave the radio dead until the next boot, and the link reset recovers
// a stuck firmware on this hardware without that risk.

import (
	"errors"
	"fmt"
	"time"
)

const (
	// wifiResetLinkDownWait is how long the link stays down, so the driver
	// notices it and drops the old association state.
	wifiResetLinkDownWait = 500 * time.Millisecond
	// wifiResetLinkUpWait is how long the radio gets to re-initialise before
	// the supplicant is asked to join.
	wifiResetLinkUpWait = 900 * time.Millisecond
	// wifiResetAnswerWait is how long a restarted supplicant has to answer.
	wifiResetAnswerWait = 6 * time.Second
	// wifiResetScanWait is the pause before the one fresh-scan retry: the
	// supplicant can answer STATUS before its driver is ready to scan.
	wifiResetScanWait = 1500 * time.Millisecond
)

// wifiResetRadio restarts the Wi-Fi stack: the supplicant and the link. It runs
// on the work goroutine, never on the render thread.
func wifiResetRadio() error {
	if winWifiActive() {
		return errors.New("Reset is for the handheld's radio; Windows manages its own Wi-Fi")
	}
	iface := wifiInterface()
	if iface == "" {
		return errors.New(wifiUnavailableReason())
	}
	// A page operation: the keeper stands aside for its minute, so it cannot
	// start a join while the radio is down.
	defer wifiUserOpBegin()()
	logInfo("wifi", "reset: restarting the Wi-Fi stack on %s", iface)
	_, _ = wifiWPA("terminate")
	if err := powerSleepStopSupplicant(iface); err != nil {
		logWarn("wifi", "reset: could not stop the supplicant: %v", err)
	}
	if err := powerSleepWiFiSetLink(iface, false); err != nil {
		// Not fatal: the supplicant restart alone clears most stuck states,
		// and a link that never went down is still usable.
		logWarn("wifi", "reset: link down failed: %v", err)
	}
	time.Sleep(wifiResetLinkDownWait)
	if err := powerSleepWiFiSetLink(iface, true); err != nil {
		logWarn("wifi", "reset: link up failed: %v", err)
	}
	time.Sleep(wifiResetLinkUpWait)
	resetWiFiInterfaceCache()
	resetSupplicantStart(iface)
	ensureWifiBackendRetry(true)
	for end := time.Now().Add(wifiResetAnswerWait); ; {
		if wifiSupplicantAnswers() {
			logInfo("wifi", "reset: the Wi-Fi service answers again")
			return nil
		}
		if time.Now().After(end) {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	err := errors.New("the Wi-Fi service did not answer again after the reset — restart the handheld")
	recordWiFiError("reset", err)
	return err
}

// wifiResetReady reports whether a reset has what it needs and a state it can
// help: a supplicant to restart, saved networks to join, an answering
// supplicant for iface, and a state that is neither joined nor disabled. It
// reads the saved list and status, so the caller repeats its ownership guards
// afterwards. state is the supplicant state it saw.
func wifiResetReady(iface string) (state string, ok bool) {
	if wifiSupplicantConfigPath() == "" || !wifiToolExists("wpa_supplicant") {
		return "", false
	}
	saved, err := wifiReadSavedNetworks()
	if err != nil || len(saved) == 0 {
		return "", false
	}
	st, serving, ok := wifiResumeStatus()
	if !ok || serving != iface || st.State == wifiCompleteState || st.State == wifiStateDisabled {
		return "", false
	}
	return st.State, true
}

// wifiResetAndRejoin resets the radio and joins the preferred saved network in
// range (the strongest when none is preferred). joined is false when the radio
// is fine but nothing saved is in range.
func wifiResetAndRejoin() (res wifiJoinResult, joined bool, err error) {
	if err := wifiResetRadio(); err != nil {
		return wifiJoinResult{}, false, err
	}
	saved, err := wifiReadSavedNetworks()
	if err != nil {
		return wifiJoinResult{}, false, fmt.Errorf("could not list the saved networks after the reset: %w", err)
	}
	if len(saved) == 0 {
		return wifiJoinResult{}, false, nil
	}
	// The scan list from before the reset is about a radio that no longer
	// exists: ask for a fresh one before picking. A refused scan is retried
	// once after a short wait, then the results table is used if it has a list.
	scanned, scanErr := wifiScanNetworks()
	if scanErr != nil {
		time.Sleep(wifiResetScanWait)
		scanned, scanErr = wifiScanNetworks()
	}
	if scanErr != nil {
		if last, readErr := wifiReadScanResults(); readErr == nil && len(last) > 0 {
			scanned, scanErr = last, nil
		}
	}
	if scanErr != nil {
		return wifiJoinResult{}, false, scanErr
	}
	pick, found, _ := wifiKeeperPick(saved, scanned, nil, preferredWifiOrder())
	if !found {
		return wifiJoinResult{}, false, nil
	}
	id, ok := wifiSavedID(pick.SSID, saved)
	if !ok {
		return wifiJoinResult{}, false, nil
	}
	res, err = wifiSelectSaved(id)
	return res, true, err
}
