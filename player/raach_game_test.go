package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// raGameTestFixture is the documented answer shape: Achievements keyed by id,
// entries out of display order, one earned in hardcore, one with negative
// points, one duplicate id (whose title wins nothing) and one with no title.
const raGameTestFixture = `{
  "ID": 14402,
  "Title": " Dragster ",
  "ConsoleName": "Atari 2600",
  "NumAchievements": 3,
  "NumAwardedToUser": 1,
  "NumAwardedToUserHardcore": 1,
  "UserCompletion": "33.00%",
  "Achievements": {
    "9":  {"ID": 9,  "Title": "That Was Easy", "Description": "Complete the first act", "Points": 3, "DisplayOrder": 2, "type": "progression", "DateEarned": "2016-03-12 17:47:29", "DateEarnedHardcore": "2016-03-12 17:47:29"},
    "10": {"ID": 10, "Title": "Speed Run", "Description": "", "Points": -5, "DisplayOrder": 1},
    "11": {"ID": 10, "Title": "Duplicate", "Points": 1, "DisplayOrder": 3},
    "12": {"ID": 12, "Title": "   ", "Points": 1, "DisplayOrder": 4}
  }
}`

func TestRAParseGameInfoKeepsOrderAndProgress(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	info, err := raParseGameInfo([]byte(raGameTestFixture), 14402, now)
	if err != nil {
		t.Fatalf("a valid answer was refused: %v", err)
	}
	if info.GameID != 14402 || info.Title != "Dragster" || info.ConsoleName != "Atari 2600" {
		t.Fatalf("the game's own fields were not kept: %+v", info)
	}
	if info.FetchedAt != now.Unix() {
		t.Fatalf("the fetch time was not stamped: %d", info.FetchedAt)
	}
	if len(info.Achievements) != 2 {
		t.Fatalf("duplicate, untitled entries should be dropped: %+v", info.Achievements)
	}
	if info.Achievements[0].ID != 10 || info.Achievements[1].ID != 9 {
		t.Fatalf("the display order was not kept: %+v", info.Achievements)
	}
	if got := info.Achievements[0].Points; got != 0 {
		t.Fatalf("a negative point value should clamp to 0, got %d", got)
	}
	if got := info.awarded(); got != 1 {
		t.Fatalf("earned achievements counted %d, want 1", got)
	}
	if got := info.awardedHardcore(); got != 1 {
		t.Fatalf("hardcore achievements counted %d, want 1", got)
	}
	if got := raGameProgressLine(info); got != "1 of 2 achievements · 50%" {
		t.Fatalf("progress line %q", got)
	}
	if got := raGameEarnedText(info.Achievements[1]); got != "Hardcore 2016-03-12 17:47:29" {
		t.Fatalf("an earned achievement's state line: %q", got)
	}
	if got := raGameEarnedText(info.Achievements[0]); got != "Not earned" {
		t.Fatalf("an unearned achievement's state line: %q", got)
	}
}

func TestRAParseGameInfoAcceptsTheArrayShape(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	answer := `{"ID": 7, "Title": "Array Game", "Achievements": [
		{"ID": 2, "Title": "Second", "DisplayOrder": 2},
		{"ID": 1, "Title": "First", "DisplayOrder": 1}
	]}`
	info, err := raParseGameInfo([]byte(answer), 7, now)
	if err != nil {
		t.Fatalf("the array shape RAWeb also returns was refused: %v", err)
	}
	if len(info.Achievements) != 2 || info.Achievements[0].Title != "First" || info.Achievements[1].Title != "Second" {
		t.Fatalf("the array shape was not ordered: %+v", info.Achievements)
	}
	if got := raGameProgressLine(info); got != "0 of 2 achievements · 0%" {
		t.Fatalf("progress line %q", got)
	}
}

func TestRAParseGameInfoRejectsBadAnswers(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		data string
	}{
		{"not json", "<html>"},
		{"no achievements", `{"ID": 1, "Title": "Nothing"}`},
		{"empty object", `{"ID": 1, "Achievements": {}}`},
		{"achievements are a number", `{"ID": 1, "Achievements": 5}`},
		{"only untitled entries", `{"ID": 1, "Achievements": {"1": {"ID": 1, "Title": ""}}}`},
	}
	for _, tc := range cases {
		if _, err := raParseGameInfo([]byte(tc.data), 1, now); err == nil {
			t.Errorf("%s: a bad answer was accepted", tc.name)
		}
	}
}

func TestRAGameCacheRoundTripAndBound(t *testing.T) {
	prev := raGameCachePathOverride
	raGameCachePathOverride = filepath.Join(t.TempDir(), "retroachievements-games.json")
	defer func() { raGameCachePathOverride = prev }()

	now := time.Now()
	first, err := raParseGameInfo([]byte(raGameTestFixture), 14402, now)
	if err != nil {
		t.Fatal(err)
	}
	raGameCachePut(first)
	got, ok := raGameCached(14402)
	if !ok {
		t.Fatal("the list just cached was not read back")
	}
	if got.Title != "Dragster" || len(got.Achievements) != 2 || got.awarded() != 1 {
		t.Fatalf("the cached list changed on the way through the file: %+v", got)
	}
	if !raGameFresh(got, now.Add(time.Hour)) {
		t.Error("an hour-old list should still be fresh")
	}
	if raGameFresh(got, now.Add(raGameCacheTTL+time.Minute)) {
		t.Error("a list older than the TTL should be refreshed")
	}

	// More games than the cache keeps: the oldest are dropped, not the newest.
	for i := 0; i < raGameCacheMax+3; i++ {
		raGameCachePut(raGameAchievements{
			GameID:       1000 + i,
			Title:        "Game",
			Achievements: []raGameAchievement{{ID: 1, Title: "One"}},
			FetchedAt:    now.Add(time.Duration(i) * time.Minute).Unix(),
		})
	}
	games := raGameCacheRead()
	if len(games) != raGameCacheMax {
		t.Fatalf("the cache holds %d games, want %d", len(games), raGameCacheMax)
	}
	if _, ok := games[1000]; ok {
		t.Error("the oldest game should have been dropped")
	}
	if _, ok := games[1000+raGameCacheMax+2]; !ok {
		t.Error("the newest game should have been kept")
	}
}

func TestRAGameCacheIgnoresBrokenFiles(t *testing.T) {
	prev := raGameCachePathOverride
	path := filepath.Join(t.TempDir(), "retroachievements-games.json")
	raGameCachePathOverride = path
	defer func() { raGameCachePathOverride = prev }()

	for _, content := range []string{
		"{",
		`{"version": 99, "games": {"1": {"gameId": 1, "achievements": [{"ID": 1, "Title": "One"}]}}}`,
		`{"version": 1, "games": {"not-a-number": {"achievements": [{"ID": 1, "Title": "One"}]}}}`,
		`{"version": 1, "games": {"1": {"achievements": [{"ID": 0, "Title": ""}]}}}`,
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if games := raGameCacheRead(); len(games) != 0 {
			t.Errorf("a broken cache was read as %d games: %s", len(games), content)
		}
	}

	// A hand-edited cache gets the same validation as an API answer.
	edited := `{"version": 1, "games": {"5": {"gameId": 5, "title": "Edited", "achievements": [
		{"ID": 2, "Title": "Second", "Points": -4, "DisplayOrder": 2},
		{"ID": 1, "Title": "First", "Points": 2, "DisplayOrder": 1}
	]}}}`
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	info, ok := raGameCached(5)
	if !ok {
		t.Fatal("a valid edited cache was refused")
	}
	if len(info.Achievements) != 2 || info.Achievements[0].Title != "First" || info.Achievements[1].Points != 0 {
		t.Fatalf("the edited cache was not sanitised: %+v", info)
	}
}
