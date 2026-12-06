package main

import "testing"

// A Smart Pro S owner reported text that was nearly invisible over a bright
// wallpaper and had to find the fix "blind" in Settings. Both vision switches
// now sit in Quick Settings, one press from any screen; this pins that they
// are offered there and reach the same tokens the Accessibility page uses.
func TestQuickSettingsVisionComfortSwitches(t *testing.T) {
	oldA11y, oldQS, oldConfig := a11y, qs, appConfig
	defer func() {
		a11y, qs, appConfig = oldA11y, oldQS, oldConfig
	}()
	resetA11yForTest()
	qsInit()
	appConfig = &Config{}

	cases := []struct {
		action qsAction
		label  string
		key    string
		get    func() bool
	}{
		{qsActionReduceTransparency, "Reduce transparency", a11yKeyReduceTransparency, func() bool { return a11y.reduceTransparency }},
		{qsActionIncreaseContrast, "Increase contrast", a11yKeyIncreaseContrast, func() bool { return a11y.increaseContrast }},
	}
	for _, tc := range cases {
		idx := -1
		for i := range qs.toggles {
			if qs.toggles[i].Action == tc.action {
				idx = i
			}
		}
		if idx < 0 {
			t.Fatalf("Quick Settings has no %q switch", tc.label)
		}
		if !qs.toggles[idx].Available {
			t.Fatalf("the %q switch is unavailable", tc.label)
		}
		if qs.toggles[idx].Label != tc.label {
			t.Fatalf("switch label is %q, want %q", qs.toggles[idx].Label, tc.label)
		}
		if err := qsApplyToggle(&qs.toggles[idx], true); err != nil {
			t.Fatalf("turning %q on: %v", tc.label, err)
		}
		if !tc.get() {
			t.Fatalf("the %q switch did not reach the a11y token", tc.label)
		}
		if appConfig.Variables.Custom[tc.key] != true {
			t.Fatalf("the %q switch did not store its value: %v", tc.label, appConfig.Variables.Custom)
		}
		if err := qsApplyToggle(&qs.toggles[idx], false); err != nil {
			t.Fatalf("turning %q off: %v", tc.label, err)
		}
		if tc.get() {
			t.Fatalf("the %q switch did not turn the token off", tc.label)
		}
	}

	// The panel's tile layout must offer the two buttons too, or a user on
	// the default grid would never see the switches the list carries.
	for _, id := range []string{"solidglass", "contrast"} {
		spec, ok := qsSpecFor(id)
		if !ok {
			t.Fatalf("Quick Settings tiles have no %q button", id)
		}
		if spec.Kind != qsKindToggle {
			t.Fatalf("%q is not a switch", id)
		}
	}
}
