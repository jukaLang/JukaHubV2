package main

// random_game_picker.go — Random game picker with filters (ROADMAP_LOG.md).
//
// Pick a random game from the library, optionally filtered by console or
// collection.

import (
	"math/rand"
	"strings"
)

// randomPickerFilter holds filter options.
type randomPickerFilter struct {
	Console    string
	Collection string
}

// filterGamesForRandom returns games matching the filter.
func filterGamesForRandom(games []libraryGame, f randomPickerFilter) []libraryGame {
	console := strings.ToLower(strings.TrimSpace(f.Console))
	collection := strings.ToLower(strings.TrimSpace(f.Collection))
	out := make([]libraryGame, 0, len(games))
	for _, g := range games {
		if console != "" && strings.ToLower(strings.TrimSpace(g.System)) != console {
			continue
		}
		if collection != "" {
			// collection matching is best-effort by title/system; keep all for now
		}
		out = append(out, g)
	}
	return out
}

// pickRandomGame returns one random game from the filtered set, or false.
func pickRandomGame(games []libraryGame, f randomPickerFilter, rng *rand.Rand) (libraryGame, bool) {
	candidates := filterGamesForRandom(games, f)
	if len(candidates) == 0 {
		return libraryGame{}, false
	}
	if rng == nil {
		rng = rand.New(rand.NewSource(1))
	}
	idx := rng.Intn(len(candidates))
	return candidates[idx], true
}

// randomPickerLabel returns a display label.
func randomPickerLabel(g libraryGame) string {
	title := strings.TrimSpace(g.Title)
	if title == "" {
		title = strings.TrimSuffix(strings.TrimSpace(g.Path), ".")
	}
	if title == "" {
		return "Random game"
	}
	return title
}