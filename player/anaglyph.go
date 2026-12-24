package main

import (
	"github.com/veandco/go-sdl2/sdl"
)

const anaglyphOffset = 2

var anaglyphTex *sdl.Texture

// anaglyphEnabled reports whether the red/cyan 3D view is on.
func anaglyphEnabled(config *Config) bool {
	if config == nil || config.Variables.Custom == nil {
		return false
	}
	v, ok := config.Variables.Custom["anaglyph3d"]
	if !ok {
		return false
	}
	b, _ := v.(bool)
	return b
}

// machinesAnaglyphEnabled reports whether Machines renders its own anaglyph.
func machinesAnaglyphEnabled(config *Config) bool {
	if config == nil || config.Variables.Custom == nil {
		return false
	}
	v, ok := config.Variables.Custom["machinesAnaglyph3d"]
	if !ok {
		// Default off: 3D anaglyph is opt-in.
		return false
	}
	b, _ := v.(bool)
	return b
}

// anaglyphBegin switches rendering to an off-screen texture when 3D is on,
// so the frame can be composited as red-cyan later.
func anaglyphBegin(renderer *sdl.Renderer, config *Config) {
	if !anaglyphEnabled(config) || screenWidth <= 0 || screenHeight <= 0 {
		// Make sure no stale texture target survives when 3D is off.
		if renderer != nil {
			_ = renderer.SetRenderTarget(nil)
		}
		return
	}
	// Recreate the texture if the window size changed, so a stale target
	// cannot survive a resize.
	if anaglyphTex != nil {
		_, _, w, h, err := anaglyphTex.Query()
		if err != nil || w != screenWidth || h != screenHeight {
			anaglyphTex.Destroy()
			anaglyphTex = nil
		}
	}
	if anaglyphTex == nil {
		tex, err := renderer.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_TARGET, screenWidth, screenHeight)
		if err != nil {
			logWarn("anaglyph", "texture create failed: %v", err)
			// Self-heal: disable anaglyph so the UI keeps rendering normally.
			if config != nil {
				if config.Variables.Custom == nil {
					config.Variables.Custom = map[string]interface{}{}
				}
				config.Variables.Custom["anaglyph3d"] = false
			}
			anaglyphCleanup()
			if renderer != nil {
				_ = renderer.SetRenderTarget(nil)
			}
			return
		}
		anaglyphTex = tex
	}
	if err := renderer.SetRenderTarget(anaglyphTex); err != nil {
		logWarn("anaglyph", "set target failed: %v", err)
		// Do not leave a render target set; fall back to normal rendering.
		_ = renderer.SetRenderTarget(nil)
		anaglyphTex.Destroy()
		anaglyphTex = nil
		return
	}
	// Start opaque: the additive composite scales each pixel by its alpha.
	_ = renderer.SetDrawColor(0, 0, 0, 255)
	_ = renderer.Clear()
}

// anaglyphEnd composites the captured frame into red/cyan anaglyph channels.
func anaglyphEnd(renderer *sdl.Renderer, config *Config) {
	if !anaglyphEnabled(config) || screenWidth <= 0 || screenHeight <= 0 {
		if renderer != nil {
			_ = renderer.SetRenderTarget(nil)
		}
		return
	}
	if anaglyphTex == nil {
		if renderer != nil {
			_ = renderer.SetRenderTarget(nil)
		}
		// Texture missing while enabled: turn off to avoid a stuck black screen.
		if config != nil && anaglyphEnabled(config) {
			if config.Variables.Custom == nil {
				config.Variables.Custom = map[string]interface{}{}
			}
			config.Variables.Custom["anaglyph3d"] = false
			anaglyphCleanup()
		}
		return
	}
	if err := renderer.SetRenderTarget(nil); err != nil {
		logWarn("anaglyph", "reset target failed: %v", err)
		if config != nil {
			if config.Variables.Custom == nil {
				config.Variables.Custom = map[string]interface{}{}
			}
			config.Variables.Custom["anaglyph3d"] = false
		}
		anaglyphCleanup()
		return
	}
	renderer.SetDrawColor(0, 0, 0, 255)
	renderer.Clear()
	eyeW := screenWidth - 2*anaglyphOffset
	if eyeW < 1 {
		eyeW = 1
	}
	leftX := (screenWidth - eyeW) / 2 - anaglyphOffset
	rightX := (screenWidth - eyeW) / 2 + anaglyphOffset
	// Add both eyes onto black. The blend mode belongs to the texture: the
	// renderer's draw blend mode does not apply to Copy, so without this the
	// second eye overwrites the first.
	anaglyphTex.SetBlendMode(sdl.BLENDMODE_ADD)
	anaglyphTex.SetColorMod(255, 0, 0)
	renderer.Copy(anaglyphTex, nil, &sdl.Rect{X: leftX, Y: 0, W: eyeW, H: screenHeight})
	anaglyphTex.SetColorMod(0, 255, 255)
	renderer.Copy(anaglyphTex, nil, &sdl.Rect{X: rightX, Y: 0, W: eyeW, H: screenHeight})
	anaglyphTex.SetColorMod(255, 255, 255)
}

// anaglyphCleanup releases the cached texture.
func anaglyphCleanup() {
	if anaglyphTex != nil {
		anaglyphTex.Destroy()
		anaglyphTex = nil
	}
}