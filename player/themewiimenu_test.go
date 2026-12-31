package main

import "testing"

// TestWiiStyleIsAChannelMenu checks the Wii conversion is a full style: a
// palette in the Colour tab, a Carousel conversion in Styles, and a console
// look the renderer composes Home for.
func TestWiiStyleIsAChannelMenu(t *testing.T) {
	p := GetThemePreset("convert-wii")
	if p.Arrangement != homeArrangementCarousel || p.CarouselStyle != homeCarouselWii {
		t.Fatalf("convert-wii: arrangement %q, style %q", p.Arrangement, p.CarouselStyle)
	}
	if got := normalizeCarouselStyle(p.CarouselStyle); got != homeCarouselWii {
		t.Errorf("normalizeCarouselStyle(%q) = %q", p.CarouselStyle, got)
	}
	if got := normalizeCarouselStyle("nintendo"); got != homeCarouselWii {
		t.Errorf("normalizeCarouselStyle(\"nintendo\") = %q", got)
	}
	colour := GetThemePreset("wii")
	if colour.Kind != themeKindColour || colour.Arrangement != "" || colour.CarouselStyle != "" {
		t.Errorf("%q Colour preset unexpectedly changes Home: %+v", "wii", colour)
	}
	if !homeRetroStyle(homeCarouselWii) {
		t.Error("the Wii channel menu is not handled as a self-composed style")
	}
	if !themePresetIsStyle("convert-wii") {
		t.Error("convert-wii is not treated as a style")
	}
}

// TestWiiChannelMenuKeepsItsPanelsOnScreen checks the track shows whole
// channel panels on both canvas sizes — five of them for a long list, the
// whole short list for a short one — and that the focused channel is always
// one of them.
func TestWiiChannelMenuKeepsItsPanelsOnScreen(t *testing.T) {
	previous := homeConsoleLook.carousel
	defer func() { homeConsoleLook.carousel = previous }()
	homeConsoleLook.carousel = homeCarouselWii
	for _, size := range [][2]int32{{1280, 720}, {1024, 768}} {
		for _, count := range []int{1, 3, 9} {
			h := retroTestLayout(size[0], size[1], count, min(2, count-1))
			shown := 0
			for i := range h.dyn.tiles {
				r, ok := h.retroTileRect(i)
				if !ok {
					continue
				}
				shown++
				if r.W <= 0 || r.H <= 0 || r.X < 0 || r.X+r.W > h.Width || r.Y < 148 || r.Y+r.H >= 650*h.Height/HomeBaseHeight {
					t.Errorf("%dx%d with %d tiles: tile %d escaped the body: %+v", size[0], size[1], count, i, r)
				}
			}
			if want := min(count, homeWiiTrackSlots); shown != want {
				t.Errorf("%dx%d with %d tiles shows %d channels, want %d", size[0], size[1], count, shown, want)
			}
			// Whatever has the focus, its own channel is on the track.
			for i := range h.dyn.tiles {
				h.dyn.carIdx = i
				if _, ok := h.retroTileRect(i); !ok {
					t.Errorf("%dx%d with %d tiles: the focused channel %d is not on the track", size[0], size[1], count, i)
				}
			}
		}
	}
}

// TestWiiChannelMenuNavigation walks the row: Left and Right step along it
// and hold at its ends, Up and Down leave the body for the header and footer.
func TestWiiChannelMenuNavigation(t *testing.T) {
	previous := homeConsoleLook.carousel
	defer func() { homeConsoleLook.carousel = previous }()
	homeConsoleLook.carousel = homeCarouselWii
	h := retroTestLayout(1280, 720, 6, 2)
	if next, ok := h.retroStepFrom(h.dyn.tiles[2].ID, 2, FocusRight); !ok || next != h.dyn.tiles[3].ID {
		t.Fatalf("right did not step along the row: %q, %v", next, ok)
	}
	if next, ok := h.retroStepFrom(h.dyn.tiles[3].ID, 3, FocusLeft); !ok || next != h.dyn.tiles[2].ID {
		t.Fatalf("left did not step back along the row: %q, %v", next, ok)
	}
	if next, ok := h.retroStepFrom(h.dyn.tiles[0].ID, 0, FocusLeft); !ok || next != h.dyn.tiles[0].ID {
		t.Fatalf("left at the first channel should hold the focus: %q, %v", next, ok)
	}
	if next, ok := h.retroStepFrom(h.dyn.tiles[5].ID, 5, FocusRight); !ok || next != h.dyn.tiles[5].ID {
		t.Fatalf("right at the last channel should hold the focus: %q, %v", next, ok)
	}
	for _, direction := range []FocusDirection{FocusUp, FocusDown} {
		if _, ok := h.retroStepFrom(h.dyn.tiles[2].ID, 2, direction); ok {
			t.Errorf("direction %v should leave the body", direction)
		}
	}
}
