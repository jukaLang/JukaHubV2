package main

import (
	"testing"
	"time"
)

// resetPanelPaintForTest gives a clean gate and a short park wait, so a test
// frame that never ends cannot hold the suite for the real two seconds.
func resetPanelPaintForTest(t *testing.T) {
	t.Helper()
	panelPaint.mu.Lock()
	panelPaint.busy = false
	panelPaint.parked = false
	panelPaint.because = ""
	panelPaint.mu.Unlock()
	oldWait, oldHold := panelPaintParkWait, panelKeyPressHold
	panelPaintParkWait = 200 * time.Millisecond
	panelKeyPressHold = 30 * time.Millisecond
	t.Cleanup(func() {
		panelPaint.mu.Lock()
		panelPaint.busy = false
		panelPaint.parked = false
		panelPaint.because = ""
		panelPaint.mu.Unlock()
		panelPaintParkWait, panelKeyPressHold = oldWait, oldHold
	})
}

// A sleep that parks while a frame is between its first GL call and Present
// must wait for that frame, and must not let the next one start. This is the
// Brick's freeze: a suspend under a frame already inside the PowerVR driver.
func TestPanelPaintParksAFrameInFlight(t *testing.T) {
	resetPanelPaintForTest(t)
	if !panelPaintBegin() {
		t.Fatal("a fresh gate did not let the first frame start")
	}
	parked := make(chan struct{})
	go func() {
		panelPaintPark("test sleep")
		close(parked)
	}()
	// Wait until the park has claimed the gate, so a loaded scheduler cannot
	// make this look like a park that returned at once.
	parkSeen := time.Now().Add(time.Second)
	for !panelPaintParked() && time.Now().Before(parkSeen) {
		time.Sleep(time.Millisecond)
	}
	if !panelPaintParked() {
		t.Fatal("the park never claimed the gate")
	}
	select {
	case <-parked:
		t.Fatal("the park returned while a frame was still being drawn")
	default:
	}
	if panelPaintBegin() {
		t.Fatal("a second frame started while the gate was parked")
	}
	panelPaintEnd()
	select {
	case <-parked:
	case <-time.After(2 * time.Second):
		t.Fatal("the park did not return after the frame ended")
	}
	if !panelPaintParked() {
		t.Fatal("the gate opened itself after the frame ended; a sleep must keep it parked")
	}
	if panelPaintBegin() {
		t.Fatal("the gate let a frame start after the in-flight one ended")
	}
	panelPaintResume("test wake")
	if !panelPaintBegin() {
		t.Fatal("the gate stayed parked after the resume")
	}
	panelPaintEnd()
}

// A frame that never ends (a wedged Present) is waited for only up to the
// bound: the sleep still has to be tried, and the log says why.
func TestPanelPaintParkTimesOutOnAWedgedFrame(t *testing.T) {
	resetPanelPaintForTest(t)
	panelPaintParkWait = 20 * time.Millisecond
	if !panelPaintBegin() {
		t.Fatal("a fresh gate did not let the frame start")
	}
	start := time.Now()
	panelPaintPark("test sleep")
	if waited := time.Since(start); waited < 10*time.Millisecond || waited > time.Second {
		t.Fatalf("the park waited %s for a wedged frame; want about the 20ms bound", waited)
	}
	if !panelPaintParked() {
		t.Fatal("a timed-out park left the gate open")
	}
	panelPaintEnd()
	panelPaintResume("test wake")
}

// The wake press is what opens a firmware sleep's gate: the device may have
// been down before that press's timer could run.
func TestPanelPaintWakePressResumes(t *testing.T) {
	resetPanelPaintForTest(t)
	prev := powerSleep.active.Swap(false)
	defer powerSleep.active.Store(prev)
	panelPaintPark("test sleep")
	if !panelPaintParked() {
		t.Fatal("the gate did not park")
	}
	panelPaintWakePress()
	if panelPaintParked() {
		t.Fatal("the wake press did not open the gate")
	}
	if !panelPaintBegin() {
		t.Fatal("the gate stayed parked after the wake press")
	}
	panelPaintEnd()
}

// A firmware press that did not sleep must open its gate again by itself: a
// device whose firmware only sometimes sleeps must not stay frozen.
func TestPanelPaintFirmwarePressLetsGo(t *testing.T) {
	resetPanelPaintForTest(t)
	prev := powerSleep.active.Swap(false)
	defer powerSleep.active.Store(prev)
	panelKeyParkForPowerKey()
	if !panelPaintParked() {
		t.Fatal("the firmware press did not park the gate")
	}
	deadline := time.Now().Add(2 * time.Second)
	for panelPaintParked() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if panelPaintParked() {
		t.Fatal("the gate stayed parked after a press that did not sleep")
	}
}

// A later press owns the gate, and a running sleep does: the two answers the
// timer reads before it opens the gate. Tested without a timer, so scheduling
// cannot decide it.
func TestPanelPaintFirmwarePressOwnership(t *testing.T) {
	resetPanelPaintForTest(t)
	prev := powerSleep.active.Swap(false)
	defer powerSleep.active.Store(prev)
	gen := panelKeyPressGen.Add(1)
	if !panelKeyPressDue(gen) {
		t.Fatal("the press that opened the gate did not own it")
	}
	panelKeyPressGen.Add(1)
	if panelKeyPressDue(gen) {
		t.Fatal("an earlier press's timer still owned the gate after a newer press")
	}
	newer := panelKeyPressGen.Load()
	if !panelKeyPressDue(newer) {
		t.Fatal("the newest press did not own the gate")
	}
	powerSleep.active.Store(true)
	if panelKeyPressDue(newer) {
		t.Fatal("a press's timer would open the gate while a sleep is running")
	}
}

// A wake with no press (an RTC alarm) opens a firmware press's gate once no
// JukaHub sleep is running.
func TestPanelPaintWakeNoticeResumes(t *testing.T) {
	resetPanelPaintForTest(t)
	prev := powerSleep.active.Swap(false)
	defer powerSleep.active.Store(prev)
	panelPaintPark("test sleep")
	panelPaintWakeNotice()
	if panelPaintParked() {
		t.Fatal("the wake watcher did not open the gate")
	}
	if !panelPaintBegin() {
		t.Fatal("the gate stayed parked after the wake notice")
	}
	panelPaintEnd()
}

// A wake while JukaHub's own sleep is still unwinding must leave the gate for
// that sleep's wake step: drawing before the backlight is back would put a
// frame on a still-dark panel.
func TestPanelPaintWakeNoticeWaitsForTheSleepWake(t *testing.T) {
	resetPanelPaintForTest(t)
	prev := powerSleep.active.Swap(true)
	defer powerSleep.active.Store(prev)
	panelPaintPark("test sleep")
	panelPaintWakeNotice()
	if !panelPaintParked() {
		t.Fatal("a wake notice opened the gate while the sleep was still active")
	}
	panelPaintResume("test wake")
}

// Begin must fail while a frame is in flight: the callers pair Begin with
// End, so a second claim must not overlap even if a caller forgets its End.
func TestPanelPaintBeginFailsWhileBusy(t *testing.T) {
	resetPanelPaintForTest(t)
	if !panelPaintBegin() {
		t.Fatal("a fresh gate did not let the first frame start")
	}
	if panelPaintBegin() {
		t.Fatal("a second frame started while the first was still drawing")
	}
	panelPaintEnd()
	if !panelPaintBegin() {
		t.Fatal("the gate did not let a frame start after the first ended")
	}
	panelPaintEnd()
	if !panelPaintBegin() {
		t.Fatal("the gate did not let another frame start")
	}
	panelPaintEnd()
}

// panelPaintResume must wait for a frame already in flight to end before it
// reopens a parked gate: no frame can start over one that has not presented.
func TestPanelPaintResumeWaitsForTheFrameToEnd(t *testing.T) {
	resetPanelPaintForTest(t)
	if !panelPaintBegin() {
		t.Fatal("a fresh gate did not let the first frame start")
	}
	parked := make(chan struct{})
	go func() {
		panelPaintPark("test sleep")
		close(parked)
	}()
	deadline := time.Now().Add(time.Second)
	for !panelPaintParked() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !panelPaintParked() {
		t.Fatal("the park never claimed the gate")
	}
	// The frame is still in flight, so the resume must not reopen the gate
	// yet: the parked gate stays parked until the frame ends.
	resumed := make(chan struct{})
	go func() {
		panelPaintResume("test wake")
		close(resumed)
	}()
	select {
	case <-resumed:
		t.Fatal("the resume opened the gate while a frame was still in flight")
	case <-time.After(50 * time.Millisecond):
	}
	if !panelPaintParked() {
		t.Fatal("the resume opened the gate while a frame was still in flight")
	}
	if panelPaintBegin() {
		t.Fatal("a frame started while the in-flight frame had not ended")
	}
	panelPaintEnd()
	select {
	case <-resumed:
	case <-time.After(2 * time.Second):
		t.Fatal("the resume did not wait for the frame to end")
	}
	if panelPaintParked() {
		t.Fatal("the resume did not reopen the gate")
	}
	if !panelPaintBegin() {
		t.Fatal("the gate stayed parked after the resume")
	}
	panelPaintEnd()
	select {
	case <-parked:
	case <-time.After(2 * time.Second):
		t.Fatal("the park did not return after the frame ended")
	}
}

// A resume whose parked gate faces a wedged frame (the frame never ends)
// gives up after the bound and opens the gate anyway.
func TestPanelPaintResumeOpensAfterAWedgedFrameBound(t *testing.T) {
	resetPanelPaintForTest(t)
	panelPaintParkWait = 50 * time.Millisecond
	if !panelPaintBegin() {
		t.Fatal("a fresh gate did not let the first frame start")
	}
	parked := make(chan struct{})
	go func() {
		panelPaintPark("test sleep")
		close(parked)
	}()
	deadline := time.Now().Add(time.Second)
	for !panelPaintParked() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !panelPaintParked() {
		t.Fatal("the park never claimed the gate")
	}
	resumed := make(chan struct{})
	go func() {
		panelPaintResume("test wake")
		close(resumed)
	}()
	select {
	case <-resumed:
	case <-time.After(2 * time.Second):
		t.Fatal("the resume did not give up after the bound on a wedged frame")
	}
	if panelPaintParked() {
		t.Fatal("the resume did not open the gate despite the wedged frame")
	}
}
