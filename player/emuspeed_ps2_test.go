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
		// The threads and the patches: the VUs on cores of their own, a
		// supported game patched progressive, the software renderer on four
		// workers.
		"armsx2_mtvu":                   "enabled",
		"armsx2_instant_vu1":            "enabled",
		"armsx2_no_interlacing_patches": "enabled",
		"armsx2_sw_threads":             "4",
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

// TestPS2FastThreadsTheVU1Alone: MTVU changes no picture, so Fast carries it;
// Instant VU1, the progressive patches and the software renderer's workers do
// change how a game draws or times, so they are Fastest's alone.
func TestPS2FastThreadsTheVU1Alone(t *testing.T) {
	fast := map[string]string{}
	for _, o := range emuSpeedTableFor(ps2CoreName, emuSpeedFast) {
		fast[o.Key] = o.Value
	}
	if fast["armsx2_mtvu"] != "enabled" {
		t.Errorf("Fast writes armsx2_mtvu = %q, want enabled: VU1 on a thread of its own changes no pixel", fast["armsx2_mtvu"])
	}
	for _, key := range []string{"armsx2_instant_vu1", "armsx2_no_interlacing_patches", "armsx2_sw_threads"} {
		if value, ok := fast[key]; ok {
			t.Errorf("Fast carries the Fastest trade %s = %q", key, value)
		}
	}
	// The VU switches are the app's to write whatever the file holds: a card
	// where one was turned off is the reason they are written at all.
	for _, level := range []string{emuSpeedFast, emuSpeedFastest} {
		found := false
		for _, o := range emuSpeedTableFor(ps2CoreName, level) {
			if o.Key == "armsx2_mtvu" {
				found = o.Always
			}
		}
		if !found {
			t.Errorf("%s does not write MTVU as a setting the file cannot override", level)
		}
	}
}
