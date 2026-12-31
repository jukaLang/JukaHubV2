package main

import (
	"testing"
	"time"
)

// TestMemFreeEvictLevel pins which starts ask for the full clear: a question's
// model, a recognizer, and an Android game's pre-flight — which decides before
// the hand-over that would have cleared the textures — while a game that took
// the screen keeps the trim (its textures are already gone, memfree.go).
func TestMemFreeEvictLevel(t *testing.T) {
	full := map[memFreePurpose]bool{memFreeAI: true, memFreeSpeech: true, memFreeLaunch: true}
	for _, p := range []memFreePurpose{memFreeAuto, memFreeAIPreload, memFreeAI, memFreeSpeech, memFreeGame, memFreeLaunch} {
		want := memEvictTrim
		if full[p] {
			want = memEvictFull
		}
		if got := memFreeEvictLevel(p); got != want {
			t.Fatalf("purpose %d asks for eviction %d, want %d", p, got, want)
		}
	}
}

func TestMemFreeFullClearSupersedesRecentTrim(t *testing.T) {
	now := time.Now()
	recent := now.Add(-time.Second)
	old := now.Add(-memFreeEvictEvery)
	for _, tc := range []struct {
		name                 string
		last                 time.Time
		lastLevel, requested int32
		want                 bool
	}{
		{"first clear", time.Time{}, 0, memEvictTrim, true},
		{"repeat trim", recent, memEvictTrim, memEvictTrim, false},
		{"AI after trim", recent, memEvictTrim, memEvictFull, true},
		{"repeat full", recent, memEvictFull, memEvictFull, false},
		{"trim after full", recent, memEvictFull, memEvictTrim, false},
		{"expired full", old, memEvictFull, memEvictFull, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := memFreeEvictDue(now, tc.last, tc.lastLevel, tc.requested); got != tc.want {
				t.Fatalf("evict due = %v, want %v", got, tc.want)
			}
		})
	}
}
