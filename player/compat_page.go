package main

// compat_page.go — the "how well it runs" chip on a game's own page.
//
// The compatibility panel holds the full picture (hardware tier, community
// report, boost plan). The game's page gets one chip from the same data,
// before A is pressed: a community report's verdict when the game has one,
// and the chip-and-console expectation otherwise. Only the five heavier
// consoles (GameCube, Wii, Nintendo 3DS, PlayStation 2, Xbox) get a chip that
// is not a report: for lighter systems "Solid on Smart Pro" says nothing the
// player needs beside a game about to start.
//
// The chip answers from compatCachedIndex (compat.go), kept between frames
// and dropped with the catalog, so drawing it costs one map lookup.

import (
	"path/filepath"
	"strings"
)

func init() {
	gamePageRegisterStatus(gamePageStatus{ID: "runs", Order: 15, Chip: compatGameChip})
}

// compatGameChip is the "runs" chip of the game page's details column
// (gamepage_more.go). Pure apart from the cached catalog and the device SoC.
func compatGameChip(game libraryGame) (string, int, bool) {
	system := canonicalCompatSystem(game.System)
	if _, ok := compatHeavyConsoles[system]; !ok {
		return "", 0, false
	}
	if game.Path != "" {
		if entry, ok := compatCachedIndex()[compatLookupKey(system, filepath.Base(game.Path))]; ok {
			// An "unknown" report has no verdict: the hardware tier answers
			// below, as it does for a game with no report at all.
			switch entry.Status {
			case compatStatusPlayable:
				return "Reported playable", gamePageToneGood, true
			case compatStatusSlow:
				return "Reported slow", gamePageToneWarn, true
			case compatStatusAudio:
				return "Reported audio issues", gamePageToneWarn, true
			case compatStatusUnplayable:
				return "Reported not playable", gamePageToneWarn, true
			}
		}
	}
	text := systemRunChip(system)
	if strings.TrimSpace(text) == "" {
		return "", 0, false
	}
	return text, gamePageToneWarn, true
}
