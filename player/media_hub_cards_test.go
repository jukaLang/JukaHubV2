package main

// media_hub_cards_test.go — the card's one muted line: it must say everything
// the card knows in the room it has, and fall back to a complete shorter
// wording rather than be cut mid-fact ("1h 5…", "1.2M…").

import (
	"testing"
)

// mediaCardTestTextW is the width mediaDrawCard gives a card's title and meta:
// the artwork's width less its two pixels of side inset.
func mediaCardTestTextW(cardW int32) int32 {
	return cardW - 2*mediaCardPad - 4
}

// mediaCardTestFit fails if the line the card would draw does not fit.
func mediaCardTestFit(t *testing.T, where string, card *mediaCard, textW int32) {
	t.Helper()
	font := FontForRole(&Config{}, TypeCaption)
	if font == nil {
		t.Fatal("the caption font did not load")
	}
	line := mediaCardLine(card, font, textW)
	if !textFitsWidth(font, line, textW) {
		t.Errorf("%s: card %q draws %q at %dpx, which the card cannot hold", where, card.title, line, textW)
	}
}

// TestMediaCardLineChoosesACompleteShorterWording checks the fallback: the
// card keeps its full line where it fits, and says the same thing in fewer
// glyphs where it does not.
func TestMediaCardLineChoosesACompleteShorterWording(t *testing.T) {
	legibleTestInitFonts(t)
	font := FontForRole(&Config{}, TypeCaption)
	if font == nil {
		t.Fatal("the caption font did not load")
	}
	card := mediaCard{title: "How the transistor works", meta: "Technology Connections · 1.2M views",
		metaShort: "Technology Connections"}
	fullW, _ := measureText(font, card.meta)
	shortW, _ := measureText(font, card.metaShort)
	if shortW+2 >= fullW {
		t.Fatalf("the test needs a shorter second wording: %d vs %d", shortW, fullW)
	}
	if got := mediaCardLine(&card, font, fullW+2); got != card.meta {
		t.Fatalf("with room the card drew %q, want its full line %q", got, card.meta)
	}
	if got := mediaCardLine(&card, font, shortW+2); got != card.metaShort {
		t.Fatalf("without room the card drew %q, want %q", got, card.metaShort)
	}

	// A card with no shorter wording is left for the ellipsize to cut — the
	// fallback must never invent a line that says something else.
	plain := mediaCard{title: "Short", meta: "Someone · 12 views"}
	if got := mediaCardLine(&plain, font, 40); got != plain.meta {
		t.Fatalf("a card with no shorter wording drew %q, want %q", got, plain.meta)
	}
}

// TestMediaCardTitleWrapsToTwoLines: a long title fills two lines that fit
// the card, a short one stays on one line, and the wrap is reused between
// frames instead of running again.
func TestMediaCardTitleWrapsToTwoLines(t *testing.T) {
	legibleTestInitFonts(t)
	font := FontForRole(&Config{}, TypeLabel)
	if font == nil {
		t.Fatal("the label font did not load")
	}
	short := mediaCard{title: "Short title"}
	if lines := mediaCardTitleLines(&short, font, 220); len(lines) != 1 || lines[0] != "Short title" {
		t.Errorf("short title lines = %q, want one line", lines)
	}
	long := mediaCard{title: "A very long title that keeps going about a machine and how it works"}
	lines := mediaCardTitleLines(&long, font, 220)
	if len(lines) != 2 {
		t.Fatalf("long title lines = %q, want 2", lines)
	}
	for _, line := range lines {
		if !textFitsWidth(font, line, 220) {
			t.Errorf("title line %q does not fit 220px", line)
		}
	}
	again := mediaCardTitleLines(&long, font, 220)
	if len(again) != 2 || &again[0] != &lines[0] {
		t.Error("the wrapped title was not reused between frames")
	}
}

// TestMlibShowCardKeepsItsRuntimeWhenNarrow checks the show card's narrow
// wording: the runtime and both counts survive in fewer glyphs.
func TestMlibShowCardKeepsItsRuntimeWhenNarrow(t *testing.T) {
	legibleTestInitFonts(t)
	m := mlibContentModel()
	show := mlibGroupCard(m.shows[0], mlibCardShow)
	if want := "2 episodes · 1h 30m"; show.meta != want {
		t.Fatalf("show card meta = %q, want %q", show.meta, want)
	}
	if want := "2 eps · 1h 30m"; show.metaShort != want {
		t.Fatalf("show card short meta = %q, want %q", show.metaShort, want)
	}
	// The narrow card draws the short form, and it still names the runtime.
	font := FontForRole(&Config{}, TypeCaption)
	shortW, _ := measureText(font, show.metaShort)
	fullW, _ := measureText(font, show.meta)
	if shortW >= fullW {
		t.Fatalf("the narrow wording is not narrower: %d vs %d", shortW, fullW)
	}
	narrow := shortW + 4
	if line := mediaCardLine(&show, font, narrow); line != show.metaShort {
		t.Fatalf("narrow card drew %q at %dpx, want %q", line, narrow, show.metaShort)
	}
	if !textFitsWidth(font, show.metaShort, narrow) {
		t.Fatalf("the narrow wording itself does not fit %dpx", narrow)
	}
}

// mediaPublishModelForTest makes m the library the screen draws, and puts the
// previous one back when the test ends.
func mediaPublishModelForTest(t *testing.T, m *mlibModel) {
	t.Helper()
	oldModel, oldGen := mlibCurrentModel(), mlibGen()
	mlibState.mu.Lock()
	mlibState.gen++
	m.gen = mlibState.gen
	mlibState.model = m
	mlibState.mu.Unlock()
	t.Cleanup(func() {
		mlibState.mu.Lock()
		mlibState.model, mlibState.gen = oldModel, oldGen
		mlibState.mu.Unlock()
	})
}

// mediaHubTestLibraryModel is a library of every card kind the Library draws:
// films (one part-watched, one finished), shows with episodes (one part-watched,
// one finished), an album with songs (one of them unprobed) and an untagged
// film.
func mediaHubTestLibraryModel() *mlibModel {
	items := []mlibItem{
		{Path: "C:/Movies/Heat.mkv", Title: "Heat", Video: true, Year: 1995, Duration: 170 * 60, Added: 12},
		{Path: "C:/Movies/Blade Runner 2049.mkv", Title: "Blade Runner 2049", Video: true, Year: 2017, Duration: 164 * 60, Added: 11},
		{Path: "C:/Movies/Home Video.mp4", Title: "Home Video", Video: true, Added: 10},
		{Path: "C:/TV/The Wire/S01E01.mkv", Title: "The Target", Video: true, Show: "The Wire", Season: 1, Episode: 1, Duration: 59 * 60, Added: 9},
		{Path: "C:/TV/The Wire/S02E05.mkv", Title: "Undertow", Video: true, Show: "The Wire", Season: 2, Episode: 5, Duration: 58 * 60, Added: 8},
		{Path: "C:/TV/Chernobyl/S01E01.mkv", Title: "1:23:45", Video: true, Show: "Chernobyl", Season: 1, Episode: 1, Duration: 65 * 60, Added: 7},
		{Path: "C:/Music/Alice/Blue/01.flac", Title: "One", Artist: "Alice", Album: "Blue", Track: 1, Duration: 300, Added: 6},
		{Path: "C:/Music/Alice/Blue/02.flac", Title: "Two", Artist: "Alice", Album: "Blue", Track: 2, Duration: 200, Added: 5},
		{Path: "C:/Music/Alice/Blue/03.flac", Title: "Three", Artist: "Alice", Album: "Blue", Track: 3, Added: 4},
	}
	items[0].Position = 40 * 60
	items[4].Position = 20 * 60
	// A finished film says "Watched" instead of its length, and a finished
	// episode inside its show adds the word to its place.
	items[1].Position, items[1].Played = items[1].Duration, 11
	items[3].Position, items[3].Played = items[3].Duration, 10
	return mlibBuildModel(items, nil)
}

// TestMediaHubSectionLinesFitCards renders no pixels: it builds every section's
// cards with the real builders at the narrowest and widest canvases the hub
// lays out, and checks each card's line fits the width mediaDrawCard gives it.
// This is the regression for the show runtime and the view count being cut
// mid-fact on a compact card.
func TestMediaHubSectionLinesFitCards(t *testing.T) {
	legibleTestInitFonts(t)
	cfg := &Config{Scenes: []SceneConfig{{Name: mediaHubSceneName}}}
	cfg.Variables.Custom = map[string]interface{}{}
	cfg.Variables.Custom[mediaTrendingVar] = []VideoInfo{
		{Title: "How the transistor really works", Uploader: "Technology Connections", ViewCount: 1240000, Duration: 1265, URL: "https://example.com/a"},
		{Title: "The fastest way to cook a steak", Uploader: "Kenji", ViewCount: 84000, Duration: 3725, URL: "https://example.com/b"},
		{Title: "A very long title that keeps going about a machine", Uploader: "Practical Engineering", ViewCount: 2400000, Duration: 900, URL: "https://example.com/c"},
		{Title: "No metadata at all", URL: "https://example.com/d"},
	}
	mediaPublishModelForTest(t, mediaHubTestLibraryModel())

	oldFilms := mtv.films
	mtv.films = make([]mtvList, len(freeFilmShelves))
	for i := range mtv.films {
		mtv.films[i] = mtvList{total: 240, cards: mtvFilmCards([]freeFilm{
			{ID: "metropolis", Title: "Metropolis", Year: 1927, Duration: 9180},
			{ID: "night_of_the_living_dead", Title: "Night of the Living Dead", Year: 1968, Duration: 5760},
			{ID: "nosferatu", Title: "Nosferatu", Year: 1922},
		})}
	}
	t.Cleanup(func() { mtv.films = oldFilms })

	oldW, oldH := screenWidth, screenHeight
	oldNav, oldMtvNav := mlibNav, mtvNav
	t.Cleanup(func() {
		screenWidth, screenHeight = oldW, oldH
		mlibNav, mtvNav = oldNav, oldMtvNav
	})
	mlibNav.stack, mtvNav.stack = nil, nil

	for _, canvas := range []struct {
		name          string
		width, height int32
	}{{"compact", 1024, 768}, {"wide", 1920, 1080}} {
		screenWidth, screenHeight = canvas.width, canvas.height
		rowW := mediaCardTestTextW(mediaRowCardW())
		layout := mediaHubComputeLayout(cfg, 0)
		cols := mediaHubGridColumns(false)
		gridW := mediaCardTestTextW((layout.content.W - int32(cols-1)*mediaCardGap) / int32(cols))

		sections := []struct {
			name string
			rows []mediaRow
		}{
			{"library", mediaHubBuildLibraryRows(nil)},
			{"for you", mediaHubBuildRows(cfg, mediaNewCardContext(), nil)},
			{"movies & tv", mtvBuildRows(nil)},
		}
		for _, sec := range sections {
			if len(sec.rows) == 0 {
				t.Fatalf("%s at %s: no rows", canvas.name, sec.name)
			}
			for _, row := range sec.rows {
				for i := range row.cards {
					mediaCardTestFit(t, canvas.name+" "+sec.name+" / "+row.title, &row.cards[i], rowW)
				}
			}
		}

		grid := mediaHubBuildGrid(cfg, mediaNewCardContext(), mediaTabTrending)
		if len(grid) == 0 {
			t.Fatalf("%s: the Trending grid is empty", canvas.name)
		}
		for i := range grid {
			mediaCardTestFit(t, canvas.name+" trending grid", &grid[i], gridW)
		}

		// An open show or album is the same grid, so its cards have the same
		// room: check the "Watched" line of an episode and the track line of a
		// song there too.
		m := mlibCurrentModel()
		if m == nil || len(m.shows) == 0 || len(m.albums) == 0 {
			t.Fatalf("%s: the library model was not published", canvas.name)
		}
		drills := []struct {
			name  string
			cards []mediaCard
		}{
			{"show list", mlibDrillCards(mlibDrill{kind: mlibCardShow, key: m.shows[0].key})},
			{"album list", mlibDrillCards(mlibDrill{kind: mlibCardAlbum, key: m.albums[0].key})},
			{"all films", mlibDrillCards(mlibDrill{kind: mlibCardAllMovies})},
		}
		for _, d := range drills {
			if len(d.cards) == 0 {
				t.Fatalf("%s: the %s is empty", canvas.name, d.name)
			}
			for i := range d.cards {
				mediaCardTestFit(t, canvas.name+" "+d.name, &d.cards[i], gridW)
			}
		}
	}
}
