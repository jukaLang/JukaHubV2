package main

// sleep_autosave.go — the auto-save snapshot and wake guard around a sleep.
//
// The power key's sleep (powersleep.go) freezes the running game with SIGSTOP
// and suspends the handheld. Before the game is frozen, the before-sleep hook
// here asks the running RetroArch to write a save state through its network
// command port (SAVE_STATE), so a long sleep or a failed battery on the way
// down does not lose the last minutes of play even when the game's own
// auto-save is off or late. The snapshot is the same current-slot state the
// game uses; nothing is loaded back over the running game.
//
// When no game holds the sound hardware, JukaHub releases its own audio
// outputs before the suspend and reopens them on wake (audioRouteReleaseForChild
// / audioRouteResumeAfterChild), so a suspend is never entered with a live
// device queueing frames — the crackle and half-played tones a wake could
// otherwise leave behind. A game that owns the outputs is left alone: its
// process is frozen and continued by the sleep itself.
//
// Both steps run inside the sleep hook budget (sleephooks.go): the snapshot
// waits a short, fixed moment for RetroArch to write the state, and the audio
// reopen is one outToSpeaker call.

import (
	"time"
)

// sleepAutoSaveWait lets RetroArch write the state (and its screenshot) before
// the sleep stops the game. Kept short: the before-sleep hooks share 3 s.
const sleepAutoSaveWait = 350 * time.Millisecond

func init() {
	sleepHookRegisterBefore(sleepAutoSaveBefore)
	sleepHookRegisterWake(sleepAutoSaveWake)
}

// sleepAutoSaveWanted reports whether the snapshot should be asked for: a
// RetroArch process is running, its config was found and its network command
// port is enabled. Pure, so the rule is table-tested.
func sleepAutoSaveWanted(running, haveCfg, netEnabled bool) bool {
	return running && haveCfg && netEnabled
}

// sleepAutoSaveBefore asks RetroArch for a save state, then frees JukaHub's own
// audio outputs when no game holds them.
func sleepAutoSaveBefore(source string) {
	if retroArchRunning() {
		cfg, _, haveCfg := retroArchConfig()
		if sleepAutoSaveWanted(true, haveCfg, haveCfg && networkCmdEnabled(cfg)) {
			port := networkCmdPort(cfg)
			if err := sendRetroArchNetCmd(port, "SAVE_STATE"); err != nil {
				logWarn("sleep", "could not ask RetroArch for a save state before sleep (%s): %v", source, err)
			} else {
				logInfo("sleep", "save state requested before sleep (%s)", source)
				time.Sleep(sleepAutoSaveWait)
			}
		} else {
			logDebug("sleep", "no save state before sleep (%s): RetroArch's network commands are off", source)
		}
	}
	// Give the speaker back before the suspend when JukaHub is the one using
	// it; the wake hook reopens it.
	if len(liveScreenChildren()) == 0 && !gameScreenSuspended() {
		audioRouteReleaseForChild()
	}
}

// sleepAutoSaveWake reopens JukaHub's own audio after the wake and lets the
// output route pick the headset or speaker again. It does nothing while a game
// holds the outputs or the device is powering off at the sleep deadline.
func sleepAutoSaveWake(_ string, _ time.Duration, _ bool) {
	if quickPowerOffSilent() || exitRequested.Load() {
		return
	}
	if len(liveScreenChildren()) == 0 && !gameScreenSuspended() {
		audioRouteResumeAfterChild()
	}
}
