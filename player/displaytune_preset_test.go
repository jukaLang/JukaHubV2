package main

import (
	"sync"
	"testing"
)

// TestDisplayTunePresetAppliesAndClearsOnHandEdit checks the Picture look row:
// a preset writes every usable control offset and node, Standard puts them
// back, and moving a control row by hand clears the preset name.
func TestDisplayTunePresetAppliesAndClearsOnHandEdit(t *testing.T) {
	c := cursorTestConfig(map[string]interface{}{})
	prevProbe, prevRead, prevWrite := displayTuneProbeFn, displayTuneReadFn, displayTuneWriteFn
	writes := map[string]int{}
	displayTuneProbeFn = func(string) bool { return true }
	displayTuneReadFn = func(string) (int, bool) { return 10, true }
	displayTuneWriteFn = func(node string, v int) error {
		writes[node] = v
		return nil
	}
	displayTuneAvail.once = sync.Once{}
	displayTuneAvail.ok = nil
	defer func() {
		displayTuneProbeFn, displayTuneReadFn, displayTuneWriteFn = prevProbe, prevRead, prevWrite
		displayTuneAvail.once = sync.Once{}
		displayTuneAvail.ok = nil
	}()

	row := displayTunePresetRow()
	if row.Current(c) != 0 {
		t.Fatalf("new config preset = %d, want 0 (Standard)", row.Current(c))
	}

	row.Choose(c, "vivid")
	if got := customStringValue(c.Variables.Custom, displayTunePresetKey); got != "vivid" {
		t.Fatalf("stored preset = %q, want vivid", got)
	}
	if got := customStringValue(c.Variables.Custom, "display_saturation"); got != "4" {
		t.Errorf("vivid saturation = %q, want 4", got)
	}
	if writes["enhance_saturation"] != 14 || writes["enhance_contrast"] != 12 || writes["enhance_bright"] != 11 {
		t.Errorf("vivid writes = %v, want baseline 10 plus the look's offsets", writes)
	}
	if row.Current(c) != 1 {
		t.Errorf("Current after vivid = %d, want 1", row.Current(c))
	}

	// Moving one control by hand makes the picture custom.
	displayTuneRow("display_contrast").Choose(c, "3")
	if _, ok := c.Variables.Custom[displayTunePresetKey]; ok {
		t.Error("hand-edited control left the preset name behind")
	}
	if row.Detail(c) != "Custom settings from the rows below" {
		t.Errorf("detail after hand edit = %q", row.Detail(c))
	}

	row.Choose(c, "standard")
	if got := customStringValue(c.Variables.Custom, displayTunePresetKey); got != "standard" {
		t.Fatalf("standard preset = %q", got)
	}
	if _, ok := c.Variables.Custom["display_saturation"]; ok {
		t.Error("standard left the saturation offset behind")
	}
	if writes["enhance_saturation"] != 10 {
		t.Errorf("standard saturation write = %d, want baseline 10", writes["enhance_saturation"])
	}
}
