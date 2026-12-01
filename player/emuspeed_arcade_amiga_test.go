package main

// emuspeed_arcade_amiga_test.go — the arcade, Amiga and Faust SNES cores the
// speed machinery had never examined (2026-12-01, "improve all emulators").
// Every claim is the core's own registration:
//
//	MAME 2010      libretro/mame2010-libretro, src/osd/retro/retromain.c,
//	               retro_set_environment's vars[]:
//	                 { "mame_current_frame_skip", "Set frameskip;
//	                   0|1|2|3|4|5|6|7|8|9|10" }
//	               The first value is the frontend's default, so the core draws
//	               every frame; check_variables() atoi()s the value into
//	               set_frame_skip and calls video_set_frameskip().
//	PUAE           libretro/libretro-uae, libretro/libretro-core.c,
//	               option_defs_us[]:
//	                 "puae_gfx_framerate", "Video > Frameskip",
//	                 "Not compatible with 'Cycle-exact'.",
//	                 { "disabled" }, { "1" }, { "2" }, default "disabled"
//	SupaFaust      libretro/supafaust, libretro.cpp, options[]:
//	                 { "supafaust_h_filter", "Horizontal blend/double filter;
//	                   phr256blend_auto512|phr256blend_512|512_blend|512|
//	                   phr256blend" }
//	               The first value is the default; pipe_option passes the string
//	               straight to Mednafen's snes_faust.h_filter, so the default
//	               blends a 256-wide picture up to 512 every frame ("auto512"
//	               also switches to 512 for hires) and "512" is the core's own
//	               unfiltered output.
//	MAME 2015      libretro/mame2015-libretro, src/osd/retro/libretro.c,
//	               vars[]: read_config, auto_save, throttle, cheats, nag,
//	               renderer, osd, cli — no frameskip and nothing per frame.
//	MAME 2016      libretro/mame2016-libretro, src/osd/retro/libretro.cpp,
//	               vars[]: the same, plus "Main CPU Overclock; default|…"
//	               whose default is "default" (no overclock).
//	FB Alpha 2012  libretro/fbalpha2012, svn-current/trunk/src/burner/
//	               libretro/libretro.cpp: the only variables it sets are the
//	               game's DIP switches (dipswitch_core_options), so there is
//	               no frameskip to take.
//	SwanStation    libretro/swanstation, src/libretro/libretro_core_options.h:
//	               ResolutionScale "1", TextureFilter "Nearest", PGXP off,
//	               WidescreenHack off, UseThread (software) already "true".
//	Beetle PCE     libretro/beetle-pce-libretro, libretro_core_options.h: no
//	               frameskip key at all; hires_blend "disabled", palette
//	               "RGB", resamp quality "0" (its cheapest), oc multiplier "1".
//	blueMSX        libretro/blueMSX-libretro, libretro_core_options.h: no
//	               frameskip key; VDP sync "Auto", No Sprite Limit "OFF".

import (
	"strings"
	"testing"
)

const arcadeFile = `mame_current_frame_skip = "0"
puae_gfx_framerate = "disabled"
supafaust_h_filter = "phr256blend_auto512"
`

// TestMAME2010FastestDrawsEveryOtherFrame: frameskip 1, the core's own next
// value after its "draw every frame" default.
func TestMAME2010FastestDrawsEveryOtherFrame(t *testing.T) {
	got := speedEmit(t, "mame2010", arcadeFile, emuSpeedFastest)
	if got["mame_current_frame_skip"] != "1" {
		t.Fatalf("Fastest writes mame_current_frame_skip = %q, want \"1\"; all = %v",
			got["mame_current_frame_skip"], got)
	}
	// Fast promises no picture trade: the frameskip is Fastest's.
	if table := emuSpeedTableFor("mame2010", emuSpeedFast); len(table) != 0 {
		t.Errorf("Fast carries the MAME 2010 frameskip: %v", table)
	}
	// A player's own frameskip stays and is logged as theirs.
	file := strings.Replace(arcadeFile, `mame_current_frame_skip = "0"`,
		`mame_current_frame_skip = "3"`, 1)
	values, kept := emuSpeedValues(file, emuSpeedTableFor("mame2010", emuSpeedFastest))
	if len(values) != 0 || !snesKeptHas(kept, "mame_current_frame_skip = 3") {
		t.Errorf("a player's own frameskip 3 was not kept: values = %v, kept = %v", values, kept)
	}
	// Already at 1: nothing to write, nothing to report.
	cheap := strings.Replace(arcadeFile, `mame_current_frame_skip = "0"`,
		`mame_current_frame_skip = "1"`, 1)
	if values, kept := emuSpeedValues(cheap, emuSpeedTableFor("mame2010", emuSpeedFastest)); len(values) != 0 || len(kept) != 0 {
		t.Errorf("a file already at frameskip 1 got %v / kept %v", values, kept)
	}
}

// TestMAME2000FastTakesItsOwnAutoFrameskip: the arcade core's own "auto"
// value, which skips only when the frontend's audio-buffer hint says it is
// falling behind — the same trade MAME 2003 and 2003-Plus take.
func TestMAME2000FastTakesItsOwnAutoFrameskip(t *testing.T) {
	const file = "mame2000-frameskip = \"disabled\"\n"
	if got := speedEmit(t, "mame2000", file, emuSpeedFast); got["mame2000-frameskip"] != "auto" {
		t.Fatalf("Fast writes mame2000-frameskip = %q, want \"auto\"", got["mame2000-frameskip"])
	}
	// It is Fast's trade, not Fastest's picture trade: Fastest still has it.
	if got := speedEmit(t, "mame2000", file, emuSpeedFastest); got["mame2000-frameskip"] != "auto" {
		t.Errorf("Fastest lost the frameskip: %v", got)
	}
	// A player's own choice survives and is reported as theirs.
	values, kept := emuSpeedValues("mame2000-frameskip = \"threshold\"\n", emuSpeedTableFor("mame2000", emuSpeedFast))
	if len(values) != 0 || !snesKeptHas(kept, "mame2000-frameskip = threshold") {
		t.Errorf("a player's own threshold mode was not kept: values = %v, kept = %v", values, kept)
	}
	// Already at auto: nothing to write.
	if values, kept := emuSpeedValues("mame2000-frameskip = \"auto\"\n", emuSpeedTableFor("mame2000", emuSpeedFast)); len(values) != 0 || len(kept) != 0 {
		t.Errorf("a file already at auto got %v / kept %v", values, kept)
	}
	// A build without the key is left alone.
	if got := speedEmit(t, "mame2000", "mame2000-samplerate = \"44100\"\n", emuSpeedFast); len(got) != 0 {
		t.Errorf("a build without the frameskip key got %v", got)
	}
}

// TestPUAEFastestSkipsAFrame: "1" is the core's own step past "disabled".
func TestPUAEFastestSkipsAFrame(t *testing.T) {
	if got := speedEmit(t, "puae", arcadeFile, emuSpeedFastest); got["puae_gfx_framerate"] != "1" {
		t.Fatalf("Fastest writes puae_gfx_framerate = %q, want \"1\"", got["puae_gfx_framerate"])
	}
	if table := emuSpeedTableFor("puae", emuSpeedFast); len(table) != 0 {
		t.Errorf("Fast carries PUAE's frameskip: %v", table)
	}
	file := strings.Replace(arcadeFile, `puae_gfx_framerate = "disabled"`,
		`puae_gfx_framerate = "2"`, 1)
	values, kept := emuSpeedValues(file, emuSpeedTableFor("puae", emuSpeedFastest))
	if len(values) != 0 || !snesKeptHas(kept, "puae_gfx_framerate = 2") {
		t.Errorf("a player's own frameskip 2 was not kept: values = %v, kept = %v", values, kept)
	}
}

// TestSupaFaustFastestDropsTheHorizontalBlend: "512" is the unfiltered output.
func TestSupaFaustFastestDropsTheHorizontalBlend(t *testing.T) {
	if got := speedEmit(t, "supafaust", arcadeFile, emuSpeedFastest); got["supafaust_h_filter"] != "512" {
		t.Fatalf("Fastest writes supafaust_h_filter = %q, want \"512\"", got["supafaust_h_filter"])
	}
	if table := emuSpeedTableFor("supafaust", emuSpeedFast); len(table) != 0 {
		t.Errorf("Fast carries the filter change: %v", table)
	}
	// A build installed as beetle_supafaust_libretro gets the same table.
	if got := speedEmit(t, "beetle_supafaust", arcadeFile, emuSpeedFastest); got["supafaust_h_filter"] != "512" {
		t.Errorf("beetle_supafaust: Fastest writes %v, want supafaust_h_filter 512", got)
	}
	for _, chosen := range []string{"phr256blend_512", "512_blend", "phr256blend"} {
		file := strings.Replace(arcadeFile, `supafaust_h_filter = "phr256blend_auto512"`,
			`supafaust_h_filter = "`+chosen+`"`, 1)
		values, kept := emuSpeedValues(file, emuSpeedTableFor("supafaust", emuSpeedFastest))
		if len(values) != 0 || !snesKeptHas(kept, "supafaust_h_filter = "+chosen) {
			t.Errorf("%s: a player's own filter was not kept: values = %v, kept = %v", chosen, values, kept)
		}
	}
}

// TestArcadeAndComputerCoresAtTheirOwnCheapDefaultsGetNoTable: examined, and
// found to ship nothing more expensive than their own cheapest value.
func TestArcadeAndComputerCoresAtTheirOwnCheapDefaultsGetNoTable(t *testing.T) {
	for _, core := range []string{"mame2015", "mame2016", "fbalpha2012", "swanstation", "mednafen_pce", "bluemsx"} {
		for _, level := range []string{emuSpeedFast, emuSpeedFastest} {
			if table := emuSpeedTableFor(core, level); len(table) != 0 {
				t.Errorf("%s: %s has a table: %v", core, level, table)
			}
		}
	}
}

// TestNewArcadeCoresHaveTheirOptionsFolders: the folders RetroArch writes the
// cores' options into, as their library_name spells them.
func TestNewArcadeCoresHaveTheirOptionsFolders(t *testing.T) {
	for core, want := range map[string]string{
		"mame2000":  "MAME 2000",
		"mame2010":  "MAME 2010",
		"puae":      "PUAE",
		"supafaust": "Beetle Supafaust",
	} {
		if got := raTuneCoreFolders[core]; len(got) != 1 || got[0] != want {
			t.Errorf("raTuneCoreFolders[%q] = %v, want [%q]", core, got, want)
		}
	}
}

// TestNewArcadeTablesWriteNothingAtFastOrOwn: Fast promises no picture trade,
// and "Emulators' own" writes nothing at all.
func TestNewArcadeTablesWriteNothingAtFastOrOwn(t *testing.T) {
	for _, core := range []string{"mame2010", "puae", "supafaust"} {
		if got := speedEmit(t, core, arcadeFile, emuSpeedFast); len(got) != 0 {
			t.Errorf("%s: Fast wrote %v", core, got)
		}
		if got := speedEmit(t, core, arcadeFile, emuSpeedOwn); len(got) != 0 {
			t.Errorf("%s: \"Emulators' own\" wrote %v", core, got)
		}
	}
}
