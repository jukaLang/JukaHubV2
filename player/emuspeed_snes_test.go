package main

// emuspeed_snes_test.go — the SNES cores' speed options checked against their
// own published option lists (2026-12-01, the pass that closed the audit).
//
//	snes9x       docs.libretro.com/library/snes9x — no frameskip option at
//	             all; snes9x_gfx_transp (Enable transparency effects, enabled
//	             by default) is the one picture trade it has.
//	snes9x2010   libretro/snes9x2010 libretro/libretro_core_options.h:
//	             snes9x_2010_frameskip ( disabled | auto | manual ), disabled.
//	snes9x2005   libretro/snes9x2005 libretro_core_options.h:
//	             snes9x_2005_frameskip ( disabled | auto | manual ), disabled.
//	snes9x2002   libretro/snes9x2002 libretro_core_options.h:
//	             snes9x2002_frameskip ( disabled | auto | auto_threshold |
//	             fixed_interval ), disabled; and snes9x2002_transparency,
//	             "Disable to improve frame rate at the expense of rendering
//	             accuracy", enabled by default.

import (
	"strings"
	"testing"
)

// snesDefaultFile is an options file holding each core's own defaults for the
// keys these tests name.
const snesDefaultFile = `snes9x_gfx_transp = "enabled"
snes9x_2010_frameskip = "disabled"
snes9x_2005_frameskip = "disabled"
snes9x2002_frameskip = "disabled"
snes9x2002_transparency = "enabled"
`

// TestMainlineSnes9xHasNoFrameskipKey: the line the level used to write was a
// key this core does not register, so it never skipped a frame. The trade it
// does have is the transparency blend.
func TestMainlineSnes9xHasNoFrameskipKey(t *testing.T) {
	for _, level := range []string{emuSpeedFast, emuSpeedFastest} {
		for _, o := range emuSpeedTableFor("snes9x", level) {
			if o.Key == "snes9x_frameskip" {
				t.Fatalf("%s writes snes9x_frameskip, which mainline Snes9x does not register", level)
			}
		}
	}
	got := speedEmit(t, "snes9x", snesDefaultFile, emuSpeedFastest)
	if got["snes9x_gfx_transp"] != "disabled" {
		t.Fatalf("Fastest writes snes9x_gfx_transp = %q, want \"disabled\"; all = %v",
			got["snes9x_gfx_transp"], got)
	}
	values, _ := emuSpeedValues(snesDefaultFile, emuSpeedTableFor("snes9x", emuSpeedFastest))
	text, _ := raScopeApplyText(snesDefaultFile, values)
	if !strings.Contains(text, `snes9x_gfx_transp = "disabled"`) {
		t.Errorf("the emitted text has no transparency trade:\n%s", text)
	}
	if strings.Contains(text, "snes9x_frameskip") {
		t.Errorf("the emitted text still has a frameskip line:\n%s", text)
	}
}

// TestSnesForksFrameskipKeysCarryUnderscores: the 2010 and 2005 builds name the
// option with underscores, so the old keys were dead lines.
func TestSnesForksFrameskipKeysCarryUnderscores(t *testing.T) {
	for _, tc := range []struct{ core, want, dead string }{
		{"snes9x2010", "snes9x_2010_frameskip", "snes9x2010_frameskip"},
		{"snes9x2005", "snes9x_2005_frameskip", "snes9x2005_frameskip"},
	} {
		var keys []string
		for _, o := range emuSpeedTableFor(tc.core, emuSpeedFast) {
			keys = append(keys, o.Key)
			if o.Key == tc.dead {
				t.Errorf("%s: Fast still writes the dead key %s", tc.core, tc.dead)
			}
		}
		if !snesHasKey(keys, tc.want) {
			t.Fatalf("%s: Fast writes %v, want %s", tc.core, keys, tc.want)
		}
		got := speedEmit(t, tc.core, snesDefaultFile, emuSpeedFast)
		if got[tc.want] != "auto" {
			t.Fatalf("%s: Fast writes %s = %q, want \"auto\"; all = %v",
				tc.core, tc.want, got[tc.want], got)
		}
		values, _ := emuSpeedValues(snesDefaultFile, emuSpeedTableFor(tc.core, emuSpeedFast))
		text, _ := raScopeApplyText(snesDefaultFile, values)
		if !strings.Contains(text, tc.want+` = "auto"`) {
			t.Errorf("%s: the emitted text has no frameskip line:\n%s", tc.core, text)
		}
	}
}

// TestSnes2002FastestDropsTransparency: the core's own words are "Disable to
// improve frame rate at the expense of rendering accuracy".
func TestSnes2002FastestDropsTransparency(t *testing.T) {
	got := speedEmit(t, "snes9x2002", snesDefaultFile, emuSpeedFastest)
	if got["snes9x2002_transparency"] != "disabled" {
		t.Fatalf("Fastest writes snes9x2002_transparency = %q, want \"disabled\"; all = %v",
			got["snes9x2002_transparency"], got)
	}
	if got["snes9x2002_frameskip"] != "auto" {
		t.Errorf("Fast's frameskip did not reach Fastest: %v", got)
	}
}

// TestFastKeepsSnesPictureTrades: Fast promises to change no game's picture.
func TestFastKeepsSnesPictureTrades(t *testing.T) {
	for _, core := range []string{"snes9x", "snes9x2002"} {
		for _, o := range emuSpeedTableFor(core, emuSpeedFast) {
			if o.Key == "snes9x_gfx_transp" || o.Key == "snes9x2002_transparency" {
				t.Errorf("%s: Fast carries the Fastest-only trade %s", core, o.Key)
			}
		}
	}
	if got := speedEmit(t, "snes9x", snesDefaultFile, emuSpeedFast); len(got) != 0 {
		t.Errorf("snes9x: Fast wrote %v", got)
	}
	if got := speedEmit(t, "snes9x", snesDefaultFile, emuSpeedOwn); len(got) != 0 {
		t.Errorf("snes9x: \"Emulators' own\" wrote %v", got)
	}
}

// TestSnesKeepsAPlayersOwnChoice: a frameskip or transparency value that is not
// the core's default is someone's own and stays, reported as theirs.
func TestSnesKeepsAPlayersOwnChoice(t *testing.T) {
	chosen := strings.NewReplacer(
		`snes9x_2010_frameskip = "disabled"`, `snes9x_2010_frameskip = "manual"`,
		`snes9x_gfx_transp = "enabled"`, `snes9x_gfx_transp = "disabled"`,
	).Replace(snesDefaultFile)
	values, kept := emuSpeedValues(chosen, emuSpeedTableFor("snes9x2010", emuSpeedFast))
	for _, v := range values {
		if v.Key == "snes9x_2010_frameskip" {
			t.Errorf("snes9x2010: Fast wrote %q over the player's own value", v.Value)
		}
	}
	if !snesKeptHas(kept, "snes9x_2010_frameskip = manual") {
		t.Errorf("snes9x2010: the player's own frameskip was not reported as theirs (kept = %v)", kept)
	}

	// A player who already turned transparency off is where the level wanted
	// to go, so there is nothing to write and nothing to keep: the text and
	// the log stay as they are.
	values, kept = emuSpeedValues(chosen, emuSpeedTableFor("snes9x", emuSpeedFastest))
	if len(values) != 0 || len(kept) != 0 {
		t.Errorf("snes9x: Fastest wrote %v / kept %v with transparency already off", values, kept)
	}

	values, kept = emuSpeedValues(chosen, emuSpeedTableFor("snes9x2002", emuSpeedFastest))
	if got := snesKeyValue(values, "snes9x2002_transparency"); got != "disabled" {
		t.Errorf("snes9x2002: Fastest wrote %q, want \"disabled\"; kept = %v", got, kept)
	}
}

func snesHasKey(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func snesKeptHas(list []string, want string) bool {
	for _, s := range list {
		if strings.Contains(s, want) {
			return true
		}
	}
	return false
}

func snesKeyValue(values []raScopeValue, key string) string {
	for _, v := range values {
		if v.Key == key {
			return v.Value
		}
	}
	return ""
}
