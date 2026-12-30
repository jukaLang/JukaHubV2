package main

// game_notes.go — Game notes (ROADMAP_LOG.md).
//
// Let the user attach notes to a game.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// gameNote is one note attached to a game.
type gameNote struct {
	GamePath string `json:"game_path"`
	Notes    string `json:"notes"`
}

// gameNotesPath is the storage file.
func gameNotesPath() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "game-notes.json")
}

// loadGameNotes reads all notes.
func loadGameNotes() map[string]string {
	path := gameNotesPath()
	if path == "" {
		return map[string]string{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]string{}
	}
	var notes []gameNote
	if err := json.Unmarshal(data, &notes); err != nil {
		return map[string]string{}
	}
	out := map[string]string{}
	for _, n := range notes {
		if strings.TrimSpace(n.GamePath) != "" {
			out[n.GamePath] = n.Notes
		}
	}
	return out
}

// saveGameNotes writes all notes.
func saveGameNotes(notes map[string]string) error {
	path := gameNotesPath()
	if path == "" {
		return os.ErrNotExist
	}
	list := make([]gameNote, 0, len(notes))
	for k, v := range notes {
		list = append(list, gameNote{GamePath: k, Notes: v})
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

// getGameNote returns the note for a game.
func getGameNote(gamePath string) string {
	notes := loadGameNotes()
	return notes[gamePath]
}

// applyGameNote toasts the note on launch.
func applyGameNote(game libraryGame) {
	if n := getGameNote(game.Path); strings.TrimSpace(n) != "" {
		ShowToast("Note: "+n, ToastKindInfo)
	}
}

// setGameNote sets the note for a game.
func setGameNote(gamePath, note string) error {
	notes := loadGameNotes()
	if strings.TrimSpace(note) == "" {
		delete(notes, gamePath)
	} else {
		notes[gamePath] = note
	}
	return saveGameNotes(notes)
}

func init() {
	gameLaunchRegisterPrepare(func(launcher string, game libraryGame) {
		applyGameNote(game)
	})
}