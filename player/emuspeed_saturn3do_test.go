package main

// emuspeed_saturn3do_test.go — the two entries the audit had rested on a third
// party's table, settled against the cores' own registration (2026-12-01).
//
//	YabaSanshiro  libretro/yabause, branch yabasanshiro,
//	              yabause/src/libretro/libretro.c:
//	              { "yabasanshiro_frameskip", "Auto-frameskip; enabled|disabled" }
//	              The first value is the frontend's default, so auto frameskip
//	              is already on; "disabled" is a player's own choice and must
//	              not be flipped back.
//	Opera         libretro/opera-libretro, libretro_core_options.c:
//	              "opera_dsp_threaded" (Threaded DSP) is registered under
//	              THREADED_DSP && HAVE_THREADS, values disabled|enabled, and
//	              opera_lr_opts.c polls dsp_threaded into opera_lr_dsp_init().
//	              "opera_cel_speed" (CEL Engine Speed) is 1x|1.5x|2x|3x|4x|
//	              unlimited, default "1x", and "Unlimited draws each CEL list
//	              instantly" — the per-frame trade Fastest takes.

import (
	"strings"
	"testing"
)

const saturn3DOFile = `yabasanshiro_frameskip = "enabled"
opera_dsp_threaded = "disabled"
opera_cel_speed = "1x"
`

// TestYabaSanshiroKeepsAPlayersOwnFrameskipChoice: "enabled" is the core's own
// default, so "disabled" in the file is someone's choice — the old table called
// "disabled" the default and wrote "enabled" over it.
func TestYabaSanshiroKeepsAPlayersOwnFrameskipChoice(t *testing.T) {
	chosen := strings.Replace(saturn3DOFile, `yabasanshiro_frameskip = "enabled"`,
		`yabasanshiro_frameskip = "disabled"`, 1)
	for _, level := range []string{emuSpeedFast, emuSpeedFastest} {
		values, kept := emuSpeedValues(chosen, emuSpeedTableFor("yabasanshiro", level))
		for _, v := range values {
			if v.Key == "yabasanshiro_frameskip" {
				t.Fatalf("%s wrote %q over the player's own auto-frameskip choice", level, v.Value)
			}
		}
		if !snesKeptHas(kept, "yabasanshiro_frameskip = disabled") {
			t.Errorf("%s: the player's own auto-frameskip choice was not reported as theirs (kept = %v)", level, kept)
		}
	}
	// At the core's own default there is nothing to write: the level's value is
	// the one already there.
	for _, level := range []string{emuSpeedFast, emuSpeedFastest} {
		values, _ := emuSpeedValues(saturn3DOFile, emuSpeedTableFor("yabasanshiro", level))
		if len(values) != 0 {
			t.Errorf("%s wrote %v over the core's own defaults", level, values)
		}
	}
}

// TestOperaFastestDrawsCELsInstantly: the CEL engine's documented cheapest
// value, registered by the core itself.
func TestOperaFastestDrawsCELsInstantly(t *testing.T) {
	got := speedEmit(t, "opera", saturn3DOFile, emuSpeedFastest)
	if got["opera_cel_speed"] != "unlimited" {
		t.Fatalf("Fastest writes opera_cel_speed = %q, want \"unlimited\"; all = %v",
			got["opera_cel_speed"], got)
	}
	// The DSP thread is a real key and stays (registered by the core, polled by
	// opera_lr_opts.c).
	if got["opera_dsp_threaded"] != "enabled" {
		t.Errorf("Fastest writes opera_dsp_threaded = %q, want \"enabled\"; all = %v",
			got["opera_dsp_threaded"], got)
	}
	values, _ := emuSpeedValues(saturn3DOFile, emuSpeedTableFor("opera", emuSpeedFastest))
	text, _ := raScopeApplyText(saturn3DOFile, values)
	if !strings.Contains(text, `opera_cel_speed = "unlimited"`) {
		t.Errorf("the emitted text has no CEL speed trade:\n%s", text)
	}
}

// TestOperaKeepsAPlayersOwnCELSpeed: a value that is not the core's default is
// the player's and stays, reported as theirs.
func TestOperaKeepsAPlayersOwnCELSpeed(t *testing.T) {
	chosen := strings.Replace(saturn3DOFile, `opera_cel_speed = "1x"`, `opera_cel_speed = "2x"`, 1)
	values, kept := emuSpeedValues(chosen, emuSpeedTableFor("opera", emuSpeedFastest))
	for _, v := range values {
		if v.Key == "opera_cel_speed" {
			t.Errorf("Fastest wrote %q over the player's own CEL speed", v.Value)
		}
	}
	if !snesKeptHas(kept, "opera_cel_speed = 2x") {
		t.Errorf("the player's own CEL speed was not reported as theirs (kept = %v)", kept)
	}
	// The rest of the level still lands beside the kept key.
	if len(values) == 0 {
		t.Errorf("Fastest wrote nothing at all beside one kept key")
	}
}

// TestFastWritesNoneOfTheseTrades: Fast promises to change no game's picture,
// and "Emulators' own" writes nothing.
func TestFastWritesNoneOfTheSaturnAnd3DOTrades(t *testing.T) {
	for _, o := range emuSpeedTableFor("opera", emuSpeedFast) {
		if o.Key == "opera_cel_speed" {
			t.Errorf("Fast carries the Fastest-only trade opera_cel_speed")
		}
	}
	for _, core := range []string{"yabasanshiro", "opera"} {
		if got := speedEmit(t, core, saturn3DOFile, emuSpeedOwn); len(got) != 0 {
			t.Errorf("%s: \"Emulators' own\" wrote %v", core, got)
		}
	}
}
