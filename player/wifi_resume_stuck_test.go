package main

import (
	"testing"
	"time"
)

// This is the wake sequence from a Smart Pro report: reconnect and
// reassociate were sent, but the supplicant kept reporting SCANNING for
// minutes. Recovery must be due during the wake window, exactly once.
func TestWiFiResumeStuckScanRecoversOnce(t *testing.T) {
	start := time.Unix(1_700_000_000, 0)
	var scan wifiResumeScanRecovery
	for _, elapsed := range []time.Duration{0, 10 * time.Second, 39 * time.Second} {
		if scan.due(start.Add(elapsed), "SCANNING") {
			t.Fatalf("recovery due after only %s of scanning", elapsed)
		}
	}
	if !scan.due(start.Add(wifiResumeStuckScan), "SCANNING") {
		t.Fatal("a continuously scanning supplicant was not recovered during the wake window")
	}
	for _, elapsed := range []time.Duration{45 * time.Second, time.Minute, 4 * time.Minute} {
		if scan.due(start.Add(elapsed), "SCANNING") {
			t.Fatalf("a second restart was requested after %s", elapsed)
		}
	}
}

func TestWiFiResumeScanRecoveryNeedsOneContinuousSpell(t *testing.T) {
	start := time.Unix(1_700_000_000, 0)
	var scan wifiResumeScanRecovery
	trace := []struct {
		at    time.Duration
		state string
	}{
		{0, "SCANNING"},
		{25 * time.Second, "ASSOCIATING"},
		{26 * time.Second, "SCANNING"},
		{55 * time.Second, "SCANNING"},
		{56 * time.Second, wifiCompleteState},
	}
	for _, step := range trace {
		if scan.due(start.Add(step.at), step.state) {
			t.Fatalf("a progressing join was restarted at %s in state %s", step.at, step.state)
		}
	}
	// A later, separate wake has a fresh budget of one recovery.
	var nextWake wifiResumeScanRecovery
	if nextWake.due(start.Add(time.Hour), "SCANNING") ||
		!nextWake.due(start.Add(time.Hour+wifiResumeStuckScan), "SCANNING") {
		t.Fatal("a new wake did not receive its own recovery window")
	}
}

func TestWiFiResumeRecoveryLeavesOwnedRadioAlone(t *testing.T) {
	base := wifiResumeRecoveryConditions{
		current: true, reconnecting: true, firmwareOn: true,
		radioKnown: true, radioOn: true,
	}
	if !base.safe() {
		t.Fatal("an unjoined radio in a post-wake reconnect could not be recovered")
	}
	cases := []struct {
		name  string
		block func(*wifiResumeRecoveryConditions)
	}{
		{"newer wake", func(c *wifiResumeRecoveryConditions) { c.current = false }},
		{"reconnect window ended", func(c *wifiResumeRecoveryConditions) { c.reconnecting = false }},
		{"back online", func(c *wifiResumeRecoveryConditions) { c.online = true }},
		{"user disconnected", func(c *wifiResumeRecoveryConditions) { c.userOff = true }},
		{"user joining", func(c *wifiResumeRecoveryConditions) { c.userBusy = true }},
		{"hotspot", func(c *wifiResumeRecoveryConditions) { c.hotspot = true }},
		{"firmware Wi-Fi off", func(c *wifiResumeRecoveryConditions) { c.firmwareOn = false }},
		{"default route returned", func(c *wifiResumeRecoveryConditions) { c.routed = true }},
		{"radio state unknown", func(c *wifiResumeRecoveryConditions) { c.radioKnown = false }},
		{"radio off", func(c *wifiResumeRecoveryConditions) { c.radioOn = false }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := base
			tc.block(&c)
			if c.safe() {
				t.Fatal("recovery would terminate a supplicant that another owner may still need")
			}
		})
	}
}
