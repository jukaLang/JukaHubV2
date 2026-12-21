package main

// browsernightmode.go — night reading filter.

import (
	"sync"

	"github.com/veandco/go-sdl2/sdl"
)

var (
	browserNightModeOn bool
	browserNightModeMu sync.Mutex
)

func browserNightModeEnabled() bool {
	browserNightModeMu.Lock()
	defer browserNightModeMu.Unlock()
	return browserNightModeOn
}

func browserToggleNightMode(config *Config) bool {
	_, ok := findBrowserElement(config)
	if !ok {
		showToast("Browser is not available on this screen", ToastError())
		return false
	}
	browserNightModeMu.Lock()
	browserNightModeOn = !browserNightModeOn
	on := browserNightModeOn
	browserNightModeMu.Unlock()
	if on {
		ShowToast("Night mode on", ToastKindInfo)
		PlayActivateSound()
	} else {
		ShowToast("Night mode off", ToastKindInfo)
		PlayBackSound()
	}
	return true
}

// browserDrawNightOverlay tints the page for night reading. Drawn last.
func browserDrawNightOverlay(renderer *sdl.Renderer, x, y, w, h int32) {
	if !browserNightModeEnabled() {
		return
	}
	rect := &sdl.Rect{X: x, Y: y, W: w, H: h}
	drawRect(renderer, rect, 20, 12, 4, 110)
}

// Aliases
func browserToggleDarkMode(config *Config) bool {
	return browserToggleNightMode(config)
}

func browserNightMode(config *Config) bool {
	return browserToggleNightMode(config)
}
