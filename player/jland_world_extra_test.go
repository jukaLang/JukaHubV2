package main

// jland_world_extra_test.go covers the newer JukaLand world content: the
// flower and cactus blocks, the generated brick ruins, and the pause sheet's
// next-time-of-day stop.

import (
	"math/rand"
	"testing"
)

func TestJlandNewBlocksArePlaceableAndSaved(t *testing.T) {
	seen := map[jlandTile]bool{}
	for _, tile := range jlandPaletteTiles {
		seen[tile] = true
	}
	for _, tile := range []jlandTile{jlandFlower, jlandCactus} {
		if !seen[tile] {
			t.Fatalf("%s is missing from the Blocks sheet", jlandDef(tile).Name)
		}
		if !jlandValidBlock(tile) {
			t.Fatalf("%s cannot sit in a hotbar slot", jlandDef(tile).Name)
		}
		if _, ok := jlandNetTile(int(tile)); !ok {
			t.Fatalf("%s is refused on the network", jlandDef(tile).Name)
		}
	}
	if jlandDef(jlandFlower).Solid || !jlandDef(jlandFlower).Breakable {
		t.Fatal("Flower must be scenery you can walk through and break")
	}
	if !jlandDef(jlandCactus).Solid || !jlandDef(jlandCactus).Breakable {
		t.Fatal("Cactus must be a solid block that can be broken")
	}

	// A flower does not stop the player's box; a cactus does.
	g := newJlandGame(5)
	w := g.World
	for y := 2; y < 12; y++ {
		for x := 20; x < 30; x++ {
			w.Tiles[y*w.W+x] = jlandAir
		}
	}
	w.Tiles[8*w.W+22] = jlandFlower
	w.Tiles[8*w.W+24] = jlandCactus
	w.rebuildSky()
	if w.boxHits(22.5, 9) {
		t.Fatal("the player's box hits a Flower")
	}
	if !w.boxHits(24.5, 9) {
		t.Fatal("the player's box passes through a Cactus")
	}

	// Both blocks survive a save and load.
	g = newJlandGame(6)
	g.World.set(30, 10, jlandFlower)
	g.World.set(31, 10, jlandCactus)
	back := jlandFromState(g.snapshot())
	if back == nil {
		t.Fatal("a world with the new blocks did not load")
	}
	if back.World.at(30, 10) != jlandFlower || back.World.at(31, 10) != jlandCactus {
		t.Fatalf("after load the cells are %s and %s, want Flower and Cactus",
			jlandDef(back.World.at(30, 10)).Name, jlandDef(back.World.at(31, 10)).Name)
	}
}

func TestJlandNewTileArtIsPainted(t *testing.T) {
	jlandAtlasPixels()
	flower := jlandTileColor(jlandFlower)
	cactus := jlandTileColor(jlandCactus)
	for _, col := range []struct {
		name       string
		R, G, B, A uint8
	}{{"Flower", flower.R, flower.G, flower.B, flower.A}, {"Cactus", cactus.R, cactus.G, cactus.B, cactus.A}} {
		if col.A == 0 || (col.R == 0 && col.G == 0 && col.B == 0) {
			t.Fatalf("%s has no painted atlas cell: %+v", col.name, col)
		}
	}
	if flower == cactus {
		t.Fatal("Flower and Cactus draw in the same colour")
	}
}

func TestJlandRuinBuildsDoorwayRoofAndTorch(t *testing.T) {
	w := jlandGenerate(9, 80, 48)
	// A flat dry shelf for the ruin, away from the middle of the world.
	const ground = 30
	for x := 12; x <= 25; x++ {
		for y := 0; y < ground; y++ {
			w.Tiles[y*w.W+x] = jlandAir
		}
		for y := ground; y < w.H; y++ {
			tile := jlandStone
			switch {
			case y >= w.H-2:
				tile = jlandBedrock
			case y == ground:
				tile = jlandGrass
			}
			w.Tiles[y*w.W+x] = tile
		}
		w.Surface[x] = ground
	}
	w.rebuildSky()

	rng := rand.New(rand.NewSource(1))
	if !jlandBuildRuin(w, rng, 14) {
		t.Fatal("a ruin on flat, dry ground was refused")
	}
	// Find the footprint from the cobble floor.
	x1 := 14
	for x1+1 < w.W && w.at(x1+1, ground) == jlandCobble {
		x1++
	}
	if wd := x1 - 14 + 1; wd < 6 || wd > 8 {
		t.Fatalf("ruin width = %d, want 6..8", wd)
	}
	for x := 14; x <= x1; x++ {
		if w.at(x, ground) != jlandCobble {
			t.Fatalf("ruin floor column %d is %s, want Cobblestone", x, jlandDef(w.at(x, ground)).Name)
		}
	}
	// The left wall has a two-block doorway that the player fits through.
	if w.at(14, ground-1) != jlandAir || w.at(14, ground-2) != jlandAir {
		t.Fatalf("ruin doorway is %s/%s, want air",
			jlandDef(w.at(14, ground-1)).Name, jlandDef(w.at(14, ground-2)).Name)
	}
	if w.boxHits(14.5, float64(ground)) {
		t.Fatal("the player's box is blocked in the ruin doorway")
	}
	// Masonry stands in the walls, the roof sits above the walls, and a torch
	// lights the inside.
	masonry := 0
	for x := 14; x <= x1; x++ {
		for y := ground - 7; y < ground; y++ {
			switch w.at(x, y) {
			case jlandBrick, jlandCobble, jlandGlass:
				masonry++
			}
		}
	}
	if masonry < 8 {
		t.Fatalf("ruin has only %d wall/roof blocks", masonry)
	}
	planks := 0
	for x := 13; x <= x1+1; x++ {
		for y := ground - 7; y < ground-3; y++ {
			if w.at(x, y) == jlandPlanks {
				planks++
			}
		}
	}
	if planks == 0 {
		t.Fatal("ruin roof has no plank boards")
	}
	if w.at(16, ground-1) != jlandTorch {
		t.Fatalf("ruin inside at 16,%d is %s, want a Torch", ground-1, jlandDef(w.at(16, ground-1)).Name)
	}
	// The ruin refuses bad sites: an edge, the middle, and an occupied spot.
	if jlandBuildRuin(w, rand.New(rand.NewSource(2)), 0) {
		t.Fatal("a ruin was built against the world's edge")
	}
	if jlandBuildRuin(w, rand.New(rand.NewSource(3)), w.W/2-3) {
		t.Fatal("a ruin was built in the middle of the world")
	}
	if jlandBuildRuin(w, rand.New(rand.NewSource(4)), 15) {
		t.Fatal("a ruin overwrote another ruin's cobble floor")
	}
}

func TestJlandWorldGeneratesFlowersCactiAndRuins(t *testing.T) {
	var flowers, cacti, bricks int
	var flowerSeeds, cactusSeeds, ruinSeeds int
	for seed := int64(1); seed <= 60; seed++ {
		w := jlandGenerate(seed, jlandWorldW, jlandWorldH)
		f, c, b := 0, 0, 0
		for y := 0; y < w.H; y++ {
			for x := 0; x < w.W; x++ {
				switch w.at(x, y) {
				case jlandFlower:
					f++
					// A flower grows on grass, in the cell above the ground.
					if w.at(x, y+1) != jlandGrass {
						t.Fatalf("seed %d has a Flower at %d,%d on %s, want Grass", seed, x, y, jlandDef(w.at(x, y+1)).Name)
					}
				case jlandCactus:
					c++
				case jlandBrick:
					b++
				}
			}
		}
		if f > 0 {
			flowerSeeds++
		}
		if c > 0 {
			cactusSeeds++
		}
		if b > 0 {
			ruinSeeds++
		}
		flowers += f
		cacti += c
		bricks += b
	}
	if flowers == 0 || flowerSeeds == 0 {
		t.Fatal("no world in 60 seeds generated a Flower")
	}
	if cacti == 0 || cactusSeeds == 0 {
		t.Fatal("no world in 60 seeds generated a Cactus")
	}
	if bricks == 0 || ruinSeeds == 0 {
		t.Fatal("no world in 60 seeds generated a brick ruin")
	}
	t.Logf("60 seeds: %d flowers in %d worlds, %d cacti in %d worlds, %d bricks in %d worlds",
		flowers, flowerSeeds, cacti, cactusSeeds, bricks, ruinSeeds)
}

func TestJlandNextTimeOfDayCycles(t *testing.T) {
	clock := jlandDayLength * 0.08 // a new world starts in the morning
	want := []string{"Midday", "Dusk", "Night", "Morning"}
	prev := clock
	for i, name := range want {
		var got string
		clock, got = jlandNextTimeOfDay(clock)
		if got != name {
			t.Fatalf("stop %d = %q, want %q", i, got, name)
		}
		if clock <= prev {
			t.Fatalf("stop %d moved the clock from %v to %v, want forward", i, prev, clock)
		}
		prev = clock
	}
	// The last stop was the next day's Morning.
	if day := int(clock / jlandDayLength); day != 1 {
		t.Fatalf("after four stops the clock is on day %d, want day 1", day)
	}
	// The time setter lands on the promised light: Midday is full day, Night
	// is the moonlit dark.
	atMidday, _ := jlandNextTimeOfDay(jlandDayLength * 0.08)
	if d := jlandDaylight(atMidday); d < 0.99 {
		t.Fatalf("daylight at Midday = %.2f, want full day", d)
	}
	atNight := jlandDayLength * 0.75
	if d := jlandDaylight(atNight); d > 0.3 {
		t.Fatalf("daylight at Night = %.2f, want the moonlit dark", d)
	}
	// The pause sheet carries the row before Leave.
	if len(jlandPauseItems) < 9 {
		t.Fatalf("pause sheet has %d rows, want room for Next time of day", len(jlandPauseItems))
	}
	found := false
	for i, item := range jlandPauseItems {
		if item == "Next time of day" {
			found = true
			if i != len(jlandPauseItems)-2 {
				t.Fatalf("Next time of day is row %d, want just before Leave at %d", i, len(jlandPauseItems)-1)
			}
		}
	}
	if !found || jlandPauseItems[len(jlandPauseItems)-1] != "Leave JukaLand" {
		t.Fatalf("pause items = %v, want Next time of day before Leave JukaLand", jlandPauseItems)
	}
}
