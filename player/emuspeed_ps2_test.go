package main

import "testing"

func TestPS2FastestOptions(t *testing.T) {
	want := map[string]string{
		"armsx2_ee_cycle_rate":     "75%",
		"armsx2_ee_cycle_skip":     "mild",
		"armsx2_blending_accuracy": "Minimum",
		"armsx2_hw_download_mode":  "Unsynchronized",
	}
	table := emuSpeedTableFor(ps2CoreName, emuSpeedFastest)
	got := map[string]string{}
	for _, o := range table {
		got[o.Key] = o.Value
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("Fastest %s = %q, want %q", key, got[key], value)
		}
	}
	for _, o := range emuSpeedTableFor(ps2CoreName, emuSpeedFast) {
		if o.Key == "armsx2_blending_accuracy" || o.Key == "armsx2_hw_download_mode" {
			t.Errorf("Fast must not carry the breakage-prone %s", o.Key)
		}
	}
}
