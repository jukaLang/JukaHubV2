package main

// Port launch bookkeeping can sync several files on the SD card after the
// child has started. Keep the UI loop free for input and the stall watchdog,
// but finish the writes before the port hands the screen back or JukaHub exits.

import "sync"

var portBookkeeping struct {
	mu      sync.Mutex
	pending map[<-chan struct{}]struct{}
}

func init() {
	// Run before store flush hooks: launch bookkeeping can add a first-launch
	// notification while an Exit is already tearing the session down.
	Cleanup = append([]func(){portBookkeepingWait}, Cleanup...)
}

// portBookkeepingAsync starts post-launch records without blocking the event
// thread. done closes only after work has finished; the caller's reaper waits
// on it before returning to JukaHub's UI.
func portBookkeepingAsync(work func()) <-chan struct{} {
	done := make(chan struct{})
	portBookkeeping.mu.Lock()
	if portBookkeeping.pending == nil {
		portBookkeeping.pending = make(map[<-chan struct{}]struct{})
	}
	portBookkeeping.pending[done] = struct{}{}
	portBookkeeping.mu.Unlock()
	go func() {
		defer func() {
			portBookkeeping.mu.Lock()
			delete(portBookkeeping.pending, done)
			portBookkeeping.mu.Unlock()
			close(done)
		}()
		work()
	}()
	return done
}

// portBookkeepingWait is also a cleanup hook: an Exit or power-off while a port
// still owns the screen must not cut short its durable recents/history writes.
func portBookkeepingWait() {
	for {
		portBookkeeping.mu.Lock()
		if len(portBookkeeping.pending) == 0 {
			portBookkeeping.mu.Unlock()
			return
		}
		pending := make([]<-chan struct{}, 0, len(portBookkeeping.pending))
		for done := range portBookkeeping.pending {
			pending = append(pending, done)
		}
		portBookkeeping.mu.Unlock()
		for _, done := range pending {
			<-done
		}
	}
}
