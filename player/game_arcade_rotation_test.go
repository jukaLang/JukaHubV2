package main

// game_arcade_rotation_test.go — per-game arcade rotation (game-options.json
// "arcade_rotation") and the launch values it produces.

import "testing"

func arcadeRotateTestConfig(kv map[string]interface{}) *Config {
	cfg := &Config{}
	cfg.Variables.Custom = kv
	return cfg
}

func arcadeRotateValue(vals []raScopeValue, key string) (string, bool) {
	for _, v := range vals {
		if v.Key == key {
			return v.Value, true
		}
	}
	return "", false
}

func TestGameArcadeRotationNormaliseAndCycle(t *testing.T) {
	cases := map[string]string{
		"":          "",
		" upright ": raTuneUpright,
		"TATE":      raTuneTate,
		"own":       raTuneOwn,
		"bogus":     "",
		"sideways":  "",
	}
	for in, want := range cases {
		if got := normaliseGameArcadeRotation(in); got != want {
			t.Errorf("normaliseGameArcadeRotation(%q) = %q, want %q", in, got, want)
		}
	}

	if got := cycleGameArcadeRotation("", 1); got != raTuneUpright {
		t.Fatalf("Default + Right = %q, want upright", got)
	}
	if got := cycleGameArcadeRotation(raTuneUpright, 1); got != raTuneTate {
		t.Fatalf("Upright + Right = %q, want tate", got)
	}
	if got := cycleGameArcadeRotation(raTuneTate, 1); got != raTuneOwn {
		t.Fatalf("TATE + Right = %q, want own", got)
	}
	if got := cycleGameArcadeRotation(raTuneOwn, 1); got != raTuneOwn {
		t.Fatalf("RetroArch's own + Right = %q, want it to stop at the end", got)
	}
	if got := cycleGameArcadeRotation("", -1); got != "" {
		t.Fatalf("Default + Left = %q, want it to stop at Default", got)
	}
	if got := cycleGameArcadeRotation("bogus", 1); got != raTuneUpright {
		t.Fatalf("bogus + Right = %q, want upright", got)
	}
	if got := raTuneRotateLabel(raTuneTate); got != "Sideways (TATE)" {
		t.Fatalf("tate label = %q", got)
	}
	if opts := raTuneRotateOptions(nil); len(opts) != 3 || opts[1].Label != raTuneRotateLabel(raTuneTate) {
		t.Fatalf("rotation options labels drifted from raTuneRotateLabel: %+v", opts)
	}
}

func TestGameOptionsArcadeRotation(t *testing.T) {
	o := normaliseGameOptions(gameOptions{ArcadeRotation: " TATE "})
	if o.ArcadeRotation != raTuneTate {
		t.Fatalf("normaliseGameOptions stored %q, want tate", o.ArcadeRotation)
	}
	if (gameOptions{ArcadeRotation: raTuneTate}).empty() {
		t.Fatal("a game with an arcade rotation override read as empty")
	}
	if !normaliseGameOptions(gameOptions{ArcadeRotation: "bogus"}).empty() {
		t.Fatal("a bogus arcade rotation was not dropped")
	}
}

func TestRATuneRotateValues(t *testing.T) {
	// Default: upright lets the core rotate but leaves a vertical mode the
	// player set in RetroArch alone.
	cfgVals, coreVals, what := raTuneRotateValues(arcadeRotateTestConfig(nil), "Arcade", "fbneo", "")
	if what != "rotation upright" {
		t.Fatalf("default label = %q, want rotation upright", what)
	}
	if v, ok := arcadeRotateValue(cfgVals, "video_allow_rotate"); !ok || v != "true" {
		t.Fatalf("default video_allow_rotate = %q (found %v), want true", v, ok)
	}
	if len(coreVals) != 0 {
		t.Fatalf("default upright wrote core options: %+v", coreVals)
	}

	// Settings tate enables the core's vertical mode.
	globalTate := arcadeRotateTestConfig(map[string]interface{}{raTuneRotateKey: raTuneTate})
	_, coreVals, what = raTuneRotateValues(globalTate, "Arcade", "fbneo", "")
	if what != "rotation tate" {
		t.Fatalf("global tate label = %q, want rotation tate", what)
	}
	if v, ok := arcadeRotateValue(coreVals, "fbneo-vertical-mode"); !ok || v != "enabled" {
		t.Fatalf("global tate fbneo-vertical-mode = %q (found %v), want enabled", v, ok)
	}

	// A game's own tate wins over the default.
	cfgVals, coreVals, what = raTuneRotateValues(arcadeRotateTestConfig(nil), "Arcade", "mame2003_plus", raTuneTate)
	if what != "rotation tate (game)" {
		t.Fatalf("game tate label = %q, want rotation tate (game)", what)
	}
	if v, ok := arcadeRotateValue(cfgVals, "video_allow_rotate"); !ok || v != "true" {
		t.Fatalf("game tate video_allow_rotate = %q (found %v), want true", v, ok)
	}
	if v, ok := arcadeRotateValue(coreVals, "mame2003-plus_tate_mode"); !ok || v != "enabled" {
		t.Fatalf("game tate mame2003-plus_tate_mode = %q (found %v), want enabled", v, ok)
	}

	// A game's own upright wins over the global tate and switches the core's
	// vertical mode off for the launch.
	_, coreVals, what = raTuneRotateValues(globalTate, "Arcade", "fbneo", raTuneUpright)
	if what != "rotation upright (game)" {
		t.Fatalf("game upright label = %q, want rotation upright (game)", what)
	}
	if v, ok := arcadeRotateValue(coreVals, "fbneo-vertical-mode"); !ok || v != "disabled" {
		t.Fatalf("game upright fbneo-vertical-mode = %q (found %v), want disabled", v, ok)
	}

	// RetroArch's own wipes the global choice for this launch.
	cfgVals, coreVals, what = raTuneRotateValues(globalTate, "Arcade", "fbneo", raTuneOwn)
	if what != "" || len(cfgVals) != 0 || len(coreVals) != 0 {
		t.Fatalf("game own still wrote rotation: cfg=%+v core=%+v what=%q", cfgVals, coreVals, what)
	}

	// Non-arcade launches never get rotation values, even from the game.
	cfgVals, coreVals, what = raTuneRotateValues(arcadeRotateTestConfig(nil), "NES", "fceumm", raTuneTate)
	if what != "" || len(cfgVals) != 0 || len(coreVals) != 0 {
		t.Fatalf("NES got rotation values: cfg=%+v core=%+v what=%q", cfgVals, coreVals, what)
	}
}
