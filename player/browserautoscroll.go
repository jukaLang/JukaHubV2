package main

// browserautoscroll.go — hands-free reading.

import (
	"sync"
	"time"
)

var (
	browserAutoScrollOn     bool
	browserAutoScrollSpeed  = 1 // lines per tick
	browserAutoScrollStop   = make(chan struct{})
	browserAutoScrollMu     sync.Mutex
)

// browserToggleAutoScroll flips hands-free scrolling for the page on screen.
func browserToggleAutoScroll(config *Config) bool {
	elem, ok := findBrowserElement(config)
	if !ok {
		showToast("Browser is not available on this screen", ToastError())
		return false
	}
	browserAutoScrollMu.Lock()
	defer browserAutoScrollMu.Unlock()
	if browserAutoScrollOn {
		browserAutoScrollOn = false
		select {
		case browserAutoScrollStop <- struct{}{}:
		default:
		}
		ShowToast("Auto-scroll off", ToastKindInfo)
		PlayBackSound()
		return true
	}
	browserAutoScrollOn = true
	go browserAutoScrollLoop(config, elem)
	ShowToast("Auto-scroll on", ToastKindInfo)
	PlayActivateSound()
	return true
}

func browserAutoScrollLoop(config *Config, elem Element) {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-browserAutoScrollStop:
			return
		case <-ticker.C:
			browserAutoScrollMu.Lock()
			on := browserAutoScrollOn
			browserAutoScrollMu.Unlock()
			if !on {
				return
			}
			layout := browserPageLayout(config, elem)
			if layout == nil {
				continue
			}
			max := browserScrollMax(elem, layout)
			if textBrowserScrollY >= max {
				// Reached the bottom: stop.
				browserAutoScrollMu.Lock()
				browserAutoScrollOn = false
				browserAutoScrollMu.Unlock()
				ShowToast("Reached the end", ToastKindInfo)
				return
			}
			textBrowserScrollY++
			if textBrowserScrollY > max {
				textBrowserScrollY = max
			}
		}
	}
}

func browserAutoScrollIsOn() bool {
	browserAutoScrollMu.Lock()
	defer browserAutoScrollMu.Unlock()
	return browserAutoScrollOn
}

// Aliases
func browserToggleAutoScrollMode(config *Config) bool {
	return browserToggleAutoScroll(config)
}

func browserAutoScroll(config *Config) bool {
	return browserToggleAutoScroll(config)
}
