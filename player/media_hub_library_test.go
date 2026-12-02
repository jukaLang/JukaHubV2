package main

import (
	"strings"
	"testing"
)

// TestMlibSpanText checks the card's short length wording and that an unknown
// length writes nothing at all (so no stray "0 min" or dangling separator).
func TestMlibSpanText(t *testing.T) {
	cases := []struct {
		name    string
		seconds float64
		want    string
	}{
		{"unknown", 0, ""},
		{"negative", -90, ""},
		{"a few seconds", 20, "1 min"},
		{"minutes", 48 * 60, "48 min"},
		{"just under an hour", 59*60 + 29, "59 min"},
		{"an hour", 3600, "1h"},
		{"hours and minutes", 112 * 60, "1h 52m"},
		{"many hours", 18 * 3600, "18h"},
	}
	for _, c := range cases {
		if got := mlibSpanText(c.seconds); got != c.want {
			t.Fatalf("%s: mlibSpanText(%v) = %q, want %q", c.name, c.seconds, got, c.want)
		}
	}
}

// TestMlibLeftText checks only a part-watched film with a known length is told
// how much is left.
func TestMlibLeftText(t *testing.T) {
	cases := []struct {
		name     string
		pos, dur float64
		want     string
	}{
		{"not started", 0, 3600, ""},
		{"unknown length", 300, 0, ""},
		{"nearly finished", 3590, 3600, ""},
		{"in progress", 900, 3600, "45 min left"},
		{"just started", 30, 3600, "1h left"},
	}
	for _, c := range cases {
		if got := mlibLeftText(c.pos, c.dur); got != c.want {
			t.Fatalf("%s: mlibLeftText(%v, %v) = %q, want %q", c.name, c.pos, c.dur, got, c.want)
		}
	}
}

// TestMlibJoinSkipsEmptyParts checks the separators never dangle: a film with
// no year and no probed length still reads "Movie".
func TestMlibJoinSkipsEmptyParts(t *testing.T) {
	if got := mlibJoin("Movie", "", ""); got != "Movie" {
		t.Fatalf("join with empty parts = %q, want %q", got, "Movie")
	}
	if got := mlibJoin("", "", "1h 52m"); got != "1h 52m" {
		t.Fatalf("join with a leading empty part = %q, want %q", got, "1h 52m")
	}
	if got := mlibJoin("Movie", "2021", "1h 52m"); got != "Movie · 2021 · 1h 52m" {
		t.Fatalf("join = %q", got)
	}
}

// TestMlibItemMetaCarriesRuntimeAndProgress checks the card line: a film's
// length, the time left on one that was started, an episode's place, and a
// song's artist.
func TestMlibItemMetaCarriesRuntimeAndProgress(t *testing.T) {
	movie := mlibItem{Video: true, Title: "Heat", Year: 1995, Duration: 170 * 60}
	if got, want := mlibItemMeta(movie, false), "Movie · 1995 · 2h 50m"; got != want {
		t.Fatalf("movie meta = %q, want %q", got, want)
	}

	started := movie
	started.Position = 34 * 60
	if got, want := mlibItemMeta(started, false), "Movie · 1995 · 2h 16m left"; got != want {
		t.Fatalf("started film meta = %q, want %q", got, want)
	}

	unknown := mlibItem{Video: true, Title: "Home video"}
	if got, want := mlibItemMeta(unknown, false), "Movie"; got != want {
		t.Fatalf("unknown film meta = %q, want %q", got, want)
	}

	episode := mlibItem{Video: true, Show: "The Wire", Season: 2, Episode: 5, Duration: 55 * 60}
	if got, want := mlibItemMeta(episode, false), "The Wire · S2 E5 · 55 min"; got != want {
		t.Fatalf("episode meta = %q, want %q", got, want)
	}
	// In a show the badge carries the length, so the line keeps the place only:
	// the row has no room for "… · 8 min left" before it is ellipsized.
	if got, want := mlibItemMeta(episode, true), "Season 2 · Episode 5"; got != want {
		t.Fatalf("episode in a show = %q, want %q", got, want)
	}
	episode.Position = 47 * 60
	if got, want := mlibItemMeta(episode, true), "Season 2 · Episode 5"; got != want {
		t.Fatalf("started episode in a show = %q, want %q", got, want)
	}
	if got, want := mlibItemMeta(episode, false), "The Wire · S2 E5 · 8 min left"; got != want {
		t.Fatalf("started episode outside a show = %q, want %q", got, want)
	}

	song := mlibItem{Artist: "Alice", Album: "Blue", Track: 3, Duration: 200}
	if got, want := mlibItemMeta(song, true), "Track 3"; got != want {
		t.Fatalf("song in an album = %q, want %q", got, want)
	}
	// A song with no track number falls back to its artist, even in the list.
	untracked := song
	untracked.Track = 0
	if got, want := mlibItemMeta(untracked, true), "Alice"; got != want {
		t.Fatalf("song with no track number = %q, want %q", got, want)
	}
	if got, want := mlibItemMeta(song, false), "Alice · Blue"; got != want {
		t.Fatalf("song meta = %q, want %q", got, want)
	}

	untagged := mlibItem{Path: "C:/Music/a.flac"}
	if got, want := mlibItemMeta(untagged, false), "Unknown artist · Unknown album"; got != want {
		t.Fatalf("untagged song = %q, want %q", got, want)
	}
}

// TestMlibFinishedVideoSaysWatched checks a card says a video was watched when
// the index recorded it played to its end, and that it does not invent one: a
// film only stopped near its end keeps its length, and a half-watched one keeps
// the time left.
func TestMlibFinishedVideoSaysWatched(t *testing.T) {
	film := mlibItem{Video: true, Title: "Heat", Year: 1995, Duration: 170 * 60}
	finished := film
	finished.Position, finished.Played = 170*60, 1
	if got, want := mlibItemMeta(finished, false), "Movie · 1995 · Watched"; got != want {
		t.Fatalf("finished film meta = %q, want %q", got, want)
	}

	// Stopped inside the last minutes without a recorded play: not watched.
	stopped := film
	stopped.Position = 169 * 60
	if got, want := mlibItemMeta(stopped, false), "Movie · 1995 · 2h 50m"; got != want {
		t.Fatalf("film stopped at the end meta = %q, want %q", got, want)
	}

	// A half-watched film keeps what is left: that is more use than "Watched".
	half := film
	half.Position, half.Played = 20*60, 1
	if got, want := mlibItemMeta(half, false), "Movie · 1995 · 2h 30m left"; got != want {
		t.Fatalf("half-watched film meta = %q, want %q", got, want)
	}

	// Inside a show the badge carries the length and the bar the progress, so a
	// finished episode adds the word; outside one it takes the length's place.
	episode := mlibItem{Video: true, Show: "The Wire", Season: 2, Episode: 5, Duration: 55 * 60}
	episode.Position, episode.Played = 55*60, 1
	if got, want := mlibItemMeta(episode, true), "Season 2 · Episode 5 · Watched"; got != want {
		t.Fatalf("finished episode in a show = %q, want %q", got, want)
	}
	if got, want := mlibItemMeta(episode, false), "The Wire · S2 E5 · Watched"; got != want {
		t.Fatalf("finished episode outside a show = %q, want %q", got, want)
	}

	// A song is not "watched": only videos carry the play state.
	song := mlibItem{Artist: "Alice", Album: "Blue", Track: 3, Duration: 200, Played: 1}
	if got, want := mlibItemMeta(song, true), "Track 3"; got != want {
		t.Fatalf("played song in an album = %q, want %q", got, want)
	}
}

// mlibContentModel builds a small library: a two-episode show, a three-song
// album and a film.
func mlibContentModel() *mlibModel {
	items := []mlibItem{
		{Path: "C:/TV/Show/S01E01.mkv", Title: "Pilot", Video: true, Show: "Show", Season: 1, Episode: 1, Duration: 50 * 60, Added: 10},
		{Path: "C:/TV/Show/S01E02.mkv", Title: "Second", Video: true, Show: "Show", Season: 1, Episode: 2, Duration: 40 * 60, Added: 9},
		{Path: "C:/Movies/Film.mkv", Title: "Film", Video: true, Year: 2020, Duration: 100 * 60, Added: 8},
		{Path: "C:/Music/Alice/Blue/03.flac", Title: "Three", Artist: "Alice", Album: "Blue", Track: 3, Duration: 200, Added: 7},
		{Path: "C:/Music/Alice/Blue/01.flac", Title: "One", Artist: "Alice", Album: "Blue", Track: 1, Duration: 300, Added: 6},
		{Path: "C:/Music/Alice/Blue/02.flac", Title: "Two", Artist: "Alice", Album: "Blue", Track: 2, Added: 5},
	}
	return mlibBuildModel(items, nil)
}

// TestMlibGroupsSumKnownRuntimes checks the model totals a group's known
// durations and leaves out the files it has not probed.
func TestMlibGroupsSumKnownRuntimes(t *testing.T) {
	m := mlibContentModel()
	if len(m.shows) != 1 || len(m.albums) != 1 {
		t.Fatalf("model has %d shows and %d albums, want 1 and 1", len(m.shows), len(m.albums))
	}
	if got, want := m.shows[0].runtime, 90*60.0; got != want {
		t.Fatalf("show runtime = %v, want %v", got, want)
	}
	if got, want := m.albums[0].runtime, 500.0; got != want {
		t.Fatalf("album runtime = %v, want %v (the unprobed song must not count)", got, want)
	}
}

// TestMlibGroupCardsShowTheirRuntime checks the cards the Library draws say
// how long an album or a show takes.
func TestMlibGroupCardsShowTheirRuntime(t *testing.T) {
	m := mlibContentModel()
	album := mlibGroupCard(m.albums[0], mlibCardAlbum)
	if want := "Alice · 8 min · 3 songs"; album.meta != want {
		t.Fatalf("album card meta = %q, want %q", album.meta, want)
	}
	show := mlibGroupCard(m.shows[0], mlibCardShow)
	if want := "2 episodes · 1h 30m"; show.meta != want {
		t.Fatalf("show card meta = %q, want %q", show.meta, want)
	}

	// A group with nothing probed says only what it counts.
	m.albums[0].runtime = 0
	if got := mlibGroupCard(m.albums[0], mlibCardAlbum).meta; got != "Alice · 3 songs" {
		t.Fatalf("album card with no durations = %q", got)
	}
	m.shows[0].runtime = 0
	if got := mlibGroupCard(m.shows[0], mlibCardShow).meta; got != "2 episodes" {
		t.Fatalf("show card with no durations = %q", got)
	}
}

// TestMlibItemCardsCarryTheContent checks the cards built from the model: the
// film's year and length, a started film's remaining time, and an album song's
// artist and track.
func TestMlibItemCardsCarryTheContent(t *testing.T) {
	m := mlibContentModel()
	var film, song mediaCard
	for i := range m.items {
		switch m.items[i].Title {
		case "Film":
			film = mlibItemCard(m, i, false)
		case "One":
			song = mlibItemCard(m, i, true)
		}
	}
	if want := "Movie · 2020 · 1h 40m"; film.meta != want {
		t.Fatalf("film card meta = %q, want %q", film.meta, want)
	}
	if want := "1:40:00"; film.duration != want {
		t.Fatalf("film card badge = %q, want %q", film.duration, want)
	}
	if want := "Track 1"; song.meta != want {
		t.Fatalf("song card meta = %q, want %q", song.meta, want)
	}

	// Part-watched: the card says what is left and still draws its progress.
	m.items[m.byPath[dlPathKey("C:/Movies/Film.mkv")]].Position = 30 * 60
	idx := m.byPath[dlPathKey("C:/Movies/Film.mkv")]
	film = mlibItemCard(m, idx, false)
	if !strings.Contains(film.meta, "1h 10m left") {
		t.Fatalf("started film card meta = %q, want it to say 1h 10m left", film.meta)
	}
	if film.progress <= 0 {
		t.Fatal("a part-watched film card draws no progress")
	}
}
