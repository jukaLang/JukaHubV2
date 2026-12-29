package main

// jland_mobs.go — the living parts of JukaLand: bunnies that hop about the
// grass by day, beetles that crawl after the player by day, slimes that bounce
// after the player at night, the player's hearts, and the HUD that shows them.
//
// The mobs are local to this device and hold no world state: they hop over the
// tiles the world already has, pop or vanish, and are never saved or sent. The
// world rules stay in jland_world.go, so a world loaded in a test has no mobs
// until the game loop steps them.

import (
	"math"

	"github.com/veandco/go-sdl2/sdl"
)

// Mob kinds.
const (
	jlandMobBunny = iota
	jlandMobSlime
	jlandMobBat
	jlandMobBeetle
)

const (
	// jlandMobCap is how many mobs one device keeps around the player.
	jlandMobCap = 7
	// jlandMobW and jlandMobH are a mob's collision box in tiles.
	jlandMobW = 0.7
	jlandMobH = 0.7
	// jlandMobHurt is how long a knock leaves the player unable to be hurt
	// again, and jlandMobHealGap how long one heart takes to come back.
	jlandMobHurt    = 1200
	jlandMobHealGap = 2500
)

// jlandMob is one critter near the player: its feet are at (X, Y), in tiles.
type jlandMob struct {
	Kind     int
	X, Y     float64
	VX, VY   float64
	Facing   int
	OnGround bool
	Hop      float64
	Life     float64
}

// jlandMobHits reports whether a mob's box standing with feet at (x, y)
// overlaps a solid cell.
func jlandMobHits(w *jlandWorld, x, y float64) bool {
	if w == nil {
		return true
	}
	x0, y0, x1, y1 := jlandBoxRange(x-jlandMobW/2, y-jlandMobH, x+jlandMobW/2, y)
	for ty := y0; ty <= y1; ty++ {
		for tx := x0; tx <= x1; tx++ {
			if w.solid(tx, ty) {
				return true
			}
		}
	}
	return false
}

// jlandNewMob makes one critter on the ground a short walk either side of the
// player: a slime at night, a bunny by day. It returns false when there is no
// open ground near enough.
func jlandNewMob(g *jlandGame, now uint64) (jlandMob, bool) {
	if g == nil || g.World == nil {
		return jlandMob{}, false
	}
	w := g.World
	night := jlandNightAt(g.Clock)
	for attempt := 0; attempt < 6; attempt++ {
		h := jlandHash(int(now/97), attempt, 0x6d0b)
		dir := -1
		if h%2 == 0 {
			dir = 1
		}
		dist := 7 + int((h/2)%7)
		x := int(math.Floor(g.P.X)) + dir*dist
		if x < 2 || x >= w.W-2 {
			continue
		}
		y := w.firstSolid(x)
		if y < 1 || y >= w.H-1 {
			continue
		}
		if w.at(x, y-1) != jlandAir {
			continue
		}
		top := w.at(x, y)
		if top == jlandBedrock || top == jlandWater || top == jlandIce || top == jlandChest {
			continue
		}
		kind := jlandMobBunny
		if night {
			kind = jlandMobSlime
		} else {
			if top != jlandGrass && top != jlandSnow && top != jlandSand && top != jlandDirt {
				continue
			}
			// Some of the daytime critters are simple crawling enemies.
			if h%3 == 0 {
				kind = jlandMobBeetle
			}
		}
		return jlandMob{
			Kind:     kind,
			X:        float64(x) + 0.5,
			Y:        float64(y),
			Facing:   dir,
			OnGround: true,
			Hop:      0.4 + float64(h%60)/100,
		}, true
	}
	return jlandMob{}, false
}

// jlandNewBat makes one bat in the open air around an underground player. It
// returns false when there is no air cell close enough.
func jlandNewBat(g *jlandGame, now uint64) (jlandMob, bool) {
	if g == nil || g.World == nil {
		return jlandMob{}, false
	}
	w := g.World
	for attempt := 0; attempt < 8; attempt++ {
		h := jlandHash(int(now/97), attempt, 0x6ba7)
		dir := -1
		if h%2 == 0 {
			dir = 1
		}
		dist := 3 + int((h/2)%7)
		x := int(math.Floor(g.P.X)) + dir*dist
		y := int(math.Floor(g.P.Y-1.2)) + int((h/5)%5) - 2
		if !w.in(x, y) || y <= w.surfaceRow(x)+2 {
			continue
		}
		if w.at(x, y) != jlandAir || w.at(x, y-1) != jlandAir {
			continue
		}
		return jlandMob{
			Kind:   jlandMobBat,
			X:      float64(x) + 0.5,
			Y:      float64(y) + 1,
			Facing: dir,
			Hop:    0.4 + float64(h%70)/100,
			Life:   float64(h%100) / 100 * 4,
		}, true
	}
	return jlandMob{}, false
}

// jlandStepMobs runs the critters, the player's hurt cooldown and heart
// recovery for one frame. It is called from the tick, not from the world's
// physics, so a test that steps the world alone sees no mobs.
func jlandStepMobs(g *jlandGame, dt float64, now uint64) {
	rt := &jlandRT
	if g == nil || g.World == nil || dt <= 0 {
		return
	}
	if g.Health <= 0 || g.Health > jlandMaxHearts {
		g.Health = jlandMaxHearts
	}
	night := jlandNightAt(g.Clock)
	underground := g.P.Y > float64(g.World.surfaceRow(int(math.Floor(g.P.X))))+3

	// Drop mobs that belong to the other half of the day, the wrong depth or
	// have wandered off. Caves and dungeons keep only bats.
	kept := rt.mobs[:0]
	for _, m := range rt.mobs {
		if math.Abs(m.X-g.P.X) > 30 || m.Y > float64(g.World.H)+2 {
			continue
		}
		if underground != (m.Kind == jlandMobBat) {
			continue
		}
		if night && m.Kind == jlandMobBunny {
			continue
		}
		if !night && m.Kind == jlandMobSlime {
			continue
		}
		kept = append(kept, m)
	}
	rt.mobs = kept

	if now >= rt.mobSpawnAt {
		rt.mobSpawnAt = now + 1400
		if underground {
			if len(rt.mobs) < 4 {
				if m, ok := jlandNewBat(g, now); ok {
					rt.mobs = append(rt.mobs, m)
				}
			}
		} else if len(rt.mobs) < jlandMobCap {
			if m, ok := jlandNewMob(g, now); ok {
				rt.mobs = append(rt.mobs, m)
			}
		}
	}

	// Fainting empties rt.mobs from inside jlandStepMob, so walk a copy of the
	// slice and stop when that happens.
	mobs := rt.mobs
	alive := mobs[:0]
	for i := range mobs {
		m := mobs[i]
		keep := jlandStepMob(g, &m, dt, now)
		if len(rt.mobs) == 0 {
			alive = alive[:0]
			break
		}
		if keep {
			alive = append(alive, m)
		}
	}
	rt.mobs = alive

	if g.Health < jlandMaxHearts && now >= rt.hurtUntil+4000 && now >= rt.nextHealAt {
		g.Health++
		g.dirty = true
		rt.nextHealAt = now + jlandMobHealGap
	}
}

// jlandStepMob moves one critter and answers whether it is still around. It
// returns false when a stomped slime was popped.
func jlandStepMob(g *jlandGame, m *jlandMob, dt float64, now uint64) bool {
	w := g.World
	m.Life += dt
	m.Hop -= dt
	if m.Kind == jlandMobBat {
		// A bat drifts through the air, turns now and then, and bobs up and
		// down; solid rock turns it back.
		if m.Hop <= 0 {
			m.Facing = -m.Facing
			m.Hop = 0.5 + float64(jlandHash(int(now/311), int(m.X*13+m.Y*7), 0x7ba7)%70)/100
		}
		m.VX = float64(m.Facing) * 2.2
		m.VY = math.Sin(m.Life*5.2+float64(m.X)*0.9) * 1.6
		if nx := m.X + m.VX*dt; !jlandMobHits(w, nx, m.Y) {
			m.X = nx
		} else {
			m.Facing = -m.Facing
		}
		if ny := m.Y + m.VY*dt; ny > 1 && !jlandMobHits(w, m.X, ny) {
			m.Y = ny
		}
		return true
	}
	if m.Kind == jlandMobBeetle && m.OnGround {
		// A beetle walks along the ground after the player when they are near,
		// instead of hopping. Hop is its turn timer here, so a wall bump turns
		// it away for a moment rather than making it jitter.
		if m.Hop <= 0 {
			dx := g.P.X - m.X
			if math.Abs(dx) < 11 && math.Abs(dx) > 0.4 {
				if dx > 0 {
					m.Facing = 1
				} else {
					m.Facing = -1
				}
			} else if jlandHash(int(now/520), int(m.X*13), 0xbee)%2 == 0 {
				m.Facing = -m.Facing
			}
			m.Hop = 0.6 + float64(jlandHash(int(now/97), int(m.X*5), 0xbee)%50)/100
		}
		m.VX = float64(m.Facing) * 1.45
	} else if m.OnGround && m.Hop <= 0 {
		dx := g.P.X - m.X
		switch m.Kind {
		case jlandMobSlime:
			// A slime hops after the player when they are close, otherwise it
			// wanders on its own.
			if math.Abs(dx) < 14 && math.Abs(dx) > 0.6 {
				if dx > 0 {
					m.Facing = 1
				} else {
					m.Facing = -1
				}
			} else if jlandHash(int(now/500), int(m.X*13), 0x51)%3 == 0 {
				m.Facing = -m.Facing
			}
			m.VX, m.VY = float64(m.Facing)*2.6, -7.2
			m.OnGround = false
			m.Hop = 0.7 + float64(jlandHash(int(now/97), int(m.X*7), 0x51)%35)/100
		default:
			// A bunny hops about and turns away from the player up close.
			if math.Abs(dx) < 4 {
				if dx > 0 {
					m.Facing = -1
				} else {
					m.Facing = 1
				}
			} else if jlandHash(int(now/431), int(m.X*11), 0x77)%2 == 0 {
				m.Facing = -m.Facing
			}
			m.VX, m.VY = float64(m.Facing)*3.0, -5.6
			m.OnGround = false
			m.Hop = 0.9 + float64(jlandHash(int(now/89), int(m.X*5), 0x77)%50)/100
		}
	}

	m.VY += jlandGravity * dt
	if m.VY > jlandMaxFall {
		m.VY = jlandMaxFall
	}
	if m.VX != 0 {
		nx := m.X + m.VX*dt
		if !jlandMobHits(w, nx, m.Y) {
			m.X = nx
		} else {
			m.VX = 0
			m.Facing = -m.Facing
			if m.Hop > 0.25 {
				m.Hop = 0.25
			}
		}
	}
	ny := m.Y + m.VY*dt
	switch {
	case !jlandMobHits(w, m.X, ny):
		m.Y = ny
		m.OnGround = false
	case m.VY > 0:
		m.Y = math.Floor(ny - jlandEps)
		m.VY = 0
		m.OnGround = true
		m.VX = 0
	default:
		row := math.Floor(ny - jlandMobH)
		m.Y = row + 1 + jlandMobH + 1e-4
		m.VY = 0
	}

	if m.Kind == jlandMobSlime || m.Kind == jlandMobBeetle {
		overlap := math.Abs(m.X-g.P.X) < jlandPlayerW/2+jlandMobW/2 &&
			g.P.Y > m.Y-jlandMobH && g.P.Y-jlandPlayerH < m.Y
		if overlap {
			if g.P.VY > 1.5 && g.P.Y < m.Y-0.1 {
				// Landing on an enemy pops it and bounces the player up. A slime
				// also counts and mends a heart; a beetle just scatters.
				burst := jlandDirt
				if m.Kind == jlandMobSlime {
					burst = jlandLeaves
					g.Stats.Slimes++
					if g.Health < jlandMaxHearts {
						g.Health++
					}
					g.dirty = true
				}
				g.P.VY = -9.5
				g.P.OnGround = false
				jlandBurst(int(math.Floor(m.X)), int(math.Floor(m.Y-jlandMobH)), burst)
				jlandPlaySfx(bootSfxDig)
				return false
			}
			jlandHurtPlayer(g, m, now)
		}
	}
	return true
}

// jlandHurtPlayer knocks the player away from a slime and takes one heart. At
// zero hearts the player faints: the world is kept and they wake at spawn.
func jlandHurtPlayer(g *jlandGame, m *jlandMob, now uint64) {
	rt := &jlandRT
	if now < rt.hurtUntil {
		return
	}
	rt.hurtUntil = now + jlandMobHurt
	rt.nextHealAt = now + 4000
	if g.Health > 0 {
		g.Health--
	}
	if g.Health <= 0 {
		g.Health = jlandMaxHearts
		g.respawn()
		g.dirty = true
		rt.camReady = false
		rt.mobs = rt.mobs[:0]
		ShowToast("You fainted — back at the spawn point", ToastKindWarning)
		PlayBackSound()
		return
	}
	dir := 1.0
	if g.P.X < m.X {
		dir = -1
	}
	g.P.VX = dir * 7
	g.P.VY = -5.5
	g.P.OnGround = false
	PlayBackSound()
}

// jlandDrawMobs paints the bunnies and slimes in view. They sit under the
// darkness pass with the players, so night and caves shade them too.
func jlandDrawMobs(r *sdl.Renderer, g *jlandGame, vp jlandViewport) {
	if r == nil || g == nil || vp.tile <= 0 || len(jlandRT.mobs) == 0 {
		return
	}
	unit := float64(vp.tile) / jlandArt
	pad := 2 * vp.tile
	for _, m := range jlandRT.mobs {
		cx := float64(vp.worldX(m.X))
		bottom := float64(vp.worldY(m.Y))
		if cx < float64(vp.view.X-pad) || cx > float64(vp.view.X+vp.view.W+pad) ||
			bottom < float64(vp.view.Y-pad) || bottom > float64(vp.view.Y+vp.view.H+pad) {
			continue
		}
		if m.Kind == jlandMobBat {
			flap := math.Sin(m.Life*12) * 2.2 * unit
			body := jlandRGBA(52, 44, 74, 240)
			wing := jlandRGBA(78, 66, 108, 225)
			y := bottom - 9*unit
			jlandFill(r, int32(math.Round(cx-3*unit)), int32(math.Round(y)),
				int32(math.Round(6*unit)), int32(math.Round(4*unit)), body)
			ww := int32(math.Round(6 * unit))
			wh := int32(math.Round(max(1, 1.6*unit)))
			wy := int32(math.Round(y + unit + flap))
			jlandFill(r, int32(math.Round(cx-9*unit)), wy, ww, wh, wing)
			jlandFill(r, int32(math.Round(cx+3*unit)), wy, ww, wh, wing)
			es := max(float64(1), unit*1.1)
			ey := int32(math.Round(y + 1.3*unit))
			jlandFill(r, int32(math.Round(cx-2.2*unit)), ey, int32(math.Round(es)), int32(math.Round(es)), jlandRGB(250, 214, 120))
			jlandFill(r, int32(math.Round(cx+1.1*unit)), ey, int32(math.Round(es)), int32(math.Round(es)), jlandRGB(250, 214, 120))
			continue
		}
		if m.Kind == jlandMobSlime {
			w, h := 11*unit, 9*unit
			if !m.OnGround && m.VY < 0 {
				w, h = 9*unit, 11*unit
			}
			x, y := cx-w/2, bottom-h
			fillRoundedRect(r, int32(math.Round(x)), int32(math.Round(y)), int32(math.Round(w)), int32(math.Round(h)),
				int32(math.Round(min(w, h)/2)), jlandRGBA(84, 196, 104, 225))
			jlandFill(r, int32(math.Round(x+w*0.2)), int32(math.Round(y+h*0.16)),
				int32(math.Round(w*0.28)), int32(math.Round(h*0.2)), jlandRGBA(190, 240, 180, 210))
			ex := 0.24
			if m.Facing < 0 {
				ex = 0.48
			}
			es := max(float64(1), unit*1.2)
			jlandFill(r, int32(math.Round(x+w*ex)), int32(math.Round(y+h*0.42)),
				int32(math.Round(es)), int32(math.Round(es*1.2)), jlandRGB(24, 40, 28))
			jlandFill(r, int32(math.Round(x+w*(ex+0.2))), int32(math.Round(y+h*0.42)),
				int32(math.Round(es)), int32(math.Round(es*1.2)), jlandRGB(24, 40, 28))
			continue
		}
		if m.Kind == jlandMobBeetle {
			w, h := 10*unit, 6*unit
			x, y := cx-w/2, bottom-h
			shell := jlandRGB(186, 68, 52)
			dark := jlandRGB(72, 30, 28)
			leg := max(float64(1), unit*1.2)
			for i := 0; i < 3; i++ {
				lx := x + w*(0.18+0.28*float64(i))
				swing := math.Sin(m.Life*15+float64(i)) * unit
				jlandFill(r, int32(math.Round(lx)), int32(math.Round(bottom-2*unit+swing)),
					int32(math.Round(leg)), int32(math.Round(2.2*unit)), dark)
			}
			fillRoundedRect(r, int32(math.Round(x)), int32(math.Round(y)), int32(math.Round(w)), int32(math.Round(h)),
				int32(math.Round(h*0.45)), shell)
			jlandFill(r, int32(math.Round(x+w*0.46)), int32(math.Round(y+h*0.18)),
				int32(math.Round(max(float64(1), unit*0.9))), int32(math.Round(h*0.64)), dark)
			jlandFill(r, int32(math.Round(x+w*0.2)), int32(math.Round(y+h*0.2)),
				int32(math.Round(w*0.16)), int32(math.Round(h*0.2)), jlandRGBA(240, 150, 120, 210))
			headX := x + w*0.82
			if m.Facing < 0 {
				headX = x + w*0.02
			}
			fillCircle(r, int32(math.Round(headX+w*0.1)), int32(math.Round(y+h*0.55)),
				int32(math.Round(max(1.5, unit*2.0))), dark)
			es := max(float64(1), unit*1.1)
			jlandFill(r, int32(math.Round(headX+w*0.04)), int32(math.Round(y+h*0.34)),
				int32(math.Round(es)), int32(math.Round(es)), jlandRGB(250, 220, 150))
			jlandFill(r, int32(math.Round(headX+w*0.06)), int32(math.Round(y-h*0.32)),
				int32(math.Round(max(float64(1), unit*0.7))), int32(math.Round(h*0.42)), dark)
			continue
		}
		bw, bh := 10*unit, 7*unit
		x, y := cx-bw/2, bottom-bh
		body := jlandRGB(238, 234, 226)
		shade := jlandRGB(200, 192, 180)
		fillRoundedRect(r, int32(math.Round(x)), int32(math.Round(y)), int32(math.Round(bw)), int32(math.Round(bh)),
			int32(math.Round(bh*0.45)), body)
		earX := x + bw*0.52
		if m.Facing < 0 {
			earX = x + bw*0.16
		}
		jlandFill(r, int32(math.Round(earX)), int32(math.Round(y-bh*0.7)),
			int32(math.Round(bw*0.16)), int32(math.Round(bh*0.85)), body)
		jlandFill(r, int32(math.Round(earX+bw*0.24)), int32(math.Round(y-bh*0.7)),
			int32(math.Round(bw*0.16)), int32(math.Round(bh*0.85)), shade)
		eyeX := x + bw*0.66
		if m.Facing < 0 {
			eyeX = x + bw*0.2
		}
		es := max(float64(1), unit)
		jlandFill(r, int32(math.Round(eyeX)), int32(math.Round(y+bh*0.3)),
			int32(math.Round(es)), int32(math.Round(es)), jlandRGB(40, 36, 34))
		tailX := x - bw*0.14
		if m.Facing < 0 {
			tailX = x + bw*0.94
		}
		fillCircle(r, int32(math.Round(tailX+bw*0.14)), int32(math.Round(y+bh*0.55)),
			int32(math.Round(max(1.5, unit*1.6))), body)
	}
}

// jlandHeartRows is the pixel heart in the HUD: 7 by 6 cells.
var jlandHeartRows = [6]string{
	".XX.XX.",
	"XXXXXXX",
	"XXXXXXX",
	".XXXXX.",
	"..XXX..",
	"...X...",
}

// jlandDrawHUDHearts paints the player's hearts in a pill at (x, y) and
// returns the y just below it, so the tally chips stack under it.
func jlandDrawHUDHearts(r *sdl.Renderer, g *jlandGame, x, y int32) int32 {
	if r == nil || g == nil {
		return y
	}
	cell := int32(2)
	if screenHeight >= 600 {
		cell = 3
	}
	const cols, rows = 7, 6
	hw, hh := cols*cell, rows*cell
	pad, gap := int32(6), int32(4)
	n := int32(jlandMaxHearts)
	w := n*hw + (n-1)*gap + 2*pad
	h := hh + 2*pad
	fillRoundedRect(r, x, y, w, h, h/2, WithAlpha(ColorBackground, 178))
	strokeRoundedRect(r, x, y, w, h, h/2, 1, glassEdge())
	filled := jlandRGB(232, 72, 84)
	empty := WithAlpha(ColorTextSecondary(), 110)
	px := x + pad
	for i := int32(0); i < n; i++ {
		col := empty
		if i < int32(g.Health) {
			col = filled
		}
		for row := 0; row < rows; row++ {
			line := jlandHeartRows[row]
			for c := 0; c < len(line); c++ {
				if line[c] != 'X' {
					continue
				}
				jlandFill(r, px+int32(c)*cell, y+pad+int32(row)*cell, cell, cell, col)
			}
		}
		px += hw + gap
	}
	return y + h
}
