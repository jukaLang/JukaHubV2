package main

// wallpaper_glow.go — tint the backdrop's second corner glow with the Home
// wallpaper's dominant colour (ROADMAP_LOG.md, ZyperOS). When a wallpaper
// picture is set, the bottom-right bloom takes the picture's colour instead of
// the theme's fixed second hue, so glass cards sit in the picture's palette.
// The colour is decoded off the render thread and remembered by path; until it
// arrives (or when there is no picture, a video, or an unreadable file), the
// theme's second hue stands.

import (
	"sync"

	"github.com/veandco/go-sdl2/sdl"
)

// wallpaperGlowState remembers the wallpaper path asked for and its decoded
// colour. Guarded by mu: the decode runs on its own goroutine.
var wallpaperGlowState struct {
	mu     sync.Mutex
	path   string
	colour sdl.Color
	ok     bool
}

// wallpaperGlowReset forgets the remembered colour and path.
func wallpaperGlowReset() {
	s := &wallpaperGlowState
	s.mu.Lock()
	s.path, s.colour, s.ok = "", sdl.Color{}, false
	s.mu.Unlock()
}

// wallpaperClockInk mixes the Home wallpaper's dominant colour into the clock
// card's base ink, so the lock screen dock clock reads in the wallpaper's
// palette while staying legible on the dark dock. With no picture, or while
// the colour decodes, base comes back unchanged. Render thread.
func wallpaperClockInk(config *Config, base sdl.Color) sdl.Color {
	col := wallpaperBackdropGlow(config, base)
	if col == base {
		return base
	}
	const wallWeight = 45 // percent
	mix := func(a, b uint8) uint8 {
		return uint8((int(a)*wallWeight + int(b)*(100-wallWeight)) / 100)
	}
	return sdl.Color{
		R: mix(col.R, base.R),
		G: mix(col.G, base.G),
		B: mix(col.B, base.B),
		A: base.A,
	}
}

// wallpaperBackdropGlow is the backdrop's second glow for this config: the
// wallpaper picture's dominant colour when one is set and decoded, else
// fallback. The first call for a new picture starts one background decode.
func wallpaperBackdropGlow(config *Config, fallback sdl.Color) sdl.Color {
	path := ""
	if config != nil {
		path = wallpaperCurrent(config)
		if videoWallpaperPath(path) {
			path = ""
		}
	}
	s := &wallpaperGlowState
	if path == "" {
		s.mu.Lock()
		s.path, s.ok = "", false
		s.mu.Unlock()
		return fallback
	}
	s.mu.Lock()
	if s.path == path {
		if s.ok {
			col := s.colour
			s.mu.Unlock()
			return col
		}
		s.mu.Unlock()
		return fallback
	}
	s.path, s.ok = path, false
	s.mu.Unlock()
	go func(want string) {
		col, ok := wallpaperDominantColour(want)
		s.mu.Lock()
		if s.path == want {
			s.colour, s.ok = col, ok
		}
		s.mu.Unlock()
	}(path)
	return fallback
}
