package main

import (
	"strconv"
	"testing"
)

// TestFeaturePagesAreRegisteredAndParseRows covers the generated feature
// screens' shared page: every page name has a module, and the summary card
// splits "Label: Value" lines, full-width messages and empty values the way
// the renderer expects.
func TestFeaturePagesAreRegisteredAndParseRows(t *testing.T) {
	for name := range featurePageInfos {
		m, ok := lookupScene(name)
		if !ok {
			t.Fatalf("feature page %q has no scene module", name)
		}
		if m.sceneName() != name {
			t.Fatalf("feature page %q registered as %q", name, m.sceneName())
		}
	}
	for _, tc := range []struct {
		in         string
		label, val string
	}{
		{"Saved states: 0", "Saved states", "0"},
		{"Free space: 475.6 GiB total, 23.0 GiB free", "Free space", "475.6 GiB total, 23.0 GiB free"},
		{"Saved: 2026-12-22 01:36:06", "Saved", "2026-12-22 01:36:06"},
		{"No findings", "No findings", ""},
		{"SD findings: ", "SD findings", "None"},
		{"Resume marker: ", "Resume marker", "None"},
		{"Paused: false", "Paused", "Off"},
		{"Paused: true", "Paused", "On"},
		{`C:\\Games\\x.zip: performance profile vsync=true`, `C:\\Games\\x.zip`, "performance profile vsync=true"},
	} {
		row := featurePageRowFrom(tc.in)
		if row.label != tc.label || row.value != tc.val {
			t.Errorf("featurePageRowFrom(%q) = %q / %q, want %q / %q",
				tc.in, row.label, row.value, tc.label, tc.val)
		}
	}
}

// TestFeatureButtonsStayInTheLeftColumn keeps the action grid clear of the
// summary card (which starts at x=660 in the 1280x720 design) and of the
// footer band, including the seven-button Accessibility page.
func TestFeatureButtonsStayInTheLeftColumn(t *testing.T) {
	buttons := []struct {
		text    string
		trigger string
	}{
		{"One", "one"}, {"Two", "two"}, {"Three", "three"}, {"Four", "four"},
		{"Five", "five"}, {"Six", "six"}, {"Seven", "seven"},
	}
	els := featureButtons(featureGridY, buttons)
	if len(els) != len(buttons) {
		t.Fatalf("got %d buttons, want %d", len(els), len(buttons))
	}
	for _, el := range els {
		w, _ := strconv.Atoi(string(el.Width))
		h, _ := strconv.Atoi(string(el.Height))
		if el.X < 0 || el.X+int32(w) > 660 {
			t.Errorf("%q x=%d w=%d reaches the summary column at 660", el.Text, el.X, w)
		}
		if el.Y < featureGridY || el.Y+int32(h) > 664 {
			t.Errorf("%q y=%d h=%d leaves the page area (grid top %d, footer 664)",
				el.Text, el.Y, h, featureGridY)
		}
	}
}
