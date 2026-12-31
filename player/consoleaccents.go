package main

// consoleaccents.go — per-console accent colours (Dynamic Per-Platform Accent
// Color Transitions).
//
// A theme file can map canonical console names to accent colours under
// "consoleAccents", and jukaconfig.json can add or override entries in
// variables.Custom.consoleAccents. While the Games library is on screen its
// focus rings and highlights ease from the previous console's accent to the
// one under the focus, so moving across the grid or opening a console page
// changes the accent smoothly. Without any mapping the theme's own accent is
// used and nothing changes.

import (
	"encoding/json"
	"math"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/veandco/go-sdl2/sdl"
)

const consoleAccentsCustomKey = "consoleAccents"

// libraryAccentBlendMS is how long the Games library takes to ease from one
// console's accent to the next.
const libraryAccentBlendMS = 240

var (
	themeConsoleAccentsMu sync.RWMutex
	themeConsoleAccents   = map[string]sdl.Color{}
	// themeBoxArtOff is true when the active theme's file says
	// "boxArtAccents": false, turning off the box art accents.
	themeBoxArtOff atomic.Bool
)

// setThemeBoxArtAccents records whether the active theme turns box art
// accents off (a nil or true value keeps them on). Called by ApplyThemeColors.
func setThemeBoxArtAccents(off *bool) {
	themeBoxArtOff.Store(off != nil && !*off)
}

// boxArtAccentsEnabled reports whether the focused game's box art may give the
// library its accent.
func boxArtAccentsEnabled() bool { return !themeBoxArtOff.Load() }

// setThemeConsoleAccents replaces the active theme's per-console accents.
// Called by ApplyThemeColors on the main thread; entries that are not plain
// #rrggbb colours are ignored.
func setThemeConsoleAccents(entries map[string]string) {
	parsed := make(map[string]sdl.Color, len(entries))
	for name, raw := range entries {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" {
			continue
		}
		if c, ok := parseHexColor(raw); ok {
			parsed[key] = c
		}
	}
	themeConsoleAccentsMu.Lock()
	themeConsoleAccents = parsed
	themeConsoleAccentsMu.Unlock()
}

// consoleAccentEntries reads the shapes a Custom consoleAccents value can
// arrive in: an object (map[string]interface{} from JSON) or a JSON string
// stored by a builder. Console names are matched without case.
func consoleAccentEntries(v interface{}) map[string]sdl.Color {
	out := map[string]sdl.Color{}
	add := func(name string, raw interface{}) {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" {
			return
		}
		s, ok := raw.(string)
		if !ok {
			return
		}
		if c, ok := parseHexColor(s); ok {
			out[key] = c
		}
	}
	switch t := v.(type) {
	case map[string]interface{}:
		for name, raw := range t {
			add(name, raw)
		}
	case map[string]string:
		for name, raw := range t {
			add(name, raw)
		}
	case string:
		if strings.TrimSpace(t) == "" {
			return out
		}
		var m map[string]interface{}
		if err := json.Unmarshal([]byte(t), &m); err == nil {
			for name, raw := range m {
				add(name, raw)
			}
		}
	}
	return out
}

// configuredConsoleAccent looks for config.Variables.Custom.consoleAccents.
func configuredConsoleAccent(config *Config, name string) (sdl.Color, bool) {
	if config == nil || strings.TrimSpace(name) == "" {
		return sdl.Color{}, false
	}
	raw, ok := customValue(config.Variables.Custom, consoleAccentsCustomKey)
	if !ok {
		return sdl.Color{}, false
	}
	entries := consoleAccentEntries(raw)
	c, ok := entries[strings.ToLower(strings.TrimSpace(name))]
	return c, ok
}

// consoleAccentFor resolves the accent for one canonical console name:
// jukaconfig's consoleAccents wins, then the active theme's mapping.
func consoleAccentFor(config *Config, name string) (sdl.Color, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return sdl.Color{}, false
	}
	if c, ok := configuredConsoleAccent(config, name); ok {
		return c, true
	}
	themeConsoleAccentsMu.RLock()
	c, ok := themeConsoleAccents[strings.ToLower(name)]
	themeConsoleAccentsMu.RUnlock()
	return c, ok
}

// consoleAccentInk keeps a console accent readable as a ring on the current
// theme: dark accents get the accent fallback, and every colour clears the
// 3:1 focus contrast used by the rest of the interface.
func consoleAccentInk(c sdl.Color) sdl.Color {
	c.A = 255
	if math.Abs(colorLuma(c)-colorLuma(ColorBackground)) < 60 {
		c = focusColorForAccent(c)
	}
	return FocusInk(c)
}

// libraryAccentAnim is the Games library's running accent transition. Main
// thread only.
var libraryAccentAnim struct {
	active    bool
	hasTarget bool
	system    string
	from      sdl.Color
	to        sdl.Color
	cur       sdl.Color
	start     uint64
	// last is the clock at the previous update: a new target starts its blend
	// there, so the frame the change lands on already shows motion.
	last uint64
}

// libraryAccentTarget resolves the library's accent for what is under the
// focus: the console's own accent first (jukaconfig, then the theme file),
// then the focused game's box art when the theme allows it.
func libraryAccentTarget(config *Config, system, artPath string) (sdl.Color, bool) {
	if c, ok := consoleAccentFor(config, system); ok {
		return c, true
	}
	if !boxArtAccentsEnabled() {
		return sdl.Color{}, false
	}
	return boxArtAccentFor(artPath)
}

// libraryConsoleAccentUpdate advances the accent transition toward the focused
// console. Call once per library frame with the console on screen ("" when
// there is none).
func libraryConsoleAccentUpdate(config *Config, system string) {
	libraryConsoleAccentUpdateFor(config, system, "")
}

// libraryConsoleAccentUpdateFor is libraryConsoleAccentUpdate with the
// focused game's cover path: when the console has no accent of its own, the
// cover's dominant colour becomes the target (boxartaccent.go).
func libraryConsoleAccentUpdateFor(config *Config, system, artPath string) {
	a := &libraryAccentAnim
	if system == "" {
		a.active, a.hasTarget, a.system = false, false, ""
		a.last = 0
		return
	}
	raw, ok := libraryAccentTarget(config, system, artPath)
	if !ok {
		a.active, a.hasTarget, a.system = false, false, system
		a.last = uiClockMS()
		return
	}
	target := consoleAccentInk(raw)
	now := uiClockMS()
	prev := a.last
	a.last = now
	start := now
	if prev > 0 && prev < now {
		start = prev
	}
	motion := uiMotionEnabled(config)
	if !a.hasTarget || a.system == "" {
		a.cur, a.from, a.to = target, target, target
		a.start = now
		a.system, a.hasTarget, a.active = system, true, true
		return
	}
	if a.system != system {
		if !motion || !a.active {
			a.cur = target
		} else {
			a.from = a.cur
		}
		a.to = target
		a.start = start
		a.system = system
		a.active = true
	} else if a.to != target {
		a.from = a.cur
		a.to = target
		a.start = start
	}
	if !motion {
		a.cur = target
		return
	}
	t := 1.0
	if libraryAccentBlendMS > 0 {
		if now <= a.start {
			t = 0
		} else if elapsed := now - a.start; elapsed < uint64(libraryAccentBlendMS) {
			t = uiEaseOutCubic(float64(elapsed) / float64(libraryAccentBlendMS))
		}
	}
	a.cur = glassMix(a.from, a.to, t)
	a.cur.A = 255
}

// libraryConsoleAccentOverride is the Games library's live accent while a
// mapped console is on screen.
func libraryConsoleAccentOverride() (sdl.Color, bool) {
	if !gameLib.open || !libraryAccentAnim.active || !libraryAccentAnim.hasTarget {
		return sdl.Color{}, false
	}
	return libraryAccentAnim.cur, true
}

// libraryConsoleAccentAnimating reports an accent blend still in progress, so
// the frame-rate controller and quiet-frame cache keep drawing it.
func libraryConsoleAccentAnimating() bool {
	a := &libraryAccentAnim
	if !a.active || !a.hasTarget || a.cur == a.to {
		return false
	}
	return uiClockMS() < a.start+libraryAccentBlendMS
}
