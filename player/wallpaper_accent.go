package main

// wallpaper_accent.go — Settings → Theme & look → Match wallpaper
// (ROADMAP_LOG.md, ZyperOS): one press takes the accent from the dominant
// colour of the Home wallpaper and saves it as the Menu colour override
// (menucolour.go), so the rings, pills and highlights follow the picture.
// A video wallpaper has no single colour to match and says so; a GIF uses its
// first frame.

import (
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// wallpaperDominantColour reads the picture at path and returns its dominant
// colour. It never panics on a bad file; err explains what went wrong.
func wallpaperDominantColour(path string) (sdl.Color, bool) {
	if strings.TrimSpace(path) == "" {
		return sdl.Color{}, false
	}
	f, err := os.Open(path)
	if err != nil {
		return sdl.Color{}, false
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return sdl.Color{}, false
	}
	return dominantImageColour(img)
}

// matchWallpaperAccent is the Match wallpaper action: it picks the accent
// from the Home wallpaper's dominant colour and saves it through the Menu
// colour row's own path, so the theme, the schedule and every pack keep it.
func matchWallpaperAccent(c *Config) bool {
	if c == nil {
		c = appConfig
	}
	if c == nil {
		return false
	}
	path := wallpaperCurrent(c)
	if path == "" {
		setToast("Set a Home wallpaper first — Settings → Theme & look → Wallpaper")
		return false
	}
	if videoWallpaperPath(path) {
		setToast("Match wallpaper: a video wallpaper has no single colour — pick a picture")
		return false
	}
	col, ok := wallpaperDominantColour(path)
	if !ok {
		setToast("Match wallpaper: cannot read the Home wallpaper picture")
		return false
	}
	hex := colourHexOf(col)
	menuColourChoose(c, hex)
	setToast("Menu colour matched to wallpaper · " + strings.ToUpper(hex))
	return true
}

// matchWallpaperRow is Settings → Theme & look → Match wallpaper: one press
// matches the accent to the Home wallpaper.
func matchWallpaperRow() setRow {
	return setRow{
		ID: "matchWallpaper", Label: "Match wallpaper", Kind: setKindAction,
		Detail: setStatic("Take the accent colour from the Home wallpaper"),
		Open:   func(c *Config) { matchWallpaperAccent(c) },
	}
}
