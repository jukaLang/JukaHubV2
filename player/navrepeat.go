package main

// navrepeat.go — a held D-pad repeats in menus, not only on the on-screen
// keyboard.
//
// The on-screen keyboard has polled the pad and stepped its highlight for a
// while (vkeyboard.go), but every other screen needed one press per row: walking
// a library of two hundred games or a long save list meant two hundred taps.
//
// This file watches the held D-pad or left analog stick and, after a delay,
// re-queues the same press
// through SDL at a fixed cadence. Re-queueing instead of calling a scene handler
// keeps the router in charge: overlays, modals, the video player and the
// on-screen keyboard all keep seeing ordinary presses, in the order a person
// would have made them, and nothing here has to know which screen is open.
//
// The keyboard keeps its own repeat path (vkTickNavRepeat moves the highlight
// directly), so this stays out of its way while the keyboard is up.

import (
	"github.com/veandco/go-sdl2/sdl"
)

const (
	// navRepeatDelayMs is the pause before a held direction starts repeating; the
	// press itself already moved once, so this only waits for the second step.
	navRepeatDelayMs = 320
	// navRepeatIntervalMs is the cadence after that: fast enough to cross a long
	// list in a couple of seconds, slow enough to stop on the intended row.
	navRepeatIntervalMs = 70
)

// navRepeatTracker follows one held direction. A direction change restarts the
// delay, so switching directions is a normal press and never inherits the old
// cadence. A released direction clears the tracker.
type navRepeatTracker struct {
	dx, dy int
	next   uint64
	count  int
}

// navRepeatMaxPerTick caps how many due repeats one frame drains. The deepest
// idle frame is about 66 ms; even at the 20 ms minimum cadence that is three,
// so four covers a normal slow frame and drops the backlog after a long stall
// instead of flooding the event queue.
const navRepeatMaxPerTick = 4

// navRepeatRate is the cadence after count repeats. Hold longer, move faster:
// the first repeats stay at the configured rate, then the cadence shortens so
// a long list crosses in seconds.
func navRepeatRate(count int) int64 {
	rate := a11yRepeatRateMs()
	switch {
	case count > 20:
		rate = rate / 3
	case count > 10:
		rate = rate * 2 / 3
	}
	if rate < 20 {
		rate = 20
	}
	return rate
}

// hold follows the direction held now. It reports whether the same direction
// is still held after the delay started; a release or a new direction resets
// the tracker and starts a fresh delay.
func (t *navRepeatTracker) hold(now uint64, dx, dy int) bool {
	if dx == 0 && dy == 0 {
		*t = navRepeatTracker{}
		return false
	}
	if dx != t.dx || dy != t.dy {
		*t = navRepeatTracker{dx: dx, dy: dy, next: now + uint64(a11yRepeatDelayMs())}
		return false
	}
	return true
}

// step advances the tracker for one frame and returns the move to apply, if any.
// Callers that apply one move per frame keep this single-step timing.
func (t *navRepeatTracker) step(now uint64, dx, dy int) (int, int) {
	if !t.hold(now, dx, dy) || now < t.next {
		return 0, 0
	}
	t.count++
	t.next = now + uint64(navRepeatRate(t.count))
	return dx, dy
}

// drain advances the tracker and reports how many repeats fell due, up to
// navRepeatMaxPerTick. The next due time moves by one cadence, not to now, so
// a slow frame drains the repeats it owes in one batch. This copies how the
// keyboard's auto-repeat arrives queued: at 30 fps the D-pad keeps the same
// acceleration cadence as at 60 fps instead of delivering at most one step per
// frame and losing the faster rates. The keyboard's OS repeat is a fixed pace;
// what is copied here is its queued delivery, not its timing.
func (t *navRepeatTracker) drain(now uint64, dx, dy int) (int, int, int) {
	if !t.hold(now, dx, dy) || now < t.next {
		return 0, 0, 0
	}
	n := 0
	for n < navRepeatMaxPerTick && now >= t.next {
		t.count++
		t.next += uint64(navRepeatRate(t.count))
		n++
	}
	if now >= t.next {
		// Later than one tick may carry (a stall): drop the backlog and start
		// the cadence again from now.
		t.next = now + uint64(navRepeatRate(t.count))
	}
	return dx, dy, n
}

var padNavRepeat navRepeatTracker

// stickNavBlocked reports whether another screen owns the left stick, so it
// must not also step the focus or repeat a direction. The same screens keep
// the stick in handleControllerAxis.
func stickNavBlocked(config *Config) bool {
	if config == nil {
		config = appConfig
	}
	if alarmFiringActive() || gameAssistOverlayActive() {
		return true
	}
	if jlx.active && !jlxStoodDown() {
		return true
	}
	if config == nil {
		return false
	}
	if stickCalOwnsSticks(config) || vcursorModeLive(config) {
		return true
	}
	if paintOwnsPad(config) && paint.view == paintViewCanvas && paint.sheet == paintSheetNone && paint.doc != nil && !paint.loading {
		return true
	}
	return padsOwnsPad(config) && padsStickLeftIsFx()
}

// stickHeldNavDirection reads the left stick for hold-to-repeat, unless a
// screen that owns the stick is up.
func stickHeldNavDirection(config *Config) (int, int) {
	if stickNavBlocked(config) {
		return 0, 0
	}
	return stickNavDirection(config)
}

// controllerNavDirection is the direction held on the D-pad or the left
// analog stick right now. The D-pad (through the accessibility remap and the
// control profile) wins when both are held.
func controllerNavDirection(config *Config) (int, int) {
	if dx, dy := vkControllerNavDirection(); dx != 0 || dy != 0 {
		return dx, dy
	}
	return stickHeldNavDirection(config)
}

// padRepeatHeldDirection reads the direction held on the pad or left stick now.
var padRepeatHeldDirection = func() (int, int) { return controllerNavDirection(appConfig) }

// padRepeatPush re-queues one D-pad press. Swappable so a test can watch what a
// held pad would queue without a controller or an SDL event loop.
var padRepeatPush = func(button uint8) { pushControllerButtonDown(button) }

// padRepeatNow is the clock the tracker reads. Swappable for the same reason.
var padRepeatNow = func() uint64 { return sdl.GetTicks64() }

// padRepeatWhich marks a queued repeat press. The tracker follows the direction
// already remapped for accessibility (a11yHeldNavDirection), so the frame loop
// must not run the press through the remap a second time.
const padRepeatWhich sdl.JoystickID = -2

// pushControllerButtonDown queues a controller press through SDL so the frame
// loop's router handles it like a physical one. It is the same trick
// handleStickDpad uses for the analog stick.
func pushControllerButtonDown(button uint8) {
	if err := pushControllerButton(sdl.CONTROLLERBUTTONDOWN, padRepeatWhich, button, sdl.PRESSED); err != nil {
		LogScene("input").Warn("could not queue a repeat press", "button", button, "err", err)
	}
}

// padDirectionButton maps a tracked direction to the button a repeat presses.
// A D-pad cannot report a real diagonal, but the tracker is shared with anything
// that can, so the horizontal axis wins and the vertical step follows on the
// next tick.
func padDirectionButton(dx, dy int) (uint8, bool) {
	switch {
	case dx < 0:
		return sdl.CONTROLLER_BUTTON_DPAD_LEFT, true
	case dx > 0:
		return sdl.CONTROLLER_BUTTON_DPAD_RIGHT, true
	case dy < 0:
		return sdl.CONTROLLER_BUTTON_DPAD_UP, true
	case dy > 0:
		return sdl.CONTROLLER_BUTTON_DPAD_DOWN, true
	}
	return 0, false
}

// padTickRepeat advances the held-pad state once per frame and reports whether it
// queued a repeat press, so the caller can count it as input and keep the idle
// frame cadence from stalling the repeat.
func padTickRepeat() bool {
	// A held L2 / R2 keeps jumping by letter in the Games library
	// (game_library_scrub.go); it reads the trigger, not the D-pad.
	scrubbed := gameLibraryScrubTick()
	return padTickRepeatDPad() || scrubbed
}

// padTickRepeatDPad is padTickRepeat for the held D-pad.
func padTickRepeatDPad() bool {
	// The on-screen keyboard moves its own highlight while a direction is held;
	// queueing a press as well would move twice per tick.
	if virtualKeyboardActive {
		padNavRepeat = navRepeatTracker{}
		return false
	}
	dx, dy := padRepeatHeldDirection()
	stepX, stepY, n := padNavRepeat.drain(padRepeatNow(), dx, dy)
	if n == 0 {
		return false
	}
	button, ok := padDirectionButton(stepX, stepY)
	if !ok {
		return false
	}
	for i := 0; i < n; i++ {
		padRepeatPush(button)
	}
	return true
}
