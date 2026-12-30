package main

// homemenu_styles.go — Home menu style presets (ROADMAP_LOG.md).
//
// Pure helpers for the Home menu style setting: the set of available
// arrangements (Tiles, Carousel, Orbit, Slices), normalising a stored value
// and moving one step along the list. The setting itself lives in the user
// config; the home screen reads the normalised value when it draws.

import "fmt"

// homeMenuStyle is one home-screen arrangement.
type homeMenuStyle uint8

const (
	homeMenuStyleTiles homeMenuStyle = iota
	homeMenuStyleCarousel
	homeMenuStyleOrbit
	homeMenuStyleSlices
)

// homeMenuStyleCount is the number of arrangements.
const homeMenuStyleCount = 4

// homeMenuStyleNames are the labels shown in Settings and the preview pane.
var homeMenuStyleNames = [...]string{"Tiles", "Carousel", "Orbit", "Slices"}

// normaliseHomeMenuStyle maps a stored value onto a valid style.
func normaliseHomeMenuStyle(v int) homeMenuStyle {
	if v < 0 || v >= homeMenuStyleCount {
		return homeMenuStyleTiles
	}
	return homeMenuStyle(v)
}

// cycleHomeMenuStyle moves one step along the list without wrapping.
func cycleHomeMenuStyle(cur homeMenuStyle, delta int) homeMenuStyle {
	idx := int(cur) + delta
	if idx < 0 {
		idx = 0
	}
	if idx >= homeMenuStyleCount {
		idx = homeMenuStyleCount - 1
	}
	return homeMenuStyle(idx)
}

// homeMenuStyleName is the label for a style.
func homeMenuStyleName(s homeMenuStyle) string {
	s = normaliseHomeMenuStyle(int(s))
	return homeMenuStyleNames[s]
}

// homeMenuStyleValue is the Settings row's right-hand reading.
func homeMenuStyleValue(v int) string {
	return homeMenuStyleName(normaliseHomeMenuStyle(v))
}

// homeMenuStyleFromString maps a label back to a style (Tiles on unknown).
func homeMenuStyleFromString(name string) homeMenuStyle {
	for i, n := range homeMenuStyleNames {
		if n == name {
			return homeMenuStyle(i)
		}
	}
	return homeMenuStyleTiles
}

// homeMenuStyleCustomKey is where the choice is stored in the user config.
const homeMenuStyleCustomKey = "home_menu_style"

// homeMenuStyleFromConfig reads the stored style from a config's custom map.
func homeMenuStyleFromConfig(custom map[string]any) homeMenuStyle {
	if custom == nil {
		return homeMenuStyleTiles
	}
	switch v := custom[homeMenuStyleCustomKey].(type) {
	case float64:
		return normaliseHomeMenuStyle(int(v))
	case int:
		return normaliseHomeMenuStyle(v)
	case string:
		return homeMenuStyleFromString(v)
	}
	return homeMenuStyleTiles
}

var _ = fmt.Sprintf
