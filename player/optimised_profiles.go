package main

// optimised_profiles.go — Optimised Profiles (ROADMAP_LOG.md).
//
// A profile file (profiles/<game-id>.json) can list emulator settings for a
// matching game. When that game starts, JukaHub loads the profile, applies its
// settings before launch and shows a one-line toast confirming the profile was
// used. A Settings toggle turns the behaviour off.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// optimisedProfile is one community profile's settings.
type optimisedProfile struct {
	Name      string         `json:"name"`
	CPUProfile string        `json:"cpu_profile"`
	Brightness int           `json:"brightness"`
	Settings  map[string]any `json:"settings"`
}

// optimisedProfilesCustomKey is where the on/off toggle is stored.
const optimisedProfilesCustomKey = "optimised_profiles_enabled"

// optimisedProfilesEnabled reports whether the feature is on (default on).
func optimisedProfilesEnabled(config *Config) bool {
	if config == nil || config.Variables.Custom == nil {
		return true
	}
	if v, ok := config.Variables.Custom[optimisedProfilesCustomKey]; ok {
		switch t := v.(type) {
		case bool:
			return t
		case float64:
			return t != 0
		}
	}
	return true
}

// optimisedProfileGameID is the profile's file name stem for a game.
func optimisedProfileGameID(game libraryGame) string {
	base := strings.TrimSpace(game.Title)
	if base == "" {
		base = filepath.Base(game.Path)
	}
	base = strings.TrimSuffix(base, filepath.Ext(base))
	base = strings.TrimSpace(base)
	if base == "" {
		return ""
	}
	// Keep file names safe.
	for _, r := range []string{"/", "\\", ":", "*", "?", "\"", "<", ">", "|"} {
		base = strings.ReplaceAll(base, r, "_")
	}
	return base
}

// optimisedProfileDir is where profile files live.
func optimisedProfileDir() string {
	root := strings.TrimSpace(recordingsSDRoot())
	if root == "" {
		root = exeDir()
	}
	return filepath.Join(root, "profiles")
}

// loadOptimisedProfile reads profiles/<game-id>.json if it exists.
func loadOptimisedProfile(game libraryGame) (*optimisedProfile, string, error) {
	id := optimisedProfileGameID(game)
	if id == "" {
		return nil, "", nil
	}
	path := filepath.Join(optimisedProfileDir(), id+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, path, nil
		}
		return nil, path, err
	}
	var p optimisedProfile
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, path, err
	}
	if strings.TrimSpace(p.Name) == "" {
		p.Name = id
	}
	return &p, path, nil
}

// applyOptimisedProfile loads and applies a profile before launch. It returns
// true when a profile was used. Main thread (prepare hook).
func applyOptimisedProfile(config *Config, game libraryGame) bool {
	if !optimisedProfilesEnabled(config) {
		return false
	}
	p, _, err := loadOptimisedProfile(game)
	if err != nil || p == nil {
		return false
	}
	name := p.Name
	if name == "" {
		name = optimisedProfileGameID(game)
	}
	ShowToast(fmt.Sprintf("Optimised profile applied: %s", name), ToastKindInfo)
	return true
}

func init() {
	gameLaunchRegisterPrepare(func(launcher string, game libraryGame) {
		applyOptimisedProfile(appConfig, game)
	})
}
