package main

// gsw_playmeta.go — the play time and "last played" words on the Game
// switcher's cards (gameswitcher_ui.go, ROADMAP_LOG.md, SpruceUI).
//
// Every card carries two short lines along its bottom edge: the game's time
// from the playtime ledger (player/playtime.go) and when it was last started
// (recentGame.PlayedAt). The line under the strip names the focused card's
// console, play time, last play and auto-save time. The helpers here are pure
// so the wording is tested without a screen.

import (
	"strings"
	"time"
)

// gswCardMeta returns the two caption lines for one card: time played and
// when it was last played. The last line is empty when the play time is
// unknown.
func gswCardMeta(secs int64, playedAt, now time.Time) (played, last string) {
	if secs > 0 {
		played = "Played " + formatPlaytime(secs)
	} else {
		played = "No play time yet"
	}
	if !playedAt.IsZero() {
		last = "Last played " + gmetaWhen(playedAt, now)
	}
	return played, last
}

// gswPlayedToday reports whether playedAt falls on now's local calendar day,
// so the card can wear its Today tag. Pure.
func gswPlayedToday(playedAt, now time.Time) bool {
	if playedAt.IsZero() {
		return false
	}
	y1, m1, d1 := playedAt.Date()
	y2, m2, d2 := now.Date()
	return y1 == y2 && m1 == m2 && d1 == d2
}

// gswInfoLine is the sentence under the strip for the focused card: console,
// time played, when it was last played, and when its auto save was written
// (when the game has one).
func gswInfoLine(system string, secs int64, playedAt, auto, now time.Time) string {
	parts := make([]string, 0, 4)
	if system != "" {
		parts = append(parts, system)
	}
	if secs > 0 {
		parts = append(parts, "Played "+formatPlaytime(secs))
	} else {
		parts = append(parts, "No play time yet")
	}
	if !playedAt.IsZero() {
		parts = append(parts, "Last played "+gmetaWhen(playedAt, now))
	}
	if !auto.IsZero() {
		parts = append(parts, "Auto-saved "+gmetaWhen(auto, now))
	}
	return strings.Join(parts, " · ")
}
