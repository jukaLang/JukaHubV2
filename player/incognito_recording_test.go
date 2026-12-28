package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// incognitoConfig returns a *Config with Incognito mode turned on.
func incognitoConfig() *Config {
	return &Config{Variables: Variables{Custom: map[string]interface{}{"incognito": true}}}
}

// TestIncognitoBrowserHistoryNotRecorded proves browser history stays empty.
func TestIncognitoBrowserHistoryNotRecorded(t *testing.T) {
	browserState.mu.Lock()
	prevHistory := append([]string(nil), browserState.history...)
	prevIndex := browserState.index
	browserState.history = nil
	browserState.index = -1
	browserState.mu.Unlock()
	t.Cleanup(func() {
		browserState.mu.Lock()
		browserState.history = prevHistory
		browserState.index = prevIndex
		browserState.mu.Unlock()
	})

	prevApp := appConfig
	appConfig = incognitoConfig()
	t.Cleanup(func() { appConfig = prevApp })

	browserRecordURL("https://example.com/incognito-history")
	browserState.mu.Lock()
	n := len(browserState.history)
	browserState.mu.Unlock()
	if n != 0 {
		t.Fatalf("browser history recorded %d entries while incognito", n)
	}
}

// TestIncognitoBrowserBookmarksNotRecorded proves a page is not bookmarked.
func TestIncognitoBrowserBookmarksNotRecorded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "browser-bookmarks.json")
	t.Cleanup(browserBookmarksResetForTest(path))

	prevApp := appConfig
	appConfig = incognitoConfig()
	t.Cleanup(func() { appConfig = prevApp })

	if browserBookmarkAdd("https://example.com/incognito-bookmark", "Bookmark") {
		t.Fatal("browserBookmarkAdd reported a change while incognito")
	}
	if got := browserBookmarksCount(); got != 0 {
		t.Fatalf("browser bookmarks count = %d while incognito, want 0", got)
	}
}

// TestIncognitoVideoFavoritesNotRecorded proves a video is not favorited.
func TestIncognitoVideoFavoritesNotRecorded(t *testing.T) {
	favoritesMutex.Lock()
	prev := favoritesStore
	favoritesStore = FavoritesStore{}
	favoritesMutex.Unlock()
	t.Cleanup(func() {
		favoritesMutex.Lock()
		favoritesStore = prev
		favoritesMutex.Unlock()
	})

	prevApp := appConfig
	appConfig = incognitoConfig()
	t.Cleanup(func() { appConfig = prevApp })

	addFavoriteVideo(VideoInfo{WebpageURL: "https://example.com/incognito-video", Title: "Incognito video"})
	favoritesMutex.Lock()
	n := len(favoritesStore.Videos)
	favoritesMutex.Unlock()
	if n != 0 {
		t.Fatalf("video favorites recorded %d entries while incognito", n)
	}
}

// TestIncognitoRecentVideoNotRecorded proves a played video is not added to recents.
func TestIncognitoRecentVideoNotRecorded(t *testing.T) {
	favoritesMutex.Lock()
	prev := favoritesStore
	favoritesStore = FavoritesStore{}
	favoritesMutex.Unlock()
	t.Cleanup(func() {
		favoritesMutex.Lock()
		favoritesStore = prev
		favoritesMutex.Unlock()
	})

	prevApp := appConfig
	appConfig = incognitoConfig()
	t.Cleanup(func() { appConfig = prevApp })

	addRecentVideo(VideoInfo{WebpageURL: "https://example.com/incognito-recent-video", Title: "Incognito recent"})
	favoritesMutex.Lock()
	n := len(favoritesStore.Recent)
	favoritesMutex.Unlock()
	if n != 0 {
		t.Fatalf("recent videos recorded %d entries while incognito", n)
	}
}

// TestIncognitoRecentAudioNotRecorded proves a played track is not added to recents.
func TestIncognitoRecentAudioNotRecorded(t *testing.T) {
	favoritesMutex.Lock()
	prev := favoritesStore
	favoritesStore = FavoritesStore{}
	favoritesMutex.Unlock()
	t.Cleanup(func() {
		favoritesMutex.Lock()
		favoritesStore = prev
		favoritesMutex.Unlock()
	})

	prevApp := appConfig
	appConfig = incognitoConfig()
	t.Cleanup(func() { appConfig = prevApp })

	homeRecordRecentAudio("/music/incognito.mp3", "Incognito track")
	favoritesMutex.Lock()
	got := 0
	for _, it := range favoritesStore.Recent {
		if it.Type == "audio" {
			got++
		}
	}
	favoritesMutex.Unlock()
	if got != 0 {
		t.Fatalf("recent audio recorded %d entries while incognito", got)
	}
}

// TestIncognitoRecentGameNotRecorded proves a launched game is not added to recents.
func TestIncognitoRecentGameNotRecorded(t *testing.T) {
	resetGameRecentsState(t)
	gameRecentsFile = func() string { return "" }

	prevApp := appConfig
	appConfig = incognitoConfig()
	t.Cleanup(func() { appConfig = prevApp })

	recordGameRecent(libraryGame{Path: "/roms/NES/Incognito.nes", System: "NES", Title: "Incognito game"})
	if got := recentGames(); len(got) != 0 {
		t.Fatalf("game recents recorded %d entries while incognito: %+v", len(got), got)
	}
}

// TestIncognitoRecordPlayedNotRecorded proves a played key is not remembered.
func TestIncognitoRecordPlayedNotRecorded(t *testing.T) {
	prevApp := appConfig
	appConfig = incognitoConfig()
	t.Cleanup(func() { appConfig = prevApp })

	key := "incognito-record-played-test-key"
	recordPlayed(appConfig, key)
	if isRecentlyPlayed(key) {
		t.Fatalf("recordPlayed remembered %q while incognito", key)
	}
}

// TestIncognitoMediaRecentSearchNotRecorded proves a search is not remembered.
func TestIncognitoMediaRecentSearchNotRecorded(t *testing.T) {
	prevApp := appConfig
	appConfig = incognitoConfig()
	t.Cleanup(func() { appConfig = prevApp })

	prevRecent := mediaHub.recent
	mediaHub.recent = nil
	t.Cleanup(func() { mediaHub.recent = prevRecent })

	query := "incognito-media-search"
	mediaHubRememberSearch(appConfig, query)
	for _, q := range mediaHub.recent {
		if strings.EqualFold(q, query) {
			t.Fatalf("media recent search recorded %q while incognito", query)
		}
	}
	if _, ok := appConfig.Variables.Custom[mediaRecentSearchKey]; ok {
		t.Fatalf("media recent search was persisted while incognito")
	}
}

// TestIncognitoTVFavoritesNotRecorded proves a channel is not starred.
func TestIncognitoTVFavoritesNotRecorded(t *testing.T) {
	tvLib.mu.Lock()
	prevLib := tvLib
	tvLib.channels = []TVChannel{{Name: "CNN", URL: "http://example.com/cnn", Group: "News"}}
	tvLib.index = map[string]TVChannel{"http://example.com/cnn": {Name: "CNN", URL: "http://example.com/cnn", Group: "News"}}
	tvLib.category = ""
	tvLib.query = ""
	tvLib.favs = make(map[string]TVFavorite)
	tvLib.favsRead = true
	tvLib.countsValid = false
	tvLib.visible = 0
	tvLib.mu.Unlock()

	path := filepath.Join(t.TempDir(), "tvfavorites.json")
	prevPath := tvFavoritesFilePath
	tvFavoritesFilePath = func() string { return path }
	prevFocus := focusedFileIndex
	focusedFileIndex = 0

	t.Cleanup(func() {
		tvLib.mu.Lock()
		tvLib = prevLib
		tvLib.mu.Unlock()
		tvFavoritesFilePath = prevPath
		focusedFileIndex = prevFocus
	})

	prevApp := appConfig
	appConfig = incognitoConfig()
	t.Cleanup(func() { appConfig = prevApp })

	toggleTVFavorite()

	tvLib.mu.Lock()
	n := len(tvLib.favs)
	tvLib.mu.Unlock()
	if n != 0 {
		t.Fatalf("TV favorites recorded %d entries while incognito", n)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatalf("TV favorites file was written while incognito")
	}
}

)