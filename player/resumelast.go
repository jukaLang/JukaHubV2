package main

// resumelast.go — resume the last played game at startup (ROADMAP_LOG.md,
// SpruceUI).
//
// Settings → General → Resume last game at startup (Custom key
// "resumeLastGame", off by default) starts the newest entry of the game
// recents list after Home is up. A short countdown shows in a toast, and any
// button or key press cancels it. The launch goes through playRecentGame, so
// the emulator picker, launch checks and recents behave as a manual start.
//
// The countdown runs off the UI thread: it reads the input sequence
// (resumeLastInputSeq, bumped by the main loop on a key, pad button or click)
// and posts the launch back with tbxPost.

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// resumeLastGameKey is the Custom switch behind Settings → General.
	resumeLastGameKey = "resumeLastGame"
	// resumeLastSeconds is how long the countdown waits before the launch.
	resumeLastSeconds = 5
)

// resumeLastInputSeq counts input presses while a resume countdown is armed.
var resumeLastInputSeq atomic.Int64

// resumeLastNoteInput records one input press for the countdown; the main
// loop calls it on a key down, a pad button down and a click.
func resumeLastNoteInput() { resumeLastInputSeq.Add(1) }

var resumeLastState struct {
	mu     sync.Mutex
	active bool
	cancel chan struct{}
}

// resumeLastGameEnabled reads the stored switch (off unless turned on).
func resumeLastGameEnabled(c *Config) bool {
	if c == nil {
		return false
	}
	return customBool(c.Variables.Custom, resumeLastGameKey, false)
}

// resumeLastRow is the Settings → General row.
func resumeLastRow() setRow {
	return setRow{
		ID: "resumeLastGame", Label: "Resume last game at startup", Kind: setKindToggle, Quiet: true,
		Detail: setStatic("Start the last played game after a short countdown; any button cancels"),
		Get:    resumeLastGameEnabled,
		Set: func(c *Config, on bool) {
			setStoreBool(c, resumeLastGameKey, on)
		},
	}
}

// resumeLastPick is the newest valid recent game, or false when there is none.
func resumeLastPick(items []recentGame) (recentGame, bool) {
	for _, g := range items {
		if strings.TrimSpace(g.Path) != "" {
			return g, true
		}
	}
	return recentGame{}, false
}

// resumeLastCountdownText is the toast line for the seconds left.
func resumeLastCountdownText(title string, left int) string {
	return fmt.Sprintf("Resuming %s in %d s — press any button to cancel", title, left)
}

// resumeLastGameStartup arms the countdown when the switch is on and there is
// a recent game to start. It is a deferred startup task: Home is up by now.
func resumeLastGameStartup(c *Config) {
	// An unconfirmed fast boot trial restarts the device, game and all.
	if fastBootTrialPending() {
		return
	}
	if !resumeLastGameEnabled(c) {
		return
	}
	g, ok := resumeLastPick(recentGames())
	if !ok || !regularFile(g.Path) {
		return
	}
	resumeLastState.mu.Lock()
	if resumeLastState.active {
		resumeLastState.mu.Unlock()
		return
	}
	cancel := make(chan struct{})
	resumeLastState.active = true
	resumeLastState.cancel = cancel
	resumeLastState.mu.Unlock()
	go resumeLastCountdown(c, g, cancel)
}

// resumeLastCancel stops an armed countdown, if one runs.
func resumeLastCancel() bool {
	resumeLastState.mu.Lock()
	if !resumeLastState.active {
		resumeLastState.mu.Unlock()
		return false
	}
	cancel := resumeLastState.cancel
	resumeLastState.active = false
	resumeLastState.cancel = nil
	resumeLastState.mu.Unlock()
	if cancel != nil {
		close(cancel)
	}
	return true
}

// resumeLastClear forgets the armed countdown after it fired.
func resumeLastClear() {
	resumeLastState.mu.Lock()
	resumeLastState.active = false
	resumeLastState.cancel = nil
	resumeLastState.mu.Unlock()
}

// resumeLastCountdown shows the countdown and, unless cancelled by input,
// posts the launch to the UI thread. cancel is closed by resumeLastCancel.
func resumeLastCountdown(c *Config, g recentGame, cancel <-chan struct{}) {
	// A short settle so Home draws its first live frame before the toast.
	select {
	case <-cancel:
		return
	case <-time.After(500 * time.Millisecond):
	}
	mark := resumeLastInputSeq.Load()
	for left := resumeLastSeconds; left > 0; left-- {
		if resumeLastInputSeq.Load() != mark {
			resumeLastCancel()
			ShowToast("Resume cancelled", ToastKindInfo)
			return
		}
		ShowToast(resumeLastCountdownText(g.Title, left), ToastKindInfo)
		select {
		case <-cancel:
			return
		case <-time.After(time.Second):
		}
	}
	if resumeLastInputSeq.Load() != mark {
		resumeLastCancel()
		ShowToast("Resume cancelled", ToastKindInfo)
		return
	}
	resumeLastClear()
	picked := g
	tbxPost(func() {
		// Re-check on the UI thread: the game may be gone, the switch off,
		// or a modal (menu, keyboard, update prompt) may own the screen now.
		if !resumeLastGameEnabled(appConfig) || !regularFile(picked.Path) {
			return
		}
		if tb.startOpen || qs.open || virtualKeyboardActive || updatePrompt.open || ss.active {
			return
		}
		playRecentGame(picked)
	})
}
