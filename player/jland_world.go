package main

// jland_world.go — JukaLand's rules, with no SDL in sight.
//
// JukaLand is the small block-building game that ships with JukaHub: a side-on
// world of grass, stone, caves and ore that the player walks around, digs into
// and builds on. Everything that decides what happens lives here — the world
// and its generator, the player's movement and collision, which block a press
// reaches and whether it may be placed or broken, and the save format — so it
// can be tested without a window. The drawing (jland_render.go), the input and
// the session (jland_input.go) and the scene (jukaland.go) only ask this file.
//
// Units are tiles: the player's X is the centre of their feet and Y is the
// bottom of their feet, both in tile coordinates with y growing downwards.

import (
	"math"
	"math/rand"
)

// jlandTile is one cell of the world grid.
type jlandTile uint8

const (
	jlandAir jlandTile = iota
	jlandGrass
	jlandDirt
	jlandStone
	jlandCobble
	jlandSand
	jlandWater
	jlandTrunk
	jlandLeaves
	jlandLog
	jlandPlanks
	jlandBrick
	jlandGlass
	jlandTorch
	jlandCoal
	jlandIron
	jlandGold
	jlandDiamond
	jlandSnow
	jlandBedrock
	jlandMossy
	jlandSandstone
	jlandGravel
	jlandIce
	jlandLamp
	jlandBookshelf
	jlandLadder
	jlandChest
	jlandFlower
	jlandCactus
	jlandStoneBrick
	jlandDungeonBrick
	jlandPillar
	jlandDoor
	jlandFence
	jlandCarpet
	jlandCrate
	jlandTNT
	jlandBounce
	jlandCloud
	jlandSpikeTrap
	jlandTileCount
)

// jlandTileDef is what a tile is: whether it stops the player, whether a press
// may remove it, whether a placed block may take its cell, and how far it
// lights the dark around it.
type jlandTileDef struct {
	Name      string
	Solid     bool
	Breakable bool
	Replace   bool
	Loot      bool    // a treasure chest: breakable, but not a building block
	Climb     bool    // a player inside it can climb up
	Slippery  bool    // walking on it slides
	Bounce    bool    // landing on it springs the player high
	Light     float64 // how far it lights the dark around it
	Ore       int     // 1..4 indexes jlandStats.Ores; 0 = not an ore
}

// jlandTiles is the tile table. Tree trunks and leaves are scenery the player
// walks through (a forest is not a maze), while a log or a plank the player
// placed is a wall.
var jlandTiles = [jlandTileCount]jlandTileDef{
	jlandAir:          {Name: "Air", Replace: true},
	jlandGrass:        {Name: "Grass", Solid: true, Breakable: true},
	jlandDirt:         {Name: "Dirt", Solid: true, Breakable: true},
	jlandStone:        {Name: "Stone", Solid: true, Breakable: true},
	jlandCobble:       {Name: "Cobblestone", Solid: true, Breakable: true},
	jlandSand:         {Name: "Sand", Solid: true, Breakable: true},
	jlandWater:        {Name: "Water", Replace: true},
	jlandTrunk:        {Name: "Tree", Breakable: true},
	jlandLeaves:       {Name: "Leaves", Breakable: true},
	jlandLog:          {Name: "Log", Solid: true, Breakable: true},
	jlandPlanks:       {Name: "Planks", Solid: true, Breakable: true},
	jlandBrick:        {Name: "Brick", Solid: true, Breakable: true},
	jlandGlass:        {Name: "Glass", Solid: true, Breakable: true},
	jlandTorch:        {Name: "Torch", Breakable: true, Light: 7},
	jlandCoal:         {Name: "Coal", Solid: true, Breakable: true, Ore: 1},
	jlandIron:         {Name: "Iron", Solid: true, Breakable: true, Ore: 2},
	jlandGold:         {Name: "Gold", Solid: true, Breakable: true, Ore: 3},
	jlandDiamond:      {Name: "Diamond", Solid: true, Breakable: true, Ore: 4},
	jlandSnow:         {Name: "Snow", Solid: true, Breakable: true},
	jlandBedrock:      {Name: "Bedrock", Solid: true},
	jlandMossy:        {Name: "Mossy Cobble", Solid: true, Breakable: true},
	jlandSandstone:    {Name: "Sandstone", Solid: true, Breakable: true},
	jlandGravel:       {Name: "Gravel", Solid: true, Breakable: true},
	jlandIce:          {Name: "Ice", Solid: true, Breakable: true, Slippery: true},
	jlandLamp:         {Name: "Lamp", Solid: true, Breakable: true, Light: 9},
	jlandBookshelf:    {Name: "Bookshelf", Solid: true, Breakable: true},
	jlandLadder:       {Name: "Ladder", Breakable: true, Climb: true},
	jlandChest:        {Name: "Chest", Loot: true},
	jlandFlower:       {Name: "Flower", Breakable: true},
	jlandCactus:       {Name: "Cactus", Solid: true, Breakable: true},
	jlandStoneBrick:   {Name: "Stone Bricks", Solid: true, Breakable: true},
	jlandDungeonBrick: {Name: "Dungeon Brick", Solid: true, Breakable: true},
	jlandPillar:       {Name: "Pillar", Solid: true, Breakable: true},
	jlandDoor:         {Name: "Wood Door", Breakable: true},
	jlandFence:        {Name: "Fence", Breakable: true},
	jlandCarpet:       {Name: "Carpet", Breakable: true},
	jlandCrate:        {Name: "Crate", Solid: true, Breakable: true},
	jlandTNT:          {Name: "TNT", Solid: true, Breakable: true},
	jlandBounce:       {Name: "Bounce Block", Solid: true, Breakable: true, Bounce: true},
	jlandCloud:        {Name: "Cloud", Breakable: true},
	jlandSpikeTrap:    {Name: "Spike Trap", Breakable: true},
}

// jlandDef returns a tile's definition; a value no tile has (a damaged save)
// reads as air rather than indexing past the table.
func jlandDef(t jlandTile) jlandTileDef {
	if int(t) >= len(jlandTiles) {
		return jlandTiles[jlandAir]
	}
	return jlandTiles[t]
}

// jlandHotbarSlots is how many blocks the hotbar holds, in the order the slots
// are drawn and the number keys pick them.
const jlandHotbarSlots = 10

// jlandHotbar is the default hotbar: what the player builds with until they
// put another block from the Blocks sheet into a slot. Building is creative:
// every block is always available, so the game is about what you make, not
// about grinding for it.
var jlandHotbar = [jlandHotbarSlots]jlandTile{
	jlandGrass, jlandDirt, jlandStone, jlandCobble, jlandSand,
	jlandPlanks, jlandLog, jlandBrick, jlandGlass, jlandTorch,
}

// jlandPaletteTiles are the blocks the Blocks sheet offers, in the order it
// draws them: every block a player may place, scenery and ores included.
var jlandPaletteTiles = [...]jlandTile{
	jlandGrass, jlandDirt, jlandStone, jlandCobble, jlandSand, jlandSnow,
	jlandPlanks, jlandLog, jlandTrunk, jlandLeaves, jlandBrick, jlandGlass, jlandTorch,
	jlandCoal, jlandIron, jlandGold, jlandDiamond,
	jlandMossy, jlandSandstone, jlandGravel, jlandIce, jlandLamp, jlandBookshelf, jlandLadder,
	jlandFlower, jlandCactus, jlandStoneBrick, jlandDungeonBrick, jlandPillar,
	jlandDoor, jlandFence, jlandCarpet, jlandCrate, jlandTNT,
	jlandBounce, jlandCloud, jlandSpikeTrap,
}

// jlandValidBlock reports whether t is a block that can sit in a hotbar slot:
// a real tile that is not air, water or bedrock.
func jlandValidBlock(t jlandTile) bool {
	if int(t) <= int(jlandAir) || int(t) >= int(jlandTileCount) {
		return false
	}
	return t != jlandWater && t != jlandBedrock && !jlandDef(t).Loot
}

// jlandOreNames names the four ore counters in the order jlandStats.Ores keeps
// them.
var jlandOreNames = [4]string{"Coal", "Iron", "Gold", "Diamond"}

const (
	// jlandWorldW and jlandWorldH are a new world's size in tiles: several
	// screens wide and deep enough for caves and every ore band.
	jlandWorldW = 160
	jlandWorldH = 64
	// jlandSaveVersion marks the save format. Saves from the first JukaLand
	// (a 50x28 grid of a different tile set) carry no version and are replaced
	// by a new world.
	jlandSaveVersion = 2

	jlandPlayerW   = 0.7
	jlandPlayerH   = 1.7
	jlandGravity   = 38.0
	jlandMaxFall   = 22.0
	jlandWalkSpeed = 6.5
	// jlandJumpSpeed clears a little over two tiles, so a two-high ledge can be
	// climbed without building a step.
	jlandJumpSpeed = 13.2
	// jlandJumpCutVY caps a jump whose button was let go early: a tap becomes a
	// short hop, a hold keeps the full arc. Chosen so the smallest hop still
	// clears a flower bed and reaches about half a tile.
	jlandJumpCutVY = 7.0
	// jlandBounceSpeed clears about five tiles from a Bounce Block.
	jlandBounceSpeed = 19.5
	jlandSwimSpeed   = 5.5
	// jlandClimbSpeed is how fast a player climbs a ladder while holding jump.
	jlandClimbSpeed = 4.6
	// jlandReach is how far (tile centre to the player's middle) a block can be
	// broken or picked. Building reaches further, so walls and floors can be
	// laid from a distance.
	jlandReach      = 4.6
	jlandBuildReach = 8.5
	// jlandStep is the fixed physics step; a frame runs as many as fit.
	jlandStep = 1.0 / 60.0
	jlandEps  = 1e-6
	// jlandDayLength is one day and night, in seconds of play.
	jlandDayLength = 600.0
	// jlandMaxHearts is how many knocks a player can take before fainting.
	jlandMaxHearts = 5
)

// ── World ────────────────────────────────────────────────────────────────

// jlandWorld is the grid. Surface remembers where the ground was when the
// world was made, so a hole dug below it shows a cave wall instead of sky;
// skyTop is the first solid row of each column, kept current for lighting.
type jlandWorld struct {
	W, H    int
	Tiles   []jlandTile
	Surface []int
	skyTop  []int
}

func (w *jlandWorld) in(x, y int) bool {
	return w != nil && x >= 0 && y >= 0 && x < w.W && y < w.H
}

// at reads a cell. Past the side walls and the floor is solid rock, so the
// player can never leave the world; above the top is open sky.
func (w *jlandWorld) at(x, y int) jlandTile {
	if w == nil || x < 0 || x >= w.W || y >= w.H {
		return jlandBedrock
	}
	if y < 0 {
		return jlandAir
	}
	return w.Tiles[y*w.W+x]
}

func (w *jlandWorld) solid(x, y int) bool {
	return jlandDef(w.at(x, y)).Solid
}

// set writes a cell and keeps the column's light boundary current.
func (w *jlandWorld) set(x, y int, t jlandTile) bool {
	if !w.in(x, y) {
		return false
	}
	w.Tiles[y*w.W+x] = t
	w.refreshColumn(x)
	return true
}

// firstSolid is the first solid row at or below the ground line (H when the
// column is open all the way down, which the bedrock floor never allows).
// Structures above the ground — a roof, a tower, a sky island — are ignored,
// so they do not cast a dark stripe over the ground below them.
func (w *jlandWorld) firstSolid(x int) int {
	y0 := 0
	if len(w.Surface) == w.W && w.Surface[x] > 0 {
		y0 = w.Surface[x]
	}
	for y := y0; y < w.H; y++ {
		if jlandDef(w.Tiles[y*w.W+x]).Solid {
			return y
		}
	}
	return w.H
}

func (w *jlandWorld) refreshColumn(x int) {
	if x < 0 || x >= w.W {
		return
	}
	if len(w.skyTop) != w.W {
		w.skyTop = make([]int, w.W)
		for i := range w.skyTop {
			w.skyTop[i] = w.firstSolid(i)
		}
		return
	}
	w.skyTop[x] = w.firstSolid(x)
}

func (w *jlandWorld) rebuildSky() {
	w.skyTop = nil
	w.refreshColumn(0)
}

// skyRow is the first solid row of column x; 0 outside the world.
func (w *jlandWorld) skyRow(x int) int {
	if x < 0 || x >= w.W || len(w.skyTop) != w.W {
		return 0
	}
	return w.skyTop[x]
}

// surfaceRow is the ground row column x was generated with.
func (w *jlandWorld) surfaceRow(x int) int {
	if x < 0 || x >= len(w.Surface) {
		return 0
	}
	return w.Surface[x]
}

// boxRange is the span of cells an axis-aligned box covers. A box whose edge
// sits exactly on a cell boundary does not reach into the next cell.
func jlandBoxRange(left, top, right, bottom float64) (x0, y0, x1, y1 int) {
	x0 = int(math.Floor(left))
	x1 = int(math.Floor(right - jlandEps))
	y0 = int(math.Floor(top))
	y1 = int(math.Floor(bottom - jlandEps))
	return x0, y0, x1, y1
}

// boxHits reports whether a player standing with feet at (x, y) overlaps a
// solid cell.
func (w *jlandWorld) boxHits(x, y float64) bool {
	x0, y0, x1, y1 := jlandBoxRange(x-jlandPlayerW/2, y-jlandPlayerH, x+jlandPlayerW/2, y)
	for ty := y0; ty <= y1; ty++ {
		for tx := x0; tx <= x1; tx++ {
			if w.solid(tx, ty) {
				return true
			}
		}
	}
	return false
}

// boxTouches reports whether that box overlaps a cell of type t.
func (w *jlandWorld) boxTouches(x, y float64, t jlandTile) bool {
	x0, y0, x1, y1 := jlandBoxRange(x-jlandPlayerW/2, y-jlandPlayerH, x+jlandPlayerW/2, y)
	for ty := y0; ty <= y1; ty++ {
		for tx := x0; tx <= x1; tx++ {
			if w.at(tx, ty) == t {
				return true
			}
		}
	}
	return false
}

// boxTouchesClimb reports whether that box overlaps a cell a player can climb.
func (w *jlandWorld) boxTouchesClimb(x, y float64) bool {
	x0, y0, x1, y1 := jlandBoxRange(x-jlandPlayerW/2, y-jlandPlayerH, x+jlandPlayerW/2, y)
	for ty := y0; ty <= y1; ty++ {
		for tx := x0; tx <= x1; tx++ {
			if jlandDef(w.at(tx, ty)).Climb {
				return true
			}
		}
	}
	return false
}

// spawnPoint is where a player starts: on dry ground as close to the middle of
// the world as there is room to stand.
func (w *jlandWorld) spawnPoint() (float64, float64) {
	center := w.W / 2
	for d := 0; d < w.W/2; d++ {
		for _, x := range [2]int{center - d, center + d} {
			if x < 1 || x >= w.W-1 {
				continue
			}
			y := w.firstSolid(x)
			if y <= 2 || y >= w.H-1 || y < w.Surface[x] || w.at(x, y-1) == jlandWater || jlandDef(w.at(x, y-1)).Climb {
				continue
			}
			px := float64(x) + 0.5
			if !w.boxHits(px, float64(y)) {
				return px, float64(y)
			}
		}
	}
	return float64(center) + 0.5, 2
}

// ── Generation ───────────────────────────────────────────────────────────

// jlandNoise is smooth 1D value noise: random heights on a lattice every
// period columns, blended with a cosine so hills have no corners.
type jlandNoise struct {
	period float64
	values []float64
}

func newJlandNoise(rng *rand.Rand, width int, period float64) jlandNoise {
	n := int(float64(width)/period) + 3
	values := make([]float64, n)
	for i := range values {
		values[i] = rng.Float64()*2 - 1
	}
	return jlandNoise{period: period, values: values}
}

func (n jlandNoise) at(x float64) float64 {
	if n.period <= 0 || len(n.values) < 2 {
		return 0
	}
	f := x / n.period
	i := int(math.Floor(f))
	if i < 0 {
		i = 0
	}
	if i > len(n.values)-2 {
		i = len(n.values) - 2
	}
	t := math.Max(0, math.Min(1, f-float64(i)))
	s := (1 - math.Cos(t*math.Pi)) / 2
	return n.values[i]*(1-s) + n.values[i+1]*s
}

// jlandGenerate builds a world from a seed: rolling hills with grass, sandy
// stretches and snowy peaks, dirt over stone, worm caves, ore veins that get
// rarer and richer with depth, lakes in the valleys, trees, and a bedrock
// floor. The same seed always makes the same world.
func jlandGenerate(seed int64, width, height int) *jlandWorld {
	if width < 32 {
		width = 32
	}
	if height < 24 {
		height = 24
	}
	rng := rand.New(rand.NewSource(seed))
	w := &jlandWorld{W: width, H: height, Tiles: make([]jlandTile, width*height), Surface: make([]int, width)}

	hills := newJlandNoise(rng, width, 40)
	bumps := newJlandNoise(rng, width, 13)
	detail := newJlandNoise(rng, width, 5)
	biome := newJlandNoise(rng, width, 56)
	base := float64(height) * 0.40
	minSurface, maxSurface := height/5, height*3/5
	for x := 0; x < width; x++ {
		fx := float64(x)
		s := int(math.Round(base + hills.at(fx)*7 + bumps.at(fx)*3 + detail.at(fx)*1.2))
		if s < minSurface {
			s = minSurface
		}
		if s > maxSurface {
			s = maxSurface
		}
		w.Surface[x] = s
	}

	seaLevel := int(base) + 4
	snowLine := int(base) - 5
	for x := 0; x < width; x++ {
		s := w.Surface[x]
		desert := biome.at(float64(x)) > 0.45
		dirtDepth := 3 + rng.Intn(2)
		for y := s; y < height; y++ {
			depth := y - s
			var t jlandTile
			switch {
			case y >= height-1:
				t = jlandBedrock
			case y >= height-3 && rng.Intn(3) == 0:
				t = jlandBedrock
			case depth == 0 && desert:
				t = jlandSand
			case depth == 0 && s <= snowLine:
				t = jlandSnow
			case depth == 0:
				t = jlandGrass
			case depth < dirtDepth && desert:
				t = jlandSand
			case desert && depth < dirtDepth+3:
				t = jlandSandstone
			case depth < dirtDepth:
				t = jlandDirt
			default:
				t = jlandStone
			}
			w.Tiles[y*width+x] = t
		}
	}

	// Caves: worms that wander through the rock and dirt, never closer than a
	// few rows to the grass so the surface stays walkable.
	worms := width / 10
	for i := 0; i < worms; i++ {
		x := float64(rng.Intn(width))
		room := height - w.Surface[int(x)] - 12
		if room < 1 {
			room = 1
		}
		y := float64(w.Surface[int(x)] + 6 + rng.Intn(room))
		angle := rng.Float64() * 2 * math.Pi
		length := 25 + rng.Intn(45)
		for step := 0; step < length; step++ {
			w.carve(x, y, 1.0+rng.Float64()*1.2)
			angle += (rng.Float64() - 0.5) * 0.9
			x += math.Cos(angle)
			y += math.Sin(angle) * 0.6
			if x < 1 || x > float64(width-2) || y > float64(height-4) {
				break
			}
		}
	}

	// Ore: coal anywhere in the rock, iron a little deeper, gold deeper still
	// and diamonds only near the floor.
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if w.Tiles[y*width+x] != jlandStone {
				continue
			}
			depth := y - w.Surface[x]
			ore := jlandAir
			switch roll := rng.Float64(); {
			case roll < 0.003:
				if depth > 26 {
					ore = jlandDiamond
				}
			case roll < 0.009:
				if depth > 16 {
					ore = jlandGold
				}
			case roll < 0.021:
				if depth > 8 {
					ore = jlandIron
				}
			case roll < 0.035:
				ore = jlandCoal
			}
			if ore != jlandAir {
				w.vein(rng, x, y, ore)
			}
		}
	}

	// Gravel: small pockets scattered through the stone.
	for i := 0; i < width/6; i++ {
		x := 1 + rng.Intn(width-2)
		room := height - w.Surface[x] - 6
		if room < 1 {
			continue
		}
		y := w.Surface[x] + 4 + rng.Intn(room)
		if w.Tiles[y*width+x] == jlandStone {
			w.vein(rng, x, y, jlandGravel)
		}
	}

	// Mossy cobble: stone that a cave opened to the air, a few rows under the
	// surface, wears moss.
	for y := 2; y < height-1; y++ {
		for x := 1; x < width-1; x++ {
			if w.Tiles[y*width+x] != jlandStone {
				continue
			}
			depth := y - w.Surface[x]
			if depth < 3 || depth > 20 {
				continue
			}
			if w.Tiles[(y-1)*width+x] != jlandAir && w.Tiles[(y+1)*width+x] != jlandAir &&
				w.Tiles[y*width+x-1] != jlandAir && w.Tiles[y*width+x+1] != jlandAir {
				continue
			}
			if rng.Float64() < 0.35 {
				w.Tiles[y*width+x] = jlandMossy
			}
		}
	}

	// Lakes: every valley that dips below the sea line fills with water and
	// gets a sandy bed, with gravel here and there. A cold stretch (the same
	// biome noise that makes snowy peaks) freezes the top of its lake into ice.
	for x := 0; x < width; x++ {
		s := w.Surface[x]
		if s <= seaLevel {
			continue
		}
		cold := biome.at(float64(x)) < -0.35
		for y := seaLevel; y < s; y++ {
			if cold && y == seaLevel {
				w.Tiles[y*width+x] = jlandIce
				continue
			}
			w.Tiles[y*width+x] = jlandWater
		}
		for y := s; y < s+3 && y < height-1; y++ {
			switch w.Tiles[y*width+x] {
			case jlandGrass, jlandDirt, jlandSnow:
				if y == s+1 && x%3 == 0 {
					w.Tiles[y*width+x] = jlandGravel
				} else {
					w.Tiles[y*width+x] = jlandSand
				}
			}
		}
	}

	// Trees on grass and snow, spaced so their crowns do not merge into one
	// green wall.
	last := -10
	for x := 3; x < width-3; x++ {
		s := w.Surface[x]
		top := w.Tiles[s*width+x]
		if top != jlandGrass && top != jlandSnow {
			continue
		}
		if x-last < 5 || rng.Float64() > 0.32 {
			continue
		}
		trunk := 4 + rng.Intn(3)
		if s-trunk-3 < 1 || w.Tiles[(s-1)*width+x] != jlandAir {
			continue
		}
		for i := 1; i <= trunk; i++ {
			w.Tiles[(s-i)*width+x] = jlandTrunk
		}
		crown := s - trunk
		for dy := -2; dy <= 1; dy++ {
			span := 2
			if dy == -2 {
				span = 1
			}
			for dx := -span; dx <= span; dx++ {
				if (dx == -2 || dx == 2) && dy != 0 && rng.Intn(2) == 0 {
					continue
				}
				tx, ty := x+dx, crown+dy
				if w.in(tx, ty) && w.Tiles[ty*width+tx] == jlandAir {
					w.Tiles[ty*width+tx] = jlandLeaves
				}
			}
		}
		last = x
	}

	// Cacti on desert sand and flowers on grass.
	for x := 3; x < width-3; x++ {
		s := w.Surface[x]
		if biome.at(float64(x)) > 0.45 && w.Tiles[s*width+x] == jlandSand && w.Tiles[(s-1)*width+x] == jlandAir {
			if rng.Float64() < 0.2 {
				h := 1 + rng.Intn(2)
				if s-h-1 >= 1 {
					for i := 1; i <= h; i++ {
						w.Tiles[(s-i)*width+x] = jlandCactus
					}
				}
			}
		}
	}
	for x := 2; x < width-2; x++ {
		s := w.Surface[x]
		if w.Tiles[s*width+x] == jlandGrass && s-1 >= 1 && w.Tiles[(s-1)*width+x] == jlandAir && rng.Float64() < 0.14 {
			w.Tiles[(s-1)*width+x] = jlandFlower
		}
	}

	// Landmarks and treasure: cabins on the surface, dungeons below ground and
	// chests in the caves.
	w.placeCabins(rng)
	w.placeDungeons(rng)
	w.placeCaveChests(rng)
	w.placeSkyIslands(rng)

	w.rebuildSky()
	return w
}

// placeCabins puts up to three small cabins on flat grass: planks walls, a
// brick roof, a door on the right, a chest inside, bookshelves on the wall
// and a lamp under the roof. Each one is a landmark to find while walking.
func (w *jlandWorld) placeCabins(rng *rand.Rand) {
	var cand []int
	for x := 9; x < w.W-9; x++ {
		s := w.Surface[x]
		if s < 12 || s > w.H-10 {
			continue
		}
		ok := true
		for dx := -3; dx <= 3; dx++ {
			sd := w.Surface[x+dx]
			if w.Tiles[sd*w.W+x+dx] != jlandGrass || sd < s-1 || sd > s+1 {
				ok = false
				break
			}
		}
		if ok {
			for dx := -3; dx <= 3 && ok; dx++ {
				for dy := 1; dy <= 6; dy++ {
					t := w.Tiles[(s-dy)*w.W+x+dx]
					if t == jlandWater || t == jlandIce {
						ok = false
						break
					}
				}
			}
		}
		if ok {
			cand = append(cand, x)
		}
	}
	rng.Shuffle(len(cand), func(i, j int) { cand[i], cand[j] = cand[j], cand[i] })
	var placed []int
	for _, x := range cand {
		if len(placed) >= 3 {
			break
		}
		near := false
		for _, px := range placed {
			d := x - px
			if d < 0 {
				d = -d
			}
			if d < 30 {
				near = true
				break
			}
		}
		if near {
			continue
		}
		s := w.Surface[x]
		for dx := -3; dx <= 3; dx++ {
			for dy := 1; dy <= 9; dy++ {
				if s-dy >= 1 {
					w.Tiles[(s-dy)*w.W+x+dx] = jlandAir
				}
			}
			// Level the pad so the whole cabin stands on row s.
			w.Tiles[s*w.W+x+dx] = jlandGrass
			w.Surface[x+dx] = s
		}
		for dy := 1; dy <= 4; dy++ {
			w.Tiles[(s-dy)*w.W+x-3] = jlandPlanks
			w.Tiles[(s-dy)*w.W+x+3] = jlandPlanks
		}
		for dx := -3; dx <= 3; dx++ {
			w.Tiles[(s-5)*w.W+x+dx] = jlandBrick
		}
		// The door on the right wall, two cells high.
		w.Tiles[(s-1)*w.W+x+3] = jlandAir
		w.Tiles[(s-2)*w.W+x+3] = jlandAir
		// Inside: the chest on the floor, bookshelves up on the wall, a lamp
		// under the roof.
		w.Tiles[(s-1)*w.W+x-2] = jlandChest
		w.Tiles[(s-3)*w.W+x+1] = jlandBookshelf
		w.Tiles[(s-3)*w.W+x+2] = jlandBookshelf
		w.Tiles[(s-4)*w.W+x-1] = jlandLamp
		placed = append(placed, x)
	}
}

// placeDungeons puts up to two hidden dungeons under the surface. Each has a
// brick arch on the grass, a ladder shaft down through the rock, a main hall,
// two side rooms linked by short corridors, lamps and torches, and three
// chests: one in each side room and one in the hall.
func (w *jlandWorld) placeDungeons(rng *rand.Rand) {
	if w.W < 60 || w.H < 40 {
		return
	}
	var placed []int
	for attempt := 0; attempt < 240 && len(placed) < 2; attempt++ {
		ex := 21 + rng.Intn(w.W-42)
		s := w.Surface[ex]
		if s < 10 || s+17 >= w.H-2 {
			continue
		}
		ok := true
		for dx := -2; dx <= 2 && ok; dx++ {
			sd := w.Surface[ex+dx]
			if sd < s-1 || sd > s+1 {
				ok = false
				break
			}
			tt := w.Tiles[sd*w.W+ex+dx]
			if tt != jlandGrass && tt != jlandSand && tt != jlandSnow {
				ok = false
				break
			}
			for dy := 1; dy <= 6; dy++ {
				t := w.Tiles[(s-dy)*w.W+ex+dx]
				if t == jlandWater || t == jlandIce {
					ok = false
					break
				}
			}
		}
		if ok {
			for dx := -3; dx <= 3 && ok; dx++ {
				for dy := 1; dy <= 5; dy++ {
					switch w.at(ex+dx, s-dy) {
					case jlandWater, jlandIce, jlandPlanks, jlandBrick, jlandBookshelf, jlandChest, jlandLamp:
						ok = false
					}
					if !ok {
						break
					}
				}
			}
		}
		for _, px := range placed {
			if ex-px < 44 && px-ex < 44 {
				ok = false
				break
			}
		}
		if !ok || !w.buildDungeon(rng, ex, s) {
			continue
		}
		placed = append(placed, ex)
	}
}

// buildDungeon carves one dungeon whose entrance ladder is at column ex, on
// ground row s. It answers false when the rooms would not fit.
func (w *jlandWorld) buildDungeon(rng *rand.Rand, ex, s int) bool {
	y0 := s + 9 + rng.Intn(2)
	y1 := y0 + 4
	if y1+2 >= w.H-2 {
		return false
	}
	put := func(x, y int, t jlandTile) {
		if x >= 0 && y >= 0 && x < w.W && y < w.H {
			w.Tiles[y*w.W+x] = t
		}
	}
	top := w.Tiles[s*w.W+ex]
	for dx := -2; dx <= 2; dx++ {
		for dy := 1; dy <= 9; dy++ {
			if s-dy >= 1 {
				put(ex+dx, s-dy, jlandAir)
			}
		}
		put(ex+dx, s, top)
		w.Surface[ex+dx] = s
	}

	room := func(x0, x1, ry0, ry1 int) {
		for y := ry0 - 1; y <= ry1+1; y++ {
			for x := x0 - 1; x <= x1+1; x++ {
				t := jlandDungeonBrick
				if x >= x0 && x <= x1 && y >= ry0 && y <= ry1 {
					t = jlandAir
				}
				put(x, y, t)
			}
		}
	}
	room(ex-6, ex+6, y0, y1)
	room(ex-16, ex-11, y1-3, y1)
	room(ex+11, ex+16, y1-3, y1)

	corridor := func(xl, xr int) {
		for x := xl - 1; x <= xr+1; x++ {
			put(x, y1+1, jlandDungeonBrick)
			put(x, y1-2, jlandDungeonBrick)
		}
		for x := xl; x <= xr; x++ {
			put(x, y1-1, jlandAir)
			put(x, y1, jlandAir)
		}
		for _, wx := range [2]int{xl - 1, xr + 1} {
			put(wx, y1-1, jlandAir)
			put(wx, y1, jlandAir)
		}
	}
	corridor(ex-9, ex-8)
	corridor(ex+8, ex+9)

	// The ladder shaft: open at the surface, lined with brick below it and
	// running down the middle of the main hall to its floor.
	for y := s; y <= y1; y++ {
		put(ex, y, jlandLadder)
	}
	for y := s + 1; y < y0-1; y++ {
		put(ex-1, y, jlandDungeonBrick)
		put(ex+1, y, jlandDungeonBrick)
	}

	// A small brick arch with a lamp marks the entrance on the surface.
	for dy := 1; dy <= 5; dy++ {
		for dx := -2; dx <= 2; dx++ {
			put(ex+dx, s-dy, jlandAir)
		}
	}
	put(ex-1, s-1, jlandDungeonBrick)
	put(ex-1, s-2, jlandDungeonBrick)
	put(ex+1, s-1, jlandDungeonBrick)
	put(ex+1, s-2, jlandDungeonBrick)
	put(ex-1, s-3, jlandDungeonBrick)
	put(ex, s-3, jlandLamp)
	put(ex+1, s-3, jlandDungeonBrick)

	// Lamps hang from the hall ceiling, torches light the side rooms and the
	// corridors, and the treasure waits at the far ends of the side rooms.
	put(ex-4, y0-1, jlandLamp)
	put(ex+4, y0-1, jlandLamp)
	put(ex-9, y1, jlandTorch)
	put(ex+9, y1, jlandTorch)
	put(ex-15, y1, jlandTorch)
	put(ex+15, y1, jlandTorch)
	put(ex-16, y1, jlandChest)
	put(ex+16, y1, jlandChest)
	put(ex-4, y1, jlandChest)
	put(ex-5, y1, jlandPillar)
	put(ex+5, y1, jlandPillar)
	// Spike traps guard the way: one in each corridor and one in each side
	// room, in front of the chest. Jump over them or mine them to disarm.
	put(ex-8, y1, jlandSpikeTrap)
	put(ex+8, y1, jlandSpikeTrap)
	put(ex-13, y1, jlandSpikeTrap)
	put(ex+13, y1, jlandSpikeTrap)
	return true
}

// placeCaveChests hides up to six chests on cave floors underground, so
// exploring the caves and frozen lakes has a reward.
func (w *jlandWorld) placeCaveChests(rng *rand.Rand) {
	placed := 0
	for attempt := 0; attempt < 240 && placed < 6; attempt++ {
		x := 2 + rng.Intn(w.W-4)
		s := w.Surface[x]
		top := s + 5
		bot := w.H - 5
		if bot <= top {
			continue
		}
		y := top + rng.Intn(bot-top)
		floor := w.Tiles[y*w.W+x]
		if floor != jlandStone && floor != jlandDirt && floor != jlandGravel {
			continue
		}
		if w.Tiles[(y-1)*w.W+x] != jlandAir || w.Tiles[(y-2)*w.W+x] != jlandAir {
			continue
		}
		near := false
		for dy := -3; dy <= 3 && !near; dy++ {
			for dx := -3; dx <= 3; dx++ {
				if w.in(x+dx, y-1+dy) && w.at(x+dx, y-1+dy) == jlandChest {
					near = true
					break
				}
			}
		}
		if near {
			continue
		}
		w.Tiles[(y-1)*w.W+x] = jlandChest
		placed++
	}
}

// placeSkyIslands puts up to two floating islands high above the hills. Each
// is a grassy shelf on a dirt and cloud base with a chest, a lamp, flowers and
// a ladder down to the ground, so a player can climb up without building.
func (w *jlandWorld) placeSkyIslands(rng *rand.Rand) {
	if w.W < 60 || w.H < 40 {
		return
	}
	var placed []int
	for attempt := 0; attempt < 180 && len(placed) < 2; attempt++ {
		width := 9 + rng.Intn(5)
		cx := 10 + rng.Intn(w.W-20)
		x0, x1 := cx-width/2, cx+width/2
		if x0 < 4 || x1 >= w.W-4 {
			continue
		}
		ok := true
		for _, px := range placed {
			if cx-px < 44 && px-cx < 44 {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		highest := w.Surface[x0]
		for x := x0; x <= x1; x++ {
			if w.Surface[x] < highest {
				highest = w.Surface[x]
			}
		}
		yBottom := highest - (9 + rng.Intn(3))
		y0 := yBottom - 2
		if y0 < 6 {
			continue
		}
		// Keep the sky box clear: trees go, but hills, water and builds stop
		// the island from being placed here.
		for y := y0 - 2; y <= yBottom+1 && ok; y++ {
			for x := x0 - 1; x <= x1+1; x++ {
				if !w.in(x, y) {
					ok = false
					break
				}
				switch w.Tiles[y*w.W+x] {
				case jlandAir, jlandTrunk, jlandLeaves, jlandFlower, jlandCloud, jlandCactus:
				default:
					ok = false
				}
			}
		}
		if !ok {
			continue
		}
		// A ladder near the middle goes from the ground through the island to
		// one cell above its top, so the player can climb up and step off.
		lx := -1
		for _, off := range [5]int{0, -1, 1, -2, 2} {
			c := cx + off
			if c <= x0+1 || c >= x1-1 || w.Surface[c] <= y0+3 {
				continue
			}
			clear := true
			for y := w.Surface[c] - 1; y >= y0+3; y-- {
				switch w.Tiles[y*w.W+c] {
				case jlandAir, jlandTrunk, jlandLeaves, jlandFlower, jlandCloud:
				default:
					clear = false
				}
				if !clear {
					break
				}
			}
			if clear {
				lx = c
				break
			}
		}
		if lx < 0 {
			continue
		}
		put := func(x, y int, t jlandTile) {
			if w.in(x, y) {
				w.Tiles[y*w.W+x] = t
			}
		}
		for y := y0 - 2; y <= yBottom+1; y++ {
			for x := x0 - 1; x <= x1+1; x++ {
				put(x, y, jlandAir)
			}
		}
		// Grassy top, dirt core and a fluffy cloud bottom.
		for x := x0; x <= x1; x++ {
			put(x, y0+1, jlandDirt)
		}
		for x := x0 + 1; x <= x1-1; x++ {
			put(x, y0, jlandGrass)
			put(x, y0+2, jlandCloud)
		}
		put(x0, y0+1, jlandCloud)
		put(x0, y0+2, jlandCloud)
		put(x1, y0+1, jlandCloud)
		put(x1, y0+2, jlandCloud)
		// The ladder opens the island at its column and reaches the ground.
		for y := y0 - 1; y < w.Surface[lx]; y++ {
			put(lx, y, jlandLadder)
		}
		// Chest, lamp and flowers on top, clear of the ladder.
		chestX := x0 + 2
		if chestX == lx {
			chestX = x1 - 2
		}
		put(chestX, y0-1, jlandChest)
		lampX := x1 - 2
		if lampX == lx || lampX == chestX {
			lampX = x0 + 3
		}
		if lampX != lx && lampX != chestX && lampX > x0 && lampX < x1 {
			put(lampX, y0-1, jlandLamp)
		}
		flowers := 0
		for _, fx := range [4]int{x0 + 3, x1 - 3, x0 + 4, x1 - 4} {
			if flowers >= 2 {
				break
			}
			if fx <= x0 || fx >= x1 || fx == lx || fx == chestX || fx == lampX {
				continue
			}
			if w.Tiles[(y0-1)*w.W+fx] == jlandAir {
				put(fx, y0-1, jlandFlower)
				flowers++
			}
		}
		placed = append(placed, cx)
	}
}

// carve hollows a disc of rock and dirt for a cave.
func (w *jlandWorld) carve(cx, cy, r float64) {
	x0, x1 := int(math.Floor(cx-r)), int(math.Ceil(cx+r))
	y0, y1 := int(math.Floor(cy-r)), int(math.Ceil(cy+r))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if !w.in(x, y) || y <= w.Surface[x]+3 || y >= w.H-2 {
				continue
			}
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			if dx*dx+dy*dy > r*r {
				continue
			}
			switch w.Tiles[y*w.W+x] {
			case jlandDirt, jlandStone, jlandSand, jlandSandstone:
				w.Tiles[y*w.W+x] = jlandAir
			}
		}
	}
}

// vein grows an ore cell into a small cluster through the rock around it.
func (w *jlandWorld) vein(rng *rand.Rand, x, y int, ore jlandTile) {
	w.Tiles[y*w.W+x] = ore
	n := rng.Intn(4)
	for i := 0; i < n; i++ {
		x += rng.Intn(3) - 1
		y += rng.Intn(3) - 1
		if w.in(x, y) && w.Tiles[y*w.W+x] == jlandStone {
			w.Tiles[y*w.W+x] = ore
		}
	}
}

// ── Player and game ──────────────────────────────────────────────────────

// jlandPlayer is the one character. Lift is a cosmetic offset that eases the
// sprite up a stair the physics climbed in one step.
type jlandPlayer struct {
	X, Y      float64
	VX, VY    float64
	OnGround  bool
	InWater   bool
	Bounced   bool
	Facing    int
	Lift      float64
	WalkPhase float64
	coyote    float64
	jumpBuf   float64
	// jumpCut is true while a jump that started with the button held may still
	// be cut short: the player has not let go yet and is still rising fast.
	jumpCut bool
}

// jlandControls is one frame of held input, already merged from the pad, the
// keyboard and the pointer. Jump is a press (an edge); JumpHeld keeps a
// swimmer rising.
type jlandControls struct {
	MoveX    float64
	Jump     bool
	JumpHeld bool
}

// jlandStats are the player's tallies. Ores counts the four ores found, in
// jlandOreNames order.
type jlandStats struct {
	Mined    int
	Placed   int
	Ores     [4]int
	Treasure int // chests opened
	Slimes   int // slimes popped
}

// Aim modes: the arc around the player (pad Up/Down), an offset from the
// player moved by the right stick, or the cell under the pointer.
const (
	jlandAimArc = iota
	jlandAimRelative
	jlandAimPointer
)

// jlandArc is the aim dial for a player facing right: above the head, the
// cell in front of the head row's top, in front of the head, in front of the
// feet (the default), in front and below, and straight down. Facing left
// mirrors the column.
var jlandArc = [...][2]int{{0, -2}, {1, -2}, {1, -1}, {1, 0}, {1, 1}, {0, 1}}

const jlandArcDefault = 3

// Building brushes: one cell, a line from two ends, or a filled rectangle
// from two corners. Line and rectangle use two Build presses.
const (
	jlandBrushSingle = iota
	jlandBrushLine
	jlandBrushRect
	jlandBrushCount
)

func jlandBrushClamp(mode int) int {
	if mode < 0 || mode >= jlandBrushCount {
		return jlandBrushSingle
	}
	return mode
}

// jlandNextBrush cycles Single -> Line -> Rectangle -> Single.
func jlandNextBrush(mode int) int {
	return (jlandBrushClamp(mode) + 1) % jlandBrushCount
}

func jlandBrushName(mode int) string {
	switch jlandBrushClamp(mode) {
	case jlandBrushLine:
		return "Line"
	case jlandBrushRect:
		return "Rectangle fill"
	}
	return "Single block"
}

func jlandBrushDetail(mode int) string {
	switch jlandBrushClamp(mode) {
	case jlandBrushLine:
		return "Line — press Build at two ends"
	case jlandBrushRect:
		return "Rectangle — press Build at two corners"
	}
	return "Single block"
}

func jlandBrushUse(mode int) string {
	switch jlandBrushClamp(mode) {
	case jlandBrushLine:
		return "press Build at two ends"
	case jlandBrushRect:
		return "press Build at two corners"
	}
	return "places one block"
}

// jlandBrushCells returns every cell a brush affects between two points.
// A line includes both ends; a rectangle fills its whole bounding box.
func jlandBrushCells(mode, x0, y0, x1, y1 int) [][2]int {
	switch jlandBrushClamp(mode) {
	case jlandBrushLine:
		return jlandLineCells(x0, y0, x1, y1)
	case jlandBrushRect:
		return jlandRectCells(x0, y0, x1, y1)
	}
	return [][2]int{{x1, y1}}
}

// jlandLineCells walks a straight line between two cells with Bresenham's
// rule, so steep and shallow lines stay connected. Both ends are included.
func jlandLineCells(x0, y0, x1, y1 int) [][2]int {
	dx := x1 - x0
	if dx < 0 {
		dx = -dx
	}
	dy := y1 - y0
	if dy < 0 {
		dy = -dy
	}
	sx, sy := 1, 1
	if x0 > x1 {
		sx = -1
	}
	if y0 > y1 {
		sy = -1
	}
	err := dx - dy
	cells := make([][2]int, 0, max(dx, dy)+1)
	for {
		cells = append(cells, [2]int{x0, y0})
		if x0 == x1 && y0 == y1 {
			return cells
		}
		e2 := 2 * err
		if e2 > -dy {
			err -= dy
			x0 += sx
		}
		if e2 < dx {
			err += dx
			y0 += sy
		}
	}
}

// jlandRectCells fills the inclusive rectangle between two cells, row by row.
func jlandRectCells(x0, y0, x1, y1 int) [][2]int {
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	cells := make([][2]int, 0, (x1-x0+1)*(y1-y0+1))
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			cells = append(cells, [2]int{x, y})
		}
	}
	return cells
}

// jlandChange is one block edit in the undo history: the cell, what it held
// before and what it held after.
type jlandChange struct {
	X, Y     int
	From, To jlandTile
}

// jlandHistoryMax is how many edits the undo and redo stacks keep.
const jlandHistoryMax = 256

// jlandGame is one world being played.
type jlandGame struct {
	World   *jlandWorld
	P       jlandPlayer
	Seed    int64
	Slot    int
	Health  int
	Hotbar  [jlandHotbarSlots]jlandTile
	Aim     int
	AimMode int
	RelX    int
	RelY    int
	PtrX    int
	PtrY    int
	Clock   float64
	Stats   jlandStats
	// Brush is the current building brush; BrushFrom/BrushSet hold the first
	// press of a line or rectangle until its second press.
	Brush      int
	BrushFromX int
	BrushFromY int
	BrushSet   bool
	undo       []jlandChange
	redo       []jlandChange
	dirty      bool
	acc        float64
}

// newJlandGame makes a fresh world from seed and stands the player on it.
func newJlandGame(seed int64) *jlandGame {
	g := &jlandGame{
		World:  jlandGenerate(seed, jlandWorldW, jlandWorldH),
		Seed:   seed,
		Hotbar: jlandHotbar,
		Aim:    jlandArcDefault,
		// A new world opens at the peak of sunrise, so the first morning is
		// warm and the whole cycle is ahead.
		Clock:  jlandDayLength * 0.94,
		Health: jlandMaxHearts,
	}
	g.P.X, g.P.Y = g.World.spawnPoint()
	g.P.Facing = 1
	g.P.OnGround = true
	g.dirty = true
	return g
}

// selected is the block the hotbar slot builds with.
func (g *jlandGame) selected() jlandTile {
	if g.Slot < 0 || g.Slot >= jlandHotbarSlots {
		g.Slot = 0
	}
	if t := g.Hotbar[g.Slot]; jlandValidBlock(t) {
		return t
	}
	return jlandHotbar[g.Slot]
}

// setHotbarBlock puts a block from the Blocks sheet into the current hotbar
// slot. Invalid blocks are refused.
func (g *jlandGame) setHotbarBlock(i int, t jlandTile) bool {
	if g == nil || i < 0 || i >= jlandHotbarSlots || !jlandValidBlock(t) {
		return false
	}
	g.Hotbar[i] = t
	g.dirty = true
	return true
}

// ── Undo history ─────────────────────────────────────────────────────────

// recordChange remembers one applied edit. A new edit drops the redo stack,
// and the oldest undo entry falls off past jlandHistoryMax.
func (g *jlandGame) recordChange(x, y int, from, to jlandTile) {
	if g == nil || from == to {
		return
	}
	g.undo = append(g.undo, jlandChange{X: x, Y: y, From: from, To: to})
	if len(g.undo) > jlandHistoryMax {
		g.undo = append([]jlandChange(nil), g.undo[len(g.undo)-jlandHistoryMax:]...)
	}
	g.redo = nil
}

// adjustHistoryStats keeps the mined, placed and ore tallies in step with an
// edit being undone (forward false) or redone (forward true).
func (g *jlandGame) adjustHistoryStats(ch jlandChange, forward bool) {
	// What the edit did: breaking put a block to air, building put a block
	// into air or water. Undo takes those counts back; redo adds them again.
	broken := ch.To == jlandAir && !jlandDef(ch.From).Replace
	placed := jlandDef(ch.From).Replace && ch.To != jlandAir && ch.To != jlandWater
	sign := 1
	if !forward {
		sign = -1
	}
	if broken {
		g.Stats.Mined = max(0, g.Stats.Mined+sign)
		if ch.From == jlandChest {
			g.Stats.Treasure = max(0, g.Stats.Treasure+sign)
		}
		if ore := jlandDef(ch.From).Ore; ore >= 1 && ore <= len(g.Stats.Ores) {
			g.Stats.Ores[ore-1] = max(0, g.Stats.Ores[ore-1]+sign)
		}
	}
	if placed {
		g.Stats.Placed = max(0, g.Stats.Placed+sign)
	}
}

// undoChange reverses the last edit. It fails when nothing is left to undo,
// or when putting a solid block back would trap the player inside it.
func (g *jlandGame) undoChange() (jlandChange, jlandResult) {
	if g == nil || len(g.undo) == 0 {
		return jlandChange{}, jlandNothing
	}
	ch := g.undo[len(g.undo)-1]
	if jlandDef(ch.From).Solid && g.overlapsPlayer(ch.X, ch.Y) {
		return ch, jlandInTheWay
	}
	g.World.set(ch.X, ch.Y, ch.From)
	g.adjustHistoryStats(ch, false)
	g.undo = g.undo[:len(g.undo)-1]
	g.redo = append(g.redo, ch)
	if len(g.redo) > jlandHistoryMax {
		g.redo = append([]jlandChange(nil), g.redo[len(g.redo)-jlandHistoryMax:]...)
	}
	g.dirty = true
	return ch, jlandOK
}

// redoChange applies the last undone edit again. It fails when nothing is left
// to redo, or when the cell holds something other than the edit's old block.
func (g *jlandGame) redoChange() (jlandChange, jlandResult) {
	if g == nil || len(g.redo) == 0 {
		return jlandChange{}, jlandNothing
	}
	ch := g.redo[len(g.redo)-1]
	if g.World.at(ch.X, ch.Y) != ch.From {
		return ch, jlandOccupied
	}
	if jlandDef(ch.To).Solid && g.overlapsPlayer(ch.X, ch.Y) {
		return ch, jlandInTheWay
	}
	g.World.set(ch.X, ch.Y, ch.To)
	g.adjustHistoryStats(ch, true)
	g.redo = g.redo[:len(g.redo)-1]
	g.undo = append(g.undo, ch)
	if len(g.undo) > jlandHistoryMax {
		g.undo = append([]jlandChange(nil), g.undo[len(g.undo)-jlandHistoryMax:]...)
	}
	g.dirty = true
	return ch, jlandOK
}

// cycleSlot steps the hotbar, wrapping at both ends.
func (g *jlandGame) cycleSlot(delta int) {
	n := len(jlandHotbar)
	g.Slot = ((g.Slot+delta)%n + n) % n
}

// stepAim moves the arc cursor and hands aiming back to the arc.
func (g *jlandGame) stepAim(delta int) {
	if g.AimMode != jlandAimArc {
		g.AimMode = jlandAimArc
		g.Aim = jlandArcDefault
	}
	g.Aim += delta
	if g.Aim < 0 {
		g.Aim = 0
	}
	if g.Aim >= len(jlandArc) {
		g.Aim = len(jlandArc) - 1
	}
}

// anchor is the cell under the middle of the player's feet row.
func (g *jlandGame) anchor() (int, int) {
	return int(math.Floor(g.P.X)), int(math.Floor(g.P.Y - jlandEps))
}

// arcTarget is the cell the aim dial points at. "In front" is the first
// column the player's body does not overlap, so a player straddling two
// columns never aims into their own body. "Straight down" in the air reaches
// down to the cell just above the ground: jumping and building there puts the
// block where the player was standing, which is how a player climbs.
func (g *jlandGame) arcTarget() (int, int) {
	cx, feet := g.anchor()
	aim := g.Aim
	if aim < 0 || aim >= len(jlandArc) {
		aim = jlandArcDefault
	}
	off := jlandArc[aim]
	tx := cx
	if off[0] != 0 {
		if g.P.Facing >= 0 {
			tx = int(math.Floor(g.P.X+jlandPlayerW/2-jlandEps)) + 1
		} else {
			tx = int(math.Floor(g.P.X-jlandPlayerW/2)) - 1
		}
	}
	ty := feet + off[1]
	if off[0] == 0 && off[1] > 0 {
		w := g.World
		for k := 0; k < 3 && jlandDef(w.at(tx, ty)).Replace && jlandDef(w.at(tx, ty+1)).Replace; k++ {
			ty++
		}
	}
	return tx, ty
}

// target is the cell a mine or build press acts on.
func (g *jlandGame) target() (int, int) {
	switch g.AimMode {
	case jlandAimRelative:
		cx, feet := g.anchor()
		return cx + g.RelX, feet + g.RelY
	case jlandAimPointer:
		return g.PtrX, g.PtrY
	}
	return g.arcTarget()
}

// nudgeRelative moves the right-stick cursor one cell, keeping it in reach.
func (g *jlandGame) nudgeRelative(dx, dy int) {
	if g.AimMode != jlandAimRelative {
		tx, ty := g.target()
		cx, feet := g.anchor()
		g.RelX, g.RelY = tx-cx, ty-feet
		g.AimMode = jlandAimRelative
	}
	nx, ny := g.RelX+dx, g.RelY+dy
	cx, feet := g.anchor()
	if g.inBuildReach(cx+nx, feet+ny) {
		g.RelX, g.RelY = nx, ny
	}
}

// pointAt aims at a cell under the pointer.
func (g *jlandGame) pointAt(tx, ty int) {
	g.AimMode = jlandAimPointer
	g.PtrX, g.PtrY = tx, ty
}

// inReach reports whether a cell's centre is within reach of the player's
// middle. The one reach rule lives in jlandInReachOf, because the host measures
// a joiner's edits with it too.
func (g *jlandGame) inReach(tx, ty int) bool {
	return jlandInReachOf(g.P.X, g.P.Y, tx, ty)
}

// inBuildReach reports whether a cell can be built into. Building reaches
// further than mining or picking, and the host checks the same rule.
func (g *jlandGame) inBuildReach(tx, ty int) bool {
	return jlandInBuildReachOf(g.P.X, g.P.Y, tx, ty)
}

// overlapsPlayer reports whether a cell intersects the player's box.
func (g *jlandGame) overlapsPlayer(tx, ty int) bool {
	left, right := g.P.X-jlandPlayerW/2, g.P.X+jlandPlayerW/2
	top, bottom := g.P.Y-jlandPlayerH, g.P.Y
	return float64(tx) < right && float64(tx+1) > left && float64(ty) < bottom && float64(ty+1) > top
}

// jlandResult is why a press did or did not change the world.
type jlandResult int

const (
	jlandOK jlandResult = iota
	jlandOutside
	jlandTooFar
	jlandOccupied
	jlandNothing
	jlandInTheWay
	jlandTooHard
)

// canPlace decides whether t may go into the cell: inside the world, within
// reach, into air or water, and (for a solid block) not into the player.
func (g *jlandGame) canPlace(tx, ty int, t jlandTile) jlandResult {
	w := g.World
	switch {
	case !w.in(tx, ty):
		return jlandOutside
	case !g.inBuildReach(tx, ty):
		return jlandTooFar
	case !jlandDef(w.at(tx, ty)).Replace:
		return jlandOccupied
	case jlandDef(t).Solid && g.overlapsPlayer(tx, ty):
		return jlandInTheWay
	}
	return jlandOK
}

// canBreak decides whether the cell may be removed.
func (g *jlandGame) canBreak(tx, ty int) jlandResult {
	w := g.World
	switch {
	case !w.in(tx, ty):
		return jlandOutside
	case !g.inReach(tx, ty):
		return jlandTooFar
	}
	def := jlandDef(w.at(tx, ty))
	switch {
	case def.Replace:
		return jlandNothing
	case !def.Breakable && !def.Loot:
		return jlandTooHard
	}
	return jlandOK
}

// placeAt builds the selected block into a cell.
func (g *jlandGame) placeAt(tx, ty int) jlandResult {
	t := g.selected()
	if r := g.canPlace(tx, ty, t); r != jlandOK {
		return r
	}
	g.World.set(tx, ty, t)
	jlandSupabaseSaveTile(g.Seed, tx, ty, t)
	g.Stats.Placed++
	trophyEvent(tkJlandPlace)
	g.dirty = true
	return jlandOK
}

// breakAt removes a cell and returns what it was. Ores are counted.
func (g *jlandGame) breakAt(tx, ty int) (jlandTile, jlandResult) {
	if r := g.canBreak(tx, ty); r != jlandOK {
		return jlandAir, r
	}
	was := g.World.at(tx, ty)
	g.World.set(tx, ty, jlandAir)
	jlandSupabaseSaveTile(g.Seed, tx, ty, jlandAir)
	g.Stats.Mined++
	trophyEvent(tkJlandBreak)
	if was == jlandChest {
		g.Stats.Treasure++
	}
	if ore := jlandDef(was).Ore; ore >= 1 && ore <= len(g.Stats.Ores) {
		g.Stats.Ores[ore-1]++
		trophyEvent(tkJlandOre)
		trophyEventDistinct(tkJlandOreKinds, jlandOreNames[ore-1])
	}
	g.dirty = true
	return was, jlandOK
}

// ── Physics ──────────────────────────────────────────────────────────────

// jlandApproach moves v toward target by at most step.
func jlandApproach(v, target, step float64) float64 {
	if v < target {
		return math.Min(v+step, target)
	}
	return math.Max(v-step, target)
}

// advance runs the world for dt seconds in fixed steps. A press of Jump is
// consumed by the first step, so a slow frame cannot jump twice.
func (g *jlandGame) advance(dt float64, c jlandControls) {
	if g == nil || g.World == nil || dt <= 0 {
		return
	}
	g.Clock += dt
	g.acc += dt
	if g.acc > 0.25 {
		g.acc = 0.25
	}
	for steps := 0; g.acc >= jlandStep && steps < 16; steps++ {
		g.stepPlayer(c, jlandStep)
		c.Jump = false
		g.acc -= jlandStep
	}
	if g.P.Lift > 0 {
		g.P.Lift = math.Max(0, g.P.Lift-dt*7)
	}
}

// standingOnSlippery reports whether a block under the player's feet is
// slippery (ice).
func (g *jlandGame) standingOnSlippery() bool {
	p := &g.P
	row := int(math.Floor(p.Y + jlandEps))
	x0 := int(math.Floor(p.X - jlandPlayerW/2))
	x1 := int(math.Floor(p.X + jlandPlayerW/2 - jlandEps))
	for x := x0; x <= x1; x++ {
		if jlandDef(g.World.at(x, row)).Slippery {
			return true
		}
	}
	return false
}

// standingOnBounce reports whether a block under the player's feet is a
// Bounce Block.
func (g *jlandGame) standingOnBounce() bool {
	p := &g.P
	row := int(math.Floor(p.Y + jlandEps))
	x0 := int(math.Floor(p.X - jlandPlayerW/2))
	x1 := int(math.Floor(p.X + jlandPlayerW/2 - jlandEps))
	for x := x0; x <= x1; x++ {
		if jlandDef(g.World.at(x, row)).Bounce {
			return true
		}
	}
	return false
}

// stepPlayer is one physics step: walk, jump, swim or climb, then move along
// each axis and stop at whatever is solid. A one-tile step is climbed without
// a jump, which is what makes rough ground walkable on a D-pad.
func (g *jlandGame) stepPlayer(c jlandControls, dt float64) {
	p := &g.P
	w := g.World
	p.InWater = w.boxTouches(p.X, p.Y, jlandWater)
	ladder := w.boxTouchesClimb(p.X, p.Y)

	speed := jlandWalkSpeed
	if p.InWater {
		speed *= 0.55
	} else if ladder {
		speed *= 0.8
	}
	accel := 70.0
	if !p.OnGround {
		accel = 40
	}
	// Ice has little grip: the player eases up to speed and slides to a stop
	// instead of stopping dead.
	if !p.InWater && p.OnGround && g.standingOnSlippery() {
		accel = 9
	}
	move := math.Max(-1, math.Min(1, c.MoveX))
	p.VX = jlandApproach(p.VX, move*speed, accel*dt)
	if move > 0.2 {
		p.Facing = 1
	} else if move < -0.2 {
		p.Facing = -1
	}

	if c.Jump {
		p.jumpBuf = 0.12
	} else if p.jumpBuf > 0 {
		p.jumpBuf = math.Max(0, p.jumpBuf-dt)
	}
	if p.OnGround {
		p.coyote = 0.1
	} else if p.coyote > 0 {
		p.coyote = math.Max(0, p.coyote-dt)
	}

	if p.InWater {
		if c.JumpHeld || p.jumpBuf > 0 {
			p.VY = -jlandSwimSpeed
			p.jumpBuf = 0
		}
		p.VY += jlandGravity * 0.3 * dt
		if p.VY > 3.5 {
			p.VY = 3.5
		}
	} else if ladder {
		// A ladder holds the player: holding jump climbs, and letting go
		// slides down slowly instead of falling.
		if c.JumpHeld || p.jumpBuf > 0 {
			p.VY = -jlandClimbSpeed
			p.jumpBuf = 0
			p.coyote = 0
			p.OnGround = false
		} else {
			p.VY = math.Min(p.VY+jlandGravity*0.25*dt, 2.2)
		}
	} else {
		if p.jumpBuf > 0 && p.coyote > 0 {
			p.VY = -jlandJumpSpeed
			p.jumpBuf = 0
			p.coyote = 0
			p.OnGround = false
			// A jump that launched with the button still held can be cut short
			// by letting go; a buffered press whose button is already up is a
			// full jump, the way the player aimed it.
			p.jumpCut = c.JumpHeld
		}
		if p.jumpCut {
			if !c.JumpHeld && p.VY < -jlandJumpCutVY {
				p.VY = -jlandJumpCutVY
			}
			if p.VY >= -jlandJumpCutVY {
				p.jumpCut = false
			}
		}
		p.VY += jlandGravity * dt
		if p.VY > jlandMaxFall {
			p.VY = jlandMaxFall
		}
	}

	if dx := p.VX * dt; dx != 0 {
		nx := p.X + dx
		switch {
		case !w.boxHits(nx, p.Y):
			p.X = nx
			p.WalkPhase += math.Abs(dx)
		case p.OnGround && g.stepUp(nx):
			p.WalkPhase += math.Abs(dx)
		case dx > 0:
			col := int(math.Floor(nx + jlandPlayerW/2 - jlandEps))
			p.X = math.Max(p.X, float64(col)-jlandPlayerW/2-1e-4)
			p.VX = 0
		default:
			col := int(math.Floor(nx - jlandPlayerW/2))
			p.X = math.Min(p.X, float64(col+1)+jlandPlayerW/2+1e-4)
			p.VX = 0
		}
	}

	dy := p.VY * dt
	ny := p.Y + dy
	switch {
	case !w.boxHits(p.X, ny):
		p.Y = ny
		p.OnGround = false
	case dy > 0:
		p.Y = math.Floor(ny - jlandEps)
		p.VY = 0
		p.OnGround = true
		p.jumpCut = false
		if g.standingOnBounce() {
			p.VY = -jlandBounceSpeed
			p.OnGround = false
			p.coyote = 0
			p.Bounced = true
		}
	default:
		row := math.Floor(ny - jlandPlayerH)
		p.Y = row + 1 + jlandPlayerH + 1e-4
		p.VY = 0
	}

	// A player can only leave the world through a bug; put them back on the
	// ground rather than let them fall forever.
	if p.Y > float64(w.H)+2 || p.Y < -float64(w.H) || math.IsNaN(p.X) || math.IsNaN(p.Y) {
		g.respawn()
	}
}

// stepUp climbs onto a one-tile step in front of a walking player, when there
// is head room for it.
func (g *jlandGame) stepUp(nx float64) bool {
	p := &g.P
	w := g.World
	ny := math.Floor(p.Y - jlandEps)
	if p.Y-ny > 1+jlandEps || w.boxHits(nx, ny) || w.boxHits(p.X, ny) {
		return false
	}
	p.X, p.Y = nx, ny
	p.Lift = 1
	return true
}

// respawn stands the player back on the world's spawn point.
func (g *jlandGame) respawn() {
	g.P = jlandPlayer{Facing: 1, OnGround: true}
	g.P.X, g.P.Y = g.World.spawnPoint()
	g.dirty = true
}

// ── Light ────────────────────────────────────────────────────────────────

// jlandSmooth is smoothstep on 0..1.
func jlandSmooth(t float64) float64 {
	t = math.Max(0, math.Min(1, t))
	return t * t * (3 - 2*t)
}

// jlandNightAt reports whether the sky is dark enough that the lamps do the
// work: past the dusk threshold. Sunrise at 0.94 has daylight 0.53, so the
// halfway mark keeps the new world's sunrise peak in day.
func jlandNightAt(clock float64) bool { return jlandDaylight(clock) < 0.5 }

// jlandShiftDayNight moves clock forward to the next night (if it is day) or
// the next morning (if it is night). Pure.
func jlandShiftDayNight(clock float64) float64 {
	day := math.Floor(clock / jlandDayLength)
	if jlandNightAt(clock) {
		// The next morning lands at the peak of sunrise, so the sun can be
		// watched coming up without waiting.
		return (day+1)*jlandDayLength + jlandDayLength*0.94
	}
	// The next night lands in the middle of sundown, so the sun can be
	// watched going down without waiting.
	night := day*jlandDayLength + jlandDayLength*0.60
	if night <= clock {
		night += jlandDayLength
	}
	return night
}

// jlandDayFraction is how far through the day's cycle the clock is, 0..1.
// Pure.
func jlandDayFraction(clock float64) float64 {
	t := math.Mod(clock, jlandDayLength) / jlandDayLength
	if t < 0 {
		t += 1
	}
	return t
}

// jlandDaylight is how bright the sky is at a point of the day: full light
// for most of it, a short dusk, a moonlit night and a dawn.
func jlandDaylight(clock float64) float64 {
	t := jlandDayFraction(clock)
	switch {
	case t < 0.53:
		return 1
	case t < 0.62:
		return 1 - 0.72*jlandSmooth((t-0.53)/0.09)
	case t < 0.90:
		return 0.28
	default:
		return 0.28 + 0.72*jlandSmooth((t-0.90)/0.10)
	}
}

// jlandSunriseAmount is how strong the sunrise glow is, 0..1. It builds
// through the dark before dawn, peaks as the sun reaches the horizon and fades
// as the morning light takes over. Pure.
func jlandSunriseAmount(clock float64) float64 {
	t := jlandDayFraction(clock)
	switch {
	case t >= 0.86 && t < 0.94:
		return jlandSmooth((t - 0.86) / 0.08)
	case t >= 0.94:
		return 1 - jlandSmooth((t-0.94)/0.06)
	}
	return 0
}

// jlandSundownAmount is how strong the sundown glow is, 0..1. It builds as
// the sun drops, peaks on the horizon and fades into night. Pure.
func jlandSundownAmount(clock float64) float64 {
	t := jlandDayFraction(clock)
	switch {
	case t >= 0.50 && t < 0.58:
		return jlandSmooth((t - 0.50) / 0.08)
	case t >= 0.58 && t < 0.66:
		return 1 - jlandSmooth((t-0.58)/0.08)
	}
	return 0
}

// jlandDayPhase names the part of the cycle the clock is in: Sunrise, Day,
// Sundown or Night. Pure.
func jlandDayPhase(clock float64) string {
	t := jlandDayFraction(clock)
	switch {
	case t >= 0.86:
		return "Sunrise"
	case t < 0.50:
		return "Day"
	case t < 0.66:
		return "Sundown"
	default:
		return "Night"
	}
}

// jlandLight is one light source near the view: a torch, or the faint glow the
// player carries so a tunnel is never pitch black around them.
type jlandLight struct {
	X, Y   float64
	Radius float64
	Power  float64
}

// lightAt is how lit a cell is, 0..1: open sky gets the daylight, which fades
// with depth below a column's first solid cell, and any light source brightens
// the cells around it.
func (g *jlandGame) lightAt(tx, ty int, daylight float64, lights []jlandLight) float64 {
	return math.Min(1, g.lightBase(tx, ty, daylight)+g.lightGlow(tx, ty, lights))
}

// lightBase is the light a cell gets from the sky and its depth, before any
// torch. It is the cheap half of lightAt.
func (g *jlandGame) lightBase(tx, ty int, daylight float64) float64 {
	sky := daylight
	if top := g.World.skyRow(tx); ty > top {
		sky = daylight * math.Max(0, 1-float64(ty-top)*0.2)
	}
	return math.Max(sky, 0.05)
}

// lightGlow is the brightest light source reaching a cell (0 when none does).
func (g *jlandGame) lightGlow(tx, ty int, lights []jlandLight) float64 {
	best := 0.0
	cx, cy := float64(tx)+0.5, float64(ty)+0.5
	for _, l := range lights {
		if l.Radius <= 0 {
			continue
		}
		dx, dy := cx-l.X, cy-l.Y
		d2 := dx*dx + dy*dy
		if d2 >= l.Radius*l.Radius {
			continue
		}
		if v := l.Power * (1 - math.Sqrt(d2)/l.Radius); v > best {
			best = v
		}
	}
	return best
}

// lightGrid fills out with the light of every cell of the rect x0..x1 by
// y0..y1, row-major, and returns it. It is the darkness pass's light map, and
// it is what makes a frame cheap when torches are around: the old pass asked
// every visible cell about every light (a square root each, ~800 times a
// frame); this one walks each light's own radius and leaves the rest to the
// sky's arithmetic, so the cost follows the torches, not cells times lights.
// The buffer is reused from frame to frame.
func (g *jlandGame) lightGrid(x0, y0, x1, y1 int, daylight float64, lights []jlandLight, out []float32) []float32 {
	cols, rows := x1-x0+1, y1-y0+1
	if g == nil || g.World == nil || cols <= 0 || rows <= 0 {
		return out[:0]
	}
	need := cols * rows
	if cap(out) < need {
		out = make([]float32, need)
	} else {
		out = out[:need]
	}
	for ty := y0; ty <= y1; ty++ {
		row := (ty - y0) * cols
		for tx := x0; tx <= x1; tx++ {
			out[row+tx-x0] = float32(g.lightBase(tx, ty, daylight))
		}
	}
	for _, l := range lights {
		r := l.Radius
		if r <= 0 || l.Power <= 0 {
			continue
		}
		r2 := r * r
		minX := max(int(math.Floor(l.X-r)), x0)
		maxX := min(int(math.Ceil(l.X+r)), x1)
		minY := max(int(math.Floor(l.Y-r)), y0)
		maxY := min(int(math.Ceil(l.Y+r)), y1)
		for ty := minY; ty <= maxY; ty++ {
			base := (ty-y0)*cols - x0
			cy := float64(ty) + 0.5
			for tx := minX; tx <= maxX; tx++ {
				dx, dy := float64(tx)+0.5-l.X, cy-l.Y
				d2 := dx*dx + dy*dy
				if d2 >= r2 {
					continue
				}
				// lightAt is the sky's light plus the brightest torch reaching
				// the cell, so a light writes base+glow and keeps the greater.
				// The base is the same for every light on a cell, so the
				// greater base+glow is the base plus the greater glow.
				lit := g.lightBase(tx, ty, daylight) + l.Power*(1-math.Sqrt(d2)/r)
				if lit > 1 {
					lit = 1
				}
				if float32(lit) > out[base+tx] {
					out[base+tx] = float32(lit)
				}
			}
		}
	}
	return out
}

// ── Weather ──────────────────────────────────────────────────────────────

// Weather kinds: clear sky, rain and snow.
const (
	jlandWeatherClear = iota
	jlandWeatherRain
	jlandWeatherSnow
)

// jlandWeatherAt is the world's weather at a point of its clock: a kind and
// a strength 0..1. Each day picks its own weather from the world's seed, and
// the strength fades in and out over the first and last minutes of the day so
// the change never snaps from dry to pouring. The same seed and clock always
// give the same weather. Pure.
func jlandWeatherAt(seed int64, clock float64) (kind int, strength float64) {
	day := int(math.Floor(clock / jlandDayLength))
	h := jlandHash(int(seed)^int(seed>>32), day, 0x5711)
	switch roll := h % 100; {
	case roll < 58:
		kind = jlandWeatherClear
	case roll < 80:
		kind = jlandWeatherRain
	default:
		kind = jlandWeatherSnow
	}
	if kind == jlandWeatherClear {
		return kind, 0
	}
	t := jlandWrap(clock, jlandDayLength) / jlandDayLength
	fade := math.Min(math.Min(t, 1-t)/0.025, 1)
	strength = (0.65 + float64((h/100)%30)/100) * fade
	return kind, strength
}

// jlandWeatherName names a weather kind for the HUD and the tests.
func jlandWeatherName(kind int) string {
	switch kind {
	case jlandWeatherRain:
		return "Rain"
	case jlandWeatherSnow:
		return "Snow"
	}
	return "Clear"
}

// ── Save format ──────────────────────────────────────────────────────────

// JukaLandState is the world as jukauser.json keeps it (the "jukaland"
// section). Tiles and Surface are byte slices, which JSON writes as base64: a
// 160x64 world is about 14 KB in the file.
type JukaLandState struct {
	Version  int     `json:"v"`
	Seed     int64   `json:"seed"`
	W        int     `json:"w"`
	H        int     `json:"h"`
	Tiles    []byte  `json:"tiles"`
	Surface  []byte  `json:"surface"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Facing   int     `json:"facing"`
	Slot     int     `json:"slot"`
	Hotbar   []byte  `json:"hotbar,omitempty"`
	Clock    float64 `json:"clock"`
	Mined    int     `json:"mined"`
	Placed   int     `json:"placed"`
	Ores     [4]int  `json:"ores"`
	Treasure int     `json:"treasure,omitempty"`
	Slimes   int     `json:"slimes,omitempty"`
	Health   int     `json:"health,omitempty"`
}

// snapshot copies the game into its save form. The copy shares nothing with
// the live world, so it can be written from another goroutine.
func (g *jlandGame) snapshot() *JukaLandState {
	if g == nil || g.World == nil {
		return nil
	}
	w := g.World
	s := &JukaLandState{
		Version:  jlandSaveVersion,
		Seed:     g.Seed,
		W:        w.W,
		H:        w.H,
		Tiles:    make([]byte, len(w.Tiles)),
		Surface:  make([]byte, len(w.Surface)),
		X:        g.P.X,
		Y:        g.P.Y,
		Facing:   g.P.Facing,
		Slot:     g.Slot,
		Clock:    math.Mod(g.Clock, jlandDayLength*1000),
		Mined:    g.Stats.Mined,
		Placed:   g.Stats.Placed,
		Ores:     g.Stats.Ores,
		Treasure: g.Stats.Treasure,
		Slimes:   g.Stats.Slimes,
		Health:   g.Health,
	}
	s.Hotbar = make([]byte, jlandHotbarSlots)
	for i := 0; i < jlandHotbarSlots; i++ {
		t := g.Hotbar[i]
		if !jlandValidBlock(t) {
			t = jlandHotbar[i]
		}
		s.Hotbar[i] = byte(t)
	}
	for i, t := range w.Tiles {
		s.Tiles[i] = byte(t)
	}
	for i, v := range w.Surface {
		if v < 0 {
			v = 0
		}
		if v > 255 {
			v = 255
		}
		s.Surface[i] = byte(v)
	}
	return s
}

// jlandFromState rebuilds a game from a save, or returns nil when the save is
// from another version or damaged — the caller then starts a new world rather
// than loading half of one.
func jlandFromState(s *JukaLandState) *jlandGame {
	if s == nil || s.Version != jlandSaveVersion || s.W < 32 || s.H < 24 || s.W > 2048 || s.H > 512 ||
		len(s.Tiles) != s.W*s.H || len(s.Surface) != s.W {
		return nil
	}
	w := &jlandWorld{W: s.W, H: s.H, Tiles: make([]jlandTile, len(s.Tiles)), Surface: make([]int, s.W)}
	for i, b := range s.Tiles {
		t := jlandTile(b)
		if t >= jlandTileCount {
			t = jlandAir
		}
		w.Tiles[i] = t
	}
	for i, b := range s.Surface {
		w.Surface[i] = int(b)
	}
	w.rebuildSky()
	g := &jlandGame{
		World:  w,
		Seed:   s.Seed,
		Slot:   s.Slot,
		Hotbar: jlandHotbar,
		Aim:    jlandArcDefault,
		Clock:  s.Clock,
		Health: s.Health,
		Stats: jlandStats{Mined: s.Mined, Placed: s.Placed, Ores: s.Ores,
			Treasure: s.Treasure, Slimes: s.Slimes},
	}
	if g.Health <= 0 || g.Health > jlandMaxHearts {
		g.Health = jlandMaxHearts
	}
	if len(s.Hotbar) == jlandHotbarSlots {
		for i, b := range s.Hotbar {
			if t := jlandTile(b); jlandValidBlock(t) {
				g.Hotbar[i] = t
			}
		}
	}
	g.selected() // clamps a slot from a longer hotbar
	g.P = jlandPlayer{X: s.X, Y: s.Y, Facing: s.Facing}
	if g.P.Facing == 0 {
		g.P.Facing = 1
	}
	bad := math.IsNaN(s.X) || math.IsNaN(s.Y) || math.IsInf(s.X, 0) || math.IsInf(s.Y, 0) ||
		s.X < 0 || s.X > float64(s.W) || s.Y < 1 || s.Y > float64(s.H)
	if bad || w.boxHits(g.P.X, g.P.Y) {
		g.respawn()
	}
	if math.IsNaN(g.Clock) || math.IsInf(g.Clock, 0) || g.Clock < 0 {
		g.Clock = 0
	}
	g.dirty = false
	return g
}
