package main

// updinstall.go — the update install card.
//
// Every self-update path (the update prompt, the header chip, the offline
// update channel, Install from file, Install a specific version, Version
// history and the phone companion) ends in swapInstallFiles, which hands the
// staged release to the detached swap helper and asks the render loop to exit.
// The install is a handful of real steps — checking the copy, unpacking it,
// backing the current version up, installing it, restarting — and this card
// puts them on screen the way the boot and shutdown cards do (stageui.go): the
// wordmark, what is happening, a progress track fed by the real bytes, the
// live step and the list with each step's result.
//
// The card stays up through the exit: ShowShutdown draws it instead of the
// generic teardown card while an update is being installed, and the last frame
// is left on the panel, so the screen says "Installing JukaHub <version>"
// while the swap helper replaces the files and the launcher starts the new
// build. After the restart the new build finds updateAppliedThisStart
// (autoupdate.go, update_resume.go) and shows the same card finished — "JukaHub
// <version> installed" — for a couple of seconds, or until a press, so the
// restart visibly completes the install.

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// The steps an install can show. Each caller names the steps its path takes;
// the work functions activate, feed and complete them by kind.
const (
	updStepDownload = "download"
	updStepCheck    = "check"
	updStepUnpack   = "unpack"
	updStepBackup   = "backup"
	updStepInstall  = "install"
	updStepRestart  = "restart"
)

const (
	// updInstallNoticeHold is how long the finished card stays up after the
	// restart before it fades away; a press dismisses it at once.
	updInstallNoticeHold = 2600 * time.Millisecond
	// updInstallDissolve is the fade-out of the finished card.
	updInstallDissolve = 320 * time.Millisecond
	// updInstallFailHold is how long a stopped install stays on the card
	// (with the failed step marked) before the screen behind comes back.
	updInstallFailHold = 2400 * time.Millisecond
)

// updInstallStep is one row of the card: what the step is and how far it got.
type updInstallStep struct {
	Kind   string
	Label  string
	State  stageState
	Detail string
	frac   float64
}

var updInstall struct {
	mu            sync.Mutex
	active        bool // the card is up: an install is running, or its notice
	notice        bool // the post-restart "installed" card
	failed        bool // an install stopped; the card holds briefly, then goes
	done          bool // the swap helper was handed the update (or notice)
	verb          string
	label         string
	title         string
	footer        string
	noticeStatus  string
	steps         []updInstallStep
	started       time.Time
	noticeAt      time.Time
	dissolveStart time.Time
	failAt        time.Time
}

// updInstallLiquidOn is the main thread's record of whether the stage card's
// liquid kit is prepared for the update card.
var updInstallLiquidOn bool

// updStepLabel is a step kind's wording on the card.
func updStepLabel(kind string) string {
	switch kind {
	case updStepDownload:
		return "Downloading the update"
	case updStepCheck:
		return "Checking the update"
	case updStepUnpack:
		return "Unpacking the update"
	case updStepBackup:
		return "Backing up the current version"
	case updStepInstall:
		return "Installing the update"
	case updStepRestart:
		return "Restarting JukaHub"
	}
	return ""
}

// updInstallBegin starts (or restarts) the install card for an install of
// label with the given steps. Safe from any goroutine.
func updInstallBegin(verb, label string, kinds ...string) {
	updInstall.mu.Lock()
	defer updInstall.mu.Unlock()
	updInstallBeginLocked(verb, label, kinds...)
}

func updInstallBeginLocked(verb, label string, kinds ...string) {
	verb = strings.TrimSpace(verb)
	if verb == "" {
		verb = "Installing"
	}
	label = strings.TrimSpace(label)
	steps := make([]updInstallStep, 0, len(kinds))
	for _, k := range kinds {
		if lbl := updStepLabel(k); lbl != "" {
			steps = append(steps, updInstallStep{Kind: k, Label: lbl})
		}
	}
	title := verb + " JukaHub"
	if label != "" {
		title += " " + label
	}
	footer := "Installing the update"
	if strings.HasPrefix(verb, "Rolling") {
		footer = "Installing the saved version"
	}
	updInstall.active = true
	updInstall.notice = false
	updInstall.failed = false
	updInstall.done = false
	updInstall.verb = verb
	updInstall.label = label
	updInstall.title = title
	updInstall.footer = footer
	updInstall.noticeStatus = ""
	updInstall.steps = steps
	updInstall.started = time.Now()
	updInstall.noticeAt = time.Time{}
	updInstall.dissolveStart = time.Time{}
	updInstall.failAt = time.Time{}
}

// updInstallEnsure begins the card only when no install card is up already:
// swapInstallFiles calls it for a swap another path did not announce.
func updInstallEnsure(verb, label string, kinds ...string) {
	updInstall.mu.Lock()
	keep := updInstall.active && !updInstall.notice
	updInstall.mu.Unlock()
	if keep {
		return
	}
	updInstallBegin(verb, label, kinds...)
}

// updInstallRelabel updates the release label once the release is known (the
// download paths learn it when the lookup returns).
func updInstallRelabel(label string) {
	label = strings.TrimSpace(label)
	if label == "" {
		return
	}
	updInstall.mu.Lock()
	defer updInstall.mu.Unlock()
	if !updInstall.active || updInstall.notice {
		return
	}
	updInstall.label = label
	verb := updInstall.verb
	if verb == "" {
		verb = "Installing"
	}
	updInstall.title = verb + " JukaHub " + label
}

// updInstallStepIndexLocked finds the step of kind; updInstall.mu is held.
func updInstallStepIndexLocked(kind string) int {
	for i := range updInstall.steps {
		if updInstall.steps[i].Kind == kind {
			return i
		}
	}
	return -1
}

// updInstallPhase makes kind the running step and marks the ones before it
// done. A step the card does not show is ignored.
func updInstallPhase(kind string) {
	updInstall.mu.Lock()
	defer updInstall.mu.Unlock()
	if !updInstall.active || updInstall.notice {
		return
	}
	idx := updInstallStepIndexLocked(kind)
	if idx < 0 {
		return
	}
	for i := 0; i < idx; i++ {
		if updInstall.steps[i].State == stagePending || updInstall.steps[i].State == stageActive {
			updInstall.steps[i].State = stageDone
			updInstall.steps[i].frac = 0
		}
	}
	updInstall.steps[idx].State = stageActive
	updInstall.steps[idx].frac = 0
	updInstall.steps[idx].Detail = ""
}

// updInstallComplete marks kind done, and every step before it.
func updInstallComplete(kind string) {
	updInstall.mu.Lock()
	defer updInstall.mu.Unlock()
	if !updInstall.active || updInstall.notice {
		return
	}
	idx := updInstallStepIndexLocked(kind)
	if idx < 0 {
		return
	}
	for i := 0; i <= idx; i++ {
		if updInstall.steps[i].State == stagePending || updInstall.steps[i].State == stageActive {
			updInstall.steps[i].State = stageDone
			updInstall.steps[i].frac = 0
		}
	}
}

// updInstallPhaseBytes reports real progress inside the running step kind:
// done of total bytes (total <= 0 when the size is not known yet).
func updInstallPhaseBytes(kind string, done, total int64) {
	updInstall.mu.Lock()
	defer updInstall.mu.Unlock()
	if !updInstall.active || updInstall.notice {
		return
	}
	idx := updInstallStepIndexLocked(kind)
	if idx < 0 {
		return
	}
	s := &updInstall.steps[idx]
	if s.State == stagePending {
		for i := 0; i < idx; i++ {
			if updInstall.steps[i].State == stagePending || updInstall.steps[i].State == stageActive {
				updInstall.steps[i].State = stageDone
				updInstall.steps[i].frac = 0
			}
		}
		s.State = stageActive
	}
	if s.State != stageActive {
		return
	}
	switch {
	case total > 0:
		frac := float64(done) / float64(total)
		if frac < 0 {
			frac = 0
		}
		if frac > 1 {
			frac = 1
		}
		s.frac = frac
		s.Detail = fmt.Sprintf("%d%%", int(frac*100+0.5))
	case done > 0:
		s.Detail = formatInstallBytes(done)
	}
}

// updInstallHandedOver notes that the swap helper owns the install now: the
// card stays up with "Restarting JukaHub" running until the process exits.
func updInstallHandedOver() {
	updInstall.mu.Lock()
	defer updInstall.mu.Unlock()
	if !updInstall.active || updInstall.notice {
		return
	}
	updInstall.done = true
	updInstall.footer = "Restarting into the new version"
}

// updInstallFail marks the running step failed and holds the card briefly so
// the reason is read before the screen behind comes back. It does nothing
// when no install is running.
func updInstallFail(reason string) {
	updInstall.mu.Lock()
	defer updInstall.mu.Unlock()
	if !updInstall.active || updInstall.notice || updInstall.done {
		return
	}
	idx := -1
	for i := range updInstall.steps {
		if updInstall.steps[i].State == stageActive {
			idx = i
		}
	}
	if idx < 0 && len(updInstall.steps) > 0 {
		idx = len(updInstall.steps) - 1
	}
	if idx >= 0 {
		updInstall.steps[idx].State = stageFailed
		updInstall.steps[idx].frac = 0
		if msg := strings.TrimSpace(firstLine(reason)); msg != "" {
			updInstall.steps[idx].Detail = msg
		}
	}
	updInstall.failed = true
	updInstall.failAt = time.Now()
	updInstall.footer = "The update stopped"
}

// updInstallCancel takes the card down without a failure (the update was not
// needed after all).
func updInstallCancel() {
	updInstall.mu.Lock()
	defer updInstall.mu.Unlock()
	if updInstall.notice {
		return
	}
	updInstall.active = false
	updInstall.failed = false
	updInstall.steps = nil
}

// updInstallActive reports whether an install is running (not a notice); the
// teardown draws the install card instead of the shutdown card while it is.
func updInstallActive() bool {
	updInstall.mu.Lock()
	defer updInstall.mu.Unlock()
	return updInstall.active && !updInstall.notice
}

// updInstallVisible reports whether the card is on screen (any phase), for
// the frame-dirty check that keeps its animation moving.
func updInstallVisible() bool {
	updInstall.mu.Lock()
	active := updInstall.active
	updInstall.mu.Unlock()
	return active && !gameScreenSuspended()
}

// updInstallSnapshot builds the stage card's view of the install.
func updInstallSnapshot() stageSnapshot {
	updInstall.mu.Lock()
	defer updInstall.mu.Unlock()
	snap := stageSnapshot{Title: updInstall.title, Total: len(updInstall.steps), Active: -1}
	if updInstall.notice {
		for _, s := range updInstall.steps {
			snap.Items = append(snap.Items, stageItem{Label: s.Label, State: stageDone})
		}
		snap.Done = len(snap.Items)
		snap.Current = updInstall.noticeStatus
		if snap.Current == "" {
			snap.Current = "Installed"
		}
		if updInstall.label != "" {
			snap.Detail = "JukaHub " + updInstall.label
		}
		snap.HasProgress = true
		snap.Progress = 1
		return snap
	}
	fracSum := 0.0
	for i, s := range updInstall.steps {
		snap.Items = append(snap.Items, stageItem{Label: s.Label, Detail: s.Detail, State: s.State})
		switch s.State {
		case stageDone, stageFailed:
			snap.Done++
			fracSum += 1
		case stageActive:
			if snap.Active < 0 {
				snap.Active = i
				snap.Current = s.Label
				snap.Detail = s.Detail
			}
			fracSum += s.frac
		}
	}
	if snap.Total > 0 {
		snap.HasProgress = true
		snap.Progress = fracSum / float64(snap.Total)
	}
	if snap.Active < 0 && snap.Done < snap.Total {
		snap.Current = "Preparing"
	}
	return snap
}

// updInstallFooter is the card's footer line as it stands now.
func updInstallFooter() string {
	updInstall.mu.Lock()
	defer updInstall.mu.Unlock()
	if updInstall.footer == "" {
		return "Installing the update"
	}
	return updInstall.footer
}

// updInstallNotice shows the finished card after the restart: every step
// ticked, the release named, held a moment and dismissed by any press.
func updInstallNotice(title, status, label, footer string, kinds ...string) {
	updInstall.mu.Lock()
	defer updInstall.mu.Unlock()
	steps := make([]updInstallStep, 0, len(kinds))
	for _, k := range kinds {
		if lbl := updStepLabel(k); lbl != "" {
			steps = append(steps, updInstallStep{Kind: k, Label: lbl, State: stageDone})
		}
	}
	now := time.Now()
	updInstall.active = true
	updInstall.notice = true
	updInstall.failed = false
	updInstall.done = true
	updInstall.verb = ""
	updInstall.label = label
	updInstall.title = title
	updInstall.footer = footer
	updInstall.noticeStatus = status
	updInstall.steps = steps
	updInstall.started = now
	updInstall.noticeAt = now
	updInstall.dissolveStart = time.Time{}
	updInstall.failAt = time.Time{}
}

// updInstallNoticeDismiss fades the finished card out now.
func updInstallNoticeDismiss() {
	updInstall.mu.Lock()
	defer updInstall.mu.Unlock()
	if !updInstall.notice || !updInstall.dissolveStart.IsZero() {
		return
	}
	updInstall.dissolveStart = time.Now()
}

// updInstallTick moves the card's timers: a failed card goes after its hold,
// the finished card fades after its hold (or a press) and then clears.
func updInstallTick(now time.Time) {
	updInstall.mu.Lock()
	defer updInstall.mu.Unlock()
	if !updInstall.active {
		return
	}
	switch {
	case updInstall.failed:
		if now.Sub(updInstall.failAt) >= updInstallFailHold {
			updInstall.active = false
			updInstall.failed = false
			updInstall.steps = nil
		}
	case updInstall.notice:
		if updInstall.dissolveStart.IsZero() {
			if now.Sub(updInstall.noticeAt) >= updInstallNoticeHold {
				updInstall.dissolveStart = now
			}
		} else if now.Sub(updInstall.dissolveStart) >= updInstallDissolve {
			updInstall.active = false
			updInstall.notice = false
			updInstall.steps = nil
		}
	}
}

// updInstallNoticeAtBoot shows the finished install card on the first start
// of the updated build (main.go, after the splash and the boot's own cards).
// The rollback path announces itself the same way.
func updInstallNoticeAtBoot(config *Config) {
	if recoveryCard.open {
		return
	}
	if updateAppliedThisStart {
		info := readInstalledReleaseInfo()
		tag := strings.TrimSpace(info.Tag)
		if tag == "" {
			return
		}
		label := upchTagLabel(tag, info.Date)
		updInstallNotice("JukaHub "+label+" installed", "Installed", label,
			"Update installed — Version history keeps the previous version",
			updStepCheck, updStepUnpack, updStepBackup, updStepInstall, updStepRestart)
		return
	}
	if label := uhistRolledBackThisBoot(); label != "" {
		updInstallNotice("JukaHub "+label+" restored", "Rolled back", label,
			"Rolled back — the version you left is in Version history",
			updStepCheck, updStepBackup, updStepInstall, updStepRestart)
	}
}

// updInstallEvent consumes input while the update card is up (main.go, beside
// bootLockEvent). A press on the finished card dismisses it; during an install
// every press, key and pointer event is swallowed so nothing behind the card
// can be acted on while the files are being replaced.
func updInstallEvent(config *Config, event sdl.Event) bool {
	if event == nil {
		return false
	}
	updInstall.mu.Lock()
	active, notice := updInstall.active, updInstall.notice
	updInstall.mu.Unlock()
	if !active {
		return false
	}
	switch event.(type) {
	case *sdl.QuitEvent, *sdl.WindowEvent, *sdl.AudioDeviceEvent, *sdl.ControllerDeviceEvent:
		return false
	}
	if notice {
		switch e := event.(type) {
		case *sdl.KeyboardEvent:
			if e.Type == sdl.KEYDOWN {
				updInstallNoticeDismiss()
			}
		case *sdl.ControllerButtonEvent:
			if e.Type == sdl.CONTROLLERBUTTONDOWN {
				updInstallNoticeDismiss()
			}
		case *sdl.MouseButtonEvent:
			if e.Type == sdl.MOUSEBUTTONDOWN {
				updInstallNoticeDismiss()
			}
		case *sdl.TouchFingerEvent:
			if e.Type == sdl.FINGERDOWN {
				updInstallNoticeDismiss()
			}
		}
		return true
	}
	switch event.(type) {
	case *sdl.KeyboardEvent, *sdl.TextInputEvent, *sdl.TextEditingEvent,
		*sdl.ControllerButtonEvent, *sdl.ControllerAxisEvent,
		*sdl.MouseButtonEvent, *sdl.MouseMotionEvent, *sdl.MouseWheelEvent,
		*sdl.TouchFingerEvent, *sdl.MultiGestureEvent, *sdl.DollarGestureEvent,
		*sdl.JoyButtonEvent, *sdl.JoyAxisEvent, *sdl.JoyHatEvent, *sdl.JoyBallEvent:
		return true
	}
	return false
}

// updInstallEnsureForSwap makes sure a swap another path started without
// announcing it still gets the install card (the Patch "Apply & Restart").
func updInstallEnsureForSwap(tag, reason string) {
	verb := "Installing"
	if reason == uhistReasonRollback {
		verb = "Rolling back to"
	}
	updInstallEnsure(verb, upchTagLabel(tag, ""), updStepBackup, updStepInstall, updStepRestart)
}

// updInstallExtractProgress feeds the unpack step from an archive extraction.
func updInstallExtractProgress(done, total int64) {
	updInstallPhaseBytes(updStepUnpack, done, total)
}

// renderUpdInstallCard draws the update card over the whole screen
// (main.go, after the installer banner). While the card is up it is the only
// content on the frame, in the same glass as the boot and shutdown cards.
func renderUpdInstallCard(renderer *sdl.Renderer, config *Config) {
	if renderer == nil || config == nil {
		return
	}
	now := time.Now()
	updInstallTick(now)
	updInstall.mu.Lock()
	active, notice, started, dissolveStart, footer := updInstall.active, updInstall.notice, updInstall.started, updInstall.dissolveStart, updInstall.footer
	updInstall.mu.Unlock()
	if !active {
		if updInstallLiquidOn {
			bootLiquidRelease()
			updInstallLiquidOn = false
		}
		return
	}
	if gameScreenSuspended() {
		return
	}
	if !updInstallLiquidOn {
		card := stageCardRect()
		radius := stageCardRadius
		if radius > card.W/6 {
			radius = card.W / 6
		}
		bootLiquidPrepare(renderer, card.W, card.H, radius, stageWordFont(config), "JukaHub")
		updInstallLiquidOn = true
	}
	snap := updInstallSnapshot()
	elapsed := float64(time.Since(started).Microseconds()) / 1000
	dissolve := 0.0
	if notice && !dissolveStart.IsZero() {
		dissolve = float64(time.Since(dissolveStart).Microseconds()) / 1000 / float64(updInstallDissolve/time.Millisecond)
		if dissolve > 1 {
			dissolve = 1
		}
	}
	if footer == "" {
		footer = "Installing the update"
	}
	motion := !effectiveReducedMotion(config)
	renderStageFrameAt(renderer, config, &snap, elapsed, dissolve, motion, footer, "", 0)
}
