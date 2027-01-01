package main

// stillframes.go — still frames: an idle Home (and an idle Browser page once
// it has settled) is drawn only when something on it changes.
//
// Home left alone used to be redrawn 15 to 24 times a second (adaptive.go's
// idle cadences) although nothing on it moved, and on a handheld every one of
// those frames is battery. Once Home has been left alone for
// stillAfterInputMS and nothing on it has changed for stillLingerMS, the main
// loop stops drawing: the gate below (called just before the loop reads its
// events) sleeps in short steps instead, and the next frame is drawn the
// moment
//
//   - a press, a key, a click, a pad plugged in, a deliberate stick push or a
//     window event is queued (stick drift is not a press);
//   - the phone companion, a tool screen's goroutine (tbxPost) or a toast has
//     something to show, the power key asks for its card, or the app is asked
//     to quit;
//   - the clock reaches the next minute, or anything calls stillWake;
//   - and at the latest one second after the last frame, on the second, so a
//     clock with seconds still ticks and nothing on Home is ever more than a
//     second old (the safety redraw).
//
// It stays out of the way of everything that moves by itself: a transition,
// an overlay sliding in, the focus ring gliding, a toast, a video, a moving
// backdrop or animated wallpaper (they ask for frames, adaptive.go), the
// screensaver and the dock (saver_power.go has their own low-power state),
// music playing, a screen shared over VNC or the companion, an open panel,
// sheet or keyboard, the first-run tour, and the start-up's own work.
//
// The JukaLinux desktop left alone is still in the same way, over whatever
// screen JukaHub is on: it covers that screen, so what the panel holds is the
// desktop's own picture, and jlxQuiet (jukalinux_session.go) says when nothing
// on it moves by itself.
//
// Settings → Power & battery → "Still frames" (stillFramesKey, on by default)
// and JUKAHUB_STILL_FRAMES=0 turn it off. powercheck.go measures what it saves.
//
// Nothing here was run on a device from this desk.

import (
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	stillFramesKey = "stillFrames"
	// stillAfterInputMS: Home is left alone this long before frames stop.
	stillAfterInputMS = 2000
	// stillLingerMS: a change on screen keeps frames coming this long (its
	// fade or slide finishes, a cover that loaded is shown).
	stillLingerMS = 1200
	// stillSafety is the longest Home goes without a frame.
	stillSafety = time.Second
	// stillPollMS is how often the quiet sleep looks for a press. 25 ms
	// halves the idle wake-ups (from 12 ms) and is still far quicker than a
	// person can tell when a press is answered.
	stillPollMS = uint32(25)
	// stillStickPush is how far a stick must be pushed to count as a press.
	stillStickPush = 16000
	// stillDeepAfterMS and stillDeepPollMS: Home left alone this long is
	// looked at for a press every 40 ms, not 25 — 25 wake-ups a second instead
	// of 40 for as long as the handheld sits there, and a press is still
	// answered inside a frame at 30 fps.
	stillDeepAfterMS = 15000
	stillDeepPollMS  = uint32(40)
)

// stillPoll is the quiet sleep's step after idleMS without input. Pure.
func stillPoll(idleMS uint64) uint32 {
	if idleMS >= stillDeepAfterMS {
		return stillDeepPollMS
	}
	return stillPollMS
}

// still is the gate's state. Main thread, except the atomics.
var still struct {
	// drawNext: the last gate call slept and woke; this iteration draws.
	drawNext bool
	// lastDrawn is when the last frame was presented; changedAt when the
	// screen's signature last changed; sig is that signature.
	lastDrawn time.Time
	changedAt time.Time
	sig       stillSignature
	// lastToast is the newest toast's start when the last frame was drawn.
	lastToast uint64
	animating bool
	// quiet counts the quiet sleeps of this run, for the log line.
	quiet int
	// published is when the setting was last copied for stillFramesEnabled.
	published time.Time
}

var (
	// stillDirty is set by stillWake: something off the main thread changed
	// what Home shows.
	stillDirty atomic.Bool
	// stillPresented counts the frames presented (powercheck.go reads it).
	stillPresented atomic.Uint64
	// stillForce is the power check's override: 1 forces still frames on, -1
	// off, 0 follows the setting.
	stillForce atomic.Int32
	// stillOnSetting mirrors the setting for any goroutine.
	stillOnSetting atomic.Bool
	// stillEnvOff is JUKAHUB_STILL_FRAMES=0, read once.
	stillEnvOff = func() bool {
		v := strings.ToLower(strings.TrimSpace(os.Getenv("JUKAHUB_STILL_FRAMES")))
		return v == "0" || v == "false" || v == "off" || v == "no"
	}()
)

func init() { stillOnSetting.Store(true) }

// stillSignature is what Home (or the Browser) shows that can change without
// a press.
type stillSignature struct {
	scene  int
	tab    string
	minute int
	phase  string
	// url is the Browser page on screen, so a new page resets the linger.
	url string
}

// stillWake asks for a frame now. Any goroutine.
func stillWake() { stillDirty.Store(true) }

// stillNotePresented is the main loop's word, right after Present.
func stillNotePresented() {
	still.lastDrawn = time.Now()
	stillPresented.Add(1)
	still.lastToast = stillToastStart()
}

// stillNoteAnimating is the main loop's word on whether the frame just drawn
// was animating (the same answer the adaptive frame rate gets).
func stillNoteAnimating(animating bool) { still.animating = animating }

// stillFramesEnabled is the setting (and the environment's veto, and the
// power check's override).
func stillFramesEnabled() bool {
	switch stillForce.Load() {
	case 1:
		return true
	case -1:
		return false
	}
	return !stillEnvOff && stillOnSetting.Load()
}

// stillFramesSetting reads the setting from the config. Main thread.
func stillFramesSetting(c *Config) bool {
	if c == nil {
		return true
	}
	v, ok := customValue(c.Variables.Custom, stillFramesKey)
	if !ok {
		return true
	}
	on, ok := v.(bool)
	if ok {
		return on
	}
	s, _ := v.(string)
	return !strings.EqualFold(strings.TrimSpace(s), "false")
}

// stillFrameGate is the main loop's call before it reads its events. While
// Home is quiet it sleeps until something asks for a frame (at most until
// the safety redraw) and returns true: the loop starts over, so the frame
// that follows is timed from its own start, and draws. ready is false until
// the start-up's own work is done. Main thread.
func stillFrameGate(config *Config, ready bool) bool {
	now := time.Now()
	if now.Sub(still.published) >= time.Second {
		still.published = now
		stillFramesPublish(config)
	}
	powerCheckTick(config, now)
	if still.drawNext {
		still.drawNext = false
		return false
	}
	if !ready || !stillFramesEnabled() || !stillQuiet(config, now) {
		return false
	}
	deadline := still.lastDrawn.Add(stillSafety)
	// On the second, so a clock with seconds ticks on time.
	if next := now.Truncate(time.Second).Add(time.Second); next.Before(deadline) {
		deadline = next
	}
	if !now.Before(deadline) {
		return false
	}
	still.quiet++
	if still.quiet == 1 {
		logInfo("power", "still frames: Home is quiet, drawn when it changes (at least once a second)")
	}
	minute := now.Minute()
	for {
		stallWatchBeat()
		sdl.Delay(stillPoll(sdl.GetTicks64() - frameRateCtrl.LastInput()))
		sdl.PumpEvents()
		t := time.Now()
		if !t.Before(deadline) || t.Minute() != minute || stillWakeNow() {
			still.drawNext = true
			return true
		}
	}
}

// stillQuiet reports Home left alone with nothing on it moving. Main thread.
func stillQuiet(config *Config, now time.Time) bool {
	if config == nil || currentSceneIndex < 0 {
		return false
	}
	// Home, the Browser once its page is on screen, or the JukaLinux desktop
	// over any screen: the desktop covers the screen under it, so that screen
	// does not have to be Home.
	onBrowser := currentSceneIndex >= 0 && currentSceneIndex < len(config.Scenes) &&
		config.Scenes[currentSceneIndex].Name == browserSceneName
	if currentSceneIndex != homeSceneIndex(config) && !onBrowser && !(jlx.active && !jlxStoodDown()) {
		return false
	}
	sig := stillSignature{scene: currentSceneIndex, tab: homeTabs.cur, minute: now.Minute(), phase: transitionPhase}
	if onBrowser {
		sig.url = textBrowserAddress(config)
	}
	if sig != still.sig {
		still.sig, still.changedAt = sig, now
		return false
	}
	switch {
	case now.Sub(still.changedAt) < stillLingerMS*time.Millisecond,
		still.lastDrawn.IsZero(),
		sdl.GetTicks64()-frameRateCtrl.LastInput() < stillAfterInputMS:
		return false
	case still.animating, uiAnimating(), transitionPhase != "none", html5GameActive():
		return false
	case onBrowser && browserQuietBlocked():
		return false
	case gameAssistOverlayActive():
		// The in-game menu or the assistant over a paused game: its presses
		// come from the pad watcher's queue, not SDL's events, so a parked
		// loop never sees a press until the safety redraw (gameassist.go,
		// gaPush wakes it as well).
		return false
	case ambientIsActive(), ss.active, voiceOrbActive(), saverToastShowing(),
		toastOnScreen(toastNow()), volumeHUDVisible(), powerKeyCardRequested.Load(),
		installBarProgressing(), activityBusyActive(now), fnHUDVisible():
		return false
	case onboarding.active, tbxSheet.open, virtualKeyboardActive, recoveryCard.open:
		return false
	case jlx.active && !jlxQuiet(now):
		// The JukaLinux desktop has something that moves by itself: a command
		// printing, a notice, a drag, JukaHub live in its window
		// (jukalinux_session.go). Left alone it is as still as Home.
		return false
	case quickMusicPlaying(), castIsEnabled(), vncSrv.Running():
		return false
	}
	if video, moving := frameRateCtrl.stillBlockers(); video || moving {
		return false
	}
	return modalPanelBlockReason() == ""
}

// browserQuietBlocked reports the Browser has something on screen that moves
// or is still arriving: a page being fetched, an edit in progress, a panel or
// menu over the page, the embedded game, or anything dirtyFrameAnimated names.
func browserQuietBlocked() bool {
	if dirtyFrameAnimated(false, false) {
		return true
	}
	if textBrowserAddressEditing || textBrowserSearchEditing || textBrowserFindEditing ||
		brwMenu.open || brwInfo.open || brwGame.active {
		return true
	}
	if browserLinkPanel.open || browserCookiePanel.open || browserBookmarkPanel.open || browserHistoryPanel.open {
		return true
	}
	// A page load still on the wire publishes its result when it lands.
	textBrowserRequestMutex.Lock()
	loading := len(textBrowserRequestCancels) > 0
	textBrowserRequestMutex.Unlock()
	return loading
}

// stillWakeNow reports something that wants a frame now. Main thread; the
// caller has pumped SDL's queue.
func stillWakeNow() bool {
	if stillDirty.Swap(false) || exitRequested.Load() || powerKeyCardRequested.Load() {
		return true
	}
	// A background goroutine published new content (a page, a cover, a
	// status): the loop must drain it and draw it now, not at the safety
	// redraw.
	if len(customCh) > 0 {
		return true
	}
	if saverPressQueued() || sdl.HasEvent(sdl.TEXTINPUT) || sdl.HasEvent(sdl.WINDOWEVENT) || sdl.HasEvent(sdl.DROPFILE) {
		return true
	}
	for _, t := range stillDeviceEvents {
		if sdl.HasEvent(t) {
			return true
		}
	}
	if (!P().IsHandheld() || jlx.active) && sdl.HasEvent(sdl.MOUSEMOTION) {
		// A pointer over a desktop window: hover states. And a mouse on a
		// handheld while the JukaLinux desktop is up, which follows it.
		return true
	}
	if stillStickPushed() {
		return true
	}
	if stillToastStart() != still.lastToast {
		return true
	}
	companionQueue.mu.Lock()
	phone := len(companionQueue.items) > 0
	companionQueue.mu.Unlock()
	if phone {
		return true
	}
	tbxUIQueue.mu.Lock()
	posted := len(tbxUIQueue.fns) > 0
	tbxUIQueue.mu.Unlock()
	return posted
}

// stillDeviceEvents are a pad or keyboard plugged in or out: the hints
// change at once.
var stillDeviceEvents = []uint32{
	uint32(sdl.JOYDEVICEADDED), uint32(sdl.JOYDEVICEREMOVED),
	uint32(sdl.CONTROLLERDEVICEADDED), uint32(sdl.CONTROLLERDEVICEREMOVED),
}

// stillStickPeek holds the queued stick motions stillStickPushed looks at.
var stillStickPeek [16]sdl.Event

// stillStickPushed reports a stick pushed well past drift in the queue.
func stillStickPushed() bool {
	n, err := sdl.PeepEvents(stillStickPeek[:], sdl.PEEKEVENT, sdl.CONTROLLERAXISMOTION, sdl.CONTROLLERAXISMOTION)
	if err != nil {
		return false
	}
	for i := 0; i < n; i++ {
		if e, ok := stillStickPeek[i].(*sdl.ControllerAxisEvent); ok && (e.Value > stillStickPush || e.Value < -stillStickPush) {
			return true
		}
	}
	return false
}

// stillToastStart is the newest toast's start tick (0 without one).
func stillToastStart() uint64 {
	currentToastMu.Lock()
	defer currentToastMu.Unlock()
	return currentToast.StartedAt
}

// stillBlockers reports a playing video and a moving backdrop in the last
// frame (they ask for frames of their own).
func (fc *FrameRateController) stillBlockers() (video, moving bool) {
	if fc == nil {
		return false, false
	}
	fc.mu.Lock()
	defer fc.mu.Unlock()
	return fc.videoActive, fc.backdropMS > 0
}

// stillFramesSettingsRow is Settings → Power & battery → Still frames.
func stillFramesSettingsRow() setRow {
	return setRow{
		ID: stillFramesKey, Label: "Still frames", Kind: setKindToggle,
		Detail: func(c *Config) string {
			switch {
			case stillEnvOff:
				return "Off for this start (JUKAHUB_STILL_FRAMES=0)"
			case !stillFramesSetting(c):
				return "Off: Home is redrawn many times a second even when nothing on it changes"
			}
			return "Home left alone is drawn only when something on it changes, at least once a second"
		},
		Get: stillFramesSetting,
		Set: func(c *Config, on bool) {
			setStoreBool(c, stillFramesKey, on)
			stillOnSetting.Store(on)
			setToast("Still frames: " + setOnOff(on))
		},
	}
}

// stillFramesPublish copies the setting for the gate (startup, hot reload).
func stillFramesPublish(c *Config) { stillOnSetting.Store(stillFramesSetting(c)) }
