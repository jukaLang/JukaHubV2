package main

// screentransition.go — the animation between screens.
//
// Variables.Transition chooses how a new screen arrives: none (the default,
// an instant switch), fade, swipe-up, swipe-down or tv-static. Reduce motion
// snaps every style to none. The phase names stay fade-out (leaving the old
// screen) and fade-in (the new screen has arrived) so every input gate and
// departure/arrival hook keeps working whichever animation is drawn.

import (
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

func screenTransitionOptions(*Config) []setOption {
	return []setOption{
		{Value: TransitionNone, Label: "None", Note: "Switch screens instantly"},
		{Value: TransitionFade, Label: "Fade in", Note: "Fade through the theme background"},
		{Value: TransitionSwipeUp, Label: "Swipe up", Note: "The screen slides up and the next arrives from below"},
		{Value: TransitionSwipeDown, Label: "Swipe down", Note: "The screen slides down and the next arrives from above"},
		{Value: TransitionTVStatic, Label: "TV static", Note: "A burst of static between screens"},
	}
}

func screenTransitionLabel(v string) string {
	switch v {
	case TransitionFade:
		return "Fade in"
	case TransitionSwipeUp:
		return "Swipe up"
	case TransitionSwipeDown:
		return "Swipe down"
	case TransitionTVStatic:
		return "TV static"
	}
	return "None"
}

// screenTransitionRow is Theme & look → Screen transition.
func screenTransitionRow() setRow {
	return setRow{
		ID: "screenTransition", Label: "Screen transition", Kind: setKindChoice,
		Detail: func(c *Config) string {
			if c != nil && effectiveReducedMotion(c) && screenTransitionStored(c) != TransitionNone {
				return "Reduce motion is on, so screens switch instantly"
			}
			return "How a new screen arrives"
		},
		Options: screenTransitionOptions,
		Current: func(c *Config) int {
			v := screenTransitionKind(c)
			for i, o := range screenTransitionOptions(c) {
				if o.Value == v {
					return i
				}
			}
			return 0
		},
		Sheet:      screenTransitionOptions,
		SheetValue: func(c *Config) string { return screenTransitionKind(c) },
		SheetTitle: "Screen transition",
		Choose:     screenTransitionChoose,
	}
}

// screenTransitionChoose stores the style. Picking an animated style turns
// Reduce motion off through Quick Settings' own path so the choice is visible
// straight away, just as choosing Comfy or Snappy in Animations does.
func screenTransitionChoose(c *Config, value string) {
	if c == nil {
		return
	}
	switch value {
	case TransitionNone, TransitionFade, TransitionSwipeUp, TransitionSwipeDown, TransitionTVStatic:
	default:
		return
	}
	c.Variables.Transition = value
	dropCustomMirror(c, "transition")
	if value != TransitionNone && effectiveReducedMotion(c) {
		setQSWrite(qsActionReducedMotion)(c, false)
	}
	saveUserConfigDebounced(userConfigFromVariables(c))
	if screenTransitionKind(c) == value {
		setToast("Screen transition: " + screenTransitionLabel(value))
	}
}

// renderSceneTransition advances the running scene change and draws its
// fade/static overlay. Swipe scenes are drawn by sceneTransitionSceneFrame.
func renderSceneTransition(renderer *sdl.Renderer, config *Config) {
	if transitionPhase != "fade-out" && transitionPhase != "fade-in" {
		return
	}
	phase := transitionPhase
	kind := screenTransitionKind(config)
	if kind == TransitionNone {
		if phase == "fade-out" {
			completeSceneTransition(config)
			if transitionPhase == "fade-in" {
				transitionPhase = "none"
			}
		} else {
			transitionPhase = "none"
		}
		sceneFadeAlpha = 0
		sceneSnap.ready = false
		return
	}
	elapsed := float64(sdl.GetTicks64() - sceneFadeStart)
	alive := !uiSceneFadeDone(config, phase, elapsed)
	if phase == "fade-out" {
		if !alive {
			// Finish the old screen's half of the effect before switching, so
			// the covered frame is not a flash of the old screen uncovered.
			sceneFadeAlpha = 255
			switch kind {
			case TransitionFade:
				drawSceneFadeScrim(renderer)
			case TransitionTVStatic:
				renderTVStaticOverlay(renderer, config, phase, elapsed)
			}
			completeSceneTransition(config)
			sceneSnap.ready = false
			return
		}
		sceneFadeAlpha = uiSceneScrimAlpha(config, phase, elapsed)
	} else {
		if !alive {
			sceneFadeAlpha = 0
			transitionPhase = "none"
			sceneSnap.ready = false
			return
		}
		sceneFadeAlpha = uiSceneScrimAlpha(config, phase, elapsed)
	}
	switch kind {
	case TransitionFade:
		drawSceneFadeScrim(renderer)
	case TransitionTVStatic:
		renderTVStaticOverlay(renderer, config, phase, elapsed)
	}
}

func drawSceneFadeScrim(renderer *sdl.Renderer) {
	if renderer == nil || sceneFadeAlpha == 0 {
		return
	}
	scrim := uiSceneScrimColor()
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	renderer.SetDrawColor(scrim.R, scrim.G, scrim.B, sceneFadeAlpha)
	_ = renderer.FillRect(&sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight})
	renderer.SetDrawColor(accentColor.R, accentColor.G, accentColor.B, sceneFadeAlpha/2)
	_ = renderer.FillRect(&sdl.Rect{X: 0, Y: screenHeight - 4, W: screenWidth, H: 4})
}

// ── Swipe transitions ──────────────────────────────────────────────────

type sceneSnapKey struct {
	phase string
	scene int
	start uint64
}

var sceneSnap struct {
	renderer    *sdl.Renderer
	tex         *sdl.Texture
	w, h        int32
	unsupported bool
	ready       bool
	key         sceneSnapKey
}

// sceneTransitionTexture returns the full-screen snapshot target used by the
// swipe styles. Like uiLayerTexture it drops the cache when the renderer
// changes and gives up when the backend has no render targets.
func sceneTransitionTexture(renderer *sdl.Renderer) *sdl.Texture {
	if renderer == nil {
		return nil
	}
	if sceneSnap.renderer != renderer {
		sceneSnap.tex, sceneSnap.w, sceneSnap.h = nil, 0, 0
		sceneSnap.renderer = renderer
		sceneSnap.unsupported = false
		sceneSnap.ready = false
	}
	if sceneSnap.unsupported {
		return nil
	}
	if sceneSnap.tex != nil && sceneSnap.w == screenWidth && sceneSnap.h == screenHeight {
		return sceneSnap.tex
	}
	if sceneSnap.tex != nil {
		sceneSnap.tex.Destroy()
		sceneSnap.tex = nil
	}
	sceneSnap.ready = false
	if !renderer.RenderTargetSupported() {
		sceneSnap.unsupported = true
		return nil
	}
	tex, err := renderer.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_TARGET, screenWidth, screenHeight)
	if err != nil || tex == nil {
		sceneSnap.unsupported = true
		return nil
	}
	_ = tex.SetBlendMode(sdl.BLENDMODE_NONE)
	sceneSnap.tex, sceneSnap.w, sceneSnap.h = tex, screenWidth, screenHeight
	return tex
}

func captureSceneSnapshot(renderer *sdl.Renderer, config *Config) bool {
	tex := sceneTransitionTexture(renderer)
	if tex == nil {
		return false
	}
	prev := renderer.GetRenderTarget()
	hadClip := renderer.IsClipEnabled()
	clip := renderer.GetClipRect()
	if err := renderer.SetRenderTarget(tex); err != nil {
		sceneSnap.tex, sceneSnap.w, sceneSnap.h = nil, 0, 0
		sceneSnap.unsupported = true
		sceneSnap.ready = false
		return false
	}
	_ = renderer.SetClipRect(nil)
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_NONE)
	bg := uiSceneScrimColor()
	renderer.SetDrawColor(bg.R, bg.G, bg.B, 255)
	_ = renderer.Clear()
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	renderScene(renderer, config, config.Scenes[currentSceneIndex])
	_ = renderer.SetRenderTarget(prev)
	if hadClip {
		_ = renderer.SetClipRect(&clip)
	} else {
		_ = renderer.SetClipRect(nil)
	}
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	return true
}

// sceneTransitionSceneFrame draws the current scene sliding out or in for the
// swipe styles and reports whether it handled the scene draw. The old screen
// slides off the theme background during fade-out, then the new screen slides
// in from the opposite edge during fade-in.
func sceneTransitionSceneFrame(renderer *sdl.Renderer, config *Config) bool {
	if renderer == nil || config == nil || currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) {
		return false
	}
	if transitionPhase != "fade-out" && transitionPhase != "fade-in" {
		return false
	}
	kind := screenTransitionKind(config)
	if kind != TransitionSwipeUp && kind != TransitionSwipeDown {
		return false
	}
	phase := transitionPhase
	key := sceneSnapKey{phase: phase, scene: currentSceneIndex, start: sceneFadeStart}
	if !sceneSnap.ready || sceneSnap.key != key {
		if !captureSceneSnapshot(renderer, config) {
			return false
		}
		sceneSnap.key = key
		sceneSnap.ready = true
	}
	if sceneSnap.tex == nil {
		return false
	}
	bg := uiSceneScrimColor()
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_NONE)
	renderer.SetDrawColor(bg.R, bg.G, bg.B, 255)
	_ = renderer.FillRect(&sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight})
	elapsed := float64(sdl.GetTicks64() - sceneFadeStart)
	dur := uiSceneFadeMS(config, phase)
	p := 0.0
	if dur > 0 {
		p = uiClamp01(elapsed / dur)
	}
	offset := sceneTransitionSlideOffset(kind, phase, p)
	_ = renderer.Copy(sceneSnap.tex, nil, &sdl.Rect{X: 0, Y: offset, W: screenWidth, H: screenHeight})
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	return true
}

func sceneTransitionSlideOffset(kind, phase string, p float64) int32 {
	p = p * p * (3 - 2*p)
	h := float64(screenHeight)
	switch kind {
	case TransitionSwipeUp:
		if phase == "fade-out" {
			return -int32(p * h)
		}
		return int32((1 - p) * h)
	case TransitionSwipeDown:
		if phase == "fade-out" {
			return int32(p * h)
		}
		return -int32((1 - p) * h)
	}
	return 0
}

// ── TV static transition ───────────────────────────────────────────────

const (
	tvStaticW = 160
	tvStaticH = 90
)

var tvStaticState struct {
	renderer    *sdl.Renderer
	tex         *sdl.Texture
	pixels      []uint32
	unsupported bool
	frame       uint64
}

func tvStaticTexture(renderer *sdl.Renderer) *sdl.Texture {
	if renderer == nil {
		return nil
	}
	if tvStaticState.renderer != renderer {
		tvStaticState.renderer = renderer
		tvStaticState.tex = nil
		tvStaticState.pixels = nil
		tvStaticState.unsupported = false
	}
	if tvStaticState.unsupported {
		return nil
	}
	if tvStaticState.tex == nil {
		tex, err := renderer.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_STREAMING, tvStaticW, tvStaticH)
		if err != nil || tex == nil {
			tvStaticState.unsupported = true
			return nil
		}
		tvStaticState.tex = tex
		tvStaticState.pixels = make([]uint32, tvStaticW*tvStaticH)
	}
	seed := uint64(sdl.GetTicks64())*0x9E3779B97F4A7C15 +
		tvStaticState.frame*0xBF58476D1CE4E5B9 + 0x94D049BB133111EB
	tvStaticState.frame++
	for i := range tvStaticState.pixels {
		seed ^= seed << 13
		seed ^= seed >> 7
		seed ^= seed << 17
		v := uint32(seed >> 56)
		tvStaticState.pixels[i] = 0xFF000000 | (v << 16) | (v << 8) | v
	}
	if err := tvStaticState.tex.Update(nil, unsafe.Pointer(&tvStaticState.pixels[0]), tvStaticW*4); err != nil {
		return nil
	}
	return tvStaticState.tex
}

func renderTVStaticOverlay(renderer *sdl.Renderer, config *Config, phase string, elapsedMS float64) {
	if renderer == nil {
		return
	}
	dur := uiSceneFadeMS(config, phase)
	if dur <= 0 {
		return
	}
	p := uiClamp01(elapsedMS / dur)
	p = p * p * (3 - 2*p)
	intensity := p
	if phase == "fade-in" {
		intensity = 1 - p
	}
	if intensity <= 0 {
		return
	}
	alpha := uint8(intensity*255 + 0.5)
	if alpha == 0 {
		return
	}
	if tex := tvStaticTexture(renderer); tex != nil {
		if alpha == 255 {
			_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_NONE)
			_ = tex.SetBlendMode(sdl.BLENDMODE_NONE)
		} else {
			_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
			_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
			_ = tex.SetAlphaMod(alpha)
		}
		_ = renderer.Copy(tex, nil, &sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight})
		_ = tex.SetAlphaMod(255)
		_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
	} else {
		_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
		renderer.SetDrawColor(180, 180, 180, alpha)
		_ = renderer.FillRect(&sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight})
	}
	bandA := uint8(intensity*70 + 0.5)
	if bandA > 0 {
		bandY := int32(p*float64(screenHeight+48)) - 24
		_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
		renderer.SetDrawColor(255, 255, 255, bandA)
		_ = renderer.FillRect(&sdl.Rect{X: 0, Y: bandY, W: screenWidth, H: 28})
		renderer.SetDrawColor(0, 0, 0, bandA/2)
		_ = renderer.FillRect(&sdl.Rect{X: 0, Y: bandY + 28, W: screenWidth, H: 8})
	}
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
}
