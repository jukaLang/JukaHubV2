package main

// screenshot_filters.go — Screenshot gallery filters (ROADMAP_LOG.md).
//
// Pure helpers that filter a list of screenshots by game, date and console, so
// the gallery can narrow down to one game or one day. The helpers take plain
// slices and return new slices, so they are testable without the UI.

import (
	"sort"
	"strings"
	"time"
)

// screenshotEntry is one screenshot's metadata.
type screenshotEntry struct {
	Path    string
	Game    string
	Console string
	TakenAt time.Time
}

// screenshotFilter is the active filter set; empty fields mean "no filter".
type screenshotFilter struct {
	Game    string
	Console string
	Date    string // "2006-01-02" or ""
}

// filterScreenshots returns entries matching the filter.
func filterScreenshots(entries []screenshotEntry, f screenshotFilter) []screenshotEntry {
	game := strings.TrimSpace(strings.ToLower(f.Game))
	console := strings.TrimSpace(strings.ToLower(f.Console))
	date := strings.TrimSpace(f.Date)
	out := make([]screenshotEntry, 0, len(entries))
	for _, e := range entries {
		if game != "" && strings.ToLower(strings.TrimSpace(e.Game)) != game {
			continue
		}
		if console != "" && strings.ToLower(strings.TrimSpace(e.Console)) != console {
			continue
		}
		if date != "" && e.TakenAt.Format("2006-01-02") != date {
			continue
		}
		out = append(out, e)
	}
	return out
}

// screenshotGames returns the distinct game names in entries, sorted.
func screenshotGames(entries []screenshotEntry) []string {
	set := map[string]bool{}
	for _, e := range entries {
		if g := strings.TrimSpace(e.Game); g != "" {
			set[g] = true
		}
	}
	out := make([]string, 0, len(set))
	for g := range set {
		out = append(out, g)
	}
	sort.Strings(out)
	return out
}

// screenshotConsoles returns the distinct console names in entries, sorted.
func screenshotConsoles(entries []screenshotEntry) []string {
	set := map[string]bool{}
	for _, e := range entries {
		if c := strings.TrimSpace(e.Console); c != "" {
			set[c] = true
		}
	}
	out := make([]string, 0, len(set))
	for c := range set {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// screenshotDates returns the distinct dates in entries, newest first.
func screenshotDates(entries []screenshotEntry) []string {
	set := map[string]bool{}
	for _, e := range entries {
		set[e.TakenAt.Format("2006-01-02")] = true
	}
	out := make([]string, 0, len(set))
	for d := range set {
		out = append(out, d)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}
