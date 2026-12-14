package main

// stallwatch.go: the frame-stall watchdog. The main loop stamps a heartbeat
// at the top of every iteration (the parked loop behind a game and the dark
// dock's idle loop included); a goroutine notices when no stamp has come for
// stallWatchLimit and writes ONE warning per stall into the app log with the
// main goroutine's stack, so a device report shows where the UI hung. When
// the loop moves again a second line says how long it was stuck. Cheap: a
// clock read per frame and a 250 ms ticker; no UI.
//
// Only the time the app should be drawing counts. While it is parked on
// purpose — a game in front, the screen off, the panel parked for a sleep —
// no frame is expected, so that time is never a freeze and no line is
// written.

import (
	"bytes"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	// stallWatchLimit and stallWatchTick are variables so a test can run the
	// same watcher on a shorter clock. Nothing changes them in the app.
	stallWatchLimit = 1500 * time.Millisecond
	stallWatchTick  = 250 * time.Millisecond
)

const (
	// stallWatchStackMax caps the main goroutine's stack in the log line; the
	// frames that matter are at the top.
	stallWatchStackMax = 6 << 10
)

// stallBeatNanos is the monotonic time of the last heartbeat (nanoseconds
// since stallWatchEpoch); 0 = not armed (before the first frame, after the
// loop ended).
var stallBeatNanos atomic.Int64

var stallWatchEpoch = time.Now()

var stallWatchOnce sync.Once

// stallParked is published by the main loop every pass: true when the app is
// parked on purpose and no frame is expected.
var stallParked atomic.Bool

// stallWatchParked tells the watchdog whether this pass should draw. Parked
// time is dropped from the measurement; it can never be a freeze.
func stallWatchParked(parked bool) { stallParked.Store(parked) }

// stallWatchStamp records one loop iteration. Every path through the loop
// calls it, the parked game loop included, so a game that owns the screen is
// never reported as a stall.
func stallWatchStamp() {
	stallBeatNanos.Store(int64(time.Since(stallWatchEpoch)) | 1)
}

// stallWatchBeat is called by the main loop once per iteration. The first
// call starts the watcher.
func stallWatchBeat() {
	stallWatchStamp()
	stallWatchOnce.Do(func() { go stallWatchRun(nil) })
}

// stallWatchStop disarms the watchdog: the loop has ended and the teardown,
// which has its own exit watchdog, may legitimately take longer.
func stallWatchStop() {
	stallBeatNanos.Store(0)
}

// stallWatchRun is the watcher. stop ends it (a test's own run); the app's
// run passes nil, so only the ticker ever fires.
func stallWatchRun(stop <-chan struct{}) {
	t := time.NewTicker(stallWatchTick)
	defer t.Stop()
	var reported int64 // the beat a warning was already written for
	// lastTick and resumed tell a frozen process from a stuck UI thread: when
	// this goroutine itself missed its ticks for longer than the limit, the
	// whole process was stopped (a desktop's sleep, where Windows' monotonic
	// clock keeps counting; a debugger), and the wait is measured from then.
	lastTick := time.Since(stallWatchEpoch)
	var resumed time.Duration
	// parkedFrom is the last tick the app was parked: after a game hands the
	// screen back or the panel wakes, the measurement starts here, not at a
	// beat that came before the park.
	var parkedFrom time.Duration
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		now := time.Since(stallWatchEpoch)
		if now-lastTick > stallWatchLimit {
			resumed = now
		}
		lastTick = now
		if stallParked.Load() {
			// No frame is expected right now: a game owns the screen, the
			// screen is off, or a sleep parked the panel. Drop any stall that
			// began before the park, and start the clock again from here.
			reported = 0
			parkedFrom = now
			continue
		}
		beat := stallBeatNanos.Load()
		if beat == 0 {
			reported = 0
			continue
		}
		from := time.Duration(beat)
		if parkedFrom > from {
			from = parkedFrom
		}
		if resumed > from {
			from = resumed
		}
		since := now - from
		if reported != 0 && beat != reported {
			// The loop moved on: say how long the stall lasted.
			logWarn("stall", "UI thread responsive again after %s",
				time.Duration(beat-reported).Round(10*time.Millisecond))
			reported = 0
		}
		if since < stallWatchLimit || beat == reported {
			continue
		}
		reported = beat
		// The card's free space rides along: a full card is one of the few
		// things that can stop a write long enough to freeze the screen.
		space := ""
		if free, known := cardSpaceReading(); known {
			space = formatBytes(uint64(free)) + " free on the card; "
		}
		logWarn("stall", "UI thread has not finished a frame for %s; %smain goroutine:\n%s",
			since.Round(10*time.Millisecond), space, stallWatchMainStack())
	}
}

// stallWatchMainStack returns goroutine 1 (main, which runs the SDL loop)
// trimmed to stallWatchStackMax, plus a one-line count of the others by
// state, so a lock or a channel the main thread waits on can be matched to
// the goroutine holding it on a later report.
func stallWatchMainStack() string {
	buf := make([]byte, 256<<10)
	n := runtime.Stack(buf, true)
	buf = buf[:n]
	var mainG []byte
	states := map[string]int{}
	for _, g := range bytes.Split(buf, []byte("\n\n")) {
		if bytes.HasPrefix(g, []byte("goroutine 1 [")) {
			mainG = g
			continue
		}
		head := g
		if i := bytes.IndexByte(head, '\n'); i >= 0 {
			head = head[:i]
		}
		if a, b := bytes.IndexByte(head, '['), bytes.IndexByte(head, ']'); a >= 0 && b > a {
			st := string(head[a+1 : b])
			if c := strings.IndexByte(st, ','); c >= 0 {
				st = st[:c]
			}
			states[st]++
		}
	}
	if mainG == nil {
		mainG = []byte("(main goroutine not found)")
	}
	if len(mainG) > stallWatchStackMax {
		mainG = append(mainG[:stallWatchStackMax:stallWatchStackMax], "\n…"...)
	}
	var sb strings.Builder
	sb.Write(mainG)
	if len(states) > 0 {
		sb.WriteString("\nother goroutines:")
		for st, c := range states {
			sb.WriteString(" ")
			sb.WriteString(st)
			sb.WriteString("=")
			sb.WriteString(strconv.Itoa(c))
		}
	}
	return sb.String()
}
