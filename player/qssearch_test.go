package main

import (
	"strings"
	"testing"
)

func TestQsRowLabelsAndKeys(t *testing.T) {
	old := qs
	defer func() { qs = old }()
	qs = qsState{
		toggles: []qsToggle{{Label: "Wi-Fi", Icon: "[W]", Action: qsActionWifi}, {Label: "Night mode", Icon: "[N]", Action: qsActionNightMode}},
		sliders: []qsSlider{{Label: "Volume", Icon: "[V]", Action: "volume"}},
		links:   []qsLink{{Label: "Power", Icon: "[O]", Action: qsLinkPower}},
		cycles:  []qsCycle{{Label: "Lock screen", Icon: "[T]"}},
	}
	labels := qsRowLabels()
	want := []string{"Wi-Fi", "Night mode", "Volume", "Power", "Lock screen"}
	for _, w := range want {
		found := false
		for _, l := range labels {
			if l == w {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("no label %q in %v", w, labels)
		}
	}
	keys := qsQuickSettingsKeys()
	for _, want2 := range []string{"quick settings brightness volume toggles airplane", "Wi-Fi", "Night mode", "Volume", "Power", "Lock screen"} {
		if !strings.Contains(keys, want2) {
			t.Errorf("keys %q missing %q", keys, want2)
		}
	}
}
