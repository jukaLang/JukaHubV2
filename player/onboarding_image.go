package main

import (
	_ "embed"
	"sync"

	"github.com/veandco/go-sdl2/img"
	"github.com/veandco/go-sdl2/sdl"
)

//go:embed onboarding_buttons.png
var onboardingButtonsPNG []byte

var (
	onboardingButtonsTex   *sdl.Texture
	onboardingButtonsOnce  sync.Once
	onboardingButtonsLoad  func(*sdl.Renderer)
)

func onboardingButtonsTexture(renderer *sdl.Renderer) *sdl.Texture {
	onboardingButtonsOnce.Do(func() {
		if renderer == nil || len(onboardingButtonsPNG) == 0 {
			return
		}
		rwops, err := sdl.RWFromMem(onboardingButtonsPNG)
		if err != nil {
			return
		}
		defer rwops.Close()
		tex, err := img.LoadTextureRW(renderer, rwops, false)
		if err != nil {
			return
		}
		onboardingButtonsTex = tex
	})
	return onboardingButtonsTex
}

// onboardingDrawButtonsImage draws the button-mapping image on the "Move around
// JukaHub" step, below the body text. It returns the height it used.
func onboardingDrawButtonsImage(renderer *sdl.Renderer, x, y, maxW int32) int32 {
	tex := onboardingButtonsTexture(renderer)
	if tex == nil {
		return 0
	}
	var w, h int32
	if _, _, qw, qh, err := tex.Query(); err == nil {
		w, h = qw, qh
	}
	if w == 0 || h == 0 {
		return 0
	}
	// Scale to fit maxW while keeping aspect ratio.
	scale := float64(maxW) / float64(w)
	if scale > 1 {
		scale = 1
	}
	dw := int32(float64(w) * scale)
	dh := int32(float64(h) * scale)
	if dw < 1 || dh < 1 {
		return 0
	}
	dst := sdl.Rect{X: x, Y: y, W: dw, H: dh}
	renderer.Copy(tex, nil, &dst)
	return dh
}
