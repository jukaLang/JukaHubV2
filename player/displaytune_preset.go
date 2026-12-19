package main

// displaytune_preset.go — ready-made picture looks for Settings → Display.
//
// One row above the four picture controls (displaytune.go) applies a set of
// offsets at once: Standard, Vivid, Intense, Warm, Cool or Muted. The offsets
// are stored in the same Custom keys as the rows below and written through
// the same displayTuneApply path, so a preset works on the panel's driver
// and on JukaHub's own layer alike. Moving one of the four rows by hand
// clears the preset key: the row then reads Custom.

import (
	"strconv"
)

const displayTunePresetKey = "display_preset"

// displayTunePreset is one look: its value, label, line, and the offset each
// control takes (missing means 0). Keys are the control Custom keys.
type displayTunePreset struct {
	value string
	label string
	note  string
	offs  map[string]int
}

var displayTunePresets = []displayTunePreset{
	{value: "standard", label: "Standard", note: "The firmware's picture, every control at its default", offs: map[string]int{}},
	{value: "vivid", label: "Vivid", note: "Stronger colour and a little more contrast", offs: map[string]int{
		"display_contrast": 2, "display_saturation": 4, "display_exposure": 1,
	}},
	{value: "intense", label: "Intense", note: "Deep colour and bright highlights", offs: map[string]int{
		"display_contrast": 3, "display_saturation": 5, "display_exposure": 2, "display_colortemp": 2,
	}},
	{value: "warm", label: "Warm", note: "A sunset tint, easier on the eyes", offs: map[string]int{
		"display_contrast": 1, "display_saturation": 1, "display_colortemp": -8,
	}},
	{value: "cool", label: "Cool", note: "A crisp, blue-white picture", offs: map[string]int{
		"display_contrast": 1, "display_exposure": 1, "display_colortemp": 8,
	}},
	{value: "muted", label: "Muted", note: "Softer colour and lower contrast", offs: map[string]int{
		"display_contrast": -2, "display_saturation": -4, "display_exposure": -1,
	}},
}

func displayTunePresetFor(value string) (displayTunePreset, bool) {
	for _, p := range displayTunePresets {
		if p.value == value {
			return p, true
		}
	}
	return displayTunePreset{}, false
}

// displayTunePresetStored reads the preset key; "" when none is stored.
func displayTunePresetStored(c *Config) string {
	if c == nil {
		return ""
	}
	v, ok := customString(c.Variables.Custom, displayTunePresetKey)
	if !ok {
		return ""
	}
	if _, found := displayTunePresetFor(v); !found {
		return ""
	}
	return v
}

// displayTuneApplyPreset writes the preset's offsets into the Custom keys and
// puts the picture on screen. Controls this display cannot drive are left as
// they are. Main thread.
func displayTuneApplyPreset(c *Config, p displayTunePreset) {
	if c == nil {
		return
	}
	ledPanelEnsureKeys(c)
	for _, ctl := range displayTuneControls {
		off := p.offs[ctl.key]
		if !displayTuneUsable(ctl) {
			continue
		}
		if off == 0 {
			delete(c.Variables.Custom, ctl.key)
			if _, stored := displayTuneBases(c)[ctl.node]; !stored {
				continue
			}
		} else {
			c.Variables.Custom[ctl.key] = strconv.Itoa(off)
		}
		displayTuneApply(c, ctl)
	}
	c.Variables.Custom[displayTunePresetKey] = p.value
	displayTuneSoftSync(c)
	ledPanelPersist(c)
}

// displayTunePresetRow is the "Picture look" row above the four controls.
func displayTunePresetRow() setRow {
	opts := make([]setOption, 0, len(displayTunePresets))
	for _, p := range displayTunePresets {
		opts = append(opts, setOption{Value: p.value, Label: p.label, Note: p.note})
	}
	return setRow{
		ID: displayTunePresetKey, Label: "Picture look", Kind: setKindChoice, Clamp: true,
		Detail: func(c *Config) string {
			if p, ok := displayTunePresetFor(displayTunePresetStored(c)); ok {
				return p.note
			}
			return "Custom settings from the rows below"
		},
		Options: func(*Config) []setOption { return opts },
		Current: func(c *Config) int {
			stored := displayTunePresetStored(c)
			for i, p := range displayTunePresets {
				if p.value == stored {
					return i
				}
			}
			return 0
		},
		Choose: func(c *Config, value string) {
			p, ok := displayTunePresetFor(value)
			if !ok {
				return
			}
			displayTuneApplyPreset(c, p)
			setToast("Picture look: " + p.label)
		},
	}
}
