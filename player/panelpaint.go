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
	busy    bool   // a frame is between its first GL call and Present
	parked  bool   // a sleep (or a firmware power press) owns the panel
	epoch   uint64 // each new park invalidates an earlier in-flight resume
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

// panelPaintClaimPark closes the gate at once. The power-key reader uses this
// before returning from key-down, so keymon cannot suspend under a frame that
// started while a goroutine was still waiting to be scheduled.
func panelPaintClaimPark(why string) {
	panelPaint.mu.Lock()
	already := panelPaint.parked
	panelPaint.epoch++
	panelPaint.parked = true
	if why != "" {
		panelPaint.because = why
	}
	panelPaint.mu.Unlock()
	if !already && why != "" {
		logInfo("sleep", "parking the panel before the suspend (%s)", why)
	}
}

// panelPaintWaitPark waits for the frame that was already in flight. The
// kernel suspend and stock-keymon watchers do this off the input reader.
func panelPaintWaitPark() {
	if !panelPaintWaitIdle(panelPaintParkWait) {
		panelPaint.mu.Lock()
		parkWhy := panelPaint.because
		panelPaint.mu.Unlock()
		logWarn("sleep", "the panel was still drawing after %s (%s); suspending anyway (a Present is wedged)", panelPaintParkWait, parkWhy)
	}
}

// panelPaintPark closes the gate and waits for the in-flight frame. The gate
// stays parked until panelPaintResume.
func panelPaintPark(why string) {
	panelPaintClaimPark(why)
	panelPaintWaitPark()
}

// panelPaintResume lets frames start again, after the backlight is back on
// (or after a firmware press that did not sleep). It is idempotent. A parked
// gate waits for a frame already in flight to end before it reopens, so no
// frame can start over a frame that has not presented.
func panelPaintResume(why string) {
	panelPaintResumeChecked(why, 0, false, false)
}

// panelPaintResumeForPress opens only the gate still owned by this press. A
// delayed keymon restore or timer must not open a newer press's park.
func panelPaintResumeForPress(gen uint64, why string) {
	panelPaintResumeChecked(why, gen, true, false)
}

// panelPaintResumeForNotice is the independent clock watcher's wake. A stock
// key press in progress owns its own resume, even if this watcher noticed the
// previous sleep after that newer press began.
func panelPaintResumeForNotice(gen uint64, why string) {
	panelPaintResumeChecked(why, gen, true, true)
}

func panelPaintResumeChecked(why string, gen uint64, press, notice bool) {
	panelPaint.mu.Lock()
	was := panelPaint.parked && (!press || panelKeyPressDue(gen)) && (!notice || panelKeyStockPending.Load() == 0)
	epoch := panelPaint.epoch
	panelPaint.mu.Unlock()
	if was && !panelPaintWaitIdle(panelPaintParkWait) {
		panelPaint.mu.Lock()
		parkWhy := panelPaint.because
		panelPaint.mu.Unlock()
		logWarn("sleep", "the panel was still drawing at the resume after %s (%s); opening anyway (a Present is wedged)", panelPaintParkWait, parkWhy)
	}
	panelPaint.mu.Lock()
	opened := was && panelPaint.parked && panelPaint.epoch == epoch &&
		(!press || panelKeyPressDue(gen)) && (!notice || panelKeyStockPending.Load() == 0)
	if opened {
		panelPaint.parked = false
		panelPaint.because = ""
	}
	panelPaint.mu.Unlock()
	if opened {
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
// device, after stock keymon has finished restoring it. Called from the
// power-key reader before the press is swallowed.
func panelPaintWakePress() {
	if powerSleepActive() {
		return // the sleep's own wake resumes it
	}
	gen := panelKeyPressGen.Load()
	if panelKeyFirmwareFlagUp() {
		go panelKeyResumeAfterFirmware(gen, "the power key woke it", false)
		return
	}
	panelKeyResumeAfterFirmware(gen, "the power key woke it", false)
}

// panelPaintWakeNotice is the wake watcher's resume for a wake with no press
// (an RTC alarm or a charger). A stock firmware restore must lower its flag
// before frames start again.
func panelPaintWakeNotice() {
	if powerSleepActive() {
		return // the sleep's own wake resumes it
	}
	if panelKeyStockPending.Load() != 0 {
		return // that press's marker waiter owns its wake
	}
	gen := panelKeyPressGen.Load()
	if panelKeyFirmwareFlagUp() {
		go panelKeyResumeAfterFirmware(gen, "the device woke", false)
		return
	}
	panelKeyResumeAfterFirmware(gen, "the device woke", false)
}
