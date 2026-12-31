package main

// jland_jumpcut_tmp_test.go — a temporary check for the variable jump height.
// Run, then deleted before the change ships. A copy lives in ~/.capy/work.

import (
	"testing"
)

func tmpJumpHeight(t *testing.T, holdFrames int) float64 {
	t.Helper()
	const floorY = 40
	g := flatJland(21, floorY)
	highest := g.P.Y
	for i := 0; i < 120; i++ {
		c := jlandControls{Jump: i == 0, JumpHeld: i < holdFrames}
		g.advance(jlandStep, c)
		if g.P.Y < highest {
			highest = g.P.Y
		}
	}
	return float64(floorY) - highest
}

func TestTmpJumpCutShortensAHeldThenReleasedJump(t *testing.T) {
	full := tmpJumpHeight(t, 120)
	short := tmpJumpHeight(t, 4)
	tap := tmpJumpHeight(t, 1)
	t.Logf("full=%.2f tiles, short hold=%.2f tiles, instant tap=%.2f tiles", full, short, tap)
	if full < 2.0 {
		t.Fatalf("a held jump cleared %.2f tiles, want at least two", full)
	}
	if short >= full-0.3 {
		t.Fatalf("releasing after 4 frames kept %.2f of the %.2f-tile jump; want a clear cut", short, full)
	}
	if tap >= full-0.3 {
		t.Fatalf("an instant tap kept %.2f of the %.2f-tile jump; want a short hop", tap, full)
	}
	if tap < 0.4 {
		t.Fatalf("an instant tap cleared only %.2f tiles; too small to be useful", tap)
	}
}
