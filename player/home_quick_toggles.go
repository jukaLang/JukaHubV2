package main

// home_quick_toggles.go — Home screen quick toggles (ROADMAP_LOG.md).
//
// One-tap toggles for brightness, volume and Wi-Fi on the home screen.

import (
	"fmt"
	"strings"
)

// homeQuickToggleKind identifies a toggle.
type homeQuickToggleKind string

const (
	homeQuickToggleBrightness homeQuickToggleKind = "brightness"
	homeQuickToggleVolume     homeQuickToggleKind = "volume"
	homeQuickToggleWifi       homeQuickToggleKind = "wifi"
)

// homeQuickToggle is one toggle's state.
type homeQuickToggle struct {
	Kind  homeQuickToggleKind
	Label string
	On    bool
	Value int
}

// homeQuickToggleLabel returns the display label.
func homeQuickToggleLabel(k homeQuickToggleKind, on bool) string {
	switch k {
	case homeQuickToggleBrightness:
		if on {
			return "Brightness"
		}
		return "Brightness (off)"
	case homeQuickToggleVolume:
		if on {
			return "Volume"
		}
		return "Volume (muted)"
	case homeQuickToggleWifi:
		if on {
			return "Wi-Fi"
		}
		return "Wi-Fi (off)"
	}
	return string(k)
}

// homeQuickToggleCycle toggles on/off.
func homeQuickToggleCycle(t *homeQuickToggle) {
	if t == nil {
		return
	}
	t.On = !t.On
}

// homeQuickToggles returns the default toggle set.
func homeQuickToggles() []homeQuickToggle {
	return []homeQuickToggle{
		{Kind: homeQuickToggleBrightness, Label: "Brightness", On: true, Value: 50},
		{Kind: homeQuickToggleVolume, Label: "Volume", On: true, Value: 50},
		{Kind: homeQuickToggleWifi, Label: "Wi-Fi", On: true, Value: 100},
	}
}

// homeQuickToggleFind returns the toggle of a kind.
func homeQuickToggleFind(toggles []homeQuickToggle, k homeQuickToggleKind) int {
	for i := range toggles {
		if toggles[i].Kind == k {
			return i
		}
	}
	return -1
}

// homeQuickToggleToast returns a toast message.
func homeQuickToggleToast(t homeQuickToggle) string {
	state := "off"
	if t.On {
		state = "on"
	}
	return fmt.Sprintf("%s: %s", strings.Title(string(t.Kind)), state)
}