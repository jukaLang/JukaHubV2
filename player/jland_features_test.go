package main

// jland_features_test.go covers the creative tools and world features added
// to JukaLand: the Blocks sheet and custom hotbar, undo and redo, the world
// archive, and the day's weather.

import (
	"math"
	"strings"
	"testing"
)

// TestJlandPaletteHasEveryPlaceableBlock: the Blocks sheet offers every block
// a player may break or place, once each, and none of the tiles nobody may
// place (air, water, bedrock).
func TestJlandPaletteHasEveryPlaceableBlock(t *testing.T) {
	seen := map[jlandTile]bool{}
	for _, tile := range jlandPaletteTiles {
		if seen[tile] {
			t.Fatalf("the Blocks sheet lists %s twice", jlandDef(tile).Name)
		}
		seen[tile] = true
		if !jlandValidBlock(tile) {
			t.Fatalf("the Blocks sheet offers %s, which cannot sit in a hotbar slot", jlandDef(tile).Name)
		}
	}
	for tile := jlandAir + 1; tile < jlandTileCount; tile++ {
		def := jlandDef(tile)
		if def.Breakable && !seen[tile] {
			t.Fatalf("%s is breakable and placeable but missing from the Blocks sheet", def.Name)
		}
	}
	for _, tile := range []jlandTile{jlandAir, jlandWater, jlandBedrock} {
		if seen[tile] || jlandValidBlock(tile) {
			t.Fatalf("%s was offered as a block to build with", jlandDef(tile).Name)
		}
	}
}

// TestJlandHotbarPickAndSave: a block picked from the Blocks sheet lands in the
// selected hotbar slot, survives a save and comes back, and a damaged hotbar in
// a save falls back to the default slots.
func TestJlandHotbarPickAndSave(t *testing.T) {
	g := newJlandGame(21)
	if g.selected() != jlandGrass {
		t.Fatalf("a new world builds with %s, want Grass", jlandDef(g.selected()).Name)
	}
	g.Slot = 3
	if !g.setHotbarBlock(g.Slot, jlandSnow) {
		t.Fatal("putting Snow in slot 3 was refused")
	}
	if g.selected() != jlandSnow {
		t.Fatalf("slot 3 builds with %s, want Snow", jlandDef(g.selected()).Name)
	}
	// Nothing invalid may replace a slot.
	for _, bad := range []jlandTile{jlandAir, jlandWater, jlandBedrock, jlandTileCount} {
		if g.setHotbarBlock(0, bad) {
			t.Fatalf("slot 0 accepted %d", bad)
		}
	}
	g.setHotbarBlock(1, jlandDiamond)
	g.Slot = 1

	back := jlandFromState(g.snapshot())
	if back == nil {
		t.Fatal("the saved world did not load")
	}
	if back.Hotbar[3] != jlandSnow || back.Hotbar[1] != jlandDiamond || back.selected() != jlandDiamond {
		t.Fatalf("hotbar after load = %v, want Snow in slot 3 and Diamond selected in slot 1", back.Hotbar)
	}
	// An old save has no hotbar: the default one is used.
	old := g.snapshot()
	old.Hotbar = nil
	old.Slot = 0
	if oldBack := jlandFromState(old); oldBack == nil || oldBack.Hotbar != jlandHotbar || oldBack.selected() != jlandGrass {
		t.Fatalf("an old save lost the default hotbar: %v", oldBack)
	}
	// A hotbar with junk entries keeps the default in those slots only.
	bad := g.snapshot()
	bad.Hotbar = append([]byte(nil), bad.Hotbar...)
	bad.Hotbar[0] = byte(jlandBedrock)
	bad.Hotbar[1] = 250
	bad.Slot = 0
	badBack := jlandFromState(bad)
	if badBack == nil || badBack.Hotbar[0] != jlandHotbar[0] || badBack.Hotbar[1] != jlandHotbar[1] || badBack.Hotbar[3] != jlandSnow {
		t.Fatalf("a damaged hotbar loaded as %v, want the defaults in the bad slots", badBack.Hotbar)
	}
}

// TestJlandUndoRedoBuildAndMine: building and mining can be taken back and
// done again, with the tallies and ore counts kept in step.
func TestJlandUndoRedoBuildAndMine(t *testing.T) {
	g := flatJland(31, 40)
	withJlandGame(t, g)
	heard := listenForSfx(t)

	// Build stone into an empty cell in reach.
	g.Slot = 2
	g.AimMode = jlandAimPointer
	g.PtrX, g.PtrY = 23, 39
	jlandBuild(false)
	if g.World.at(23, 39) != jlandStone || g.Stats.Placed != 1 {
		t.Fatalf("build left %s with placed=%d", jlandDef(g.World.at(23, 39)).Name, g.Stats.Placed)
	}
	if len(g.undo) != 1 || len(g.redo) != 0 {
		t.Fatalf("history after build = %d undo, %d redo", len(g.undo), len(g.redo))
	}
	if _, res := g.undoChange(); res != jlandOK {
		t.Fatalf("undoing the build = %v, want OK", res)
	}
	if g.World.at(23, 39) != jlandAir || g.Stats.Placed != 0 {
		t.Fatalf("undo left %s with placed=%d, want air and 0 placed", jlandDef(g.World.at(23, 39)).Name, g.Stats.Placed)
	}
	if len(g.undo) != 0 || len(g.redo) != 1 {
		t.Fatalf("history after undo = %d undo, %d redo", len(g.undo), len(g.redo))
	}
	if _, res := g.redoChange(); res != jlandOK {
		t.Fatalf("redoing the build = %v, want OK", res)
	}
	if g.World.at(23, 39) != jlandStone || g.Stats.Placed != 1 {
		t.Fatalf("redo left %s with placed=%d, want stone and 1 placed", jlandDef(g.World.at(23, 39)).Name, g.Stats.Placed)
	}

	// A new edit drops the redo stack.
	g.undoChange()
	if len(g.redo) != 1 {
		t.Fatalf("redo stack = %d after undo, want 1", len(g.redo))
	}
	g.PtrX, g.PtrY = 24, 39
	g.Slot = 7
	if g.selected() != jlandBrick {
		t.Fatalf("slot 7 is %s, want Brick", jlandDef(g.selected()).Name)
	}
	jlandBuild(false)
	if len(g.redo) != 0 {
		t.Fatalf("a new edit kept %d redo steps", len(g.redo))
	}

	// Mining a diamond counts it; undo puts it back and takes the counts back.
	g2 := flatJland(35, 40)
	jlandRT.game = g2
	g2.AimMode = jlandAimPointer
	g2.World.set(22, 39, jlandDiamond)
	g2.World.refreshColumn(22)
	g2.PtrX, g2.PtrY = 22, 39
	jlandMine(false)
	if g2.World.at(22, 39) != jlandAir || g2.Stats.Mined != 1 || g2.Stats.Ores[3] != 1 {
		t.Fatalf("mining a diamond left %s, mined=%d ores=%v", jlandDef(g2.World.at(22, 39)).Name, g2.Stats.Mined, g2.Stats.Ores)
	}
	if _, res := g2.undoChange(); res != jlandOK {
		t.Fatalf("undoing the mined diamond = %v, want OK", res)
	}
	if g2.World.at(22, 39) != jlandDiamond || g2.Stats.Mined != 0 || g2.Stats.Ores[3] != 0 || g2.Stats.Placed != 0 {
		t.Fatalf("undo of mining left %s, mined=%d placed=%d ores=%v", jlandDef(g2.World.at(22, 39)).Name, g2.Stats.Mined, g2.Stats.Placed, g2.Stats.Ores)
	}
	if _, res := g2.redoChange(); res != jlandOK {
		t.Fatalf("redoing the mined diamond = %v, want OK", res)
	}
	if g2.World.at(22, 39) != jlandAir || g2.Stats.Mined != 1 || g2.Stats.Ores[3] != 1 || g2.Stats.Placed != 0 {
		t.Fatalf("redo of mining left %s, mined=%d placed=%d ores=%v", jlandDef(g2.World.at(22, 39)).Name, g2.Stats.Mined, g2.Stats.Placed, g2.Stats.Ores)
	}
	if len(*heard) == 0 {
		t.Fatal("digging and building played no sound at all")
	}
}

// TestJlandUndoRefusesToTrapThePlayer: restoring a solid block where the player
// is standing is refused, so undo cannot put the player inside rock.
func TestJlandUndoRefusesToTrapThePlayer(t *testing.T) {
	g := flatJland(32, 40)
	withJlandGame(t, g)
	g.AimMode = jlandAimPointer
	// Break the floor under the player's feet, so the player falls into the hole.
	g.PtrX, g.PtrY = 20, 40
	jlandMine(false)
	if g.World.at(20, 40) != jlandAir {
		t.Fatal("the floor under the player did not break")
	}
	// Let the player drop into the hole (row 41 is the next floor).
	c := jlandControls{}
	for i := 0; i < 60; i++ {
		g.advance(jlandStep, c)
	}
	if !g.overlapsPlayer(20, 40) {
		t.Fatalf("player at %.2f,%.2f did not fall into the hole at 20,40", g.P.X, g.P.Y)
	}
	before := g.World.at(20, 40)
	if _, res := g.undoChange(); res != jlandInTheWay {
		t.Fatalf("undoing the floor under the player = %v, want jlandInTheWay", res)
	}
	if g.World.at(20, 40) != before {
		t.Fatal("a refused undo still changed the world")
	}
}

// TestJlandRedoRefusesWhenTheCellChanged: a redo only applies when the cell
// still holds what the undone edit left there.
func TestJlandRedoRefusesWhenTheCellChanged(t *testing.T) {
	g := flatJland(33, 40)
	g.Slot = 2
	g.AimMode = jlandAimPointer
	g.PtrX, g.PtrY = 23, 39
	if g.placeAt(23, 39) != jlandOK {
		t.Fatal("placeAt failed")
	}
	g.recordChange(23, 39, jlandAir, jlandStone)
	if _, res := g.undoChange(); res != jlandOK {
		t.Fatalf("undo = %v", res)
	}
	g.World.set(23, 39, jlandBrick)
	if _, res := g.redoChange(); res != jlandOccupied {
		t.Fatalf("redo over a different block = %v, want jlandOccupied", res)
	}
	if g.World.at(23, 39) != jlandBrick {
		t.Fatalf("a refused redo overwrote Brick with %s", jlandDef(g.World.at(23, 39)).Name)
	}
}

// TestJlandUndoHistoryIsBounded: the stacks stop at jlandHistoryMax and keep
// the newest edits.
func TestJlandUndoHistoryIsBounded(t *testing.T) {
	g := flatJland(34, 40)
	for i := 0; i < jlandHistoryMax+20; i++ {
		x := 22 + i%3
		g.recordChange(x, 38, jlandAir, jlandStone)
	}
	if len(g.undo) != jlandHistoryMax {
		t.Fatalf("undo stack = %d entries, want %d", len(g.undo), jlandHistoryMax)
	}
	last := g.undo[len(g.undo)-1]
	if last.X != 22+(jlandHistoryMax+19)%3 {
		t.Fatalf("the newest edit is not at the top of the stack: %+v", last)
	}
}

// TestJlandWeatherIsDeterministicAndVaried: the same seed and clock always give
// the same weather, every kind appears across worlds and days, strength stays
// in range, and the day boundaries fade to calm.
func TestJlandWeatherIsDeterministicAndVaried(t *testing.T) {
	kinds := map[int]bool{}
	for seed := int64(1); seed <= 40; seed++ {
		for day := 0; day < 12; day++ {
			mid := (float64(day) + 0.5) * jlandDayLength
			kind, strength := jlandWeatherAt(seed, mid)
			if kind != jlandWeatherClear && kind != jlandWeatherRain && kind != jlandWeatherSnow {
				t.Fatalf("seed %d day %d gave weather kind %d", seed, day, kind)
			}
			if math.IsNaN(strength) || strength < 0 || strength > 1 {
				t.Fatalf("seed %d day %d strength = %v, want 0..1", seed, day, strength)
			}
			if kind == jlandWeatherClear && strength != 0 {
				t.Fatalf("clear weather has strength %v", strength)
			}
			if k2, s2 := jlandWeatherAt(seed, mid); k2 != kind || s2 != strength {
				t.Fatalf("weather at seed %d day %d is not deterministic", seed, day)
			}
			kinds[kind] = true
			// The day boundary is calm: the weather eases in and out.
			if _, edge := jlandWeatherAt(seed, float64(day)*jlandDayLength); edge > 0.001 {
				t.Fatalf("seed %d day %d starts at strength %v, want a fade from calm", seed, day, edge)
			}
		}
	}
	for _, want := range []int{jlandWeatherClear, jlandWeatherRain, jlandWeatherSnow} {
		if !kinds[want] {
			t.Fatalf("no seed or day produced %s weather", jlandWeatherName(want))
		}
	}
	if jlandWeatherName(jlandWeatherClear) != "Clear" || jlandWeatherName(jlandWeatherRain) != "Rain" || jlandWeatherName(jlandWeatherSnow) != "Snow" {
		t.Fatal("weather names are not Clear, Rain and Snow")
	}
}

// TestJlandWorldArchiveKeepsOldWorlds: a new world archives the old one, the
// Worlds sheet lists it, switching swaps the two worlds, and the archive keeps
// at most jlandArchiveMax worlds, newest first.
func TestJlandWorldArchiveKeepsOldWorlds(t *testing.T) {
	oldCache := userConfigCache
	oldGame := jlandRT.game
	oldSheet := jlandUI.sheet
	oldRows := jlandUI.rows
	oldWrites := userConfigWritesEnabled
	userConfigWritesEnabled = false
	userConfigCache = &UserConfig{}
	t.Cleanup(func() {
		userConfigCache = oldCache
		jlandRT.game = oldGame
		jlandUI.sheet, jlandUI.rows = oldSheet, oldRows
		userConfigWritesEnabled = oldWrites
	})
	cfg := &Config{}

	// The first world has a mark in it.
	first := newJlandGame(101)
	first.World.set(30, 30, jlandBrick)
	first.Stats = jlandStats{Mined: 4, Placed: 2}
	jlandRT.game = first
	// New world keeps the old one in the archive.
	jlandNewWorld(cfg)
	if len(jlandArchiveEntries()) != 1 {
		t.Fatalf("New world left %d archived worlds, want 1", len(jlandArchiveEntries()))
	}
	second := jlandRT.game
	if second == nil || second.Seed == first.Seed {
		t.Fatal("New world did not make a fresh world")
	}
	// The Worlds sheet lists the saved world and Close.
	rows := jlandWorldsRows()
	if len(rows) != 2 || rows[0].action != jlandActWorld || rows[0].world != 0 || rows[1].action != jlandActClose {
		t.Fatalf("Worlds rows = %+v, want the saved world and Close", rows)
	}
	if !strings.Contains(rows[0].detail, "Seed 101") || !strings.Contains(rows[0].detail, "4 mined") || !strings.Contains(rows[0].detail, "2 placed") {
		t.Fatalf("saved world detail = %q, want its seed and tallies", rows[0].detail)
	}
	// Switching brings the first world back and puts the second in its place.
	if !jlandSwitchWorld(0, cfg) {
		t.Fatal("switching to the saved world was refused")
	}
	if jlandRT.game == nil || jlandRT.game.Seed != first.Seed || jlandRT.game.World.at(30, 30) != jlandBrick {
		t.Fatalf("after switching the world is seed %d with %s at 30,30, want seed 101 with Brick", jlandRT.game.Seed, jlandDef(jlandRT.game.World.at(30, 30)).Name)
	}
	if jlandRT.game.Stats.Mined != 4 || jlandRT.game.Stats.Placed != 2 {
		t.Fatalf("switching lost the world's tallies: %+v", jlandRT.game.Stats)
	}
	entries := jlandArchiveEntries()
	if len(entries) != 1 || entries[0] == nil || entries[0].Seed != second.Seed {
		t.Fatalf("archive after switching = %+v, want the world that was left behind", entries)
	}
	if got := jlandWorldSummary(jlandRT.game); !strings.Contains(got, "seed 101") || !strings.Contains(got, "4 mined") {
		t.Fatalf("current world summary = %q, want its seed and tallies", got)
	}

	// Pushing many worlds keeps the newest jlandArchiveMax.
	many := []*JukaLandState{}
	for i := 0; i < jlandArchiveMax+4; i++ {
		many = jlandArchivePush(many, &JukaLandState{Seed: int64(200 + i)})
	}
	if len(many) != jlandArchiveMax || many[0].Seed != int64(200+jlandArchiveMax+3) || many[jlandArchiveMax-1].Seed != int64(200+4) {
		t.Fatalf("archive cap kept %d worlds with first seed %d and last seed %d", len(many), many[0].Seed, many[len(many)-1].Seed)
	}
	if got := jlandArchivePush(nil, nil); len(got) != 0 {
		t.Fatal("archiving a nil world added an entry")
	}
	// A bogus index is refused without changing the world.
	if jlandSwitchWorld(99, cfg) {
		t.Fatal("switching to a missing archive index succeeded")
	}
}

// TestJlandBlockSheetPicksTheFocusedBlock: the Blocks sheet's focus moves in
// the grid, and picking puts that block in the current hotbar slot and closes
// the sheet.
func TestJlandBlockSheetPicksTheFocusedBlock(t *testing.T) {
	oldGame := jlandRT.game
	oldSheet, oldFocus, oldRows, oldCount := jlandUI.sheet, jlandUI.focus, jlandUI.rows, jlandUI.count
	oldResume := jlandUI.resumePause
	t.Cleanup(func() {
		jlandRT.game = oldGame
		jlandUI.sheet, jlandUI.focus, jlandUI.rows, jlandUI.count = oldSheet, oldFocus, oldRows, oldCount
		jlandUI.resumePause = oldResume
	})
	g := newJlandGame(41)
	g.Slot = 4
	jlandRT.game = g
	jlandUI.sheet = jlandSheetNone

	jlandOpenBlockSheet()
	if jlandUI.sheet != jlandSheetBlocks {
		t.Fatalf("open Blocks sheet = %d, want jlandSheetBlocks", jlandUI.sheet)
	}
	if jlandPaletteTiles[jlandUI.focus] != g.selected() {
		t.Fatalf("the sheet focused %s, want the selected %s", jlandDef(jlandPaletteTiles[jlandUI.focus]).Name, jlandDef(g.selected()).Name)
	}
	// Move two cells right and one row down: still inside the grid.
	jlandBlockSheetMove(2)
	jlandBlockSheetMove(jlandBlockSheetCols())
	if jlandUI.focus <= 0 || jlandUI.focus >= len(jlandPaletteTiles) {
		t.Fatalf("focus left the grid: %d", jlandUI.focus)
	}
	tile := jlandPaletteTiles[jlandUI.focus]
	jlandPickPaletteFocus()
	if g.Hotbar[4] != tile || g.selected() != tile {
		t.Fatalf("slot 4 holds %s, want the picked %s", jlandDef(g.selected()).Name, jlandDef(tile).Name)
	}
	if jlandUI.sheet != jlandSheetNone {
		t.Fatalf("picking a block left sheet %d open", jlandUI.sheet)
	}
	// The grid clamp stops at both ends.
	jlandUI.focus = 0
	jlandBlockSheetMove(-5)
	if jlandUI.focus != 0 {
		t.Fatalf("focus = %d after moving left from 0, want 0", jlandUI.focus)
	}
	jlandUI.focus = len(jlandPaletteTiles) - 1
	jlandBlockSheetMove(5)
	if jlandUI.focus != len(jlandPaletteTiles)-1 {
		t.Fatalf("focus = %d after moving past the end, want %d", jlandUI.focus, len(jlandPaletteTiles)-1)
	}
}

// TestJlandBrushGeometry checks the cells a line, a rectangle and the single
// block brush cover.
func TestJlandBrushGeometry(t *testing.T) {
	has := func(cells [][2]int, x, y int) bool {
		for _, c := range cells {
			if c[0] == x && c[1] == y {
				return true
			}
		}
		return false
	}
	line := jlandLineCells(2, 2, 6, 2)
	if len(line) != 5 || !has(line, 2, 2) || !has(line, 6, 2) {
		t.Fatalf("horizontal line = %v, want 5 cells from 2,2 to 6,2", line)
	}
	steep := jlandLineCells(3, 5, 3, 1)
	if len(steep) != 5 || !has(steep, 3, 5) || !has(steep, 3, 1) {
		t.Fatalf("steep line = %v, want 5 cells from 3,5 to 3,1", steep)
	}
	diag := jlandLineCells(1, 1, 4, 4)
	if len(diag) != 4 || !has(diag, 1, 1) || !has(diag, 4, 4) {
		t.Fatalf("diagonal line = %v, want 4 cells from 1,1 to 4,4", diag)
	}
	if back := jlandLineCells(6, 2, 2, 2); len(back) != 5 || !has(back, 2, 2) || !has(back, 6, 2) {
		t.Fatalf("reversed line = %v, want the same 5 cells", back)
	}
	rect := jlandRectCells(5, 3, 2, 1)
	if len(rect) != 12 {
		t.Fatalf("4x3 rectangle = %d cells, want 12", len(rect))
	}
	seen := map[[2]int]bool{}
	for y := 1; y <= 3; y++ {
		for x := 2; x <= 5; x++ {
			if !has(rect, x, y) {
				t.Fatalf("rectangle is missing %d,%d: %v", x, y, rect)
			}
			seen[[2]int{x, y}] = true
		}
	}
	if len(seen) != len(rect) {
		t.Fatalf("rectangle has duplicate cells: %v", rect)
	}
	if one := jlandBrushCells(jlandBrushSingle, 0, 0, 9, 7); len(one) != 1 || one[0] != [2]int{9, 7} {
		t.Fatalf("single brush = %v, want only the aimed cell", one)
	}
}

// TestJlandLineAndRectangleBrushesBuildCells builds a line and a filled
// rectangle with two presses each, ignores a held repeat between presses, and
// counts every placed block.
func TestJlandLineAndRectangleBrushesBuildCells(t *testing.T) {
	g := flatJland(51, 40)
	withJlandGame(t, g)
	heard := listenForSfx(t)
	g.Slot = 2 // stone
	g.AimMode = jlandAimPointer

	g.Brush = jlandBrushLine
	g.PtrX, g.PtrY = 22, 38
	jlandBuild(false)
	if !g.BrushSet || g.World.at(22, 38) != jlandAir || g.Stats.Placed != 0 {
		t.Fatal("the first line press did not wait for a second point")
	}
	jlandBuild(true)
	if !g.BrushSet || g.Stats.Placed != 0 {
		t.Fatal("a repeated build press completed or replaced the line's first point")
	}
	g.PtrX, g.PtrY = 26, 38
	jlandBuild(false)
	if g.BrushSet || g.Stats.Placed != 5 {
		t.Fatalf("line brush placed %d cells and left pending=%v, want 5 and false", g.Stats.Placed, g.BrushSet)
	}
	for x := 22; x <= 26; x++ {
		if g.World.at(x, 38) != jlandStone {
			t.Fatalf("line cell %d,38 = %s, want Stone", x, jlandDef(g.World.at(x, 38)).Name)
		}
	}
	if g.World.at(21, 38) != jlandAir || g.World.at(27, 38) != jlandAir || g.World.at(24, 37) != jlandAir {
		t.Fatal("the line brush placed cells outside the line")
	}

	g.Brush = jlandBrushRect
	g.PtrX, g.PtrY = 22, 35
	jlandBuild(false)
	g.PtrX, g.PtrY = 25, 37
	jlandBuild(false)
	if g.BrushSet || g.Stats.Placed != 17 {
		t.Fatalf("rectangle brush total placed %d and pending=%v, want 17 and false", g.Stats.Placed, g.BrushSet)
	}
	for y := 35; y <= 37; y++ {
		for x := 22; x <= 25; x++ {
			if g.World.at(x, y) != jlandStone {
				t.Fatalf("rectangle cell %d,%d = %s, want Stone", x, y, jlandDef(g.World.at(x, y)).Name)
			}
		}
	}
	if g.World.at(21, 36) != jlandAir || g.World.at(26, 36) != jlandAir || g.World.at(23, 34) != jlandAir {
		t.Fatal("the rectangle brush placed cells outside its corners")
	}
	if len(*heard) != 2 || (*heard)[0] != bootSfxPlace || (*heard)[1] != bootSfxPlace {
		t.Fatalf("brush builds played %v, want one place sound for each shape", *heard)
	}
}

// TestJlandBuildReachesFartherThanMining: a block beyond the old pick reach
// can be built but not mined from the same spot, and a cell beyond the build
// reach is still refused.
func TestJlandBuildReachesFartherThanMining(t *testing.T) {
	g := flatJland(52, 40)
	withJlandGame(t, g)
	g.Slot = 2
	g.AimMode = jlandAimPointer
	g.PtrX, g.PtrY = 27, 38
	if g.inReach(27, 38) {
		t.Fatal("27,38 should be beyond the mining reach")
	}
	if !g.inBuildReach(27, 38) {
		t.Fatal("27,38 should be within the larger building reach")
	}
	if g.inBuildReach(31, 38) {
		t.Fatal("31,38 should be beyond the building reach")
	}
	jlandBuild(false)
	if g.World.at(27, 38) != jlandStone || g.Stats.Placed != 1 {
		t.Fatalf("build at long reach left %s with placed=%d", jlandDef(g.World.at(27, 38)).Name, g.Stats.Placed)
	}
	jlandMine(false)
	if g.World.at(27, 38) != jlandStone || g.Stats.Mined != 0 {
		t.Fatalf("mining at long reach changed the cell to %s with mined=%d", jlandDef(g.World.at(27, 38)).Name, g.Stats.Mined)
	}
	g.PtrX, g.PtrY = 31, 38
	jlandBuild(false)
	if g.World.at(31, 38) != jlandAir || g.Stats.Placed != 1 {
		t.Fatal("a block was placed beyond the building reach")
	}
}

// TestJlandBrushCycleAndToolsRow: the brush cycles in order, clears a pending
// first point, and the Tools row names the current brush.
func TestJlandBrushCycleAndToolsRow(t *testing.T) {
	oldGame := jlandRT.game
	oldSheet := jlandUI.sheet
	t.Cleanup(func() {
		jlandRT.game = oldGame
		jlandUI.sheet = oldSheet
	})
	g := flatJland(53, 40)
	jlandRT.game = g
	if jlandNextBrush(jlandBrushSingle) != jlandBrushLine || jlandNextBrush(jlandBrushLine) != jlandBrushRect || jlandNextBrush(jlandBrushRect) != jlandBrushSingle {
		t.Fatal("the brush does not cycle Single -> Line -> Rectangle -> Single")
	}
	g.Brush = jlandBrushLine
	g.BrushSet = true
	g.BrushFromX, g.BrushFromY = 22, 38
	jlandCycleBrush()
	if g.Brush != jlandBrushRect || g.BrushSet {
		t.Fatalf("cycling the brush = %d with pending=%v, want Rectangle fill and no pending point", g.Brush, g.BrushSet)
	}
	found := false
	for _, row := range jlandToolsRows() {
		if row.label == "Build brush" {
			found = true
			if row.action != jlandActBrush || row.detail != jlandBrushDetail(jlandBrushRect) {
				t.Fatalf("Tools Build brush row = %+v, want action %v and detail %q", row, jlandActBrush, jlandBrushDetail(jlandBrushRect))
			}
		}
	}
	if !found {
		t.Fatal("Tools sheet has no Build brush row")
	}
	g.Brush = jlandBrushRect
	jlandCycleBrush()
	if g.Brush != jlandBrushSingle {
		t.Fatalf("brush after wrapping = %d, want Single block", g.Brush)
	}
}

// TestJlandAdventureGoalNamesCabinsCaveChestsAndNightSlimes: the Adventure
// goal text and its Tools sheet row tell players what to look for, while the
// hint stays a one-time toast instead of a permanent HUD element.
func TestJlandAdventureGoalNamesCabinsCaveChestsAndNightSlimes(t *testing.T) {
	goal := strings.ToLower(jlandAdventureGoal)
	for _, want := range []string{"cabins", "cave chests", "night slimes"} {
		if !strings.Contains(goal, want) {
			t.Fatalf("adventure goal %q is missing %q", jlandAdventureGoal, want)
		}
	}
	found := false
	for _, row := range jlandToolsRows() {
		if row.label == "Adventure goal" {
			found = true
			if row.detail != jlandAdventureGoal {
				t.Fatalf("Tools Adventure goal detail = %q, want %q", row.detail, jlandAdventureGoal)
			}
			if row.action != jlandActNone {
				t.Fatalf("Tools Adventure goal action = %v, want an info row", row.action)
			}
		}
	}
	if !found {
		t.Fatal("Tools sheet has no Adventure goal row")
	}
}

// TestJlandIceSlidesFurtherThanStone: ice lets the player build speed and
// glide after releasing the move key, while stone stops almost at once.
func TestJlandIceSlidesFurtherThanStone(t *testing.T) {
	slide := func(ground jlandTile) float64 {
		g := flatJland(61, 40)
		for x := 0; x < g.World.W; x++ {
			g.World.set(x, 40, ground)
		}
		g.World.rebuildSky()
		g.P = jlandPlayer{X: 20.5, Y: 40, Facing: 1, OnGround: true}
		if g.standingOnSlippery() != (ground == jlandIce) {
			t.Fatalf("standingOnSlippery on %s = %v", jlandDef(ground).Name, g.standingOnSlippery())
		}
		walk := jlandControls{MoveX: 1}
		for i := 0; i < 60; i++ {
			g.advance(jlandStep, walk)
		}
		x0 := g.P.X
		for i := 0; i < 24; i++ {
			g.advance(jlandStep, jlandControls{})
		}
		return g.P.X - x0
	}
	ice := slide(jlandIce)
	stone := slide(jlandStone)
	if ice < 1.2 {
		t.Fatalf("on ice the player slid %.2f tiles after release, want at least 1.2", ice)
	}
	if stone > 0.45 {
		t.Fatalf("on stone the player slid %.2f tiles after release, want quick stop", stone)
	}
	if ice <= stone*2 {
		t.Fatalf("ice slide %.2f is not clearly longer than stone slide %.2f", ice, stone)
	}
}

// TestJlandLadderClimbsWithHeldJump: a ladder catches the player, holding jump
// climbs it, and letting go only slides down slowly instead of free-falling.
func TestJlandLadderClimbsWithHeldJump(t *testing.T) {
	g := flatJland(62, 40)
	for y := 34; y < 40; y++ {
		g.World.set(20, y, jlandLadder)
	}
	g.World.rebuildSky()
	g.P = jlandPlayer{X: 20.5, Y: 38, Facing: 1}
	if !g.World.boxTouchesClimb(g.P.X, g.P.Y) {
		t.Fatal("the player inside a ladder column does not touch the ladder")
	}
	climb := jlandControls{JumpHeld: true}
	for i := 0; i < 24; i++ {
		g.advance(jlandStep, climb)
	}
	if climbed := 38 - g.P.Y; climbed < 1.5 {
		t.Fatalf("holding jump on a ladder climbed %.2f tiles, want at least 1.5", climbed)
	}
	g.P = jlandPlayer{X: 20.5, Y: 38, Facing: 1}
	for i := 0; i < 24; i++ {
		g.advance(jlandStep, jlandControls{})
	}
	if drop := g.P.Y - 38; drop < 0.2 || drop > 1.0 {
		t.Fatalf("letting go slid down %.2f tiles in 0.4s, want a slow ladder slide", drop)
	}
}

// TestJlandLampLightsTheNight: the lamp is a solid, breakable block with a
// larger light radius than a torch, and at night its light brightens cells near
// it and reaches the darkness light grid.
func TestJlandLampLightsTheNight(t *testing.T) {
	lamp := jlandDef(jlandLamp)
	if !lamp.Solid || !lamp.Breakable || lamp.Light <= 0 {
		t.Fatalf("lamp definition = %+v, want solid, breakable and a light radius", lamp)
	}
	if torch := jlandDef(jlandTorch); lamp.Light <= torch.Light {
		t.Fatalf("lamp light %.1f is not stronger than torch light %.1f", lamp.Light, torch.Light)
	}
	if !jlandDef(jlandIce).Slippery || !jlandDef(jlandLadder).Climb {
		t.Fatal("ice or ladder lost its special movement property")
	}
	g := flatJland(63, 40)
	g.World.set(24, 39, jlandLamp)
	g.World.rebuildSky()
	night := jlandDayLength * 0.75
	if !jlandNightAt(night) {
		t.Fatal("the test clock is not at night")
	}
	daylight := jlandDaylight(night)
	lights := []jlandLight{{X: 24.5, Y: 39.5, Radius: lamp.Light, Power: 0.95}}
	base := g.lightAt(23, 39, daylight, nil)
	lit := g.lightAt(23, 39, daylight, lights)
	if lit < 0.9 || lit <= base+0.35 {
		t.Fatalf("lamp light at night = %.2f (baseline %.2f), want a bright cell", lit, base)
	}
	grid := g.lightGrid(22, 37, 26, 41, daylight, lights, nil)
	idx := (39-37)*5 + (23 - 22)
	if len(grid) <= idx || float64(grid[idx]) < 0.9 {
		t.Fatalf("lamp light grid cell = %v, want at least 0.9", grid)
	}
}

// TestJlandPickAimedBlock: the block picker copies a reachable buildable block
// into the selected hotbar slot, and refuses loot, out-of-reach cells and air.
func TestJlandPickAimedBlock(t *testing.T) {
	g := flatJland(64, 40)
	withJlandGame(t, g)
	oldShown := jlandRT.slotShownAt
	t.Cleanup(func() { jlandRT.slotShownAt = oldShown })
	g.Slot = 1
	g.World.set(21, 39, jlandLamp)
	g.AimMode = jlandAimPointer
	g.PtrX, g.PtrY = 21, 39
	if !jlandPickAimedBlock() {
		t.Fatal("picking an adjacent lamp failed")
	}
	if g.Hotbar[1] != jlandLamp || g.selected() != jlandLamp {
		t.Fatalf("slot 1 holds %s, want the picked Lamp", jlandDef(g.selected()).Name)
	}
	g.World.set(21, 38, jlandChest)
	g.PtrX, g.PtrY = 21, 38
	if jlandPickAimedBlock() || g.Hotbar[1] != jlandLamp {
		t.Fatal("the block picker copied a chest into the hotbar")
	}
	g.World.set(30, 39, jlandLamp)
	g.PtrX, g.PtrY = 30, 39
	if jlandPickAimedBlock() || g.Hotbar[1] != jlandLamp {
		t.Fatal("the block picker copied a block beyond its reach")
	}
	g.PtrX, g.PtrY = 22, 35
	if jlandPickAimedBlock() {
		t.Fatal("the block picker copied air")
	}
}

// TestJlandPauseKeepsMultiplayerAtItsRow: the session sheet opens from row 1
// even after the new builder and world rows were added around it.
func TestJlandPauseKeepsMultiplayerAtItsRow(t *testing.T) {
	if len(jlandPauseItems) < 8 || jlandPauseItems[1] != "Multiplayer" {
		t.Fatalf("pause items = %v, want Multiplayer at row 1 and the new rows around it", jlandPauseItems)
	}
	want := map[string]bool{"Resume": false, "Multiplayer": false, "New world": false, "Worlds…": false, "Blocks…": false, "Undo last change": false, "Redo last change": false, "Leave JukaLand": false}
	for _, item := range jlandPauseItems {
		if _, ok := want[item]; ok {
			want[item] = true
		}
	}
	for item, seen := range want {
		if !seen {
			t.Fatalf("pause sheet is missing %q: %v", item, jlandPauseItems)
		}
	}
}
