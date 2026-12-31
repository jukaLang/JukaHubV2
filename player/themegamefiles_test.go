package main

// themegamefiles_test.go — every shipped game theme file must load through
// the loader's own converter as a colour preset and carry the design the
// game themes share: a name and summary, a two-tone neon focus ring the
// ring can swing between, card corners tighter than the shipped default
// and a wallpaper that exists in the shipped list. GTA6's extra design —
// its per-console accents — has its own test in themegta6_test.go.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestShippedGameThemeFiles(t *testing.T) {
	for _, id := range []string{
		"among-us", "animal-crossing", "doom", "final-fantasy", "gta6",
		"halo", "koi-pond", "metroid", "minecraft", "pokemon", "portal",
		"resident-evil", "sonic", "stardew", "terraria", "tetris", "zelda",
	} {
		t.Run(id, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(themeDir, id+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var f themeFile
			if err := json.Unmarshal(data, &f); err != nil {
				t.Fatalf("%s.json: %v", id, err)
			}
			p, err := f.toPreset()
			if err != nil {
				t.Fatalf("%s.json: %v", id, err)
			}

			// A colour preset: no arrangement, so it stays in the game
			// themes tab beside Halo and DOOM.
			if p.Kind != themeKindColour || p.Arrangement != "" || p.CarouselStyle != "" {
				t.Errorf("kind %v arrangement %q carousel %q: must stay a colour preset",
					p.Kind, p.Arrangement, p.CarouselStyle)
			}
			if p.Name == "" || p.Summary == "" {
				t.Errorf("name %q summary %q: both must be filled in", p.Name, p.Summary)
			}

			// The focus ring: two different neons of the palette, so the
			// ring can swing after a move instead of sitting still.
			ring, ok := parseHexColor(p.FocusRing)
			if !ok {
				t.Fatalf("focusRing %q is not a colour", p.FocusRing)
			}
			ring2, ok := parseHexColor(p.FocusRing2)
			if !ok {
				t.Fatalf("focusRing2 %q is not a colour", p.FocusRing2)
			}
			if ring == ring2 {
				t.Error("focusRing and focusRing2 should be two different neons")
			}

			// Card corners tighter than the shipped default.
			if p.TileRadius <= 0 || p.TileRadius >= homeTileRadiusDefault {
				t.Errorf("tileRadius %d is not 1..%d (the default)", p.TileRadius, homeTileRadiusDefault-1)
			}

			// The wallpaper: paired to the theme and listed as shipped.
			pair, ok := themeWallpaperPairs[id]
			if !ok {
				t.Fatal("no wallpaper paired to this theme")
			}
			listed := false
			for _, wp := range themeWallpaperList {
				if wp.id == pair {
					listed = true
				}
			}
			if !listed {
				t.Errorf("wallpaper %q is missing from themeWallpaperList", pair)
			}
		})
	}
}
