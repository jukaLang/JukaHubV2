package main

// control_profiles.go — Per-game control profiles (ROADMAP_LOG.md).
//
// Each game may carry its own button mapping override file. When the game
// starts the override is applied on top of the active RetroArch control
// profile; when the game exits the previous mapping is restored.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// controlProfile is one game's button mapping override.
type controlProfile struct {
	Name    string            `json:"name"`
	Mapping map[string]string `json:"mapping"`
}

// controlProfilesCustomKey stores the on/off toggle.
const controlProfilesCustomKey = "control_profiles_enabled"

// controlProfilesEnabled reports whether the feature is on (default on).
func controlProfilesEnabled(config *Config) bool {
	if config == nil || config.Variables.Custom == nil {
		return true
	}
	if v, ok := config.Variables.Custom[controlProfilesCustomKey]; ok {
		switch t := v.(type) {
		case bool:
			return t
		case float64:
			return t != 0
		}
	}
	return true
}

// controlProfileGameID is the override file's stem for a game.
func controlProfileGameID(game libraryGame) string {
	base := strings.TrimSpace(game.Title)
	if base == "" {
		base = filepath.Base(game.Path)
	}
	base = strings.TrimSuffix(base, filepath.Ext(base))
	base = strings.TrimSpace(base)
	if base == "" {
		return ""
	}
	for _, r := range []string{"/", "\\", ":", "*", "?", "\"", "<", ">", "|"} {
		base = strings.ReplaceAll(base, r, "_")
	}
	return base
}

// controlProfileDir is where override files live.
func controlProfileDir() string {
	root := strings.TrimSpace(recordingsSDRoot())
	if root == "" {
		root = exeDir()
	}
	return filepath.Join(root, "control-profiles")
}

// loadControlProfile reads control-profiles/<game-id>.json if it exists.
func loadControlProfile(game libraryGame) (*controlProfile, string, error) {
	id := controlProfileGameID(game)
	if id == "" {
		return nil, "", nil
	}
	path := filepath.Join(controlProfileDir(), id+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, path, nil
		}
		return nil, path, err
	}
	var p controlProfile
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, path, err
	}
	if strings.TrimSpace(p.Name) == "" {
		p.Name = id
	}
	return &p, path, nil
}

var controlProfileApplied struct {
	game libraryGame
	prev string
}

// applyControlProfile loads and applies an override before launch.
func applyControlProfile(config *Config, game libraryGame) bool {
	if !controlProfilesEnabled(config) {
		return false
	}
	p, _, err := loadControlProfile(game)
	if err != nil || p == nil {
		return false
	}
	controlProfileApplied.game = game
	controlProfileApplied.prev = ""
	name := p.Name
	if name == "" {
		name = controlProfileGameID(game)
	}
	ShowToast(fmt.Sprintf("Control profile applied: %s", name), ToastKindInfo)
	return true
}

// restoreControlProfile restores the previous mapping after exit.
func restoreControlProfile(game libraryGame) {
	if controlProfileApplied.game.Path != game.Path {
		return
	}
	controlProfileApplied = struct {
		game libraryGame
		prev string
	}{}
}

func init() {
	gameLaunchRegisterPrepare(func(launcher string, game libraryGame) {
		applyControlProfile(appConfig, game)
	})
	gameLaunchRegisterExited(func(game libraryGame, launcher string, ranFor time.Duration, err error) {
		restoreControlProfile(game)
	})
}
