package main

// screen_flip.go — turn the whole picture 180° for a handheld held upside
// down or with its cables at the top (MustardOS's screen flip).
//
// The frame is drawn into an off-screen texture while the setting is on, the
// same way 3D anaglyph captures it (anaglyph.go), and copied back to the
// screen rotated 180° in screenFlipEnd. The setting is off by default, so the
// normal frame path keeps no extra copy. When both 3D anaglyph and screen flip
// are on, the anaglyph composite lands in the flip texture first and the whole
// result is turned over.

import (
	"github.com/veandco/go-sdl2/sdl"
)

const screenFlipKey = "screenFlip"

var screenFlipTex *sdl.Texture
var screenFlipCapturing bool

// screenFlipEnabled reports Settings → Display → "Flip screen 180°".
func screenFlipEnabled(config *Config) bool {
	if config == nil {
		return false
	}
	return customBool(config.Variables.Custom, screenFlipKey, false)
}

// screenFlipSet stores the switch and drops the cached texture when it goes
// off. Main thread.
func screenFlipSet(config *Config, on bool) {
	if config == nil {
		return
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	setStoreBool(config, screenFlipKey, on)
	if !on {
		screenFlipCleanup()
	}
}

// screenFlipSettingsRow is Settings → Display → "Flip screen 180°".
func screenFlipSettingsRow() setRow {
	return setRow{
		ID:     screenFlipKey,
		Label:  "Flip screen 180°",
		Kind:   setKindToggle,
		Detail: setStatic("Turn the picture upside down for a handheld held the other way"),
		Get:    screenFlipEnabled,
		Set: func(c *Config, on bool) {
			screenFlipSet(c, on)
			setToast("Flip screen: " + setOnOff(on))
		},
	}
}

// screenFlipBegin starts a captured frame when the flip is on.
func screenFlipBegin(renderer *sdl.Renderer, config *Config) {
	screenFlipCapturing = false
	if renderer == nil || screenWidth <= 0 || screenHeight <= 0 || !screenFlipEnabled(config) {
		return
	}
	if screenFlipTex != nil {
		_, _, w, h, err := screenFlipTex.Query()
		if err != nil || w != screenWidth || h != screenHeight {
			screenFlipTex.Destroy()
			screenFlipTex = nil
		}
	}
	if screenFlipTex == nil {
		tex, err := renderer.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_TARGET, screenWidth, screenHeight)
		if err != nil {
			logWarn("screenflip", "texture create failed: %v", err)
			screenFlipSet(config, false)
			_ = renderer.SetRenderTarget(nil)
			return
		}
		screenFlipTex = tex
	}
	if err := renderer.SetRenderTarget(screenFlipTex); err != nil {
		logWarn("screenflip", "set target failed: %v", err)
		_ = renderer.SetRenderTarget(nil)
		screenFlipCleanup()
		screenFlipSet(config, false)
		return
	}
	screenFlipCapturing = true
	_ = renderer.SetDrawColor(0, 0, 0, 255)
	_ = renderer.Clear()
}

// screenFlipCompositeTarget is the target the 3D anaglyph composite draws onto:
// the flip texture while a flipped frame is being captured, else the screen.
func screenFlipCompositeTarget() *sdl.Texture {
	if screenFlipCapturing {
		return screenFlipTex
	}
	return nil
}

// screenFlipEnd copies the captured frame back to the screen, rotated 180°.
func screenFlipEnd(renderer *sdl.Renderer, config *Config) {
	if renderer == nil || !screenFlipCapturing {
		return
	}
	screenFlipCapturing = false
	if err := renderer.SetRenderTarget(nil); err != nil {
		logWarn("screenflip", "reset target failed: %v", err)
		screenFlipSet(config, false)
		screenFlipCleanup()
		return
	}
	if screenFlipTex == nil {
		return
	}
	_ = renderer.SetDrawColor(0, 0, 0, 255)
	_ = renderer.Clear()
	dst := sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}
	if err := renderer.CopyEx(screenFlipTex, nil, &dst, 180, nil, sdl.FLIP_NONE); err != nil {
		logWarn("screenflip", "copy failed: %v", err)
	}
}

// screenFlipCleanup releases the cached frame texture.
func screenFlipCleanup() {
	if screenFlipTex != nil {
		screenFlipTex.Destroy()
		screenFlipTex = nil
	}
	screenFlipCapturing = false
}
