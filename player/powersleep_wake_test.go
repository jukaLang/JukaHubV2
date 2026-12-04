package main

// powersleep_wake_test.go covers what a Smart Pro wake got wrong: the pad left
// parked behind a live screen, one game's failed resume freezing the others, and
// the rings lit behind the dark screen of a sleep (powersleep.go, ledindicators.go).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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
