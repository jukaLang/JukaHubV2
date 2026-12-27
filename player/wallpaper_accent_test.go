package main

// wallpaper_accent_test.go — Match wallpaper's dominant colour and action.

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func writeTestPNG(t *testing.T, col color.NRGBA) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.SetNRGBA(x, y, col)
		}
	}
	path := filepath.Join(t.TempDir(), "wall.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatalf("encode: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return path
}

func TestWallpaperDominantColour(t *testing.T) {
	path := writeTestPNG(t, color.NRGBA{R: 20, G: 180, B: 90, A: 255})
	c, ok := wallpaperDominantColour(path)
	if !ok || c.R != 20 || c.G != 180 || c.B != 90 {
		t.Fatalf("wallpaper colour = %#v ok=%v", c, ok)
	}
	if _, ok := wallpaperDominantColour(""); ok {
		t.Fatal("empty path must not give a colour")
	}
	if _, ok := wallpaperDominantColour(filepath.Join(t.TempDir(), "missing.png")); ok {
		t.Fatal("a missing file must not give a colour")
	}
}

func TestMatchWallpaperNeedsAHomeWallpaper(t *testing.T) {
	oldConfig := appConfig
	t.Cleanup(func() { appConfig = oldConfig })
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{}
	appConfig = cfg
	if matchWallpaperAccent(cfg) {
		t.Fatal("Match wallpaper must fail without a Home wallpaper")
	}
	// A picture wallpaper sets the Menu colour override to its colour.
	path := writeTestPNG(t, color.NRGBA{R: 20, G: 180, B: 90, A: 255})
	cfg.Variables.BackgroundImage = path
	if !matchWallpaperAccent(cfg) {
		t.Fatal("Match wallpaper should accept a picture wallpaper")
	}
	if got := menuColourValue(cfg); got != "#14b45a" {
		t.Fatalf("menu colour = %q, want #14b45a", got)
	}
	d := cfg.Variables.Custom[menuColourKey]
	if d != "#14b45a" {
		t.Fatalf("stored menu colour = %#v, want #14b45a", d)
	}
}
