package main

// emuspeed_psp_test.go — the PSP speed level's newest trade, proved on both
// paths it has: JukaHub's own PPSSPP (ppsspp.ini, emuspeed_ppsspp.go) and a
// RetroArch ppsspp core (the core's options file, emuspeed.go).
//
// Both keys are the emulator's own, taken from its published sources rather
// than guessed:
//
//	PPSSPP Core/Config.cpp: ConfigSetting("TextureFiltering", ... iTexFiltering, 1, ...)
//	    .Choices(texFilteringNames, 1) with
//	    texFilteringNames = { "Auto", "Nearest", "Linear", "Auto Max Quality" }
//	    → the ini value PPSSPP ships with is 1 (Auto), nearest is 2.
//	PPSSPP libretro/libretro.cpp: ppsspp_texture_filtering, "Texture Filtering",
//	    { { "auto", 1 }, { "nearest", 2 }, { "linear", 3 }, { "linear(FMV)", 4 } }
//	    → the first value is the default, so "auto" is what a file holds
//	    unless someone chose otherwise.
//
// Nearest removes the bilinear blend from every texel the game asks to filter.
// It is the same class of trade Fastest already makes for GameCube
// (dolphin_force_texture_filtering_mode 1), and it takes nothing away but the
// smoothing: a sharper, more aliased picture, no lost effect.

import (
	"strings"
	"testing"
)

// pspDefaultIni is JukaHub's PPSSPP ini as PPSSPP writes it with nothing set
// beyond its own defaults for the keys the level knows.
const pspDefaultIni = `[Graphics]
FrameSkip = 0
AutoFrameSkip = False
TextureBackoffCache = False
SplineBezierQuality = 2
AnisotropyLevel = 4
TextureFiltering = 1
`

// pspINIEdits runs the plan over a file and returns key → value written.
func pspINIEdits(t *testing.T, ini, level string) map[string]string {
	t.Helper()
	lines := strings.Split(strings.TrimRight(ini, "\n"), "\n")
	got := map[string]string{}
	for _, e := range emuSpeedPPSSPPPlan("/x/ppsspp.ini", lines, level) {
		got[e.Key] = e.Wrote
	}
	return got
}

// TestPSPFastestAsksForNearestTextureFiltering: a file at PPSSPP's own
// Texture Filtering (1, Auto) gets 2 (Nearest) under Fastest, and a file that
// already says 2 is left alone.
func TestPSPFastestAsksForNearestTextureFiltering(t *testing.T) {
	edits := pspINIEdits(t, pspDefaultIni, emuSpeedFastest)
	if edits["TextureFiltering"] != "2" {
		t.Fatalf("Fastest writes TextureFiltering = %q, want \"2\" (Nearest); edits = %v", edits["TextureFiltering"], edits)
	}
	already := pspINIEdits(t, strings.Replace(pspDefaultIni, "TextureFiltering = 1", "TextureFiltering = 2", 1), emuSpeedFastest)
	if _, ok := already["TextureFiltering"]; ok {
		t.Fatalf("Fastest rewrote a file already at Nearest: %v", already)
	}
	// Fast promises to change no game's picture, so it never writes it.
	if edits := pspINIEdits(t, pspDefaultIni, emuSpeedFast); edits["TextureFiltering"] != "" {
		t.Fatalf("Fast carries the picture trade TextureFiltering = %q", edits["TextureFiltering"])
	}
	if edits := pspINIEdits(t, pspDefaultIni, emuSpeedOwn); len(edits) != 0 {
		t.Fatalf("\"Emulators' own\" wrote %v", edits)
	}
}

// TestPSPKeepsTheTextureFilteringThePlayerChose: Linear (3) is not one of
// PPSSPP's defaults, so it is someone's choice in PPSSPP's own menu and stays.
func TestPSPKeepsTheTextureFilteringThePlayerChose(t *testing.T) {
	chosen := strings.Replace(pspDefaultIni, "TextureFiltering = 1", "TextureFiltering = 3", 1)
	edits := pspINIEdits(t, chosen, emuSpeedFastest)
	if v, ok := edits["TextureFiltering"]; ok {
		t.Fatalf("Fastest wrote %q over the player's Linear", v)
	}
	// The rest of the level still lands: one kept key does not stop the others.
	if edits["FrameSkip"] != "1" || edits["TextureBackoffCache"] != "True" {
		t.Fatalf("Fastest stopped writing the other keys: %v", edits)
	}
}

// pspCoreDefaults is the ppsspp core's options file after its first run for
// the keys the level touches.
const pspCoreDefaults = `ppsspp_frameskip = "0"
ppsspp_auto_frameskip = "disabled"
ppsspp_texture_filtering = "auto"
`

// TestPSPCoreEmitsNearestTextureFiltering: the level reaches the text
// RetroArch reads for a ppsspp core, and a filtering someone set there wins.
func TestPSPCoreEmitsNearestTextureFiltering(t *testing.T) {
	table := emuSpeedTableFor("ppsspp", emuSpeedFastest)
	values, kept := emuSpeedValues(pspCoreDefaults, table)
	if len(kept) != 0 {
		t.Fatalf("Fastest kept %v; every value there is the core's own default", kept)
	}
	text, changed := raScopeApplyText(pspCoreDefaults, values)
	if !changed {
		t.Fatal("Fastest changed nothing in a file at the core's defaults")
	}
	for _, want := range []string{
		`ppsspp_texture_filtering = "nearest"`,
		`ppsspp_frameskip = "1"`,
		`ppsspp_auto_frameskip = "enabled"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the core options text has no %q:\n%s", want, text)
		}
	}

	chosen := strings.Replace(pspCoreDefaults, `ppsspp_texture_filtering = "auto"`, `ppsspp_texture_filtering = "linear"`, 1)
	values, kept = emuSpeedValues(chosen, table)
	if len(kept) != 1 || !strings.Contains(kept[0], "ppsspp_texture_filtering") {
		t.Fatalf("kept = %v, want the player's own linear reported", kept)
	}
	for _, v := range values {
		if v.Key == "ppsspp_texture_filtering" {
			t.Fatalf("Fastest wrote %q over the player's linear", v.Value)
		}
	}
	text, _ = raScopeApplyText(chosen, values)
	if !strings.Contains(text, `ppsspp_texture_filtering = "linear"`) {
		t.Errorf("the player's filtering did not survive:\n%s", text)
	}

	// Fastest-only, as with every picture trade.
	for _, o := range emuSpeedTableFor("ppsspp", emuSpeedFast) {
		if o.Key == "ppsspp_texture_filtering" {
			t.Fatalf("Fast carries the picture trade %s", o.Key)
		}
	}
}
