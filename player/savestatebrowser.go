package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// SaveStateEntry describes one saved state slot.
type SaveStateEntry struct {
	ID         string    `json:"id"`
	GamePath   string    `json:"gamePath"`
	GameTitle  string    `json:"gameTitle,omitempty"`
	System     string    `json:"system,omitempty"`
	Slot       int       `json:"slot"`
	Screenshot string    `json:"screenshot"`
	Note       string    `json:"note"`
	SavedAt    time.Time `json:"savedAt"`
}

var saveStateEntries []SaveStateEntry
var saveStatePath string

func saveStateBrowserInit() {
	dir, err := P().DataDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return
	}
	saveStatePath = filepath.Join(dir, "save-states.json")
	if data, err := os.ReadFile(saveStatePath); err == nil {
		_ = json.Unmarshal(data, &saveStateEntries)
	}
}

// saveStateSyncFromDisk rebuilds the library from the states RetroArch actually
// wrote for the recently played games, keeping any notes already attached to a
// state path. It is deliberately limited to recents: walking every save folder
// for a large collection on every entry would make the screen slow on a card.
func saveStateSyncFromDisk() {
	notes := make(map[string]string, len(saveStateEntries))
	for _, e := range saveStateEntries {
		if e.ID != "" && strings.TrimSpace(e.Note) != "" {
			notes[strings.ToLower(e.ID)] = e.Note
		}
	}

	var out []SaveStateEntry
	for _, recent := range recentGames() {
		if strings.TrimSpace(recent.Path) == "" {
			continue
		}
		seen := map[string]bool{}
		for _, st := range gmetaListStates(recent.Path, gmetaStateDirs(recent.Path)) {
			key := strings.ToLower(st.Path)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, SaveStateEntry{
				ID:         st.Path,
				GamePath:   recent.Path,
				GameTitle:  recent.Title,
				System:     recent.System,
				Slot:       st.Slot,
				Screenshot: st.Thumb,
				Note:       notes[key],
				SavedAt:    st.Time,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].GameTitle != out[j].GameTitle {
			return strings.ToLower(out[i].GameTitle) < strings.ToLower(out[j].GameTitle)
		}
		if (out[i].Slot < 0) != (out[j].Slot < 0) {
			return out[i].Slot < out[j].Slot
		}
		return out[i].SavedAt.After(out[j].SavedAt)
	})
	saveStateEntries = out
	saveStatePersist()
}

func saveStatePersist() {
	if saveStatePath == "" {
		return
	}
	data, err := json.MarshalIndent(saveStateEntries, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(saveStatePath, data, 0o644)
}
