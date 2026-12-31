package main

// stallwatch_test.go — the main loop's stall watchdog must stay quiet while a
// game owns the screen. That loop parks, sleeps 100 ms and starts over; its
// heartbeat is at the top of every pass, so no pass is silent. The test runs
// the same cadence on a shorter clock and then proves a real stop still logs.
//
// The second test covers a park with no beat at all (a screen off, a
// suspend): parked time is dropped, so a normal sleep writes nothing.

import (
	"strings"
	"testing"
	"time"
)

func stallWatchLinesSince(mark uint64) []string { return appLog.LinesSince(mark, 0) }

func stallWatchHasStallLine(lines []string) bool {
	for _, line := range lines {
		if strings.Contains(line, "stall: UI thread has not finished") {
			return true
		}
	}
	return false
}

func TestStallWatchIgnoresParkedTime(t *testing.T) {
	stallWatchParked(false)
	oldLimit, oldTick := stallWatchLimit, stallWatchTick
	stallWatchLimit, stallWatchTick = 250*time.Millisecond, 20*time.Millisecond
	defer func() {
		stallWatchLimit, stallWatchTick = oldLimit, oldTick
		stallWatchParked(false)
	}()

	stallBeatNanos.Store(0)
	defer stallBeatNanos.Store(0)
	mark := appLog.Mark()

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		stallWatchRun(stop)
	}()
	defer func() {
		close(stop)
		<-done
	}()

	// A game is in front or the screen is off: the app parks on purpose and
	// no beat comes for three times the limit.
	stallWatchParked(true)
	time.Sleep(750 * time.Millisecond)
	if lines := stallWatchLinesSince(mark); stallWatchHasStallLine(lines) {
		t.Fatalf("parked time wrote a stall line: %v", lines)
	}

	// The app draws again: no catch-up for the time it was parked.
	stallWatchParked(false)
	stallWatchStamp()
	time.Sleep(50 * time.Millisecond)
	if lines := stallWatchLinesSince(mark); stallWatchHasStallLine(lines) {
		t.Fatalf("the park was counted as a stall: %v", lines)
	}

	// A real stop of the loop, while it should draw, is still caught.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !stallWatchHasStallLine(stallWatchLinesSince(mark)) {
		time.Sleep(20 * time.Millisecond)
	}
	if !stallWatchHasStallLine(stallWatchLinesSince(mark)) {
		t.Fatal("a stopped loop wrote no stall line after the park")
	}
}

func TestStallWatchStaysQuietWhileAGameOwnsTheScreen(t *testing.T) {
	stallWatchParked(false)
	oldLimit, oldTick := stallWatchLimit, stallWatchTick
	stallWatchLimit, stallWatchTick = 250*time.Millisecond, 20*time.Millisecond
	defer func() { stallWatchLimit, stallWatchTick = oldLimit, oldTick }()

	stallBeatNanos.Store(0)
	defer stallBeatNanos.Store(0)
	mark := appLog.Mark()

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		stallWatchRun(stop)
	}()
	defer func() {
		close(stop)
		<-done
	}()

	// The parked game loop: one beat per pass, 100 ms apart.
	for i := 0; i < 10; i++ {
		stallWatchStamp()
		time.Sleep(100 * time.Millisecond)
	}
	if lines := stallWatchLinesSince(mark); stallWatchHasStallLine(lines) {
		t.Fatalf("the parked loop wrote a stall line: %v", lines)
	}

	// A real stop of the loop is still caught within a couple of seconds.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !stallWatchHasStallLine(stallWatchLinesSince(mark)) {
		time.Sleep(20 * time.Millisecond)
	}
	if !stallWatchHasStallLine(stallWatchLinesSince(mark)) {
		t.Fatal("a stopped loop wrote no stall line")
	}
}
