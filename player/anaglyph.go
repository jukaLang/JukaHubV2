package main

import (
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	anaglyphKey         = "anaglyph3d"
	machinesAnaglyphKey = "machinesAnaglyph3d"
	anaglyphDepthKey    = "anaglyphDepth3d"
)

var anaglyphTex *sdl.Texture

// anaglyphEnabled reports whether the red/cyan 3D view is on.
func anaglyphEnabled(config *Config) bool {
	if config == nil || config.Variables.Custom == nil {
		return false
	}
	v, ok := config.Variables.Custom[anaglyphKey]
	if !ok {
		return false
	}
	switch val := v.(type) {
	case bool:
		return val
	case string:
		s := strings.ToLower(strings.TrimSpace(val))
		return s == "true" || s == "1" || s == "on"
	case int:
		return val != 0
	case int64:
		return val != 0
	case float64:
		return val != 0
	}
	return false
}

// machinesAnaglyphEnabled reports whether Machines renders its own anaglyph.
func machinesAnaglyphEnabled(config *Config) bool {
	if config == nil || config.Variables.Custom == nil {
		return false
	}
	v, ok := config.Variables.Custom[machinesAnaglyphKey]
	if !ok {
		// Default off: 3D anaglyph is opt-in.
		return false
	}
	switch val := v.(type) {
	case bool:
		return val
	case string:
		s := strings.ToLower(strings.TrimSpace(val))
		return s == "true" || s == "1" || s == "on"
	case int:
		return val != 0
	case int64:
		return val != 0
	case float64:
		return val != 0
	}
	return false
}

// anaglyphOffsetFor returns the base red/cyan eye offset for a screen width.
func anaglyphOffsetFor(w int32) int32 {
	switch {
	case w >= 1920:
		return 4
	case w >= 1280:
		return 4
	case w >= 1024:
		return 3
	default:
		return 2
	}
}

// anaglyphDepthCurrent returns the index (0 slight, 1 normal, 2 strong) of the
// stored depth, defaulting to Normal (1).
func anaglyphDepthCurrent(c *Config) int {
	depth := ""
	if c != nil && c.Variables.Custom != nil {
		if v, ok := c.Variables.Custom[anaglyphDepthKey].(string); ok {
			depth = v
		}
	}
	switch depth {
	case "slight":
		return 0
	case "low":
		return 1
	case "high":
		return 3
	case "strong":
		return 4
	default:
		return 2
	}
}

// anaglyphOffsetForConfig returns the eye offset for width w at the configured
// depth.
func anaglyphOffsetForConfig(w int32, c *Config) int32 {
	base := anaglyphOffsetFor(w)
	depth := ""
	if c != nil && c.Variables.Custom != nil {
		if v, ok := c.Variables.Custom[anaglyphDepthKey].(string); ok {
			depth = v
		}
	}
	switch depth {
	case "slight":
		v := (base + 1) / 2
		if v < 1 {
			v = 1
		}
		return v
	case "low":
		v := base - 1
		if v < 1 {
			v = 1
		}
		return v
	case "high":
		v := base + base/3
		if v > 8 {
			v = 8
		}
		if v < 1 {
			v = 1
		}
		return v
	case "strong":
		v := base + base/2
		if v > 8 {
			v = 8
		}
		if v < 1 {
			v = 1
		}
		return v
	default:
		return base
	}
}

// anaglyphBegin switches rendering to an off-screen texture when 3D is on,
// so the frame can be composited as red-cyan later.
func anaglyphBegin(renderer *sdl.Renderer, config *Config) {
	if !anaglyphEnabled(config) || screenWidth <= 0 || screenHeight <= 0 {
		// Make sure no stale texture target survives when 3D is off. Keep the
		// screen flip's capture target when that effect is drawing the frame.
		if renderer != nil && !screenFlipEnabled(config) {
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
				config.Variables.Custom[anaglyphKey] = false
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
		if renderer != nil && !screenFlipEnabled(config) {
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
			config.Variables.Custom[anaglyphKey] = false
			anaglyphCleanup()
		}
		return
	}
	// The composite goes straight to the screen normally, or into the screen
	// flip's texture when that effect is also on (screen_flip.go).
	if err := renderer.SetRenderTarget(screenFlipCompositeTarget()); err != nil {
		logWarn("anaglyph", "reset target failed: %v", err)
		if config != nil {
			if config.Variables.Custom == nil {
				config.Variables.Custom = map[string]interface{}{}
			}
			config.Variables.Custom[anaglyphKey] = false
		}
		anaglyphCleanup()
		return
	}
	renderer.SetDrawColor(0, 0, 0, 255)
	renderer.Clear()
	off := anaglyphOffsetForConfig(screenWidth, config)
	eyeW := screenWidth - 2*off
	if eyeW < 1 {
		eyeW = 1
	}
	leftX := (screenWidth-eyeW)/2 - off
	rightX := (screenWidth-eyeW)/2 + off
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

// ── Settings rows ─────────────────────────────────────────────────────────

func anaglyphSettingsRow() setRow {
	return setRow{
		ID: "anaglyph3d", Label: "3D anaglyph", Kind: setKindToggle,
		Detail: setStatic("Red/cyan 3D view of the whole UI"),
		Get:    anaglyphEnabled,
		Set: func(c *Config, on bool) {
			if c == nil {
				return
			}
			if c.Variables.Custom == nil {
				c.Variables.Custom = map[string]interface{}{}
			}
			setStoreBool(c, anaglyphKey, on)
			if !on {
				anaglyphCleanup()
			}
		},
	}
}

func videoAnaglyphSettingsRow() setRow {
	return setRow{
		ID: "videoAnaglyph3d", Label: "3D anaglyph (video)", Kind: setKindToggle,
		Detail: setStatic("Convert side-by-side / over-under videos"),
		Get:    videoAnaglyphEnabledIn,
		Set: func(c *Config, on bool) {
			if c == nil {
				return
			}
			if c.Variables.Custom == nil {
				c.Variables.Custom = map[string]interface{}{}
			}
			setStoreBool(c, "videoAnaglyph3d", on)
		},
	}
}

func anaglyphDepthSettingsRow() setRow {
	return setRow{
		ID: "anaglyphDepth3d", Label: "3D depth", Kind: setKindChoice,
		Detail: setStatic("How far apart the two eyes sit"),
		Options: func(*Config) []setOption {
			return []setOption{
				{Value: "slight", Label: "Slight"},
				{Value: "low", Label: "Low"},
				{Value: "normal", Label: "Normal"},
				{Value: "high", Label: "High"},
				{Value: "strong", Label: "Strong"},
			}
		},
		Current: anaglyphDepthCurrent,
		Choose: func(c *Config, value string) {
			if c == nil {
				return
			}
			switch value {
			case "slight", "low", "normal", "high", "strong":
			default:
				value = "normal"
			}
			if c.Variables.Custom == nil {
				c.Variables.Custom = map[string]interface{}{}
			}
			setStoreString(c, anaglyphDepthKey, value)
		},
	}
}

// ── Machines quick menu ───────────────────────────────────────────────────

const machinesMenuAnaglyph = 0

func machinesMenuDo(item int) {
	if item != machinesMenuAnaglyph {
		return
	}
	if appConfig == nil {
		return
	}
	if appConfig.Variables.Custom == nil {
		appConfig.Variables.Custom = map[string]interface{}{}
	}
	cur := machinesAnaglyphEnabled(appConfig)
	appConfig.Variables.Custom[machinesAnaglyphKey] = !cur
	if cur {
		// Turning off: drop the cached eye texture so it cannot be reused.
		if machinesAnaglyphTex != nil {
			machinesAnaglyphTex.Destroy()
			machinesAnaglyphTex = nil
			machinesAnaglyphW = 0
			machinesAnaglyphH = 0
		}
	}
}
