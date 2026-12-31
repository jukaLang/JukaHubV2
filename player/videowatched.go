package main

// videowatched.go — the sheet's "Continue watching" row: forget the saved place
// of the video on screen, so it leaves the Media screen's Continue row instead
// of staying there until it is played to the end.
//
// The saved place is the resume point the player writes into the recent list
// (favorites.go, updateRecentPosition), which is also what Continue watching is
// built from (favoritesInProgress). Clearing it to 0 is the same write the end
// of a video makes, so there is one place the position lives and no second
// "watched" flag to keep in step with it.

import "strings"

// recentResumePosition is the saved place of url in the recent list, 0 when it
// has none: never started, already at its end, or played before.
func recentResumePosition(recent []FavoriteItem, url string) float64 {
	url = strings.TrimSpace(url)
	if url == "" {
		return 0
	}
	for _, it := range recent {
		if it.Type != "video" {
			continue
		}
		v, ok := it.Data.(VideoInfo)
		if !ok || strings.TrimSpace(v.GetURL()) != url {
			continue
		}
		if v.Position <= 0 {
			continue
		}
		if v.Duration > 0 && v.Position >= v.Duration*0.95 {
			continue
		}
		return v.Position
	}
	return 0
}

// recentResumePositionFor reads the saved place of url from the live store,
// without copying the list the way favoritesSnapshot does (the sheet asks for
// it on every frame it is open).
func recentResumePositionFor(url string) float64 {
	favoritesMutex.Lock()
	defer favoritesMutex.Unlock()
	return recentResumePosition(favoritesStore.Recent, url)
}

// videoContinueRowValue is the row's value: "Remove" while the video has a
// saved place to forget, "Not in list" when Continue watching does not show it.
func videoContinueRowValue(resume float64) string {
	if resume > 0 {
		return "Remove"
	}
	return "Not in list"
}

// videoContinueRowLabel is the row's text.
func videoContinueRowLabel(resume float64) string {
	return "Continue watching: " + videoContinueRowValue(resume)
}

// videoClearContinueWatching forgets the saved place of the video on screen
// and saves the list. It answers whether there was a place to forget, so the
// press can say so instead of pretending something changed.
func videoClearContinueWatching() bool {
	return videoClearContinueWatchingFor(videoCurrentPageURL())
}

// videoClearContinueWatchingFor is the same removal for one page, which is what
// the row calls with the page on screen. The write is updateRecentPosition's —
// the one the end of a video makes — so the Media screen's Continue row, which
// is built from that position (favoritesInProgress), drops the video at once.
func videoClearContinueWatchingFor(page string) bool {
	page = strings.TrimSpace(page)
	if page == "" {
		return false
	}
	if recentResumePositionFor(page) <= 0 {
		return false
	}
	updateRecentPosition(page, 0)
	homePersistFavorites()
	logInfo("video", "continue watching: %s forgotten", page)
	return true
}

// videoContinueRowSummary is the quiet line the sheet shows while the row is
// selected.
func videoContinueRowSummary(resume float64) string {
	if resume > 0 {
		return "Removes this video from Continue watching and clears its saved place"
	}
	return "This video is not in Continue watching — nothing to remove"
}
