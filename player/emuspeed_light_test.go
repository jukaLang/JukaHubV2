package main

// emuspeed_light_test.go — the light cores the audit had never examined
// (2026-12-01, "improve all emulators"). Every claim below is the core's own
// source, and every key is one that source registers.
//
//	Gambatte        libretro/gambatte-libretro,
//	                libgambatte/libretro/libretro_core_options.h:
//	                "gambatte_audio_resampler" (Audio Resampler) values
//	                sinc|cc, default "sinc" ("'Sinc' produces the highest
//	                quality. 'Cosine' improves performance on low-end
//	                hardware."), and "gambatte_gbc_color_correction_mode"
//	                values accurate|fast, default "accurate" ("'Fast' merely
//	                darkens colors and reduces saturation, and may be used on
//	                low-end hardware if the 'Accurate' method is too slow.").
//	SameBoy         libretro/SameBoy, libretro/libretro.c, vars_single[]:
//	                { "sameboy_color_correction_mode", "Color correction;
//	                  emulate hardware|preserve brightness|reduce contrast|
//	                  off|correct curves" } and
//	                { "sameboy_high_pass_filter_mode", "High-pass filter;
//	                  accurate|remove dc offset|off" } — first value is the
//	                default, so "emulate hardware" and "accurate" ship on.
//	VBA Next        libretro/vba-next, libretro/libretro_core_options.h:
//	                "vbanext_frameskip" under #ifdef USE_FRAME_SKIP, values
//	                0|1/3|1/2|1|2|3|4, default "0" (off).
//	Beetle Saturn   libretro/beetle-saturn-libretro, libretro_core_options.h:
//	                "beetle_saturn_sh2_interleave" exact|4|8|16, default
//	                "exact"; the core's own text: "measured gain about 15% on
//	                Daytona USA and Virtua Fighter 2", "8 cycles, recommended",
//	                "Use Exact if a game hangs, desyncs, has audio problems or
//	                renders incorrectly in a Fast mode."
//	Kronos          libretro/yabause, branch kronos,
//	                yabause/src/libretro/libretro_core_options.h:
//	                "kronos_skipframe" 0|1|2|3|4|5, default "0"; every other
//	                default there is already the cheap one ("original"
//	                resolution, video filter "0", mesh and banding disabled).
//	Stella, ProSystem, vecx, Mednafen Lynx — cheap defaults already, checked in
//	their own libretro_core_options.h: stella2014_color_depth 16bit,
//	prosystem_color_depth 16bit, both with low_pass_filter disabled and
//	mix_frames disabled; vecx_use_hw Software (the software renderer) with
//	vecx_res_multi 1 and vecx_bloom_brightness 0; lynx_pix_format 16 with
//	lynx_force_60hz disabled.

import (
	"strings"
	"testing"
)

const lightFile = `gambatte_audio_resampler = "sinc"
gambatte_gbc_color_correction_mode = "accurate"
sameboy_color_correction_mode = "emulate hardware"
sameboy_high_pass_filter_mode = "accurate"
vbanext_frameskip = "0"
beetle_saturn_sh2_interleave = "exact"
kronos_skipframe = "0"
kronos_resolution_mode = "original"
`

// TestGambatteFastestSwapsBothExpensivePaths: Cosine resampling and Fast colour
// correction, the two values the core itself calls the low-end ones.
func TestGambatteFastestSwapsBothExpensivePaths(t *testing.T) {
	got := speedEmit(t, "gambatte", lightFile, emuSpeedFastest)
	if got["gambatte_audio_resampler"] != "cc" {
		t.Errorf("Fastest writes gambatte_audio_resampler = %q, want \"cc\"", got["gambatte_audio_resampler"])
	}
	if got["gambatte_gbc_color_correction_mode"] != "fast" {
		t.Errorf("Fastest writes gambatte_gbc_color_correction_mode = %q, want \"fast\"", got["gambatte_gbc_color_correction_mode"])
	}
	values, _ := emuSpeedValues(lightFile, emuSpeedTableFor("gambatte", emuSpeedFastest))
	text, _ := raScopeApplyText(lightFile, values)
	for _, want := range []string{
		`gambatte_audio_resampler = "cc"`,
		`gambatte_gbc_color_correction_mode = "fast"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the emitted text has no %s:\n%s", want, text)
		}
	}
	// A file already at the cheap values (a DINGUX build's "cc", or a player
	// who picked Fast) is left alone.
	cheap := strings.Replace(lightFile, `"sinc"`, `"cc"`, 1)
	cheap = strings.Replace(cheap, `gambatte_gbc_color_correction_mode = "accurate"`,
		`gambatte_gbc_color_correction_mode = "fast"`, 1)
	if values, kept := emuSpeedValues(cheap, emuSpeedTableFor("gambatte", emuSpeedFastest)); len(values) != 0 || len(kept) != 0 {
		t.Errorf("a file already at the cheap values got %v / kept %v", values, kept)
	}
}

// TestSameBoyFastestTurnsOffTheHardwareColourAndTheAudioFilter.
func TestSameBoyFastestTurnsOffTheHardwareColourAndTheAudioFilter(t *testing.T) {
	got := speedEmit(t, "sameboy", lightFile, emuSpeedFastest)
	if got["sameboy_color_correction_mode"] != "off" || got["sameboy_high_pass_filter_mode"] != "off" {
		t.Fatalf("Fastest writes %v, want both \"off\"", got)
	}
	// A player's own mode is one of the core's middle values and stays, logged.
	for chosen, key := range map[string]string{
		"correct curves":   "sameboy_color_correction_mode",
		"reduce contrast":  "sameboy_color_correction_mode",
		"remove dc offset": "sameboy_high_pass_filter_mode",
	} {
		file := lightFile
		if key == "sameboy_color_correction_mode" {
			file = strings.Replace(file, `"emulate hardware"`, `"`+chosen+`"`, 1)
		} else {
			file = strings.Replace(file, `sameboy_high_pass_filter_mode = "accurate"`,
				`sameboy_high_pass_filter_mode = "`+chosen+`"`, 1)
		}
		values, kept := emuSpeedValues(file, emuSpeedTableFor("sameboy", emuSpeedFastest))
		for _, v := range values {
			if v.Key == key {
				t.Errorf("%s: Fastest wrote %q over the player's own choice", chosen, v.Value)
			}
		}
		if !snesKeptHas(kept, key+" = "+chosen) {
			t.Errorf("%s: the player's own choice was not reported as theirs (kept = %v)", chosen, kept)
		}
	}
	cheap := strings.Replace(lightFile, `"emulate hardware"`, `"off"`, 1)
	cheap = strings.Replace(cheap, `sameboy_high_pass_filter_mode = "accurate"`,
		`sameboy_high_pass_filter_mode = "off"`, 1)
	if values, kept := emuSpeedValues(cheap, emuSpeedTableFor("sameboy", emuSpeedFastest)); len(values) != 0 || len(kept) != 0 {
		t.Errorf("a file already at \"off\" got %v / kept %v", values, kept)
	}
}

// TestVBANextFastestDrawsEveryOtherFrame: frameskip 1, and nothing at all for a
// build whose options file has no frameskip key (USE_FRAME_SKIP absent).
func TestVBANextFastestDrawsEveryOtherFrame(t *testing.T) {
	if got := speedEmit(t, "vba_next", lightFile, emuSpeedFastest); got["vbanext_frameskip"] != "1" {
		t.Errorf("Fastest writes vbanext_frameskip = %q, want \"1\"", got["vbanext_frameskip"])
	}
	if got := speedEmit(t, "vba_next", "vbanext_bios = \"enabled\"\n", emuSpeedFastest); len(got) != 0 {
		t.Errorf("a build without USE_FRAME_SKIP got %v", got)
	}
	// A player's own frameskip ratio stays.
	file := strings.Replace(lightFile, `vbanext_frameskip = "0"`, `vbanext_frameskip = "1/2"`, 1)
	values, kept := emuSpeedValues(file, emuSpeedTableFor("vba_next", emuSpeedFastest))
	if len(values) != 0 || !snesKeptHas(kept, "vbanext_frameskip = 1/2") {
		t.Errorf("a player's own 1/2 was not kept: values = %v, kept = %v", values, kept)
	}
}

// TestBeetleSaturnFastestTakesItsOwnRecommendedSync: the core's measured 15%.
func TestBeetleSaturnFastestTakesItsOwnRecommendedSync(t *testing.T) {
	if got := speedEmit(t, "mednafen_saturn", lightFile, emuSpeedFastest); got["beetle_saturn_sh2_interleave"] != "8" {
		t.Fatalf("Fastest writes beetle_saturn_sh2_interleave = %q, want \"8\"", got["beetle_saturn_sh2_interleave"])
	}
	// "exact" is the default and is what Fastest replaces; a player who chose
	// the 4- or 16-cycle window keeps it and is logged.
	for _, chosen := range []string{"4", "16"} {
		file := strings.Replace(lightFile, `beetle_saturn_sh2_interleave = "exact"`,
			`beetle_saturn_sh2_interleave = "`+chosen+`"`, 1)
		values, kept := emuSpeedValues(file, emuSpeedTableFor("mednafen_saturn", emuSpeedFastest))
		if len(values) != 0 || !snesKeptHas(kept, "beetle_saturn_sh2_interleave = "+chosen) {
			t.Errorf("%s: player's own window not kept: values = %v, kept = %v", chosen, values, kept)
		}
	}
	if table := emuSpeedTableFor("mednafen_saturn", emuSpeedFast); len(table) != 0 {
		t.Errorf("Fast carries the Saturn sync change: %v", table)
	}
}

// TestKronosFastestSkipsAFrameLeavingTheRestAlone.
func TestKronosFastestSkipsAFrameLeavingTheRestAlone(t *testing.T) {
	got := speedEmit(t, "kronos", lightFile, emuSpeedFastest)
	if got["kronos_skipframe"] != "1" {
		t.Fatalf("Fastest writes kronos_skipframe = %q, want \"1\"", got["kronos_skipframe"])
	}
	if _, ok := got["kronos_resolution_mode"]; ok {
		t.Errorf("the resolution mode was rewritten: %v", got)
	}
	file := strings.Replace(lightFile, `kronos_skipframe = "0"`, `kronos_skipframe = "3"`, 1)
	values, kept := emuSpeedValues(file, emuSpeedTableFor("kronos", emuSpeedFastest))
	if len(values) != 0 || !snesKeptHas(kept, "kronos_skipframe = 3") {
		t.Errorf("a player's own frameskip 3 was not kept: values = %v, kept = %v", values, kept)
	}
}

// TestLightCoresAtTheirOwnCheapDefaultsGetNoTable: the four cores examined and
// found to ship the cheap path already write nothing at any level.
func TestLightCoresAtTheirOwnCheapDefaultsGetNoTable(t *testing.T) {
	for _, core := range []string{"stella", "stella2014", "prosystem", "vecx", "mednafen_lynx"} {
		for _, level := range []string{emuSpeedFast, emuSpeedFastest} {
			if table := emuSpeedTableFor(core, level); len(table) != 0 {
				t.Errorf("%s: %s has a table: %v", core, level, table)
			}
		}
	}
}

// TestNewTablesWriteNothingAtFastOrOwn: Fast promises no picture trade, and
// "Emulators' own" writes nothing at all, for every core added here.
func TestNewTablesWriteNothingAtFastOrOwn(t *testing.T) {
	for _, core := range []string{"gambatte", "sameboy", "vba_next", "mednafen_saturn", "kronos"} {
		if got := speedEmit(t, core, lightFile, emuSpeedFast); len(got) != 0 {
			t.Errorf("%s: Fast wrote %v", core, got)
		}
		if got := speedEmit(t, core, lightFile, emuSpeedOwn); len(got) != 0 {
			t.Errorf("%s: \"Emulators' own\" wrote %v", core, got)
		}
	}
}
