package main

// browser_progress.go — a page drawn before its load finished says so.
//
// The reader draws a page as soon as it has one: the markup its server sent
// while the page's scripts run, then the page they built before its pictures
// and web fonts are in. Nothing on screen said the load was still going, so a
// page whose pictures were still grey looked finished, and broken. While the
// load that drew the page is still running, a thin line now runs along the
// top of the page, as a browser's progress bar does, and it goes when the load
// ends (its pictures and fonts in, or given up on).

import (
	"github.com/veandco/go-sdl2/sdl"
)

// browserLoadInFlight reports whether a page load for variable is still
// running (browserLoadNavigation's goroutine has not ended).
func browserLoadInFlight(variable string) bool {
	textBrowserRequestMutex.Lock()
	defer textBrowserRequestMutex.Unlock()
	_, running := textBrowserRequestCancels[variable]
	return running
}

// browserPageLoading reports whether a reader load is still on the wire. A
// page is published as soon as its markup is parsed, and its scripts, style
// sheets and pictures keep arriving afterwards — on a heavy site (cnn.com on
// handheld Wi-Fi) that is most of the wait, and the modal loading card is long
// gone by then. The screensaver and the dock hold off while a load runs
// (screensaver.go loadingScreenVisible, ambient.go ambientAutoTick): the page
// on screen is the one the user is waiting on, not an idle device.
func browserPageLoading() bool {
	textBrowserRequestMutex.Lock()
	defer textBrowserRequestMutex.Unlock()
	for _, cancel := range textBrowserRequestCancels {
		if cancel != nil {
			return true
		}
	}
	return false
}

// brwDrawLoadProgress draws the running line along the top edge of the page
// at rect: a band of accent that sweeps across a faint track, 4 px tall, with
// rounded ends and a soft glow so it reads as a browser's progress bar rather
// than a stray line. Reduced motion keeps the band still at the left. Render
// thread.
func brwDrawLoadProgress(r *sdl.Renderer, rect sdl.Rect, accent sdl.Color) {
	if r == nil || rect.W <= 0 || rect.H <= 0 {
		return
	}
	const h = int32(4)
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	// Faint track behind the band.
	_ = r.SetDrawColor(accent.R, accent.G, accent.B, 40)
	fillRoundedRect(r, rect.X, rect.Y, rect.W, h, 2, accent)
	// Soft glow under the band.
	_ = r.SetDrawColor(accent.R, accent.G, accent.B, 24)
	fillRoundedRect(r, rect.X, rect.Y-1, rect.W, h+2, 3, accent)
	band := rect.W / 3
	if band < 40 {
		band = 40
	}
	x := rect.X
	if !effectiveReducedMotion(appConfig) {
		// One sweep every 1.2 s, from off the left edge to off the right.
		phase := int32(sdl.GetTicks64() % 1200)
		x = rect.X - band + (rect.W+band)*phase/1200
	}
	left, right := max(x, rect.X), min(x+band, rect.X+rect.W)
	if right <= left {
		return
	}
	// Glow under the moving band.
	_ = r.SetDrawColor(accent.R, accent.G, accent.B, 60)
	fillRoundedRect(r, left-2, rect.Y-1, right-left+4, h+2, 3, accent)
	_ = r.SetDrawColor(accent.R, accent.G, accent.B, 235)
	fillRoundedRect(r, left, rect.Y, right-left, h, 2, accent)
}
