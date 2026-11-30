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
	"time"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

var homeStill struct {
	tex   *sdl.Texture
	pix   []byte
	valid bool
	hits  uint64
	miss  uint64
}

// homeStillFrameCopy presents the last quiet frame, if it still applies.
func homeStillFrameCopy(renderer *sdl.Renderer, config *Config) bool {
	if renderer == nil || config == nil || !homeStill.valid || screenshotRequested ||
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
	w, h := screenWidth, screenHeight
	if w <= 0 || h <= 0 {
		return
	}
	pitch := int(w) * 4
	if homeStill.pix == nil {
		homeStill.pix = make([]byte, pitch*int(h))
	}
	if err := renderer.ReadPixels(nil, sdl.PIXELFORMAT_ARGB8888, unsafe.Pointer(&homeStill.pix[0]), pitch); err != nil {
		homeStill.valid = false
		return
	}
	if homeStill.tex == nil {
		tex, err := renderer.CreateTexture(uint32(sdl.PIXELFORMAT_ARGB8888), sdl.TEXTUREACCESS_STATIC, w, h)
		if err != nil || tex == nil {
			return
		}
		homeStill.tex = tex
	}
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
	homeStill.pix = nil
}

// homeStillFrameInvalidate drops the cached frame without touching its
// texture: something changed, the next frame must be drawn.
func homeStillFrameInvalidate() { homeStill.valid = false }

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
// CLI the suite drives with the dummy video driver; it prints one line and
// exits non-zero if the fast path allocates.

const (
	homeFrameCheckRuns    = 200
	homeFrameCheckBatches = 5
	homeFrameCheckTimeout = 20 * time.Second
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
		clean := 0
		var worst uint64
		for batch := 0; batch < homeFrameCheckBatches; batch++ {
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			for i := 0; i < homeFrameCheckRuns; i++ {
				_ = homeStillFrameCopyQuiet(renderer, config)
				homeStillFrameTicks(config)
			}
			runtime.ReadMemStats(&after)
			delta := after.Mallocs - before.Mallocs
			if delta == 0 {
				clean++
			} else if delta > worst {
				worst = delta
			}
		}
		homeFrameCheck.done = true
		if clean == 0 {
			logWarn("probe", "home-frame-alloc-check: FAIL, up to %d allocations over %d cached frames", worst, homeFrameCheckRuns)
			os.Exit(1)
		}
		logInfo("probe", "home-frame-alloc-check: PASS clean=%d/%d runs=%d", clean, homeFrameCheckBatches, homeFrameCheckRuns)
		os.Exit(0)
	}
	homeFrameCheck.runs++
}

// homeStillFrameCopyQuiet is the copy without the check recursion.
func homeStillFrameCopyQuiet(renderer *sdl.Renderer, config *Config) bool {
	if renderer == nil || config == nil || !homeStill.valid || !stillQuiet(config, time.Now()) {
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
