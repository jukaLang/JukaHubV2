package main

// gameoverlay.go — the in-game screen overlay: Old TV, scanlines, pixel
// transparency and an LCD grid on the game's own picture.
//
// The setting lives in the Select + L2 in-game menu (gamemenu.go), but it does
// not filter that menu: the menu keeps drawing the game's last frame clean.
// Instead, the choice is sent to RetroArch's command interface (SET_SHADER)
// while the game is paused under the menu, and RetroArch swaps the shader as
// soon as the game runs again. "Off" sends SET_SHADER with no preset, which
// turns the shader off. The preset is one simple preset written into JukaHub's
// data folder, pointing at the look's shader and carrying the look's tuned
// values (videofilter.go, shader_looks.go).
//
// Only a RetroArch game the library started has this row: its launch turned
// the command interface on (gamemenu_states.go). The chosen effect is saved
// (gameScreenOverlay) and is used at the next launch too (shader_looks.go);
// games started outside the library keep their own picture.

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	// gameScreenOverlayKey is the Custom key holding the chosen effect.
	gameScreenOverlayKey = "gameScreenOverlay"
	// gameOverlayOff is no effect (the plain picture).
	gameOverlayOff = "off"
	// gameOverlayPresetName is the one-launch preset written for SET_SHADER.
	gameOverlayPresetName = "in-game-overlay"
)

// gameOverlayMode is one effect: its stored key, the menu's label and the
// line under it.
type gameOverlayMode struct {
	key   string
	label string
	note  string
}

// gameOverlayModes are the choices, in the order Left/Right steps through
// them.
var gameOverlayModes = []gameOverlayMode{
	{key: gameOverlayOff, label: "Off", note: "No screen overlay"},
	{key: "crt", label: "Old TV", note: "Scanlines, soft colour and dark corners, like a CRT"},
	{key: "scanlines", label: "Scanlines", note: "A dark line between every other row"},
	{key: "pt", label: "Pixel transparency", note: "Pixel grid with see-through borders, like a Game Boy screen"},
	{key: "lcd", label: "LCD grid", note: "A fine grid over the pixels, like an LCD panel"},
}

// normaliseGameOverlay maps a stored value onto a known effect key.
func normaliseGameOverlay(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, m := range gameOverlayModes {
		if m.key == v {
			return v
		}
	}
	return gameOverlayOff
}

// gameOverlayForConfig is the stored effect, Off when unset.
func gameOverlayForConfig(c *Config) string {
	if c == nil {
		return gameOverlayOff
	}
	if s, ok := customString(c.Variables.Custom, gameScreenOverlayKey); ok {
		return normaliseGameOverlay(s)
	}
	return gameOverlayOff
}

// gameOverlayModeFor is the mode record for key.
func gameOverlayModeFor(key string) gameOverlayMode {
	key = normaliseGameOverlay(key)
	for _, m := range gameOverlayModes {
		if m.key == key {
			return m
		}
	}
	return gameOverlayModes[0]
}

// gameOverlayModeLabel names the effect for a menu row or toast.
func gameOverlayModeLabel(key string) string {
	return gameOverlayModeFor(key).label
}

// gameOverlayValue is the in-game menu row's read-out.
func gameOverlayValue(c *Config) string {
	return gameOverlayModeLabel(gameOverlayForConfig(c)) + " · Left/Right change"
}

// gameOverlayNetCommand is the RetroArch command that applies mode. For a
// look it loads path; for Off it clears the shader. Pure.
func gameOverlayNetCommand(mode, path string) string {
	if normaliseGameOverlay(mode) == gameOverlayOff {
		return "SET_SHADER"
	}
	return "SET_SHADER " + path
}

// gameOverlaySet stores the effect and asks the paused RetroArch game to use
// it. It returns false (and changes nothing) when the effect's shader is not
// on the card. Main thread.
func gameOverlaySet(c *Config, key string) bool {
	key = normaliseGameOverlay(key)
	label := gameOverlayModeLabel(key)
	cmd, ok, why := gameOverlayLiveCommand(key)
	if !ok {
		ShowToast("Screen overlay: "+label+" is not ready · "+why, ToastKindInfo)
		return false
	}
	if c != nil {
		if c.Variables.Custom == nil {
			c.Variables.Custom = map[string]interface{}{}
		}
		c.Variables.Custom[gameScreenOverlayKey] = key
		saveUserConfigDebounced(userConfigFromVariables(c))
	}
	if key == gameOverlayOff {
		gameOverlayInvalidate()
	}
	if port := raLibraryPort(); port > 0 {
		if err := sendRetroArchNetCmd(port, cmd); err != nil {
			logWarn("gameoverlay", "could not send the screen overlay to RetroArch: %v", err)
			ShowToast("Screen overlay: "+label+" · will apply at the next launch", ToastKindInfo)
			return true
		}
	}
	if key == gameOverlayOff {
		ShowToast("Screen overlay: Off · applies when you go back to the game", ToastKindInfo)
	} else {
		ShowToast("Screen overlay: "+label+" · applies when you go back to the game", ToastKindInfo)
	}
	return true
}

// gameOverlayNext is the mode one stop in dir from cur, wrapping round.
// Pure.
func gameOverlayNext(cur string, dir int) string {
	cur = normaliseGameOverlay(cur)
	idx := 0
	for i, m := range gameOverlayModes {
		if m.key == cur {
			idx = i
			break
		}
	}
	n := len(gameOverlayModes)
	idx = ((idx+dir)%n + n) % n
	return gameOverlayModes[idx].key
}

// gameOverlayStep moves the choice one stop in dir, wrapping round.
func gameOverlayStep(c *Config, dir int) {
	if dir == 0 {
		return
	}
	gameOverlaySet(c, gameOverlayNext(gameOverlayForConfig(c), dir))
}

// gameOverlayLiveCommand builds the RETROARCH command for mode: Off clears
// the shader, a look writes a simple preset for its shader and returns
// SET_SHADER with that path. ok is false with a short reason when the shader
// files are not on the card. Main thread (reads the cached probe).
func gameOverlayLiveCommand(mode string) (cmd string, ok bool, why string) {

	mode = normaliseGameOverlay(mode)
	if mode == gameOverlayOff {
		return gameOverlayNetCommand(mode, ""), true, ""
	}
	probe, hasProbe := gameOverlayProbe()
	if !hasProbe {
		return "", false, "no RetroArch shader folder found"
	}
	look, has := probe.Looks[mode]
	if !has || look.Shader == "" {
		return "", false, "use Settings → Emulation → Download looks"
	}
	rom := ""
	gmStates.mu.Lock()
	rom = gmStates.rom
	gmStates.mu.Unlock()
	system := lookSystemForROM(rom)
	path, wrote := gameOverlayWritePreset(probe, look.Shader, system, mode)
	if !wrote {
		return "", false, "could not write the shader preset"
	}
	return gameOverlayNetCommand(mode, path), true, ""
}

// gameOverlayProbe is the RetroArch install's cached look probe. It reads the
// same candidate list as Settings → Emulation; a launch has usually cached it
// already.
func gameOverlayProbe() (videoFilterProbe, bool) {
	if targets := raScopeTargets(videoFilterCandidates()); len(targets) > 0 {
		return videoFilterProbeFor(targets[0]), true
	}
	return videoFilterUIProbe()
}

// gameOverlayWritePreset writes the simple preset RetroArch loads with
// SET_SHADER: the look's shader and its tuned values for this console.
func gameOverlayWritePreset(probe videoFilterProbe, shader, system, mode string) (string, bool) {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		logWarn("gameoverlay", "no data folder for the screen overlay preset: %v", err)
		return "", false
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		logWarn("gameoverlay", "cannot create %s: %v", dir, err)
		return "", false
	}
	ext := probe.Ext
	if ext == "" {
		ext = "glslp"
	}
	path := filepath.Join(dir, gameOverlayPresetName+"."+ext)
	text := videoFilterPresetText(shader, lookLaunchParams(system, mode, shader))
	tmp := path + ".tmp"
	if err := writeFileSynced(tmp, []byte(text), 0o644); err != nil {
		_ = os.Remove(tmp)
		logWarn("gameoverlay", "cannot write %s: %v", path, err)
		return "", false
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		logWarn("gameoverlay", "cannot replace %s: %v", path, err)
		return "", false
	}
	return path, true
}

// gameOverlayInvalidate drops the paused picture's texture so the next menu
// frame is rebuilt clean. Main thread.
func gameOverlayInvalidate() {
	if gaOverlay.tex != nil {
		_ = gaOverlay.tex.Destroy()
		gaOverlay.tex = nil
	}
	gaOverlay.texW, gaOverlay.texH = 0, 0
	gaOverlay.texFailed = false
}
