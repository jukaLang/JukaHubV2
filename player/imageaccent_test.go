package main

// imageaccent_test.go — the dominant colour helper shared by Match wallpaper
// and box art accents.

import (
	"image"
	"image/color"
	"testing"
)

func TestDominantImageColour(t *testing.T) {
	if _, ok := dominantImageColour(nil); ok {
		t.Fatal("a nil image has no colour")
	}
	// A solid red picture is red.
	red := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			red.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}
	c, ok := dominantImageColour(red)
	if !ok || c.R != 255 || c.G != 0 || c.B != 0 || c.A != 255 {
		t.Fatalf("solid red = %#v ok=%v", c, ok)
	}
	// A vivid subject (blue) over a larger grey field wins over the field.
	mix := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 10; x++ {
			px := color.NRGBA{R: 128, G: 128, B: 128, A: 255}
			if x < 3 && y < 3 {
				px = color.NRGBA{R: 0, G: 0, B: 255, A: 255}
			}
			mix.SetNRGBA(x, y, px)
		}
	}
	c, ok = dominantImageColour(mix)
	if !ok || c.B != 255 || c.R != 0 || c.G != 0 {
		t.Fatalf("blue over grey = %#v ok=%v", c, ok)
	}
	// Only transparent pixels: no colour.
	clear := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	if _, ok := dominantImageColour(clear); ok {
		t.Fatal("a transparent image has no colour")
	}
}
