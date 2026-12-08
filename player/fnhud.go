package main

// fnhud.go — the FN switch's own on-screen notification.
//
// The stock firmware's OSD service pops up a card when the FN switch is slid
// (its "Fn key" indicator). That card belongs to the stock service's own
// layer: JukaHub can neither clear it when it lingers nor reuse it, and on the
// devices where it stays up it sits over everything until the stock service
// takes it away. So JukaHub draws its own, the way it already draws the volume
// level (volumehud.go) rather than relying on trimui_osdd: a small card under
// the header saying what the switch is now —
//
//	FN on · Mute + Stick lights off
//	FN off
//
// It appears whenever the switch's settled reading changes, whatever the
// setting is (even "Nothing": the switch moved, and the user should see that
// JukaHub noticed), holds for fnHUDHold and goes away. It is drawn over every
// scene, like the volume card, and never over a game — JukaHub draws nothing
// while a game owns the screen, and the switch's action there is the game's
// own silence. The text is read from the setting at the moment of the change
// (fnSwitchActionsOf), so it names exactly what has just begun.
//
// Main thread only, except the state the reader goroutine never touches.

import (
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// fnHUDHold is how long the FN card stays up: long enough to read a short
// list, short enough not to sit over the screen the switch is being used on.
const fnHUDHold = 2400 * time.Millisecond

// fnHUDClock is the time source; tests replace it.
var fnHUDClock = time.Now

// fnHUDState is what the card says and until when.
var fnHUDState struct {
	on    bool
	label string
	until time.Time
}

// fnHUDShow raises the card: on is the switch's new position, label names the
// actions the switch runs now (empty for "Nothing").
func fnHUDShow(on bool, label string) {
	label = strings.TrimSpace(label)
	if !on {
		label = ""
	}
	fnHUDState.on, fnHUDState.label = on, label
	fnHUDState.until = fnHUDClock().Add(fnHUDHold)
}

// fnHUDVisible reports the card being up.
func fnHUDVisible() bool {
	return !fnHUDState.until.IsZero() && fnHUDClock().Before(fnHUDState.until)
}

// fnHUDClear puts the card away (a screen that has to be blank: the USB
// storage card, a screenshot).
func fnHUDClear() {
	fnHUDState.until = time.Time{}
}

// renderFNHUD draws the card: a small capsule under the header, centred, with
// an FN badge and the state in words. It never takes input.
func renderFNHUD(renderer *sdl.Renderer, config *Config) {
	if renderer == nil || !fnHUDVisible() || shotModeOn() {
		return
	}
	font, _ := getCachedFont(config, "small")
	if font == nil {
		return
	}
	state := "FN off"
	ink := ColorTextPrimary()
	if fnHUDState.on {
		state = "FN on"
	}
	label := fnHUDState.label
	if fnHUDState.on && label != "" {
		state += " · " + label
	}
	stateW, _ := measureText(font, state)
	const padX, gap, badge int32 = 16, 10, 34
	w := padX*2 + badge + gap + stateW
	if w < 190 {
		w = 190
	}
	limit := screenWidth - 32
	if w > limit {
		w = limit
	}
	const h int32 = 52
	x := (screenWidth - w) / 2
	y := HomeTopBarH + 14
	if x < 8 {
		x = 8
	}
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	fillRoundedRect(renderer, x, y, w, h, 14, glassSheetFill())
	strokeRoundedRect(renderer, x, y, w, h, 14, 1, glassSheetEdge())
	// The badge: FN in the accent when the switch is on, muted when it is off,
	// so the state reads before the words do.
	badgeFill := glassA(46)
	badgeInk := ColorTextSecondary()
	if fnHUDState.on {
		badgeFill = glassAccent()
		badgeInk = ColorTextPrimary()
	}
	fillRoundedRect(renderer, x+padX, y+(h-26)/2, badge, 26, 8, badgeFill)
	lineH := int32(font.Height())
	if fw, _ := measureText(font, "FN"); fw < badge-8 {
		renderText(renderer, config, font, "FN", badgeInk, x+padX+(badge-fw)/2, y+(h-lineH)/2-1)
	} else {
		renderText(renderer, config, font, "FN", badgeInk, x+padX+3, y+(h-lineH)/2-1)
	}
	tx := x + padX + badge + gap
	tw := x + w - padX - tx
	renderText(renderer, config, font, fitTextCached(font, state, tw), ink, tx, y+(h-lineH)/2)
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_NONE)
}
