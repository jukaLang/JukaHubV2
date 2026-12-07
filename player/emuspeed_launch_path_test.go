package main

// emuspeed_launch_path_test.go — the speed settings as the core receives them.
//
// The table tests say what a level intends; this file runs the launch path the
// app actually uses against an install laid out the way a card is: a launcher
// whose bytes name both cores, RetroArch's config, each core's options file
// holding every option at the core's own default (what RetroArch writes after a
// core's first run), and the core override RetroArch reads last. The hooks are
// run two ways: on their own, and through productionLaunchSteps, which drives
// every writer launchLibraryGame runs before the emulator starts, in its order
// (the built-in RetroArch writers, then gameLaunchRunPrepares with every
// registered hook, then the ones after it), plus the scoped restore that runs
// when the game exits. The assertions read the options file back with the same
// parser RetroArch's values are read with, so a value a later layer dropped or
// put back fails here even though the table has it.
//
// The last test measures with the app's own code — RetroArch's frame-timing
// line, shaderSpeedParseLog and shaderSpeedLogFPS — then feeds the value the
// production launch wrote into a model of Dolphin's VI Skip decision, built
// from the core's own source at the pinned commit (CoreTiming.cpp's
// UpdateVISkip/GetVISkip and Throttle's relax step, MainSettings.cpp's
// MaxFallback/TimingVariance). It is a model, not the core: no GameCube frame is
// emulated or drawn here, and a libretro frontend cannot change a core option
// once the core has started, which is why the engage/back-off itself is the
// core's (VI Skip is adaptive; ARMSX2's cycle skip is a launch-time choice).

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// speedTestOptionText is the options file RetroArch writes after a core's first
// run: every option the core declares, at the value the core itself defaults
// to. Options whose extracted "default" is a label rather than a value (the
// extractor's last-quoted-string heuristic, e.g. dolphin_cpu_core) are left
// out; no writer here touches them.
func speedTestOptionText(t *testing.T, prefix string) string {
	t.Helper()
	declared := coreDeclarations(t)
	keys := make([]string, 0, len(declared))
	for key := range declared {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, key := range keys {
		o := declared[key]
		if !slicesContains(o.Values, o.Default) {
			continue
		}
		b.WriteString(key + ` = "` + o.Default + "\"\n")
	}
	if b.Len() == 0 {
		t.Fatalf("no %s options at their defaults; the declarations are incomplete", prefix)
	}
	return b.String()
}

func slicesContains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// speedTestInstall is a card with a RetroArch that starts both cores and each
// core's options file at the core's own defaults. The config candidates are
// isolated, so a real RetroArch on the test machine is never read or written.
func speedTestInstall(t *testing.T) (launcher, ps2Opt, dolphinOpt, raCfg string) {
	t.Helper()
	dir := t.TempDir()
	launcher = filepath.Join(dir, "retroarch")
	raScopeWrite(t, launcher, "armsx2_libretro.so\ndolphin_libretro.so\n")
	raCfg = filepath.Join(dir, "retroarch.cfg")
	raScopeWrite(t, raCfg, "global_core_options = \"false\"\n")
	ps2Opt = filepath.Join(dir, "config", "ARMSX2", "ARMSX2.opt")
	raScopeWrite(t, ps2Opt, speedTestOptionText(t, "armsx2_"))
	dolphinOpt = filepath.Join(dir, "config", "dolphin-emu", "dolphin-emu.opt")
	raScopeWrite(t, dolphinOpt, speedTestOptionText(t, "dolphin_"))
	prev := raTuneCandidates
	raTuneCandidates = func() []string { return nil }
	t.Cleanup(func() { raTuneCandidates = prev })
	return launcher, ps2Opt, dolphinOpt, raCfg
}

func speedTestPS2Game(opt string) libraryGame {
	return libraryGame{Title: "A PS2 game", System: ps2SystemName, Path: filepath.Join(filepath.Dir(opt), "game.iso")}
}

func speedTestGCGame(opt string) libraryGame {
	return libraryGame{Title: "A GameCube game", System: "GameCube", Path: filepath.Join(filepath.Dir(opt), "game.iso")}
}

// TestPS2SpeedReachesTheOptionsFileTheCoreReads runs the PS2 launch the way the
// app does on an A133P with Automatic speed, and reads back the file RetroArch
// hands to ARMSX2.
func TestPS2SpeedReachesTheOptionsFileTheCoreReads(t *testing.T) {
	raScopeTestSetup(t)
	launcher, ps2Opt, dolphinOpt, raCfg := speedTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{}
	game := speedTestPS2Game(ps2Opt)
	ps2Pre, dolphinPre := raScopeRead(t, ps2Opt), raScopeRead(t, dolphinOpt)

	// The two hooks the app's launch path registers for a PS2 start, in their
	// production order.
	emuSpeedPrepare(launcher, game)
	ps2CPUTradesPrepare(launcher, game)

	level := emuSpeedLevelFor(appConfig, ps2SystemName)
	if level != emuSpeedFastest {
		t.Fatalf("Automatic picked %q on an A133P, want Fastest", level)
	}
	if got := raTuneCoreOptionFile(raCfg, ps2CoreName, game.Path); got != ps2Opt {
		t.Fatalf("the launch writes %q, but RetroArch reads the core's options from %q", ps2Opt, got)
	}
	text := raScopeRead(t, ps2Opt)
	for _, o := range emuSpeedTableFor(ps2CoreName, level) {
		if got, _ := raConfigGet(text, o.Key); !raValueEqual(got, o.Value) {
			t.Errorf("the core's options hold %s = %q, want the level's %q", o.Key, got, o.Value)
		}
	}
	// No row was chosen, so the level chooses the CPU clock: Fastest on this
	// chip runs the emulated EE at 75%. The cycle skip stays at ARMSX2's own
	// value until a game measures below its rate, so the core's "Cycle
	// rate/skip is not at default" warning is answered by the underclock row
	// being Automatic, not by a hack the player did not ask for.
	if got, _ := raConfigGet(text, "armsx2_ee_cycle_rate"); got != "75%" {
		t.Errorf("the EE clock reached the core as %q, want Fastest's 75%%", got)
	}
	if got, _ := raConfigGet(text, "armsx2_ee_cycle_skip"); got != "disabled" {
		t.Errorf("EE cycle skip reached the core as %q, want disabled", got)
	}
	// RetroArch's own settings for this launch landed too.
	if got, _ := raConfigGet(raScopeRead(t, raCfg), "video_threaded"); got != "true" {
		t.Errorf("RetroArch's video_threaded is %q, want the A133P level's true", got)
	}
	if got := raScopeRead(t, dolphinOpt); got != dolphinPre {
		t.Errorf("the PS2 launch changed the GameCube core's options:\n%s", got)
	}
	if n := raScopeRestoreNow(t); n == 0 {
		t.Fatal("the launch wrote settings but the restore restored nothing")
	}
	if got := raScopeRead(t, ps2Opt); got != ps2Pre {
		t.Errorf("after the launch the PS2 options are\n%q\nwant their pre-launch bytes\n%q", got, ps2Pre)
	}
}

// TestDolphinSpeedReachesTheOptionsFileTheCoreReads is the same for the
// GameCube: the level's own table, with VI Skip written off.
func TestDolphinSpeedReachesTheOptionsFileTheCoreReads(t *testing.T) {
	raScopeTestSetup(t)
	launcher, ps2Opt, dolphinOpt, raCfg := speedTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{}
	game := speedTestGCGame(dolphinOpt)
	pre, ps2Pre := raScopeRead(t, dolphinOpt), raScopeRead(t, ps2Opt)

	dolphinSpeedPrepare(launcher, game)

	if got := raTuneCoreOptionFile(raCfg, dolphinCoreName, game.Path); got != dolphinOpt {
		t.Fatalf("the launch writes %q, but RetroArch reads the core's options from %q", dolphinOpt, got)
	}
	text := raScopeRead(t, dolphinOpt)
	for _, o := range dolphinSpeedTable(dolphinSpeedFastest) {
		if o.OnlyIfStale {
			continue // written only where the options file still holds an old value
		}
		if got, _ := raConfigGet(text, o.Key); !raValueEqual(got, o.Value) {
			t.Errorf("the core's options hold %s = %q, want the level's %q", o.Key, got, o.Value)
		}
	}
	if got, _ := raConfigGet(text, "dolphin_vi_skip"); raValueEqual(got, "enabled") {
		t.Errorf("VI Skip reached the core as enabled under Fastest; no shipped level may skip VI updates")
	}
	if got, _ := raConfigGet(raScopeRead(t, raCfg), "video_vsync"); got != "false" {
		t.Errorf("RetroArch's vsync is %q, want the Fastest level's false", got)
	}
	if got := raScopeRead(t, ps2Opt); got != ps2Pre {
		t.Errorf("the GameCube launch changed the PS2 core's options:\n%s", got)
	}
	if n := raScopeRestoreNow(t); n == 0 {
		t.Fatal("the launch wrote settings but the restore restored nothing")
	}
	if got := raScopeRead(t, dolphinOpt); got != pre {
		t.Errorf("after the launch the GameCube options are\n%q\nwant their pre-launch bytes\n%q", got, pre)
	}
}

// TestSpeedSettingsKeepPlayerChoicesAtLaunch: what a player set in RetroArch
// is not a default, so each launch leaves it alone, while the player's own
// JukaHub rows (clock, cycle skip, frame skipping) are written over whatever
// the file holds.
func TestSpeedSettingsKeepPlayerChoicesAtLaunch(t *testing.T) {
	raScopeTestSetup(t)
	launcher, ps2Opt, dolphinOpt, _ := speedTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)

	// The PS2 file: accurate blending and interlace blending chosen by hand,
	// both different from ARMSX2's defaults.
	ps2Text := speedTestOptionText(t, "armsx2_")
	for key, value := range map[string]string{
		"armsx2_blending_accuracy": "Full",
		"armsx2_deinterlacing":     "Blend TFF",
	} {
		ps2Text, _ = raConfigSet(ps2Text, key, value)
	}
	raScopeWrite(t, ps2Opt, ps2Text)

	// The GameCube file: a resolution and an EFB-access choice of the player's,
	// and Dolphin's own VI Skip off.
	dolphinText := speedTestOptionText(t, "dolphin_")
	for key, value := range map[string]string{
		"dolphin_efb_scale":                  "2",
		"dolphin_efb_access_enable":          "enabled",
		"dolphin_vi_skip":                    "disabled",
		"dolphin_cpu_clock_rate":             "1.00",
		"dolphin_efb_emulate_format_changes": "enabled",
	} {
		dolphinText, _ = raConfigSet(dolphinText, key, value)
	}
	raScopeWrite(t, dolphinOpt, dolphinText)
	ps2Pre, dolphinPre := raScopeRead(t, ps2Opt), raScopeRead(t, dolphinOpt)

	// The player's JukaHub rows: PS2 underclock and cycle skip, GameCube clock
	// and frame skipping off under Fastest.
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{
		ps2EEClockKey:       "75%",
		ps2CycleSkipKey:     "moderate",
		dolphinClockKey:     "0.80",
		dolphinFrameskipKey: dolphinFrameskipOff,
		dolphinSpeedSetting: dolphinSpeedFastest,
	}}}
	emuSpeedPrepare(launcher, speedTestPS2Game(ps2Opt))
	ps2CPUTradesPrepare(launcher, speedTestPS2Game(ps2Opt))
	dolphinSpeedPrepare(launcher, speedTestGCGame(dolphinOpt))

	ps2Text = raScopeRead(t, ps2Opt)
	for key, want := range map[string]string{
		"armsx2_blending_accuracy": "Full",
		"armsx2_deinterlacing":     "Blend TFF",
		"armsx2_ee_cycle_rate":     "75%",
		"armsx2_ee_cycle_skip":     "moderate",
	} {
		if got, _ := raConfigGet(ps2Text, key); got != want {
			t.Errorf("PS2 options hold %s = %q, want %q", key, got, want)
		}
	}
	dolphinText = raScopeRead(t, dolphinOpt)
	for key, want := range map[string]string{
		"dolphin_efb_scale":                  "2",
		"dolphin_efb_access_enable":          "enabled",
		"dolphin_efb_emulate_format_changes": "enabled",
		"dolphin_vi_skip":                    "disabled",
		"dolphin_cpu_clock_rate":             "0.80",
	} {
		if got, _ := raConfigGet(dolphinText, key); got != want {
			t.Errorf("GameCube options hold %s = %q, want %q", key, got, want)
		}
	}
	if n := strings.Count(dolphinText, "dolphin_vi_skip"); n != 1 {
		t.Errorf("the GameCube options hold %d VI Skip lines, want one", n)
	}
	if n := raScopeRestoreNow(t); n == 0 {
		t.Fatal("the launch wrote settings but the restore restored nothing")
	}
	if got := raScopeRead(t, ps2Opt); got != ps2Pre {
		t.Errorf("after the launch the PS2 options are\n%q\nwant the player's pre-launch bytes\n%q", got, ps2Pre)
	}
	if got := raScopeRead(t, dolphinOpt); got != dolphinPre {
		t.Errorf("after the launch the GameCube options are\n%q\nwant the player's pre-launch bytes\n%q", got, dolphinPre)
	}
}

// TestPS2FirstLaunchMakesItsOptionsFile: a card RetroArch has not written
// ARMSX2's options file on yet. The speed hook runs before the renderer one
// that used to make the file, so it makes the core's own file itself and the
// first game still gets its level and its rows.
func TestPS2FirstLaunchMakesItsOptionsFile(t *testing.T) {
	dir := raScopeTestSetup(t)
	launcher := filepath.Join(dir, "retroarch")
	raScopeWrite(t, launcher, "armsx2_libretro.so\n")
	raScopeWrite(t, filepath.Join(dir, "retroarch.cfg"), "global_core_options = \"false\"\n")
	prev := raTuneCandidates
	raTuneCandidates = func() []string { return nil }
	t.Cleanup(func() { raTuneCandidates = prev })
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{
		ps2EEClockKey:   "75%",
		ps2CycleSkipKey: "mild",
	}}}
	opt := filepath.Join(dir, "config", "ARMSX2", "ARMSX2.opt")
	if fileExists(opt) {
		t.Fatalf("%s exists before the launch", opt)
	}
	game := speedTestPS2Game(opt)

	emuSpeedPrepare(launcher, game)
	ps2CPUTradesPrepare(launcher, game)

	if !regularFile(opt) {
		t.Fatalf("the first launch did not make %s", opt)
	}
	text := raScopeRead(t, opt)
	level := emuSpeedLevelFor(appConfig, ps2SystemName)
	if level != emuSpeedFastest {
		t.Fatalf("Automatic picked %q on an A133P, want Fastest", level)
	}
	for _, o := range emuSpeedTableFor(ps2CoreName, level) {
		if got, _ := raConfigGet(text, o.Key); !raValueEqual(got, o.Value) {
			t.Errorf("the first launch left %s = %q, want the level's %q", o.Key, got, o.Value)
		}
	}
	for key, want := range map[string]string{
		"armsx2_ee_cycle_rate": "75%",
		"armsx2_ee_cycle_skip": "mild",
	} {
		if got, _ := raConfigGet(text, key); got != want {
			t.Errorf("the first launch left %s = %q, want %q", key, got, want)
		}
	}
	// The launch is still scoped: the values come out when RetroArch exits,
	// and the empty file the core would have written is what is left.
	if n := raScopeRestoreNow(t); n == 0 {
		t.Fatal("the first launch wrote settings but the restore restored nothing")
	}
	if left := raScopeRead(t, opt); strings.TrimSpace(left) != "" {
		t.Errorf("after the launch %s holds\n%s\nwant no settings left", opt, left)
	}
}

// TestDolphinFirstLaunchMakesItsOptionsFile: the same first-launch case for
// the GameCube, whose core options folder does not exist either. It is made
// with the file, so the first game gets Fastest and VI Skip off.
func TestDolphinFirstLaunchMakesItsOptionsFile(t *testing.T) {
	dir := raScopeTestSetup(t)
	launcher := filepath.Join(dir, "retroarch")
	raScopeWrite(t, launcher, "dolphin_libretro.so\n")
	raScopeWrite(t, filepath.Join(dir, "retroarch.cfg"), "global_core_options = \"false\"\n")
	prev := raTuneCandidates
	raTuneCandidates = func() []string { return nil }
	t.Cleanup(func() { raTuneCandidates = prev })
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{}
	opt := filepath.Join(dir, "config", "dolphin-emu", "dolphin-emu.opt")
	if fileExists(opt) {
		t.Fatalf("%s exists before the launch", opt)
	}

	dolphinSpeedPrepare(launcher, speedTestGCGame(opt))

	if !regularFile(opt) {
		t.Fatalf("the first launch did not make %s", opt)
	}
	text := raScopeRead(t, opt)
	for _, o := range dolphinSpeedTable(dolphinSpeedFastest) {
		if o.OnlyIfStale {
			continue // written only where the options file still holds an old value
		}
		if got, _ := raConfigGet(text, o.Key); !raValueEqual(got, o.Value) {
			t.Errorf("the first launch left %s = %q, want the level's %q", o.Key, got, o.Value)
		}
	}
	if got, _ := raConfigGet(text, "dolphin_vi_skip"); raValueEqual(got, "enabled") {
		t.Errorf("the first launch left VI Skip on; no shipped level may skip VI updates")
	}
	if n := raScopeRestoreNow(t); n == 0 {
		t.Fatal("the first launch wrote settings but the restore restored nothing")
	}
	if left := raScopeRead(t, opt); strings.TrimSpace(left) != "" {
		t.Errorf("after the launch %s holds\n%s\nwant no settings left", opt, left)
	}
}

// productionLaunchSteps drives the writers that run before a library launch
// starts its emulator, in launchLibraryGame's order: the built-in RetroArch
// writers, then every registered prepare hook (gameLaunchRunPrepares), then
// the ones after them. The gates, the download/defer steps and the process
// start are not here: they do not touch the emulator's settings for the card
// these tests build.
func productionLaunchSteps(launcher string, game libraryGame) {
	// The production sequence itself, not a copy of it: launchLibraryGameRun
	// calls this same function before it builds the command.
	gameLaunchPrepareAll(launcher, game)
}

// TestPS2SpeedSurvivesTheWholeLaunchPath runs every production writer before
// the core starts, not only the speed hooks, and reads the file ARMSX2 would
// read at that moment. A player's own Core Options value (blending Full) and a
// CPU row set in JukaHub must still be there afterwards, and the file must go
// back to its pre-launch bytes once the launch ends.
func TestPS2SpeedSurvivesTheWholeLaunchPath(t *testing.T) {
	raScopeTestSetup(t)
	launcher, ps2Opt, dolphinOpt, _ := speedTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)

	ps2Text := speedTestOptionText(t, "armsx2_")
	ps2Text, _ = raConfigSet(ps2Text, "armsx2_blending_accuracy", "Full")
	ps2Text, _ = raConfigSet(ps2Text, "armsx2_ee_cycle_skip", "moderate")
	raScopeWrite(t, ps2Opt, ps2Text)
	// The core override is the last file RetroArch reads: a player's value
	// there wins over the .opt, and the launch writes into it only the keys it
	// already holds.
	override := ps2OverridePath(launcher)
	if override == "" {
		t.Fatal("no ARMSX2 core override path on this install")
	}
	raScopeWrite(t, override, "armsx2_ee_cycle_skip = \"maximum\"\nvideo_threaded = \"true\"\n")
	ps2Pre, dolphinPre, overridePre := raScopeRead(t, ps2Opt), raScopeRead(t, dolphinOpt), raScopeRead(t, override)

	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{
		ps2EEClockKey: "75%",
	}}}
	game := speedTestPS2Game(ps2Opt)

	productionLaunchSteps(launcher, game)

	text := raScopeRead(t, ps2Opt)
	level := emuSpeedLevelFor(appConfig, ps2SystemName)
	if level != emuSpeedFastest {
		t.Fatalf("Automatic picked %q on an A133P, want Fastest", level)
	}
	for _, o := range emuSpeedTableFor(ps2CoreName, level) {
		if o.Key == "armsx2_blending_accuracy" {
			continue // the player's own, below
		}
		if got, _ := raConfigGet(text, o.Key); !raValueEqual(got, o.Value) {
			t.Errorf("at the core's start %s = %q, want the level's %q", o.Key, got, o.Value)
		}
	}
	for key, want := range map[string]string{
		"armsx2_blending_accuracy": "Full", // the player's, in Core Options
		"armsx2_ee_cycle_rate":     "75%",  // the player's, in JukaHub
		"armsx2_ee_cycle_skip":     "moderate",
	} {
		if got, _ := raConfigGet(text, key); got != want {
			t.Errorf("at the core's start %s = %q, want the player's %q", key, got, want)
		}
	}
	if got := raScopeRead(t, dolphinOpt); got != dolphinPre {
		t.Errorf("the PS2 launch changed the GameCube core's options:\n%s", got)
	}
	// The override, read after the .opt: the player's cycle skip is untouched
	// there (so it wins at the core), and the launch's video_threaded is in it.
	overrideNow := raScopeRead(t, override)
	if got, _ := raConfigGet(overrideNow, "armsx2_ee_cycle_skip"); got != "maximum" {
		t.Errorf("the launch changed the player's core override: cycle skip = %q, want maximum", got)
	}
	if got, _ := raConfigGet(overrideNow, "video_threaded"); got != "false" {
		t.Errorf("the launch's video_threaded is not in the core override: %q", got)
	}

	// The core is up; RetroArch rewrites its config on exit and the launch's
	// scoped values are put back after it. The core's start snapshot above is
	// what mattered; what is left must be the player's own file again.
	if n := raScopeRestoreNow(t); n == 0 {
		t.Fatal("the launch wrote settings but the restore restored nothing")
	}
	// The renderer and Show FPS are the two keys ps2LaunchPrepare sets for
	// good (ps2RendererWrite, ps2ShowFPSWrite), so the file is not byte-for-byte
	// what it was; every scoped key, and the player's own, must be back.
	restored := raScopeRead(t, ps2Opt)
	for afterKey, afterWant := range map[string]string{
		"armsx2_blending_accuracy": "Full",
		"armsx2_ee_cycle_skip":     "moderate",
		"armsx2_ee_cycle_rate":     "100%",
	} {
		if got, _ := raConfigGet(restored, afterKey); got != afterWant {
			t.Errorf("after the launch %s = %q, want %q", afterKey, got, afterWant)
		}
	}
	if got := raScopeRead(t, override); got != overridePre {
		t.Errorf("after the launch the core override is\n%q\nwant its pre-launch bytes\n%q", got, overridePre)
	}
	for _, o := range emuSpeedTableFor(ps2CoreName, level) {
		if o.Key == "armsx2_blending_accuracy" {
			continue
		}
		pre, had := raConfigGet(ps2Pre, o.Key)
		if !had {
			continue
		}
		if got, _ := raConfigGet(restored, o.Key); !raValueEqual(got, pre) {
			t.Errorf("after the launch %s = %q, want the core's pre-launch %q back", o.Key, got, pre)
		}
	}
}

// TestDolphinSpeedSurvivesTheWholeLaunchPath is the same for the GameCube:
// frame skipping set Off in JukaHub, a resolution chosen in Core Options, and
// the clock set in JukaHub, through every writer a launch runs.
func TestDolphinSpeedSurvivesTheWholeLaunchPath(t *testing.T) {
	raScopeTestSetup(t)
	launcher, ps2Opt, opt, _ := speedTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)

	dolphinText := speedTestOptionText(t, "dolphin_")
	dolphinText, _ = raConfigSet(dolphinText, "dolphin_efb_scale", "2")
	raScopeWrite(t, opt, dolphinText)
	ps2Pre, pre := raScopeRead(t, ps2Opt), raScopeRead(t, opt)

	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{
		dolphinClockKey:     "0.80",
		dolphinFrameskipKey: dolphinFrameskipOff,
	}}}
	game := speedTestGCGame(opt)

	productionLaunchSteps(launcher, game)

	text := raScopeRead(t, opt)
	for _, o := range dolphinSpeedTable(dolphinSpeedFastest) {
		if o.Key == "dolphin_vi_skip" || o.Key == "dolphin_efb_scale" || o.OnlyIfStale {
			continue // the player's own, below, or written only over an old value
		}
		if got, _ := raConfigGet(text, o.Key); !raValueEqual(got, o.Value) {
			t.Errorf("at the core's start %s = %q, want the level's %q", o.Key, got, o.Value)
		}
	}
	for key, want := range map[string]string{
		"dolphin_efb_scale":      "2", // the player's, in Core Options
		"dolphin_cpu_clock_rate": "0.80",
		"dolphin_vi_skip":        "disabled", // the player's row: Off
	} {
		if got, _ := raConfigGet(text, key); got != want {
			t.Errorf("at the core's start %s = %q, want the player's %q", key, got, want)
		}
	}
	if got := raScopeRead(t, ps2Opt); got != ps2Pre {
		t.Errorf("the GameCube launch changed the PS2 core's options:\n%s", got)
	}
	if n := raScopeRestoreNow(t); n == 0 {
		t.Fatal("the launch wrote settings but the restore restored nothing")
	}
	if got := raScopeRead(t, opt); got != pre {
		t.Errorf("after the launch the GameCube options are\n%q\nwant the player's pre-launch bytes\n%q", got, pre)
	}
}

// ── Dolphin's VI Skip, as the core decides it ────────────────────────────
//
// The decision is the libretro core's own, at the commit the declarations come
// from. Source/Core/Core/CoreTiming.cpp:
//
//	UpdateVISkip(): const DT vi_fallback = min(m_max_variance, m_max_fallback);
//	                m_throttle_disable_vi_int = target_time < current_time - vi_fallback / 2;
//	GetVISkip():    m_throttle_disable_vi_int && g_ActiveConfig.bVISkip && !WantsDeterminism()
//	Throttle():     when the core is more than m_max_fallback behind, the
//	                reference time is pushed forward, which caps the lag there.
//
// Source/Core/Core/Config/MainSettings.cpp defaults Main.MaxFallback to 100 ms
// and Main.TimingVariance to 40 ms. A frame budget is 60 Hz. What this is not:
// the core. No GameCube instruction runs and no frame is drawn; the workload
// below stands in for a game's frame times and for the VI work a skipped update
// does not run.
const (
	dolphinMaxFallbackMs    = 100.0
	dolphinTimingVarianceMs = 40.0
	dolphinFrameBudgetMs    = 1000.0 / 60.0
	dolphinVIWorkMs         = 5.0
)

// dolphinVISkipEngaged is GetVISkip() for a lag in milliseconds: behind by more
// than half the smaller of the two timing allowances.
func dolphinVISkipEngaged(lagMs float64, viSkip bool) bool {
	if !viSkip {
		return false
	}
	fallback := dolphinTimingVarianceMs
	if dolphinMaxFallbackMs < fallback {
		fallback = dolphinMaxFallbackMs
	}
	return lagMs > fallback/2
}

// simulateDolphinVISkip runs frames (each the emulation work in ms) through the
// decision: a frame whose VI update is skipped does no VI work and presents
// nothing; the lag is what the core is behind, capped by Throttle's relax step.
func simulateDolphinVISkip(viSkip bool, frames []float64) (engaged []bool, presented int, maxLag float64) {
	engaged = make([]bool, len(frames))
	lag := 0.0
	for i, work := range frames {
		skip := dolphinVISkipEngaged(lag, viSkip)
		engaged[i] = skip
		if skip {
			work -= dolphinVIWorkMs
		} else {
			presented++
		}
		lag += work - dolphinFrameBudgetMs
		if lag < 0 {
			lag = 0
		}
		if lag > dolphinMaxFallbackMs {
			lag = dolphinMaxFallbackMs
		}
		if lag > maxLag {
			maxLag = lag
		}
	}
	return engaged, presented, maxLag
}

func repeatWork(ms float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = ms
	}
	return out
}

// emittedDolphinVISkip is the value the production launch path leaves in the
// core's options file for the GameCube frame-skipping row.
func emittedDolphinVISkip(t *testing.T, mode string) bool {
	t.Helper()
	launcher, _, opt, _ := speedTestInstall(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{
		dolphinFrameskipKey: mode,
	}}}
	// The whole launch, not the hook on its own: whatever runs after it must
	// not put the row back to the level's value.
	productionLaunchSteps(launcher, speedTestGCGame(opt))
	text := raScopeRead(t, opt)
	value, ok := raConfigGet(text, "dolphin_vi_skip")
	if !ok {
		t.Fatalf("the launch wrote no VI Skip:\n%s", text)
	}
	raScopeRestoreNow(t)
	return raValueEqual(value, "enabled")
}

func TestDolphinVISkipEngagesAndBacksOff(t *testing.T) {
	// The core's threshold: half of min(100 ms, 40 ms).
	if dolphinVISkipEngaged(19.9, true) {
		t.Error("VI Skip engaged with less than 20 ms of lag")
	}
	if !dolphinVISkipEngaged(20.1, true) {
		t.Error("VI Skip stayed off with more than 20 ms of lag")
	}
	if dolphinVISkipEngaged(500, false) {
		t.Error("VI Skip engaged with the core option off")
	}

	// The production launch emits both states.
	raScopeTestSetup(t)
	if !emittedDolphinVISkip(t, dolphinFrameskipOn) {
		t.Fatal("the frame-skipping row On did not reach the core as enabled")
	}
	if emittedDolphinVISkip(t, dolphinFrameskipOff) {
		t.Fatal("the frame-skipping row Off did not reach the core as disabled")
	}

	// The measurement the app really takes: RetroArch's own frame-timing line
	// in the log a launch writes, read with the production parser and judged
	// by the production full-speed rule (shaderSpeedFullShare). 45 fps is a
	// game that cannot hold 60; 60 is headroom.
	lateLog := "[INFO] [Video]: Average monitor Hz: 45.000000 Hz. (2.0 % frame time deviation, 2048 samples).\n"
	reading, found := shaderSpeedParseLog(lateLog)
	lateFPS, lateTarget, lateWhy := shaderSpeedLogFPS(reading, found, 60)
	if lateWhy != "" || lateFPS <= 0 {
		t.Fatalf("the production parser read the late log as %q (%.1f fps)", lateWhy, lateFPS)
	}
	if lateFPS >= lateTarget*shaderSpeedFullShare {
		t.Fatalf("the production rule calls %.1f of %.0f fps full speed", lateFPS, lateTarget)
	}
	fullLog := "[INFO] [Video]: Average monitor Hz: 60.000000 Hz. (1.0 % frame time deviation, 2048 samples).\n"
	reading, found = shaderSpeedParseLog(fullLog)
	fullFPS, fullTarget, fullWhy := shaderSpeedLogFPS(reading, found, 60)
	if fullWhy != "" || fullFPS < fullTarget*shaderSpeedFullShare {
		t.Fatalf("the production rule does not call %.1f of %.0f fps full speed (%q)", fullFPS, fullTarget, fullWhy)
	}

	heavy := repeatWork(1000/lateFPS, 180) // the frame time that measured 45 fps
	light := repeatWork(1000/fullFPS, 180) // the frame time that measured 60
	mixed := append(append([]float64(nil), heavy...), light...)

	engaged, presented, maxLag := simulateDolphinVISkip(true, mixed)
	if maxLag > dolphinMaxFallbackMs {
		t.Errorf("the lag ran to %.1f ms, past the core's own %.0f ms relax cap", maxLag, dolphinMaxFallbackMs)
	}
	early := 0
	for _, e := range engaged[:len(heavy)] {
		if e {
			early++
		}
	}
	if early == 0 {
		t.Fatal("VI Skip never engaged while the frames were late")
	}
	if presented >= len(mixed) {
		t.Errorf("every one of %d frames was presented while late, so no work was dropped", len(mixed))
	}
	late := 0
	for _, e := range engaged[len(heavy)+60:] {
		if e {
			late++
		}
	}
	if late != 0 {
		t.Errorf("VI Skip was still skipping %d of the last %d frames with headroom", late, len(light)-60)
	}

	// With the option off, the same late frames present every one: nothing is
	// dropped, which is what a game that froze with skipping on needs.
	offEngaged, offPresented, _ := simulateDolphinVISkip(false, heavy)
	if offPresented != len(heavy) {
		t.Errorf("with VI Skip off only %d of %d late frames were presented", offPresented, len(heavy))
	}
	for i, e := range offEngaged {
		if e {
			t.Fatalf("with VI Skip off frame %d was skipped", i)
		}
	}
}
