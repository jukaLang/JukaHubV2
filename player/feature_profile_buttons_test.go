package main

import "testing"

// Actions on a profile show only once a profile exists, and name it.
func TestParentalButtonsNeedAProfile(t *testing.T) {
	profiles, active := parentalProfiles, parentalActiveProfile
	t.Cleanup(func() { parentalProfiles, parentalActiveProfile = profiles, active })
	parentalProfiles, parentalActiveProfile = nil, ""

	triggers := func() map[string]string {
		config := &Config{}
		ensureParentalScene(config)
		out := map[string]string{}
		for _, s := range config.Scenes {
			for _, e := range s.Elements {
				if e.Type == "button" {
					out[e.Trigger] = e.Text
				}
			}
		}
		return out
	}
	got := triggers()
	for _, id := range []string{"parental_activate_first", "parental_remove_first", "parental_verify_first", "parental_deactivate"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s offered with no profile", id)
		}
	}
	parentalProfiles = []ParentalProfile{{Name: "Child"}}
	if got := triggers()["parental_remove_first"]; got != "Remove Child" {
		t.Errorf("remove button = %q", got)
	}
}
