package main

// jland_render.go — drawing JukaLand into any rectangle.
//
// The game is drawn into a view rectangle it is handed — the whole JukaLand
// screen under the header, or the page area of the browser's offline card — so
// nothing here assumes the full screen. The tiles are 16-pixel pixel art
// painted by code into one small atlas texture (no image files to ship), then
// scaled by whole multiples so they stay crisp. A frame is the sky with its
// day/night colours, the tiles, the player, water over the player, a darkness
// pass that turns caves and nights dark and torches into light, the aim cursor,
// break particles and the hotbar.
//
// TrimUI: every draw call reuses the package-level rects below (a pointer to a
// fresh sdl.Rect handed to cgo would escape to the heap once per tile), the
// atlas is built once per renderer, and the darkness pass merges runs of equal
// shade into one fill.

import (
	"math"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

const (
	// jlandArt is the atlas cell size in art pixels; tiles are drawn at whole
	// multiples of it.
	jlandArt            = 16
	jlandAtlasBackDirt  = int(jlandTileCount)
	jlandAtlasBackStone = int(jlandTileCount) + 1
	jlandAtlasWaterTop  = int(jlandTileCount) + 2
	jlandAtlasCells     = int(jlandTileCount) + 3
)

// jlandSlotKeys are the number keys that pick each hotbar slot.
var jlandSlotKeys = [...]string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "0"}

// ── Atlas pixels (pure Go, testable) ─────────────────────────────────────

// jlandCanvas paints one atlas cell inside the shared RGBA buffer.
type jlandCanvas struct {
	pix    []byte
	stride int
	cell   int
}

func (c *jlandCanvas) put(x, y int, col sdl.Color) {
	if x < 0 || y < 0 || x >= jlandArt || y >= jlandArt {
		return
	}
	i := y*c.stride + (c.cell*jlandArt+x)*4
	c.pix[i] = col.R
	c.pix[i+1] = col.G
	c.pix[i+2] = col.B
	c.pix[i+3] = col.A
}

// darken scales the cell's colour (not its alpha) by f.
func (c *jlandCanvas) darken(f float64) {
	for y := 0; y < jlandArt; y++ {
		for x := 0; x < jlandArt; x++ {
			i := y*c.stride + (c.cell*jlandArt+x)*4
			c.pix[i] = uint8(float64(c.pix[i]) * f)
			c.pix[i+1] = uint8(float64(c.pix[i+1]) * f)
			c.pix[i+2] = uint8(float64(c.pix[i+2]) * f)
		}
	}
}

// jlandHash is a stable per-pixel random number, so the art is the same on
// every run and every device.
func jlandHash(x, y, salt int) uint32 {
	h := uint32(x)*374761393 + uint32(y)*668265263 + uint32(salt)*2246822519
	h = (h ^ (h >> 13)) * 1274126177
	return h ^ (h >> 16)
}

func jlandRGB(r, g, b uint8) sdl.Color { return sdl.Color{R: r, G: g, B: b, A: 255} }

func jlandRGBA(r, g, b, a uint8) sdl.Color { return sdl.Color{R: r, G: g, B: b, A: a} }

// jlandShade scales a colour's channels by f, alpha untouched.
func jlandShade(col sdl.Color, f float64) sdl.Color {
	s := func(v uint8) uint8 {
		return uint8(math.Max(0, math.Min(255, float64(v)*f)))
	}
	return sdl.Color{R: s(col.R), G: s(col.G), B: s(col.B), A: col.A}
}

// jlandMix blends a toward b by t, opaque.
func jlandMix(a, b sdl.Color, t float64) sdl.Color {
	t = math.Max(0, math.Min(1, t))
	m := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
	return sdl.Color{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B), A: 255}
}

// speckle fills the cell with base and scatters dark and light flecks at the
// given rates (per mille).
func (c *jlandCanvas) speckle(base, dark, light sdl.Color, darkRate, lightRate uint32, salt int) {
	for y := 0; y < jlandArt; y++ {
		for x := 0; x < jlandArt; x++ {
			col := base
			switch h := jlandHash(x, y, salt) % 1000; {
			case h < darkRate:
				col = dark
			case h < darkRate+lightRate:
				col = light
			}
			c.put(x, y, col)
		}
	}
}

func (c *jlandCanvas) dirt(salt int) {
	c.speckle(jlandRGB(134, 90, 52), jlandRGB(108, 71, 40), jlandRGB(156, 108, 64), 180, 120, salt)
	for i := 0; i < 3; i++ {
		x, y := int(jlandHash(i, 7, salt)%15), int(jlandHash(i, 9, salt)%15)
		c.put(x, y, jlandRGB(150, 140, 128))
	}
}

func (c *jlandCanvas) stone(salt int) {
	c.speckle(jlandRGB(128, 133, 142), jlandRGB(106, 110, 119), jlandRGB(150, 155, 163), 200, 150, salt)
	crack := jlandRGB(92, 96, 104)
	for i := 0; i < 3; i++ {
		x0, y0 := int(jlandHash(i, 1, salt)%12), int(jlandHash(i, 2, salt)%14)+1
		for k := 0; k < 3; k++ {
			c.put(x0+k, y0+k/2, crack)
		}
	}
}

// ore paints stone with clusters of the ore's colour and a glint each.
func (c *jlandCanvas) ore(col, glint sdl.Color, salt int) {
	c.stone(salt)
	for i := 0; i < 4; i++ {
		x := 1 + int(jlandHash(i, 3, salt)%12)
		y := 1 + int(jlandHash(i, 5, salt)%12)
		c.put(x, y, col)
		c.put(x+1, y, col)
		c.put(x, y+1, col)
		c.put(x+1, y+1, jlandShade(col, 0.78))
		if jlandHash(i, 8, salt)%2 == 0 {
			c.put(x+2, y+1, col)
		}
		c.put(x, y, glint)
	}
}

// jlandCobbleStones are the rounded stones of a cobblestone cell: centre and
// radii in art pixels.
var jlandCobbleStones = [...][4]float64{
	{3.5, 3.5, 3.3, 3.0},
	{10.5, 3.0, 4.6, 2.8},
	{2.5, 10.5, 2.6, 4.2},
	{9.0, 9.5, 3.8, 3.4},
	{14.6, 9.0, 1.9, 3.2},
	{8.0, 14.6, 5.5, 1.7},
}

// cobble paints the rounded stones shared by cobblestone and its mossy
// cousin; the mossy one blends green into the stones and mortar.
func (c *jlandCanvas) cobble(mossy bool) {
	mortar := jlandRGB(78, 82, 90)
	if mossy {
		mortar = jlandRGB(56, 78, 54)
	}
	for y := 0; y < jlandArt; y++ {
		for x := 0; x < jlandArt; x++ {
			col := mortar
			for i, s := range jlandCobbleStones {
				dx := (float64(x) + 0.5 - s[0]) / s[2]
				dy := (float64(y) + 0.5 - s[1]) / s[3]
				if dx*dx+dy*dy > 1 {
					continue
				}
				col = jlandShade(jlandRGB(124, 129, 138), 0.88+float64(i%3)*0.08)
				if dy < -0.35 && dx < 0.2 {
					col = jlandShade(col, 1.18)
				} else if dy > 0.55 {
					col = jlandShade(col, 0.82)
				}
				if mossy && jlandHash(x, y, 107)%100 < 46 {
					col = jlandMix(col, jlandRGB(88, 154, 72), 0.62)
				}
				break
			}
			c.put(x, y, col)
		}
	}
}

// jlandPaintCell draws one atlas cell.
func jlandPaintCell(c *jlandCanvas, cell int) {
	switch cell {
	case int(jlandAir):
		// Transparent: air is never drawn.
	case int(jlandGrass):
		c.dirt(11)
		for x := 0; x < jlandArt; x++ {
			depth := 3 + int(jlandHash(x, 0, 21)%3)
			for y := 0; y < depth; y++ {
				col := jlandRGB(95, 176, 62)
				switch h := jlandHash(x, y, 22) % 100; {
				case y == 0:
					col = jlandRGB(132, 212, 92)
				case h < 18:
					col = jlandRGB(70, 140, 48)
				case h < 30:
					col = jlandRGB(118, 198, 80)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandDirt):
		c.dirt(12)
	case int(jlandStone):
		c.stone(31)
	case int(jlandCobble):
		c.cobble(false)
	case int(jlandMossy):
		c.cobble(true)
	case int(jlandSand):
		c.speckle(jlandRGB(222, 205, 140), jlandRGB(204, 186, 120), jlandRGB(236, 222, 166), 200, 150, 41)
	case int(jlandWater), jlandAtlasWaterTop:
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				col := jlandRGBA(52, 120, 212, 170)
				if jlandHash(x, y, 51)%100 < 12 {
					col = jlandRGBA(92, 156, 232, 170)
				}
				if cell == jlandAtlasWaterTop && y < 2 {
					col = jlandRGBA(112, 172, 240, 195)
					if (x+y*2)%5 < 3 {
						col = jlandRGBA(160, 206, 250, 215)
					}
				}
				c.put(x, y, col)
			}
		}
	case int(jlandTrunk):
		for y := 0; y < jlandArt; y++ {
			for x := 3; x <= 12; x++ {
				col := jlandRGB(110, 76, 46)
				switch {
				case x == 3 || x == 12:
					col = jlandRGB(70, 48, 28)
				case x%3 == 0:
					col = jlandRGB(84, 58, 34)
				case jlandHash(x, y, 61)%100 < 10:
					col = jlandRGB(134, 96, 62)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandLeaves):
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				h := jlandHash(x, y, 71) % 100
				edge := x == 0 || y == 0 || x == jlandArt-1 || y == jlandArt-1
				if h < 3 || (edge && h < 14) {
					continue
				}
				col := jlandRGB(60, 142, 60)
				if h < 30 {
					col = jlandRGB(42, 112, 46)
				} else if h < 42 {
					col = jlandRGB(94, 178, 82)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandLog):
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(118, 82, 50)
				switch {
				case y == 0 || y == jlandArt-1:
					col = jlandRGB(74, 50, 30)
				case x%4 == 1:
					col = jlandRGB(90, 62, 37)
				case jlandHash(x, y, 81)%100 < 9:
					col = jlandRGB(140, 100, 64)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandPlanks):
		for y := 0; y < jlandArt; y++ {
			board := y / 4
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(186, 142, 88)
				switch h := jlandHash(x, y, 91) % 100; {
				case y%4 == 3:
					col = jlandRGB(132, 96, 56)
				case x == (board*7+3)%jlandArt:
					col = jlandRGB(150, 110, 66)
				case h < 10:
					col = jlandRGB(202, 160, 106)
				case h < 18:
					col = jlandRGB(168, 126, 76)
				}
				c.put(x, y, col)
			}
			if y%4 == 1 {
				c.put(1, y, jlandRGB(118, 98, 80))
				c.put(jlandArt-2, y, jlandRGB(118, 98, 80))
			}
		}
	case int(jlandBrick):
		for y := 0; y < jlandArt; y++ {
			row := y / 4
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(170, 74, 58)
				switch h := jlandHash(x, y, 101) % 100; {
				case y%4 == 3 || (x+(row%2)*4)%8 == 7:
					col = jlandRGB(210, 202, 190)
				case h < 15:
					col = jlandRGB(146, 60, 48)
				case h < 25:
					col = jlandRGB(190, 92, 74)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandGlass):
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				col := jlandRGBA(210, 236, 255, 46)
				switch {
				case x == 0 || y == 0 || x == jlandArt-1 || y == jlandArt-1:
					col = jlandRGBA(226, 244, 255, 215)
				case x == 1 || y == 1:
					col = jlandRGBA(255, 255, 255, 90)
				case (x+y == 6 || x+y == 7 || x+y == 12) && x >= 3 && x <= 12:
					col = jlandRGBA(255, 255, 255, 150)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandTorch):
		for y := 7; y < jlandArt; y++ {
			c.put(7, y, jlandRGB(142, 102, 62))
			c.put(8, y, jlandRGB(112, 78, 46))
		}
		outer := jlandRGB(255, 146, 40)
		for y := 4; y <= 6; y++ {
			c.put(6, y, outer)
			c.put(9, y, outer)
		}
		c.put(7, 3, outer)
		c.put(8, 3, outer)
		c.put(7, 2, jlandRGBA(255, 120, 30, 200))
		c.put(7, 4, jlandRGB(255, 206, 82))
		c.put(8, 4, jlandRGB(255, 206, 82))
		for y := 5; y <= 6; y++ {
			c.put(7, y, jlandRGB(255, 246, 204))
			c.put(8, y, jlandRGB(255, 236, 170))
		}
	case int(jlandCoal):
		c.ore(jlandRGB(36, 36, 40), jlandRGB(84, 84, 92), 111)
	case int(jlandIron):
		c.ore(jlandRGB(214, 168, 136), jlandRGB(244, 214, 192), 121)
	case int(jlandGold):
		c.ore(jlandRGB(248, 206, 54), jlandRGB(255, 244, 170), 131)
	case int(jlandDiamond):
		c.ore(jlandRGB(86, 226, 228), jlandRGB(236, 255, 255), 141)
	case int(jlandSnow):
		c.dirt(13)
		for x := 0; x < jlandArt; x++ {
			depth := 3 + int(jlandHash(x, 0, 151)%3)
			for y := 0; y < depth; y++ {
				col := jlandRGB(242, 247, 255)
				if jlandHash(x, y, 152)%100 < 25 {
					col = jlandRGB(216, 228, 242)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandSandstone):
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(214, 190, 128)
				switch h := jlandHash(x, y, 201) % 100; {
				case y%5 == 0:
					col = jlandRGB(180, 154, 98)
				case y%5 == 1:
					col = jlandRGB(230, 208, 148)
				case h < 12:
					col = jlandRGB(198, 172, 112)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandGravel):
		c.speckle(jlandRGB(118, 114, 108), jlandRGB(84, 80, 76), jlandRGB(162, 156, 148), 320, 180, 211)
		for i := 0; i < 7; i++ {
			x := int(jlandHash(i, 21, 212) % 14)
			y := int(jlandHash(i, 22, 212) % 14)
			col := jlandRGB(144, 136, 124)
			if i%2 == 0 {
				col = jlandRGB(96, 92, 88)
			}
			c.put(x, y, col)
			c.put(x+1, y, jlandShade(col, 1.15))
			c.put(x, y+1, jlandShade(col, 0.82))
		}
	case int(jlandIce):
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(166, 214, 240)
				switch h := jlandHash(x, y, 221) % 100; {
				case x == 0 || y == 0 || x == jlandArt-1 || y == jlandArt-1:
					col = jlandRGB(128, 184, 224)
				case x+y == 5 || x+y == 6 || x+y == 16 || x+y == 17:
					col = jlandRGB(226, 244, 255)
				case h < 10:
					col = jlandRGB(196, 232, 250)
				case h > 94:
					col = jlandRGB(232, 248, 255)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandLamp):
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				dx, dy := float64(x)+0.5-8, float64(y)+0.5-8
				d := math.Sqrt(dx*dx + dy*dy)
				col := jlandRGB(255, 214, 110)
				switch {
				case x == 0 || y == 0 || x == jlandArt-1 || y == jlandArt-1:
					col = jlandRGB(92, 74, 52)
				case x == 1 || y == 1 || x == jlandArt-2 || y == jlandArt-2:
					col = jlandRGB(154, 118, 66)
				case x == 7 || x == 8 || y == 7 || y == 8:
					col = jlandRGB(196, 140, 58)
				case d < 2.6:
					col = jlandRGB(255, 250, 220)
				case d < 4.2:
					col = jlandRGB(255, 232, 152)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandBookshelf):
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(120, 84, 50)
				switch {
				case x == 0 || x == jlandArt-1:
					col = jlandRGB(84, 56, 32)
				case y == 0 || y == 7 || y == 8 || y == jlandArt-1:
					col = jlandRGB(156, 112, 66)
				default:
					row := 0
					if y > 8 {
						row = 1
					}
					cols := [6]sdl.Color{
						jlandRGB(176, 58, 52), jlandRGB(58, 112, 168), jlandRGB(214, 168, 62),
						jlandRGB(78, 142, 84), jlandRGB(142, 84, 158), jlandRGB(198, 110, 62),
					}
					col = cols[((x+row*3)/2+row*2)%len(cols)]
					if (x+row*3)%2 == 1 {
						col = jlandShade(col, 0.8)
					}
					if y == 2 || y == 11 {
						col = jlandShade(col, 1.25)
					}
				}
				c.put(x, y, col)
			}
		}
	case int(jlandLadder):
		wood := jlandRGB(158, 116, 70)
		edge := jlandRGB(104, 74, 42)
		for y := 0; y < jlandArt; y++ {
			for _, x := range [4]int{2, 3, 12, 13} {
				col := wood
				if x == 2 || x == 12 {
					col = edge
				}
				c.put(x, y, col)
			}
			if y%4 == 1 || y%4 == 2 {
				for x := 4; x <= 11; x++ {
					c.put(x, y, jlandShade(wood, 0.92))
				}
			}
		}
		for y := 0; y < jlandArt; y += 4 {
			c.put(3, y, jlandRGB(96, 96, 104))
			c.put(12, y, jlandRGB(96, 96, 104))
		}
	case int(jlandChest):
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(150, 100, 54)
				switch {
				case x == 0 || x == jlandArt-1 || y == 0 || y == jlandArt-1:
					col = jlandRGB(74, 48, 28)
				case (x == 7 || x == 8) && y >= 4 && y <= 10:
					col = jlandRGB(236, 198, 84)
				case x == 7 && y >= 6 && y <= 8:
					col = jlandRGB(96, 62, 32)
				case y == 5 || y == 6:
					col = jlandRGB(202, 160, 60)
				case y == 9:
					col = jlandRGB(110, 70, 38)
				case jlandHash(x, y, 241)%100 < 12:
					col = jlandRGB(172, 120, 68)
				case jlandHash(x, y, 242)%100 < 10:
					col = jlandRGB(126, 82, 44)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandFlower):
		stem := jlandRGB(62, 140, 58)
		leaf := jlandRGB(86, 172, 76)
		for y := 8; y < jlandArt; y++ {
			c.put(7, y, stem)
			c.put(8, y, jlandShade(stem, 0.8))
		}
		c.put(5, 11, leaf)
		c.put(6, 10, leaf)
		c.put(9, 12, leaf)
		c.put(10, 11, leaf)
		petal := jlandRGB(232, 86, 96)
		petal2 := jlandRGB(250, 148, 152)
		for _, p := range [][2]int{{7, 3}, {8, 3}, {6, 4}, {9, 4}, {6, 5}, {9, 5}, {7, 6}, {8, 6}, {5, 5}, {10, 5}, {7, 4}, {8, 4}} {
			c.put(p[0], p[1], petal)
		}
		c.put(7, 4, jlandRGB(252, 220, 96))
		c.put(8, 4, jlandRGB(252, 220, 96))
		c.put(6, 5, petal2)
		c.put(9, 5, petal2)
	case int(jlandCactus):
		body := jlandRGB(76, 158, 84)
		dark := jlandRGB(48, 118, 62)
		spine := jlandRGB(224, 232, 180)
		for y := 0; y < jlandArt; y++ {
			for x := 4; x <= 11; x++ {
				col := body
				switch {
				case x == 4 || x == 11:
					col = dark
				case x == 7 || x == 8:
					col = jlandShade(body, 0.86)
				case jlandHash(x, y, 251)%100 < 14:
					col = jlandShade(body, 1.16)
				}
				c.put(x, y, col)
			}
			if y%4 == 1 {
				c.put(3, y, spine)
				c.put(12, y, spine)
			}
			if y%4 == 3 {
				c.put(5, y, spine)
				c.put(10, y, spine)
			}
		}
	case int(jlandStoneBrick):
		for y := 0; y < jlandArt; y++ {
			row := y / 4
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(148, 152, 160)
				switch h := jlandHash(x, y, 261) % 100; {
				case y%4 == 3 || (x+(row%2)*4)%8 == 7:
					col = jlandRGB(96, 100, 108)
				case y%4 == 0:
					col = jlandRGB(174, 178, 186)
				case h < 14:
					col = jlandRGB(132, 136, 144)
				case h < 24:
					col = jlandRGB(166, 170, 178)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandDungeonBrick):
		for y := 0; y < jlandArt; y++ {
			row := y / 4
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(72, 86, 104)
				switch h := jlandHash(x, y, 271) % 100; {
				case y%4 == 3 || (x+(row%2)*4)%8 == 7:
					col = jlandRGB(38, 46, 58)
				case y%4 == 0:
					col = jlandRGB(96, 112, 132)
				case h < 12:
					col = jlandRGB(60, 110, 96)
				case h < 24:
					col = jlandRGB(88, 102, 120)
				case h > 94:
					col = jlandRGB(120, 140, 156)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandPillar):
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(178, 170, 156)
				switch h := jlandHash(x, y, 281) % 100; {
				case y == 0 || y == 1 || y == jlandArt-2 || y == jlandArt-1:
					col = jlandRGB(206, 198, 182)
				case x == 0 || x == jlandArt-1:
					col = jlandRGB(104, 98, 88)
				case x%4 == 2:
					col = jlandRGB(140, 134, 122)
				case x%4 == 0:
					col = jlandRGB(198, 190, 174)
				case h < 8:
					col = jlandRGB(160, 152, 138)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandDoor):
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(150, 108, 64)
				switch {
				case x <= 1 || x >= jlandArt-2 || y <= 1 || y >= jlandArt-2:
					col = jlandRGB(92, 62, 36)
				case (x == 11 || x == 10) && y == 8:
					col = jlandRGB(236, 198, 84)
				case x == 4 || x == 11:
					col = jlandRGB(122, 86, 50)
				case y == 7 || y == 8:
					col = jlandRGB(168, 126, 78)
				case x >= 6 && x <= 9 && y >= 5 && y <= 10:
					col = jlandRGB(122, 86, 50)
				case jlandHash(x, y, 286)%100 < 10:
					col = jlandRGB(166, 122, 76)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandFence):
		wood := jlandRGB(176, 132, 82)
		edge := jlandRGB(112, 80, 48)
		for y := 0; y < jlandArt; y++ {
			for _, x := range [4]int{2, 3, 12, 13} {
				col := wood
				if x == 2 || x == 12 {
					col = edge
				}
				if y == 1 || y == 2 {
					col = jlandRGB(204, 160, 104)
				}
				c.put(x, y, col)
			}
			if y == 5 || y == 6 || y == 10 || y == 11 {
				for x := 0; x < jlandArt; x++ {
					col := wood
					if y == 6 || y == 11 {
						col = edge
					}
					c.put(x, y, col)
				}
			}
		}
	case int(jlandCarpet):
		for y := 11; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(172, 54, 62)
				switch {
				case y == 11:
					col = jlandRGB(230, 186, 84)
				case y == 12:
					col = jlandRGB(204, 76, 82)
				case y == 14 && x%2 == 0:
					col = jlandRGB(230, 186, 84)
				case y == jlandArt-1:
					col = jlandRGB(118, 34, 42)
				case jlandHash(x, y, 291)%100 < 14:
					col = jlandRGB(146, 42, 50)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandCrate):
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(166, 122, 72)
				switch {
				case x == 0 || y == 0 || x == jlandArt-1 || y == jlandArt-1:
					col = jlandRGB(94, 64, 36)
				case x == 1 || y == 1 || x == jlandArt-2 || y == jlandArt-2:
					col = jlandRGB(198, 154, 98)
				case x == y || x+y == jlandArt-1:
					col = jlandRGB(130, 92, 54)
				case x%5 == 2:
					col = jlandRGB(148, 106, 62)
				case y%5 == 3:
					col = jlandRGB(180, 136, 84)
				case jlandHash(x, y, 301)%100 < 10:
					col = jlandRGB(154, 112, 66)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandTNT):
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(190, 52, 46)
				switch {
				case x == 0 || x == jlandArt-1 || y == jlandArt-1:
					col = jlandRGB(74, 32, 30)
				case y == 0:
					col = jlandRGB(230, 92, 76)
				case x == 4 || x == 8 || x == 12:
					col = jlandRGB(128, 34, 34)
				case jlandHash(x, y, 311)%100 < 12:
					col = jlandRGB(210, 66, 56)
				}
				c.put(x, y, col)
			}
		}
		for y := 5; y <= 10; y++ {
			for x := 1; x <= 14; x++ {
				c.put(x, y, jlandRGB(238, 230, 214))
			}
		}
		ink := jlandRGB(48, 34, 34)
		for x := 2; x <= 4; x++ {
			c.put(x, 6, ink)
		}
		for y := 6; y <= 9; y++ {
			c.put(3, y, ink)
			c.put(6, y, ink)
			c.put(9, y, ink)
			c.put(12, y, ink)
		}
		c.put(7, 7, ink)
		c.put(8, 8, ink)
		for x := 11; x <= 13; x++ {
			c.put(x, 6, ink)
		}
		c.put(8, 4, jlandRGB(96, 84, 72))
		c.put(9, 3, jlandRGB(120, 104, 86))
		c.put(10, 2, jlandRGB(150, 120, 80))
		c.put(11, 1, jlandRGB(255, 196, 70))
		c.put(12, 1, jlandRGB(255, 140, 40))
		c.put(11, 2, jlandRGB(255, 220, 100))
	case int(jlandBounce):
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(66, 194, 128)
				switch {
				case x == 0 || y == 0 || x == jlandArt-1 || y == jlandArt-1:
					col = jlandRGB(28, 92, 74)
				case y == 1 || y == 2:
					col = jlandRGB(150, 240, 184)
				case y == 13 || y == 14:
					col = jlandRGB(40, 138, 96)
				case (x == 3 || x == 12) && y >= 5 && y <= 10:
					col = jlandRGB(238, 224, 112)
				case jlandHash(x, y, 321)%100 < 12:
					col = jlandRGB(96, 220, 152)
				}
				c.put(x, y, col)
			}
		}
		// A pale arrow in the middle shows which way the pad throws you.
		arrow := jlandRGB(240, 255, 244)
		for y := 4; y <= 10; y++ {
			c.put(7, y, arrow)
			c.put(8, y, arrow)
		}
		for _, p := range [][2]int{{5, 6}, {6, 5}, {9, 5}, {10, 6}, {4, 7}, {11, 7}} {
			c.put(p[0], p[1], arrow)
		}
	case int(jlandCloud):
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				fx, fy := float64(x)+0.5, float64(y)+0.5
				puff := func(cx, cy, r float64) bool {
					dx, dy := fx-cx, fy-cy
					return dx*dx+dy*dy <= r*r
				}
				if !puff(5.5, 9.0, 4.0) && !puff(10.5, 9.0, 4.0) && !puff(8.0, 7.5, 4.4) && !puff(8.0, 10.5, 4.4) {
					continue
				}
				col := jlandRGBA(255, 255, 255, 230)
				switch {
				case y >= 12:
					col = jlandRGBA(204, 220, 240, 220)
				case y <= 4 || (x >= 6 && x <= 9 && y <= 6):
					col = jlandRGBA(255, 255, 255, 246)
				case jlandHash(x, y, 331)%100 < 10:
					col = jlandRGBA(226, 238, 250, 220)
				}
				c.put(x, y, col)
			}
		}
	case int(jlandSpikeTrap):
		// A dark recessed plate with three bright steel spikes.
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				col := jlandRGB(30, 34, 46)
				switch {
				case x == 0 || x == jlandArt-1 || y == 0:
					col = jlandRGB(22, 25, 34)
				case y >= 12:
					col = jlandRGB(54, 58, 70)
					if y == 12 {
						col = jlandRGB(92, 98, 116)
					}
					if y == jlandArt-1 {
						col = jlandRGB(34, 36, 46)
					}
					if jlandHash(x, y, 341)%100 < 14 {
						col = jlandRGB(44, 48, 58)
					}
				case jlandHash(x, y, 342)%100 < 10:
					col = jlandRGB(38, 42, 56)
				}
				c.put(x, y, col)
			}
		}
		steel := jlandRGB(168, 178, 194)
		darkSteel := jlandRGB(96, 106, 124)
		tip := jlandRGB(236, 244, 252)
		for _, cx := range [3]int{3, 8, 13} {
			for i := 0; i <= 10; i++ {
				y := 12 - i
				half := i / 3
				for x := cx - half; x <= cx+half; x++ {
					col := steel
					if x == cx-half {
						col = darkSteel
					}
					if i >= 9 {
						col = tip
					}
					c.put(x, y, col)
				}
			}
		}
	case int(jlandBedrock):
		c.speckle(jlandRGB(66, 66, 74), jlandRGB(40, 40, 46), jlandRGB(96, 96, 106), 350, 150, 161)
	case jlandAtlasBackDirt:
		c.dirt(14)
		c.darken(0.42)
	case jlandAtlasBackStone:
		c.stone(32)
		c.darken(0.42)
	}
}

// jlandAtlasCache is the painted atlas and the average colour of every cell,
// built once (both are pure functions of the code).
var jlandAtlasCache struct {
	pix    []byte
	colors [jlandAtlasCells]sdl.Color
}

// jlandAtlasPixels returns the atlas as RGBA bytes, row-major, one 16x16 cell
// per tile side by side.
func jlandAtlasPixels() []byte {
	if jlandAtlasCache.pix != nil {
		return jlandAtlasCache.pix
	}
	stride := jlandAtlasCells * jlandArt * 4
	pix := make([]byte, stride*jlandArt)
	for cell := 0; cell < jlandAtlasCells; cell++ {
		jlandPaintCell(&jlandCanvas{pix: pix, stride: stride, cell: cell}, cell)
		var sr, sg, sb, n int
		for y := 0; y < jlandArt; y++ {
			for x := 0; x < jlandArt; x++ {
				i := y*stride + (cell*jlandArt+x)*4
				if pix[i+3] < 100 {
					continue
				}
				sr, sg, sb, n = sr+int(pix[i]), sg+int(pix[i+1]), sb+int(pix[i+2]), n+1
			}
		}
		if n > 0 {
			jlandAtlasCache.colors[cell] = jlandRGB(uint8(sr/n), uint8(sg/n), uint8(sb/n))
		}
	}
	jlandAtlasCache.pix = pix
	return pix
}

// jlandTileColor is a tile's average colour (break particles, and the hotbar
// when no atlas texture could be made).
func jlandTileColor(t jlandTile) sdl.Color {
	jlandAtlasPixels()
	if int(t) < len(jlandAtlasCache.colors) {
		return jlandAtlasCache.colors[t]
	}
	return jlandRGB(128, 128, 128)
}

// ── Atlas texture ────────────────────────────────────────────────────────

// jlandAtlas is the texture, owned by the renderer it was made for. A new
// renderer gets a new texture; the old one went with its renderer.
var jlandAtlas struct {
	renderer *sdl.Renderer
	tex      *sdl.Texture
	failed   bool
}

func jlandAtlasFor(r *sdl.Renderer) *sdl.Texture {
	if r == nil {
		return nil
	}
	if jlandAtlas.renderer == r && (jlandAtlas.tex != nil || jlandAtlas.failed) {
		return jlandAtlas.tex
	}
	jlandAtlas.renderer = r
	jlandAtlas.tex = nil
	jlandAtlas.failed = true
	pix := jlandAtlasPixels()
	w := int32(jlandAtlasCells * jlandArt)
	tex, err := r.CreateTexture(sdl.PIXELFORMAT_ABGR8888, sdl.TEXTUREACCESS_STATIC, w, jlandArt)
	if err != nil {
		return nil
	}
	if err := tex.Update(nil, unsafe.Pointer(&pix[0]), int(w)*4); err != nil {
		tex.Destroy()
		return nil
	}
	_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
	jlandAtlas.tex = tex
	jlandAtlas.failed = false
	return tex
}

// ── Draw primitives ──────────────────────────────────────────────────────

var (
	jlandSrcRect  sdl.Rect
	jlandDstRect  sdl.Rect
	jlandFillRect sdl.Rect
)

func jlandCopyCell(r *sdl.Renderer, atlas *sdl.Texture, cell int, x, y, size int32) {
	jlandSrcRect = sdl.Rect{X: int32(cell * jlandArt), Y: 0, W: jlandArt, H: jlandArt}
	jlandDstRect = sdl.Rect{X: x, Y: y, W: size, H: size}
	_ = r.Copy(atlas, &jlandSrcRect, &jlandDstRect)
}

func jlandFill(r *sdl.Renderer, x, y, w, h int32, c sdl.Color) {
	if w <= 0 || h <= 0 || c.A == 0 {
		return
	}
	_ = r.SetDrawColor(c.R, c.G, c.B, c.A)
	jlandFillRect = sdl.Rect{X: x, Y: y, W: w, H: h}
	_ = r.FillRect(&jlandFillRect)
}

// jlandFloorDiv is integer division rounding toward negative infinity.
func jlandFloorDiv(a, b int32) int32 {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

// jlandWrap is x modulo m, always in [0, m).
func jlandWrap(x, m float64) float64 {
	v := math.Mod(x, m)
	if v < 0 {
		v += m
	}
	return v
}

// jlandTileSize is the on-screen tile size for a view: whole multiples of the
// 16-pixel art so the pixels stay square.
func jlandTileSize(view sdl.Rect) int32 {
	switch {
	case view.H >= 900:
		return 48
	case view.H >= 300:
		return 32
	}
	return 16
}

// jlandViewport maps world cells onto the screen for one frame.
type jlandViewport struct {
	view  sdl.Rect
	tile  int32
	camPX int32
	camPY int32
}

func (v jlandViewport) cellX(tx int32) int32 { return v.view.X + tx*v.tile - v.camPX }
func (v jlandViewport) cellY(ty int32) int32 { return v.view.Y + ty*v.tile - v.camPY }

// worldX / worldY turn a world coordinate (in tiles) into a screen pixel.
func (v jlandViewport) worldX(x float64) int32 {
	return v.view.X + int32(math.Round(x*float64(v.tile))) - v.camPX
}

func (v jlandViewport) worldY(y float64) int32 {
	return v.view.Y + int32(math.Round(y*float64(v.tile))) - v.camPY
}

// jlandViewportFor is the viewport of the session's camera on view.
func jlandViewportFor(view sdl.Rect) jlandViewport {
	t := jlandRT.tile
	if t <= 0 {
		t = jlandTileSize(view)
	}
	return jlandViewport{
		view:  view,
		tile:  t,
		camPX: int32(math.Floor(jlandRT.camX * float64(t))),
		camPY: int32(math.Floor(jlandRT.camY * float64(t))),
	}
}

// ── Frame ────────────────────────────────────────────────────────────────

// jlandViewUnderground reports whether every column of the view starts below
// the ground it was made with: the sky, clouds and weather are then hidden
// behind tiles and cave back walls, so the frame can skip them.
func jlandViewUnderground(w *jlandWorld, tx0, tx1, ty0 int32) bool {
	if w == nil {
		return false
	}
	for tx := tx0; tx <= tx1; tx++ {
		if int(ty0) <= w.surfaceRow(int(tx)) {
			return false
		}
	}
	return true
}

// jlandDraw paints the session into view. hudBottom is the y the hotbar sits
// on (the standalone screen keeps it above its footer band).
func jlandDraw(r *sdl.Renderer, config *Config, view sdl.Rect, hudBottom int32) {
	jlandGuardMain("JukaLand draw", func() { jlandDrawMain(r, config, view, hudBottom) })
}

func jlandDrawMain(r *sdl.Renderer, config *Config, view sdl.Rect, hudBottom int32) {
	g := jlandRT.game
	if r == nil || g == nil || g.World == nil || view.W <= 0 || view.H <= 0 {
		return
	}
	w := g.World
	vp := jlandViewportFor(view)
	T := vp.tile
	atlas := jlandAtlasFor(r)
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	hadClip := r.IsClipEnabled()
	prevClip := r.GetClipRect()
	clip := view
	_ = r.SetClipRect(&clip)

	daylight := jlandDaylight(g.Clock)
	tx0, ty0 := jlandFloorDiv(vp.camPX, T), jlandFloorDiv(vp.camPY, T)
	tx1, ty1 := jlandFloorDiv(vp.camPX+view.W, T), jlandFloorDiv(vp.camPY+view.H, T)
	tx0, ty0 = max(tx0, 0), max(ty0, 0)
	tx1, ty1 = min(tx1, int32(w.W-1)), min(ty1, int32(w.H-1))
	// Completely underground, the sky is never seen: skip the gradient, stars,
	// clouds, far hills and weather. Keep it when there is no atlas to cover
	// the view.
	underground := atlas != nil && jlandViewUnderground(w, tx0, tx1, ty0)
	if !underground {
		jlandDrawSky(r, view, daylight, g.Clock, jlandRT.camX)
		// Weather darkens the sky under its rain or snow, before the ground is
		// painted over it.
		if _, wx := jlandWeatherAt(g.Seed, g.Clock); wx > 0 {
			jlandFill(r, view.X, view.Y, view.W, view.H, jlandRGBA(24, 30, 52, uint8(76*wx)))
		}
	}

	waterSeen := false
	if atlas != nil {
		for ty := ty0; ty <= ty1; ty++ {
			// The row slice is read directly: every index is already clamped
			// to the world, so the per-cell bounds checks go away.
			row := w.Tiles[int(ty)*w.W:]
			for tx := tx0; tx <= tx1; tx++ {
				t := row[tx]
				switch t {
				case jlandAir, jlandWater:
					if t == jlandWater {
						waterSeen = true
					}
					if surface := int32(w.surfaceRow(int(tx))); ty > surface {
						back := jlandAtlasBackDirt
						if ty > surface+4 {
							back = jlandAtlasBackStone
						}
						jlandCopyCell(r, atlas, back, vp.cellX(tx), vp.cellY(ty), T)
					}
				default:
					jlandCopyCell(r, atlas, int(t), vp.cellX(tx), vp.cellY(ty), T)
				}
			}
		}
	}

	jlandDrawMobs(r, g, vp)
	jlandDrawPlayer(r, g, vp)
	jlandDrawRemotePlayers(r, g, vp)

	// Water goes over the player, so wading reads as being in the lake. The
	// second pass over every visible cell only runs when a lake is in sight:
	// most of a walk is over dry ground, and this pass costs a cell read and
	// a possible copy for every tile on screen.
	if atlas != nil && waterSeen {
		for ty := ty0; ty <= ty1; ty++ {
			row := w.Tiles[int(ty)*w.W:]
			// The tile above decides the water top; row 0's above is open air.
			var above []jlandTile
			if ty > 0 {
				above = w.Tiles[int(ty-1)*w.W:]
			}
			for tx := tx0; tx <= tx1; tx++ {
				if row[tx] != jlandWater {
					continue
				}
				cell := int(jlandWater)
				if above == nil || above[tx] != jlandWater {
					cell = jlandAtlasWaterTop
				}
				jlandCopyCell(r, atlas, cell, vp.cellX(tx), vp.cellY(ty), T)
			}
		}
	}

	jlandDrawDarkness(r, g, vp, daylight, tx0, ty0, tx1, ty1)
	if !underground {
		jlandDrawWeather(r, view, g)
		jlandDrawAmbient(r, view, g)
	}
	jlandDrawCursor(r, g, atlas, vp)
	jlandDrawParticles(r, vp)
	jlandDrawChatBubbles(r, config, g, vp)

	if hadClip {
		_ = r.SetClipRect(&prevClip)
	} else {
		_ = r.SetClipRect(nil)
	}
	jlandDrawHUD(r, config, g, atlas, view, hudBottom)
}

// jlandDrawOverlays paints what floats over the world and its HUD: the
// always-on chat feed and, while one is up, the session or chat sheet. It is
// the caller's to make after its own chrome (the status bar and footer band
// on the JukaLand screen, the browser's pill in its page), never inside
// jlandDraw: the footer band is drawn over the world on that screen, and a
// feed or sheet painted before it ended up under the band — the sheet's
// hint row on a short panel, the feed whenever the band's height moved —
// which read as chat that never appears. The pause sheet has always been
// drawn after the footer for the same reason (jukaland.go).
func jlandDrawOverlays(r *sdl.Renderer, config *Config, view sdl.Rect, hudBottom int32) {
	jlandGuardMain("JukaLand overlays", func() {
		jlandDrawChatFeed(r, config, view, hudBottom)
		if jlandSheetOpen() {
			jlandDrawSheet(r, config, view)
		}
	})
}

// jlandRemoteShirts are the colours friends' characters wear. One is picked
// from the member ID, so the same player keeps the same colour for the whole
// session.
var jlandRemoteShirts = [...]sdl.Color{
	{R: 226, G: 104, B: 152, A: 255},
	{R: 232, G: 178, B: 64, A: 255},
	{R: 122, G: 196, B: 96, A: 255},
	{R: 96, G: 172, B: 232, A: 255},
	{R: 168, G: 132, B: 232, A: 255},
	{R: 232, G: 132, B: 92, A: 255},
}

// jlandRemoteShirt picks a friend's colour from their member ID, so the same
// player keeps the same colour for the whole session whatever slot they hold.
func jlandRemoteShirt(id string) sdl.Color {
	h := uint32(2166136261)
	for i := 0; i < len(id); i++ {
		h ^= uint32(id[i])
		h *= 16777619
	}
	return jlandRemoteShirts[h%uint32(len(jlandRemoteShirts))]
}

// jlandDrawRemotePlayers draws everyone else in the session: a body in their
// own colour, mirrored the way they face, with their name above it. Their
// feet are where they told the host they were standing.
func jlandDrawRemotePlayers(r *sdl.Renderer, g *jlandGame, vp jlandViewport) {
	players := jlandNet.otherPlayers()
	if r == nil || len(players) == 0 || vp.tile <= 0 {
		return
	}
	unit := float64(vp.tile) / jlandArt
	skin := jlandRGB(240, 196, 160)
	hair := jlandRGB(88, 56, 32)
	pants := jlandRGB(52, 64, 98)
	shoe := jlandRGB(36, 36, 44)
	for _, p := range players {
		shirt := jlandRemoteShirt(p.ID)
		dx, dy := jlandNet.smoothXY(p)
		left := vp.worldX(dx) - int32(math.Round(5.5*unit))
		top := vp.worldY(dy) - int32(math.Round(27*unit))
		px := func(ax, ay, aw, ah float64, c sdl.Color) {
			x := ax
			if p.Facing < 0 {
				x = 11 - ax - aw
			}
			jlandFill(r, left+int32(math.Round(x*unit)), top+int32(math.Round(ay*unit)),
				int32(math.Ceil(aw*unit)), int32(math.Ceil(ah*unit)), c)
		}
		px(2, 17, 3, 9, pants)
		px(6, 17, 3, 9, pants)
		px(2, 25, 3, 2, shoe)
		px(6, 25, 3, 2, shoe)
		px(2, 8, 7, 9, shirt)
		px(2, 16, 7, 1, jlandRGB(40, 44, 56))
		px(2, 1, 7, 7, skin)
		px(2, 0, 7, 2, hair)
		px(2, 2, 2, 4, hair)
		px(7, 4, 1, 2, jlandRGB(30, 30, 40))

		if font, _ := getCachedFont(appConfig, "small"); font != nil && p.Name != "" {
			tw, th := measureText(font, p.Name)
			chip := sdl.Rect{
				X: left + int32(math.Round(5.5*unit)) - tw/2 - 5,
				Y: top - th - 8,
				W: tw + 10, H: th + 4,
			}
			fillRoundedRect(r, chip.X, chip.Y, chip.W, chip.H, chip.H/2, WithAlpha(ColorBackground, 170))
			renderText(r, appConfig, font, p.Name, WithAlpha(glassAccent(), 235), chip.X+5, chip.Y+2)
		}
	}
}

// jlandBubblePlacement is where one speech bubble sits in the view.
type jlandBubblePlacement struct {
	X, Y, W, H int32
	TailX      int32
	Tail       bool
}

// jlandBubbleOverlapsChip reports whether the bubble rect comes within 4 pixels
// of the speaker's name chip.
func jlandBubbleOverlapsChip(x, y, w, h int32, chip sdl.Rect) bool {
	return x < chip.X+chip.W+4 && x+w > chip.X-4 && y < chip.Y+chip.H && y+h > chip.Y
}

// jlandPlaceChatBubble chooses where a speech bubble sits for one speaker. It
// prefers centred above the speaker's name chip. Near the top of the view it
// stays inside the view and, if that would cover the name chip, slides beside
// the chip instead.
func jlandPlaceChatBubble(view sdl.Rect, cx, top int32, chip sdl.Rect, hasChip bool, bw, bh int32) jlandBubblePlacement {
	left := view.X + 4
	right := view.X + view.W - 4
	topLim := view.Y + 4
	if right-left < bw {
		bw = max(0, right-left)
	}
	bx := cx - bw/2
	if bx+bw > right {
		bx = right - bw
	}
	if bx < left {
		bx = left
	}
	tipY := top - 8
	if hasChip {
		tipY = chip.Y - 2
	}
	by := tipY - 6 - bh
	if by < topLim {
		by = topLim
		if hasChip && jlandBubbleOverlapsChip(bx, by, bw, bh, chip) {
			ideal := cx - bw/2
			lx := chip.X - 6 - bw
			rx := chip.X + chip.W + 6
			lOK := lx >= left
			rOK := rx+bw <= right
			switch {
			case lOK && rOK:
				if absI32(lx-ideal) <= absI32(rx-ideal) {
					bx = lx
				} else {
					bx = rx
				}
			case lOK:
				bx = lx
			case rOK:
				bx = rx
			}
		}
	}
	p := jlandBubblePlacement{X: bx, Y: by, W: bw, H: bh}
	p.Tail = by+bh+6 <= tipY
	if bw >= 24 {
		p.TailX = cx
		if p.TailX < bx+12 {
			p.TailX = bx + 12
		}
		if p.TailX > bx+bw-12 {
			p.TailX = bx + bw - 12
		}
	} else {
		p.TailX = bx + bw/2
	}
	return p
}

// jlandDrawChatBubbles draws a short speech bubble above each speaker's
// character for a few seconds after they talk. Local lines sit above this
// player and friends' lines above their own bodies; the bubble stays inside
// the view, clear of the name chip, and fades out at the end.
func jlandDrawChatBubbles(r *sdl.Renderer, config *Config, g *jlandGame, vp jlandViewport) {
	if r == nil || g == nil || vp.tile <= 0 || (!jlandNet.active() && !jlandCloudSharedActive()) || len(jlandNet.bubbles) == 0 {
		return
	}
	now := time.Now()
	keep := jlandNet.bubbles[:0]
	for _, b := range jlandNet.bubbles {
		if b.Until.After(now) {
			keep = append(keep, b)
		}
	}
	jlandNet.bubbles = keep
	if len(jlandNet.bubbles) == 0 {
		return
	}
	if config == nil {
		config = appConfig
	}
	font, _ := getCachedFont(config, "small")
	if font == nil {
		return
	}
	type speaker struct {
		member, name, rawName string
		cx, top               int32
	}
	unit := float64(vp.tile) / jlandArt
	speakers := make([]speaker, 0, len(jlandNet.players)+1)
	localName := strings.TrimSpace(jlandNet.name)
	if localName == "" {
		if jlandCloudSharedActive() {
			localName = jlandPresenceName(config)
		} else {
			localName = chatDisplayName()
		}
	}
	speakers = append(speakers, speaker{
		member:  jlandNet.memberID,
		name:    jlandBubbleName(localName),
		rawName: localName,
		cx:      vp.worldX(g.P.X),
		top:     vp.worldY(g.P.Y+g.P.Lift) - int32(math.Round(27*unit)),
	})
	for _, p := range jlandNet.otherPlayers() {
		dx, dy := jlandNet.smoothXY(p)
		speakers = append(speakers, speaker{
			member:  p.ID,
			name:    jlandBubbleName(p.Name),
			rawName: p.Name,
			cx:      vp.worldX(dx),
			top:     vp.worldY(dy) - int32(math.Round(27*unit)),
		})
	}
	used := make([]bool, len(jlandNet.bubbles))
	maxW := int32(math.Max(96, math.Min(200, float64(vp.tile)*6)))
	for _, sp := range speakers {
		best := -1
		for i, b := range jlandNet.bubbles {
			if used[i] || !jlandBubbleSameSpeaker(b.Member, b.Name, sp.member, sp.name) {
				continue
			}
			if best < 0 || b.Until.After(jlandNet.bubbles[best].Until) {
				best = i
			}
		}
		if best < 0 {
			continue
		}
		used[best] = true
		b := jlandNet.bubbles[best]
		alpha := 255
		if rem := b.Until.Sub(now); rem < jlandBubbleFade {
			alpha = int(255 * rem / jlandBubbleFade)
			if alpha < 0 {
				alpha = 0
			}
		}
		if alpha <= 0 {
			continue
		}
		lines := wrapLoadingText(font, b.Text, maxW, 3)
		if len(lines) == 0 {
			continue
		}
		_, th := measureText(font, lines[0])
		if th <= 0 {
			th = 12
		}
		textW := int32(0)
		for _, ln := range lines {
			if w, _ := measureText(font, ln); w > textW {
				textW = w
			}
		}
		bw := textW + 16
		bh := int32(len(lines))*th + int32(len(lines)-1)*2 + 12
		chip := sdl.Rect{}
		hasChip := strings.TrimSpace(sp.rawName) != ""
		if hasChip {
			nw, nh := measureText(font, sp.rawName)
			chip = sdl.Rect{X: sp.cx - nw/2 - 5, Y: sp.top - nh - 8, W: nw + 10, H: nh + 4}
		}
		pl := jlandPlaceChatBubble(vp.view, sp.cx, sp.top, chip, hasChip, bw, bh)
		bx, by := pl.X, pl.Y
		bg := WithAlpha(ColorBackground, uint8(220*alpha/255))
		edge := WithAlpha(glassEdge(), uint8(235*alpha/255))
		ink := WithAlpha(ColorTextPrimary(), uint8(alpha))
		fillRoundedRect(r, bx, by, bw, bh, 8, bg)
		strokeRoundedRect(r, bx, by, bw, bh, 8, 1, edge)
		if pl.Tail {
			for i := int32(0); i < 3; i++ {
				w := 8 - 2*i
				jlandFill(r, pl.TailX-w/2, by+bh+i*2, w, 2, bg)
			}
		}
		for i, ln := range lines {
			w, _ := measureText(font, ln)
			renderText(r, config, font, ln, ink, bx+(bw-w)/2, by+6+int32(i)*(th+2))
		}
	}
}

// jlandSkyColors is the sky's top and horizon colour for the light of day,
// with the horizon warming through dusk and dawn.
func jlandSkyColors(daylight float64) (sdl.Color, sdl.Color) {
	t := (daylight - 0.28) / 0.72
	top := jlandMix(jlandRGB(10, 16, 40), jlandRGB(66, 148, 228), t)
	bottom := jlandMix(jlandRGB(28, 42, 82), jlandRGB(178, 222, 250), t)
	if twilight := 1 - math.Abs(2*t-1); twilight > 0 {
		bottom = jlandMix(bottom, jlandRGB(250, 158, 96), twilight*0.55)
	}
	return top, bottom
}

// jlandSkyColorsAt is jlandSkyColors with the clock's sunrise and sundown
// washes: peach and gold at sunrise, orange and violet at sundown.
func jlandSkyColorsAt(daylight, clock float64) (sdl.Color, sdl.Color) {
	top, bottom := jlandSkyColors(daylight)
	if rise := jlandSunriseAmount(clock); rise > 0 {
		top = jlandMix(top, jlandRGB(96, 84, 168), rise*0.60)
		bottom = jlandMix(bottom, jlandRGB(255, 190, 118), rise*0.92)
	}
	if set := jlandSundownAmount(clock); set > 0 {
		top = jlandMix(top, jlandRGB(72, 40, 116), set*0.68)
		bottom = jlandMix(bottom, jlandRGB(255, 112, 68), set*0.95)
	}
	return top, bottom
}

// jlandDrawSky paints the gradient, the stars at night, the sun or the moon,
// a few drifting clouds and the far hills.
func jlandDrawSky(r *sdl.Renderer, view sdl.Rect, daylight, clock, camX float64) {
	top, bottom := jlandSkyColorsAt(daylight, clock)
	rise := jlandSunriseAmount(clock)
	set := jlandSundownAmount(clock)
	twilightGlow := math.Max(rise, set)
	const bands = 14
	for i := int32(0); i < bands; i++ {
		y0 := view.Y + view.H*i/bands
		y1 := view.Y + view.H*(i+1)/bands
		jlandFill(r, view.X, y0, view.W, y1-y0, jlandMix(top, bottom, float64(i)/float64(bands-1)))
	}
	day := (daylight - 0.28) / 0.72
	if night := 1 - day; night > 0.05 {
		for i := 0; i < 48; i++ {
			sx := int32(jlandWrap(float64(jlandHash(i, 1, 7)%4096)-camX*2, float64(view.W)))
			sy := int32(jlandHash(i, 2, 7) % uint32(max(1, view.H*3/5)))
			a := uint8(math.Min(255, night*float64(120+jlandHash(i, 3, 7)%120)))
			jlandFill(r, view.X+sx, view.Y+sy, 2, 2, jlandRGBA(255, 255, 255, a))
		}
	}

	// A warm band on the horizon while the sun rises or goes down.
	if twilightGlow > 0.01 {
		warm := jlandRGB(255, 176, 112)
		if set > rise {
			warm = jlandRGB(255, 108, 72)
		}
		for band := 0; band < 3; band++ {
			y := view.Y + int32(float64(view.H)*(0.42+0.13*float64(band)))
			h := view.Y + view.H - y
			a := uint8(float64(34+30*band) * twilightGlow)
			jlandFill(r, view.X, y, view.W, h, jlandRGBA(warm.R, warm.G, warm.B, a))
		}
	}

	// The sun rises at the start of sunrise and sets at the end of sundown; the
	// moon crosses the rest of the night, on the same arc.
	phase := jlandWrap(clock, jlandDayLength) / jlandDayLength
	sunSpan := ((phase + 0.14) - math.Floor(phase+0.14))
	progress := 0.0
	isSun := sunSpan <= 0.80
	if isSun {
		progress = sunSpan / 0.80
	} else {
		progress = (sunSpan - 0.80) / 0.20
	}
	radius := max(10, view.H/18)
	cx := view.X + int32(float64(view.W)*(0.08+0.84*progress))
	cy := view.Y + int32(float64(view.H)*0.55) - int32(math.Sin(progress*math.Pi)*float64(view.H)*0.42)
	if isSun {
		// Low on the horizon the sun is bigger and orange; high up it is pale
		// yellow and smaller.
		low := 1 - math.Sin(progress*math.Pi)
		sunCol := jlandMix(jlandRGB(255, 236, 160), jlandRGB(255, 146, 86), math.Min(1, low*1.3)*0.9)
		sunR := radius + int32(float64(radius)*0.25*low)
		glowCol := jlandMix(jlandRGB(255, 214, 120), jlandRGB(255, 124, 80), math.Max(rise, set))
		glowA := uint8(90 + 70*twilightGlow)
		homeGlowBlob(r, sdl.Rect{X: cx - sunR*4, Y: cy - sunR*4, W: sunR * 8, H: sunR * 8}, glowCol, glowA)
		fillCircle(r, cx, cy, sunR, sunCol)
	} else {
		homeGlowBlob(r, sdl.Rect{X: cx - radius*3, Y: cy - radius*3, W: radius * 6, H: radius * 6}, jlandRGB(170, 190, 255), 60)
		fillCircle(r, cx, cy, radius, jlandRGB(228, 234, 246))
		fillCircle(r, cx+radius/3, cy-radius/4, radius*3/4, jlandMix(top, bottom, 0.3))
	}

	if day > 0.05 {
		cloud := jlandRGB(255, 255, 255)
		switch {
		case rise > set:
			cloud = jlandMix(cloud, jlandRGB(255, 206, 180), rise*0.8)
		case set > 0:
			cloud = jlandMix(cloud, jlandRGB(255, 166, 130), set*0.85)
		}
		ink := jlandRGBA(cloud.R, cloud.G, cloud.B, uint8(205*math.Min(1, day)))
		span := float64(view.W + 360)
		for i := 0; i < 5; i++ {
			speed := 6 + float64(jlandHash(i, 4, 9)%8)
			base := float64(jlandHash(i, 5, 9) % 4096)
			x := view.X + int32(jlandWrap(base+clock*speed-camX*3, span)) - 180
			y := view.Y + 8 + int32(jlandHash(i, 6, 9)%uint32(max(1, view.H/3)))
			cw := int32(90 + jlandHash(i, 7, 9)%70)
			fillRoundedRect(r, x, y+cw/8, cw, cw/4, cw/8, ink)
			fillRoundedRect(r, x+cw/5, y, cw/2, cw/4, cw/8, ink)
		}
	}

	// Far hills: a soft silhouette between the sky and the ground.
	hill := jlandMix(bottom, jlandRGB(40, 92, 70), 0.45*day+0.25)
	if twilightGlow > 0 {
		warm := jlandRGB(255, 168, 112)
		if set > rise {
			warm = jlandRGB(255, 112, 78)
		}
		hill = jlandMix(hill, warm, 0.30*twilightGlow)
	}
	for x := int32(0); x < view.W; x += 8 {
		wx := float64(x) + camX*12
		h := 0.36 + 0.12*math.Sin(wx*0.0062) + 0.07*math.Sin(wx*0.017+1.3)
		ridge := view.Y + int32(float64(view.H)*(1-h))
		jlandFill(r, view.X+x, ridge, 8, view.Y+view.H-ridge, hill)
	}
}

// jlandDrawPlayer draws the character in art pixels (11x27), mirrored when
// facing left, with a walk cycle and a swinging arm.
func jlandDrawPlayer(r *sdl.Renderer, g *jlandGame, vp jlandViewport) {
	p := g.P
	unit := float64(vp.tile) / jlandArt
	left := vp.worldX(p.X) - int32(math.Round(5.5*unit))
	top := vp.worldY(p.Y+p.Lift) - int32(math.Round(27*unit))
	px := func(ax, ay, aw, ah float64, c sdl.Color) {
		x := ax
		if p.Facing < 0 {
			x = 11 - ax - aw
		}
		jlandFill(r, left+int32(math.Round(x*unit)), top+int32(math.Round(ay*unit)),
			int32(math.Ceil(aw*unit)), int32(math.Ceil(ah*unit)), c)
	}
	skin := jlandRGB(240, 196, 160)
	hair := jlandRGB(88, 56, 32)
	shirt := jlandRGB(48, 164, 216)
	pants := jlandRGB(52, 64, 98)
	shoe := jlandRGB(36, 36, 44)

	stride := 0.0
	if p.OnGround && math.Abs(p.VX) > 0.3 {
		stride = math.Sin(p.WalkPhase * 3.2)
	} else if !p.OnGround {
		stride = 0.8
	}
	legA, legB := math.Round(stride*1.4), math.Round(-stride*1.4)

	px(2, 17, 3, 9, pants)
	px(6, 17, 3, 9, pants)
	px(2+legA, 25, 3, 2, shoe)
	px(6+legB, 25, 3, 2, shoe)
	px(2, 8, 7, 9, shirt)
	px(4, 8, 3, 1, jlandShade(shirt, 1.2))
	px(2, 16, 7, 1, jlandRGB(40, 44, 56))
	px(2, 1, 7, 7, skin)
	px(2, 0, 7, 2, hair)
	px(2, 2, 2, 4, hair)
	px(7, 4, 1, 2, jlandRGB(30, 30, 40))
	swing := math.Round(stride * 1.5)
	px(5+swing, 9, 2, 5, jlandShade(shirt, 0.82))
	px(5+swing, 14, 2, 2, skin)

	name := ""
	if jlandNet.active() && strings.TrimSpace(jlandNet.name) != "" {
		name = jlandNet.name
	} else {
		name = chatDisplayName()
	}
	if font, _ := getCachedFont(appConfig, "small"); font != nil && strings.TrimSpace(name) != "" {
		tw, th := measureText(font, name)
		chip := sdl.Rect{
			X: left + int32(math.Round(5.5*unit)) - tw/2 - 5,
			Y: top - th - 8,
			W: tw + 10, H: th + 4,
		}
		fillRoundedRect(r, chip.X, chip.Y, chip.W, chip.H, chip.H/2, WithAlpha(ColorBackground, 170))
		renderText(r, appConfig, font, name, WithAlpha(glassAccent(), 235), chip.X+5, chip.Y+2)
	}
}

// jlandDrawWeather paints the day's rain or snow over the world: slanted
// rain streaks, or slow drifting flakes. It is all drawn from the seed, the
// clock and the cell hashes, so the same moment always looks the same, and
// nothing here changes the world or the save.
func jlandDrawWeather(r *sdl.Renderer, view sdl.Rect, g *jlandGame) {
	if g == nil || view.W <= 0 || view.H <= 0 {
		return
	}
	kind, strength := jlandWeatherAt(g.Seed, g.Clock)
	if kind == jlandWeatherClear || strength <= 0 {
		return
	}
	t := g.Clock
	camX := jlandRT.camX
	switch kind {
	case jlandWeatherRain:
		n := 40 + int(60*strength)
		alpha := uint8(80 + 90*strength)
		for i := 0; i < n; i++ {
			h := jlandHash(i, 11, 0x7a1)
			spread := float64(view.W) + 160
			x := float64(view.X) + jlandWrap(float64(h%4096)+t*float64(520+int(h%180))-camX*float64(view.W)*0.9, spread) - 80
			speed := 620 + float64((h/7)%260)
			y := float64(view.Y) + jlandWrap(float64((h/13)%4096)+t*speed, float64(view.H)+60) - 30
			length := int32(9 + h%10)
			jlandFill(r, int32(x), int32(y), 2, length, jlandRGBA(176, 208, 244, alpha))
		}
	case jlandWeatherSnow:
		n := 30 + int(50*strength)
		alpha := uint8(150 + 80*strength)
		for i := 0; i < n; i++ {
			h := jlandHash(i, 17, 0x5e2)
			spread := float64(view.W) + 80
			drift := math.Sin(t*float64(1+h%3)+float64(i)) * 14
			x := float64(view.X) + jlandWrap(float64(h%4096)+t*float64(26+int(h%22))+drift-camX*float64(view.W)*0.9, spread) - 40
			speed := 58 + float64((h/5)%60)
			y := float64(view.Y) + jlandWrap(float64((h/11)%4096)+t*speed, float64(view.H)+30)
			size := int32(2 + h%2)
			jlandFill(r, int32(x), int32(y), size, size, jlandRGBA(244, 248, 255, alpha))
		}
	}
}

// jlandDrawAmbient paints small non-interactive touches over the open air:
// wind-blown leaves and a few butterflies on clear days, and blinking
// fireflies low over the land on clear nights. Positions come from the clock,
// camera and hashes only, so they never touch the world, the save or the
// session, and they hold no per-frame state.
func jlandDrawAmbient(r *sdl.Renderer, view sdl.Rect, g *jlandGame) {
	if r == nil || g == nil || view.W <= 0 || view.H <= 0 {
		return
	}
	day := jlandDaylight(g.Clock)
	kind, strength := jlandWeatherAt(g.Seed, g.Clock)
	clear := 1.0
	if kind != jlandWeatherClear {
		clear = 1 - 0.75*strength
	}
	dayAmt := (day - 0.35) / 0.45
	if dayAmt < 0 {
		dayAmt = 0
	} else if dayAmt > 1 {
		dayAmt = 1
	}
	dayAmt *= clear
	nightAmt := (0.62 - day) / 0.35
	if nightAmt < 0 {
		nightAmt = 0
	} else if nightAmt > 1 {
		nightAmt = 1
	}
	nightAmt *= math.Max(0.35, clear)
	t := g.Clock
	camX := jlandRT.camX
	span := float64(view.W) + 80
	if dayAmt > 0.02 {
		// Leaves drift across the view with the wind, with a slow sway.
		for i := 0; i < 8; i++ {
			h := jlandHash(i, 21, 0x1eaf)
			speed := 18 + float64(h%22)
			x := float64(view.X) + jlandWrap(t*speed+float64(h%97)*7-camX*float64(view.W)*0.6, span) - 40
			y := float64(view.Y) + float64((h/17)%1000)/1000*float64(view.H)*0.8 + math.Sin(t*0.9+float64(i))*12
			size := int32(3 + (h/7)%3)
			col := jlandRGBA(118, 160, 86, uint8(dayAmt*float64(120+(h%60))))
			if i%4 == 3 {
				col = jlandRGBA(214, 170, 84, uint8(dayAmt*float64(120+(h%50))))
			}
			jlandFill(r, int32(x), int32(y), size, max(int32(1), size/2+1), col)
		}
		// Butterflies wander and flap on clearer days.
		if clear > 0.5 {
			alpha := uint8(dayAmt * 210)
			s := max(int32(2), int32(math.Round(float64(jlandRT.tile)/10)))
			for i := 0; i < 3; i++ {
				h := jlandHash(i, 31, 0xb17)
				fx := float64(view.X) + jlandWrap(float64(h%4096)+t*float64(9+int(h%7))-camX*float64(view.W)*0.5, span) - 40
				fy := float64(view.Y) + float64(view.H)*(0.28+0.35*float64((h/11)%100)/100) + math.Sin(t*1.6+float64(i)*1.7)*18
				col := jlandRGBA(250, 228, 150, alpha)
				if i == 1 {
					col = jlandRGBA(176, 216, 250, alpha)
				}
				jlandFill(r, int32(fx), int32(fy), s, s, col)
				if math.Sin(t*16+float64(i)*2) > 0 {
					jlandFill(r, int32(fx)-s, int32(fy)-s/2, s, s, col)
					jlandFill(r, int32(fx)+s, int32(fy)-s/2, s, s, col)
				}
			}
		}
	}
	if nightAmt > 0.02 {
		// Fireflies blink and drift low over the land at night.
		size := max(int32(2), int32(math.Round(float64(jlandRT.tile)/12)))
		for i := 0; i < 12; i++ {
			h := jlandHash(i, 41, 0xf1f1)
			fx := float64(view.X) + jlandWrap(float64(h%4096)+t*float64(5+int(h%9))-camX*float64(view.W)*0.4, span) - 40
			fy := float64(view.Y) + float64(view.H)*(0.35+0.55*float64((h/13)%100)/100) + math.Sin(t*1.1+float64(i)*0.8)*14
			blink := 0.5 + 0.5*math.Sin(t*(1.6+float64(h%5)*0.25)+float64(i))
			if blink < 0.15 {
				continue
			}
			a := uint8(nightAmt * blink * 235)
			jlandFill(r, int32(fx)-1, int32(fy)-1, size+2, size+2, jlandRGBA(190, 240, 110, uint8(float64(a)*0.28)))
			jlandFill(r, int32(fx), int32(fy), size, size, jlandRGBA(242, 250, 150, a))
		}
	}
}

// jlandDrawDarkness shades caves, deep ground and night. Open sky is left to
// the sky's own colours; torches, lamps and the player's glow push the dark
// back.
func jlandDrawDarkness(r *sdl.Renderer, g *jlandGame, vp jlandViewport, daylight float64, tx0, ty0, tx1, ty1 int32) {
	rt := &jlandRT
	w := g.World
	T := vp.tile
	// Lights are gathered straight off the world's rows: the window is
	// clamped first, so no per-cell bounds checks run on the way.
	rt.lights = rt.lights[:0]
	sx0, sx1 := max(tx0-8, 0), min(tx1+8, int32(w.W-1))
	for ty := ty0 - 8; ty <= ty1+8; ty++ {
		if ty < 0 || ty >= int32(w.H) {
			continue // open sky above and bedrock below hold no lights
		}
		row := w.Tiles[int(ty)*w.W:]
		for tx := sx0; tx <= sx1; tx++ {
			if def := jlandDef(row[tx]); def.Light > 0 && len(rt.lights) < 96 {
				rt.lights = append(rt.lights, jlandLight{X: float64(tx) + 0.5, Y: float64(ty) + 0.5,
					Radius: def.Light, Power: 0.95})
			}
		}
	}
	lamps := len(rt.lights)
	// Friends carry their own little glow, so a character in a cave or at
	// night is never swallowed by the darkness pass.
	for _, p := range jlandNet.otherPlayers() {
		rt.lights = append(rt.lights, jlandLight{X: p.X, Y: p.Y - jlandPlayerH/2, Radius: 3.4, Power: 0.62})
	}
	rt.lights = append(rt.lights, jlandLight{X: g.P.X, Y: g.P.Y - jlandPlayerH/2, Radius: 3.4, Power: 0.62})

	// Cache each visible column's first solid row once for this pass instead of
	// asking the world again for every shaded cell.
	cols := int(tx1-tx0) + 1
	if cap(rt.skyCols) < cols {
		rt.skyCols = make([]int, cols)
	} else {
		rt.skyCols = rt.skyCols[:cols]
	}
	for tx := tx0; tx <= tx1; tx++ {
		rt.skyCols[int(tx-tx0)] = w.skyRow(int(tx))
	}

	// The light map is built once per frame: every light walks its own radius
	// into the grid, and the cell loop below is then a single read.
	rt.lightGrid = g.lightGrid(int(tx0), int(ty0), int(tx1), int(ty1), daylight, rt.lights, rt.lightGrid)
	shade := jlandRGBA(4, 6, 16, 0)
	for ty := ty0; ty <= ty1; ty++ {
		row := int(ty-ty0)*cols - int(tx0)
		tiles := w.Tiles[int(ty)*w.W:]
		runStart, runLevel := tx0, -1
		for tx := tx0; tx <= tx1+1; tx++ {
			level := -1
			if tx <= tx1 {
				level = 0
				open := tiles[tx] == jlandAir && int(ty) < rt.skyCols[int(tx-tx0)]
				if !open {
					light := float64(rt.lightGrid[row+int(tx)])
					if light > 1 {
						light = 1
					}
					level = int(math.Round((1 - light) * 15))
				}
			}
			if level == runLevel {
				continue
			}
			if runLevel > 0 {
				shade.A = uint8(runLevel * 15)
				jlandFill(r, vp.cellX(runStart), vp.cellY(ty), (tx-runStart)*T, T, shade)
			}
			runStart, runLevel = tx, level
		}
	}

	if daylight < 0.95 || lamps > 0 {
		glow := uint8(55 + 70*(1-daylight))
		size := T * 5
		for _, l := range rt.lights[:lamps] {
			x, y := vp.worldX(l.X), vp.worldY(l.Y)
			homeGlowBlob(r, sdl.Rect{X: x - size/2, Y: y - size/2, W: size, H: size}, jlandRGB(255, 186, 104), glow)
		}
	}
}

// jlandDrawCursor outlines the cell the next press acts on: a ghost of the
// block when it can be placed there, a light wash when it can be mined, red
// when neither is possible (out of reach, inside the player, bedrock).
func jlandDrawCursor(r *sdl.Renderer, g *jlandGame, atlas *sdl.Texture, vp jlandViewport) {
	T := vp.tile
	tx, ty := g.target()
	if g.Brush != jlandBrushSingle && g.BrushSet && g.World != nil && g.inBuildReach(tx, ty) {
		cells := jlandBrushCells(g.Brush, g.BrushFromX, g.BrushFromY, tx, ty)
		tile := g.selected()
		if atlas != nil {
			_ = atlas.SetAlphaMod(80)
		}
		for _, cell := range cells {
			bx, by := cell[0], cell[1]
			if g.canPlace(bx, by, tile) != jlandOK {
				continue
			}
			if atlas != nil {
				jlandCopyCell(r, atlas, int(tile), vp.cellX(int32(bx)), vp.cellY(int32(by)), T)
			} else {
				jlandFill(r, vp.cellX(int32(bx))+2, vp.cellY(int32(by))+2, T-4, T-4, jlandRGBA(255, 255, 255, 60))
			}
		}
		if atlas != nil {
			_ = atlas.SetAlphaMod(255)
		}
	}
	x, y := vp.cellX(int32(tx)), vp.cellY(int32(ty))
	placeable := g.canPlace(tx, ty, g.selected()) == jlandOK
	mineable := g.canBreak(tx, ty) == jlandOK
	if placeable && atlas != nil {
		_ = atlas.SetAlphaMod(110)
		jlandCopyCell(r, atlas, int(g.selected()), x, y, T)
		_ = atlas.SetAlphaMod(255)
	} else if mineable {
		jlandFill(r, x, y, T, T, jlandRGBA(255, 255, 255, 46))
	}
	ink := jlandRGBA(255, 255, 255, 235)
	if (!placeable && !mineable) || sdl.GetTicks64() < jlandRT.invalidUntil {
		ink = jlandRGBA(240, 120, 138, 230)
	}
	dark := jlandRGBA(10, 12, 20, 150)
	jlandFill(r, x-1, y-1, T+2, 1, dark)
	jlandFill(r, x-1, y+T, T+2, 1, dark)
	jlandFill(r, x-1, y, 1, T, dark)
	jlandFill(r, x+T, y, 1, T, dark)
	jlandFill(r, x, y, T, 2, ink)
	jlandFill(r, x, y+T-2, T, 2, ink)
	jlandFill(r, x, y+2, 2, T-4, ink)
	jlandFill(r, x+T-2, y+2, 2, T-4, ink)
}

// jlandParticle is one chip of a broken block.
type jlandParticle struct {
	X, Y   float64
	VX, VY float64
	Life   float64
	Color  sdl.Color
}

// jlandBurst throws a handful of chips from a broken cell.
func jlandBurst(tx, ty int, t jlandTile) {
	rt := &jlandRT
	col := jlandTileColor(t)
	for i := 0; i < 10; i++ {
		h := jlandHash(tx+i, ty, rt.burstSeed)
		p := &rt.parts[rt.partNext]
		rt.partNext = (rt.partNext + 1) % len(rt.parts)
		*p = jlandParticle{
			X:     float64(tx) + 0.2 + float64(h%60)/100,
			Y:     float64(ty) + 0.2 + float64((h/60)%60)/100,
			VX:    (float64(h%200)/100 - 1) * 4,
			VY:    -3 - float64((h/200)%300)/100,
			Life:  0.6 + float64(h%40)/100,
			Color: jlandShade(col, 0.8+float64(h%40)/100),
		}
	}
	rt.burstSeed++
}

// jlandStepParticles moves the chips (called from the tick, not the draw).
func jlandStepParticles(dt float64) {
	rt := &jlandRT
	for i := range rt.parts {
		p := &rt.parts[i]
		if p.Life <= 0 {
			continue
		}
		p.Life -= dt
		p.VY += jlandGravity * 0.6 * dt
		p.X += p.VX * dt
		p.Y += p.VY * dt
	}
}

func jlandDrawParticles(r *sdl.Renderer, vp jlandViewport) {
	rt := &jlandRT
	size := max(2, vp.tile/8)
	for i := range rt.parts {
		p := &rt.parts[i]
		if p.Life <= 0 {
			continue
		}
		c := p.Color
		c.A = uint8(math.Min(1, p.Life*2) * 255)
		jlandFill(r, vp.worldX(p.X), vp.worldY(p.Y), size, size, c)
	}
}

// ── HUD ──────────────────────────────────────────────────────────────────

// jlandSessionChipText is the world's session chip: the code friends type
// while this device hosts, or whose world this is while it has joined, with
// how many people are in it. The count comes from jlandSessionCount — the
// same owner as the sheet's hint — so the world and the sheet cannot
// disagree, not even on the first frame of hosting. Empty while playing
// alone. Pure.
func jlandSessionChipText(hosting, joined bool, room, code string, players int) string {
	count := jlandSessionCount(hosting, players)
	switch {
	case hosting:
		text := strings.TrimSpace(code)
		if text == "" {
			text = "Session"
		}
		if count == "" {
			count = "waiting for friends"
		}
		return text + " · " + count
	case joined:
		room = strings.TrimSpace(room)
		if room == "" {
			room = "a friend's world"
		}
		if count == "" {
			count = "1 in the world"
		}
		return "In " + room + " · " + count
	}
	return ""
}

// jlandSessionChipRoom is the width the session chip has in a world of
// viewW: half the view, so it never reaches across to the ore chips, and
// never wider than the view leaves beside its 12 px inset and 20 px of
// padding — so even a narrow page (the browser's offline card) keeps the
// chip inside the world rather than off its left edge. Pure.
func jlandSessionChipRoom(viewW int32) int32 {
	if viewW <= 0 {
		return 0
	}
	return min(max(int32(120), viewW/2-12), max(0, viewW-40))
}

// jlandSharedChipText names the shared world and how many people are standing
// in it, including this player. Empty when nobody is in it. Pure.
func jlandSharedChipText(players int) string {
	if players <= 0 {
		return ""
	}
	return "Shared world · " + jlandSessionCount(false, players)
}

// jlandSharedWorldCount is how many players are in the shared world on screen,
// this player included, or 0 when the shared world is not what is showing (a
// session's chip owns the corner then, or this is an offline world).
func jlandSharedWorldCount() int {
	if jlandNet.active() || !jlandCloudSharedActive() {
		return 0
	}
	g := jlandRT.game
	if g == nil || g.World == nil {
		return 0
	}
	world := jlandCloudWorldID()
	if world == 0 || g.Seed != world {
		return 0
	}
	return 1 + len(jlandCloudPlayers())
}

// jlandSessionChipRect is the chip's box and the text it draws in a view:
// right-aligned 12 px inside it and 12 px down from its top, with the pill
// 20 px wider than the drawn text. It names the session while one is up, the
// shared world's player count while that world is on screen, and nothing
// while playing alone offline (or with no font), so the HUD draws nothing
// rather than an empty pill. One owner of the box, so the test can ask where
// the chip is.
func jlandSessionChipRect(font *ttf.Font, view sdl.Rect) (sdl.Rect, string) {
	if font == nil || view.W <= 0 || view.H <= 0 {
		return sdl.Rect{}, ""
	}
	text := jlandSessionChipText(jlandNet.hosting, jlandNet.client != nil, jlandNet.roomName, jlandNet.code, len(jlandNet.players))
	if text == "" {
		text = jlandSharedChipText(jlandSharedWorldCount())
	}
	if text == "" {
		return sdl.Rect{}, ""
	}
	text = ellipsize(font, text, jlandSessionChipRoom(view.W))
	tw, th := measureText(font, text)
	if tw <= 0 {
		return sdl.Rect{}, ""
	}
	return sdl.Rect{X: view.X + view.W - 12 - int32(tw) - 20, Y: view.Y + 12, W: int32(tw) + 20, H: th + 10}, text
}

// jlandChipsTop is the y the ore chips start on in a view: below the session
// chip when one is drawn, so the two never share a line. Pure.
func jlandChipsTop(view sdl.Rect, chip sdl.Rect) int32 {
	if chip.H > 0 {
		return view.Y + 12 + chip.H + 6
	}
	return view.Y + 12
}

// jlandHotbarLayout places the hotbar at the bottom centre of the view and
// returns the slot size, the gap and the bar's rect.
func jlandHotbarLayout(view sdl.Rect, hudBottom int32) (int32, int32, sdl.Rect) {
	n := int32(len(jlandHotbar))
	gap := int32(6)
	pad := int32(8)
	tile := jlandRT.tile
	if tile <= 0 {
		tile = jlandTileSize(view)
	}
	slot := min(int32(56), max(int32(32), tile+tile/3))
	if fit := (view.W - 2*pad - (n-1)*gap - 24) / n; slot > fit {
		slot = max(int32(20), fit)
	}
	barW := n*slot + (n-1)*gap + 2*pad
	barH := slot + 2*pad
	return slot, gap, sdl.Rect{X: view.X + (view.W-barW)/2, Y: hudBottom - barH, W: barW, H: barH}
}

// jlandSlotRect is slot i of the hotbar.
func jlandSlotRect(bar sdl.Rect, slot, gap int32, i int) sdl.Rect {
	return sdl.Rect{X: bar.X + 8 + int32(i)*(slot+gap), Y: bar.Y + 8, W: slot, H: slot}
}

// jlandDrawHUD draws the hotbar, the selected block's name for a moment after
// it changes, the ore tally and (for a mouse or a finger) the Mine / Build
// switch.
func jlandDrawHUD(r *sdl.Renderer, config *Config, g *jlandGame, atlas *sdl.Texture, view sdl.Rect, hudBottom int32) {
	rt := &jlandRT
	if config == nil {
		config = appConfig
	}
	slot, gap, bar := jlandHotbarLayout(view, hudBottom)
	rt.hotbar = bar
	rt.hotbarSlot, rt.hotbarGap = slot, gap
	fillRoundedRect(r, bar.X, bar.Y, bar.W, bar.H, 16, WithAlpha(ColorBackground, 178))
	strokeRoundedRect(r, bar.X, bar.Y, bar.W, bar.H, 16, 1, glassEdge())
	for i, t := range g.Hotbar {
		if !jlandValidBlock(t) {
			t = jlandHotbar[i]
		}
		s := jlandSlotRect(bar, slot, gap, i)
		if i == g.Slot {
			lift := glassLifted(s)
			fillRoundedRect(r, lift.X, lift.Y, lift.W, lift.H, 12, glassA(34))
			strokeRoundedRectAt(r, lift, homeFocusGlide.apply(lift), 12, glassFocusRingWidth, glassAccent())
		} else {
			fillRoundedRect(r, s.X, s.Y, s.W, s.H, 10, glassA(14))
		}
		inset := max(int32(4), slot/7)
		size := slot - 2*inset
		if atlas != nil {
			jlandCopyCell(r, atlas, int(t), s.X+inset, s.Y+inset, size)
		} else {
			jlandFill(r, s.X+inset, s.Y+inset, size, size, jlandTileColor(t))
		}
	}
	if config == nil {
		return
	}
	if small := FontForRole(config, TypeCaption); small != nil && slot >= 32 {
		for i := range jlandHotbar {
			s := jlandSlotRect(bar, slot, gap, i)
			renderText(r, config, small, jlandSlotKeys[i], WithAlpha(ColorTextPrimary(), 210), s.X+4, s.Y+1)
		}
	}

	// The block's name, for a moment after the selection changes.
	now := sdl.GetTicks64()
	if age := now - rt.slotShownAt; rt.slotShownAt != 0 && age < 1600 {
		if font := FontForRole(config, TypeBody); font != nil {
			name := jlandDef(g.selected()).Name
			tw, th := measureText(font, name)
			alpha := 1.0
			if age > 1200 {
				alpha = float64(1600-age) / 400
			}
			pill := sdl.Rect{X: bar.X + (bar.W-tw)/2 - 14, Y: bar.Y - th - 18, W: tw + 28, H: th + 10}
			fillRoundedRect(r, pill.X, pill.Y, pill.W, pill.H, pill.H/2, WithAlpha(ColorBackground, uint8(190*alpha)))
			renderText(r, config, font, name, WithAlpha(ColorTextPrimary(), uint8(255*alpha)), pill.X+14, pill.Y+5)
		}
	}

	// The session chip, top right: while this device hosts or has joined it
	// names the code friends can type or whose world this is, with how many
	// people are in it, so whether the session is still up is never a guess.
	// In the shared world online it names how many players are in the world.
	// A long room name ellipsizes to the chip rather than off the world, and
	// the ore chips below move down by its height so the two never share a
	// line. The text and box are rebuilt only when the session, the shared
	// world's count, the view or the font changed — the same words every frame
	// otherwise.
	chip, chipText := sdl.Rect{}, ""
	if font := FontForRole(config, TypeLabel); font != nil {
		shared := jlandSharedWorldCount()
		changed := !rt.chipValid || rt.chipFont != font || rt.chipViewW != view.W ||
			rt.chipHosting != jlandNet.hosting || rt.chipJoined != (jlandNet.client != nil) ||
			rt.chipRoom != jlandNet.roomName || rt.chipCode != jlandNet.code ||
			rt.chipPlayers != len(jlandNet.players) || rt.chipShared != shared
		if changed {
			rt.chipRect, rt.chipText = jlandSessionChipRect(font, view)
			rt.chipFont = font
			rt.chipViewW = view.W
			rt.chipHosting = jlandNet.hosting
			rt.chipJoined = jlandNet.client != nil
			rt.chipRoom = jlandNet.roomName
			rt.chipCode = jlandNet.code
			rt.chipPlayers = len(jlandNet.players)
			rt.chipShared = shared
			rt.chipValid = true
		}
		chip, chipText = rt.chipRect, rt.chipText
		if chip.W > 0 {
			_, th := measureText(font, chipText)
			fillRoundedRect(r, chip.X, chip.Y, chip.W, chip.H, chip.H/2, WithAlpha(ColorBackground, 178))
			strokeRoundedRect(r, chip.X, chip.Y, chip.W, chip.H, chip.H/2, 1, glassEdge())
			renderText(r, config, font, chipText, WithAlpha(glassAccent(), 235), chip.X+10, chip.Y+(chip.H-th)/2)
		}
	}

	// Hearts and tallies, top left: the hearts first, then the ores found and
	// the chests opened; the tallies stay hidden until the first one.
	x, y := view.X+12, jlandChipsTop(view, chip)
	y = jlandDrawHUDHearts(r, g, x, y) + 6
	if font := FontForRole(config, TypeLabel); font != nil {
		for i, count := range g.Stats.Ores {
			if count <= 0 {
				continue
			}
			if rt.oreCounts[i] != count || rt.oreLabels[i] == "" {
				rt.oreCounts[i] = count
				rt.oreLabels[i] = strconv.Itoa(count)
			}
			tw, th := measureText(font, rt.oreLabels[i])
			icon := max(int32(18), th)
			oreChip := sdl.Rect{X: x, Y: y, W: icon + tw + 22, H: icon + 10}
			fillRoundedRect(r, oreChip.X, oreChip.Y, oreChip.W, oreChip.H, oreChip.H/2, WithAlpha(ColorBackground, 178))
			if atlas != nil {
				jlandCopyCell(r, atlas, int(jlandCoal)+i, oreChip.X+7, oreChip.Y+5, icon)
			}
			renderText(r, config, font, rt.oreLabels[i], ColorTextPrimary(), oreChip.X+icon+13, oreChip.Y+(oreChip.H-th)/2)
			x += oreChip.W + 8
		}
		if g.Stats.Treasure > 0 {
			if rt.chestCount != g.Stats.Treasure || rt.chestLabel == "" {
				rt.chestCount = g.Stats.Treasure
				rt.chestLabel = strconv.Itoa(g.Stats.Treasure)
			}
			tw, th := measureText(font, rt.chestLabel)
			icon := max(int32(18), th)
			chestChip := sdl.Rect{X: x, Y: y, W: icon + tw + 22, H: icon + 10}
			fillRoundedRect(r, chestChip.X, chestChip.Y, chestChip.W, chestChip.H, chestChip.H/2, WithAlpha(ColorBackground, 178))
			if atlas != nil {
				jlandCopyCell(r, atlas, int(jlandChest), chestChip.X+7, chestChip.Y+5, icon)
			}
			renderText(r, config, font, rt.chestLabel, ColorTextPrimary(), chestChip.X+icon+13, chestChip.Y+(chestChip.H-th)/2)
		}
	}

	// The Mine / Build switch, while a pointer is in use: it decides what a
	// left click (or a tap) does. A right click always builds.
	rt.toolMine, rt.toolBuild = sdl.Rect{}, sdl.Rect{}
	if !rt.pointerActive(now) {
		return
	}
	font := FontForRole(config, TypeLabel)
	if font == nil {
		return
	}
	mineW, th := measureText(font, "Mine")
	buildW, _ := measureText(font, "Build")
	h := th + 14
	total := mineW + buildW + 52
	x = bar.X + bar.W + 12
	if x+total > view.X+view.W-8 {
		x = view.X + view.W - total - 8
	}
	y = bar.Y + (bar.H-h)/2
	if x < bar.X+bar.W {
		y = bar.Y - h - 12
	}
	fillRoundedRect(r, x, y, total, h, h/2, WithAlpha(ColorBackground, 178))
	strokeRoundedRect(r, x, y, total, h, h/2, 1, glassEdge())
	rt.toolMine = sdl.Rect{X: x + 4, Y: y + 3, W: mineW + 22, H: h - 6}
	rt.toolBuild = sdl.Rect{X: rt.toolMine.X + rt.toolMine.W + 4, Y: y + 3, W: buildW + 22, H: h - 6}
	for i, seg := range [2]sdl.Rect{rt.toolMine, rt.toolBuild} {
		label := "Mine"
		if i == 1 {
			label = "Build"
		}
		ink := ColorTextSecondary()
		if (i == 1) == rt.buildMode {
			fillRoundedRect(r, seg.X, seg.Y, seg.W, seg.H, seg.H/2, glassAccent())
			ink = contrastText(glassAccent())
		}
		renderText(r, config, font, label, ink, seg.X+11, seg.Y+(seg.H-th)/2)
	}
}
