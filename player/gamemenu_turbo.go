package main

// gamemenu_turbo.go — the in-game menu's Turbo keys card: a button JukaHub
// presses over and over for the player while the game runs (Select + L2).
//
// Some games ask for a button to be tapped again and again — a shooter's
// fire button, a dialogue's confirm, a mini-game's mash. The card picks the
// button (Off, A, B, X, Y, L1, R1, L2, R2 or a D-pad direction) and the
// speed (Slow 5, Normal 10 or Fast 20 presses a second). The choice lives in
// turboChoice, which the pad watcher reads (gamemenu_turbo_linux.go): while
// the game has the pad and the menu is not up, the watcher writes a press and
// a release into the built-in pad's evdev node at that pace, the way the
// stock menu tap (gamemenu_native_linux.go) and a Screen Share viewer's
// presses (castinput_linux.go) reach the game. The game sees the button go
// down and up as if it were pressed by hand.
//
// Select, Start and Menu are not offered: JukaHub's own chords (Select + L2,
// Select + Start, Menu) are built on them, and a turbo press is meant for
// the game alone.
//
// Turbo runs only while the game plays: it pauses while the in-game menu or
// the assistant holds the pad, and the game ending turns it off
// (gameassist.go gaTrackFrame). B goes back to the menu; Select + L2 goes
// straight back to the game.

import (
	"strconv"
	"sync/atomic"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// gmTurbo is the Turbo keys row, numbered past gamemenu.go's own rows like
// Quick settings (gamemenu_quick.go).
const gmTurbo gmItem = 165

// turboKey is the button Turbo keys auto-presses; turboKeyOff turns it off.
type turboKey int32

const (
	turboKeyOff turboKey = iota
	turboKeyA
	turboKeyB
	turboKeyX
	turboKeyY
	turboKeyL1
	turboKeyR1
	turboKeyL2
	turboKeyR2
	turboKeyUp
	turboKeyDown
	turboKeyLeft
	turboKeyRight
)

// turboKeys are the choices in menu order (Off first, then the buttons).
var turboKeys = []turboKey{
	turboKeyOff,
	turboKeyA, turboKeyB, turboKeyX, turboKeyY,
	turboKeyL1, turboKeyR1, turboKeyL2, turboKeyR2,
	turboKeyUp, turboKeyDown, turboKeyLeft, turboKeyRight,
}

// turboRates are the presses a second the Speed row offers, in menu order:
// Slow, Normal, Fast.
var turboRates = []int32{5, 10, 20}

const turboRateDefault int32 = 10

// turboChoice is the live setting: the button to auto-press (turboKeyOff
// when off) and the presses a second. Written from the in-game menu on the
// main thread and read by the pad watcher goroutine.
var turboChoice struct {
	key atomic.Int32
	hz  atomic.Int32
}

// turboCurrentKey is the button Turbo keys presses now, turboKeyOff when off.
func turboCurrentKey() turboKey {
	k := turboKey(turboChoice.key.Load())
	if turboKeyLabel(k) == "" {
		return turboKeyOff
	}
	return k
}

// turboCurrentHz is the speed in presses a second (Normal when unset).
func turboCurrentHz() int32 {
	hz := turboChoice.hz.Load()
	for _, r := range turboRates {
		if hz == r {
			return hz
		}
	}
	return turboRateDefault
}

// turboOn reports whether Turbo keys is auto-pressing a button now.
func turboOn() bool { return turboCurrentKey() != turboKeyOff }

// turboKeyLabel is a key's name on the card and the menu row; "" for a
// value this build does not know.
func turboKeyLabel(k turboKey) string {
	switch k {
	case turboKeyOff:
		return "Off"
	case turboKeyA:
		return "A"
	case turboKeyB:
		return "B"
	case turboKeyX:
		return "X"
	case turboKeyY:
		return "Y"
	case turboKeyL1:
		return "L1"
	case turboKeyR1:
		return "R1"
	case turboKeyL2:
		return "L2"
	case turboKeyR2:
		return "R2"
	case turboKeyUp:
		return "D-pad up"
	case turboKeyDown:
		return "D-pad down"
	case turboKeyLeft:
		return "D-pad left"
	case turboKeyRight:
		return "D-pad right"
	}
	return ""
}

// turboRateLabel is a speed's name: Slow, Normal or Fast.
func turboRateLabel(hz int32) string {
	switch hz {
	case 5:
		return "Slow"
	case 20:
		return "Fast"
	}
	return "Normal"
}

// turboRateWords is a speed's full line: "10 presses a second".
func turboRateWords(hz int32) string {
	return strconv.Itoa(int(hz)) + " presses a second"
}

// turboStepKey moves the Turbo key choice by dir steps, wrapping through Off.
func turboStepKey(k turboKey, dir int) turboKey {
	i := 0
	for j, v := range turboKeys {
		if v == k {
			i = j
			break
		}
	}
	n := len(turboKeys)
	return turboKeys[((i+dir)%n+n)%n]
}

// turboStepRate moves the Speed choice by dir steps, wrapping.
func turboStepRate(hz int32, dir int) int32 {
	i := 1
	for j, v := range turboRates {
		if v == hz {
			i = j
			break
		}
	}
	n := len(turboRates)
	return turboRates[((i+dir)%n+n)%n]
}

// turboSetKey stores the button Turbo keys presses.
func turboSetKey(k turboKey) {
	if turboKeyLabel(k) == "" {
		k = turboKeyOff
	}
	turboChoice.key.Store(int32(k))
}

// turboSetHz stores the speed in presses a second.
func turboSetHz(hz int32) {
	for _, r := range turboRates {
		if hz == r {
			turboChoice.hz.Store(hz)
			return
		}
	}
}

// turboReset turns Turbo keys off (the game ended, JukaHub is quitting); the
// chosen speed is kept for the next time.
func turboReset() { turboSetKey(turboKeyOff) }

// gmTurboLabel is the menu row's words: the button and its speed, or Off.
func gmTurboLabel() (string, string) {
	const label = "Turbo keys"
	k := turboCurrentKey()
	if k == turboKeyOff {
		return label, "Off · auto-press a button over and over"
	}
	return label, turboKeyLabel(k) + " · " + turboRateWords(turboCurrentHz())
}

// turboSummary is the card's line under the game: what Turbo keys does now.
func turboSummary() string {
	k := turboCurrentKey()
	if k == turboKeyOff {
		return "Off · nothing is auto-pressed"
	}
	return turboKeyLabel(k) + " · " + turboRateWords(turboCurrentHz()) + " while you play"
}

// ── The card ─────────────────────────────────────────────────────────────

// turboRow is one row of the card.
type turboRow int

const (
	turboRowKey turboRow = iota
	turboRowSpeed
	turboRowStop
)

// turboCard is the card. Main thread only.
var turboCard struct {
	open bool
	// at is the overlay opening the card belongs to: a new opening of the
	// in-game menu starts on the menu.
	at  time.Time
	sel int
}

// turboRows is the card's rows now: Stop only while Turbo keys is on.
func turboRows() []turboRow {
	rows := []turboRow{turboRowKey, turboRowSpeed}
	if turboOn() {
		rows = append(rows, turboRowStop)
	}
	return rows
}

// gmTurboActive reports whether the card is up over this opening of the menu.
func gmTurboActive() bool {
	if !gaOverlay.active || gaOverlay.mode != gaModeMenu {
		return false
	}
	if turboCard.open && !turboCard.at.Equal(gaOverlay.openedAt) {
		turboCard.open = false
	}
	return turboCard.open
}

// gmTurboOpen shows the card (the menu row's A).
func gmTurboOpen() {
	turboCard.open, turboCard.at, turboCard.sel = true, gaOverlay.openedAt, 0
	PlayActivateSound()
}

// gmTurboPress acts on one press while the card is up (gmPress).
func gmTurboPress(config *Config, b gaButton) {
	rows := turboRows()
	if turboCard.sel >= len(rows) {
		turboCard.sel = len(rows) - 1
	}
	switch b {
	case gaBtnUp:
		turboCard.sel = (turboCard.sel + len(rows) - 1) % len(rows)
		PlayNavSound()
	case gaBtnDown:
		turboCard.sel = (turboCard.sel + 1) % len(rows)
		PlayNavSound()
	case gaBtnLeft:
		turboCardChange(rows[turboCard.sel], -1)
	case gaBtnRight:
		turboCardChange(rows[turboCard.sel], 1)
	case gaBtnA:
		turboCardActivate(rows[turboCard.sel])
	case gaBtnB, gaBtnMenu:
		PlayBackSound()
		turboCard.open = false
	case gaBtnMenuChord:
		// Select + L2 again: straight back to the game.
		PlayBackSound()
		turboCard.open = false
		gaClose("the player went back", true)
	}
}

// turboCardChange is Left (dir -1) or Right on a row.
func turboCardChange(r turboRow, dir int) {
	switch r {
	case turboRowKey:
		turboSetKey(turboStepKey(turboCurrentKey(), dir))
		turboCardSound()
	case turboRowSpeed:
		turboSetHz(turboStepRate(turboCurrentHz(), dir))
		PlayNavSound()
	case turboRowStop:
		turboCardStop()
	}
}

// turboCardActivate is A on a row: it steps the key or speed forward, and
// stops Turbo keys on the Stop row.
func turboCardActivate(r turboRow) {
	switch r {
	case turboRowKey:
		turboSetKey(turboStepKey(turboCurrentKey(), 1))
		turboCardSound()
	case turboRowSpeed:
		turboSetHz(turboStepRate(turboCurrentHz(), 1))
		PlayNavSound()
	case turboRowStop:
		turboCardStop()
	}
}

// turboCardSound plays the toggle sound when the key change leaves Turbo
// keys on, the plain nav sound when it lands on Off.
func turboCardSound() {
	if turboOn() {
		PlayToggleSound()
	} else {
		PlayNavSound()
	}
}

// turboCardStop turns Turbo keys off from the Stop row.
func turboCardStop() {
	if !turboOn() {
		return
	}
	turboReset()
	PlayToggleSound()
	if rows := turboRows(); turboCard.sel >= len(rows) {
		turboCard.sel = len(rows) - 1
	}
}

// ── Drawing ──────────────────────────────────────────────────────────────

// gmTurboDraw is the card: the game, the rows, the line under the
// highlighted one and the buttons.
func gmTurboDraw(renderer *sdl.Renderer, config *Config, fonts tbxFonts) {
	rows := turboRows()
	if turboCard.sel >= len(rows) {
		turboCard.sel = len(rows) - 1
	}
	pad := orbPad
	w := screenWidth * 46 / 100
	if minW := scaleX(460, screenWidth); w < minW {
		w = minW
	}
	if w > screenWidth-4*pad {
		w = screenWidth - 4*pad
	}
	inner := w - 2*pad
	rowH := fonts.bodyH + pad
	rowGap := int32(4)
	per := rowH + rowGap

	help := turboCardHelp(rows[turboCard.sel])
	hint := "D-pad move · " + orbKeyName("A") + "/Left-Right change · " + orbKeyName("B") + " back"

	head := pad + fonts.tinyH + 2 + fonts.bodyH + 2 + fonts.smallH + pad
	foot := pad/2 + fonts.smallH + 4 + fonts.smallH + pad
	h := head + int32(len(rows))*per + foot

	card := sdl.Rect{X: (screenWidth - w) / 2, Y: (screenHeight - h) / 2, W: w, H: h}
	fill := glassSheetFill()
	fill.A = 240
	fillRoundedRect(renderer, card.X, card.Y, card.W, card.H, orbBubbleRadius, fill)
	strokeRoundedRect(renderer, card.X, card.Y, card.W, card.H, orbBubbleRadius, 1, glassSheetEdge())

	accent := glassAccent()
	x, y := card.X+pad, card.Y+pad
	drawText(renderer, fonts.tiny, "TURBO KEYS", x, y, accent, textAlignLeft)
	y += fonts.tinyH + 2
	drawText(renderer, fonts.body, ellipsize(fonts.body, gmcName(), inner), x, y, ColorTextPrimary(), textAlignLeft)
	y += fonts.bodyH + 2
	drawText(renderer, fonts.small, ellipsize(fonts.small, turboSummary(), inner), x, y, ColorTextSecondary(), textAlignLeft)
	y += fonts.smallH
	y += pad

	valueW, _ := measureText(fonts.body, "D-pad right")
	for i, r := range rows {
		row := sdl.Rect{X: card.X + pad/2, Y: y, W: card.W - pad, H: rowH}
		if i == turboCard.sel {
			f := accent
			f.A = 56
			fillRoundedRect(renderer, row.X, row.Y, row.W, row.H, orbBubbleRadius-4, f)
			strokeRoundedRect(renderer, row.X, row.Y, row.W, row.H, orbBubbleRadius-4, themeFocusRingWidth(), accent)
		}
		label, value := turboRowWords(r)
		ty := row.Y + (rowH-fonts.bodyH)/2
		drawText(renderer, fonts.body, ellipsize(fonts.body, label, row.W-2*pad-valueW-pad/2), row.X+pad, ty, ColorTextPrimary(), textAlignLeft)
		col := ColorTextSecondary()
		if r == turboRowKey && turboOn() {
			col = accent
		}
		drawText(renderer, fonts.body, value, row.X+row.W-pad, ty, col, textAlignRight)
		y += per
	}
	y += pad / 2
	drawText(renderer, fonts.small, ellipsize(fonts.small, help, inner), card.X+card.W/2, y, ColorTextSecondary(), textAlignCenter)
	y += fonts.smallH + 4
	drawText(renderer, fonts.small, ellipsize(fonts.small, hint, inner), card.X+card.W/2, y, ColorTextSecondary(), textAlignCenter)
}

// turboRowWords is a row's label and its value on the right.
func turboRowWords(r turboRow) (string, string) {
	switch r {
	case turboRowSpeed:
		return "Speed", turboRateLabel(turboCurrentHz())
	case turboRowStop:
		return "Turn turbo off", orbKeyName("A")
	}
	return "Turbo key", turboKeyLabel(turboCurrentKey())
}

// turboCardHelp is the line under the rows for the highlighted one.
func turboCardHelp(r turboRow) string {
	switch r {
	case turboRowSpeed:
		return "Slow 5, Normal 10, Fast 20 presses a second"
	case turboRowStop:
		return "Stop auto-pressing and give the button back to you"
	}
	if k := turboCurrentKey(); k != turboKeyOff {
		return "JukaHub presses " + turboKeyLabel(k) + " over and over while the game runs"
	}
	return "Pick a button and JukaHub presses it over and over while you play"
}
