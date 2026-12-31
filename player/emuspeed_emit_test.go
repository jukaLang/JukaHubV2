package main

// emuspeed_emit_test.go — what a speed level actually puts into the core's
// options text. The tables are pinned elsewhere (dolphin_speed_test.go,
// emuspeed_ps2_test.go); this checks the step after them, the text RetroArch
// reads: the two trades added on 2026-12-01 have to reach the file under
// Fastest, and a value the player set has to survive it.

import (
	"strings"
	"testing"
)

// ps2DefaultOptions is ARMSX2's options file as RetroArch writes it after the
// core's first run: every option at the core's own default.
const ps2DefaultOptions = `armsx2_mipmapping = "enabled"
armsx2_texture_filtering = "Bilinear (PS2)"
armsx2_trilinear_filtering = "Automatic"
armsx2_dithering = "Unscaled"
armsx2_blending_accuracy = "Basic"
armsx2_hw_download_mode = "Accurate"
armsx2_deinterlacing = "Automatic"
`

func TestPS2FastestEmitsDitheringOff(t *testing.T) {
	table := emuSpeedTableFor(ps2CoreName, emuSpeedFastest)
	values, kept := emuSpeedValues(ps2DefaultOptions, table)
	if len(kept) != 0 {
		t.Fatalf("Fastest kept %v; every value there is ARMSX2's own default", kept)
	}
	text, changed := raScopeApplyText(ps2DefaultOptions, values)
	if !changed {
		t.Fatalf("Fastest changed nothing in a file at ARMSX2's defaults")
	}
	for _, want := range []string{
		`armsx2_dithering = "Off"`,
		`armsx2_mipmapping = "disabled"`,
		`armsx2_texture_filtering = "Nearest"`,
		`armsx2_trilinear_filtering = "Off"`,
		`armsx2_hw_download_mode = "Disabled"`,
		`armsx2_deinterlacing = "Off"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the options text has no %q:\n%s", want, text)
		}
	}
	// The emulated CPU keeps PCSX2's timing, so its warning never appears.
	if strings.Contains(text, "armsx2_ee_cycle") {
		t.Errorf("Fastest wrote a cycle hack:\n%s", text)
	}
}

// TestPS2KeepsUnsynchronizedReadbacks: "Unsynchronized" is not ARMSX2's
// default, so a file that holds it holds a player's own middle step (the copy
// still happens, the EE does not wait) and Fastest's Disabled — which drops the
// copy entirely — must not be written over it. Deinterlacing at Automatic *is*
// the default, so that one is nobody's choice and is written.
func TestPS2KeepsUnsynchronizedReadbacks(t *testing.T) {
	const chosen = "armsx2_hw_download_mode = \"Unsynchronized\"\narmsx2_deinterlacing = \"Automatic\"\n"
	table := emuSpeedTableFor(ps2CoreName, emuSpeedFastest)
	values, kept := emuSpeedValues(chosen, table)
	if len(kept) != 1 || !strings.Contains(kept[0], "armsx2_hw_download_mode") {
		t.Fatalf("kept = %v, want the player's Unsynchronized readbacks reported", kept)
	}
	for _, v := range values {
		if v.Key == "armsx2_hw_download_mode" {
			t.Fatalf("Fastest wrote %s over the player's Unsynchronized", v.Value)
		}
	}
	text, _ := raScopeApplyText(chosen, values)
	if !strings.Contains(text, `armsx2_hw_download_mode = "Unsynchronized"`) {
		t.Errorf("the player's readback mode did not survive:\n%s", text)
	}
	if !strings.Contains(text, `armsx2_deinterlacing = "Off"`) {
		t.Errorf("the default deinterlacing was not turned off:\n%s", text)
	}
}

func TestPS2KeepsADitheringThePlayerChose(t *testing.T) {
	const chosen = "armsx2_dithering = \"Scaled\"\n"
	table := emuSpeedTableFor(ps2CoreName, emuSpeedFastest)
	values, kept := emuSpeedValues(chosen, table)
	if len(kept) != 1 || !strings.Contains(kept[0], "armsx2_dithering") {
		t.Fatalf("kept = %v, want the player's own dithering reported", kept)
	}
	for _, v := range values {
		if v.Key == "armsx2_dithering" {
			t.Fatalf("Fastest wrote %s over the player's Scaled", v.Value)
		}
	}
	text, _ := raScopeApplyText(chosen, values)
	if !strings.Contains(text, `armsx2_dithering = "Scaled"`) {
		t.Errorf("the player's dithering did not survive:\n%s", text)
	}
	// Fast promises to change no game's picture, so it never writes it at all.
	for _, o := range emuSpeedTableFor(ps2CoreName, emuSpeedFast) {
		if o.Key == "armsx2_dithering" {
			t.Fatalf("Fast carries the picture trade %s", o.Key)
		}
	}
}

func TestDolphinFastestLeavesEFBFormatChangesAlone(t *testing.T) {
	table := dolphinSpeedTable(dolphinSpeedFastest)
	// A file at Dolphin's own defaults: format changes off (the core's own
	// default), VI Skip off.
	const defaults = "dolphin_efb_emulate_format_changes = \"disabled\"\n" +
		"dolphin_vi_skip = \"disabled\"\n"
	values, kept := dolphinSpeedValues(defaults, table)
	if len(kept) != 0 {
		t.Fatalf("Fastest kept %v, want Dolphin's defaults written over", kept)
	}
	text, changed := raScopeApplyText(defaults, values)
	if !changed {
		t.Fatalf("Fastest changed nothing in a file at Dolphin's defaults")
	}
	if !strings.Contains(text, `dolphin_efb_emulate_format_changes = "disabled"`) {
		t.Errorf("the options text flipped EFB format changes:\n%s", text)
	}
	// VI Skip is written off by every level (dolphin_speed.go): that is what
	// a game that boots through its intro needs, and what clears an old
	// level's enabled value.
	if !strings.Contains(text, `dolphin_vi_skip = "disabled"`) {
		t.Errorf("the options text lost Dolphin's own VI Skip off:\n%s", text)
	}
	// A file already at the value is written as the same value (the level
	// writes what it wants and Dolphin's own writer rewrites an equal one),
	// never as something else: the picture does not flip.
	again, _ := dolphinSpeedValues("dolphin_efb_emulate_format_changes = \"disabled\"\n", table)
	if got := dolphinSpeedOptValue(again, "dolphin_efb_emulate_format_changes"); got != "disabled" {
		t.Fatalf("a file already off became %q, want disabled", got)
	}
	// Dolphin's default is already off, so an "enabled" is a player's choice
	// (a game whose effect needs format-change emulation); the level has no
	// trade to take there and leaves it.
	playerChoice, _ := dolphinSpeedValues("dolphin_efb_emulate_format_changes = \"enabled\"\n", table)
	if got := dolphinSpeedOptValue(playerChoice, "dolphin_efb_emulate_format_changes"); got != "" {
		t.Fatalf("Fastest wrote a player's format-change setting as %q", got)
	}
	// Fast promises to change no game's picture: it writes neither.
	for _, o := range dolphinSpeedTable(dolphinSpeedFast) {
		if o.Key == "dolphin_efb_emulate_format_changes" || o.Key == "dolphin_disable_fog" {
			t.Fatalf("Fast carries the picture trade %s", o.Key)
		}
	}
}

// The picture trades are Fastest's alone. Every other level — Fast, the
// emulators' own settings, Auto — leaves the generated options text without
// either key, so a player who picked one of them keeps the picture the core
// would draw (the format-change line here is a player's own, and stays).
func TestOnlyFastestCarriesThePictureTrades(t *testing.T) {
	const dolphinDefaults = "dolphin_efb_emulate_format_changes = \"enabled\"\n" +
		"dolphin_vi_skip = \"disabled\"\n"
	for _, level := range []string{emuSpeedFast, emuSpeedOwn, emuSpeedAuto, ""} {
		ps2 := emuSpeedTableFor(ps2CoreName, level)
		values, _ := emuSpeedValues(ps2DefaultOptions, ps2)
		text, _ := raScopeApplyText(ps2DefaultOptions, values)
		if strings.Contains(text, `armsx2_dithering = "Off"`) {
			t.Errorf("level %q turned dithering off:\n%s", level, text)
		}
		for _, o := range ps2 {
			if o.Key == "armsx2_dithering" {
				t.Errorf("level %q carries armsx2_dithering = %q", level, o.Value)
			}
		}

		dolphin := dolphinSpeedTable(level)
		values, _ = dolphinSpeedValues(dolphinDefaults, dolphin)
		text, _ = raScopeApplyText(dolphinDefaults, values)
		if strings.Contains(text, `dolphin_efb_emulate_format_changes = "disabled"`) {
			t.Errorf("level %q disabled EFB format changes:\n%s", level, text)
		}
		for _, o := range dolphin {
			if o.Key == "dolphin_efb_emulate_format_changes" {
				t.Errorf("level %q carries dolphin_efb_emulate_format_changes = %q", level, o.Value)
			}
		}
	}
}
