package main

// dolphin_crash.go — a GameCube or Wii game that crashed in Dolphin gets the
// trades JukaHub made for it handed back, for that game only.
//
// The GameCube speed levels exist because the A133P cannot play GameCube games
// at full speed (dolphin_speed.go). Three of their trades can cost more than
// frames, and Dolphin's own documentation warns about each: Fastest skips the
// emulated CPU's reads of the GPU's picture (dolphin_efb_access_enable — a game
// that reads the screen, a scan visor or a targeting reticle, can glitch or
// crash without it), every level defers the GPU's copies back to
// RAM (dolphin_defer_efb_copies — a game that copies a frame and reads it later
// can read the wrong one), and VI Skip (dolphin_vi_skip), which Dolphin says
// "can cause freezes and compatibility issues" (the levels write it off, and
// this fallback keeps it off for a game they were on for). The half-clock
// trade (dolphin_cpu_clock_rate) was dropped from Fastest: it breaks
// timing-sensitive games. A crash is reported
// as the game "crashing and restarting" the handheld, and nothing on screen says
// a JukaHub setting had anything to do with it: the trades live in RetroArch's
// Core Options, not in JukaHub's own settings.
//
// So a start in Dolphin that a fatal signal ended gets those four back at
// Dolphin's own values, for that game, in the game's own options file
// (config/dolphin-emu/<game>.opt). Every GameCube speed level leaves a game's
// own options alone from then on (dolphinSpeedGameFile), and the rest of the
// level is copied in beside them, so the game still gets the settings that cost
// no game its picture — background shaders, Dolphin's CPU on a thread of its
// own beside its GPU's (dual core: all the cores it can use), duplicate frames
// not presented. A second crash with that file in place says
// the trades were not the cause, and the card says where to look instead.
//
// Only a signal that is the program's own counts: SIGABRT, SIGBUS or SIGSEGV.
// SIGILL is a build for another CPU (gamediag_crash.go names that one), a
// SIGKILL is the system taking the game's memory back, and a crash while
// JukaHub was taking the screen for its in-game menu is that stop's doing
// (ps2_video.go makes the same distinction for ARMSX2).
//
// A RetroArch that keeps one options file for every game (global_core_options
// on, and every build before 1.9) has no per-game file to write: the card says
// which two core options to set instead, and nothing on the card is changed
// silently.

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// dolphinCrashMinRun is how long a start must have run for its crash to
	// be one of these trades': a game that ends in its first second never
	// got far enough to read the screen or the clock, and its cause is a
	// file, a library or the build (gamediag.go).
	dolphinCrashMinRun = 2 * time.Second
	// dolphinCrashTakenWindow is how long after JukaHub takes a game's screen
	// a crash still counts as that take's doing: the reaper notices a dead
	// game within a second, and the grab and the stop come right after it.
	dolphinCrashTakenWindow = 4 * time.Second
)

// errDolphinGlobalOptions is a RetroArch that keeps one core-options file for
// every game: there is no per-game file for JukaHub to give this one.
var errDolphinGlobalOptions = errors.New("RetroArch keeps one core options file for every game (global_core_options)")

// dolphinCrashAccuracyOpts are the four trades a crash hands back, at the
// values Dolphin itself uses. Old is the spelling of a build from before the
// 2025 rebase (dolphin_speed.go follows the file's spelling the same way).
var dolphinCrashAccuracyOpts = []dolphinSpeedOpt{
	// The console's CPU reads the GPU's picture again.
	{Key: "dolphin_efb_access_enable", Value: "enabled"},
	// VI Skip off: Dolphin's own warning is that it can freeze a game.
	{Key: "dolphin_vi_skip", Value: "disabled"},
	// The GPU's copies are exact and in time again.
	{Key: "dolphin_defer_efb_copies", Value: "disabled"},
	// ...and the copy a game reads back is made again.
	{Key: "dolphin_efb_to_vram", Value: "disabled"},
	// The emulated CPU at the console's own clock.
	{Key: "dolphin_cpu_clock_rate", Value: "1.00", Old: "100%"},
}

// dolphinCrashSignal reports whether sig is a crash these trades are worth
// handing back for: the program's own end, not a stop, an out-of-memory kill
// or a build carrying another CPU's instructions.
func dolphinCrashSignal(sig int) bool {
	switch sig {
	case 6, 7, 11: // SIGABRT, SIGBUS, SIGSEGV
		return true
	}
	return false
}

// dolphinCrashTable is level's table with the accuracy trades restored. Dual
// core stays: what this hands back is the game that crashed, and the one thread
// a core from before its dual-core fix needs is written by the launch itself,
// for that launch only (dolphinSpeedPrepare) — a game's own file must not keep
// it once a fixed core is in place, or that game would run on one core for good.
// Pure.
func dolphinCrashTable(level string) []dolphinSpeedOpt {
	out := slices.Clone(dolphinSpeedTable(level))
	for _, acc := range dolphinCrashAccuracyOpts {
		replaced := false
		for i := range out {
			if out[i].Key == acc.Key {
				out[i], replaced = acc, true
			}
		}
		if !replaced {
			out = append(out, acc)
		}
	}
	return out
}

// dolphinCrashHeld reports whether an options file already holds the restored
// accuracy: the emulated CPU reading the GPU's picture at its own clock. Pure.
func dolphinCrashHeld(text string) bool {
	access, ok := raConfigGet(text, "dolphin_efb_access_enable")
	if !ok || !raValueEqual(access, "enabled") {
		return false
	}
	clock, ok := raConfigGet(text, "dolphin_cpu_clock_rate")
	if !ok {
		return false
	}
	return raValueEqual(clock, "1.00") || raValueEqual(clock, "100%")
}

// dolphinCrashGameFile is the options file a crash fallback writes: the game's
// own (config/dolphin-emu/<game>.opt), which RetroArch reads before the core's.
// errDolphinGlobalOptions when this RetroArch reads one file for every game.
// Pure but for the config read.
func dolphinCrashGameFile(cfgPath, romPath string) (string, error) {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return "", err
	}
	cfg := string(raw)
	if global, ok := raConfigGet(cfg, "global_core_options"); !ok || raValueEqual(global, "true") {
		return "", errDolphinGlobalOptions
	}
	stem := strings.TrimSuffix(filepath.Base(romPath), filepath.Ext(romPath))
	if strings.TrimSpace(stem) == "" {
		return "", errors.New("the game file has no name to give its options")
	}
	return filepath.Join(raTuneMenuConfigDir(cfg, cfgPath), dolphinCoreConfigName, stem+".opt"), nil
}

// dolphinCrashWrite gives path table's options, and reports whether the file
// already held the restored accuracy (a second crash, then, was not the
// trades'). The values start from the level rather than from the file that
// was read before: what is written is JukaHub's speed set as it should have
// been for a game that crashed, whatever the core's own file held.
func dolphinCrashWrite(path string, table []dolphinSpeedOpt) (already bool, err error) {
	if raw, err := os.ReadFile(path); err == nil && dolphinCrashHeld(string(raw)) {
		return true, nil
	}
	values, _ := dolphinSpeedValues("", table)
	text := ""
	for _, v := range values {
		text, _ = raConfigSet(text, v.Key, v.Value)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	return false, AtomicWrite(path, []byte(text), 0o644)
}

// dolphinCrashAfterGame is the reaper's hook for a GameCube or Wii start in
// Dolphin that a fatal signal ended (gamediag.go's killed start): the crash-
// prone trades are handed back for that game, and the card says so. ok is
// false for every other start, for a game with options of its own (JukaHub's
// trades never ran for it) and for a driver that could not draw
// (dolphinAfterGame's own finding). Reaper goroutine.
func dolphinCrashAfterGame(game libraryGame, launcher, logPath string, sig int, stopped bool, ran time.Duration) (issue launchIssue, ok bool) {
	if dolphinSoC() == "" || stopped || !dolphinLauncherPlays(launcher, game.System) || !dolphinCrashSignal(sig) {
		return launchIssue{}, false
	}
	if ran < dolphinCrashMinRun || gaScreenTakenWithin(dolphinCrashTakenWindow) {
		return launchIssue{}, false
	}
	// RetroArch's video driver failing to draw for Dolphin is that finding's,
	// and its fix is the other driver, not Dolphin's options (dolphin_video.go).
	if strings.TrimSpace(logPath) != "" && dolphinVideoFailureIn(logPath) != "" {
		return launchIssue{}, false
	}
	level := dolphinSpeedLevel(appConfig)
	if level == dolphinSpeedOwn {
		return launchIssue{}, false // JukaHub wrote no trade for this launch
	}
	targets := raScopeTargets(raLaunchCandidates(launcher, raTuneCandidates()))
	if len(targets) == 0 {
		return launchIssue{}, false
	}
	if opt := raTuneCoreOptionFile(targets[0], dolphinCoreName, game.Path); opt != "" && dolphinSpeedGameFile(opt) {
		// The game's own options ran, exactly as the player left them:
		// JukaHub's trades are not what this crash can be.
		return launchIssue{}, false
	}
	path, err := dolphinCrashGameFile(targets[0], game.Path)
	if errors.Is(err, errDolphinGlobalOptions) {
		return launchIssue{
			Level: int(gameDiagLikely),
			Title: "GameCube: this game crashed in Dolphin",
			Detail: "It ended on signal " + strconv.Itoa(sig) + " (" + gameDiagSignalName(sig) + "). JukaHub's GameCube speed settings skip the console's reads of the GPU's picture, defer its frame-buffer copies and keep those copies out of VRAM in Fastest, and Dolphin's own documentation says the read-back and copy trades can break a game that uses its screen; a game that reads the screen or its own frame buffer can crash on them. " +
				"This RetroArch keeps one set of core options for every game, so this one cannot be given its own: open RetroArch's Quick Menu → Core Options in this game and set EFB Access from CPU to enabled, Defer EFB Copies to disabled, Disable EFB to VRAM to disabled, VI Skip to disabled and CPU Clock Rate to 100%, then start it again.",
		}, true
	}
	if err != nil || path == "" {
		logWarn("emulators", "GameCube: could not give %s its own Dolphin options after the crash: %v", game.Title, err)
		return launchIssue{}, false
	}
	already, err := dolphinCrashWrite(path, dolphinCrashTable(level))
	if err != nil {
		logWarn("emulators", "GameCube: could not write %s after the crash: %v", path, err)
		return launchIssue{}, false
	}
	if already {
		logInfo("emulators", "GameCube: %s crashed again with Dolphin's speed trades off (%s)", game.Title, filepath.Base(path))
		return launchIssue{
			Level: int(gameDiagLikely),
			Title: "This game crashed again with Dolphin's speed settings off",
			Detail: "Dolphin reads this game's own options file (" + path + ") with the trades that can crash a game put back to Dolphin's values — the console's CPU reading the GPU's picture, its frame-buffer copies in time, VI Skip off, its clock at 100% — and the game still ended on signal " +
				strconv.Itoa(sig) + " (" + gameDiagSignalName(sig) + "). So those settings are not what stops it: the game file, this Dolphin build or the GPU driver is. Try another Dolphin build (Emulators → Dolphin → A looks for a newer one), and if a second build ends the same way, another emulator for this game (Game options → Emulator).",
		}, true
	}
	logInfo("emulators", "GameCube: %s ended on signal %d; the crash-prone trades are off for this game (%s)", game.Title, sig, filepath.Base(path))
	return launchIssue{
		Level: int(gameDiagLikely),
		Title: "Dolphin's crash-prone speed settings are off for this game",
		Detail: "The game ended on signal " + strconv.Itoa(sig) + " (" + gameDiagSignalName(sig) + ") while JukaHub's GameCube speed settings were in place: Fastest skips the console's reads of the GPU's picture. A game that reads the screen — a scan visor, a targeting reticle, a picture it takes — can hang or crash without it. " +
			"This game now has its own Dolphin options (" + path + ") with those, VI Skip and the deferred frame-buffer copies back at Dolphin's values, and the settings that cost no game its picture kept, so it starts the same way again with the trades off. Start it again; delete that file (or change the values in RetroArch's Core Options) to put everything back.",
	}, true
}
