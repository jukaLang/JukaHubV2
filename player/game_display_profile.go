package main

// game_display_profile.go — per-game display profile (ROADMAP_LOG.md).
//
// Each library game can remember a screen brightness and a colour temperature
// offset. Brightness uses the existing per-game Brightness field in
// data/game-options.json (gamebrightness.go), so there is one source of truth
// and the existing launch/restore hook still puts the user's brightness back.
// The colour temperature offset lives beside it in
// data/game-display-profile.json, keyed by gameOptionsKey(path); 0 means follow
// the user's saved Colour temperature setting.
//
// Before a game starts (gameLaunchRegisterPrepare) the saved colour temperature
// offset is applied without changing jukauser.json: a temporary config copy is
// handed to displayTuneApply / displayTuneSoftSync, so the panel driver node
// and JukaHub's own tint both follow the profile and the user's own setting is
// never overwritten. When the game exits the colour temperature from before
// the launch is put back on the UI thread. Brightness is restored by
// gamebrightness.go's own hook; the two values are independent.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	gameDisplayProfileKey = "gameDisplayProfile"
	// gameDisplayTempControl is the Settings → Display control whose offset
	// the per-game colour temperature follows.
	gameDisplayTempControl = "display_colortemp"
)

// gameDisplayProfile is one game's saved display choice. Brightness is percent
// (0 = follow Settings). ColorTemp is the colour temperature offset
// (0 = follow Settings; negative is warmer, positive is cooler).
type gameDisplayProfile struct {
	Brightness int `json:"brightness,omitempty"`
	ColorTemp  int `json:"color_temp,omitempty"`
}

var gameDisplayProfileMu sync.Mutex

// gameDisplayProfilePath is the colour-temperature store. A variable so a test
// can point it somewhere writable.
var gameDisplayProfilePath = defaultGameDisplayProfilePath

func defaultGameDisplayProfilePath() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "game-display-profile.json")
}

// gameDisplayTempLimits returns the colour-temperature control's range and step.
func gameDisplayTempLimits() (lo, hi, step int) {
	if ctl, ok := displayTuneControlFor(gameDisplayTempControl); ok {
		step = ctl.step
		if step <= 0 {
			step = 1
		}
		return ctl.min, ctl.max, step
	}
	return -20, 20, 2
}

// normaliseGameDisplayColorTemp clamps a stored offset to the control's range
// and snaps it to its step. 0 stays 0 (follow Settings).
func normaliseGameDisplayColorTemp(v int) int {
	lo, hi, step := gameDisplayTempLimits()
	if v == 0 {
		return 0
	}
	if v < lo {
		v = lo
	}
	if v > hi {
		v = hi
	}
	if step > 1 {
		// Snap to the nearest step from 0, keeping the sign.
		sign := 1
		if v < 0 {
			sign = -1
			v = -v
		}
		v = (v + step/2) / step * step
		v *= sign
		if v < lo {
			v = lo
		}
		if v > hi {
			v = hi
		}
	}
	return v
}

// gameDisplayColorTempStops are the colour-temperature choices for a per-game
// profile: Follow settings (0), then the control's stops.
func gameDisplayColorTempStops() []int {
	lo, hi, step := gameDisplayTempLimits()
	out := []int{0}
	for v := lo; v <= hi; v += step {
		if v == 0 {
			continue
		}
		out = append(out, v)
	}
	// Give the list a readable order from warm to cool.
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// cycleGameDisplayColorTemp moves one step along the colour-temperature ladder
// without wrapping, like the brightness row.
func cycleGameDisplayColorTemp(cur, delta int) int {
	cur = normaliseGameDisplayColorTemp(cur)
	stops := gameDisplayColorTempStops()
	idx := 0
	for i, v := range stops {
		if v == cur {
			idx = i
			break
		}
	}
	idx += delta
	if idx < 0 {
		idx = 0
	}
	if idx >= len(stops) {
		idx = len(stops) - 1
	}
	return stops[idx]
}

// gameDisplayColorTempValue is the right-hand reading for a colour temperature
// choice: "Follow settings", "Warmer 8", or "Cooler 4".
func gameDisplayColorTempValue(v int) string {
	v = normaliseGameDisplayColorTemp(v)
	if v == 0 {
		return "Follow settings"
	}
	ctl, ok := displayTuneControlFor(gameDisplayTempControl)
	if !ok {
		return strconv.Itoa(v)
	}
	return displayTuneLabel(ctl, v)
}

// loadGameDisplayTemps reads the stored colour-temperature offsets, keyed by
// normalised game path.
func loadGameDisplayTemps() map[string]int {
	out := map[string]int{}
	path := gameDisplayProfilePath()
	if strings.TrimSpace(path) == "" {
		return out
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	var stored map[string]int
	if err := json.Unmarshal(data, &stored); err != nil {
		return out
	}
	for k, v := range stored {
		key := gameOptionsKey(k)
		t := normaliseGameDisplayColorTemp(v)
		if key == "" || t == 0 {
			continue
		}
		out[key] = t
	}
	return out
}

// gameDisplayTempLookup returns the remembered colour-temperature offset for a
// game; ok is false when the game follows Settings.
func gameDisplayTempLookup(path string) (int, bool) {
	key := gameOptionsKey(path)
	if key == "" {
		return 0, false
	}
	gameDisplayProfileMu.Lock()
	defer gameDisplayProfileMu.Unlock()
	v, ok := loadGameDisplayTemps()[key]
	return v, ok
}

// gameDisplayTempRemember stores or clears a game's colour-temperature offset.
func gameDisplayTempRemember(path string, temp int) {
	key := gameOptionsKey(path)
	if key == "" {
		return
	}
	temp = normaliseGameDisplayColorTemp(temp)
	gameDisplayProfileMu.Lock()
	defer gameDisplayProfileMu.Unlock()
	all := loadGameDisplayTemps()
	if old, ok := all[key]; ok && old == temp {
		return
	}
	if temp == 0 {
		delete(all, key)
	} else {
		all[key] = temp
	}
	storeGameDisplayTemps(all)
}

// storeGameDisplayTemps writes the colour-temperature map. Caller holds
// gameDisplayProfileMu.
func storeGameDisplayTemps(all map[string]int) {
	storePath := gameDisplayProfilePath()
	if strings.TrimSpace(storePath) == "" {
		return
	}
	data, err := marshalStoreJSON(all)
	if err != nil {
		return
	}
	if err := AtomicWrite(storePath, data, 0o644); err != nil {
		logWarn("game", "cannot save per-game display profile: %v", err)
	}
}

// moveGameDisplayTemp carries a game's colour-temperature offset to its new
// path after a rename. Render thread.
func moveGameDisplayTemp(oldPath, newPath string) {
	oldKey, newKey := gameOptionsKey(oldPath), gameOptionsKey(newPath)
	if oldKey == "" || newKey == "" || oldKey == newKey {
		return
	}
	gameDisplayProfileMu.Lock()
	defer gameDisplayProfileMu.Unlock()
	all := loadGameDisplayTemps()
	temp, ok := all[oldKey]
	if !ok {
		return
	}
	delete(all, oldKey)
	all[newKey] = temp
	storeGameDisplayTemps(all)
}

// forgetGameDisplayTemp removes one game's colour-temperature offset after a
// delete, without touching its game options row. Render thread.
func forgetGameDisplayTemp(path string) {
	key := gameOptionsKey(path)
	if key == "" {
		return
	}
	gameDisplayProfileMu.Lock()
	defer gameDisplayProfileMu.Unlock()
	all := loadGameDisplayTemps()
	if _, ok := all[key]; !ok {
		return
	}
	delete(all, key)
	storeGameDisplayTemps(all)
}

// gameDisplayProfileFor returns the saved profile for a game. Brightness comes
// from the existing per-game brightness field; colour temperature comes from
// the per-game display profile store.
func gameDisplayProfileFor(path string) gameDisplayProfile {
	key := gameOptionsKey(path)
	if key == "" {
		return gameDisplayProfile{}
	}
	p := gameDisplayProfile{
		Brightness: normaliseGameBrightness(gameOptionsFor(path).Brightness),
	}
	if temp, ok := gameDisplayTempLookup(path); ok {
		p.ColorTemp = temp
	}
	return p
}

// setGameDisplayProfile stores both values for a game. Brightness goes through
// the existing game options (gamebrightness.go), colour temperature through
// the per-game display profile store.
func setGameDisplayProfile(path string, p gameDisplayProfile) gameDisplayProfile {
	if gameOptionsKey(path) == "" {
		return gameDisplayProfile{}
	}
	p.Brightness = normaliseGameBrightness(p.Brightness)
	p.ColorTemp = normaliseGameDisplayColorTemp(p.ColorTemp)
	updateGameOptions(path, func(o gameOptions) gameOptions {
		o.Brightness = p.Brightness
		return o
	})
	gameDisplayTempRemember(path, p.ColorTemp)
	return gameDisplayProfileFor(path)
}

// setGameDisplayBrightness changes only a game's profile brightness.
func setGameDisplayBrightness(path string, pct int) gameDisplayProfile {
	p := gameDisplayProfileFor(path)
	p.Brightness = pct
	return setGameDisplayProfile(path, p)
}

// setGameDisplayColorTemp changes only a game's profile colour temperature.
func setGameDisplayColorTemp(path string, temp int) gameDisplayProfile {
	p := gameDisplayProfileFor(path)
	p.ColorTemp = temp
	return setGameDisplayProfile(path, p)
}

// clearGameDisplayProfile drops a game's brightness and colour-temperature
// profile, returning it to the user's Settings.
func clearGameDisplayProfile(path string) {
	if gameOptionsKey(path) == "" {
		return
	}
	updateGameOptions(path, func(o gameOptions) gameOptions {
		o.Brightness = 0
		return o
	})
	gameDisplayTempRemember(path, 0)
}

// gameDisplayProfileEnabled reports Settings → Display → "Per-game display
// profile" (on by default).
func gameDisplayProfileEnabled(c *Config) bool {
	if c == nil {
		return false
	}
	return customBool(c.Variables.Custom, gameDisplayProfileKey, true)
}

// gameDisplayProfileSettingsRow is Settings → Display → "Per-game display
// profile".
func gameDisplayProfileSettingsRow() setRow {
	return setRow{
		ID:     gameDisplayProfileKey,
		Label:  "Per-game display profile",
		Kind:   setKindToggle,
		Detail: setStatic("Apply each game's saved brightness and colour temperature when it starts; off keeps your Settings"),
		Get:    gameDisplayProfileEnabled,
		Set: func(c *Config, on bool) {
			if c != nil {
				setStoreBool(c, gameDisplayProfileKey, on)
			}
			setToast("Per-game display profile: " + setOnOff(on))
		},
	}
}

// gameDisplayRun is the active launch's colour-temperature bookkeeping. The
// exit hook runs on the game's reaper goroutine and posts the restore to the
// UI thread, like gamebrightness.go.
var gameDisplayRun struct {
	mu       sync.Mutex
	active   bool
	path     string
	prevTemp int
}

func init() {
	gameLaunchRegisterPrepare(func(launcher string, game libraryGame) {
		gameDisplayProfileBeforeLaunch(game.Path)
	})
	gameLaunchRegisterExited(func(game libraryGame, launcher string, ranFor time.Duration, waitErr error) {
		path := game.Path
		tbxPost(func() { gameDisplayProfileAfterExit(path) })
	})
}

// gameDisplayProfileConfigWithTemp is a shallow config copy whose colour
// temperature offset is temp. The real config (and jukauser.json) is never
// changed by a game's profile.
func gameDisplayProfileConfigWithTemp(c *Config, temp int) *Config {
	if c == nil {
		return nil
	}
	cp := *c
	cp.Variables = c.Variables
	custom := make(map[string]interface{}, len(c.Variables.Custom)+1)
	for k, v := range c.Variables.Custom {
		custom[k] = v
	}
	custom[gameDisplayTempControl] = strconv.Itoa(temp)
	cp.Variables.Custom = custom
	return &cp
}

// gameDisplayProfileApplyTemp writes temp as the colour temperature offset and
// syncs JukaHub's soft tint, without touching the stored user setting.
func gameDisplayProfileApplyTemp(c *Config, temp int) {
	if c == nil {
		c = appConfig
	}
	if c == nil {
		return
	}
	ctl, ok := displayTuneControlFor(gameDisplayTempControl)
	if !ok {
		return
	}
	if displayTuneNodeOK(ctl.node) {
		// Make sure the panel's baseline is stored in the real config before
		// the temporary copy is used, so the restore after the game can write
		// the saved offset again.
		_, _ = displayTuneBaseFor(c, ctl)
	}
	cp := gameDisplayProfileConfigWithTemp(c, temp)
	if cp == nil {
		return
	}
	displayTuneApply(cp, ctl)
	displayTuneSoftSync(cp)
}

// gameDisplayProfileBeforeLaunch applies the game's saved colour temperature
// offset, remembering the offset to put back. Main thread only (the prepare
// hook's thread).
func gameDisplayProfileBeforeLaunch(path string) {
	if path == "" || !gameDisplayProfileEnabled(appConfig) {
		return
	}
	p := gameDisplayProfileFor(path)
	temp := normaliseGameDisplayColorTemp(p.ColorTemp)
	if temp == 0 {
		// Brightness-only profiles are handled by gamebrightness.go; the
		// user's colour temperature stays as it is.
		return
	}
	ctl, ok := displayTuneControlFor(gameDisplayTempControl)
	if !ok {
		return
	}
	prev := displayTuneOffset(appConfig, ctl)
	gameDisplayProfileApplyTemp(appConfig, temp)
	gameDisplayRun.mu.Lock()
	gameDisplayRun.active = true
	gameDisplayRun.path = path
	gameDisplayRun.prevTemp = prev
	gameDisplayRun.mu.Unlock()
	logInfo("game", "display profile for %s: colour temperature %s (was %s)",
		path, gameDisplayColorTempValue(temp), gameDisplayColorTempValue(prev))
}

// gameDisplayProfileAfterExit puts the user's colour temperature back once
// that game's process is gone. Main thread only.
func gameDisplayProfileAfterExit(path string) {
	gameDisplayRun.mu.Lock()
	if !gameDisplayRun.active || gameDisplayRun.path != path {
		gameDisplayRun.mu.Unlock()
		return
	}
	prev := gameDisplayRun.prevTemp
	gameDisplayRun.active = false
	gameDisplayRun.path = ""
	gameDisplayRun.mu.Unlock()
	gameDisplayProfileApplyTemp(appConfig, prev)
	logInfo("game", "display profile restored colour temperature %s after %s", gameDisplayColorTempValue(prev), path)
}
