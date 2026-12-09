package main

// homeidleframe.go — a quiet Home is presented from one cached frame.
//
// PERF-12: an idle Home used to re-assemble every label, shape and status
// widget about once a second even though none of them changed. The first quiet
// frame is read back into a texture; later quiet frames copy it and run only
// the ticks that must keep running (the power key, brightness keys and spoken
// navigation). Any change makes stillQuiet false, the cache invalid, and the
// next frame is drawn and captured again.

import (
	"os"
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

var homeStill struct {
	tex   *sdl.Texture
	pix   []byte
	texW  int32
	texH  int32
	valid bool
	hits  uint64
	miss  uint64
}

// homeStillFrameCopy presents the last quiet frame, if it still applies.
func homeStillFrameCopy(renderer *sdl.Renderer, config *Config) bool {
	if renderer == nil || config == nil || !homeStill.valid || homeStillDirty.Load() || screenshotRequested ||
		frameDirtyFlag.Load() || volumeHUDVisible() || !stillQuiet(config, time.Now()) {
		homeStill.valid = false
		homeStill.miss++
		return false
	}
	if homeStill.tex == nil {
		return false
	}
	_ = renderer.SetRenderTarget(nil)
	_ = renderer.SetClipRect(nil)
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_NONE)
	if err := renderer.Copy(homeStill.tex, nil, nil); err != nil {
		homeStill.valid = false
		homeStill.miss++
		return false
	}
	homeStill.hits++
	homeStillCheckHit(renderer, config)
	return true
}

// homeStillFrameCapture keeps the frame just drawn, if Home is quiet.
func homeStillFrameCapture(renderer *sdl.Renderer, config *Config) {
	if renderer == nil || config == nil || frameDirtyFlag.Load() || !stillQuiet(config, time.Now()) {
		homeStill.valid = false
		return
	}
	// The read is the renderer's viewport, not the canvas: SDL writes it into
	// the buffer at the pitch given here, so the buffer has to hold the whole
	// output. The canvas can be smaller than the window it is letterboxed
	// into (a resized desktop window, a panel that is not the canvas), and a
	// buffer made for the canvas alone would be written past its end — the
	// heap corruption that later shows up as an unrelated crash inside an SDL
	// call. Every other reader in the tree sizes from GetOutputSize for the
	// same reason (screenshot.go, castcap.go, voicescreen.go, magnifier.go),
	// and screenshotmode.go's own log note says the window may be scaled.
	w, h, err := renderer.GetOutputSize()
	if err != nil || w <= 0 || h <= 0 {
		homeStill.valid = false
		return
	}
	pitch := int(w) * 4
	need := pitch * int(h)
	if cap(homeStill.pix) < need {
		homeStill.pix = make([]byte, need)
	}
	homeStill.pix = homeStill.pix[:need]
	if err := renderer.ReadPixels(nil, sdl.PIXELFORMAT_ARGB8888, unsafe.Pointer(&homeStill.pix[0]), pitch); err != nil {
		homeStill.valid = false
		return
	}
	if homeStill.tex == nil || homeStill.texW != w || homeStill.texH != h {
		if homeStill.tex != nil {
			homeStill.tex.Destroy()
			homeStill.tex = nil
		}
		tex, err := renderer.CreateTexture(uint32(sdl.PIXELFORMAT_ARGB8888), sdl.TEXTUREACCESS_STATIC, w, h)
		if err != nil || tex == nil {
			homeStill.valid = false
			return
		}
		homeStill.tex = tex
		homeStill.texW, homeStill.texH = w, h
	}
	homeStillDirty.Store(false)
	if err := homeStill.tex.Update(nil, unsafe.Pointer(&homeStill.pix[0]), pitch); err != nil {
		homeStill.valid = false
		return
	}
	homeStill.valid = true
}

// homeStillFrameReset drops the cached frame (theme, canvas or renderer
// changes).
func homeStillFrameReset() {
	homeStill.valid = false
	homeStill.tex = nil
	homeStill.texW, homeStill.texH = 0, 0
	homeStill.pix = nil
}

// homeStillDirty is set by any goroutine that must force a redraw (a toast
// from a worker, a settings change). It exists because homeStill.valid belongs
// to the frame loop: a worker writing it directly was a data race under -race.
var homeStillDirty atomic.Bool

// homeStillFrameInvalidate drops the cached frame without touching its
// texture: something changed, the next frame must be drawn.
func homeStillFrameInvalidate() { homeStillDirty.Store(true) }

// homeStillFrameFast is the loop's quiet branch: present the cached frame and
// run the ticks that must not wait for a draw.
func homeStillFrameFast(renderer *sdl.Renderer, config *Config) bool {
	if !homeStillFrameCopy(renderer, config) {
		return false
	}
	homeStillFrameTicks(config)
	return true
}

func homeStillFrameTicks(config *Config) {
	powerKeyTick(config, false)
	hwKeysTick(config, false)
	brightnessFrameTick()
	homeFocusGlide.endFrame()
	narrateEndFrame(config)
}

// ── Headless allocation check ─────────────────────────────────────────────
//
// `JukaHub --home-frame-alloc-check` waits for a quiet Home frame, then runs
// the fast path many times and measures Go's heap counter around it. It is the
// CLI the suite drives with the dummy video driver: it prints what every batch
// saw, so a failure can be read rather than guessed at, and exits non-zero if
// the fast path allocates per frame.

const (
	homeFrameCheckRuns    = 200
	homeFrameCheckBatches = 8
	// homeFrameCheckTimeout is how long the check waits for the app to reach a
	// Home it leaves alone. Start-up reads the card and the media index, so a
	// loaded machine (another build running beside the suite) took longer than
	// the 20 s this used to allow and failed the check without anything being
	// wrong with the cache. Waiting longer costs nothing when the app settles in
	// the usual few seconds.
	homeFrameCheckTimeout = 90 * time.Second
	// homeFrameCheckSlack is the low-water mark a batch of cached frames may
	// hold and still count as clean.
	//
	// The heap counter is the whole process's. A batch of 200 copies takes a
	// couple of milliseconds, so no timer of the fast path's own can fire inside
	// one (the smallest of them is 100 ms); what does land in it is any other
	// goroutine allocating meanwhile — the library index, an artwork lookup, a
	// network poll — and that arrives in bursts of tens or hundreds, which is
	// exactly what made this check pass on one run and fail on the next.
	//
	// A per-frame allocation is not a burst: it is in every batch, so the
	// cheapest batch still carries one per frame. Taking the low-water mark over
	// several batches therefore separates the two for good: background work can
	// only add to a batch, never subtract from it. 200 frames of a per-frame
	// allocation is seven times the slack.
	homeFrameCheckSlack = 28
)

var homeFrameCheck struct {
	on      bool
	started time.Time
	runs    int
	done    bool
}

func homeFrameCheckStart() bool {
	on := os.Getenv("JUKAHUB_HOME_FRAME_ALLOC_CHECK") != ""
	for _, arg := range os.Args[1:] {
		if arg == "--home-frame-alloc-check" {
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
	if !homeFrameCheck.on || homeFrameCheck.done {
		return
	}
	if homeFrameCheck.runs == 0 {
		logInfo("probe", "home-frame-alloc-check: first quiet cache hit after %dms", time.Since(homeFrameCheck.started).Milliseconds())
		minCopy, minFast, batches, copied, attempts := homeFrameCheckMeasure(renderer, config)
		homeFrameCheck.done = true
		switch {
		case batches == 0:
			logWarn("probe", "home-frame-alloc-check: FAIL, the cached frame was never used: %d frames copied in %d attempts", copied, attempts)
			os.Exit(1)
		case minCopy > homeFrameCheckSlack:
			// No timer is involved in the copy, so this one is the real thing.
			logWarn("probe", "home-frame-alloc-check: FAIL, copying the cached frame allocated at best %d times in a batch of %d (slack %d): that is one allocation per frame",
				minCopy, homeFrameCheckRuns, homeFrameCheckSlack)
			os.Exit(1)
		case minFast > homeFrameCheckSlack:
			logWarn("probe", "home-frame-alloc-check: FAIL, the fast path allocated at best %d times in a batch of %d frames (slack %d): that is one allocation per frame",
				minFast, homeFrameCheckRuns, homeFrameCheckSlack)
			os.Exit(1)
		}
		logInfo("probe", "home-frame-alloc-check: PASS, best batch of %d frames allocated %d copying and %d on the fast path (slack %d), %d batches, %d frames copied",
			homeFrameCheckRuns, minCopy, minFast, homeFrameCheckSlack, batches, copied)
		os.Exit(0)
	}
	homeFrameCheck.runs++
}

// homeFrameCheckMeasure runs the batches and prints what each one saw, so a
// failure can be read rather than guessed at. It returns the cheapest batch's
// allocations for the copy alone and for the whole fast path, how many batches
// counted, how many frames were really copied and how many attempts it took.
//
// The copy is measured on its own first: it is one texture copy with no timer
// in it, so allocations there are per frame and nothing else. The fast path is
// measured whole, after it, because that is what the loop runs. A batch whose
// cache stopped being used part-way (Home changed under the check) copied
// nothing and is no evidence either way, so it is retried instead of counted.
func homeFrameCheckMeasure(renderer *sdl.Renderer, config *Config) (minCopy, minFast uint64, batches, copied, attempts int) {
	minCopy, minFast = ^uint64(0), ^uint64(0)
	for batches < homeFrameCheckBatches && attempts < homeFrameCheckBatches*3 {
		attempts++
		var before, after runtime.MemStats

		runtime.GC()
		runtime.ReadMemStats(&before)
		copyOK := 0
		for i := 0; i < homeFrameCheckRuns; i++ {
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
		for i := 0; i < homeFrameCheckRuns; i++ {
			if homeStillFrameCopyQuiet(renderer, config) {
				fastOK++
			}
			homeStillFrameTicks(config)
		}
		elapsed := time.Since(start)
		runtime.ReadMemStats(&after)
		delta := after.Mallocs - before.Mallocs

		if fastOK < homeFrameCheckRuns/2 {
			logInfo("probe", "home-frame-alloc-check: attempt %d: the cache was used for %d of %d frames (Home changed); retried",
				attempts, fastOK, homeFrameCheckRuns)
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
		logInfo("probe", "home-frame-alloc-check: batch %d: copy %d allocations over %d frames, fast path %d over %d frames in %dms",
			batches, copyDelta, copyOK, delta, fastOK, elapsed.Milliseconds())
	}
	if batches == 0 {
		return 0, 0, 0, copied, attempts
	}
	return minCopy, minFast, batches, copied, attempts
}

// homeStillFrameCopyQuiet is the copy without the check recursion.
func homeStillFrameCopyQuiet(renderer *sdl.Renderer, config *Config) bool {
	if renderer == nil || config == nil || !homeStill.valid || homeStillDirty.Load() || !stillQuiet(config, time.Now()) {
		return false
	}
	if homeStill.tex == nil {
		return false
	}
	_ = renderer.SetRenderTarget(nil)
	_ = renderer.SetClipRect(nil)
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_NONE)
	return renderer.Copy(homeStill.tex, nil, nil) == nil
}

// homeFrameCheckTimeoutCheck is called from the main loop so a missing cache
// hit fails the check instead of hanging.
func homeFrameCheckTimeoutCheck() {
	if !homeFrameCheck.on || homeFrameCheck.done {
		return
	}
	if time.Since(homeFrameCheck.started) > homeFrameCheckTimeout {
		homeFrameCheck.done = true
		logWarn("probe", "home-frame-alloc-check: no quiet cache hit within %s", homeFrameCheckTimeout)
		os.Exit(1)
	}
}
