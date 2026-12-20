package main

import (
	"os"
	"sync"
	"sync/atomic"
)

// asyncwrite.go — saves that must not hold the UI thread.
//
// AtomicWrite fsyncs, and on a slow card (1–5 MB/s in the reports of
// 2026-12-18/19) one fsync took seconds: the stall traces show the main loop
// inside it from playtimePersist, homeConsoleRecord and saveGameRecentsFile,
// freezing the screen for 3–7 s as a game was opened. The bytes are made on the
// caller's thread (they read data only that thread owns); only the write goes
// to a goroutine, and a newer write of the same file makes an older one that
// has not started yet unnecessary.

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
	return atomicWriteLatestPerm(path, data, 0o644, wait, onErr)
}

// atomicWriteLatestPerm is atomicWriteLatest with the file's permissions.
func atomicWriteLatestPerm(path string, data []byte, perm os.FileMode, wait bool, onErr func(error)) error {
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
		return AtomicWrite(path, data, perm)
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
