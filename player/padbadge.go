package main

// padbadge.go — the controller badge beside the status bar battery pill.
//
// A connected Bluetooth controller's battery level and signal strength sit
// right of the handheld's own battery gauge on every screen that draws the
// shared status cluster (the Home header and every scene bar). The badge reads
// a snapshot refreshed off the render thread: the kernel's controller battery
// (bt_padinfo.go) and BlueZ's RSSI for the link (btPadSignals), or the fuller
// rows Quick Settings scanned when the panel last opened. Nothing here touches
// SDL or runs a command on the render path.

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// padBadgeState holds the last pad rows for the status bar badge. Render thread
// only reads it, the refresh stores it under the lock.
var padBadgeState struct {
	mu   sync.Mutex
	rows []padStatus
}

// padBadgeStore replaces the badge snapshot.
func padBadgeStore(rows []padStatus) {
	cp := make([]padStatus, len(rows))
	copy(cp, rows)
	padBadgeState.mu.Lock()
	padBadgeState.rows = cp
	padBadgeState.mu.Unlock()
}

// padBadgeRows returns the badge snapshot.
func padBadgeRows() []padStatus {
	padBadgeState.mu.Lock()
	defer padBadgeState.mu.Unlock()
	return padBadgeState.rows
}

// padBadgePrimary is the pad the badge names: the first in seat order that has
// a battery figure. A wired-only pad gets no badge (there is no charge to
// show).
func padBadgePrimary() (padStatus, bool) {
	for _, p := range padBadgeRows() {
		if p.Wired || p.Battery < 0 {
			continue
		}
		return p, true
	}
	return padStatus{}, false
}

// padSignalCache keeps the BlueZ RSSI list off the UI thread: the first call
// starts a refresh and returns whatever the last one found.
var padSignalCache struct {
	mu   sync.Mutex
	list []btPadSignal
	at   time.Time
	busy bool
}

const padSignalEvery = 30 * time.Second

// padSignalsCached returns the last Bluetooth link readings and refreshes them
// in the background when they are old. It never runs bluetoothctl itself.
func padSignalsCached() []btPadSignal {
	padSignalCache.mu.Lock()
	due := padSignalCache.at.IsZero() || time.Since(padSignalCache.at) >= padSignalEvery
	if due && !padSignalCache.busy {
		padSignalCache.busy = true
		go func() {
			list := btPadSignals()
			padSignalCache.mu.Lock()
			padSignalCache.busy = false
			padSignalCache.at = time.Now()
			// Keep the last good list when this pass found nothing (a
			// momentary bluetoothctl failure must not blank the badge).
			if len(list) > 0 {
				padSignalCache.list = list
			}
			padSignalCache.mu.Unlock()
		}()
	}
	list := padSignalCache.list
	padSignalCache.mu.Unlock()
	return list
}

// padSignalFor picks the RSSI for a kernel battery row: by address first, then
// by name.
func padSignalFor(b btPadBattery, sigs []btPadSignal) int {
	for _, s := range sigs {
		if s.RSSI >= 0 {
			continue
		}
		if b.MAC != "" && s.MAC == b.MAC {
			return s.RSSI
		}
	}
	if sig, ok := padKernelSignal(b.Name, sigs); ok {
		return sig
	}
	return 0
}

// padBadgeRefresh reads the controller batteries and link strength off the
// render thread and stores the badge snapshot. The background Bluetooth loop
// calls it on its battery cadence.
func padBadgeRefresh() {
	bats := btPadBatteries()
	sigs := padSignalsCached()
	rows := make([]padStatus, 0, len(bats))
	for _, b := range bats {
		if b.Percent < 0 && !b.Charging {
			continue
		}
		rows = append(rows, padStatus{
			Name:    strings.TrimSpace(b.Name),
			Player:  -1,
			Battery: b.Percent,
			Signal:  padSignalFor(b, sigs),
		})
	}
	padBadgeStore(rows)
}

// padBadgeText is the badge's battery figure.
func padBadgeText(p padStatus) string {
	if p.Battery < 0 {
		return ""
	}
	return strconv.Itoa(p.Battery) + "%"
}

// padBadgeWidth is the space the badge adds after the battery chip, 0 when no
// pad with a battery is connected.
func padBadgeWidth(font *ttf.Font, iconH int32) int32 {
	p, ok := padBadgePrimary()
	if !ok || iconH <= 0 {
		return 0
	}
	w := iconH + statusChipTextGap/2 + statusWidth(font, padBadgeText(p))
	if p.Signal < 0 {
		w += statusChipTextGap/2 + padBadgeBarsWidth(iconH)
	}
	return w
}

// padBadgeBarsWidth is the tiny signal meter's width in the badge.
func padBadgeBarsWidth(iconH int32) int32 {
	w := iconH * 2 / 3
	if w < 8 {
		w = 8
	}
	return w
}

// drawStatusPadBadge paints the controller glyph, its battery percentage and
// (when BlueZ reported it) a small signal meter, returning the width it used.
func drawStatusPadBadge(renderer *sdl.Renderer, font *ttf.Font, x, textTop, iconH int32, draw statusTextDrawer) int32 {
	p, ok := padBadgePrimary()
	if !ok || renderer == nil || iconH <= 0 {
		return 0
	}
	textH := iconH
	if font != nil {
		textH = int32(font.Height())
	}
	y := textTop + (textH-iconH)/2
	ink := ColorTextSecondary()
	iconDraw(renderer, "gamepad", sdl.Rect{X: x, Y: y, W: iconH, H: iconH}, ink)
	cx := x + iconH + statusChipTextGap/2
	text := padBadgeText(p)
	if text != "" {
		if draw != nil {
			draw(text, ink, cx, textTop)
		}
		cx += statusWidth(font, text)
	}
	if p.Signal < 0 {
		barsW := padBadgeBarsWidth(iconH)
		cx += statusChipTextGap / 2
		drawStatusSignalBars(renderer, cx, y, barsW, iconH, padSignalBars(p.Signal), ink)
		cx += barsW
	}
	return cx - x
}
