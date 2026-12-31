package main

// emuspeed_smartpro_launch_test.go — the speed settings end to end on the
// handheld the mission is about: a TrimUI Smart Pro launch of a PS2, a GameCube
// and a 3DS title, driven through the production launch sequence
// (productionLaunchSteps → gameLaunchPrepareAll, the same call
// launchLibraryGameRun makes before it builds the command), with each core's
// options file seeded the way an older level or a hand edit leaves it.
//
// What is checked, for each of the three consoles:
//
//   - the level the Smart Pro profile resolves to (the device data names the
//     chip the tables were tuned for) is the level the launch used;
//   - every option that level writes is in the core's options file, at the real
//     config path RetroArch reads for that core, exactly once — the tuned
//     value, not the seeded one;
//   - nothing else the launch touched was stripped: every other line the seed
//     held is still there with its value, the file keeps all its lines, and the
//     player's own rows (PS2 cycle skip, the 3DS picture choice, Dolphin's
//     widescreen hack) are untouched;
//   - the scoped writes go back when RetroArch exits, and they go back to the
//     seeded bytes (the stale JITs are off again, early presentation is off
//     again).
//
// The 3DS file is seeded with the three recompiler switches off, which is the
// case the mission calls out: the launch has to turn the CPU JIT, the shader
// JIT and hardware shaders back on before the core starts.

import (
	"path/filepath"
	"strings"
	"testing"
)

// smartProSoC is the chip the TrimUI Smart Pro profile names, and the seam that
// makes the launch tests run the levels a real Smart Pro launch resolves. The
// tests run on a PC, where DetectDevice answers "dev-build": emuSpeedTestSoC
// (the production seam the device path also uses) stands in for the board.
func smartProSoC(t *testing.T) string {
	t.Helper()
	soc := deviceHardware(DeviceTrimuiSmartPro).SoC
	if soc == "" {
		t.Fatal("the TrimUI Smart Pro profile names no SoC")
	}
	if soc != socA133P {
		t.Fatalf("the TrimUI Smart Pro's SoC is %q, but the speed tables were tuned at %q", soc, socA133P)
	}
	if !DeviceTrimuiSmartPro.IsTrimui() {
		t.Fatal("the Smart Pro is not recognised as a TrimUI handheld")
	}
	return soc
}

// smartProCard lays out an install the launch path finds as a card: a
// RetroArch whose launcher names the one core this start uses, its config, and
// the folder each core's options live in. The config candidates are isolated,
// so a real RetroArch on the test machine is never read or written.
func smartProCard(t *testing.T, core string) (dir, launcher, raCfg, ps2Opt, gcOpt, dsOpt string) {
	t.Helper()
	dir = t.TempDir()
	launcher = filepath.Join(dir, "retroarch")
	raScopeWrite(t, launcher, core+"_libretro.so\n")
	raCfg = filepath.Join(dir, "retroarch.cfg")
	raScopeWrite(t, raCfg, "global_core_options = \"false\"\n")
	ps2Opt = filepath.Join(dir, "config", "ARMSX2", "ARMSX2.opt")
	gcOpt = filepath.Join(dir, "config", "dolphin-emu", "dolphin-emu.opt")
	dsOpt = filepath.Join(dir, "config", "Azahar", "Azahar.opt")
	prev := raTuneCandidates
	raTuneCandidates = func() []string { return nil }
	t.Cleanup(func() { raTuneCandidates = prev })
	return dir, launcher, raCfg, ps2Opt, gcOpt, dsOpt
}

// smartProSeed writes a core's options file: the declarations' own defaults
// with set's values over them, the way the unwanted values are already in it.
func smartProSeed(t *testing.T, path, text string, set map[string]string) string {
	t.Helper()
	for key, value := range set {
		text, _ = raConfigSet(text, key, value)
	}
	raScopeWrite(t, path, text)
	return text
}

// smartProOptions is an options file as key → value, unquoted.
func smartProOptions(text string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if k == "" || strings.HasPrefix(k, "#") {
			continue
		}
		out[k] = strings.Trim(strings.TrimSpace(v), `"`)
	}
	return out
}

// smartProRows turns a console table into the values it must leave behind.
func smartProRows(opts []emuSpeedOpt) []raScopeValue {
	out := make([]raScopeValue, 0, len(opts))
	for _, o := range opts {
		out = append(out, raScopeValue{Key: o.Key, Value: o.Value})
	}
	return out
}

// smartProDolphinRows is the same for Dolphin's levels. OnlyIfStale rows are
// skipped: they are written only over an old JukaHub value the seed does not
// hold.
func smartProDolphinRows(opts []dolphinSpeedOpt) []raScopeValue {
	out := make([]raScopeValue, 0, len(opts))
	for _, o := range opts {
		if o.OnlyIfStale {
			continue
		}
		out = append(out, raScopeValue{Key: o.Key, Value: o.Value})
	}
	return out
}

// smartProCheckTuned is the file read back: every tuned row is there once, at
// the level's value.
func smartProCheckTuned(t *testing.T, text string, rows []raScopeValue) {
	t.Helper()
	for _, o := range rows {
		got, had := raConfigGet(text, o.Key)
		if !had {
			t.Errorf("the options file has no %s line; the level's %q never arrived", o.Key, o.Value)
			continue
		}
		if !raValueEqual(got, o.Value) {
			t.Errorf("%s = %q in the options file, want the level's %q", o.Key, got, o.Value)
		}
		if n := strings.Count(text, o.Key+" ="); n != 1 {
			t.Errorf("%s appears %d times, want one", o.Key, n)
		}
	}
}

// smartProCheckUntouched is the other half: every line the seed held that the
// level does not write — and that the launch does not write for its own reasons
// (also) — is still there with its value, so no later step truncated or
// reordered the file away.
func smartProCheckUntouched(t *testing.T, seed, now string, rows []raScopeValue, also map[string]string) {
	t.Helper()
	tuned := map[string]bool{}
	for _, o := range rows {
		tuned[o.Key] = true
	}
	for key := range also {
		tuned[key] = true
	}
	before, after := smartProOptions(seed), smartProOptions(now)
	if len(before) != len(after) {
		t.Errorf("the options file went from %d keys to %d; a launch stripped or added lines", len(before), len(after))
	}
	for key, want := range before {
		if tuned[key] {
			continue
		}
		if got, ok := after[key]; !ok {
			t.Errorf("the launch removed %s (was %q)", key, want)
		} else if !raValueEqual(got, want) {
			t.Errorf("the launch changed %s from %q to %q", key, want, got)
		}
	}
}

// smartProLaunch is the production sequence for one game, with the handheld's
// levels.
func smartProLaunch(t *testing.T, launcher string, game libraryGame) {
	t.Helper()
	productionLaunchSteps(launcher, game)
}

// TestSmartProResolvesTheLevelsTheTablesWereTunedAt: the Smart Pro profile's
// level for each of the three consoles is the level whose table carries the
// trades this mission added, so the launch tests below write what was tuned.
func TestSmartProResolvesTheLevelsTheTablesWereTunedAt(t *testing.T) {
	clockTestHandheld(t, smartProSoC(t))
	clockTestLaunch(t)
	appConfig = &Config{}

	type want struct {
		system string
		level  string
		tuned  []string
	}
	for _, w := range []want{
		{
			system: ps2SystemName,
			level:  emuSpeedFastest,
			tuned:  []string{"armsx2_mtvu", "armsx2_instant_vu1", "armsx2_no_interlacing_patches", "armsx2_sw_threads"},
		},
		{
			system: "GameCube",
			level:  dolphinSpeedAggressive,
			tuned:  []string{"dolphin_early_presentation", "dolphin_vi_skip", "dolphin_cpu_clock_rate", "dolphin_fast_depth_calculation", "dolphin_skip_gc_bios", "dolphin_force_progressive", "dolphin_fast_texture_sampling", "dolphin_disable_copy_filter"},
		},
		{
			system: emu3DSSystem,
			level:  emuSpeedFastest,
			tuned:  []string{"citra_use_cpu_jit", "citra_use_shader_jit", "citra_use_hw_shader", "citra_cpu_clock_percentage", "citra_shaders_accurate_mul", "citra_texture_sampling"},
		},
	} {
		if got := emuSpeedLevelFor(appConfig, w.system); got != w.level {
			t.Errorf("Auto on a Smart Pro picks %q for %s, want %q", got, w.system, w.level)
		}
		// The 3DS and the PS2 are Automatic's heavy consoles: without that
		// tier the level would not be Fastest at all.
		if sys, _ := raTuneSystemFor(w.system); w.level == emuSpeedFastest && sys.Tier != raTuneHeavy {
			t.Errorf("%s is a %v console, so Auto would not reach Fastest on it", w.system, sys.Tier)
		}
		var table []raScopeValue
		switch w.system {
		case "GameCube":
			table = smartProDolphinRows(dolphinSpeedTable(w.level))
		case emu3DSSystem:
			table = smartProRows(emuSpeedTableFor(azaharCoreName, w.level))
		default:
			table = smartProRows(emuSpeedTableFor(ps2CoreName, w.level))
		}
		have := map[string]string{}
		for _, o := range table {
			have[o.Key] = o.Value
		}
		for _, key := range w.tuned {
			if _, ok := have[key]; !ok {
				t.Errorf("%s at %s does not write %s", w.system, w.level, key)
			}
		}
	}
}

// TestSmartProLaunchLeavesTheTunedOptionsOnDisk is the end-to-end run: one
// title per console, seeded with the old values, through the whole production
// launch path, read back from the file each core reads.
func TestSmartProLaunchLeavesTheTunedOptionsOnDisk(t *testing.T) {
	soc := smartProSoC(t)

	t.Run("PS2", func(t *testing.T) {
		raScopeTestSetup(t)
		dir, launcher, raCfg, ps2Opt, gcOpt, dsOpt := smartProCard(t, ps2CoreName)
		clockTestHandheld(t, soc)
		clockTestLaunch(t)
		appConfig = &Config{}
		// An older level, or an experiment, left the VUs off their threads
		// and the software renderer on two workers; a player set the cycle
		// skip by hand in JukaHub's PS2 row.
		seed := smartProSeed(t, ps2Opt, speedTestOptionText(t, "armsx2_"), map[string]string{
			"armsx2_mtvu":                   "disabled",
			"armsx2_instant_vu1":            "disabled",
			"armsx2_no_interlacing_patches": "disabled",
			"armsx2_sw_threads":             "2",
			"armsx2_ee_cycle_skip":          "moderate",
		})
		// The other two cores' files are on the card too, at their own
		// defaults: this launch must not touch either.
		smartProSeed(t, gcOpt, speedTestOptionText(t, "dolphin_"), nil)
		smartProSeed(t, dsOpt, speedTestOptionText(t, "citra_"), nil)
		gcPre, dsPre := raScopeRead(t, gcOpt), raScopeRead(t, dsOpt)
		if level := emuSpeedLevelFor(appConfig, ps2SystemName); level != emuSpeedFastest {
			t.Fatalf("Auto picked %q for the PS2 on a Smart Pro, want Fastest", level)
		}
		game := libraryGame{Title: "A PS2 game", System: ps2SystemName, Path: filepath.Join(dir, "game.iso")}

		smartProLaunch(t, launcher, game)

		if got := raTuneCoreOptionFile(raCfg, ps2CoreName, game.Path); got != ps2Opt {
			t.Fatalf("the launch writes %q, but RetroArch reads ARMSX2's options from %q", got, ps2Opt)
		}
		text := raScopeRead(t, ps2Opt)
		rows := smartProRows(emuSpeedTableFor(ps2CoreName, emuSpeedFastest))
		smartProCheckTuned(t, text, rows)
		// The launch writes three keys of its own outside the speed table: the
		// CPU clock (Fastest's, the row being Automatic), the renderer choice
		// and the FPS counter, all documented in the PS2 launch path.
		smartProCheckUntouched(t, seed, text, rows, map[string]string{
			"armsx2_ee_cycle_rate": "50%",
			"armsx2_renderer":      "the renderer the launch picks",
			"armsx2_show_fps":      "enabled",
		})
		for key, want := range map[string]string{
			"armsx2_mtvu":                   "enabled",
			"armsx2_instant_vu1":            "enabled",
			"armsx2_no_interlacing_patches": "enabled",
			"armsx2_sw_threads":             "4",
			"armsx2_ee_cycle_rate":          "50%",      // Fastest's underclock
			"armsx2_show_fps":               "enabled",  // the launch's counter
			"armsx2_ee_cycle_skip":          "moderate", // the player's row, untouched
		} {
			if got, _ := raConfigGet(text, key); !raValueEqual(got, want) {
				t.Errorf("the core reads %s = %q, want %q", key, got, want)
			}
		}
		if got := raScopeRead(t, gcOpt); got != gcPre {
			t.Errorf("the PS2 launch changed Dolphin's options:\n%s", got)
		}
		if got := raScopeRead(t, dsOpt); got != dsPre {
			t.Errorf("the PS2 launch changed Azahar's options:\n%s", got)
		}

		if n := raScopeRestoreNow(t); n == 0 {
			t.Fatal("the launch wrote settings but the restore restored nothing")
		}
		restored := raScopeRead(t, ps2Opt)
		for key, want := range map[string]string{
			"armsx2_mtvu":                   "disabled",
			"armsx2_instant_vu1":            "disabled",
			"armsx2_no_interlacing_patches": "disabled",
			"armsx2_sw_threads":             "2",
			"armsx2_ee_cycle_skip":          "moderate",
		} {
			if got, _ := raConfigGet(restored, key); !raValueEqual(got, want) {
				t.Errorf("after RetroArch exited %s = %q, want the pre-launch %q", key, got, want)
			}
		}
	})

	t.Run("GameCube", func(t *testing.T) {
		raScopeTestSetup(t)
		dir, launcher, raCfg, ps2Opt, gcOpt, dsOpt := smartProCard(t, dolphinCoreName)
		clockTestHandheld(t, soc)
		clockTestLaunch(t)
		appConfig = &Config{}
		// An old level left VI Skip on, the JIT on the interpreter and the
		// renderer on software; early presentation was off. The widescreen
		// hack is a picture choice of the player's and stays.
		seed := smartProSeed(t, gcOpt, speedTestOptionText(t, "dolphin_"), map[string]string{
			"dolphin_early_presentation":     "disabled",
			"dolphin_vi_skip":                "enabled",
			"dolphin_cpu_core":               "0",
			"dolphin_renderer":               "Software",
			"dolphin_fast_depth_calculation": "disabled",
			"dolphin_skip_gc_bios":           "disabled",
			"dolphin_fast_texture_sampling":  "disabled",
			"dolphin_widescreen_hack":        "enabled",
		})
		smartProSeed(t, ps2Opt, speedTestOptionText(t, "armsx2_"), nil)
		smartProSeed(t, dsOpt, speedTestOptionText(t, "citra_"), nil)
		ps2Pre, dsPre := raScopeRead(t, ps2Opt), raScopeRead(t, dsOpt)
		if level := emuSpeedLevelFor(appConfig, "GameCube"); level != dolphinSpeedAggressive {
			t.Fatalf("Auto picked %q for the GameCube on a Smart Pro, want Aggressive", level)
		}
		game := libraryGame{Title: "A GameCube game", System: "GameCube", Path: filepath.Join(dir, "game.iso")}

		smartProLaunch(t, launcher, game)

		if got := raTuneCoreOptionFile(raCfg, dolphinCoreName, game.Path); got != gcOpt {
			t.Fatalf("the launch writes %q, but RetroArch reads Dolphin's options from %q", got, gcOpt)
		}
		text := raScopeRead(t, gcOpt)
		rows := smartProDolphinRows(dolphinSpeedTable(dolphinSpeedAggressive))
		smartProCheckTuned(t, text, rows)
		smartProCheckUntouched(t, seed, text, rows, nil)
		for key, want := range map[string]string{
			"dolphin_early_presentation":     "enabled",
			"dolphin_vi_skip":                "enabled",
			"dolphin_cpu_core":               "4",
			"dolphin_renderer":               "Hardware",
			"dolphin_cpu_clock_rate":         "0.10",
			"dolphin_fast_depth_calculation": "enabled",
			"dolphin_skip_gc_bios":           "enabled",
			"dolphin_fast_texture_sampling":  "enabled",
			"dolphin_widescreen_hack":        "enabled", // the player's, untouched
		} {
			if got, _ := raConfigGet(text, key); !raValueEqual(got, want) {
				t.Errorf("the core reads %s = %q, want %q", key, got, want)
			}
		}
		if got := raScopeRead(t, ps2Opt); got != ps2Pre {
			t.Errorf("the GameCube launch changed ARMSX2's options:\n%s", got)
		}
		if got := raScopeRead(t, dsOpt); got != dsPre {
			t.Errorf("the GameCube launch changed Azahar's options:\n%s", got)
		}

		if n := raScopeRestoreNow(t); n == 0 {
			t.Fatal("the launch wrote settings but the restore restored nothing")
		}
		restored := raScopeRead(t, gcOpt)
		for key, want := range map[string]string{
			"dolphin_early_presentation": "disabled",
			"dolphin_vi_skip":            "enabled",
			"dolphin_widescreen_hack":    "enabled",
		} {
			if got, _ := raConfigGet(restored, key); !raValueEqual(got, want) {
				t.Errorf("after RetroArch exited %s = %q, want the pre-launch %q", key, got, want)
			}
		}
	})

	t.Run("3DS", func(t *testing.T) {
		raScopeTestSetup(t)
		dir, launcher, raCfg, ps2Opt, gcOpt, dsOpt := smartProCard(t, azaharCoreName)
		clockTestHandheld(t, soc)
		clockTestLaunch(t)
		appConfig = &Config{}
		// The case the mission names: all three recompiler switches off in
		// the file, the clock at the core's own 100, accurate multiplication
		// on and the sampler on the game's choice. The 3D slider is a picture
		// choice of the player's and stays.
		seed := smartProSeed(t, dsOpt, speedTestOptionText(t, "citra_"), map[string]string{
			"citra_use_cpu_jit":          "disabled",
			"citra_use_shader_jit":       "disabled",
			"citra_use_hw_shader":        "disabled",
			"citra_cpu_clock_percentage": "100",
			"citra_shaders_accurate_mul": "enabled",
			"citra_texture_sampling":     "GameControlled",
			"citra_factor_3d":            "50",
		})
		smartProSeed(t, ps2Opt, speedTestOptionText(t, "armsx2_"), nil)
		smartProSeed(t, gcOpt, speedTestOptionText(t, "dolphin_"), nil)
		ps2Pre, gcPre := raScopeRead(t, ps2Opt), raScopeRead(t, gcOpt)
		if level := emuSpeedLevelFor(appConfig, emu3DSSystem); level != emuSpeedFastest {
			t.Fatalf("Auto picked %q for the 3DS on a Smart Pro, want Fastest", level)
		}
		game := libraryGame{Title: "A 3DS game", System: emu3DSSystem, Path: filepath.Join(dir, "game.3ds")}

		smartProLaunch(t, launcher, game)

		if got := raTuneCoreOptionFile(raCfg, azaharCoreName, game.Path); got != dsOpt {
			t.Fatalf("the launch writes %q, but RetroArch reads Azahar's options from %q", got, dsOpt)
		}
		text := raScopeRead(t, dsOpt)
		rows := smartProRows(emuSpeedTableFor(azaharCoreName, emuSpeedFastest))
		smartProCheckTuned(t, text, rows)
		smartProCheckUntouched(t, seed, text, rows, nil)
		// The recompiler, over the stale off in the file: what "3DS games
		// recompile" means; and Fastest's trades beside it.
		for key, want := range map[string]string{
			"citra_use_cpu_jit":          "enabled",
			"citra_use_shader_jit":       "enabled",
			"citra_use_hw_shader":        "enabled",
			"citra_cpu_clock_percentage": "75",
			"citra_shaders_accurate_mul": "disabled",
			"citra_texture_sampling":     "NearestNeighbor",
			"citra_factor_3d":            "50", // the player's, untouched
		} {
			if got, _ := raConfigGet(text, key); !raValueEqual(got, want) {
				t.Errorf("the core reads %s = %q, want %q", key, got, want)
			}
		}

		if got := raScopeRead(t, ps2Opt); got != ps2Pre {
			t.Errorf("the 3DS launch changed ARMSX2's options:\n%s", got)
		}
		if got := raScopeRead(t, gcOpt); got != gcPre {
			t.Errorf("the 3DS launch changed Dolphin's options:\n%s", got)
		}

		if n := raScopeRestoreNow(t); n == 0 {
			t.Fatal("the launch wrote settings but the restore restored nothing")
		}
		restored := raScopeRead(t, dsOpt)
		if restored != seed {
			t.Errorf("after RetroArch exited the file is\n%q\nwant its pre-launch bytes\n%q", restored, seed)
		}
	})
}
