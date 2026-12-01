package main

// emuspeed_nes_test.go — the NES cores (2026-12-01, "improve all emulators").
//
//	Nestopia  libretro/nestopia, libretro/libretro_core_options.h:
//	          { "nestopia_blargg_ntsc_filter", "Blargg NTSC Filter", ...
//	            { "disabled", NULL }, { "composite", "Composite Video" }, ...
//	          }, "composite"
//	          The filter is ON by default and runs a composite modulation and
//	          upscale over every frame; Fastest turns it off.
//	FCEUmm    libretro/libretro-fceumm,
//	          src/drivers/libretro/libretro_core_options.h:
//	          { "fceumm_sndquality", "Sound Quality", ... }, "Low" and
//	          { "fceumm_ntsc_filter", ... }, "disabled" — already the cheap
//	          values, so the core has nothing left to win.

import (
	"strings"
	"testing"
)

const nesDefaultFile = `nestopia_blargg_ntsc_filter = "composite"
nestopia_palette = "royaltea"
`

// TestNestopiaFastestDropsTheNTSCFilter: the filter's own default is the costly
// path; "disabled" is its documented off.
func TestNestopiaFastestDropsTheNTSCFilter(t *testing.T) {
	got := speedEmit(t, "nestopia", nesDefaultFile, emuSpeedFastest)
	if got["nestopia_blargg_ntsc_filter"] != "disabled" {
		t.Fatalf("Fastest writes nestopia_blargg_ntsc_filter = %q, want \"disabled\"; all = %v",
			got["nestopia_blargg_ntsc_filter"], got)
	}
	values, _ := emuSpeedValues(nesDefaultFile, emuSpeedTableFor("nestopia", emuSpeedFastest))
	text, _ := raScopeApplyText(nesDefaultFile, values)
	if !strings.Contains(text, `nestopia_blargg_ntsc_filter = "disabled"`) {
		t.Errorf("the emitted text has no filter trade:\n%s", text)
	}
	// Nothing else in the file moves.
	if strings.Contains(text, `nestopia_palette = "disabled"`) {
		t.Errorf("the palette was rewritten:\n%s", text)
	}
}

// TestNestopiaKeepsAPlayersOwnFilter: any non-default choice is someone's own
// and stays, reported as theirs.
func TestNestopiaKeepsAPlayersOwnFilter(t *testing.T) {
	for _, chosen := range []string{"svideo", "rgb", "monochrome"} {
		file := strings.Replace(nesDefaultFile, `"composite"`, `"`+chosen+`"`, 1)
		values, kept := emuSpeedValues(file, emuSpeedTableFor("nestopia", emuSpeedFastest))
		for _, v := range values {
			if v.Key == "nestopia_blargg_ntsc_filter" {
				t.Errorf("%s: Fastest wrote %q over the player's own filter", chosen, v.Value)
			}
		}
		if !snesKeptHas(kept, "nestopia_blargg_ntsc_filter = "+chosen) {
			t.Errorf("%s: the player's own filter was not reported as theirs (kept = %v)", chosen, kept)
		}
	}
}

// TestFastWritesNoNestopiaFilterTrade: Fast promises to change no game's
// picture, "Emulators' own" writes nothing, and a file already at "disabled"
// is left alone (nothing to write, nothing to keep).
func TestFastWritesNoNestopiaFilterTrade(t *testing.T) {
	for _, o := range emuSpeedTableFor("nestopia", emuSpeedFast) {
		if o.Key == "nestopia_blargg_ntsc_filter" {
			t.Errorf("Fast carries the Fastest-only trade %s", o.Key)
		}
	}
	for _, level := range []string{emuSpeedFast, emuSpeedFastest} {
		if got := speedEmit(t, "nestopia", nesDefaultFile, level); len(got) != 0 && level == emuSpeedFast {
			t.Errorf("Fast wrote %v", got)
		}
	}
	if got := speedEmit(t, "nestopia", nesDefaultFile, emuSpeedOwn); len(got) != 0 {
		t.Errorf("\"Emulators' own\" wrote %v", got)
	}
	already := strings.Replace(nesDefaultFile, `"composite"`, `"disabled"`, 1)
	values, kept := emuSpeedValues(already, emuSpeedTableFor("nestopia", emuSpeedFastest))
	if len(values) != 0 || len(kept) != 0 {
		t.Errorf("a file already at \"disabled\" got %v / kept %v", values, kept)
	}
}

// TestFCEUmmHasNothingLeft: its sound quality already defaults to the cheap
// "Low" and its NTSC filter to "disabled", so no level writes for it.
func TestFCEUmmHasNothingLeft(t *testing.T) {
	for _, level := range []string{emuSpeedFast, emuSpeedFastest} {
		if table := emuSpeedTableFor("fceumm", level); len(table) != 0 {
			t.Errorf("fceumm: %s has a table: %v", level, table)
		}
	}
}
