package main

import "testing"

func TestPlatformStylePresetsAndAliases(t *testing.T) {
	want := map[string]struct {
		style   string
		palette string
	}{
		"convert-ios":     {homeCarouselIOS, "ioslight"},
		"convert-android": {homeCarouselAndroid, "androidlight"},
		"convert-ps4":     {homeCarouselPS4, "ps4"},
	}
	for id, w := range want {
		p := GetThemePreset(id)
		if p.Arrangement != homeArrangementCarousel || p.CarouselStyle != w.style {
			t.Errorf("%s: arrangement %q, style %q", id, p.Arrangement, p.CarouselStyle)
		}
		if got := normalizeCarouselStyle(p.CarouselStyle); got != w.style {
			t.Errorf("%s: normalized style %q, want %q", id, got, w.style)
		}
		colour := GetThemePreset(w.palette)
		if colour.Kind != themeKindColour || colour.Arrangement != "" || colour.CarouselStyle != "" {
			t.Errorf("%s palette unexpectedly changes Home: %+v", w.palette, colour)
		}
	}

	aliases := map[string]string{
		"ios":      homeCarouselIOS,
		"iphone":   homeCarouselIOS,
		"android":  homeCarouselAndroid,
		"material": homeCarouselAndroid,
		"pixel":    homeCarouselAndroid,
		"shelf":    homeCarouselPS4,
		"ps4":      homeCarouselPS4,
	}
	for in, want := range aliases {
		if got := normalizeCarouselStyle(in); got != want {
			t.Errorf("normalizeCarouselStyle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMobileHomeKeepsItsVisibleTilesOnScreen(t *testing.T) {
	previous := homeConsoleLook.carousel
	previousPage := homeMobile.page
	defer func() {
		homeConsoleLook.carousel = previous
		homeMobile.page = previousPage
	}()
	for _, style := range []string{homeCarouselIOS, homeCarouselAndroid} {
		homeConsoleLook.carousel = style
		spec := homeMobileSpecFor(style)
		focus := spec.dockN(40) + spec.perPage()
		for _, size := range [][2]int32{{1280, 720}, {1024, 768}} {
			h := retroTestLayout(size[0], size[1], 40, focus)
			homeMobile.page = 0
			minY := int32(148) * h.Height / HomeBaseHeight
			maxY := int32(650) * h.Height / HomeBaseHeight
			shown := 0
			for i := range h.dyn.tiles {
				r, ok := h.mobileTileRect(i)
				if !ok {
					continue
				}
				shown++
				if r.W <= 0 || r.H <= 0 || r.X < 0 || r.X+r.W > h.Width || r.Y < minY || r.Y+r.H >= maxY {
					t.Errorf("%s %dx%d tile %d escaped the body: %+v", style, h.Width, h.Height, i, r)
				}
			}
			if shown < spec.dockN(40)+spec.perPage() {
				t.Errorf("%s %dx%d shows %d tiles, want the dock and a full page", style, h.Width, h.Height, shown)
			}
			// A dock tile is always on screen, whichever page the grid shows.
			h.dyn.carIdx = focus + spec.perPage()
			homeMobile.page = 2
			if _, ok := h.mobileTileRect(0); !ok {
				t.Errorf("%s: dock tile disappeared on page 2", style)
			}
		}
	}
}

func TestMobileHomeNavigationPagesAndDock(t *testing.T) {
	previous := homeConsoleLook.carousel
	previousPage := homeMobile.page
	defer func() {
		homeConsoleLook.carousel = previous
		homeMobile.page = previousPage
	}()
	homeConsoleLook.carousel = homeCarouselIOS
	h := retroTestLayout(1280, 720, 24, 4)
	homeMobile.page = 0
	// The iOS grid is 4 columns by 3 rows: tiles 4..15 are page 0.
	if next, ok := h.mobileStepFrom(h.dyn.tiles[4].ID, 4, FocusRight); !ok || next != h.dyn.tiles[5].ID {
		t.Fatalf("right did not move along the row: %q, %v", next, ok)
	}
	if next, ok := h.mobileStepFrom(h.dyn.tiles[6].ID, 6, FocusDown); !ok || next != h.dyn.tiles[10].ID {
		t.Fatalf("down did not move down a column: %q, %v", next, ok)
	}
	// Down from the last grid row reaches the dock.
	if next, ok := h.mobileStepFrom(h.dyn.tiles[14].ID, 14, FocusDown); !ok || next != h.dyn.tiles[2].ID {
		t.Fatalf("down from the last row did not reach the dock: %q, %v", next, ok)
	}
	// Down from the dock leaves the body for the footer.
	if _, ok := h.mobileStepFrom(h.dyn.tiles[3].ID, 3, FocusDown); ok {
		t.Fatal("down from the dock should reach the footer")
	}
	// Up from the dock returns to the last row.
	if next, ok := h.mobileStepFrom(h.dyn.tiles[3].ID, 3, FocusUp); !ok || next != h.dyn.tiles[15].ID {
		t.Fatalf("up from the dock did not return to the last row: %q, %v", next, ok)
	}
	// The last tile of a page pages forward; the first pages back.
	if next, ok := h.mobileStepFrom(h.dyn.tiles[15].ID, 15, FocusRight); !ok || next != h.dyn.tiles[16].ID {
		t.Fatalf("right at the page edge did not page forward: %q, %v", next, ok)
	}
	if next, ok := h.mobileStepFrom(h.dyn.tiles[16].ID, 16, FocusLeft); !ok || next != h.dyn.tiles[15].ID {
		t.Fatalf("left at the page edge did not page back: %q, %v", next, ok)
	}
	// Up from the top row leaves the body for the header band.
	if _, ok := h.mobileStepFrom(h.dyn.tiles[4].ID, 4, FocusUp); ok {
		t.Fatal("up from the top row should reach the header")
	}
}

func TestPS4StyleKeepsTheShelfAnchorWithoutTheTitleGap(t *testing.T) {
	previous := homeConsoleLook.carousel
	defer func() { homeConsoleLook.carousel = previous }()
	homeConsoleLook.carousel = homeCarouselPS4
	h := retroTestLayout(1280, 720, 8, 3)
	got, ok := h.carStyleRect(3, 0)
	if !ok {
		t.Fatal("the focused PS4 tile has no rect")
	}
	want := h.carDesignRect(homeShelfGeom(0))
	if got != want {
		t.Fatalf("PS4 focused tile = %+v, want the shelf anchor %+v", got, want)
	}
	if homeConsoleLook.carousel == homeCarouselShelf {
		t.Fatal("PS4 should not report the bare shelf style")
	}
	// The console's information strip carries the name, so the row drops the
	// shelf's title gap: the next tile starts one gap beside the focused one.
	next, ok := h.carStyleRect(1, 1)
	if !ok {
		t.Fatal("the tile beside the PS4 focus has no rect")
	}
	if wantNext := h.carDesignRect(homePS4Geom(1)); next != wantNext {
		t.Fatalf("PS4 neighbour = %+v, want %+v", next, wantNext)
	}
	gap := scaleX(int32(homeShelfGap), h.Width)
	if next.X < got.X+got.W+gap-2 || next.X > got.X+got.W+gap+2 {
		t.Fatalf("PS4 neighbour starts at %d, want beside the focused tile (+%d)", next.X, gap)
	}
	if next == h.carDesignRect(homeShelfGeom(1)) {
		t.Fatal("PS4 still leaves the shelf's title gap")
	}
}
