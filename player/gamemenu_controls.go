package main

// gamemenu_controls.go — the in-game menu's Buttons card: the A/B and X/Y
// remap for the port on screen, without leaving it.
//
// A PortMaster port is a separate program that reads the pad itself, so
// JukaHub cannot change the buttons under a running one. What it can do is
// write the mapping down for that port (data/game-options.json, "swap_ab" and
// "swap_xy") and hand it to the port's next start in SDL_GAMECONTROLLERCONFIG
// (portpadswap.go) — which is the only mapping an SDL2 program takes from
// outside. The card says so: a change is saved at once and the port uses it
// when it starts again.
//
// Over a game that is not a port (RetroArch, PPSSPP) there is no port script to
// write for, so the card changes JukaHub's own switches (Settings → Games →
// Swap A and B / Swap X and Y) instead: JukaHub's screens follow them at once,
// and so does every SDL2 game started after.
//
// The per-port pair wins over JukaHub's switches in portPadSwapEnv, so one
// mixed-up port (Postmaster's own menu, a port whose A answers as B) is fixed
// without turning the shell's buttons around for every other one.
//
// B goes back to the menu; Select + L2 goes straight back to the game.

import (
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// gmControls is the Buttons row, numbered past gamemenu.go's own rows like
// Quick settings (gamemenu_quick.go).
const gmControls gmItem = 135

// gmcRow is one row of the card.
type gmcRow int

const (
	gmcSwapAB gmcRow = iota
	gmcSwapXY
)

// gmc is the card. Main thread only.
var gmc struct {
	open bool
	// at is the overlay opening the card belongs to: a new opening of the
	// in-game menu starts on the menu.
	at  time.Time
	sel int
}

// ── Opening ──────────────────────────────────────────────────────────────

// gmControlsActive reports whether the card is up over this opening of the
// menu.
func gmControlsActive() bool {
	if !gaOverlay.active || gaOverlay.mode != gaModeMenu {
		return false
	}
	if gmc.open && !gmc.at.Equal(gaOverlay.openedAt) {
		gmc.open = false
	}
	return gmc.open
}

// gmControlsOpen shows the card (the menu row's A).
func gmControlsOpen() {
	gmc.open, gmc.at, gmc.sel = true, gaOverlay.openedAt, 0
	PlayActivateSound()
}

// ── What it acts on ──────────────────────────────────────────────────────

// gmcPort is the launch script of the port on screen, "" when the game on
// screen is not one.
func gmcPort() string { return portOnScreenScript() }

// gmcSwaps is the A/B and X/Y pair in force for script: the port's own pair
// where it has one, JukaHub's own switches otherwise.
func gmcSwaps(config *Config, script string) (bool, bool) {
	ab, xy := effectiveFaceSwapAB(config), effectiveFaceSwapXY(config)
	if script != "" {
		return gamePadSwapFor(gameOptionsFor(script), ab, xy)
	}
	return ab, xy
}

// gmcOwned reports the pair is stored for this port itself, not just borrowed
// from JukaHub's switches.
func gmcOwned(script string) bool {
	if script == "" {
		return false
	}
	opts := gameOptionsFor(script)
	return opts.SwapAB != "" || opts.SwapXY != ""
}

// gmcName is the game's name on the card.
func gmcName() string {
	if title := gaOverlay.title; title != "" {
		return title
	}
	return "Your game"
}

// gmcLabel is the menu row's words: the pair in force for the port on screen.
// It reads appConfig: gmLabel has no config of its own (gamemenu.go).
func gmcLabel() (string, string) {
	ab, xy := gmcSwaps(appConfig, gmcPort())
	return "Buttons", gmcSwapsWords(ab, xy)
}

// gmcSwapsWords is the two switches as one line.
func gmcSwapsWords(ab, xy bool) string {
	swapAB, swapXY := setOnOff(ab), setOnOff(xy)
	return "A/B swapped: " + swapAB + " · X/Y swapped: " + swapXY
}

// ── Presses ──────────────────────────────────────────────────────────────

// gmControlsPress acts on one press while the card is up (gmPress).
func gmControlsPress(config *Config, b gaButton) {
	rows := []gmcRow{gmcSwapAB, gmcSwapXY}
	if gmc.sel >= len(rows) {
		gmc.sel = len(rows) - 1
	}
	switch b {
	case gaBtnUp:
		gmc.sel = (gmc.sel + len(rows) - 1) % len(rows)
		PlayNavSound()
	case gaBtnDown:
		gmc.sel = (gmc.sel + 1) % len(rows)
		PlayNavSound()
	case gaBtnA:
		gmcToggle(config, rows[gmc.sel])
		PlayToggleSound()
	case gaBtnB, gaBtnMenu:
		PlayBackSound()
		gmc.open = false
	case gaBtnMenuChord:
		// Select + L2 again: straight back to the game.
		PlayBackSound()
		gmc.open = false
		gaClose("the player went back", true)
	}
}

// gmcToggle flips one switch: the port's own for a port, JukaHub's for
// anything else.
func gmcToggle(config *Config, row gmcRow) {
	script := gmcPort()
	ab, xy := gmcSwaps(config, script)
	on := ab
	if row == gmcSwapXY {
		on = xy
	}
	on = !on
	what := "A and B"
	if row == gmcSwapXY {
		what = "X and Y"
	}
	if script == "" {
		if config == nil {
			return
		}
		key := "swapABButtons"
		if row == gmcSwapXY {
			key = "swapXYButtons"
		}
		setStoreBool(config, key, on)
		setToast(what + " swapped in JukaHub · ports and SDL2 games get it when they start")
		return
	}
	updateGameOptions(script, func(o gameOptions) gameOptions {
		if row == gmcSwapAB {
			o.SwapAB = gameSwapValue(on)
		} else {
			o.SwapXY = gameSwapValue(on)
		}
		return o
	})
	setToast(what + " swapped for " + gmcName() + " · it starts with it")
}

// ── Drawing ──────────────────────────────────────────────────────────────

// gmControlsDraw is the card: the port, the two switches, the line under the
// highlighted one and the buttons.
func gmControlsDraw(renderer *sdl.Renderer, config *Config, fonts tbxFonts) {
	rows := []gmcRow{gmcSwapAB, gmcSwapXY}
	if gmc.sel >= len(rows) {
		gmc.sel = len(rows) - 1
	}
	script := gmcPort()
	ab, xy := gmcSwaps(config, script)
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

	scope := "JukaHub's own buttons"
	if script != "" {
		scope = "This port"
	}
	help := gmcHelp(script, gmcOwned(script), rows[gmc.sel])
	hint := "D-pad move · " + orbKeyName("A") + " change · " + orbKeyName("B") + " back"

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
	drawText(renderer, fonts.tiny, "BUTTONS", x, y, accent, textAlignLeft)
	y += fonts.tinyH + 2
	drawText(renderer, fonts.body, ellipsize(fonts.body, gmcName(), inner), x, y, ColorTextPrimary(), textAlignLeft)
	y += fonts.bodyH + 2
	drawText(renderer, fonts.small, ellipsize(fonts.small, scope, inner), x, y, ColorTextSecondary(), textAlignLeft)
	y += fonts.smallH
	y += pad

	valueW, _ := measureText(fonts.body, "On")
	for i, r := range rows {
		row := sdl.Rect{X: card.X + pad/2, Y: y, W: card.W - pad, H: rowH}
		if i == gmc.sel {
			f := accent
			f.A = 56
			fillRoundedRect(renderer, row.X, row.Y, row.W, row.H, orbBubbleRadius-4, f)
			strokeRoundedRect(renderer, row.X, row.Y, row.W, row.H, orbBubbleRadius-4, themeFocusRingWidth(), accent)
		}
		on := ab
		label := "Swap A and B"
		if r == gmcSwapXY {
			on, label = xy, "Swap X and Y"
		}
		ty := row.Y + (rowH-fonts.bodyH)/2
		drawText(renderer, fonts.body, ellipsize(fonts.body, label, row.W-2*pad-valueW-pad/2), row.X+pad, ty, ColorTextPrimary(), textAlignLeft)
		value, col := setOnOff(on), ColorTextSecondary()
		if on {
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

// gmcHelp is the line under the rows for the highlighted one.
func gmcHelp(script string, owned bool, r gmcRow) string {
	if script == "" {
		return "JukaHub's screens now, every SDL2 game started after · a port can keep its own"
	}
	take := "used when it starts again"
	if !owned {
		take = "follows JukaHub until you change one here · " + take
	}
	if r == gmcSwapXY {
		return "X and Y for this port · " + take
	}
	return "A and B for this port · " + take
}
