package main

// jland_guard.go — keep a JukaLand fault from taking down the main thread.
//
// JukaLand's world, session and drawing run on JukaHub's main (render) thread:
// on the JukaLand screen, in the browser's offline page and from the session
// sheet's timers. A panic from a damaged save, an unexpected answer off the
// network or a bug in the draw code would unwind through the event loop and end
// the whole app (main.go, crashreport.go), taking a download, a call or a game
// with it. Every main-thread entry point into JukaLand therefore runs through
// jlandGuardMain, which records the panic and its stack in the log and returns,
// so the next frame still runs. Worker goroutines have their own recover where
// they can panic; this is only for work that runs on the main thread.

import (
	"fmt"
	"runtime/debug"
	"sync"
	"time"
)

var jlandGuard struct {
	mu       sync.Mutex
	last     string
	lastAt   time.Time
	panics   uint64
	lastFull string
}

// jlandGuardRepeatWindow is how long a repeated fault message is suppressed
// in the log. jlandGuardNow is the clock the check reads; tests replace it so
// they do not wait out the window.
const jlandGuardRepeatWindow = 5 * time.Second

var jlandGuardNow = time.Now

// jlandGuardMain runs fn on the main thread and recovers from a panic. It
// reports whether fn finished. The panic is logged with its stack; repeats of
// the same message are logged at most every five seconds, so a fault that
// happens every frame cannot fill the log.
func jlandGuardMain(where string, fn func()) (ok bool) {
	if fn == nil {
		return true
	}
	defer func() {
		if r := recover(); r != nil {
			ok = false
			jlandGuardRecovered(where, r)
		}
	}()
	fn()
	return true
}

func jlandGuardRecovered(where string, r any) {
	msg := fmt.Sprintf("%s: %v", where, r)
	now := jlandGuardNow()
	jlandGuard.mu.Lock()
	jlandGuard.panics++
	show := msg != jlandGuard.last || now.Sub(jlandGuard.lastAt) >= jlandGuardRepeatWindow
	if show {
		jlandGuard.last = msg
		jlandGuard.lastAt = now
		jlandGuard.lastFull = msg
	}
	jlandGuard.mu.Unlock()
	if show {
		logError("jland", "recovered a panic on the main thread in %s: %v\n%s", where, r, debug.Stack())
	} else {
		logDebug("jland", "recovered again on the main thread: %s", msg)
	}
}

// jlandGuardPanicCount is how many main-thread panics JukaLand has recovered
// from since start (tests read it to prove a fault was caught).
func jlandGuardPanicCount() uint64 {
	jlandGuard.mu.Lock()
	defer jlandGuard.mu.Unlock()
	return jlandGuard.panics
}

// jlandGuardLast reports the last recovered panic message, for tests.
func jlandGuardLast() string {
	jlandGuard.mu.Lock()
	defer jlandGuard.mu.Unlock()
	return jlandGuard.lastFull
}
