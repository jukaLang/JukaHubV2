package main

// powersleep_wake_test.go covers what a Smart Pro wake got wrong: the pad left
// parked behind a live screen, one game's failed resume freezing the others, and
// the rings lit behind the dark screen of a sleep (powersleep.go, ledindicators.go).

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stockLEDSleepFixture gives the sleep code a writable ring driver under the
// test's directory. It never touches the handheld's /sys nodes or shared temp
// marker, and puts the global LED state back for later tests.
func stockLEDSleepFixture(t *testing.T) (dir, scale, marker string) {
	t.Helper()
	root := t.TempDir()
	dir = filepath.Join(root, "led_anim")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"effect_lr":         "4",
		"effect_rgb_hex_lr": "ff0000",
		"max_scale_lr":      "42",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	scale = filepath.Join(dir, "max_scale_lr")
	marker = filepath.Join(root, "sleep-leds.marker")

	ledSleepTransition.Lock()
	oldMarker, oldDark := ledSleepMarkerPath, ledSleepDark.Load()
	ledSleepMarkerPath = marker
	ledSleepDark.Store(false)
	ledAnimState.Lock()
	oldTaken := ledAnimState.taken
	ledAnimState.taken = false
	ledAnimState.Unlock()
	ledSleepState.Lock()
	oldNodes, oldZeroed := ledSleepState.nodes, ledSleepState.zeroed
	oldRelit, oldRelitWhat := ledSleepState.relit, ledSleepState.relitWhat
	ledSleepState.nodes, ledSleepState.zeroed = nil, nil
	ledSleepState.relit, ledSleepState.relitWhat = 0, ""
	ledSleepState.Unlock()
	ledSleepTransition.Unlock()
	t.Cleanup(func() {
		ledSleepWake()
		ledSleepTransition.Lock()
		ledSleepMarkerPath = oldMarker
		ledSleepDark.Store(oldDark)
		ledAnimState.Lock()
		ledAnimState.taken = oldTaken
		ledAnimState.Unlock()
		ledSleepState.Lock()
		ledSleepState.nodes, ledSleepState.zeroed = oldNodes, oldZeroed
		ledSleepState.relit, ledSleepState.relitWhat = oldRelit, oldRelitWhat
		ledSleepState.Unlock()
		ledSleepTransition.Unlock()
	})
	return dir, scale, marker
}

func ledScaleForTest(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

// Stock keymon and a JukaHub sleep can ask for the dark LED look together.
// A repeated entry must keep the brightness seen before the first entry,
// including when the firmware briefly relights the rings after a failed try.
func TestRepeatedStockSleepKeepsOriginalRingBrightness(t *testing.T) {
	dir, scale, marker := stockLEDSleepFixture(t)
	ledSleepEnterAt(dir)
	if got := ledScaleForTest(t, scale); got != "0" {
		t.Fatalf("first sleep left ring brightness %s, want 0", got)
	}
	if err := os.WriteFile(scale, []byte("60"), 0o644); err != nil {
		t.Fatal(err)
	}
	ledSleepKeepDark(true)
	if got := ledScaleForTest(t, scale); got != "0" {
		t.Fatalf("firmware relight survived the dark sleep: %s", got)
	}
	ledSleepEnterAt(dir)
	ledSleepState.Lock()
	kept := len(ledSleepState.nodes) == 1 && ledSleepState.nodes[0].value == 42
	ledSleepState.Unlock()
	if !kept {
		t.Fatal("second sleep entry replaced the original ring brightness with the dark zero")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("the dark ring's recovery marker is missing: %v", err)
	}
	ledSleepWake()
	if got := ledScaleForTest(t, scale); got != "42" {
		t.Fatalf("wake restored ring brightness %s, want the original 42", got)
	}
	if ledSleepDark.Load() {
		t.Fatal("the LED loop stayed in its sleep look after the wake")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("the wake left its recovery marker behind: %v", err)
	}
}

// A second physical press can arrive before the first stock-keymon waiter
// finishes, with no suspend-clock jump when Wi-Fi refused the kernel sleep.
// Only the newest press may return the lights and render gate to awake state.
func TestRapidStockPowerPressKeepsNewerSleepDark(t *testing.T) {
	resetPanelPaintForTest(t)
	wasActive := powerSleep.active.Swap(false)
	t.Cleanup(func() { powerSleep.active.Store(wasActive) })
	dir, scale, _ := stockLEDSleepFixture(t)
	first := panelKeyPressGen.Add(1)
	panelPaintClaimPark("first stock press")
	ledSleepEnterAt(dir)
	second := panelKeyPressGen.Add(1)
	panelPaintClaimPark("second stock press")
	ledSleepEnterAt(dir)

	ledSleepWakeForPress(first)
	panelPaintResumeForPress(first, "stale stock wake")
	if !ledSleepDark.Load() || !panelPaintParked() || ledScaleForTest(t, scale) != "0" {
		t.Fatal("the first press's delayed wake opened the newer sleep")
	}
	ledSleepWakeForPress(second)
	panelPaintResumeForPress(second, "current stock wake")
	if ledSleepDark.Load() || panelPaintParked() || ledScaleForTest(t, scale) != "42" {
		t.Fatal("the second press did not restore the lights and screen together")
	}
}

// A kernel can return an error from /sys/power/state after it has actually
// suspended and woken. Retrying then consumes the wake press and leaves the
// screen dark, so the measured sleep must take precedence over the error.
func TestPowerSleepWokeAfterSuspendWriteError(t *testing.T) {
	busy := errors.New("device or resource busy")
	for _, tc := range []struct {
		name     string
		err      error
		slept    time.Duration
		measured bool
		want     bool
	}{
		{name: "error after a real sleep", err: busy, slept: 10 * time.Second, measured: true, want: true},
		{name: "error after no sleep", err: busy, measured: true},
		{name: "error without clocks", err: busy},
		{name: "immediate wake", slept: 100 * time.Millisecond, measured: true},
		{name: "no clock but successful write", want: true},
		{name: "real sleep at threshold", err: busy, slept: powerSleepSpuriousWake, measured: true, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := powerSleepWoke(tc.err, tc.slept, tc.measured); got != tc.want {
				t.Fatalf("powerSleepWoke(err=%v, slept=%s, measured=%v) = %v, want %v", tc.err, tc.slept, tc.measured, got, tc.want)
			}
		})
	}
}

// TestWakeLowersAParkFlagItRaised is the "controls don't work during wake" half:
// the firmware's input daemon parks its pad and stick polling while
// /tmp/system_suspend is up, and powerInputUnpark lowers only a flag whose
// marker says JukaHub raised it. A flag JukaHub raised during the sleep must come
// down at the wake even when that marker was lost, and one the firmware had
// raised before the sleep must be left alone.
func TestWakeLowersAParkFlagItRaised(t *testing.T) {
	dir := t.TempDir()
	saved := powerInputParkFlag
	defer func() {
		powerInputParkFlag = saved
		powerInputParkedByUs.Store(false)
	}()
	powerInputParkFlag = filepath.Join(dir, "system_suspend")

	if err := os.WriteFile(powerInputParkFlag, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	powerInputParkedByUs.Store(true)
	powerInputWakeCheck()
	if _, err := os.Lstat(powerInputParkFlag); err == nil {
		t.Fatal("a pause flag JukaHub raised survived the wake: the pad would stay parked")
	}

	// The firmware's own flag: JukaHub raised none this sleep, so it is not
	// JukaHub's to lower.
	if err := os.WriteFile(powerInputParkFlag, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	powerInputParkedByUs.Store(false)
	powerInputWakeCheck()
	if _, err := os.Lstat(powerInputParkFlag); err != nil {
		t.Fatal("the wake removed the firmware's own pause flag")
	}
}

// TestWakeResumesEveryGameAfterOneFails: a game whose resume fails or panics must
// not leave the games after it stopped — they would stay frozen behind a live hub.
func TestWakeResumesEveryGameAfterOneFails(t *testing.T) {
	resumed := false
	held := powerSleepHeld{children: []childHandle{
		{pid: 2, stop: func(bool) error { panic("boom") }},
		{pid: 3, stop: func(bool) error { resumed = true; return nil }},
	}}
	powerSleepGiveBack(held)
	if !resumed {
		t.Fatal("a game after a failing resume stayed stopped")
	}
}

// TestJukaLayerGoesDarkInASleep: with the user's lights off the LED loop runs for
// Juka alone, and that layer was built without the sleep's flag — the battery
// level flash and the achievement rainbow could then light the rings behind the
// dark screen, and the loop held them instead of handing them back. Every layer
// carries the sleep now, and the frame it paints is dark.
func TestJukaLayerGoesDarkInASleep(t *testing.T) {
	defer ledSleepDark.Store(false)
	for _, asleep := range []bool{false, true} {
		ledSleepDark.Store(asleep)
		l := ledSleepLayers(ledLayers{})
		if l.sleep != asleep {
			t.Fatalf("ledSleepLayers().sleep = %v, want %v", l.sleep, asleep)
		}
		if !asleep {
			continue
		}
		// The frame the loop paints for it: dark, with no indicator due.
		if r, g, b := ledLayersFrame(ledLoopSettings{}, l, time.Now(), false); r != 0 || g != 0 || b != 0 {
			t.Fatalf("a sleep painted (%d, %d, %d), want dark", r, g, b)
		}
	}
}

// TestWakeEndNoteNamesWhatWasLeft: the wake's last log line must name every part
// a step above could have left behind — the light, the input, the sleep and the
// rings — so a report of a device that lags or whose controls don't work after a
// sleep carries the state it ended in (powersleep.go).
func TestWakeEndNoteNamesWhatWasLeft(t *testing.T) {
	clean := powerSleepEndNote(false, false, false, false)
	for _, want := range []string{"backlight is back on", "input is taking events again", "sleep is over", "stick lights are awake"} {
		if !strings.Contains(clean, want) {
			t.Fatalf("a clean wake reads %q, want %q", clean, want)
		}
	}
	left := powerSleepEndNote(true, true, true, true)
	for _, want := range []string{"backlight is still off", "input is still muted", "sleep is still running", "stick lights are still dark"} {
		if !strings.Contains(left, want) {
			t.Fatalf("a wake that left everything behind reads %q, want %q", left, want)
		}
	}
}

// TestWakeStepPanicDoesNotStopTheWake: one step of the wake that panics must not
// keep the steps after it from running. An unrecovered panic in a goroutine ends
// the whole process, so a wake step that panicked used to kill the hub mid-wake
// with the rest of the undo never run (powersleep.go).
func TestWakeStepPanicDoesNotStopTheWake(t *testing.T) {
	ran := false
	sleepWakeStep("a step that panics", func() { panic("boom") })
	sleepWakeStep("the step after it", func() { ran = true })
	if !ran {
		t.Fatal("a wake step after a panic did not run: the sleep would stay half undone")
	}
}
