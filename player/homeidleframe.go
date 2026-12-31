package main

// homeidleframe.go — a quiet Home is presented from one cached frame.
//
// PERF-12: an idle Home used to re-assemble every label, shape and status
// widget about once a second even though none of them changed. The first quiet
// frame is read back into a texture; later quiet frames copy it and run only
// the ticks that must keep running (the power key, brightness keys and spoken
// navigation). Any change makes stillQuiet false, the cache invalid, and the
// next frame is drawn and captured again.
//
// The same texture now also holds a quiet Games library or Downloads panel
// (quietframe.go): those screens are lists, and rebuilding them for the
// one-second safety redraw allocated row slices on the render thread.

import (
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
	kind  quietScreenKind
	hits  uint64
	miss  uint64
}

// homeStillFrameCopy presents the last quiet frame, if it still applies.
func homeStillFrameCopy(renderer *sdl.Renderer, config *Config) bool {
	// Anaglyph composites after the frame is drawn and screen flip rotates it
	// after the frame is captured, so a cached frame would drop that pass.
	if anaglyphEnabled(config) || screenFlipEnabled(config) {
		homeStill.valid = false
		return false
	}
	if renderer == nil || config == nil || !homeStill.valid || homeStillDirty.Load() || screenshotRequested ||
		frameDirtyFlag.Load() || volumeHUDVisible() {
		homeStill.valid = false
		homeStill.miss++
		return false
	}
	kind := quietFrameScreen(config, time.Now())
	if kind == quietScreenNone || homeStill.kind != kind || homeStill.tex == nil {
		homeStill.valid = false
		homeStill.miss++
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

// homeStillFrameCapture keeps the frame just drawn, if the screen is quiet.
func homeStillFrameCapture(renderer *sdl.Renderer, config *Config) {
	// Never cache a frame while anaglyph or screen flip is on: the cache holds
	// the picture before those passes, and reusing it would skip them.
	if anaglyphEnabled(config) || screenFlipEnabled(config) {
		homeStill.valid = false
		return
	}
	kind := quietScreenNone
	if renderer != nil && config != nil {
		kind = quietFrameScreen(config, time.Now())
	}
	if renderer == nil || config == nil || kind == quietScreenNone || frameDirtyFlag.Load() {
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
	homeStill.kind = kind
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
	// Apply work queued by background goroutines (a finished scan, a saved-file
	// load, a toast) before testing the cache: it changes the state the quiet
	// check compares, so a changed screen is drawn instead of copied stale.
	partyTick(config)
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

// homeStillFrameCopyQuiet is the copy without the probe's recursion or the
// cache-invalidating checks the full copy does. The allocation probe calls it
// in a tight loop, so it must stay allocation-free too.
func homeStillFrameCopyQuiet(renderer *sdl.Renderer, config *Config) bool {
	if anaglyphEnabled(config) || screenFlipEnabled(config) {
		return false
	}
	if renderer == nil || config == nil || !homeStill.valid || homeStillDirty.Load() ||
		screenshotRequested || frameDirtyFlag.Load() || volumeHUDVisible() {
		return false
	}
	kind := quietFrameScreen(config, time.Now())
	if kind == quietScreenNone || homeStill.kind != kind || homeStill.tex == nil {
		return false
	}
	_ = renderer.SetRenderTarget(nil)
	_ = renderer.SetClipRect(nil)
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_NONE)
	return renderer.Copy(homeStill.tex, nil, nil) == nil
}
