package main

// jland_play_test.go — JukaLand as a person plays it, with no window.
//
// The session tests (jland_net_test.go) and the chat tests
// (jland_discord_test.go) cover the parts a friend joins and types into. This
// file covers the game itself: a new world stands you on ground you can stand
// on, a jump clears the ledge the tuning promises, walking climbs a one-tile
// step but not a wall, digging and building make their own sounds (not the
// menu's clicks), ores are counted, and a save comes back the way it went in.

import (
	"bytes"
	"math"
	"testing"
	"time"
)

// withJlandGame points the input layer at one game for a test and puts back
// whatever it found.
func withJlandGame(t *testing.T, g *jlandGame) {
	t.Helper()
	old := jlandRT.game
	jlandRT.game = g
	t.Cleanup(func() { jlandRT.game = old })
}

// listenForSfx swaps the world's sound output for a journal, so a test can hear
// what a press would have played.
func listenForSfx(t *testing.T) *[]bootSfxKind {
	t.Helper()
	heard := []bootSfxKind{}
	old := jlandPlaySfx
	jlandPlaySfx = func(kind bootSfxKind) { heard = append(heard, kind) }
	t.Cleanup(func() { jlandPlaySfx = old })
	return &heard
}

// flatJland puts the whole world on one stone floor at floorY with clear air
// above it, and stands the player on it facing right.
func flatJland(seed int64, floorY int) *jlandGame {
	g := newJlandGame(seed)
	w := g.World
	for y := 0; y < w.H; y++ {
		tile := jlandAir
		if y >= floorY {
			tile = jlandStone
		}
		for x := 0; x < w.W; x++ {
			w.Tiles[y*w.W+x] = tile
		}
	}
	w.rebuildSky()
	g.P = jlandPlayer{X: 20.5, Y: float64(floorY), Facing: 1, OnGround: true}
	return g
}

// ── A new world stands you somewhere you can play ─────────────────────────

func TestJlandNewWorldSpawnsOnStandableGround(t *testing.T) {
	for seed := int64(1); seed <= 40; seed++ {
		g := newJlandGame(seed)
		w := g.World
		px, py := g.P.X, g.P.Y
		if g.World.boxHits(px, py) {
			t.Fatalf("seed %d spawns the player inside solid ground at %.2f,%.2f", seed, px, py)
		}
		col, ground := int(px), int(py)
		if !w.solid(col, ground) {
			t.Fatalf("seed %d spawns on %s, not ground, at %.2f,%.2f", seed, jlandDef(w.at(col, ground)).Name, px, py)
		}
		if w.at(col, ground) == jlandWater {
			t.Fatalf("seed %d spawns the player in water", seed)
		}
		// Room for the whole body: the two rows above the feet are clear.
		for row := ground - 1; row >= ground-2; row-- {
			if w.solid(col, row) {
				t.Fatalf("seed %d spawns with %s in the player's headroom at row %d", seed, jlandDef(w.at(col, row)).Name, row)
			}
		}
	}
}

// ── The movement the tuning promises ─────────────────────────────────────

func TestJlandJumpClearsTwoTilesAndLands(t *testing.T) {
	const floorY = 40
	g := flatJland(11, floorY)
	highest := g.P.Y
	c := jlandControls{Jump: true}
	for i := 0; i < 120; i++ {
		g.advance(jlandStep, c)
		c.Jump = false
		if g.P.Y < highest {
			highest = g.P.Y
		}
	}
	if cleared := float64(floorY) - highest; cleared < 2.0 {
		t.Fatalf("a jump cleared %.2f tiles, want at least two so a two-high ledge can be climbed", cleared)
	}
	if !g.P.OnGround || math.Abs(g.P.Y-float64(floorY)) > 0.01 {
		t.Fatalf("after the jump the player is at y=%.3f (onGround=%v), want back on the floor", g.P.Y, g.P.OnGround)
	}
}

func TestJlandWalksUpAStepButNotThroughAWall(t *testing.T) {
	const floorY = 40
	// A plateau one tile up, reached by walking into it: the step-up rule.
	g := flatJland(12, floorY)
	for x := 23; x < 40; x++ {
		g.World.set(x, floorY-1, jlandStone)
	}
	walk := jlandControls{MoveX: 1}
	for i := 0; i < 120; i++ {
		g.advance(jlandStep, walk)
	}
	if g.P.X < 23.5 {
		t.Fatalf("walking stopped at x=%.2f, want the player to climb the one-tile step", g.P.X)
	}
	if math.Abs(g.P.Y-float64(floorY-1)) > 0.01 || !g.P.OnGround {
		t.Fatalf("the player stands at y=%.2f (onGround=%v), want on top of the step", g.P.Y, g.P.OnGround)
	}

	// A three-high wall stops the same walk; it is not climbed.
	g = flatJland(13, floorY)
	for y := floorY - 3; y < floorY; y++ {
		g.World.set(23, y, jlandStone)
	}
	for i := 0; i < 120; i++ {
		g.advance(jlandStep, walk)
	}
	if g.P.X > 22.7 {
		t.Fatalf("the player reached x=%.2f, want to be stopped by the wall", g.P.X)
	}
	if g.P.Y < float64(floorY)-0.01 {
		t.Fatalf("the player got to y=%.2f, want to stay on the floor", g.P.Y)
	}
}

// ── Digging, building and ore each sound like themselves ─────────────────

func TestJlandDiggingBuildingAndOreHaveTheirOwnSounds(t *testing.T) {
	g := newJlandGame(7)
	withJlandGame(t, g)
	heard := listenForSfx(t)

	px, py := g.World.spawnPoint()
	g.P = jlandPlayer{X: px, Y: py, Facing: 1, OnGround: true}
	col, ground := int(px), int(py)
	if def := jlandDef(g.World.at(col, ground)); !def.Breakable || def.Replace {
		t.Fatalf("the ground under the spawn is %s, not a block a pick can take", def.Name)
	}
	g.AimMode = jlandAimPointer
	g.PtrX, g.PtrY = col, ground

	// Breaking a plain block is the dig, not a menu blip.
	jlandMine(false)
	if len(*heard) != 1 || (*heard)[0] != bootSfxDig {
		t.Fatalf("breaking the ground played %v, want the dig sound", *heard)
	}
	if g.Stats.Mined != 1 {
		t.Fatalf("mined count is %d after one break, want 1", g.Stats.Mined)
	}
	if g.World.at(col, ground) != jlandAir {
		t.Fatalf("the cell is %s after a break, want air", jlandDef(g.World.at(col, ground)).Name)
	}

	// Building is its own tap, and it fills the hole back in.
	g.Slot = 2
	if g.selected() != jlandStone {
		t.Fatalf("slot 2 is %s, want stone", jlandDef(g.selected()).Name)
	}
	jlandBuild(false)
	if len(*heard) != 2 || (*heard)[1] != bootSfxPlace {
		t.Fatalf("building played %v, want the place sound", *heard)
	}
	if g.Stats.Placed != 1 || g.World.at(col, ground) != jlandStone {
		t.Fatalf("the block did not go back in: placed=%d cell=%s", g.Stats.Placed, jlandDef(g.World.at(col, ground)).Name)
	}

	// An ore is counted and gets the brighter find sound.
	g.World.set(col+2, ground, jlandDiamond)
	g.PtrX, g.PtrY = col+2, ground
	jlandMine(false)
	if len(*heard) != 3 || (*heard)[2] != bootSfxOre {
		t.Fatalf("breaking a diamond played %v, want the ore sound", *heard)
	}
	if g.Stats.Ores[3] != 1 {
		t.Fatalf("the diamond count is %d after one diamond, want 1", g.Stats.Ores[3])
	}

	// A held press against nothing is silent: no sound, no hole.
	before := len(*heard)
	g.PtrX, g.PtrY = -40, -40
	jlandMine(true)
	jlandBuild(true)
	if len(*heard) != before {
		t.Fatalf("a repeat against nothing played %v, want silence", (*heard)[before:])
	}
}

func TestJlandSoundsAreAudibleDistinctAndShort(t *testing.T) {
	const rate = int32(48000)
	kinds := []struct {
		kind bootSfxKind
		name string
	}{{bootSfxDig, "dig"}, {bootSfxPlace, "place"}, {bootSfxOre, "ore"}}
	pcm := make([][]byte, len(kinds))
	for i, k := range kinds {
		pcm[i] = bootSfxPCM(rate, k.kind)
		if len(pcm[i]) < int(rate)/100 { // at least 10 ms of sound
			t.Fatalf("the %s sound is %d bytes, too short to be a sound", k.name, len(pcm[i]))
		}
		peak := 0
		for j := 0; j+1 < len(pcm[i]); j += 2 {
			s := int(int16(uint16(pcm[i][j]) | uint16(pcm[i][j+1])<<8))
			if s < 0 {
				s = -s
			}
			if s > peak {
				peak = s
			}
		}
		// Loud enough to hear on the handheld's speaker, well under clipping.
		if peak < 32767/10 {
			t.Fatalf("the %s sound peaks at %d, too quiet to hear", k.name, peak)
		}
		if peak > 32767*3/4 {
			t.Fatalf("the %s sound peaks at %d, close enough to clip to distort", k.name, peak)
		}
	}
	nav := bootSfxPCM(rate, bootSfxNav)
	for i, k := range kinds {
		if bytes.Equal(pcm[i], nav) {
			t.Fatalf("the %s sound is the navigation blip", k.name)
		}
		for j := i + 1; j < len(kinds); j++ {
			if bytes.Equal(pcm[i], pcm[j]) {
				t.Fatalf("the %s and %s sounds are the same sound", k.name, kinds[j].name)
			}
		}
	}
	// A held mine repeats every 170 ms; a sound longer than that would pile up
	// in the speaker's queue instead of keeping up with the pick.
	if d := time.Duration(len(pcm[0])/2) * time.Second / time.Duration(rate); d > 120*time.Millisecond {
		t.Fatalf("the dig sound lasts %s, longer than the 170 ms the pick repeats at", d)
	}
}

// ── A save comes back the way it went in ─────────────────────────────────

func TestJlandSaveRoundTripKeepsTheWorldAndTheWalk(t *testing.T) {
	g := flatJland(13, 40)
	g.World.set(25, 39, jlandDiamond)
	g.World.set(26, 39, jlandTorch)
	g.P.X, g.P.Y, g.P.Facing = 30.25, 40, -1
	g.Slot = 4
	g.Stats = jlandStats{Mined: 7, Placed: 3, Ores: [4]int{1, 2, 3, 4}}
	g.Clock = 123.5

	back := jlandFromState(g.snapshot())
	if back == nil {
		t.Fatal("a save this build just wrote was not loadable")
	}
	if len(back.World.Tiles) != len(g.World.Tiles) {
		t.Fatalf("the world came back with %d tiles, want %d", len(back.World.Tiles), len(g.World.Tiles))
	}
	for i, tile := range g.World.Tiles {
		if back.World.Tiles[i] != tile {
			t.Fatalf("tile %d came back as %s, want %s", i, jlandDef(back.World.Tiles[i]).Name, jlandDef(tile).Name)
		}
	}
	if back.P.X != g.P.X || back.P.Y != g.P.Y || back.P.Facing != g.P.Facing {
		t.Fatalf("the player came back at %.2f,%.2f facing %d, want %.2f,%.2f facing %d",
			back.P.X, back.P.Y, back.P.Facing, g.P.X, g.P.Y, g.P.Facing)
	}
	if back.Slot != g.Slot || back.Stats != g.Stats || back.Clock != g.Clock {
		t.Fatalf("the save lost the slot, the tallies or the clock: %+v vs %+v", back.Stats, g.Stats)
	}

	// A damaged save is refused outright rather than half-loaded.
	bad := *g.snapshot()
	bad.Tiles = bad.Tiles[:len(bad.Tiles)-1]
	if jlandFromState(&bad) != nil {
		t.Fatal("a truncated save was loaded instead of replaced with a new world")
	}
}

// ── The day has light, dusk and night, and wraps ──────────────────────────

func TestJlandDayWrapsThroughLightDuskAndNight(t *testing.T) {
	if d := jlandDaylight(0); d != 1 {
		t.Fatalf("daylight at the start of the day is %.2f, want 1", d)
	}
	if d := jlandDaylight(jlandDayLength * 0.5); d != 1 {
		t.Fatalf("daylight at midday is %.2f, want 1", d)
	}
	if d := jlandDaylight(jlandDayLength * 0.75); math.Abs(d-0.28) > 1e-9 {
		t.Fatalf("daylight at midnight is %.2f, want the moonlit 0.28", d)
	}
	if math.Abs(jlandDaylight(jlandDayLength*3+7)-jlandDaylight(7)) > 1e-9 {
		t.Fatal("the day does not wrap: three days in, the sky differs from the first day")
	}
}

// A new world opens at the peak of sunrise, in day, so night mobs and labels
// do not start with it. Night starts during sundown and ends during sunrise.
func TestJlandNewWorldStartsInDayAndNightCrossesAtDuskAndDawn(t *testing.T) {
	g := newJlandGame(1)
	if got := jlandDayPhase(g.Clock); got != "Sunrise" {
		t.Fatalf("new world phase = %q, want Sunrise", got)
	}
	if d := jlandDaylight(g.Clock); d < 0.5 {
		t.Fatalf("daylight at new world's start = %.2f, want at least 0.5", d)
	}
	if jlandNightAt(g.Clock) {
		t.Fatalf("new world starts at night (clock %.2f)", g.Clock/jlandDayLength)
	}
	// Sundown: still day at its peak (0.58), night once the dark is below the
	// threshold (0.62), and night through the middle of the night.
	for _, c := range []struct {
		at   float64
		want bool
	}{
		{0.50, false}, {0.58, false}, {0.62, true}, {0.75, true}, {0.86, true},
		// Sunrise: night before the threshold is crossed, day at the 0.94 peak.
		{0.90, true}, {0.94, false}, {0.0, false},
	} {
		clock := jlandDayLength * c.at
		if got := jlandDaylight(clock); (got < 0.5) != c.want {
			t.Fatalf("at %.2f daylight is %.3f, night = %v, want %v", c.at, got, got < 0.5, c.want)
		}
		if got := jlandNightAt(clock); got != c.want {
			t.Fatalf("jlandNightAt at %.2f = %v, want %v", c.at, got, c.want)
		}
	}
	// The two crossings are inside sundown and sunrise, not inside day.
	cross := func(lo, hi float64, loNight bool) float64 {
		for i := 0; i < 60; i++ {
			mid := (lo + hi) / 2
			if jlandNightAt(jlandDayLength*mid) == loNight {
				lo = mid
			} else {
				hi = mid
			}
		}
		return (lo + hi) / 2
	}
	dusk := cross(0.53, 0.62, false)
	dawn := cross(0.90, 0.94, true)
	if dusk < 0.50 || dusk > 0.66 {
		t.Fatalf("sundown crossing at %.3f is outside Sundown", dusk)
	}
	if dawn < 0.86 || dawn > 1.0 {
		t.Fatalf("sunrise crossing at %.3f is outside Sunrise", dawn)
	}
	if jlandNightAt(0) || jlandNightAt(jlandDayLength*0.5) || jlandNightAt(jlandDayLength*0.94) {
		t.Fatal("day should not be night")
	}
}
