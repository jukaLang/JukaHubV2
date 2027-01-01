package main

// backdrop_cache.go — cache the procedural Home backdrop.
//
// Every screen stands on drawAppBackdrop (ui_glass.go): the navy base, the two
// bloom glows, then whatever ambient, water or wallpaper layers are on. With
// no wallpaper of the user's own and no animated backdrop (the living
// background, the liquid water, or a theme's own ambient effect), the base and
// the blooms are the same picture on every draw. They are baked once into a
// small texture — a quarter of the canvas size, linearly filtered, the same
// bake the liquid background makes for its base (liquidbg.go bakedSource) —
// and copied over the screen until the theme, the canvas or the renderer
// changes. The base is a flat colour and the blooms are soft gradients, so the
// smaller picture shows nothing less.
//
// The cache holds one texture per renderer and is rebuilt only when its key
// (canvas size, base colour, bloom colours) changes. A wallpaper, the living
// background, the liquid background or a theme ambient effect turns the cache
// off and the live path draws as before; so does a renderer that cannot make
// the texture.

import (
	"github.com/veandco/go-sdl2/sdl"
)

// backdropCacheKeyNow is what the cached procedural backdrop depends on: the
// canvas and the three colours drawAppBackdrop paints it from.
func backdropCacheKeyNow(config *Config, w, h int32) liquidBakeKey {
	if config == nil {
		config = appConfig
	}
	key := liquidBakeKey{
		w: w, h: h,
		bw: max(int(w)/4, 64),
		bh: max(int(h)/4, 36),
	}
	key.base = ColorBackground
	key.base.A = 255
	key.bloom1, key.bloom2 = themeBackdropBlooms(config)
	// The live draw uses only the blooms' RGB (homeGlowBlob); keep their
	// alpha out of the key so a caller's alpha never forces a rebuild.
	key.bloom1.A, key.bloom2.A = 255, 255
	return key
}

// backdropCacheApplies reports whether the procedural backdrop is still: no
// wallpaper of the user's own, no living background, no liquid water and no
// theme ambient effect. Only then is the cached picture the whole backdrop
// base; anything animated draws live on top or instead.
func backdropCacheApplies(config *Config, water liquidDrew) bool {
	if water != liquidDrewNothing || appWallpaperActive(config) {
		return false
	}
	if config == nil {
		config = appConfig
	}
	if config != nil && config.Variables.DynamicBg {
		return false
	}
	if liquidLevelOf(config) != liquidLevelOff {
		return false
	}
	return !backdropThemeAmbientActive(config)
}

// backdropThemeAmbientActive mirrors the check renderThemeAmbientBackground
// (themeambientfx.go) makes before it draws a theme's own animated backdrop.
func backdropThemeAmbientActive(config *Config) bool {
	if !uiMotionEnabled(config) {
		return false
	}
	if config == nil {
		config = appConfig
	}
	if config == nil {
		return false
	}
	name, _ := customString(config.Variables.Custom, "theme_preset")
	return themeAmbientFor(name) != nil
}

// backdropCache is the one cached procedural backdrop texture. Render thread
// only.
var backdropCache struct {
	renderer *sdl.Renderer
	tex      *sdl.Texture
	key      liquidBakeKey
	valid    bool
	failed   bool
}

// backdropCachedTexture returns the procedural backdrop (base and blooms) for
// this renderer and canvas, baking it when the colours or the canvas changed.
// nil means the cache could not build it; the caller draws the live layers.
func backdropCachedTexture(renderer *sdl.Renderer, config *Config, w, h int32) *sdl.Texture {
	if renderer == nil || w <= 0 || h <= 0 {
		return nil
	}
	c := &backdropCache
	if c.renderer != renderer {
		// Another renderer's texture died with it: forget it, never Destroy.
		c.renderer = renderer
		c.tex = nil
		c.key = liquidBakeKey{}
		c.valid, c.failed = false, false
	}
	key := backdropCacheKeyNow(config, w, h)
	if c.valid && c.tex != nil && c.key == key {
		return c.tex
	}
	if c.failed && c.key == key {
		return nil
	}
	pix := liquidBakePixels(key)
	prev := sdl.GetHint(sdl.HINT_RENDER_SCALE_QUALITY)
	sdl.SetHint(sdl.HINT_RENDER_SCALE_QUALITY, "linear")
	tex := bootLiquidTexture(renderer, pix, key.bw, key.bh)
	sdl.SetHint(sdl.HINT_RENDER_SCALE_QUALITY, prev)
	if c.tex != nil {
		// Built on this renderer (a renderer change forgets it first).
		_ = c.tex.Destroy()
		c.tex = nil
	}
	c.key = key
	if tex == nil {
		c.valid, c.failed = false, true
		return nil
	}
	// Opaque: the GPU need not blend a full-screen layer.
	_ = tex.SetBlendMode(sdl.BLENDMODE_NONE)
	c.tex, c.valid, c.failed = tex, true, false
	return tex
}
