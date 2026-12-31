package main

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// panelPaintWaitProbe signals when a Cond.Wait has released the panel mutex.
// The stale-resume test uses it to place a newer park after the older resume
// has captured its gate, without depending on a scheduler delay.
type panelPaintWaitProbe struct {
	mu      *sync.Mutex
	once    sync.Once
	entered chan struct{}
}

func (p *panelPaintWaitProbe) Lock() { p.mu.Lock() }

func (p *panelPaintWaitProbe) Unlock() {
	p.once.Do(func() { close(p.entered) })
	p.mu.Unlock()
}

func waitPanelPaintParkedForTest(t *testing.T, want bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for panelPaintParked() != want && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := panelPaintParked(); got != want {
		t.Fatalf("panel parked = %v after waiting, want %v", got, want)
	}
}

func stockPanelNoticeFixture(t *testing.T) (dir, scale string) {
	t.Helper()
	resetPanelPaintForTest(t)
	wasActive := powerSleep.active.Swap(false)
	t.Cleanup(func() { powerSleep.active.Store(wasActive) })
	wasPending := panelKeyStockPending.Swap(0)
	t.Cleanup(func() { panelKeyStockPending.Store(wasPending) })
	oldFlag := powerInputParkFlag
	powerInputParkFlag = filepath.Join(t.TempDir(), "system_suspend") // absent: keymon has restored it
	t.Cleanup(func() { powerInputParkFlag = oldFlag })
	dir, scale, _ = stockLEDSleepFixture(t)
	return dir, scale
}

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

// Stock keymon can leave its input daemon parked after the button is released.
// The panel must not draw during that interval, even when the grace timer has
// passed: its display suspend or resume can still be in progress.
func TestPanelKeyStockKeymonWaitsForInputUnpark(t *testing.T) {
	resetPanelPaintForTest(t)
	wasActive := powerSleep.active.Swap(false)
	t.Cleanup(func() { powerSleep.active.Store(wasActive) })
	oldFlag, oldGrace := powerInputParkFlag, panelKeyFirmwareReleaseGrace
	flag := filepath.Join(t.TempDir(), "system_suspend")
	powerInputParkFlag = flag
	panelKeyFirmwareReleaseGrace = 20 * time.Millisecond
	t.Cleanup(func() {
		_ = os.Remove(flag)
		panelKeyPressGen.Add(1)
		powerInputParkFlag, panelKeyFirmwareReleaseGrace = oldFlag, oldGrace
	})

	gen := panelKeyPressGen.Add(1)
	released := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		panelKeyParkForStockKeymon(gen, released)
	}()
	t.Cleanup(func() {
		select {
		case <-released:
		default:
			close(released)
		}
		_ = os.Remove(flag)
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("the stock keymon panel guard did not finish")
		}
	})
	waitPanelPaintParkedForTest(t, true)
	if err := os.WriteFile(flag, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	close(released)
	time.Sleep(4 * panelKeyFirmwareReleaseGrace)
	if !panelPaintParked() {
		t.Fatal("the panel resumed while keymon still held the input daemon parked")
	}
	if err := os.Remove(flag); err != nil {
		t.Fatal(err)
	}
	waitPanelPaintParkedForTest(t, false)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the stock keymon panel guard did not finish after the input daemon resumed")
	}
}

// A wake press can arrive while keymon still holds /tmp/system_suspend. It
// must defer reopening the render gate until the firmware removes that flag.
func TestPanelPaintWakePressWaitsForFirmwareInput(t *testing.T) {
	resetPanelPaintForTest(t)
	wasActive := powerSleep.active.Swap(false)
	t.Cleanup(func() { powerSleep.active.Store(wasActive) })
	oldFlag := powerInputParkFlag
	flag := filepath.Join(t.TempDir(), "system_suspend")
	powerInputParkFlag = flag
	t.Cleanup(func() {
		_ = os.Remove(flag)
		powerInputParkFlag = oldFlag
	})
	if err := os.WriteFile(flag, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	panelPaintPark("test firmware sleep")
	panelPaintWakePress()
	if !panelPaintParked() {
		t.Fatal("the wake press resumed rendering before keymon unparked the input daemon")
	}
	if err := os.Remove(flag); err != nil {
		t.Fatal(err)
	}
	waitPanelPaintParkedForTest(t, false)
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

// The clock watcher may notice the previous suspend after keymon has removed
// its marker, while a new physical press is pending. That press owns the dark
// LED look and panel gate until its own restore runs.
func TestPanelPaintWakeNoticeLeavesPendingStockPressDark(t *testing.T) {
	dir, scale := stockPanelNoticeFixture(t)
	gen := panelKeyPressGen.Add(1)
	panelKeyStockPending.Store(gen)
	panelPaintClaimPark("new stock press")
	ledSleepEnterAt(dir)
	panelPaintWakeNotice()
	panelKeyResumeAfterFirmware(gen, "late clock notice", false)
	if !panelPaintParked() || !ledSleepDark.Load() || ledScaleForTest(t, scale) != "0" {
		t.Fatal("a delayed wake notice opened the pending stock press")
	}
	panelKeyResumeAfterFirmware(gen, "stock keymon restored the panel", true)
	if panelPaintParked() || ledSleepDark.Load() || ledScaleForTest(t, scale) != "42" || panelKeyStockPending.Load() != 0 {
		t.Fatal("the stock press's own restore did not wake the panel and rings")
	}
}

// The notice can pass its first pending check before the next key-down. Hold
// its resume on a busy frame, then start a newer stock press before the frame
// ends: the older notice must not reopen that newer gate or LED sleep.
func TestPanelPaintWakeNoticeCannotFinishOverNewStockPress(t *testing.T) {
	dir, scale := stockPanelNoticeFixture(t)
	panelKeyPressGen.Add(1)
	if !panelPaintBegin() {
		t.Fatal("the first frame did not begin")
	}
	panelPaintClaimPark("earlier stock sleep")
	ledSleepEnterAt(dir)
	if !panelPaintParked() || !ledSleepDark.Load() {
		t.Fatal("the earlier sleep did not park the panel and rings")
	}

	panelPaintParkWait = 2 * time.Second
	oldLocker := panelPaintIdle.L
	probe := &panelPaintWaitProbe{mu: &panelPaint.mu, entered: make(chan struct{})}
	panelPaintIdle.L = probe
	var noticeDone chan struct{}
	defer func() {
		panelPaintEnd()
		if noticeDone != nil {
			select {
			case <-noticeDone:
			case <-time.After(3 * time.Second):
				t.Error("the delayed wake notice did not finish")
			}
		}
		panelPaintIdle.L = oldLocker
	}()

	noticeDone = make(chan struct{})
	go func() {
		defer close(noticeDone)
		panelPaintWakeNotice()
	}()
	select {
	case <-probe.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the old notice never reached its panel resume wait")
	}
	if ledSleepDark.Load() || ledScaleForTest(t, scale) != "42" {
		t.Fatal("the notice did not wake the earlier LED sleep before the new press")
	}
	second := panelKeyPressGen.Add(1)
	panelKeyStockPending.Store(second)
	panelPaintClaimPark("new stock press")
	ledSleepEnterAt(dir)
	panelPaintEnd()
	select {
	case <-noticeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("the old notice did not finish after the frame ended")
	}
	if !panelPaintParked() || !ledSleepDark.Load() || ledScaleForTest(t, scale) != "0" || panelKeyStockPending.Load() != second {
		t.Fatal("the old notice opened the newer stock press")
	}
	panelKeyResumeAfterFirmware(second, "new stock press restored", true)
	if panelPaintParked() || ledSleepDark.Load() || ledScaleForTest(t, scale) != "42" {
		t.Fatal("the newer press did not restore panel and rings together")
	}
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

// A wake's resume can be waiting for an in-flight frame when another power
// press starts a newer sleep. The older resume must not open the newer park.
func TestPanelPaintStaleResumeCannotOpenNewerPark(t *testing.T) {
	resetPanelPaintForTest(t)
	panelPaintParkWait = 20 * time.Millisecond
	if !panelPaintBegin() {
		t.Fatal("a fresh gate did not start the frame")
	}
	panelPaintPark("first sleep") // times out while the frame remains busy
	if !panelPaintParked() {
		t.Fatal("the first park did not claim the gate")
	}

	// Give the two concurrent waits enough time to finish after we end the
	// frame. The first park's short timeout has already returned.
	panelPaintParkWait = 2 * time.Second
	oldLocker := panelPaintIdle.L
	probe := &panelPaintWaitProbe{mu: &panelPaint.mu, entered: make(chan struct{})}
	panelPaintIdle.L = probe
	var olderDone, newerDone chan struct{}
	defer func() {
		panelPaintEnd() // also releases either waiter if an earlier assertion failed
		for _, done := range []chan struct{}{olderDone, newerDone} {
			if done == nil {
				continue
			}
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Error("a panel gate waiter did not finish")
			}
		}
		panelPaintIdle.L = oldLocker
	}()

	olderDone = make(chan struct{})
	go func() {
		defer close(olderDone)
		panelPaintResume("first wake")
	}()
	select {
	case <-probe.entered: // the older resume captured its gate and waits
	case <-time.After(2 * time.Second):
		t.Fatal("the older resume never waited for the busy frame")
	}

	newerDone = make(chan struct{})
	go func() {
		defer close(newerDone)
		panelPaintPark("second sleep")
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		panelPaint.mu.Lock()
		newerOwns := panelPaint.parked && panelPaint.because == "second sleep"
		panelPaint.mu.Unlock()
		if newerOwns {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the newer sleep never claimed the gate")
		}
		time.Sleep(time.Millisecond)
	}

	panelPaintEnd()
	for _, done := range []chan struct{}{olderDone, newerDone} {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("a panel gate waiter did not return after the frame ended")
		}
	}
	if !panelPaintParked() {
		t.Fatal("the older wake opened the panel during the newer sleep")
	}
}
