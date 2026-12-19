package main

// loadboost.go — "Faster game loading".
//
// Two kinds of wait sit between picking a game and playing it:
//
//   - the emulator's own load: Dolphin's disc reads at 1x and the GameCube
//     BIOS animation (and the Wii menu for a disc-based Wii game), and
//     ARMSX2's PS2 BIOS intro. None of them is game data the player wants
//     to watch, and all of them run on a chip that has no time to spare for
//     them. "Faster game loading" (fastGameLoad, default on) has the launch
//     hook write those options for this launch only, put back when the
//     emulator exits (raScopeApply):
//       - Dolphin: dolphin_fast_disc_speed=enabled (the old "Speed Up Disc
//         Transfer" hack: the game waits less for disc reads),
//         dolphin_skip_gc_bios=enabled (no GameCube boot animation),
//         dolphin_disc_based_games_boot_to_wii_menu=disabled (a Wii disc
//         starts the game, not the Wii menu);
//       - ARMSX2: armsx2_fast_boot=enabled (the BIOS intro is skipped; a
//         game in its accurate-timing retry after a crash still gets the
//         intro, ps2AccuratePrepare writes its values after this).
//     Dolphin's Fastest, Extreme and Aggressive levels already turn fast
//     disc speed on, and skipping the GameCube BIOS and the PS2 intro is
//     already the cores' own default. Writing them at every launch keeps a
//     value a game or RetroArch saved at "off" from turning them back off,
//     and the Wii direct boot and the Fast level's fast disc reads are new.
//     A value the player chose in RetroArch's own options is kept, like the
//     speed tables (dolphinSpeedValues). Dolphin's "Dolphin's own" speed
//     level is left alone: it is the level that changes nothing. The options
//     are the same ones the compatibility boost writes (dolphinBoostOptions,
//     ps2BoostOptions), so a boosted game gets them even with this setting
//     off.
//
//   - the card read before the emulator can start the game. The warm-up
//     (gamewarm.go) and the start warm of Faster game starts (faststart.go)
//     already ask the emulator, core and ROM into the page cache. Disc
//     images (GameCube, Wii, PS2, Xbox) are hundreds of megabytes to
//     several gigabytes, so gameWarmPick used to skip them whole. It now
//     asks for the first fastLoadDiscHead bytes of the image instead (the
//     header, file table and first files a boot reads), within the same
//     160 MB budget and free-memory check.

import (
	"os/exec"
	"path/filepath"
)

func init() {
	gameLaunchRegisterStarted(fastLoadLaunchStarted)
}

// fastLoadLaunchStarted writes one launch line about loading for the
// consoles this touches, so the log says what a start asked for.
func fastLoadLaunchStarted(game libraryGame, launcher string, cmd *exec.Cmd) {
	reason := fastLoadReason(game.System)
	if reason == "" {
		return
	}
	if !fastLoadEnabled(appConfig) {
		logInfo("emulation", "faster game loading for %s: off (setting)", game.Label())
		return
	}
	if canonicalCompatSystem(game.System) != "PlayStation 2" && dolphinSpeedLevel(appConfig) == dolphinSpeedOwn {
		// The one speed level that changes nothing: the launch writes no
		// Dolphin load options, so the log must not say it did (the warm-up
		// still reads the disc image's head ahead).
		logInfo("emulation", "faster game loading for %s: Dolphin's own speed level, its own load settings", game.Label())
		return
	}
	logInfo("emulation", "faster game loading for %s: %s", game.Label(), reason)
}

const (
	fastLoadKey = "fastGameLoad" // Custom key, default on
	// fastLoadDiscHead is how much of a disc image larger than
	// gameWarmMaxROM the warm-up asks into the page cache. 48 MB covers the
	// boot files of the four disc systems several times over without
	// crowding the emulator's own memory on a 1 GB handheld.
	fastLoadDiscHead = int64(48 << 20)
)

// fastLoadEnabled is the setting; on unless switched off.
func fastLoadEnabled(c *Config) bool {
	if c == nil {
		return true
	}
	return customBool(c.Variables.Custom, fastLoadKey, true)
}

// fastLoadHead is the disc-image head the warm-up asks for at now: the
// fastLoadDiscHead when the setting is on, 0 (skip big images as before)
// when it is off. Pure apart from the config read.
func fastLoadHead(c *Config) int64 {
	if !fastLoadEnabled(c) {
		return 0
	}
	return fastLoadDiscHead
}

// fastLoadSupported reports whether "Faster game loading" can do anything on
// this device: the card warm-up (Linux) or the Dolphin and ARMSX2 launch
// hooks (the handheld's cores). Xbox is left out: hakuX loads its own discs
// and exposes no loading option JukaHub writes.
func fastLoadSupported() bool {
	return gameWarmSupported || dolphinSoC() != "" || ps2SoC() != ""
}

// fastLoadSettingsRow is "Faster game loading" in Settings → Games &
// emulators, beside "Faster game starts" and "Warm up games before launch".
func fastLoadSettingsRow() setRow {
	return setRow{
		ID: fastLoadKey, Label: "Faster game loading", Kind: setKindToggle,
		Detail: func(c *Config) string {
			if fastLoadEnabled(c) {
				return "On · skips the PS2 BIOS intro and the GameCube boot animation, boots Wii discs into the game, keeps Dolphin disc reads fast, and reads the start of big disc images ahead"
			}
			return "Off · the emulators' own load settings; big disc images are not read ahead"
		},
		Visible: func(*Config) bool { return fastLoadSupported() },
		Get:     fastLoadEnabled,
		Set: func(c *Config, on bool) {
			setStoreBool(c, fastLoadKey, on)
			setToast("Faster game loading: " + setOnOff(on))
		},
	}
}

// fastLoadDolphinOpts are the Dolphin loading options written at every
// GameCube and Wii launch while the setting is on. Defaults lists Dolphin's
// own values the options replace: a value the player chose in RetroArch's own
// options stays (dolphinSpeedValues), like the speed tables. A per-game
// options file of the player's own is still left alone (dolphinSpeedGameFile).
// Only used while fastLoadEnabled.
func fastLoadDolphinOpts() []dolphinSpeedOpt {
	return []dolphinSpeedOpt{
		{Key: "dolphin_fast_disc_speed", Value: "enabled", Defaults: []string{"disabled"}},
		{Key: "dolphin_skip_gc_bios", Value: "enabled", Defaults: []string{"disabled"}},
		{Key: "dolphin_disc_based_games_boot_to_wii_menu", Value: "disabled", Defaults: []string{"enabled"}},
	}
}

// fastLoadDolphinTable folds the loading options into a speed level's table:
// an option replaces a row with the same key (Fastest enables fast disc speed
// too) so each key is still written once. Pure.
func fastLoadDolphinTable(table []dolphinSpeedOpt) []dolphinSpeedOpt {
	extras := fastLoadDolphinOpts()
	byKey := make(map[string]dolphinSpeedOpt, len(extras))
	for _, x := range extras {
		byKey[x.Key] = x
	}
	out := make([]dolphinSpeedOpt, 0, len(table)+len(extras))
	placed := make(map[string]bool, len(extras))
	for _, o := range table {
		if x, ok := byKey[o.Key]; ok {
			if !placed[o.Key] {
				out = append(out, x)
				placed[o.Key] = true
			}
			continue
		}
		out = append(out, o)
	}
	for _, x := range extras {
		if !placed[x.Key] {
			out = append(out, x)
		}
	}
	return out
}

// fastLoadPS2Prepare writes ARMSX2's fast boot for this launch (the BIOS
// intro skipped) while the setting is on. It runs before ps2AccuratePrepare
// (ps2_video.go): a game in its accurate-timing retry after a crash gets its
// values after this, and its BIOS intro back. Main thread.
func fastLoadPS2Prepare(launcher, romPath string) {
	if !fastLoadEnabled(appConfig) {
		return
	}
	opt := ps2OptionsPath(launcher, romPath)
	if opt == "" {
		logInfo("emulators", "PS2: no RetroArch options file for faster loading; ARMSX2's own load settings this launch")
		return
	}
	values := []raScopeValue{{Key: "armsx2_fast_boot", Value: "enabled"}}
	if _, err := raScopeApply(opt, values); err != nil {
		logWarn("emulators", "PS2: cannot set faster loading in %s: %v", opt, err)
		return
	}
	logDebug("emulators", "PS2: faster loading for %s: BIOS intro skipped (armsx2_fast_boot = enabled)", filepath.Base(romPath))
}

// fastLoadReason is the one-line answer for the launch log about loading for
// a console: "" for a console no JukaHub loading option touches (Xbox: hakuX
// loads its own discs).
func fastLoadReason(system string) string {
	switch canonicalCompatSystem(system) {
	case "GameCube", "Wii":
		return "Dolphin fast disc speed, GameCube BIOS animation skipped, Wii discs boot the game"
	case "PlayStation 2":
		return "ARMSX2 fast boot (BIOS intro skipped)"
	}
	return ""
}
