package main

import "testing"

// TestLegacySettingsScenesOpenTheirSection pins the promise the settings hub
// makes in setui.go: the old page names still open the hub on the section they
// became, even if another section was open last. A deep link keeps its own
// section, and an unknown name leaves the last section alone.
func TestLegacySettingsScenesOpenTheirSection(t *testing.T) {
	general := setSectionIndex("general")
	display := setSectionIndex("display")
	power := setSectionIndex("power")
	if general < 0 || display < 0 || power < 0 {
		t.Fatalf("sections missing: general=%d display=%d power=%d", general, display, power)
	}
	last := 0
	for _, tc := range []struct {
		scene string
		want  int
	}{
		{"SettingsGeneral", general},
		{"SettingsAppearance", display},
		{"SettingsSmart", power},
	} {
		if got := setHubSectionForVisit(tc.scene, last, false); got != tc.want {
			t.Errorf("%s opened section %d, want %d", tc.scene, got, tc.want)
		}
		// A deep link names its own section; the legacy name must not win.
		keep := display
		if got := setHubSectionForVisit(tc.scene, keep, true); got != keep {
			t.Errorf("%s with deep link opened section %d, want %d", tc.scene, got, keep)
		}
	}
	if got := setHubSectionForVisit("Settings", display, false); got != display {
		t.Errorf("plain Settings opened section %d, want the last one %d", got, display)
	}
	if got := setHubSectionForVisit("SomeOtherScene", display, false); got != display {
		t.Errorf("unrelated scene opened section %d, want the last one %d", got, display)
	}
}
