package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// PerfProfile holds per-game performance settings.
type PerfProfile struct {
	GamePath   string `json:"gamePath"`
	Governor   string `json:"governor"`   // e.g. performance, powersave
	Resolution string `json:"resolution"` // e.g. native, 720p
	VSync      bool   `json:"vsync"`
	FrameSkip  int    `json:"frameSkip"`
}

var perfProfiles = map[string]PerfProfile{}
var perfProfilesPath string

func perfProfilesInit() {
	dir, err := P().DataDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return
	}
	perfProfilesPath = filepath.Join(dir, "perf-profiles.json")
	if data, err := os.ReadFile(perfProfilesPath); err == nil {
		var list []PerfProfile
		if json.Unmarshal(data, &list) == nil {
			for _, p := range list {
				perfProfiles[p.GamePath] = p
			}
		}
	}
}

func perfProfileFor(gamePath string) (PerfProfile, bool) {
	p, ok := perfProfiles[gamePath]
	return p, ok
}

func perfProfileSave(p PerfProfile) error {
	perfProfiles[p.GamePath] = p
	if perfProfilesPath == "" {
		return nil
	}
	list := make([]PerfProfile, 0, len(perfProfiles))
	for _, v := range perfProfiles {
		list = append(list, v)
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(perfProfilesPath, data, 0o644)
}

// perfProfileGameOptions folds a profile's governor into the launch power
// profile. Empty/auto leaves the user's own CPU choice alone.
func perfProfileGameOptions(opts gameOptions, p PerfProfile) gameOptions {
	switch strings.ToLower(strings.TrimSpace(p.Governor)) {
	case "performance":
		opts.CPUProfile = "performance"
	case "powersave", "battery":
		opts.CPUProfile = "battery"
	case "balanced", "schedutil", "ondemand":
		opts.CPUProfile = "balanced"
	}
	return opts
}

// perfProfileVideoScale maps a profile's resolution choice onto RetroArch's
// output scale. "native" keeps the core's own size; the other steps trade
// sharpness for GPU headroom, which is what makes a demanding core playable on
// a low-end handheld. An unknown value leaves the user's config alone.
func perfProfileVideoScale(resolution string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(resolution)) {
	case "native", "1x", "1.0x":
		return "1.000000", true
	case "1.5x":
		return "1.500000", true
	case "2x", "2.0x":
		return "2.000000", true
	case "0.75x", "half":
		return "0.750000", true
	}
	return "", false
}

// perfProfileResolutions is the order the feature screen cycles through.
var perfProfileResolutions = []string{"native", "2x", "1.5x", "0.75x"}

func perfProfileCycleResolution(gamePath string) (PerfProfile, bool) {
	p, ok := perfProfiles[gamePath]
	if !ok {
		return PerfProfile{}, false
	}
	cur := strings.ToLower(strings.TrimSpace(p.Resolution))
	next := perfProfileResolutions[0]
	for i, r := range perfProfileResolutions {
		if r == cur {
			next = perfProfileResolutions[(i+1)%len(perfProfileResolutions)]
			break
		}
	}
	p.Resolution = next
	if err := perfProfileSave(p); err != nil {
		return p, false
	}
	return p, true
}

// preparePerfProfile applies the profile's vsync and resolution choices to a
// RetroArch launch. The keys are scoped and restored at exit like the other
// launch settings; a non-RetroArch launcher keeps its own configuration.
func preparePerfProfile(launcher, gamePath string) {
	p, ok := perfProfileFor(gamePath)
	if !ok {
		return
	}
	if !retroArchLauncher(launcher) {
		logInfo("perf", "profile for %s keeps launcher settings (governor=%s resolution=%s vsync=%v)", filepath.Base(gamePath), p.Governor, p.Resolution, p.VSync)
		return
	}
	values := []raScopeValue{{Key: "video_vsync", Value: strconv.FormatBool(p.VSync)}}
	if scale, ok := perfProfileVideoScale(p.Resolution); ok {
		values = append(values, raScopeValue{Key: "video_scale", Value: scale})
	}
	for _, path := range raScopeTargets(raLaunchCandidates(launcher, savestateResumeCandidates())) {
		if _, err := raScopeApply(path, values); err != nil {
			logWarn("perf", "cannot apply profile in %s: %v", path, err)
		}
	}
	logInfo("perf", "applying profile for %s: governor=%s resolution=%s vsync=%v", filepath.Base(gamePath), p.Governor, p.Resolution, p.VSync)
}
