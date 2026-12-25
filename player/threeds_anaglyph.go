package main

// threeds_anaglyph.go — red/cyan 3D for Nintendo 3DS games played by Azahar.
//
// Azahar draws both eyes of a game's own 3D picture and can merge them into a
// red/cyan anaglyph. Two routes reach it: the standalone emulator (its
// qt-config.ini, [Layout]) and the libretro core in RetroArch (its citra_*
// core options). Either is set for one launch and put back after the game
// through the raScope journal.
//
// Pocket Native builds are not covered: that engine has no stereo output.

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const threeDSAnaglyphKey = "anaglyph3ds"

// raFormatQtLayout writes a key inside the [Layout] section of a Qt INI file.
const raFormatQtLayout raConfigFormat = "qt-layout"

// azaharAnaglyphMode is Azahar's StereoRenderOption::Anaglyph.
const azaharAnaglyphMode = "3"

func threeDSAnaglyphEnabled(c *Config) bool {
	if c == nil || c.Variables.Custom == nil {
		return false
	}
	switch v := c.Variables.Custom[threeDSAnaglyphKey].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "true")
	}
	return false
}

// threeDSAnaglyphDepth is Azahar's 3D depth (0–100) for the 3D depth setting.
// The emulator's own default is 0, which shows no depth at all.
func threeDSAnaglyphDepth(c *Config) int {
	return []int{20, 40, 60, 80, 100}[anaglyphDepthCurrent(c)]
}

func threeDSAnaglyphSettingsRow() setRow {
	return setRow{
		ID: threeDSAnaglyphKey, Label: "3D anaglyph (3DS games)", Kind: setKindToggle,
		Detail: setStatic("Red/cyan 3D in Azahar; not Pocket Native builds"),
		Get:    threeDSAnaglyphEnabled,
		Set: func(c *Config, on bool) {
			if c != nil {
				setStoreBool(c, threeDSAnaglyphKey, on)
			}
		},
	}
}

// threeDSAnaglyphCoreValues are the Azahar (and Citra) libretro options.
// Frontend layout is off so the core's own 3D mode applies.
func threeDSAnaglyphCoreValues(depth int) []raScopeValue {
	return []raScopeValue{
		{Key: "citra_frontend_layout", Value: "off"},
		{Key: "citra_render_3d", Value: "anaglyph"},
		{Key: "citra_factor_3d", Value: strconv.Itoa(depth)},
	}
}

// threeDSAnaglyphQtValues are the standalone's [Layout] settings. A
// "key\default" of true makes Azahar ignore the value beside it.
func threeDSAnaglyphQtValues(depth int) []raScopeValue {
	return []raScopeValue{
		{Key: `render_3d\default`, Value: "false"},
		{Key: "render_3d", Value: azaharAnaglyphMode},
		{Key: `factor_3d\default`, Value: "false"},
		{Key: "factor_3d", Value: strconv.Itoa(depth)},
	}
}

// azaharQtConfigPath is where the standalone at launcher keeps its settings:
// a portable "user" folder first, then the per-user one.
func azaharQtConfigPath(launcher string) string {
	if portable := filepath.Join(filepath.Dir(launcher), "user"); runtime.GOOS == "windows" && dirExists(portable) {
		return filepath.Join(portable, "config", "qt-config.ini")
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(base, "Azahar", "config", "qt-config.ini")
	case "linux":
		return filepath.Join(base, "azahar-emu", "qt-config.ini")
	}
	return ""
}

// prepareThreeDSAnaglyph is the launch hook.
func prepareThreeDSAnaglyph(launcher string, game libraryGame) {
	if !threeDSAnaglyphEnabled(appConfig) || !azaharIsSystem(game.System) {
		return
	}
	depth := threeDSAnaglyphDepth(appConfig)
	if emuIsAzaharLauncher(launcher) {
		threeDSAnaglyphApplyQt(azaharQtConfigPath(launcher), depth)
		return
	}
	script := scriptForLaunch(launcher, game.Path)
	if !retroArchLauncher(script) {
		return
	}
	targets := raLaunchTargets(script)
	if len(targets) == 0 {
		return
	}
	core := normalizeCoreName(gameCoreFromLauncher(script, game.System))
	if core != azaharCoreName && core != "citra" {
		return
	}
	opt, _, err := raTuneEnsureCoreOptionFile(targets[0], core, game.Path)
	if err != nil || opt == "" {
		logWarn("3ds", "3D anaglyph: no options file for %s: %v", core, err)
		return
	}
	if _, err := raScopeApply(opt, threeDSAnaglyphCoreValues(depth)); err != nil {
		logWarn("3ds", "3D anaglyph: cannot set %s: %v", opt, err)
	}
}

func threeDSAnaglyphApplyQt(path string, depth int) {
	if path == "" {
		return
	}
	// Before its first run Azahar has no settings file; start an empty one.
	if !regularFile(path) {
		err := os.MkdirAll(filepath.Dir(path), 0o755)
		if err == nil {
			err = os.WriteFile(path, nil, 0o644)
		}
		if err != nil {
			logWarn("3ds", "3D anaglyph: cannot create %s: %v", path, err)
			return
		}
	}
	if _, err := raScopeApplyFormat(path, threeDSAnaglyphQtValues(depth), raFormatQtLayout); err != nil {
		logWarn("3ds", "3D anaglyph: cannot set %s: %v", path, err)
	}
}

// ── [Layout] section editing ─────────────────────────────────────────────

// qtLayoutFind returns the [Layout] header's line, the line that ends the
// section, and the line holding key; -1 where there is none.
func qtLayoutFind(lines []string, key string) (header, end, at int) {
	header, end, at = -1, len(lines), -1
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			if header >= 0 {
				return header, i, at
			}
			if t == "[Layout]" {
				header = i
			}
			continue
		}
		if header < 0 {
			continue
		}
		if k, _, ok := strings.Cut(t, "="); ok && strings.TrimSpace(k) == key {
			at = i
		}
	}
	return header, end, at
}

func qtLayoutGet(cfg, key string) (string, bool) {
	lines := strings.Split(cfg, "\n")
	_, _, at := qtLayoutFind(lines, key)
	if at < 0 {
		return "", false
	}
	_, v, _ := strings.Cut(lines[at], "=")
	return strings.TrimSpace(v), true
}

func qtLayoutSet(cfg, key, value string) (string, bool) {
	if current, ok := qtLayoutGet(cfg, key); ok && current == value {
		return cfg, false
	}
	nl := raConfigNewline(cfg)
	lines := strings.Split(cfg, "\n")
	header, end, at := qtLayoutFind(lines, key)
	line := key + "=" + value + strings.TrimSuffix(nl, "\n")
	switch {
	case at >= 0:
		lines[at] = line
	case header >= 0:
		// After the section's last setting, before the blank line that ends it.
		for end > header+1 && strings.TrimSpace(lines[end-1]) == "" {
			end--
		}
		lines = append(lines[:end], append([]string{line}, lines[end:]...)...)
	default:
		if cfg != "" && !strings.HasSuffix(cfg, "\n") {
			cfg += nl
		}
		return cfg + "[Layout]" + nl + key + "=" + value + nl, true
	}
	return strings.Join(lines, "\n"), true
}

func qtLayoutUnset(cfg, key string) (string, bool) {
	lines := strings.Split(cfg, "\n")
	_, _, at := qtLayoutFind(lines, key)
	if at < 0 {
		return cfg, false
	}
	return strings.Join(append(lines[:at], lines[at+1:]...), "\n"), true
}

func init() {
	gameLaunchRegisterPrepare(prepareThreeDSAnaglyph)
}
