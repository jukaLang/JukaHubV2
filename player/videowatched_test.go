package main

// videowatched_test.go — Continue watching's pure parts: the saved place the
// row reports, and what a press would do with it.

import "testing"

// recentList is the recent store the Continue row reads.
func recentList() []FavoriteItem {
	return []FavoriteItem{
		{Type: "video", Data: VideoInfo{URL: "https://www.youtube.com/watch?v=a", Duration: 600, Position: 90}},
		{Type: "video", Data: VideoInfo{URL: "https://www.youtube.com/watch?v=done", Duration: 600, Position: 590}},
		{Type: "video", Data: VideoInfo{URL: "https://www.youtube.com/watch?v=start", Duration: 600, Position: 0}},
		{Type: "podcast", Data: VideoInfo{URL: "https://example.com/ep", Duration: 600, Position: 60}},
		{Type: "video", Data: VideoInfo{URL: "/media/card/film.mp4", Position: 30}},
	}
}

// TestRecentResumePosition: only a video with a place partway in has one; a
// finished video, one never started, another kind of item and another URL do
// not.
func TestRecentResumePosition(t *testing.T) {
	recent := recentList()
	cases := []struct {
		url  string
		want float64
	}{
		{"https://www.youtube.com/watch?v=a", 90},
		{"  https://www.youtube.com/watch?v=a  ", 90},
		{"/media/card/film.mp4", 30},
		{"https://www.youtube.com/watch?v=done", 0},
		{"https://www.youtube.com/watch?v=start", 0},
		{"https://example.com/ep", 0},
		{"https://www.youtube.com/watch?v=missing", 0},
		{"", 0},
	}
	for _, c := range cases {
		if got := recentResumePosition(recent, c.url); got != c.want {
			t.Errorf("%q = %v, want %v", c.url, got, c.want)
		}
	}
}

// TestVideoClearContinueWatchingDropsTheMediaRow drives the removal the sheet's
// row runs (videoClearContinueWatchingFor) through the real writer and the real
// reader: updateRecentPosition writes the place, favoritesInProgress is what
// the Media screen's Continue row is built from.
func TestVideoClearContinueWatchingDropsTheMediaRow(t *testing.T) {
	prevConfig, prevCache := appConfig, userConfigCache
	defer func() { appConfig, userConfigCache = prevConfig, prevCache }()
	appConfig = &Config{}
	// A cache that is not nil, so the save path of homePersistFavorites takes
	// the debounced writer; the test binary turns those writes off.
	userConfigCache = &UserConfig{Variables: UserVariables{Custom: map[string]interface{}{}}}

	const page = "https://www.youtube.com/watch?v=abc12345678"
	favoritesMutex.Lock()
	saved := favoritesStore
	favoritesStore.Recent = []FavoriteItem{{
		Type: "video",
		Data: VideoInfo{Title: "Half watched", URL: page, Duration: 600, Position: 120},
	}}
	favoritesMutex.Unlock()
	defer func() {
		favoritesMutex.Lock()
		favoritesStore = saved
		favoritesMutex.Unlock()
	}()

	if got := favoritesInProgress(favoritesSnapshot().Recent); len(got) != 1 {
		t.Fatalf("the Continue row should list the video first: %+v", got)
	}
	if !videoClearContinueWatchingFor(page) {
		t.Fatal("the removal answered false for a video with a saved place")
	}
	if got := favoritesInProgress(favoritesSnapshot().Recent); len(got) != 0 {
		t.Fatalf("the Continue row still lists the video: %+v", got)
	}
	if recentResumePositionFor(page) != 0 {
		t.Fatal("the saved place was not cleared")
	}
	if videoClearContinueWatchingFor(page) {
		t.Fatal("a second press should find nothing to remove")
	}
	if videoClearContinueWatchingFor("") {
		t.Fatal("an empty page answered true")
	}
}

// TestVideoContinueRowValue: the row offers Remove only while there is a place
// to forget, and says so plainly otherwise.
func TestVideoContinueRowValue(t *testing.T) {
	if got := videoContinueRowValue(90); got != "Remove" {
		t.Errorf("with a saved place = %q", got)
	}
	if got := videoContinueRowValue(0); got != "Not in list" {
		t.Errorf("without one = %q", got)
	}
	if got := videoContinueRowLabel(0); got != "Continue watching: Not in list" {
		t.Errorf("label = %q", got)
	}
	// Both hints are a sentence, not an empty line under a selected row.
	if videoContinueRowSummary(90) == "" || videoContinueRowSummary(0) == "" {
		t.Error("a hint is empty")
	}
}
