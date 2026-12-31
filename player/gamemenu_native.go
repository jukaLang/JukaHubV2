package main

// gamemenu_native.go — the in-game menu's row that opens the running game's
// own menu: RetroArch's menu in a library RetroArch game, PPSSPP's pause menu
// when PPSSPP is running, else the stock quick menu (TrimUI's trimui_osdd).
//
// The row is worked out once per opening of the in-game menu: looking for
// RetroArch or PPSSPP reads /proc, and the label is drawn every frame.

import (
	"time"
)

// gmNativeMenu is the in-game menu's native-menu row, numbered past the other
// rows (gamemenu.go, stopwatch.go, screenrec.go, aitranslate.go, quick).
const gmNativeMenu gmItem = 145

// nativeMenuSettle lets the game run a few frames and the pad watcher give
// the pad back before the native menu is opened.
const nativeMenuSettle = 500 * time.Millisecond

type nativeMenuKind uint8

const (
	nativeMenuNone nativeMenuKind = iota
	nativeMenuRetroArch
	nativeMenuPPSSPP
	nativeMenuStock
)

type nativeMenuChoice struct {
	kind       nativeMenuKind
	ppssppFork bool
}

var nativeMenuPick struct {
	checkedFor time.Time
	have       bool
	choice     nativeMenuChoice
}

// nativeMenuNow is the choice for this opening of the menu. Main thread.
func nativeMenuNow() nativeMenuChoice {
	if !gaOverlay.active {
		return nativeMenuChoice{}
	}
	if at := gaOverlay.openedAt; !at.IsZero() {
		if nativeMenuPick.have && nativeMenuPick.checkedFor.Equal(at) {
			return nativeMenuPick.choice
		}
		ch := nativeMenuProbeNow()
		nativeMenuPick.checkedFor, nativeMenuPick.choice, nativeMenuPick.have = at, ch, true
		return ch
	}
	return nativeMenuProbeNow()
}

func nativeMenuProbeNow() nativeMenuChoice {
	if raLibraryPort() > 0 {
		return nativeMenuChoice{kind: nativeMenuRetroArch}
	}
	if running, fork := ppssppMenuProbe(); running {
		return nativeMenuChoice{kind: nativeMenuPPSSPP, ppssppFork: fork}
	}
	if stockMenuAvailable() {
		return nativeMenuChoice{kind: nativeMenuStock}
	}
	return nativeMenuChoice{}
}

// nativeMenuShown reports whether the menu offers the row.
func nativeMenuShown() bool {
	return nativeMenuNow().kind != nativeMenuNone
}

// nativeMenuLabel is the row's words.
func nativeMenuLabel() (string, string) {
	switch nativeMenuNow().kind {
	case nativeMenuRetroArch:
		return "RetroArch menu", "Open RetroArch's own menu"
	case nativeMenuPPSSPP:
		return "PPSSPP menu", "Open PPSSPP's own pause menu"
	case nativeMenuStock:
		return "Stock menu", "Open the firmware's quick menu"
	}
	return "Stock menu", "Not available on this device"
}

// nativeMenuOpen is the row's A.
func nativeMenuOpen() {
	ch := nativeMenuNow()
	switch ch.kind {
	case nativeMenuRetroArch:
		port := raLibraryPort()
		if port <= 0 {
			return
		}
		PlayActivateSound()
		gaClose("the player opened RetroArch's menu", true)
		go nativeMenuRetroArchOpen(port)
	case nativeMenuPPSSPP:
		PlayActivateSound()
		gaClose("the player opened PPSSPP's menu", true)
		go nativeMenuPPSSPPOpen(ch.ppssppFork)
	case nativeMenuStock:
		PlayActivateSound()
		gaClose("the player opened the stock quick menu", true)
		go nativeMenuStockOpen()
	}
}

// nativeMenuRetroArchOpen sends RetroArch its MENU_TOGGLE command once the
// game runs again (its command port ignores a stopped game).
func nativeMenuRetroArchOpen(port int) {
	defer func() {
		if r := recover(); r != nil {
			logWarn("gamemenu", "opening RetroArch's menu failed: %v", r)
		}
	}()
	time.Sleep(nativeMenuSettle)
	if err := sendRetroArchNetCmd(port, "MENU_TOGGLE"); err != nil {
		logWarn("gamemenu", "RetroArch did not take MENU_TOGGLE: %v", err)
		return
	}
	logInfo("gamemenu", "opened RetroArch's own menu (port %d)", port)
}
