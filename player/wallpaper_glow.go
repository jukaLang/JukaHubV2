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
