package main

// emuspeed_more_test.go — the rest of the speed tables checked against their
// own cores' published option files, after the PS2 and PSP passes.
//
//	PS1 (pcsx_rearmed)   frontend/libretro_core_options.h:
//	                     pcsx_rearmed_gpu_thread_rendering ( auto | disabled |
//	                     enabled ), default auto. The level wrote "async" until
//	                     2026-12-01; frontend/libretro.c compares against
//	                     "enabled" and "disabled" only and sends anything else
//	                     to thread_rendering = -1 (Auto), so the GPU thread was
//	                     never turned on. "enabled" is the documented value and
//	                     the one that runs the GPU's commands on a second core.
//	Dreamcast (flycast)  core/libretro/libretro_core_options.h:
//	                     _anisotropic_filtering ( disabled | 2 | 4 | 8 | 16 ),
//	                     default 4. The level wrote "off", which the core does
//	                     not know, so 4x filtering stayed on. "disabled" is the
//	                     documented off.
//	N64 (mupen64plus_next) libretro/libretro_core_options.h:
//	                     -EnableCopyDepthToRDRAM ( Off | Software | FromMem ),
//	                     default Software, described there as "Depth buffer copy
//	                     to RDRAM (Off will trade compatibility for
//	                     Performance)". Off is a per-frame copy removed.
//
// Every value is Fastest-only (Fast promises to change no game's picture), and
// a value that is not the core's own default is someone's choice and stays.

import (
	"strings"
	"testing"
)

// speedDefaultFile is a core options file holding each core's own defaults for
// the keys these tests name.
const speedDefaultFile = `pcsx_rearmed_frameskip_type = "disabled"
pcsx_rearmed_gpu_thread_rendering = "auto"
flycast_auto_skip_frame = "disabled"
flycast_anisotropic_filtering = "4"
mupen64plus-EnableCopyDepthToRDRAM = "Software"
mupen64plus-FrameDuping = "False"
mupen64plus-ThreadedRenderer = "False"
`

// speedEmit runs a level over a file and returns key → value written.
func speedEmit(t *testing.T, core, file, level string) map[string]string {
	t.Helper()
	values, _ := emuSpeedValues(file, emuSpeedTableFor(core, level))
	got := map[string]string{}
	for _, v := range values {
		got[v.Key] = v.Value
	}
	return got
}

// TestPS1FastestEnablesTheGPUThreadWithTheValueTheCoreKnows: "async" was not in
// the core's table and fell to Auto; "enabled" is the documented one.
func TestPS1FastestEnablesTheGPUThreadWithTheValueTheCoreKnows(t *testing.T) {
	got := speedEmit(t, "pcsx_rearmed", speedDefaultFile, emuSpeedFastest)
	if got["pcsx_rearmed_gpu_thread_rendering"] != "enabled" {
		t.Fatalf("Fastest writes pcsx_rearmed_gpu_thread_rendering = %q, want \"enabled\"; all = %v",
			got["pcsx_rearmed_gpu_thread_rendering"], got)
	}
	if got["pcsx_rearmed_frameskip_type"] != "auto" {
		t.Errorf("Fast's frameskip did not reach Fastest: %v", got)
	}
}

// TestDreamcastFastestDisablesAnisotropicFiltering: "off" was not a value the
// core has; "disabled" is.
func TestDreamcastFastestDisablesAnisotropicFiltering(t *testing.T) {
	got := speedEmit(t, "flycast", speedDefaultFile, emuSpeedFastest)
	if got["flycast_anisotropic_filtering"] != "disabled" {
		t.Fatalf("Fastest writes flycast_anisotropic_filtering = %q, want \"disabled\"; all = %v",
			got["flycast_anisotropic_filtering"], got)
	}
	if got["flycast_auto_skip_frame"] != "more" {
		t.Errorf("Fastest's frame skipping did not reach the file: %v", got)
	}
}

// TestN64FastestStopsCopyingDepthToRDRAM: a per-frame GPU→RDRAM depth copy the
// level used to pay for.
func TestN64FastestStopsCopyingDepthToRDRAM(t *testing.T) {
	got := speedEmit(t, "mupen64plus_next", speedDefaultFile, emuSpeedFastest)
	if got["mupen64plus-EnableCopyDepthToRDRAM"] != "Off" {
		t.Fatalf("Fastest writes mupen64plus-EnableCopyDepthToRDRAM = %q, want \"Off\"; all = %v",
			got["mupen64plus-EnableCopyDepthToRDRAM"], got)
	}
	if got["mupen64plus-FrameDuping"] != "True" || got["mupen64plus-ThreadedRenderer"] != "True" {
		t.Errorf("Fast's N64 values no longer reach Fastest: %v", got)
	}
	// The whole trade reaches the text RetroArch reads.
	values, _ := emuSpeedValues(speedDefaultFile, emuSpeedTableFor("mupen64plus_next", emuSpeedFastest))
	text, _ := raScopeApplyText(speedDefaultFile, values)
	if !strings.Contains(text, `mupen64plus-EnableCopyDepthToRDRAM = "Off"`) {
		t.Errorf("the emitted text has no depth-copy trade:\n%s", text)
	}
}

// TestSpeedKeepsAPlayersOwnChoiceInTheOtherCores: none of the three values is a
// default of its core, so each is someone's own setting and stays — while the
// rest of the level still lands.
func TestSpeedKeepsAPlayersOwnChoiceInTheOtherCores(t *testing.T) {
	chosen := strings.NewReplacer(
		`pcsx_rearmed_gpu_thread_rendering = "auto"`, `pcsx_rearmed_gpu_thread_rendering = "disabled"`,
		`flycast_anisotropic_filtering = "4"`, `flycast_anisotropic_filtering = "8"`,
		`mupen64plus-EnableCopyDepthToRDRAM = "Software"`, `mupen64plus-EnableCopyDepthToRDRAM = "FromMem"`,
	).Replace(speedDefaultFile)
	for _, tc := range []struct{ core, key string }{
		{"pcsx_rearmed", "pcsx_rearmed_gpu_thread_rendering"},
		{"flycast", "flycast_anisotropic_filtering"},
		{"mupen64plus_next", "mupen64plus-EnableCopyDepthToRDRAM"},
	} {
		values, kept := emuSpeedValues(chosen, emuSpeedTableFor(tc.core, emuSpeedFastest))
		for _, v := range values {
			if v.Key == tc.key {
				t.Errorf("%s: Fastest wrote %q over the player's own value", tc.core, v.Value)
			}
		}
		found := false
		for _, k := range kept {
			if strings.Contains(k, tc.key) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: the player's own %s was not reported as theirs (kept = %v)", tc.core, tc.key, kept)
		}
		// The rest of the level is not held back by one kept key.
		if len(values) == 0 {
			t.Errorf("%s: Fastest wrote nothing at all beside one kept key", tc.core)
		}
	}
}

// TestFastWritesNoneOfTheseTrades: Fast promises to change no game's picture.
func TestFastWritesNoneOfTheseTrades(t *testing.T) {
	for _, tc := range []struct{ core, key string }{
		{"pcsx_rearmed", "pcsx_rearmed_gpu_thread_rendering"},
		{"flycast", "flycast_anisotropic_filtering"},
		{"mupen64plus_next", "mupen64plus-EnableCopyDepthToRDRAM"},
	} {
		for _, o := range emuSpeedTableFor(tc.core, emuSpeedFast) {
			if o.Key == tc.key {
				t.Errorf("%s: Fast carries the Fastest-only trade %s", tc.core, tc.key)
			}
		}
		if got := speedEmit(t, tc.core, speedDefaultFile, emuSpeedOwn); len(got) != 0 {
			t.Errorf("%s: \"Emulators' own\" wrote %v", tc.core, got)
		}
	}
}
