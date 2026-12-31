package main

// Tests for the two switches that make JukaHub quiet: Trophies off
// (Settings → General) and Music on the idle screen (Settings → Power &
// battery).

import (
	"testing"
	"time"
)

// TestTrophiesOffSilencesAwardsCardsAndCount: the switch stops new events, new
// unlocks, celebration cards and the cup's count, and turning it back on
// records again. What was earned is left alone.
func TestTrophiesOffSilencesAwardsCardsAndCount(t *testing.T) {
	keepTrophyEvents(t)
	keepTrophyCelebrations(t)
	prevOff := trophiesOff.Load()
	prevData, prevRev, prevLoaded := playtime.data, playtime.rev, playtime.loaded
	prevCache := trophyUnseen
	t.Cleanup(func() {
		trophiesOff.Store(prevOff)
		playtime.data, playtime.rev, playtime.loaded = prevData, prevRev, prevLoaded
		trophyUnseen = prevCache
	})

	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{trophiesEnabledKey: "false"}
	trophiesBind(cfg)
	if trophiesOn() {
		t.Fatal("Trophies off did not cache the switch")
	}

	// Nothing is counted while it is off.
	trophyEvent(tkSearch)
	trophyEventPeak(tkSnakeBest, 40)
	trophyEventDistinct(tkGameSystems, "snes")
	d := newPlaytimeData()
	if trophyDrainEvents(&d) {
		t.Fatal("a trophy event was recorded while Trophies is off")
	}

	// Nothing is awarded, however far along the numbers are.
	d.Total = 500 * 3600
	if awarded := trophyUnlockPass(&d, time.Now()); len(awarded) != 0 {
		t.Fatalf("Trophies off awarded %d trophies", len(awarded))
	}
	if len(d.Unlocked) != 0 {
		t.Fatalf("Trophies off recorded %d unlocks", len(d.Unlocked))
	}

	// No card, alone or in a batch.
	trophyAnnounce(playtimeAchievements[0])
	trophyAnnounceBatch(playtimeAchievements[:1])
	trophyQueue.mu.Lock()
	queued := len(trophyQueue.items)
	trophyQueue.mu.Unlock()
	if queued != 0 {
		t.Fatalf("Trophies off queued %d celebration cards", queued)
	}

	// No count on the cup, though the trophy is earned.
	d.Unlocked[playtimeAchievements[0].ID] = "2026-11-29T10:00:00Z"
	playtime.data, playtime.rev, playtime.loaded = d, playtime.rev+1, true
	trophyUnseen.valid = false
	if got := trophyUnseenCount(cfg); got != 0 {
		t.Fatalf("Trophies off put %d on the cup", got)
	}

	// Back on, the same paths work again.
	cfg.Variables.Custom[trophiesEnabledKey] = "true"
	trophiesBind(cfg)
	if !trophiesOn() {
		t.Fatal("Trophies on did not cache the switch")
	}
	trophyEvent(tkSearch)
	back := newPlaytimeData()
	if !trophyDrainEvents(&back) {
		t.Fatal("Trophies on recorded nothing")
	}
	if got := trophyCountOf(back, tkSearch); got != 1 {
		t.Fatalf("Trophies on counted %d searches, want 1", got)
	}
	earned := newPlaytimeData()
	earned.Total = 500 * 3600
	if awarded := trophyUnlockPass(&earned, time.Now()); len(awarded) == 0 {
		t.Fatal("Trophies on awarded nothing with the time met")
	}
}

// TestIdleScreenMusicSwitch: the dock's Play starts nothing with the switch
// off, and the default (missing key) keeps it on.
func TestIdleScreenMusicSwitch(t *testing.T) {
	if !ambientMusicAllowed(nil) {
		t.Fatal("music on the idle screen must be on with no config")
	}
	cfg := &Config{}
	if !ambientMusicAllowed(cfg) {
		t.Fatal("music on the idle screen must be on by default")
	}
	cfg.Variables.Custom = map[string]interface{}{ambientMusicKey: "false"}
	if ambientMusicAllowed(cfg) {
		t.Fatal("the stored \"false\" did not switch the dock's Play off")
	}
	cfg.Variables.Custom[ambientMusicKey] = true
	if !ambientMusicAllowed(cfg) {
		t.Fatal("the stored JSON true did not switch the dock's Play on")
	}
}
