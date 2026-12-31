package main

// frameskip_auto_test.go — the measured shortfall driving frameskip, through
// the production path.
//
// A libretro frontend cannot change a core option in a running core, so the
// mechanism is the loop across launches frameskip_auto.go describes: the app
// reads RetroArch's own frame-timing line (shaderSpeedParseLog and
// shaderSpeedLogFPS — the same reading the Shader speed row uses) when the game
// exits, and a late run flips that game's next launch to the core's frameskip
// lever, as hard as the shortfall asks (ARMSX2's cycle skip at mild, moderate
// or maximum; the GameCube has no automatic lever at all — Dolphin's VI Skip is
// what stops a game at its intro on this chip, so only the player's own row can
// turn it on), two full-speed runs take it back off.
// These tests drive that production code with synthetic logs and the whole
// production launch path, then run the core's own decision (modeled from the
// pinned Dolphin source, as in emuspeed_launch_path_test.go) on the value the
// launch wrote. What they do not cover: a real core, a real device, or real
// measured FPS.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// frameskipAutoTempStore points the record at a temporary file and returns it.
func frameskipAutoTempStore(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), frameskipAutoName)
	prev := frameskipAutoStore
	frameskipAutoStore = func() string { return path }
	t.Cleanup(func() { frameskipAutoStore = prev })
	return path
}

// frameskipAutoLog writes what RetroArch leaves in its log for a game it
// presented at fps, and returns its path.
func frameskipAutoLog(t *testing.T, fps float64) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "retroarch.log")
	text := "[INFO] [Video]: Average monitor Hz: " + strconv.FormatFloat(fps, 'f', 6, 64) +
		" Hz. (1.0 % frame time deviation, 2048 samples).\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// frameskipAutoMeasureRuns feeds n finished runs at fps through the
// production measurement entry point.
func frameskipAutoMeasureRuns(t *testing.T, game libraryGame, launcher string, fps float64, n int) {
	t.Helper()
	logPath := frameskipAutoLog(t, fps)
	for i := 0; i < n; i++ {
		frameskipAutoMeasure(game, launcher, logPath, 2*time.Minute)
	}
}

// TestGameCubeStartIsMeasuredWithoutALever: a GameCube start takes the
// command-port reading even though the governor writes nothing for it. The
// reading is the app's own instrumentation — the same GET_STATUS timing the
// PS2 lever uses — and it is how a title's intro FPS can be quoted at all.
func TestGameCubeStartIsMeasuredWithoutALever(t *testing.T) {
	raScopeTestSetup(t)
	launcher, _, opt, _ := speedTestInstall(t)
	frameskipAutoTempStore(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{
		dolphinSpeedSetting: dolphinSpeedFast,
	}}}
	game := speedTestGCGame(opt)
	if frameskipAutoAllowed(launcher, game) {
		t.Fatal("the GameCube gained an automatic lever; VI Skip must stay the player's row")
	}
	if !frameskipProbeWanted(launcher, game) {
		t.Fatal("a GameCube start through Dolphin is not measured, so its FPS is unavailable")
	}
	// A PC Dolphin start (a launcher that is not RetroArch) is not measured:
	// the probe times RetroArch's command port, which is not there.
	if frameskipProbeWanted("dolphin-emu", game) {
		t.Fatal("a non-RetroArch Dolphin launch is measured")
	}
}

// TestFrameskipGovernorNeverTurnsVISkipOnForAGameCubeGame: the governor has no
// GameCube lever. The game the report names runs at 1.9 FPS, and that is exactly
// the reading that used to turn Dolphin's VI Skip on for its next launch — VI
// Skip is a 20 ms threshold (CoreTiming.cpp), so every 535 ms frame was behind
// and the VI update a boot sequence waits on was dropped every frame, stopping
// the game at its intro. Late runs, severe runs included, must leave the core's
// options file with VI Skip written off, and the modeled core presents every
// frame because the option is off.
func TestFrameskipGovernorNeverTurnsVISkipOnForAGameCubeGame(t *testing.T) {
	raScopeTestSetup(t)
	launcher, _, opt, _ := speedTestInstall(t)
	frameskipAutoTempStore(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{
		dolphinSpeedSetting: dolphinSpeedFast,
	}}}
	game := speedTestGCGame(opt)
	for _, o := range dolphinSpeedTable(dolphinSpeedFast) {
		if o.Key == "dolphin_vi_skip" && !raValueEqual(o.Value, "disabled") {
			t.Fatalf("Fast carries VI Skip = %q; the level must write it off", o.Value)
		}
	}

	// 1.9 FPS: the mission's own reading. One run is enough for the PS2's
	// governor to engage its maximum; the GameCube must ignore it entirely.
	frameskipAutoMeasureRuns(t, game, launcher, 1.87, 1)
	frameskipAutoMeasureRuns(t, game, launcher, 45, frameskipAutoEngageRuns+1)
	if frameskipAutoEngaged(game.Path) {
		t.Fatal("the governor recorded a GameCube game for a frameskip lever")
	}
	pre := raScopeRead(t, opt)
	productionLaunchSteps(launcher, game)
	applied := raScopeRead(t, opt)
	if strings.Contains(applied, `dolphin_vi_skip = "enabled"`) {
		t.Fatalf("a measured-late GameCube game's launch turned VI Skip on:\n%s", applied)
	}
	// The same late frames present every one with the option off, which is what
	// the boot sequence needs.
	lateFrames := repeatWork(1000.0/1.87, 180)
	_, presented, _ := simulateDolphinVISkip(false, lateFrames)
	if presented != len(lateFrames) {
		t.Errorf("with VI Skip off %d of %d frames were presented, want all", presented, len(lateFrames))
	}
	if n := raScopeRestoreNow(t); n == 0 {
		t.Fatal("the launch wrote settings but the restore restored nothing")
	}
	if got := raScopeRead(t, opt); got != pre {
		t.Errorf("after the launch the options are\n%q\nwant the pre-launch bytes\n%q", got, pre)
	}
}

// TestFrameskipGovernorTurnsPS2CycleSkipOnAndBacksOff: ARMSX2 has no adaptive
// frameskip, so the measured shortfall engages its gentlest cycle skip for the
// next launch and the headroom takes it back to the core's own disabled.
func TestFrameskipGovernorTurnsPS2CycleSkipOnAndBacksOff(t *testing.T) {
	raScopeTestSetup(t)
	launcher, opt, dolphinOpt, _ := speedTestInstall(t)
	frameskipAutoTempStore(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = clockConfig(raTuneConsoleKey(ps2SystemName, "speed"), emuSpeedFast)
	game := speedTestPS2Game(opt)
	pre, dolphinPre := raScopeRead(t, opt), raScopeRead(t, dolphinOpt)

	frameskipAutoMeasureRuns(t, game, launcher, 40, frameskipAutoEngageRuns)
	if !frameskipAutoEngaged(game.Path) {
		t.Fatalf("%d runs at 40 fps did not engage frameskip", frameskipAutoEngageRuns)
	}
	productionLaunchSteps(launcher, game)
	text := raScopeRead(t, opt)
	if got, _ := raConfigGet(text, "armsx2_ee_cycle_skip"); got != ps2CycleSkipForLevel(1) {
		t.Fatalf("the late PS2 game's launch left cycle skip = %q, want %q", got, ps2CycleSkipForLevel(1))
	}
	if got := raScopeRead(t, dolphinOpt); got != dolphinPre {
		t.Errorf("the PS2 launch changed the GameCube core's options:\n%s", got)
	}
	if n := raScopeRestoreNow(t); n == 0 {
		t.Fatal("the launch wrote settings but the restore restored nothing")
	}
	// The renderer and Show FPS are the two keys ps2LaunchPrepare keeps
	// (ps2RendererWrite, ps2ShowFPSWrite); every scoped key must be back.
	restored := raScopeRead(t, opt)
	for _, o := range emuSpeedTableFor(ps2CoreName, emuSpeedLevelFor(appConfig, ps2SystemName)) {
		if before, had := raConfigGet(pre, o.Key); had {
			if got, _ := raConfigGet(restored, o.Key); !raValueEqual(got, before) {
				t.Errorf("after the launch %s = %q, want the core's pre-launch %q back", o.Key, got, before)
			}
		}
	}
	if got, _ := raConfigGet(restored, "armsx2_ee_cycle_skip"); got != ps2CycleSkipOff {
		t.Errorf("after the launch cycle skip = %q, want %q back", got, ps2CycleSkipOff)
	}

	frameskipAutoMeasureRuns(t, game, launcher, 60, frameskipAutoReleaseRuns)
	if frameskipAutoEngaged(game.Path) {
		t.Fatalf("%d runs at 60 fps did not back frameskip off", frameskipAutoReleaseRuns)
	}
	productionLaunchSteps(launcher, game)
	text = raScopeRead(t, opt)
	if got, _ := raConfigGet(text, "armsx2_ee_cycle_skip"); got != ps2CycleSkipOff {
		t.Fatalf("after headroom the PS2 launch left cycle skip = %q, want the core's own %q", got, ps2CycleSkipOff)
	}
	raScopeRestoreNow(t)
}

// TestFrameskipGovernorNeverOverridesThePlayersOwnChoice: a non-default row is
// not measured against and not replaced — the late game launches with exactly
// the player's value, on both cores.
func TestFrameskipGovernorNeverOverridesThePlayersOwnChoice(t *testing.T) {
	raScopeTestSetup(t)
	launcher, ps2Opt, dolphinOpt, _ := speedTestInstall(t)
	frameskipAutoTempStore(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{
		dolphinSpeedSetting: dolphinSpeedFast,
		dolphinFrameskipKey: dolphinFrameskipOff,
		ps2CycleSkipKey:     "maximum",
	}}}
	gc := speedTestGCGame(dolphinOpt)
	ps2 := speedTestPS2Game(ps2Opt)

	lateGC := frameskipAutoLog(t, 45)
	latePS2 := frameskipAutoLog(t, 40)
	for i := 0; i < frameskipAutoEngageRuns+2; i++ {
		frameskipAutoMeasure(gc, launcher, lateGC, 2*time.Minute)
		frameskipAutoMeasure(ps2, launcher, latePS2, 2*time.Minute)
	}
	if frameskipAutoEngaged(gc.Path) || frameskipAutoEngaged(ps2.Path) {
		t.Fatalf("the governor recorded a game whose frameskip row is the player's own")
	}

	dolphinPre, ps2Pre := raScopeRead(t, dolphinOpt), raScopeRead(t, ps2Opt)
	productionLaunchSteps(launcher, gc)
	vmode := raScopeRead(t, dolphinOpt)
	productionLaunchSteps(launcher, ps2)
	pmode := raScopeRead(t, ps2Opt)

	if got, _ := raConfigGet(vmode, "dolphin_vi_skip"); !raValueEqual(got, "disabled") {
		t.Errorf("the player's Off became %q", got)
	}
	if got, _ := raConfigGet(pmode, "armsx2_ee_cycle_skip"); got != "maximum" {
		t.Errorf("the player's maximum cycle skip became %q", got)
	}
	raScopeRestoreNow(t)
	if got := raScopeRead(t, dolphinOpt); got != dolphinPre {
		t.Errorf("the GameCube file did not come back:\n%q", got)
	}
	// The PS2 file keeps the renderer and Show FPS ps2LaunchPrepare sets for
	// good; the scoped keys are back.
	restored := raScopeRead(t, ps2Opt)
	for _, key := range []string{"armsx2_ee_cycle_skip", "armsx2_ee_cycle_rate"} {
		if before, had := raConfigGet(ps2Pre, key); had {
			if got, _ := raConfigGet(restored, key); !raValueEqual(got, before) {
				t.Errorf("after the launch %s = %q, want the pre-launch %q back", key, got, before)
			}
		}
	}
}

// TestFrameskipGovernorNeedsARealLateReading: a short run, a log without
// RetroArch's estimate, and a threaded-video log (which says it has none) all
// leave the record alone. Driven through the PS2 — the only console the
// governor still has a lever for — so the check is about the reading, not about
// a console that never engages.
func TestFrameskipGovernorNeedsARealLateReading(t *testing.T) {
	raScopeTestSetup(t)
	launcher, opt, _, _ := speedTestInstall(t)
	frameskipAutoTempStore(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = clockConfig(raTuneConsoleKey(ps2SystemName, "speed"), emuSpeedFast)
	game := speedTestPS2Game(opt)
	late := frameskipAutoLog(t, 30)

	for i := 0; i < frameskipAutoEngageRuns+2; i++ {
		frameskipAutoMeasure(game, launcher, late, 5*time.Second) // too short
	}
	noLine := filepath.Join(t.TempDir(), "no-line.log")
	if err := os.WriteFile(noLine, []byte("[INFO] [Core]: Starting\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	threaded := filepath.Join(t.TempDir(), "threaded.log")
	if err := os.WriteFile(threaded, []byte("Monitor FPS estimation is disabled for threaded video.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < frameskipAutoEngageRuns+2; i++ {
		frameskipAutoMeasure(game, launcher, noLine, 2*time.Minute)
		frameskipAutoMeasure(game, launcher, threaded, 2*time.Minute)
	}
	if frameskipAutoEngaged(game.Path) {
		t.Fatal("a reading the app cannot trust engaged frameskip")
	}
}

// TestFrameskipWantedLevelFollowsTheShortfall: the level a reading asks for,
// and the PS2's own spelling of each.
func TestFrameskipWantedLevelFollowsTheShortfall(t *testing.T) {
	cases := []struct {
		fps, target float64
		want        int
	}{
		{60, 60, 0},
		{59, 60, 0},   // 98.3% of the rate: full speed
		{40, 60, 1},   // 66.7%: a dip
		{35.9, 60, 2}, // 59.8%, just under the moderate share
		{30, 60, 2},   // 50%
		{17.9, 60, 3}, // 29.8%, just under the maximum share
		{2.39, 60, 3}, // the mission's reading
		{0, 60, 0},
		{40, 0, 0},
	}
	for _, c := range cases {
		if got := frameskipAutoWantedLevel(c.fps, c.target); got != c.want {
			t.Errorf("frameskipAutoWantedLevel(%v, %v) = %d, want %d", c.fps, c.target, got, c.want)
		}
	}
	for level, want := range map[int]string{0: ps2CycleSkipOff, 1: "mild", 2: "moderate", 3: "maximum", 9: "maximum"} {
		if got := ps2CycleSkipForLevel(level); got != want {
			t.Errorf("ps2CycleSkipForLevel(%d) = %q, want %q", level, got, want)
		}
	}
}

// TestFrameskipGovernorEngagesMaximumOnASevereFirstRun: a game measured far
// below its rate (2.39 of 60 FPS) is not a loading scene: one run engages the
// lever, and the PS2 gets the core's maximum cycle skip on its next start. Two
// full-speed runs still take it back off.
func TestFrameskipGovernorEngagesMaximumOnASevereFirstRun(t *testing.T) {
	raScopeTestSetup(t)
	launcher, opt, _, _ := speedTestInstall(t)
	frameskipAutoTempStore(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = clockConfig(raTuneConsoleKey(ps2SystemName, "speed"), emuSpeedFast)
	game := speedTestPS2Game(opt)

	frameskipAutoMeasureRuns(t, game, launcher, 2.39, 1)
	if got := frameskipAutoLevel(game.Path); got != frameskipAutoLevels {
		t.Fatalf("one run at 2.39 of 60 FPS recorded level %d, want %d", got, frameskipAutoLevels)
	}
	productionLaunchSteps(launcher, game)
	if got, _ := raConfigGet(raScopeRead(t, opt), "armsx2_ee_cycle_skip"); got != "maximum" {
		t.Fatalf("the severe game's launch left cycle skip = %q, want maximum", got)
	}
	raScopeRestoreNow(t)
	// The renderer and Show FPS are the two keys ps2LaunchPrepare keeps;
	// the cycle skip is scoped and comes back.
	if got, _ := raConfigGet(raScopeRead(t, opt), "armsx2_ee_cycle_skip"); got != ps2CycleSkipOff {
		t.Errorf("after the launch cycle skip = %q, want %q back", got, ps2CycleSkipOff)
	}

	frameskipAutoMeasureRuns(t, game, launcher, 60, frameskipAutoReleaseRuns)
	if got := frameskipAutoLevel(game.Path); got != 0 {
		t.Fatalf("%d runs at 60 FPS left level %d, want 0", frameskipAutoReleaseRuns, got)
	}
	productionLaunchSteps(launcher, game)
	if got, _ := raConfigGet(raScopeRead(t, opt), "armsx2_ee_cycle_skip"); got != ps2CycleSkipOff {
		t.Fatalf("after headroom the launch left cycle skip = %q, want %q", got, ps2CycleSkipOff)
	}
	raScopeRestoreNow(t)
}

// TestFrameskipGovernorEscalatesAsTheShortfallGrows: a dip still needs two runs
// (and gets the gentlest skip), while a later, worse run asks for more at once.
func TestFrameskipGovernorEscalatesAsTheShortfallGrows(t *testing.T) {
	raScopeTestSetup(t)
	launcher, opt, _, _ := speedTestInstall(t)
	frameskipAutoTempStore(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = clockConfig(raTuneConsoleKey(ps2SystemName, "speed"), emuSpeedFast)
	game := speedTestPS2Game(opt)

	frameskipAutoMeasureRuns(t, game, launcher, 40, 1)
	if got := frameskipAutoLevel(game.Path); got != 0 {
		t.Fatalf("one run at 40 of 60 FPS recorded level %d, want 0 until a second", got)
	}
	frameskipAutoMeasureRuns(t, game, launcher, 40, 1)
	if got := frameskipAutoLevel(game.Path); got != 1 {
		t.Fatalf("two runs at 40 of 60 FPS recorded level %d, want 1", got)
	}
	productionLaunchSteps(launcher, game)
	if got, _ := raConfigGet(raScopeRead(t, opt), "armsx2_ee_cycle_skip"); got != ps2CycleSkipForLevel(1) {
		t.Fatalf("the dip's launch left cycle skip = %q, want %q", got, ps2CycleSkipForLevel(1))
	}
	raScopeRestoreNow(t)

	frameskipAutoMeasureRuns(t, game, launcher, 15, 1)
	if got := frameskipAutoLevel(game.Path); got != frameskipAutoLevels {
		t.Fatalf("a later 15 of 60 FPS run recorded level %d, want %d", got, frameskipAutoLevels)
	}
	productionLaunchSteps(launcher, game)
	if got, _ := raConfigGet(raScopeRead(t, opt), "armsx2_ee_cycle_skip"); got != "maximum" {
		t.Fatalf("the worse game's launch left cycle skip = %q, want maximum", got)
	}
	raScopeRestoreNow(t)
}

// TestFrameskipGovernorTakesAnAlreadyMeasuredShortfallOnTheNextStart: a game
// JukaHub has already measured (the number its Shader speed row shows) gets the
// lever on its very next start, with no frameskip run recorded yet. A full-speed
// run after that is one release signal, not two, and the record then backs the
// lever off.
func TestFrameskipGovernorTakesAnAlreadyMeasuredShortfallOnTheNextStart(t *testing.T) {
	raScopeTestSetup(t)
	launcher, opt, _, _ := speedTestInstall(t)
	frameskipAutoTempStore(t)
	shaderPath := filepath.Join(t.TempDir(), "shader-speed.json")
	prevPath := shaderSpeedPath
	shaderSpeedPath = func() string { return shaderPath }
	t.Cleanup(func() { shaderSpeedPath = prevPath })
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = clockConfig(raTuneConsoleKey(ps2SystemName, "speed"), emuSpeedFast)
	game := speedTestPS2Game(opt)

	// The Shader speed row's own writer: the launch hook reads the store, never
	// the card.
	shaderSpeedSave(game.Path, shaderSpeedResult{
		Mode: "scanlines", FPS: 2.39, Target: 60, Available: true, Method: "frames", At: time.Now(),
	})
	if got := frameskipAutoLevel(game.Path); got != frameskipAutoLevels {
		t.Fatalf("a stored 2.39 of 60 FPS reading gave level %d, want %d", got, frameskipAutoLevels)
	}
	productionLaunchSteps(launcher, game)
	if got, _ := raConfigGet(raScopeRead(t, opt), "armsx2_ee_cycle_skip"); got != "maximum" {
		t.Fatalf("the already-measured game's launch left cycle skip = %q, want maximum", got)
	}
	raScopeRestoreNow(t)

	// The launch applied the lever from that reading, so the first full-speed
	// run is one of the two that take it back off, not the whole release.
	frameskipAutoMeasureRuns(t, game, launcher, 60, 1)
	if got := frameskipAutoLevel(game.Path); got != frameskipAutoLevels {
		t.Fatalf("one run at 60 FPS after the stored reading left level %d, want %d", got, frameskipAutoLevels)
	}
	frameskipAutoMeasureRuns(t, game, launcher, 60, 1)
	if got := frameskipAutoLevel(game.Path); got != 0 {
		t.Fatalf("two runs at 60 FPS after the stored reading left level %d, want 0", got)
	}
}

// TestFrameskipGovernorReadsItsOwnFrameCountWhenTheLogHasNoEstimate: threaded
// video turns RetroArch's own frame-timing line off, but the governor's own
// frame count for the launch is the same measurement and it takes that.
func TestFrameskipGovernorReadsItsOwnFrameCountWhenTheLogHasNoEstimate(t *testing.T) {
	raScopeTestSetup(t)
	launcher, opt, _, _ := speedTestInstall(t)
	frameskipAutoTempStore(t)
	shaderPath := filepath.Join(t.TempDir(), "shader-speed.json")
	prevPath := shaderSpeedPath
	shaderSpeedPath = func() string { return shaderPath }
	t.Cleanup(func() { shaderSpeedPath = prevPath })
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = clockConfig(raTuneConsoleKey(ps2SystemName, "speed"), emuSpeedFast)
	game := speedTestPS2Game(opt)
	// The page flips were counted while the game played; the log cannot say.
	shaderSpeedSave(frameskipProbeKey(game.Path), shaderSpeedResult{
		Mode: frameskipProbeMode, FPS: 12, Target: 60, Available: true, Method: "frames", At: time.Now(),
	})
	threaded := filepath.Join(t.TempDir(), "threaded.log")
	if err := os.WriteFile(threaded, []byte("Monitor FPS estimation is disabled for threaded video.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	frameskipAutoMeasure(game, launcher, threaded, 2*time.Minute)
	if got := frameskipAutoLevel(game.Path); got != frameskipAutoLevels {
		t.Fatalf("a threaded log and a stored 12 of 60 FPS reading gave level %d, want %d", got, frameskipAutoLevels)
	}
}

// TestFrameskipGovernorPrefersItsOwnFrameCountToALook: the governor's own
// probe is the newer measurement; a look's older full-speed reading must not
// hide a real shortfall. The probe has its own key, so the Shader speed row's
// reading for the look is still there.
func TestFrameskipGovernorPrefersItsOwnFrameCountToALook(t *testing.T) {
	frameskipAutoTempStore(t)
	shaderPath := filepath.Join(t.TempDir(), "shader-speed.json")
	prevPath := shaderSpeedPath
	shaderSpeedPath = func() string { return shaderPath }
	t.Cleanup(func() { shaderSpeedPath = prevPath })
	game := libraryGame{Path: filepath.Join(t.TempDir(), "probe.iso")}
	shaderSpeedSave(game.Path, shaderSpeedResult{
		Mode: "scanlines", FPS: 60, Target: 60, Available: true, Method: "frames", At: time.Now().Add(-time.Hour),
	})
	shaderSpeedSave(frameskipProbeKey(game.Path), shaderSpeedResult{
		Mode: frameskipProbeMode, FPS: 12, Target: 60, Available: true, Method: "frames", At: time.Now(),
	})
	if got := frameskipAutoLevel(game.Path); got != frameskipAutoLevels {
		t.Fatalf("a full-speed look and a newer 12 of 60 FPS probe gave level %d, want %d", got, frameskipAutoLevels)
	}
	if r, ok := shaderSpeedCached(game.Path); !ok || r.FPS != 60 {
		t.Fatalf("the look's own reading was replaced by the probe (%v, %v)", r.FPS, ok)
	}
}

// TestFrameskipGovernorLetsANewerLookBeatAnOlderProbe: the probe is not
// privileged over the Shader speed row; the newest reading wins.
func TestFrameskipGovernorLetsANewerLookBeatAnOlderProbe(t *testing.T) {
	frameskipAutoTempStore(t)
	shaderPath := filepath.Join(t.TempDir(), "shader-speed.json")
	prevPath := shaderSpeedPath
	shaderSpeedPath = func() string { return shaderPath }
	t.Cleanup(func() { shaderSpeedPath = prevPath })
	game := libraryGame{Path: filepath.Join(t.TempDir(), "older.iso")}
	shaderSpeedSave(frameskipProbeKey(game.Path), shaderSpeedResult{
		Mode: frameskipProbeMode, FPS: 2.39, Target: 60, Available: true, Method: "frames", At: time.Now().Add(-2 * time.Hour),
	})
	shaderSpeedSave(game.Path, shaderSpeedResult{
		Mode: "scanlines", FPS: 60, Target: 60, Available: true, Method: "frames", At: time.Now().Add(-time.Hour),
	})
	if got := frameskipAutoLevel(game.Path); got != 0 {
		t.Fatalf("an older 2.39 FPS probe and a newer full-speed look gave level %d, want 0", got)
	}
}

// TestFrameskipGovernorLetsAFreshReadingBeatAnOlderRecord: a short session
// writes a fresh reading but not a new record; the reading must still count.
func TestFrameskipGovernorLetsAFreshReadingBeatAnOlderRecord(t *testing.T) {
	path := frameskipAutoTempStore(t)
	shaderPath := filepath.Join(t.TempDir(), "shader-speed.json")
	prevPath := shaderSpeedPath
	shaderSpeedPath = func() string { return shaderPath }
	t.Cleanup(func() { shaderSpeedPath = prevPath })
	game := libraryGame{Path: filepath.Join(t.TempDir(), "fresh.iso")}
	raw, err := json.Marshal(map[string]frameskipAutoState{frameskipAutoKey(game.Path): {
		Engaged: false, FPS: 60, Target: 60, At: time.Now().Add(-time.Hour),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	shaderSpeedSave(frameskipProbeKey(game.Path), shaderSpeedResult{
		Mode: frameskipProbeMode, FPS: 2.39, Target: 60, Available: true, Method: "frames", At: time.Now(),
	})
	if got := frameskipAutoLevel(game.Path); got != frameskipAutoLevels {
		t.Fatalf("a one-hour-old released record and a fresh 2.39 of 60 FPS probe gave level %d, want %d", got, frameskipAutoLevels)
	}
}

// TestShaderSpeedNewRunKeepsItsOwnKey: the governor's probe is a quiet run
// stored under its own key; a look's run is kept under the ROM path.
func TestShaderSpeedNewRunKeepsItsOwnKey(t *testing.T) {
	rom := filepath.Join(t.TempDir(), "game.iso")
	probe := shaderSpeedNewRun(rom, frameskipProbeKey(rom), frameskipProbeMode, 7, true)
	if probe.rom != rom || probe.key != frameskipProbeKey(rom) || probe.mode != frameskipProbeMode || !probe.quiet || probe.port != 7 {
		t.Fatalf("the probe run lost its key or quiet flag: %+v", probe)
	}
	look := shaderSpeedNewRun(rom, rom, "scanlines", 7, false)
	if look.key != rom || look.quiet {
		t.Fatalf("a look's run is not kept under the ROM path: %+v", look)
	}
}

// TestFrameskipGovernorReadsARecordFromBeforeLevels: a record written by an
// earlier build has no level; its own numbers say how hard the lever should be.
func TestFrameskipGovernorReadsARecordFromBeforeLevels(t *testing.T) {
	path := frameskipAutoTempStore(t)
	game := libraryGame{Path: filepath.Join(t.TempDir(), "old-game.iso")}
	key := frameskipAutoKey(game.Path)
	for _, c := range []struct {
		fps  float64
		want int
	}{{2.39, frameskipAutoLevels}, {40, 1}} {
		raw, err := json.Marshal(map[string]frameskipAutoState{key: {Engaged: true, FPS: c.fps, Target: 60}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		if got := frameskipAutoLevel(game.Path); got != c.want {
			t.Errorf("an engaged record at %v of 60 FPS read as level %d, want %d", c.fps, got, c.want)
		}
	}
}
