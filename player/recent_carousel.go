package main

// recent_carousel.go — Recent games carousel (ROADMAP_LOG.md).
//
// Show recently played games as a carousel on the home screen.

import (
	"strings"
)

// recentCarouselItem is one carousel entry.
type recentCarouselItem struct {
	Title  string
	Path   string
	System string
}

// recentCarouselFromRecents builds items from recent games.
func recentCarouselFromRecents(recents []recentGame, max int) []recentCarouselItem {
	if max <= 0 {
		max = 10
	}
	out := make([]recentCarouselItem, 0, len(recents))
	seen := map[string]bool{}
	for _, r := range recents {
		if strings.TrimSpace(r.Path) == "" {
			continue
		}
		if seen[r.Path] {
			continue
		}
		seen[r.Path] = true
		title := strings.TrimSpace(r.Title)
		if title == "" {
			title = strings.TrimSuffix(strings.TrimSpace(r.Path), ".")
		}
		out = append(out, recentCarouselItem{Title: title, Path: r.Path, System: r.System})
		if len(out) >= max {
			break
		}
	}
	return out
}

// recentCarouselNext returns the next index with wrap.
func recentCarouselNext(idx, total int) int {
	if total <= 0 {
		return 0
	}
	idx++
	if idx >= total {
		idx = 0
	}
	return idx
}

// recentCarouselPrev returns the previous index with wrap.
func recentCarouselPrev(idx, total int) int {
	if total <= 0 {
		return 0
	}
	idx--
	if idx < 0 {
		idx = total - 1
	}
	return idx
}