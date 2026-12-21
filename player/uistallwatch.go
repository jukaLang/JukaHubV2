package main

// uistallwatch.go — the UI-thread stall watchdog.
//
// The main loop already stamps a heartbeat every iteration (stallwatch.go).
// This file adds a richer layer on top: labeled stall reports, a configurable
// threshold (default 250 ms), a stack hash, a diagnostics ring buffer of the
// last N stalls, and a non-blocking "working" overlay trigger when a stall
// exceeds 1500 ms.
//
// The watchdog never blocks input. It only records and, optionally, shows an
// overlay. All state is protected by a mutex.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// uiStallThresholdDefault is the default frame-latency threshold.
	uiStallThresholdDefault = 250 * time.Millisecond
	// uiStallOverlayThreshold is when the "working" overlay appears.
	uiStallOverlayThreshold = 1500 * time.Millisecond
	// uiStallRingSize is how many stalls the diagnostics keep.
	uiStallRingSize = 16
)

// uiStall is one recorded stall.
type uiStall struct {
	Label     string
	Duration  time.Duration
	StackHash string
	At        time.Time
}

var (
	uiStallThreshold = uiStallThresholdDefault
	uiStallMu        sync.Mutex
	uiStallRing      []uiStall
	uiStallOverlay   atomic.Bool // true while overlay is shown
)

// uiStallSetThreshold sets the stall threshold. Values below 1 ms are clamped
// to 1 ms; zero resets to the default.
func uiStallSetThreshold(d time.Duration) {
	uiStallMu.Lock()
	defer uiStallMu.Unlock()
	if d <= 0 {
		d = uiStallThresholdDefault
	}
	if d < time.Millisecond {
		d = time.Millisecond
	}
	uiStallThreshold = d
}

// uiStallThresholdValue returns the current threshold.
func uiStallThresholdValue() time.Duration {
	uiStallMu.Lock()
	defer uiStallMu.Unlock()
	return uiStallThreshold
}

// uiStallRecord records a stall with the given label and duration. It computes
// a stack hash from the current goroutine stack, appends to the ring buffer,
// and triggers the overlay if the duration exceeds 1500 ms.
func uiStallRecord(label string, duration time.Duration) {
	if duration < uiStallThresholdValue() {
		return
	}
	stack := uiStallStack()
	hash := uiStallHash(stack)

	uiStallMu.Lock()
	entry := uiStall{
		Label:     label,
		Duration:  duration,
		StackHash: hash,
		At:        time.Now(),
	}
	uiStallRing = append(uiStallRing, entry)
	if len(uiStallRing) > uiStallRingSize {
		uiStallRing = uiStallRing[len(uiStallRing)-uiStallRingSize:]
	}
	uiStallMu.Unlock()

	logWarn("uistall", "UI stall %s: %s (stack %s)", label, duration.Round(time.Millisecond), hash)

	if duration >= uiStallOverlayThreshold {
		uiStallOverlay.Store(true)
	}
}

// uiStallDismissOverlay clears the "working" overlay.
func uiStallDismissOverlay() {
	uiStallOverlay.Store(false)
}

// uiStallOverlayVisible reports whether the overlay is showing.
func uiStallOverlayVisible() bool {
	return uiStallOverlay.Load()
}

// uiStallRecent returns a copy of the last N stalls.
func uiStallRecent(n int) []uiStall {
	uiStallMu.Lock()
	defer uiStallMu.Unlock()
	if n <= 0 || n > len(uiStallRing) {
		n = len(uiStallRing)
	}
	out := make([]uiStall, n)
	copy(out, uiStallRing[len(uiStallRing)-n:])
	return out
}

// uiStallStack returns the main goroutine stack trimmed to a reasonable size.
func uiStallStack() string {
	buf := make([]byte, 64<<10)
	n := runtime.Stack(buf, false)
	return string(buf[:n])
}

// uiStallHash computes a short hash of a stack trace for deduplication.
func uiStallHash(stack string) string {
	h := sha256.Sum256([]byte(stack))
	return hex.EncodeToString(h[:8])
}

// uiStallMeasure wraps a function and records a stall if it exceeds the
// threshold. The label is used in the report.
func uiStallMeasure(label string, fn func()) {
	start := time.Now()
	fn()
	dur := time.Since(start)
	if dur >= uiStallThresholdValue() {
		uiStallRecord(label, dur)
	}
}

// uiStallDiagnostics returns a text summary of recent stalls for the
// diagnostics bundle.
func uiStallDiagnostics() string {
	uiStallMu.Lock()
	defer uiStallMu.Unlock()
	if len(uiStallRing) == 0 {
		return "no UI stalls recorded"
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("UI stalls (%d):\n", len(uiStallRing)))
	for _, s := range uiStallRing {
		sb.WriteString(fmt.Sprintf("  %s  %s  %s  %s\n",
			s.At.Format("15:04:05"), s.Label, s.Duration.Round(time.Millisecond), s.StackHash))
	}
	return sb.String()
}

// uiStallStackHash returns a hash of the current main goroutine stack, for
// tests that need a deterministic value.
func uiStallStackHash() string {
	return uiStallHash(uiStallStack())
}

// Sort stalls by duration descending (for diagnostics display).
func sortStallsByDuration(s []uiStall) {
	sort.Slice(s, func(i, j int) bool {
		return s[i].Duration > s[j].Duration
	})
}
