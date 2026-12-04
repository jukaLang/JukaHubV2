package main

// jland_perf_test.go — the lighting pass the darkness overlay is built from.
//
// The old pass asked every visible cell about every light: 40x20 cells times
// every torch, each with a square root. The grid walks each light's own radius
// instead, so the cost follows the torches rather than cells times lights. The
// grid must produce the same numbers as lightAt — the test below checks every
// cell of a view with torches in it — and the benchmarks measure the change on
// the same world.

import (
	"math"
	"testing"
)

// jlandLightBenchScene is a view worth measuring: a 40x20 window, the player in
// the middle, and a torch every few tiles through the ground around them.
func jlandLightBenchScene() (*jlandGame, int, int, int, int, []jlandLight) {
	g := newJlandGame(20261204)
	px, py := g.World.spawnPoint()
	x0, y0 := int(px)-20, int(py)-24
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	x1, y1 := min(x0+40, g.World.W-1), min(y0+20, g.World.H-1)

	lights := make([]jlandLight, 0, 9)
	for i := 0; i < 8; i++ {
		tx := x0 + 3 + i*5
		ty := max(y0+1, min(y1-1, int(py)-3+i%3))
		if !g.World.in(tx, ty) {
			continue
		}
		g.World.set(tx, ty, jlandTorch)
		lights = append(lights, jlandLight{X: float64(tx) + 0.5, Y: float64(ty) + 0.5, Radius: 7, Power: 0.95})
	}
	lights = append(lights, jlandLight{X: g.P.X, Y: g.P.Y - jlandPlayerH/2, Radius: 3.4, Power: 0.62})
	return g, x0, y0, x1, y1, lights
}

func TestJlandLightGridMatchesLightAt(t *testing.T) {
	g, x0, y0, x1, y1, lights := jlandLightBenchScene()
	const daylight = 0.62
	grid := g.lightGrid(x0, y0, x1, y1, daylight, lights, nil)
	cols := x1 - x0 + 1
	for ty := y0; ty <= y1; ty++ {
		for tx := x0; tx <= x1; tx++ {
			want := math.Min(1, g.lightAt(tx, ty, daylight, lights))
			got := float64(grid[(ty-y0)*cols+tx-x0])
			if math.Abs(got-want) > 1e-5 {
				t.Fatalf("light at (%d,%d) = %v, lightAt says %v", tx, ty, got, want)
			}
		}
	}
}

// benchmarkJlandLightAt is the pass this change replaced, kept here so the two
// numbers come from one run on one world.
func benchmarkJlandLightAt(b *testing.B, g *jlandGame, x0, y0, x1, y1 int, lights []jlandLight) {
	const daylight = 0.62
	level := 0.0
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sum := 0.0
		for ty := y0; ty <= y1; ty++ {
			for tx := x0; tx <= x1; tx++ {
				sum += g.lightAt(tx, ty, daylight, lights)
			}
		}
		level = sum
	}
	_ = level
}

func BenchmarkJlandLightPassLegacy(b *testing.B) {
	g, x0, y0, x1, y1, lights := jlandLightBenchScene()
	benchmarkJlandLightAt(b, g, x0, y0, x1, y1, lights)
}

func BenchmarkJlandLightPassGrid(b *testing.B) {
	g, x0, y0, x1, y1, lights := jlandLightBenchScene()
	var grid []float32
	level := 0.0
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		grid = g.lightGrid(x0, y0, x1, y1, 0.62, lights, grid)
		sum := 0.0
		for _, v := range grid {
			sum += float64(v)
		}
		level = sum
	}
	_ = level
}
