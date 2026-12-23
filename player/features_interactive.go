package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Save-state browser interactive helpers.
func saveStateDelete(id string) bool {
	for i := range saveStateEntries {
		if saveStateEntries[i].ID == id {
			saveStateEntries = append(saveStateEntries[:i], saveStateEntries[i+1:]...)
			saveStatePersist()
			return true
		}
	}
	return false
}

// saveStateRename sets a player-chosen label ("Before final boss") on a saved
// state slot. The label is stored beside the slot in save-states.json and
// never touches the save files themselves; an empty label clears it.
func saveStateRename(id, label string) bool {
	label = strings.TrimSpace(label)
	for i := range saveStateEntries {
		if saveStateEntries[i].ID == id {
			saveStateEntries[i].Note = label
			saveStatePersist()
			return true
		}
	}
	return false
}

func saveStateLoad(id string) (SaveStateEntry, bool) {
	for _, e := range saveStateEntries {
		if e.ID == id {
			return e, true
		}
	}
	return SaveStateEntry{}, false
}

// saveStateStageAndLaunch makes the chosen state the game's auto state and
// starts the game, so the normal resume path loads exactly that slot. It uses
// the state's own game path and system: a state whose ROM was moved simply
// fails with the usual missing-ROM message.
func saveStateStageAndLaunch(id string) (SaveStateEntry, error) {
	e, ok := saveStateLoad(id)
	if !ok {
		return e, fmt.Errorf("save state not found")
	}
	if !regularFile(e.GamePath) {
		return e, fmt.Errorf("ROM is missing: %s", filepath.Base(e.GamePath))
	}
	launcher := resolveGameLauncher(e.System)
	if strings.TrimSpace(launcher) == "" {
		return e, fmt.Errorf("no launcher for %s", e.System)
	}
	st := gmetaState{Path: e.ID, Slot: e.Slot, Time: e.SavedAt, Thumb: e.Screenshot}
	if err := gmetaStageState(st); err != nil {
		return e, err
	}
	game := libraryGame{Path: e.GamePath, System: e.System, Title: e.GameTitle}
	if err := launchLibraryGame(game, launcher); err != nil {
		return e, err
	}
	return e, nil
}

// Offline cache interactive helpers.
func (c *offlineCache) syncNow() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for k, e := range c.entries {
		if !e.Synced {
			e.Synced = true
			e.LastSync = time.Now()
			c.entries[k] = e
			n++
		}
	}
	c.persist()
	return n
}

// indexLibraryArtwork records the artwork already on the card so the offline
// screen reports a real cache and sync queue instead of a demo entry.
func offlineCacheIndexLibrary() int {
	lib := buildGameLibrary(scanROMLibrary(romLibraryRoots()), libraryArtworkRoot())
	added := 0
	for _, system := range lib.Systems {
		for _, game := range system.Games {
			if !game.HasArt || strings.TrimSpace(game.Art) == "" {
				continue
			}
			if offlineArtworkCache.isCached(game.Path) {
				continue
			}
			offlineArtworkCache.markCached(game.Path, game.Art)
			added++
		}
	}
	return added
}

// Parental profile interactive helpers.
func parentalVerifyPIN(name, pin string) bool {
	for _, p := range parentalProfiles {
		if p.Name == name {
			return p.PIN == pin
		}
	}
	return false
}

func parentalRemove(name string) bool {
	for i := range parentalProfiles {
		if parentalProfiles[i].Name == name {
			if parentalActiveProfile == name {
				parentalSetActive("")
			}
			parentalProfiles = append(parentalProfiles[:i], parentalProfiles[i+1:]...)
			parentalSave()
			return true
		}
	}
	return false
}

func parentalAddDefaultChild() ParentalProfile {
	p := ParentalProfile{Name: "Child", PIN: "0000", DailyLimit: time.Hour, LastReset: time.Now()}
	parentalAdd(p)
	return p
}

// Performance profile interactive helpers.
func perfProfileApply(p PerfProfile) {
	_ = perfProfileSave(p)
}

// perfProfileCaptureLastGame saves a profile for the most recently played game,
// which is what the feature screen can do without a separate picker.
func perfProfileCaptureLastGame(governor string) (PerfProfile, bool) {
	recents := recentGames()
	if len(recents) == 0 || strings.TrimSpace(recents[0].Path) == "" {
		return PerfProfile{}, false
	}
	r := recents[0]
	if strings.TrimSpace(governor) == "" {
		governor = "performance"
	}
	resolution := "native"
	if strings.EqualFold(strings.TrimSpace(governor), "battery") {
		resolution = "0.75x"
	}
	p := PerfProfile{GamePath: r.Path, Governor: governor, Resolution: resolution, VSync: true}
	perfProfileApply(p)
	return p, true
}

func perfProfileFirst() (PerfProfile, bool) {
	for _, p := range perfProfiles {
		return p, true
	}
	return PerfProfile{}, false
}

func perfProfileCycleFirstResolution() (PerfProfile, bool) {
	p, ok := perfProfileFirst()
	if !ok {
		return PerfProfile{}, false
	}
	return perfProfileCycleResolution(p.GamePath)
}

// Smart ROM organization interactive helpers.
func romMergeMultiDisc(entries []ROMEntry) []ROMEntry {
	// Group by the title with its disc suffix removed, then number the discs in
	// filename order. The previous grouping key kept "(Disc 1)" in the title,
	// so a multi-disc set never merged.
	grouped := map[string][]ROMEntry{}
	order := make([]string, 0, len(entries))
	for _, e := range entries {
		key, disc := romDiscTitle(e.Title, e.Path)
		if key == "" {
			key = filepath.Base(e.Path)
		}
		if e.System == "" {
			e.System = detectSystem(e.Path)
		}
		if e.Title == "" {
			e.Title = key
		}
		if disc <= 0 {
			disc = 1
		}
		e.Disc = disc
		if _, ok := grouped[key]; !ok {
			order = append(order, key)
		}
		grouped[key] = append(grouped[key], e)
	}
	var out []ROMEntry
	for _, key := range order {
		group := grouped[key]
		for i := range group {
			group[i].Disc = i + 1
			out = append(out, group[i])
		}
	}
	romOrganizeLast = out
	return out
}

// Resume-anywhere interactive helper.
func resumeAnywhereRestore() (ResumeAnywhereMarker, error) {
	m := resumeAnywhereMarker
	if strings.TrimSpace(m.GamePath) == "" {
		return m, fmt.Errorf("no resume marker")
	}
	if !regularFile(m.GamePath) {
		return m, fmt.Errorf("ROM is missing: %s", filepath.Base(m.GamePath))
	}
	launcher := resolveGameLauncher(m.System)
	if strings.TrimSpace(launcher) == "" {
		return m, fmt.Errorf("no launcher for %s", m.System)
	}
	if strings.TrimSpace(m.StatePath) != "" {
		// Load the recorded position, not the game's title screen. The auto
		// state is already in place; a numbered slot is made the auto state.
		if !strings.HasSuffix(strings.ToLower(m.StatePath), ".state.auto") {
			if err := gmetaStageState(gmetaState{Path: m.StatePath, Slot: 0, Time: time.Now()}); err != nil {
				logWarn("resume", "cannot stage the save state %s: %v", filepath.Base(m.StatePath), err)
			}
		}
	}
	game := libraryGame{Path: m.GamePath, System: m.System, Title: m.Title}
	if err := launchLibraryGame(game, launcher); err != nil {
		return m, err
	}
	return m, nil
}

// resumeAnywhereMarkLastGame records the most recent game without starting it,
// for the feature screen's explicit "mark last game" action.
func resumeAnywhereMarkLastGame() (ResumeAnywhereMarker, bool) {
	recents := recentGames()
	if len(recents) == 0 || strings.TrimSpace(recents[0].Path) == "" {
		return ResumeAnywhereMarker{}, false
	}
	r := recents[0]
	m := ResumeAnywhereMarker{GamePath: r.Path, System: r.System, Title: r.Title,
		StatePath: resumeAnywhereResumeStatePath(r.Path), CrashSafe: true}
	resumeAnywhereSave(m)
	return m, true
}

// Accessibility pack interactive helper.
func a11yPackApply() {
	if a11yPack.TextScale < 85 {
		a11yPack.TextScale = 85
	}
	if a11yPack.TextScale > 145 {
		a11yPack.TextScale = 145
	}
	a11y.fontScale = float64(a11yPack.TextScale) / 100.0
	a11y.highContrast = a11yPack.HighContrast
	a11y.oneHanded = a11yPack.OneHanded
	if a11yPack.ScreenReader != narrOn.Load() {
		narrSetEnabled(appConfig, a11yPack.ScreenReader)
	}
	a11yApplyVision()
	a11yApplyPalette(appConfig)
	a11yRefreshFonts()
	if appConfig != nil {
		a11yStore(appConfig)
		saveUserConfigDebounced(userConfigFromVariables(appConfig))
	}
	a11yPackSave()
}

// SD guardrail interactive helper.
func sdGuardrailForce() sdHealthReport {
	sdHealthCache.mu.Lock()
	sdHealthCache.report = nil
	sdHealthCache.mu.Unlock()
	return sdHealthCached()
}

// Thermal scheduling interactive helper.
func thermalSchedSetPaused(paused bool) {
	thermalSchedPaused = paused
}
