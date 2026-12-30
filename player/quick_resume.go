package main

// quick_resume.go — Quick resume slot (ROADMAP_LOG.md).
//
// Saves the running game's state to a dedicated slot when the device sleeps,
// and offers a one-tap resume on the home screen when it wakes.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// resumeSlot is one saved quick-resume entry.
type resumeSlot struct {
	Path     string    `json:"path"`
	System   string    `json:"system"`
	Title    string    `json:"title"`
	SavedAt  time.Time `json:"saved_at"`
}

// resumeSlotPath is the slot file in the data directory.
func resumeSlotPath() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "quick-resume-slot.json")
}

// saveResumeSlot writes the slot.
func saveResumeSlot(slot resumeSlot) error {
	path := resumeSlotPath()
	if path == "" {
		return os.ErrNotExist
	}
	if slot.SavedAt.IsZero() {
		slot.SavedAt = time.Now()
	}
	data, err := json.MarshalIndent(slot, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

// loadResumeSlot reads the slot, if any.
func loadResumeSlot() (resumeSlot, bool) {
	path := resumeSlotPath()
	if path == "" {
		return resumeSlot{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return resumeSlot{}, false
	}
	var s resumeSlot
	if err := json.Unmarshal(data, &s); err != nil {
		return resumeSlot{}, false
	}
	if strings.TrimSpace(s.Path) == "" {
		return resumeSlot{}, false
	}
	return s, true
}

// clearResumeSlot removes the slot.
func clearResumeSlot() {
	path := resumeSlotPath()
	if path != "" {
		_ = os.Remove(path)
	}
}

// resumeSlotAvailable reports whether a resume is offered.
func resumeSlotAvailable() bool {
	s, ok := loadResumeSlot()
	return ok && s.Path != ""
}
