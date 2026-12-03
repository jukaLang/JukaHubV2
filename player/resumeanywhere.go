package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ResumeAnywhereMarker records the last running game for crash/power-loss resume.
type ResumeAnywhereMarker struct {
	GamePath string `json:"gamePath"`
	System   string `json:"system"`
	Title    string `json:"title"`
	// StatePath is the auto save beside the ROM when the game started, so a
	// crash resumes the position as well as the game.
	StatePath string    `json:"statePath"`
	SavedAt   time.Time `json:"savedAt"`
	CrashSafe bool      `json:"crashSafe"`
}

var resumeAnywherePath string
var resumeAnywhereMarker ResumeAnywhereMarker

func resumeAnywhereInit() {
	dir, err := P().DataDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return
	}
	resumeAnywherePath = filepath.Join(dir, "resume-anywhere.json")
	if data, err := os.ReadFile(resumeAnywherePath); err == nil {
		_ = json.Unmarshal(data, &resumeAnywhereMarker)
	}
}

func resumeAnywhereSave(m ResumeAnywhereMarker) {
	m.SavedAt = time.Now()
	resumeAnywhereMarker = m
	if resumeAnywherePath == "" {
		return
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(resumeAnywherePath, data, 0o644)
}

// resumeAnywhereResumeStatePath is the save state a power-loss resume would
// load: the auto save when RetroArch has written one, otherwise the newest
// slot the user has. "" when the game has no state at all.
func resumeAnywhereResumeStatePath(romPath string) string {
	if strings.TrimSpace(romPath) == "" {
		return ""
	}
	states := gmetaListStates(romPath, gmetaStateDirs(romPath))
	for _, st := range states {
		if st.Slot == gmetaAutoSlot && regularFile(st.Path) {
			return st.Path
		}
	}
	for _, st := range states {
		if st.Slot >= 0 && regularFile(st.Path) {
			return st.Path
		}
	}
	return ""
}

func resumeAnywhereClear() {
	resumeAnywhereMarker = ResumeAnywhereMarker{}
	if resumeAnywherePath != "" {
		_ = os.Remove(resumeAnywherePath)
	}
}
