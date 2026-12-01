package main

import "testing"

func TestPS2FastestOptions(t *testing.T) {
	want := map[string]string{
		"armsx2_mipmapping":          "disabled",
		"armsx2_texture_filtering":   "Nearest",
		"armsx2_trilinear_filtering": "Off",
		"armsx2_dithering":           "Off",
		"armsx2_blending_accuracy":   "Minimum",
		"armsx2_hw_download_mode":    "Disabled",
		"armsx2_deinterlacing":       "Off",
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
	// PCSX2 prints "Cycle rate/skip is not at default, this may crash or make
	// games run too slow" whenever either hack is on; Fastest keeps the
	// emulated CPU at its own timing so that notice never appears.
	for _, o := range table {
		if o.Key == "armsx2_ee_cycle_rate" || o.Key == "armsx2_ee_cycle_skip" {
			t.Errorf("Fastest must not set %s: the core warns about it and a game can set it in Core Options", o.Key)
		}
	}
	for _, o := range emuSpeedTableFor(ps2CoreName, emuSpeedFast) {
		if o.Key == "armsx2_blending_accuracy" || o.Key == "armsx2_hw_download_mode" ||
			o.Key == "armsx2_mipmapping" || o.Key == "armsx2_texture_filtering" || o.Key == "armsx2_trilinear_filtering" ||
			o.Key == "armsx2_dithering" || o.Key == "armsx2_deinterlacing" {
			t.Errorf("Fast must not carry the picture trade %s", o.Key)
		}
	}
}
