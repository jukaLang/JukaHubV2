package main

// qs_battery_line_test.go — the Quick Settings footer's charging word.

import (
	"strings"
	"testing"
)

func TestQsBatteryWord(t *testing.T) {
	cases := []struct {
		percent  int
		charging bool
		want     string
	}{
		{100, true, "Full"},
		{105, true, "Full"},
		{99, true, "Charging"},
		{100, false, "Charging"},
		{50, true, "Charging"},
	}
	for _, c := range cases {
		if got := qsBatteryWord(c.percent, c.charging); got != c.want {
			t.Errorf("qsBatteryWord(%d, %v) = %q, want %q", c.percent, c.charging, got, c.want)
		}
	}
	line := batteryETALevelLine(100, true, qsBatteryWord(100, true), "On cable", batteryEstimate{}, nil)
	if line != "Battery 100% · Full" {
		t.Fatalf("full line = %q, want Battery 100%% · Full", line)
	}
	chargingLine := batteryETALevelLine(64, true, qsBatteryWord(64, true), "On cable", batteryEstimate{}, nil)
	if !strings.Contains(chargingLine, "Charging") || strings.Contains(chargingLine, "Full") {
		t.Fatalf("charging line = %q, want Charging word", chargingLine)
	}
}
