package main

// framestats.go — the frame-time histogram.
//
// render_bench_test.go and the memory harness compare cost *relative to the
// desktop they run on*, which is enough to catch a regression in review and
// useless for the question a handheld owner actually asks: does this build hold
// its frame budget on a Smart Pro? That number can only be measured on the
// device, so the main loop keeps a histogram of how long each iteration takes —
// input, scene logic, drawing and Present — and logs it.
//
// Two kinds of frame are counted apart. "Still frames" (stillframes.go) parks
// Home on a saved picture and redraws once a second by design; averaging those
// 1 fps redraws together with the frames the user actually drove produced a
// headline like "9.1 fps" for a UI that answers in 10 ms. So every presented
// frame is tagged interactive (an input, an animation, a scene change, the first
// frames of a start) or idle (the 1 Hz safety redraw), and the log line and the
// diagnostics report state the interactive figures — the ones the user feels —
// with the idle redraws named as redraws, not as frames-per-second.
//
// The buckets follow the budgets that matter on the hardware rather than even
// steps: 8 ms is half a 60 Hz frame, 17 ms is a whole one, 33 ms is 30 fps, 50 ms
// is a hitch you feel, and 100 ms is a stall. A percentile is therefore reported
// as an upper bound ("p50 ≤8ms") — honest about being a bucket, and precise
// enough to see which side of a vsync a frame landed on.
//
// The line describes the window that just ended, not the session: a boot that
// started slowly would otherwise make every later report look bad. The lifetime
// histogram is kept for the diagnostics report, which is what a bug report
// carries. Logging runs once a minute — enough to watch a long session, small
// enough for the 2000-line ring buffer — and JUKAHUB_FRAMESTATS=1 switches to a
// 5-second window for a focused measurement.

import (
	"fmt"
	"os"
	"runtime"
	"sync"
	"time"
)

// frameBucketBoundsMS are the upper edges of the histogram buckets, in
// milliseconds; a frame in the last bucket is slower than every bound.
var frameBucketBoundsMS = []float64{8, 17, 33, 50, 100}

const (
	// frameBucketOverflow indexes the "slower than every bound" bucket.
	frameBucketOverflow = 5
	// frameStatsLogInterval is the normal reporting cadence.
	frameStatsLogInterval = time.Minute
	// frameStatsProbeInterval is the cadence when JUKAHUB_FRAMESTATS=1 asks for
	// a measurement session.
	frameStatsProbeInterval = 5 * time.Second
	// frameMissBudgetMS is the bound the "over" share is stated against: one
	// 60 Hz frame. Isolated misses are survivable; a steady percentage is not.
	frameMissBudgetMS = 17
	// frameStatsRateMin is how many interactive frames a figure needs before it
	// is quoted as a rate: a handful of frames is not a frame rate.
	frameStatsRateMin = 100
)

// frameHistogram is one set of buckets: all frames, or the interactive subset.
type frameHistogram struct {
	Buckets [frameBucketOverflow + 1]uint64
	Frames  uint64
	SumMS   float64
	MaxMS   float64
}

func (h *frameHistogram) add(ms float64) {
	if h == nil {
		return
	}
	h.Buckets[bucketForMS(ms)]++
	h.Frames++
	h.SumMS += ms
	if ms > h.MaxMS {
		h.MaxMS = ms
	}
}

// frameTimeSnapshot is one histogram reading. It is used for the total frames
// of a sample, with the interactive subset beside it and the idle redraws as a
// count (their duration is the 1 Hz cadence, not a frame cost worth a figure).
type frameTimeSnapshot struct {
	Frames  uint64
	Buckets [frameBucketOverflow + 1]uint64
	AvgMS   float64
	MaxMS   float64
	// Elapsed is how long the sample covers: the window for a log line, the
	// session for the report. It is what turns frame counts into a rate.
	Elapsed time.Duration
	// Interactive is the frames drawn for an input, an animation or a start;
	// nil when the sample recorded none.
	Interactive *frameTimeSnapshot
	// Idle is how many presented frames were the 1 Hz still-frame redraw.
	Idle uint64
}

// snapshotOf turns a histogram into a reading over the given span.
func (h frameHistogram) snapshotOf(elapsed time.Duration) frameTimeSnapshot {
	snap := frameTimeSnapshot{
		Frames:  h.Frames,
		Buckets: h.Buckets,
		MaxMS:   h.MaxMS,
		Elapsed: elapsed,
	}
	if h.Frames > 0 {
		snap.AvgMS = h.SumMS / float64(h.Frames)
	}
	return snap
}

// frameStatsState is the live histogram. One global instance is fed by the main
// loop; tests build their own, so a test run cannot disturb the report.
type frameStatsState struct {
	mu sync.Mutex

	// lifetime
	all         frameHistogram
	interactive frameHistogram
	idle        uint64
	started     time.Time

	// current window
	windowAll         frameHistogram
	windowInteractive frameHistogram
	windowIdle        uint64
	windowStart       time.Time

	// logInterval is the reporting cadence.
	logInterval time.Duration
	// now is the clock, swappable so a test can age a window without sleeping.
	now func() time.Time
}

var frameStats = newFrameStats()

func newFrameStats() *frameStatsState {
	interval := frameStatsLogInterval
	if os.Getenv("JUKAHUB_FRAMESTATS") == "1" {
		interval = frameStatsProbeInterval
	}
	return &frameStatsState{logInterval: interval, now: time.Now}
}

// frameStatsRecord adds one frame's duration and logs a line when the window has
// run out. It is called from the main loop after Present, so what it counts is
// the work a frame costs — not the idle delay that follows it. interactive is
// the loop's own answer to "did something ask for this frame".
func frameStatsRecord(d time.Duration, interactive bool) {
	if line, ok := frameStats.add(d, interactive, frameStats.now()); ok {
		logInfo("frames", "%s", line)
	}
}

// add records one frame and reports whether the window ended, with the line to
// log. The clock is a parameter so the gating is testable without waiting a
// minute of wall time.
func (s *frameStatsState) add(d time.Duration, interactive bool, now time.Time) (string, bool) {
	if d < 0 {
		d = 0
	}
	ms := float64(d) / float64(time.Millisecond)

	s.mu.Lock()
	defer s.mu.Unlock()

	s.all.add(ms)
	if interactive {
		s.interactive.add(ms)
	} else {
		s.idle++
	}
	if s.started.IsZero() {
		s.started = now
	}

	s.windowAll.add(ms)
	if interactive {
		s.windowInteractive.add(ms)
	} else {
		s.windowIdle++
	}
	if s.windowStart.IsZero() {
		s.windowStart = now
	}
	if now.Sub(s.windowStart) < s.logInterval {
		return "", false
	}

	line := s.windowLocked(now).LogLine()
	s.windowAll = frameHistogram{}
	s.windowInteractive = frameHistogram{}
	s.windowIdle = 0
	s.windowStart = now
	return line, true
}

// snapshot is the reading DiagnosticsText prints: lifetime figures.
func (s *frameStatsState) snapshot() frameTimeSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	var elapsed time.Duration
	if !s.started.IsZero() {
		elapsed = s.now().Sub(s.started)
	}
	return s.readingLocked(s.all, s.interactive, s.idle, elapsed)
}

// windowLocked is the reading for the window that just ended. Caller holds mu.
func (s *frameStatsState) windowLocked(now time.Time) frameTimeSnapshot {
	var elapsed time.Duration
	if !s.windowStart.IsZero() {
		elapsed = now.Sub(s.windowStart)
	}
	return s.readingLocked(s.windowAll, s.windowInteractive, s.windowIdle, elapsed)
}

// readingLocked assembles one reading from its two histograms.
func (s *frameStatsState) readingLocked(all, interactive frameHistogram, idle uint64, elapsed time.Duration) frameTimeSnapshot {
	snap := all.snapshotOf(elapsed)
	snap.Idle = idle
	if interactive.Frames > 0 {
		inner := interactive.snapshotOf(elapsed)
		snap.Interactive = &inner
	}
	return snap
}

// bucketForMS is the histogram slot a frame of this length lands in. The bounds
// are inclusive, so a frame that took exactly 17 ms is still inside the 60 Hz
// budget rather than counted as a miss.
func bucketForMS(ms float64) int {
	for i, bound := range frameBucketBoundsMS {
		if ms <= bound {
			return i
		}
	}
	return frameBucketOverflow
}

// percentMS is the upper bound of the bucket the p-th percentile falls in, or
// the observed maximum when that is the overflow bucket.
func (s frameTimeSnapshot) percentMS(p float64) float64 {
	if s.Frames == 0 || p <= 0 {
		return 0
	}
	target := p * float64(s.Frames)
	var seen uint64
	for i, n := range s.Buckets {
		seen += n
		if float64(seen) >= target {
			if i >= len(frameBucketBoundsMS) {
				return s.MaxMS
			}
			return frameBucketBoundsMS[i]
		}
	}
	return s.MaxMS
}

// cumulativeShare is the fraction of frames at or under a bound.
func (s frameTimeSnapshot) cumulativeShare(bound float64) float64 {
	if s.Frames == 0 {
		return 0
	}
	var under uint64
	for i, n := range s.Buckets {
		if i >= len(frameBucketBoundsMS) || frameBucketBoundsMS[i] > bound {
			break
		}
		under += n
	}
	return float64(under) / float64(s.Frames)
}

// fps is the average frame rate of the sample.
func (s frameTimeSnapshot) fps() float64 {
	if s.Elapsed <= 0 || s.Frames == 0 {
		return 0
	}
	return float64(s.Frames) / s.Elapsed.Seconds()
}

// interactiveSnapshot is the interactive subset, or an empty reading when the
// sample has none.
func (s frameTimeSnapshot) interactiveSnapshot() frameTimeSnapshot {
	if s.Interactive != nil {
		return *s.Interactive
	}
	return frameTimeSnapshot{}
}

// interactiveRated reports whether the interactive frames are enough to quote as
// a rate at all.
func (s frameTimeSnapshot) interactiveRated() bool {
	return s.interactiveSnapshot().Frames >= frameStatsRateMin
}

// LogLine describes one window. The interactive figures come first because they
// are what the user feels; the idle redraws are named as redraws so a 1 fps
// still-frame cadence can never be mistaken for a 1 fps UI.
func (s frameTimeSnapshot) LogLine() string {
	if s.Frames == 0 {
		return fmt.Sprintf("[frame] last %s: no frames presented", shortDuration(s.Elapsed))
	}
	in := s.interactiveSnapshot()
	if in.Frames == 0 {
		return fmt.Sprintf("[frame] last %s: 0 interactive, %d idle redraws (1 fps by design), max %.0fms",
			shortDuration(s.Elapsed), s.Idle, s.MaxMS)
	}
	line := fmt.Sprintf("[frame] last %s: %d interactive (avg %.1fms, p99 <=%.0fms, over %dms %.1f%%), %d idle redraws",
		shortDuration(s.Elapsed), in.Frames, in.AvgMS, in.percentMS(0.99),
		frameMissBudgetMS, (1-in.cumulativeShare(frameMissBudgetMS))*100, s.Idle)
	if os.Getenv("JUKAHUB_FRAMESTATS") == "1" {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		line += fmt.Sprintf(" | mem alloc=%.1fMB sys=%.1fMB", float64(m.Alloc)/1024/1024, float64(m.Sys)/1024/1024)
	}
	return line
}

// diagnosticsLines are the report lines: the session's interactive figures, the
// idle redraws beside them, then the share table a maintainer reads to see where
// the frames went.
func (s frameTimeSnapshot) diagnosticsLines() []string {
	if s.Frames == 0 {
		return []string{"Frame time   : no frames measured yet"}
	}
	span := ""
	if s.Elapsed > 0 {
		span = " in " + shortDuration(s.Elapsed)
	}
	in := s.interactiveSnapshot()
	var interactive string
	switch {
	case in.Frames == 0:
		interactive = fmt.Sprintf("none interactive, %d idle redraws (1 fps by design)", s.Idle)
	case !s.interactiveRated():
		// A few frames are not a frame rate: the average is stated, the rate
		// is not claimed.
		interactive = fmt.Sprintf("%d frames, too few to rate (avg %.1fms); %d idle redraws (1 fps by design)",
			in.Frames, in.AvgMS, s.Idle)
	default:
		interactive = fmt.Sprintf("%d frames, avg %.1fms (~%.0f fps equivalent), p99 ≤%.0fms; %d idle redraws (1 fps by design)",
			in.Frames, in.AvgMS, fpsFromAvgMS(in.AvgMS), in.percentMS(0.99), s.Idle)
	}
	return []string{
		fmt.Sprintf("Frame time   : %d frames%s — interactive: %s", s.Frames, span, interactive),
		fmt.Sprintf("Frame share  : ≤8ms %.1f%%, ≤17ms %.1f%%, ≤33ms %.1f%%, >33ms %.1f%% (all frames, idle included)",
			s.cumulativeShare(8)*100, s.cumulativeShare(17)*100, s.cumulativeShare(33)*100,
			(1-s.cumulativeShare(33))*100),
	}
}

// fpsFromAvgMS is the frame rate an average frame time implies — the "~60 fps
// equivalent" the report quotes for interactive frames.
func fpsFromAvgMS(avgMS float64) float64 {
	if avgMS <= 0 {
		return 0
	}
	return 1000 / avgMS
}

// shortDuration renders a sample length compactly: "58s", "5m", "1m30s".
func shortDuration(d time.Duration) string {
	if d <= 0 {
		return "0s"
	}
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	mins := int(d / time.Minute)
	secs := int((d % time.Minute) / time.Second) // not nanoseconds ("31m8000000000s")
	if secs == 0 {
		return fmt.Sprintf("%dm", mins)
	}
	return fmt.Sprintf("%dm%ds", mins, secs)
}
