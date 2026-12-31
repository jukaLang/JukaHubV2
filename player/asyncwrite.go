package main

import (
	"sync"
	"sync/atomic"
)

// asyncwrite.go — saves that must not hold the UI thread.
//
// AtomicWrite is now page-cache-only by default (the fsyncs were the bottleneck
// on slow cards — 3–7 s stalls as a game opened), but a burst of saves can
// still saturate a 1–5 MB/s card. The bytes are made on the caller's thread
// (they read data only that thread owns); only the write goes to a goroutine,
// and a newer write of the same file makes an older one that has not started
// yet unnecessary.

type latestWriter struct {
	next    atomic.Uint64
	mu      sync.Mutex
	written uint64
}

var latestWriters = struct {
	mu      sync.Mutex
	byPath  map[string]*latestWriter
	pending sync.WaitGroup
}{byPath: map[string]*latestWriter{}}

// atomicWriteLatest writes data to path with AtomicWrite. With wait it returns
// after the write (and any older one still running for the path), and its
// error; without, the write happens in a goroutine and the error is logged by
// the caller's own message through onErr (may be nil).
func atomicWriteLatest(path string, data []byte, wait bool, onErr func(error)) error {
	latestWriters.mu.Lock()
	w := latestWriters.byPath[path]
	if w == nil {
		w = &latestWriter{}
		latestWriters.byPath[path] = w
	}
	latestWriters.mu.Unlock()
	seq := w.next.Add(1)
	run := func() error {
		w.mu.Lock()
		defer w.mu.Unlock()
		if seq <= w.written {
			return nil // a newer save is already on the card
		}
		w.written = seq
		return AtomicWrite(path, data, 0o644)
	}
	if wait {
		return run()
	}
	latestWriters.pending.Add(1)
	go func() {
		defer latestWriters.pending.Done()
		if err := run(); err != nil && onErr != nil {
			onErr(err)
		}
	}()
	return nil
}

// atomicWritesDrain waits for the saves still running. Called on exit.
func atomicWritesDrain() { latestWriters.pending.Wait() }
