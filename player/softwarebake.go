package main

import "github.com/veandco/go-sdl2/sdl"

// bakeSoftwareTexture paints into a fresh RGBA software surface and uploads
// the result as one texture for renderer. It is the shared bake path for
// caches that must not switch the frame's render target: the surface is
// cleared transparent, painted with blending on, and uploaded once.
//
// It returns nil when the surface, software renderer or upload cannot be
// made, so the caller keeps its direct painter.
func bakeSoftwareTexture(renderer *sdl.Renderer, w, h int32, paint func(*sdl.Renderer, int32, int32)) *sdl.Texture {
	if renderer == nil || w <= 0 || h <= 0 {
		return nil
	}
	surface, err := sdl.CreateRGBSurfaceWithFormat(0, w, h, 32, sdl.PIXELFORMAT_RGBA8888)
	if err != nil {
		return nil
	}
	defer surface.Free()
	sw, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil {
		return nil
	}
	func() {
		defer sw.Destroy()
		_ = sw.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
		_ = sw.SetDrawColor(0, 0, 0, 0)
		_ = sw.Clear()
		paint(sw, w, h)
	}()
	tex, err := renderer.CreateTextureFromSurface(surface)
	if err != nil || tex == nil {
		if tex != nil {
			tex.Destroy()
		}
		return nil
	}
	_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
	return tex
}
