package main

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// consoleThemeConversions are every console conversion in the Styles tab. The
// Switch light and dark conversions are the same console, so they share one
// composition with different palettes and rings.
var consoleThemeConversions = map[string]string{
	"convert-ps5":         homeCarouselHub,
	"convert-ps4":         homeCarouselPS4,
	"convert-ps1":         homeCarouselPS1,
	"convert-ps2":         homeCarouselPS2,
	"convert-ps3":         homeCarouselPS3,
	"convert-psp":         homeCarouselPSP,
	"convert-switch":      homeCarouselSwitchHome,
	"convert-switch-dark": homeCarouselSwitchHome,
	"convert-snes":        homeCarouselSNES,
	"convert-n64":         homeCarouselN64,
	"convert-gamecube":    homeCarouselGameCube,
	"convert-xbox":        homeCarouselXbox,
	"convert-xboxone":     homeCarouselXboxOne,
	"convert-xbox360":     homeCarouselXbox360,
	"convert-megadrive":   homeCarouselMegaDrive,
	"convert-dreamcast":   homeCarouselDreamcast,
	"convert-wii":         homeCarouselWii,
	"convert-atari2600":   homeCarouselAtari,
}

// TestConsoleThemesAreAllUnique checks every console conversion composes Home
// on the Carousel arrangement with its own style, that no two different
// consoles share a style, and that the matching Colour presets stay plain.
func TestConsoleThemesAreAllUnique(t *testing.T) {
	styles := make(map[string][]string)
	for id, want := range consoleThemeConversions {
		p, ok := themePresets[id]
		if !ok {
			t.Fatalf("%s: preset missing", id)
		}
		if p.Arrangement != homeArrangementCarousel || p.CarouselStyle != want {
			t.Errorf("%s: arrangement %q, style %q; want carousel, %q", id, p.Arrangement, p.CarouselStyle, want)
		}
		// The Switch home is the strip with the console's own flag, so it
		// normalises to the strip like the other Switch style.
		if got := normalizeCarouselStyle(p.CarouselStyle); want == homeCarouselSwitchHome {
			if got != homeCarouselStrip {
				t.Errorf("%s: normalizeCarouselStyle(%q) = %q, want %q", id, p.CarouselStyle, got, homeCarouselStrip)
			}
		} else if got != want {
			t.Errorf("%s: normalizeCarouselStyle(%q) = %q, want %q", id, p.CarouselStyle, got, want)
		}
		if !themePresetIsStyle(id) {
			t.Errorf("%s: not treated as a style", id)
		}
		styles[want] = append(styles[want], id)
	}
	for style, ids := range styles {
		// The Switch light and dark conversions are the one console pair that
		// share a composition.
		if len(ids) > 1 && style != homeCarouselSwitchHome {
			t.Errorf("console style %q is shared by %v", style, ids)
		}
	}
	for _, palette := range []string{"snes", "n64", "gamecube", "megadrive", "dreamcast", "xbox", "xboxone", "xbox360", "wii", "atari2600"} {
		p, ok := themePresets[palette]
		if !ok {
			t.Errorf("colour preset %q is missing", palette)
			continue
		}
		if p.Kind != themeKindColour || p.Arrangement != "" || p.CarouselStyle != "" {
			t.Errorf("colour preset %q changes Home: %+v", palette, p)
		}
	}
	// The console styles' geometry is known to the renderer as self-composed
	// styles.
	for _, style := range []string{homeCarouselSNES, homeCarouselN64, homeCarouselGameCube, homeCarouselMegaDrive,
		homeCarouselXbox, homeCarouselXboxOne, homeCarouselXbox360, homeCarouselDreamcast, homeCarouselAtari} {
		if !homeRetroStyle(style) || !consoleClassicStyle(style) {
			t.Errorf("style %q is not handled as a self-composed console style", style)
		}
		if heading, ok := consoleClassicHeading(style); !ok || heading == "" {
			t.Errorf("style %q has no heading", style)
		}
	}
}

// TestConsoleClassicLayoutsAreDistinct checks no two classic console styles
// draw the same tile arrangement for the same list.
func TestConsoleClassicLayoutsAreDistinct(t *testing.T) {
	previous := homeConsoleLook.carousel
	defer func() { homeConsoleLook.carousel = previous }()
	seen := make(map[string]string)
	names := make([]string, 0, len(consoleHomeSpecs))
	for style := range consoleHomeSpecs {
		names = append(names, style)
	}
	sort.Strings(names)
	for _, style := range names {
		homeConsoleLook.carousel = style
		h := retroTestLayout(1280, 720, 13, 4)
		var parts []string
		for i := range h.dyn.tiles {
			r, ok := h.retroTileRect(i)
			if !ok {
				continue
			}
			parts = append(parts, fmt.Sprintf("%d:%d,%d,%d,%d", i, r.X, r.Y, r.W, r.H))
		}
		sig := strings.Join(parts, "|")
		if sig == "" {
			t.Errorf("%s: draws no tiles", style)
			continue
		}
		if other, ok := seen[sig]; ok {
			t.Errorf("%s and %s draw the same tile arrangement", style, other)
		}
		seen[sig] = style
	}
}

// TestConsoleClassicLayoutsStayInBody checks every new style keeps its tiles
// on screen and inside Home's body safe area on the wide and compact canvases,
// and always shows the focused tile.
func TestConsoleClassicLayoutsStayInBody(t *testing.T) {
	previous := homeConsoleLook.carousel
	defer func() { homeConsoleLook.carousel = previous }()
	for style := range consoleHomeSpecs {
		homeConsoleLook.carousel = style
		for _, size := range [][2]int32{{1280, 720}, {1024, 768}} {
			for _, count := range []int{1, 3, 9, 13} {
				focus := 0
				if count > 4 {
					focus = count - 2
				}
				h := retroTestLayout(size[0], size[1], count, focus)
				shown := 0
				for i := range h.dyn.tiles {
					r, ok := h.retroTileRect(i)
					if !ok {
						continue
					}
					shown++
					if r.W <= 0 || r.H <= 0 || r.X < 0 || r.X+r.W > h.Width || r.Y < 148*h.Height/HomeBaseHeight || r.Y+r.H >= 650*h.Height/HomeBaseHeight {
						t.Errorf("%s %dx%d with %d tiles: tile %d escaped the body: %+v", style, size[0], size[1], count, i, r)
					}
				}
				if shown == 0 {
					t.Errorf("%s %dx%d with %d tiles shows nothing", style, size[0], size[1], count)
				}
				// Every focus position sits on a tile with a rectangle.
				for i := range h.dyn.tiles {
					h.dyn.carIdx = i
					if _, ok := h.retroTileRect(i); !ok {
						t.Errorf("%s %dx%d: focused tile %d has no rectangle", style, size[0], size[1], i)
					}
				}
			}
		}
	}
}

// TestConsoleClassicNavigation checks the row, grid and featured steps of the
// new console compositions.
func TestConsoleClassicNavigation(t *testing.T) {
	previous := homeConsoleLook.carousel
	defer func() { homeConsoleLook.carousel = previous }()
	// Rows: Left and Right step and hold at the ends; Up and Down leave.
	for _, style := range []string{homeCarouselN64, homeCarouselMegaDrive, homeCarouselDreamcast, homeCarouselAtari} {
		homeConsoleLook.carousel = style
		h := retroTestLayout(1280, 720, 6, 2)
		if next, ok := h.retroStepFrom(h.dyn.tiles[2].ID, 2, FocusRight); !ok || next != h.dyn.tiles[3].ID {
			t.Errorf("%s: right did not step: %q, %v", style, next, ok)
		}
		if next, ok := h.retroStepFrom(h.dyn.tiles[3].ID, 3, FocusLeft); !ok || next != h.dyn.tiles[2].ID {
			t.Errorf("%s: left did not step back: %q, %v", style, next, ok)
		}
		if next, ok := h.retroStepFrom(h.dyn.tiles[0].ID, 0, FocusLeft); !ok || next != h.dyn.tiles[0].ID {
			t.Errorf("%s: left should hold at the first tile: %q, %v", style, next, ok)
		}
		if next, ok := h.retroStepFrom(h.dyn.tiles[5].ID, 5, FocusRight); !ok || next != h.dyn.tiles[5].ID {
			t.Errorf("%s: right should hold at the last tile: %q, %v", style, next, ok)
		}
		for _, direction := range []FocusDirection{FocusUp, FocusDown} {
			if _, ok := h.retroStepFrom(h.dyn.tiles[2].ID, 2, direction); ok {
				t.Errorf("%s: direction %v should leave the body", style, direction)
			}
		}
	}
	// Grids: Right/Left walk the row and wrap to the next/previous row; Up
	// and Down walk the columns and leave the body at the grid's edges.
	for _, style := range []string{homeCarouselSNES, homeCarouselGameCube, homeCarouselXboxOne, homeCarouselXbox360} {
		homeConsoleLook.carousel = style
		cols := consoleHomeSpecs[style].cols
		rows := consoleHomeSpecs[style].rows
		h := retroTestLayout(1280, 720, 13, 0)
		if next, ok := h.retroStepFrom(h.dyn.tiles[0].ID, 0, FocusRight); !ok || next != h.dyn.tiles[1].ID {
			t.Errorf("%s: right did not step along the row: %q, %v", style, next, ok)
		}
		if next, ok := h.retroStepFrom(h.dyn.tiles[1].ID, 1, FocusLeft); !ok || next != h.dyn.tiles[0].ID {
			t.Errorf("%s: left did not step back along the row: %q, %v", style, next, ok)
		}
		if next, ok := h.retroStepFrom(h.dyn.tiles[0].ID, 0, FocusDown); !ok || next != h.dyn.tiles[cols].ID {
			t.Errorf("%s: down did not step to the column below: %q, %v", style, next, ok)
		}
		if next, ok := h.retroStepFrom(h.dyn.tiles[cols].ID, cols, FocusUp); !ok || next != h.dyn.tiles[0].ID {
			t.Errorf("%s: up did not step back to the first row: %q, %v", style, next, ok)
		}
		if _, ok := h.retroStepFrom(h.dyn.tiles[0].ID, 0, FocusUp); ok {
			t.Errorf("%s: up from the first row should leave the body", style)
		}
		last := cols*rows - 1
		if _, ok := h.retroStepFrom(h.dyn.tiles[last].ID, last, FocusDown); ok {
			t.Errorf("%s: down from the last row should leave the body", style)
		}
		if next, ok := h.retroStepFrom(h.dyn.tiles[last].ID, last, FocusRight); !ok || next != h.dyn.tiles[last+1].ID {
			t.Errorf("%s: right at the last tile of a page should open the next page: %q, %v", style, next, ok)
		}
	}
	// Xbox: the featured layout steps through the list and leaves Up and Down.
	homeConsoleLook.carousel = homeCarouselXbox
	h := retroTestLayout(1280, 720, 10, 0)
	if next, ok := h.retroStepFrom(h.dyn.tiles[0].ID, 0, FocusRight); !ok || next != h.dyn.tiles[1].ID {
		t.Errorf("xbox: right did not step: %q, %v", next, ok)
	}
	if next, ok := h.retroStepFrom(h.dyn.tiles[0].ID, 0, FocusLeft); !ok || next != h.dyn.tiles[0].ID {
		t.Errorf("xbox: left should hold at the first tile: %q, %v", next, ok)
	}
	for _, direction := range []FocusDirection{FocusUp, FocusDown} {
		if _, ok := h.retroStepFrom(h.dyn.tiles[0].ID, 0, direction); ok {
			t.Errorf("xbox: direction %v should leave the body", direction)
		}
	}
}
