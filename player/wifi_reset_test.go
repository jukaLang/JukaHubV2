package main

// Tests for the Wi-Fi reset and the stuck-scan retry (wifi_reset.go, wifi.go).
// No test touches a radio: wifiRunner and the tool probe are replaced.

import (
	"testing"
	"time"
)

// TestWiFiJoinStuckScanAbortsAndRetries: a join that ends in SCANNING is not a
// refusal. The scan is ended, the association asked for again, and the second
// wait may succeed.
func TestWiFiJoinStuckScanAbortsAndRetries(t *testing.T) {
	oldTimeout, oldScan := wifiAssociateTimeout, wifiAssociateScanWait
	wifiAssociateTimeout, wifiAssociateScanWait = 300*time.Millisecond, 3*time.Second
	t.Cleanup(func() {
		wifiAssociateTimeout, wifiAssociateScanWait = oldTimeout, oldScan
	})

	cleared := false
	calls := stubWiFi(t, func(stdin, name string, args []string) (string, error) {
		if stdin != "" {
			return "OK\n", nil
		}
		switch wifiStubCommand(args) {
		case "status":
			if cleared {
				return "wpa_state=COMPLETED\nssid=Home\nip_address=192.168.1.9\n", nil
			}
			return "wpa_state=SCANNING\n", nil
		case "abort_scan":
			cleared = true
			return "OK\n", nil
		case "reassociate":
			return "OK\n", nil
		}
		return "OK\n", nil
	})

	st, err := wifiWaitForAssociation("Home", wifiAssociateTimeout)
	if err != nil {
		t.Fatalf("the second wait after the scan was cleared failed: %v", err)
	}
	if !st.Connected || st.SSID != "Home" {
		t.Fatalf("status = %+v, want Home connected", st)
	}
	seen := map[string]bool{}
	for _, c := range *calls {
		seen[wifiStubCommand(c.args)] = true
	}
	if !seen["abort_scan"] || !seen["reassociate"] {
		t.Fatalf("the stuck scan was not cleared: abort_scan=%v reassociate=%v", seen["abort_scan"], seen["reassociate"])
	}
}

// TestWiFiResetStopsTheSupplicantAndWaitsForIt: the reset sends terminate first
// and does not return until the supplicant answers again.
func TestWiFiResetStopsTheSupplicantAndWaitsForIt(t *testing.T) {
	stopped := false
	calls := stubWiFi(t, func(stdin, name string, args []string) (string, error) {
		if stdin != "" {
			return "OK\n", nil
		}
		switch wifiStubCommand(args) {
		case "terminate":
			stopped = true
			return "OK\n", nil
		case "status":
			if stopped {
				return "wpa_state=COMPLETED\nssid=Home\nip_address=192.168.1.9\n", nil
			}
			return "wpa_state=SCANNING\n", nil
		}
		return "OK\n", nil
	})

	if err := wifiResetRadio(); err != nil {
		t.Fatalf("wifiResetRadio: %v", err)
	}
	seen := map[string]bool{}
	for _, c := range *calls {
		seen[wifiStubCommand(c.args)] = true
	}
	if !seen["terminate"] {
		t.Fatal("the supplicant was never asked to stop")
	}
	if !seen["status"] {
		t.Fatal("the reset returned without asking whether the supplicant answers")
	}
}
