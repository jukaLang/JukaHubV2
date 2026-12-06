package main

// frameskip_auto_test.go — the measured shortfall driving frameskip, through
// the production path.
//
// A libretro frontend cannot change a core option in a running core, so the
// mechanism is the loop across launches frameskip_auto.go describes: the app
// reads RetroArch's own frame-timing line (shaderSpeedParseLog and
// shaderSpeedLogFPS — the same reading the Shader speed row uses) when the game
// exits, and two late runs flip that game's next launch to the core's frameskip
// lever (Dolphin's VI Skip on; ARMSX2's cycle skip at "mild"), two full-speed
// runs take it back off. These tests drive that production code with synthetic
// logs and the whole production launch path, then run the core's own decision
// (modeled from the pinned Dolphin source, as in emuspeed_launch_path_test.go)
// on the value the launch wrote. What they do not cover: a real core, a real
// device, or real measured FPS.

import (
	"os"
	"path/filepath"
	"strconv"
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

// TestFrameskipGovernorTurnsVISkipOnForALateGameAndOffWithHeadroom: at GameCube
// speed Fast (whose table leaves VI Skip off), two measured-late runs make the
// next full production launch write dolphin_vi_skip = enabled; two full-speed
// runs put the file — and so the core — back to its own disabled. The modeled
// Dolphin rule then skips presentation in the late case and presents every
// frame in the headroom one.
func TestFrameskipGovernorTurnsVISkipOnForALateGameAndOffWithHeadroom(t *testing.T) {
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
		if o.Key == "dolphin_vi_skip" {
			t.Fatalf("Fast carries VI Skip by itself (%+v); this check would prove nothing", o)
		}
	}

	frameskipAutoMeasureRuns(t, game, launcher, 45, frameskipAutoEngageRuns)
	if !frameskipAutoEngaged(game.Path) {
		t.Fatalf("%d runs at 45 fps did not engage frameskip", frameskipAutoEngageRuns)
	}
	pre := raScopeRead(t, opt)
	productionLaunchSteps(launcher, game)
	text := raScopeRead(t, opt)
	viSkip, _ := raConfigGet(text, "dolphin_vi_skip")
	if !raValueEqual(viSkip, "enabled") {
		t.Fatalf("the late game's launch left VI Skip = %q, want enabled", viSkip)
	}
	lateFrames := repeatWork(1000.0/45.0, 180)
	_, latePresented, _ := simulateDolphinVISkip(viSkip == "enabled", lateFrames)
	if latePresented >= len(lateFrames) {
		t.Errorf("with VI Skip engaged %d of %d frames were presented, want fewer", latePresented, len(lateFrames))
	}
	if n := raScopeRestoreNow(t); n == 0 {
		t.Fatal("the launch wrote settings but the restore restored nothing")
	}
	if got := raScopeRead(t, opt); got != pre {
		t.Errorf("after the launch the options are\n%q\nwant the pre-launch bytes\n%q", got, pre)
	}

	frameskipAutoMeasureRuns(t, game, launcher, 60, frameskipAutoReleaseRuns)
	if frameskipAutoEngaged(game.Path) {
		t.Fatalf("%d runs at 60 fps did not back frameskip off", frameskipAutoReleaseRuns)
	}
	productionLaunchSteps(launcher, game)
	text = raScopeRead(t, opt)
	viSkip, _ = raConfigGet(text, "dolphin_vi_skip")
	if !raValueEqual(viSkip, "disabled") {
		t.Fatalf("after headroom the launch left VI Skip = %q, want the player's automatic level (off at Fast)", viSkip)
	}
	// With VI Skip off, the same late frames present every one: the back-off
	// gives the player their frames back (Dolphin slows down instead).
	_, presentedOff, _ := simulateDolphinVISkip(false, lateFrames)
	if presentedOff != len(lateFrames) {
		t.Errorf("with VI Skip off %d of %d frames were presented, want all", presentedOff, len(lateFrames))
	}
	raScopeRestoreNow(t)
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
	appConfig = &Config{}
	game := speedTestPS2Game(opt)
	pre, dolphinPre := raScopeRead(t, opt), raScopeRead(t, dolphinOpt)

	frameskipAutoMeasureRuns(t, game, launcher, 40, frameskipAutoEngageRuns)
	if !frameskipAutoEngaged(game.Path) {
		t.Fatalf("%d runs at 40 fps did not engage frameskip", frameskipAutoEngageRuns)
	}
	productionLaunchSteps(launcher, game)
	text := raScopeRead(t, opt)
	if got, _ := raConfigGet(text, "armsx2_ee_cycle_skip"); got != frameskipAutoPS2Value {
		t.Fatalf("the late PS2 game's launch left cycle skip = %q, want %q", got, frameskipAutoPS2Value)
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
// leave the record alone.
func TestFrameskipGovernorNeedsARealLateReading(t *testing.T) {
	raScopeTestSetup(t)
	launcher, _, opt, _ := speedTestInstall(t)
	frameskipAutoTempStore(t)
	clockTestHandheld(t, socA133P)
	clockTestLaunch(t)
	appConfig = &Config{Variables: Variables{Custom: map[string]interface{}{
		dolphinSpeedSetting: dolphinSpeedFast,
	}}}
	game := speedTestGCGame(opt)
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
