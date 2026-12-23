package main

// themegta6_test.go — the shipped GTA6 theme file's own design, beyond
// what every game theme file carries (themegamefiles_test.go): the
// per-console neon accents for the Games library and its exact Vice
// Sunset wallpaper.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestGTA6ThemeFileDesign(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(themeDir, "gta6.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f themeFile
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("gta6.json: %v", err)
	}
	p, err := f.toPreset()
	if err != nil {
		t.Fatalf("gta6.json: %v", err)
	}

	// Per-console neon accents: the Games library eases to the focused
	// console's colour, so a decent set of consoles is covered.
	if len(p.ConsoleAccents) < 8 {
		t.Errorf("consoleAccents has %d entries, want a shelf of consoles", len(p.ConsoleAccents))
	}
	for name, value := range p.ConsoleAccents {
		if _, ok := parseHexColor(value); !ok {
			t.Errorf("consoleAccents[%s]: %q is not a colour", name, value)
		}
	}

	// Its wallpaper: paired exactly to the Vice Sunset picture.
	if got := themeWallpaperPairs["gta6"]; got != "vice-sunset" {
		t.Errorf("wallpaper pair %q, want vice-sunset", got)
	}
	listed := false
	for _, wp := range themeWallpaperList {
		if wp.id == "vice-sunset" {
			listed = true
			if wp.name != "Vice Sunset" {
				t.Errorf("wallpaper name %q, want Vice Sunset", wp.name)
			}
		}
	}
	if !listed {
		t.Error("vice-sunset is missing from themeWallpaperList")
	}
}
