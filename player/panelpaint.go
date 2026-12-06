package main

// The panel gate: no JukaHub main-loop or keyboard-modal frame may be in
// flight while the kernel takes the display down, and none may start until it
// is back.
//
// The PowerVR GLES driver the TrimUI handhelds use (Smart Pro, Brick) hangs if
// an EGL surface is suspended with a frame in flight. JukaHub's main loop
// draws at 15–60 fps, so a power-button sleep could write /sys/power/state at
// any point in that work; the lock screen drawn just before the suspend is
// then the last picture, the clock stops and every button appears dead until a
// force reboot. The sleep goroutine parks the gate before it touches the
// backlight, waits up to panelPaintParkWait for a frame already under way to
// finish, and leaves it parked through the whole sleep. The main loop and the
// keyboard's modal loop ask panelPaintBegin before their first GL call and
// call panelPaintEnd after Present. While parked the main loop still polls
// events (and only runs the power key and the alarm clock), so a wake press is
// never missed; the keyboard modal checks an exit request at the top of its
// loop and sees other keys when the gate resumes. The first frame after the
// wake is a fresh one.
//
// A frame is claimed by panelPaintBegin and released by the matching
// panelPaintEnd. Begin fails while a frame is already in flight, so no two
// frames can overlap even if a caller forgets its End; the park and the
// resume wait for the in-flight frame to end (panelPaintWaitIdle) before
// they let the gate open again.
//
// A firmware that sleeps on the power key itself gives JukaHub no
// /sys/power/state call to park around. powerKeyEdge parks the panel as soon
// as a Sleep-mode press is seen, while the firmware is still deciding, and a
// timer, the wake watcher or the wake press lets it draw again
// (powerkey.go).
//
// A game's own screen is a child process drawing its own GLES surface, and
// the boot splash runs before the power-key watcher starts: neither is gated
// here. The sleep's child hold is what stops a game; the splash cannot be
// sleeping the device itself.
//
// The gate is a mutex rather than an atomic so the check (unavailable?) and
// the claim (a frame has begun) are one step: a sleep that parks after the
// check waits for the frame, and one that parked first makes the frame wait.

import (
	"sync"
	"time"
)

// panelPaintParkWait bounds how long a park or a resume waits for a frame
// already being drawn. A wedged Present cannot be interrupted; the caller
// still has to be tried, and the log says why.
var panelPaintParkWait = 2 * time.Second

var panelPaint struct {
	mu      sync.Mutex
	busy    bool // a frame is between its first GL call and Present
	parked  bool // a sleep (or a firmware power press) owns the panel
	because string
}

// panelPaintIdle is signalled when a frame ends (panelPaintEnd), so a park
// or a resume waiting for the in-flight frame need not poll.
var panelPaintIdle = sync.NewCond(&panelPaint.mu)

// panelPaintBegin claims the panel for one frame. False means the gate is
// unavailable: a sleep has parked it, or a frame is already in flight (the
// callers pair Begin with End, and the modal and main loop never run
// concurrently). The caller must not draw, and must not call panelPaintEnd.
func panelPaintBegin() bool {
	panelPaint.mu.Lock()
	defer panelPaint.mu.Unlock()
	if panelPaint.parked || panelPaint.busy {
		return false
	}
	panelPaint.busy = true
	return true
}

// panelPaintEnd releases a frame claimed by panelPaintBegin.
func panelPaintEnd() {
	panelPaint.mu.Lock()
	panelPaint.busy = false
	panelPaintIdle.Broadcast()
	panelPaint.mu.Unlock()
}

// panelPaintWaitIdle blocks until no frame is in flight, or the bound
// elapses. It reports whether a frame finished within the bound.
func panelPaintWaitIdle(bound time.Duration) bool {
	panelPaint.mu.Lock()
	deadline := time.Now().Add(bound)
	watchdog := time.NewTimer(bound)
	stopWatchdog := make(chan struct{})
	go func() {
		select {
		case <-watchdog.C:
			panelPaintIdle.Broadcast()
		case <-stopWatchdog:
		}
	}()
	for panelPaint.busy {
		if !time.Now().Before(deadline) {
			break
		}
		panelPaintIdle.Wait()
	}
	idle := !panelPaint.busy
	close(stopWatchdog)
	watchdog.Stop()
	panelPaint.mu.Unlock()
	return idle
}

// panelPaintPark stops new frames and waits for one in flight to finish. It
// is safe to call from the sleep goroutine, the power-key reader and a timer;
// the gate stays parked until panelPaintResume.
func panelPaintPark(why string) {
	panelPaint.mu.Lock()
	already := panelPaint.parked
	panelPaint.parked = true
	if why != "" {
		panelPaint.because = why
	}
	panelPaint.mu.Unlock()
	if !already && why != "" {
		logInfo("sleep", "parking the panel before the suspend (%s)", why)
	}
	if !panelPaintWaitIdle(panelPaintParkWait) {
		panelPaint.mu.Lock()
		parkWhy := panelPaint.because
		panelPaint.mu.Unlock()
		logWarn("sleep", "the panel was still drawing after %s (%s); suspending anyway (a Present is wedged)", panelPaintParkWait, parkWhy)
	}
}

// panelPaintResume lets frames start again, after the backlight is back on
// (or after a firmware press that did not sleep). It is idempotent. A parked
// gate waits for a frame already in flight to end before it reopens, so no
// frame can start over a frame that has not presented.
func panelPaintResume(why string) {
	panelPaint.mu.Lock()
	was := panelPaint.parked
	panelPaint.mu.Unlock()
	if was && !panelPaintWaitIdle(panelPaintParkWait) {
		panelPaint.mu.Lock()
		parkWhy := panelPaint.because
		panelPaint.mu.Unlock()
		logWarn("sleep", "the panel was still drawing at the resume after %s (%s); opening anyway (a Present is wedged)", panelPaintParkWait, parkWhy)
	}
	panelPaint.mu.Lock()
	if was {
		panelPaint.parked = false
		panelPaint.because = ""
	}
	panelPaint.mu.Unlock()
	if was {
		logInfo("sleep", "the panel draws again (%s)", why)
	}
}

// panelPaintFrame runs draw with the panel gate claimed around it, and
// releases the claim when draw returns. It returns false when the gate is
// unavailable (parked, or a frame is already in flight), in which case draw
// is not run and the caller must not call panelPaintEnd.
func panelPaintFrame(draw func()) bool {
	if !panelPaintBegin() {
		return false
	}
	defer panelPaintEnd()
	draw()
	return true
}

// panelPaintParked reports whether the gate is parked. For diagnostics and
// tests; the loops use panelPaintBegin.
func panelPaintParked() bool {
	panelPaint.mu.Lock()
	defer panelPaint.mu.Unlock()
	return panelPaint.parked
}

// panelPaintWakePress lets the panel draw when the press is what woke the
// device. Called from the power-key reader before the press is swallowed.
func panelPaintWakePress() {
	if powerSleepActive() {
		return // the sleep's own wake resumes it
	}
	panelPaintResume("the power key woke it")
}

// panelPaintWakeNotice is the wake watcher's resume for a wake with no press
// (an RTC alarm or a charger): a firmware press's timer may still be waiting
// out the rest of its delay.
func panelPaintWakeNotice() {
	if powerSleepActive() {
		return // the sleep's own wake resumes it
	}
	panelPaintResume("the device woke")
}
