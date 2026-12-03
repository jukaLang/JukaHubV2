package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ParentalProfile is a restricted user profile.
type ParentalProfile struct {
	Name       string        `json:"name"`
	PIN        string        `json:"pin"`
	DailyLimit time.Duration `json:"dailyLimit"`
	Allowed    []string      `json:"allowed"` // allowed systems/paths
	UsedToday  time.Duration `json:"usedToday"`
	LastReset  time.Time     `json:"lastReset"`
}

var parentalProfiles []ParentalProfile
var parentalActiveProfile string
var parentalPath string
var parentalActivePath string

func parentalInit() {
	dir, err := P().DataDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return
	}
	parentalPath = filepath.Join(dir, "parental.json")
	if data, err := os.ReadFile(parentalPath); err == nil {
		_ = json.Unmarshal(data, &parentalProfiles)
	}
	parentalActivePath = filepath.Join(dir, "parental-active.txt")
	if data, err := os.ReadFile(parentalActivePath); err == nil {
		name := strings.TrimSpace(string(data))
		for _, p := range parentalProfiles {
			if p.Name == name {
				parentalActiveProfile = name
				break
			}
		}
	}
}

func parentalSave() {
	if parentalPath == "" {
		return
	}
	data, err := json.MarshalIndent(parentalProfiles, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(parentalPath, data, 0o644)
}

func parentalAdd(p ParentalProfile) {
	parentalProfiles = append(parentalProfiles, p)
	parentalSave()
}

// parentalSetActive selects the profile whose time limit is enforced at launch.
// An empty name turns enforcement off. Only an existing profile can be active.
func parentalSetActive(name string) bool {
	name = strings.TrimSpace(name)
	if name != "" {
		found := false
		for _, p := range parentalProfiles {
			if p.Name == name {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	parentalActiveProfile = name
	if parentalActivePath != "" {
		if name == "" {
			_ = os.Remove(parentalActivePath)
		} else {
			_ = os.WriteFile(parentalActivePath, []byte(name+"\n"), 0o644)
		}
	}
	return true
}

func parentalTimeRemaining(name string) time.Duration {
	for i := range parentalProfiles {
		if parentalProfiles[i].Name != name {
			continue
		}
		p := &parentalProfiles[i]
		if time.Since(p.LastReset) > 24*time.Hour {
			p.UsedToday = 0
			p.LastReset = time.Now()
			parentalSave()
		}
		if p.DailyLimit <= 0 {
			return 24 * time.Hour
		}
		rem := p.DailyLimit - p.UsedToday
		if rem < 0 {
			rem = 0
		}
		return rem
	}
	return 24 * time.Hour
}

func parentalRecordUsage(name string, d time.Duration) {
	for i := range parentalProfiles {
		if parentalProfiles[i].Name == name {
			parentalProfiles[i].UsedToday += d
			parentalSave()
			return
		}
	}
}
