package main

import (
	"testing"
)

// BenchmarkJlandGenerate measures world creation from a fixed seed.
func BenchmarkJlandGenerate(b *testing.B) {
	for i := 0; i < b.N; i++ {
		jlandGenerate(1, jlandWorldW, jlandWorldH)
	}
}

// BenchmarkJlandBoxHits measures the collision test used by physics and spawn.
func BenchmarkJlandBoxHits(b *testing.B) {
	w := jlandGenerate(1, jlandWorldW, jlandWorldH)
	x, y := w.spawnPoint()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w.boxHits(x, y)
	}
}

// BenchmarkJlandBoxTouches measures the water test used each physics step.
func BenchmarkJlandBoxTouches(b *testing.B) {
	w := jlandGenerate(1, jlandWorldW, jlandWorldH)
	x, y := w.spawnPoint()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w.boxTouches(x, y, jlandWater)
	}
}

// BenchmarkJlandStepPlayer measures one fixed physics step with walking input.
func BenchmarkJlandStepPlayer(b *testing.B) {
	g := newJlandGame(1)
	c := jlandControls{MoveX: 1}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		g.stepPlayer(c, jlandStep)
	}
}

// BenchmarkJlandNoise measures the cost of the 1D value noise used by terrain.
func BenchmarkJlandNoise(b *testing.B) {
	n := newJlandNoise(0x12345678, jlandWorldW, 40)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = n.at(float64(i % jlandWorldW))
	}
}
