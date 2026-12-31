package main

import (
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// wallpaperTimeTintEnabled reports whether the soft time-of-day colour wash is
// on. It defaults to on when the key is missing.
func wallpaperTimeTintEnabled(config *Config) bool {
	if config == nil {
		config = appConfig
	}
	if config == nil || config.Variables.Custom == nil {
		return true
	}
	v, ok := config.Variables.Custom["wallpaperTimeTint"]
	if !ok {
		return true
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		s := strings.ToLower(strings.TrimSpace(t))
		return s != "false" && s != "0" && s != "off" && s != "no"
	default:
		return true
	}
}

// wallpaperTimeTint returns a low-alpha wash for the current hour of day.
func wallpaperTimeTint() sdl.Color {
	hour := time.Now().Hour()
	hour = ((hour % 24) + 24) % 24
	switch {
	case hour < 6:
		return sdl.Color{R: 18, G: 24, B: 64, A: 52}
	case hour < 9:
		return sdl.Color{R: 255, G: 150, B: 80, A: 34}
	case hour < 17:
		return sdl.Color{R: 0, G: 0, B: 0, A: 0}
	case hour < 20:
		return sdl.Color{R: 255, G: 120, B: 60, A: 40}
	default:
		return sdl.Color{R: 20, G: 30, B: 80, A: 56}
	}
}
