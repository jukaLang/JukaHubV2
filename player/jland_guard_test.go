package main

import (
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// TestJlandGuardMainRecovers checks the main-thread guard catches a panic and
// still reports when a function returns normally.
func TestJlandGuardMainRecovers(t *testing.T) {
	before := jlandGuardPanicCount()
	ran := false
	if ok := jlandGuardMain("test guard panic", func() {
		ran = true
		panic("boom")
	}); ok {
		t.Fatalf("jlandGuardMain reported success after a panic")
	}
	if !ran {
		t.Fatalf("jlandGuardMain did not run the function")
	}
	if got := jlandGuardPanicCount(); got != before+1 {
		t.Fatalf("recovered panic count is %d, want %d", got, before+1)
	}
	if !jlandGuardMain("test guard ok", func() { ran = true }) {
		t.Fatalf("jlandGuardMain reported failure for a function that returned")
	}
}

// TestJlandGuardRepeatLogWindow checks the same fault is written to the error
// log at most once in the 5-second window, and is written again after it.
func TestJlandGuardRepeatLogWindow(t *testing.T) {
	oldErr, oldDbg, oldNow := logError, logDebug, jlandGuardNow
	t.Cleanup(func() {
		logError, logDebug, jlandGuardNow = oldErr, oldDbg, oldNow
	})
	now := time.Unix(1000, 0)
	jlandGuardNow = func() time.Time { return now }
	var errs, dbgs int
	logError = func(sys, format string, args ...any) { errs++ }
	logDebug = func(sys, format string, args ...any) { dbgs++ }

	where := "test repeat window"
	fire := func() {
		if jlandGuardMain(where, func() { panic("same fault") }) {
			t.Fatalf("jlandGuardMain reported success after a panic")
		}
	}
	fire()
	if errs != 1 {
		t.Fatalf("first fault logged %d error lines, want 1", errs)
	}
	now = now.Add(2 * time.Second)
	fire()
	now = now.Add(2 * time.Second)
	fire()
	if errs != 1 {
		t.Fatalf("repeats inside the %v window logged %d error lines, want 1", jlandGuardRepeatWindow, errs)
	}
	if dbgs != 2 {
		t.Fatalf("suppressed repeats logged %d debug lines, want 2", dbgs)
	}
	now = now.Add(2 * time.Second)
	fire()
	if errs != 2 {
		t.Fatalf("fault after the %v window logged %d error lines in all, want 2", jlandGuardRepeatWindow, errs)
	}
	if jlandGuardLast() != where+": same fault" {
		t.Fatalf("last recovered fault is %q, want %q", jlandGuardLast(), where+": same fault")
	}
}

// TestJlandTickPanicDoesNotCrashMainThread drives a real main-thread entry
// point with a game that has no world: the old tick dereferenced the nil world
// in its camera step and the panic unwound through the event loop. With the
// guard the tick returns and the fault is counted, and the next frame with a
// good world still runs.
func TestJlandTickPanicDoesNotCrashMainThread(t *testing.T) {
	oldRT := jlandRT
	oldNet := jlandNet
	oldErr, oldDbg, oldNow := logError, logDebug, jlandGuardNow
	jlandRT = jlandRuntime{}
	jlandNet = jlandNetSession{}
	t.Cleanup(func() {
		jlandRT = oldRT
		jlandNet = oldNet
		logError, logDebug, jlandGuardNow = oldErr, oldDbg, oldNow
	})
	logError = func(sys, format string, args ...any) {}
	logDebug = func(sys, format string, args ...any) {}
	jlandGuardNow = func() time.Time { return time.Unix(2000, 0) }

	jlandRT.game = &jlandGame{}
	before := jlandGuardPanicCount()
	jlandTick(nil, sdl.Rect{W: 320, H: 180}, true)
	if got := jlandGuardPanicCount(); got != before+1 {
		t.Fatalf("jlandTick did not recover from the fault: count %d, want %d", got, before+1)
	}

	// The frame after the fault must still run.
	jlandRT.game = newJlandGame(1)
	jlandRT.camReady = false
	jlandRT.lastPlayerSync = sdl.GetTicks64()
	jlandTick(nil, sdl.Rect{W: 320, H: 180}, true)
	if got := jlandGuardPanicCount(); got != before+1 {
		t.Fatalf("the frame after the fault also panicked: count %d, want %d", got, before+1)
	}
	if !jlandRT.camReady {
		t.Fatalf("the frame after the fault did not run")
	}
}
