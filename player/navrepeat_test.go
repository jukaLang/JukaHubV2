package main

import "testing"

func TestNavRepeatStickDirection(t *testing.T) {
	old := stickAxes
	t.Cleanup(func() { stickAxes = old })
	stickAxes = [4]float64{}

	check := func(name string, lx, ly float64, wantX, wantY int) {
		t.Helper()
		stickAxes[2*stickLeft] = lx
		stickAxes[2*stickLeft+1] = ly
		dx, dy := stickNavDirection(nil)
		if dx != wantX || dy != wantY {
			t.Fatalf("%s: got (%d,%d), want (%d,%d)", name, dx, dy, wantX, wantY)
		}
	}
	check("rest", 0, 0, 0, 0)
	check("inside threshold", 0.3, -0.2, 0, 0)
	check("right", 0.8, 0, 1, 0)
	check("left", -0.8, 0, -1, 0)
	check("down", 0, 0.8, 0, 1)
	check("up", 0, -0.8, 0, -1)
	check("diagonal follows larger axis", 0.5, 0.9, 0, 1)
	check("diagonal follows larger axis sideways", 0.9, 0.5, 1, 0)
}
