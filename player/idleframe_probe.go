package main

// idleframe_probe.go — PERF-12's headless proof.
//
// `JukaHub --idle-frame-alloc-check` (or --home-frame-alloc-check, or
// JUKAHUB_IDLE_FRAME_ALLOC_CHECK=1) waits for a quiet Home frame, measures the
// cached-frame fast path, then opens the Games library and Downloads in turn
// and measures each the same way. It prints what every batch saw and exits
// non-zero if a cached frame allocates. The suite drives it with SDL's dummy
// video driver (homeidleframe_check_test.go).

import (
	"os"
	"runtime"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	idleFrameCheckRuns    = 200
	idleFrameCheckBatches = 8
	// idleFrameCheckTimeout bounds the wait for one screen to settle. Start-up
	// reads the card and the media index, and a busy machine (another build
	// running beside the suite) slows that down; waiting longer costs nothing
	// when the app settles in the usual few seconds.
	idleFrameCheckTimeout = 60 * time.Second
	// idleFrameCheckSlack is the low-water mark a batch of cached frames may
	// hold and still count as clean.
	//
	// The heap counter is the whole process's. A batch of 200 copies takes a
	// couple of milliseconds, so no timer of the fast path's own can fire
	// inside one; what does land in it is any other goroutine allocating
	// meanwhile — the library index, an artwork lookup, a network poll — and
	// that arrives in bursts of tens or hundreds, which made this check pass on
	// one run and fail on the next. A per-frame allocation is not a burst: it
	// is in every batch, so the cheapest batch still carries one per frame.
	// Taking the low-water mark over several batches separates the two for
	// good: background work can only add to a batch. 200 frames of a per-frame
	// allocation is seven times the slack.
	idleFrameCheckSlack = 28
)

var idleFrameCheckScreens = [...]struct {
	kind quietScreenKind
	name string
}{
	{quietScreenHome, "home"},
	{quietScreenLibrary, "library"},
	{quietScreenDownloads, "downloads"},
}

var homeFrameCheck struct {
	on             bool
	stage          int
	started        time.Time
	done           bool
	measuring      bool
	fixtureApplied bool
}

func homeFrameCheckStart() bool {
	on := false
	for _, key := range []string{"JUKAHUB_IDLE_FRAME_ALLOC_CHECK", "JUKAHUB_HOME_FRAME_ALLOC_CHECK"} {
		if os.Getenv(key) != "" {
			on = true
		}
	}
	for _, arg := range os.Args[1:] {
		if arg == "--idle-frame-alloc-check" || arg == "--home-frame-alloc-check" {
			on = true
		}
	}
	if !on {
		return false
	}
	homeFrameCheck.on = true
	homeFrameCheck.started = time.Now()
	return true
}

func homeStillCheckHit(renderer *sdl.Renderer, config *Config) {
	if !homeFrameCheck.on || homeFrameCheck.done || homeFrameCheck.measuring || homeFrameCheck.stage >= len(idleFrameCheckScreens) {
		return
	}
	// Measure only once the deferred start-up queue has drained: its tasks run
	// on the main loop and can repaint the screen or start downloads while a
	// batch is counting allocations.
	if quickStartupTasksLeft() {
		return
	}
	want := idleFrameCheckScreens[homeFrameCheck.stage]
	if homeStill.kind != want.kind {
		return
	}
	logInfo("probe", "idle-frame-alloc-check: %s first quiet cache hit after %dms",
		want.name, time.Since(homeFrameCheck.started).Milliseconds())
	switch want.kind {
	case quietScreenLibrary:
		systems, games, collections, views, problem := probeLibraryFixtureState()
		if problem != "" {
			homeFrameCheck.done = true
			logWarn("probe", "idle-frame-alloc-check: library FAIL, the populated fixture is wrong: %s (%d rows, %d games, %d collections, %d view entries)",
				problem, systems, games, collections, views)
			os.Exit(1)
		}
		logInfo("probe", "idle-frame-alloc-check: library fixture: %d rows, %d games, %d collection rows, %d view entries",
			systems, games, collections, views)
	case quietScreenDownloads:
		queued, rows, problem := probeDownloadFixtureState()
		if problem != "" {
			homeFrameCheck.done = true
			logWarn("probe", "idle-frame-alloc-check: downloads FAIL, the populated fixture is wrong: %s (%d queue rows, %d panel rows)",
				problem, queued, rows)
			os.Exit(1)
		}
		logInfo("probe", "idle-frame-alloc-check: downloads fixture: %d queue rows, %d panel rows", queued, rows)
	}
	homeFrameCheck.measuring = true
	minCopy, minFast, batches, copied, attempts := idleFrameCheckMeasure(renderer, config, want.name)
	homeFrameCheck.measuring = false
	switch {
	case batches == 0:
		homeFrameCheck.done = true
		logWarn("probe", "idle-frame-alloc-check: %s FAIL, the cached frame was never used: %d frames copied in %d attempts",
			want.name, copied, attempts)
		os.Exit(1)
	case batches < idleFrameCheckBatches:
		homeFrameCheck.done = true
		logWarn("probe", "idle-frame-alloc-check: %s FAIL, the screen did not hold still for %d clean batches: got %d after %d attempts",
			want.name, idleFrameCheckBatches, batches, attempts)
		os.Exit(1)
	case minCopy > idleFrameCheckSlack:
		// No timer is involved in the copy, so this one is the real thing.
		homeFrameCheck.done = true
		logWarn("probe", "idle-frame-alloc-check: %s FAIL, copying the cached frame allocated at best %d times in a batch of %d (slack %d): that is one allocation per frame",
			want.name, minCopy, idleFrameCheckRuns, idleFrameCheckSlack)
		os.Exit(1)
	case minFast > idleFrameCheckSlack:
		homeFrameCheck.done = true
		logWarn("probe", "idle-frame-alloc-check: %s FAIL, the fast path allocated at best %d times in a batch of %d frames (slack %d): that is one allocation per frame",
			want.name, minFast, idleFrameCheckRuns, idleFrameCheckSlack)
		os.Exit(1)
	}
	logInfo("probe", "idle-frame-alloc-check: %s PASS, best batch of %d frames allocated %d copying and %d on the fast path (slack %d), %d batches, %d frames copied",
		want.name, idleFrameCheckRuns, minCopy, minFast, idleFrameCheckSlack, batches, copied)
	homeFrameCheck.stage++
	homeFrameCheck.started = time.Now()
	switch homeFrameCheck.stage {
	case 1:
		logInfo("probe", "idle-frame-alloc-check: opening the Games library")
		homeFrameCheck.fixtureApplied = false
		openGameLibraryPanel()
		frameMarkDirty()
	case 2:
		logInfo("probe", "idle-frame-alloc-check: opening Downloads")
		closeGameLibraryPanel()
		installIdleProbeDownloadFixture()
		openDownloadsPanel()
		frameMarkDirty()
	default:
		os.Exit(0)
	}
}

// idleFrameCheckMeasure runs the batches and prints what each one saw, so a
// failure can be read rather than guessed at. It returns the cheapest batch's
// allocations for the copy alone and for the whole fast path, how many batches
// counted, how many frames were really copied and how many attempts it took.
//
// The copy is measured on its own first: it is one texture copy with no timer
// in it, so allocations there are per frame and nothing else. The fast path is
// measured whole, after it, through homeStillFrameFast — the same call the
// main loop makes: drain queued work, copy the cached frame, then run the
// frame ticks. A batch whose cache stopped being used part-way (the screen
// changed or queued work landed) is no evidence either way, so it is retried
// instead of counted.
func idleFrameCheckMeasure(renderer *sdl.Renderer, config *Config, screen string) (minCopy, minFast uint64, batches, copied, attempts int) {
	minCopy, minFast = ^uint64(0), ^uint64(0)
	for batches < idleFrameCheckBatches && attempts < idleFrameCheckBatches*3 {
		attempts++
		var before, after runtime.MemStats

		runtime.GC()
		runtime.ReadMemStats(&before)
		copyOK := 0
		for i := 0; i < idleFrameCheckRuns; i++ {
			if homeStillFrameCopyQuiet(renderer, config) {
				copyOK++
			}
		}
		runtime.ReadMemStats(&after)
		copyDelta := after.Mallocs - before.Mallocs

		runtime.GC()
		runtime.ReadMemStats(&before)
		start := time.Now()
		fastOK := 0
		for i := 0; i < idleFrameCheckRuns; i++ {
			if homeStillFrameFast(renderer, config) {
				fastOK++
			}
		}
		elapsed := time.Since(start)
		runtime.ReadMemStats(&after)
		delta := after.Mallocs - before.Mallocs

		if copyOK < idleFrameCheckRuns || fastOK < idleFrameCheckRuns {
			logInfo("probe", "idle-frame-alloc-check: %s attempt %d: the cache was used for %d of %d copy frames and %d of %d fast frames (screen changed); retried",
				screen, attempts, copyOK, idleFrameCheckRuns, fastOK, idleFrameCheckRuns)
			continue
		}
		batches++
		copied += copyOK
		if copyDelta < minCopy {
			minCopy = copyDelta
		}
		if delta < minFast {
			minFast = delta
		}
		logInfo("probe", "idle-frame-alloc-check: %s batch %d: copy %d allocations over %d frames, fast path %d over %d frames in %dms",
			screen, batches, copyDelta, copyOK, delta, fastOK, elapsed.Milliseconds())
	}
	if batches == 0 {
		return 0, 0, 0, copied, attempts
	}
	return minCopy, minFast, batches, copied, attempts
}

// homeFrameCheckTimeoutCheck is called from the main loop so a missing cache
// hit fails the check instead of hanging.
func homeFrameCheckTimeoutCheck() {
	if !homeFrameCheck.on || homeFrameCheck.done {
		return
	}
	// The library's own first scan runs on open; once it lands, install the
	// populated fixture so the measured grid is not the empty screen.
	if homeFrameCheck.stage == 1 && !homeFrameCheck.fixtureApplied && gameLib.open && !gameLib.scanning {
		installIdleProbeLibraryFixture()
		homeFrameCheck.fixtureApplied = true
		frameMarkDirty()
	}
	// The start-up queue can spend a while on background checks; that wait is
	// not a screen failing to settle, so it does not count against the limit.
	if quickStartupTasksLeft() {
		homeFrameCheck.started = time.Now()
		return
	}
	if time.Since(homeFrameCheck.started) > idleFrameCheckTimeout {
		homeFrameCheck.done = true
		name := "?"
		if homeFrameCheck.stage < len(idleFrameCheckScreens) {
			name = idleFrameCheckScreens[homeFrameCheck.stage].name
		}
		logWarn("probe", "idle-frame-alloc-check: %s did not reach a quiet cache hit within %s", name, idleFrameCheckTimeout)
		os.Exit(1)
	}
}
