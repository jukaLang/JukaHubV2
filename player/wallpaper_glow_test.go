package main

// wallpaper_glow_test.go — the backdrop's second glow takes the Home
// wallpaper's dominant colour when a picture is set.

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

func TestWallpaperBackdropGlow(t *testing.T) {
	wallpaperGlowReset()
	t.Cleanup(wallpaperGlowReset)

	fallback := sdl.Color{R: 124, G: 58, B: 237, A: 255}
	if got := wallpaperBackdropGlow(&Config{}, fallback); got != fallback {
		t.Fatalf("no wallpaper: glow = %#v, want fallback %#v", got, fallback)
	}
	base := sdl.Color{R: 246, G: 248, B: 252, A: 255}
	if gotInk := wallpaperClockInk(&Config{}, base); gotInk != base {
		t.Fatalf("no wallpaper: clock ink = %#v, want base %#v", gotInk, base)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "wall.png")
	pic := image.NewNRGBA(image.Rect(0, 0, 20, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			pic.SetNRGBA(x, y, color.NRGBA{R: 30, G: 200, B: 120, A: 255})
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("create wallpaper: %v", err)
	}
	if err := png.Encode(file, pic); err != nil {
		file.Close()
		t.Fatalf("encode wallpaper: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close wallpaper: %v", err)
	}

	cfg := &Config{}
	cfg.Variables.BackgroundImage = path
	if got := wallpaperBackdropGlow(cfg, fallback); got != fallback {
		t.Fatalf("first call while decoding: glow = %#v, want fallback", got)
	}
	var got sdl.Color
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if got = wallpaperBackdropGlow(cfg, fallback); got != fallback {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	want := sdl.Color{R: 30, G: 200, B: 120, A: 255}
	if got != want {
		t.Fatalf("wallpaper glow = %#v, want %#v", got, want)
	}

	// The dock clock ink mixes the same colour toward its white ink.
	wantInk := sdl.Color{R: 148, G: 226, B: 192, A: 255}
	if gotInk := wallpaperClockInk(cfg, base); gotInk != wantInk {
		t.Fatalf("wallpaper clock ink = %#v, want %#v", gotInk, wantInk)
	}

	// A video wallpaper has no single colour: the theme's second hue stands.
	video := &Config{}
	video.Variables.BackgroundImage = filepath.Join(dir, "clip.mp4")
	if got := wallpaperBackdropGlow(video, fallback); got != fallback {
		t.Fatalf("video wallpaper: glow = %#v, want fallback", got)
	}
	if gotInk := wallpaperClockInk(video, base); gotInk != base {
		t.Fatalf("video wallpaper: clock ink = %#v, want base", gotInk)
	}
}
