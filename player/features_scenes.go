package main

import (
	"fmt"
	"strconv"
	"strings"
)

// ensureFeatureScenes injects user-reachable screens for each of the ten
// feature modules. They are added in memory, like FeaturesHub, so shipped
// configs are untouched.
func ensureFeatureScenes(config *Config) {
	if config == nil {
		return
	}
	ensureSaveStateBrowserScene(config)
	ensureNetplayLobbyScene(config)
	ensureOfflineCacheScene(config)
	ensureAccessibilityPackScene(config)
	ensureParentalScene(config)
	ensurePerfProfileScene(config)
	ensureROMOrganizerScene(config)
	ensureSDGuardrailScene(config)
	ensureThermalScene(config)
	ensureResumeAnywhereScene(config)
	ensureFeatureSceneEntries(config)
}

func ensureFeatureSceneEntries(config *Config) {
	scene := sceneByName(config, featuresHubSceneName)
	if scene == nil {
		return
	}
	buttons := []struct {
		text   string
		target string
	}{
		{"Save states", "SaveStateBrowser"},
		{"Netplay lobby", "NetplayLobby"},
		{"Offline cache", "OfflineCache"},
		{"Accessibility pack", "AccessibilityPack"},
		{"Parental profiles", "ParentalProfiles"},
		{"Performance", "PerfProfiles"},
		{"ROM organizer", "ROMOrganizer"},
		{"SD-card health", "SDGuardrail"},
		{"Thermal", "ThermalScheduler"},
		{"Resume anywhere", "ResumeAnywhere"},
	}
	// Same top as the feature pages: from 400 the fifth row ran under the
	// footer hint bar.
	y := featureGridY
	for i, b := range buttons {
		has := false
		for _, el := range scene.Elements {
			if strings.EqualFold(strings.TrimSpace(el.Trigger), "change_scene:"+b.target) {
				has = true
				break
			}
		}
		if has {
			continue
		}
		scene.Elements = append(scene.Elements, Element{
			Type:          "button",
			Text:          b.text,
			X:             40 + int32(i%2)*300,
			Y:             y + int32(i/2)*56,
			Width:         "280",
			Height:        "48",
			Trigger:       "change_scene:" + b.target,
			TriggerTarget: b.target,
			Color:         "$labelColor",
			BgColor:       "$buttonColor",
		})
	}
}

func upsertScene(config *Config, name string, elems []Element) {
	if idx := sceneIndexExact(config, name); idx >= 0 {
		config.Scenes[idx].Elements = elems
		return
	}
	config.Scenes = append(config.Scenes, SceneConfig{Name: name, Background: "#0B0F17", Elements: elems})
}

// featureGridY is where a feature page's action buttons start. It is fixed:
// the lines above them are drawn in the summary card (featurepage.go), and
// placing the buttons under them pushed the grid off the screen once a list
// grew long. It sits below the page header and its "ACTIONS" caption: at 150
// the caption was printed across the first row of buttons.
const featureGridY int32 = 184

// featureButtonW fits the longest label ("Toggle high contrast") with both
// columns left of the summary card at x=660.
const featureButtonW int32 = 290

func featureButtons(y int32, buttons []struct {
	text    string
	trigger string
}) []Element {
	var out []Element
	for i, b := range buttons {
		out = append(out, Element{
			Type:    "button",
			Text:    b.text,
			X:       40 + int32(i%2)*(featureButtonW+12),
			Y:       y + int32(i/2)*52,
			Width:   StringOrInt(strconv.Itoa(int(featureButtonW))),
			Height:  "44",
			Trigger: b.trigger,
			Color:   "$labelColor",
			BgColor: "$buttonColor",
		})
	}
	return out
}

func ensureSaveStateBrowserScene(config *Config) {
	saveStateSyncFromDisk()
	lines := []string{"Saved states: " + strconv.Itoa(len(saveStateEntries))}
	for _, e := range saveStateEntries {
		label := gmetaStateLabel(gmetaState{Slot: e.Slot})
		shot := ""
		if e.Screenshot != "" {
			shot = " [shot]"
		}
		note := ""
		if e.Note != "" {
			note = " · " + e.Note
		}
		lines = append(lines, fmt.Sprintf("%s: %s%s%s", label, e.GameTitle, shot, note))
	}
	elems := []Element{{Type: "label", Text: "Save-state browser", X: 40, Y: 40, Color: "$labelColor", Font: "big"}}
	y := int32(110)
	for _, line := range lines {
		elems = append(elems, Element{Type: "label", Text: line, X: 40, Y: y, Color: "$labelColor"})
		y += 40
	}
	btnY := featureGridY
	elems = append(elems, featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh", "save_state_refresh"},
		{"Load last", "save_state_load_last"},
		{"Forget last", "save_state_delete_last"},
	})...)
	btnY += 110
	elems = append(elems, Element{Type: "button", Text: "Back", X: 40, Y: btnY, Width: "120", Height: "40", Trigger: "change_scene:FeaturesHub", TriggerTarget: featuresHubSceneName, Color: "$labelColor", BgColor: "$buttonColor"})
	upsertScene(config, "SaveStateBrowser", elems)
}

func ensureNetplayLobbyScene(config *Config) {
	rooms := netplayAvailableRooms()
	lines := []string{"Rooms: " + strconv.Itoa(len(rooms))}
	for i, r := range rooms {
		if i >= 8 {
			lines = append(lines, fmt.Sprintf("…and %d more", len(rooms)-i))
			break
		}
		source := "LAN"
		if r.Source == netplayRoomOnline {
			source = "Online"
		}
		host := r.Nick
		if host == "" {
			host = r.Host
		}
		locked := ""
		if r.Locked {
			locked = " · locked"
		}
		lines = append(lines, fmt.Sprintf("%s · %s — %s%s", source, r.Title, host, locked))
	}
	elems := []Element{{Type: "label", Text: "Netplay lobby", X: 40, Y: 40, Color: "$labelColor", Font: "big"}}
	y := int32(110)
	for _, line := range lines {
		elems = append(elems, Element{Type: "label", Text: line, X: 40, Y: y, Color: "$labelColor"})
		y += 40
	}
	btnY := featureGridY
	elems = append(elems, featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh rooms", "netplay_refresh"},
		{"Host / join", "netplay_create_room"},
		{"Open lobby", "netplay_join_room"},
		{"Reconnect", "netplay_reconnect"},
	})...)
	btnY += 110
	elems = append(elems, Element{Type: "button", Text: "Back", X: 40, Y: btnY, Width: "120", Height: "40", Trigger: "change_scene:FeaturesHub", TriggerTarget: featuresHubSceneName, Color: "$labelColor", BgColor: "$buttonColor"})
	upsertScene(config, "NetplayLobby", elems)
}

func ensureOfflineCacheScene(config *Config) {
	lines := []string{"Cached: " + strconv.Itoa(len(offlineArtworkCache.entries)), "Pending sync: " + strconv.Itoa(len(offlineArtworkCache.pendingSync()))}
	elems := []Element{{Type: "label", Text: "Offline cache", X: 40, Y: 40, Color: "$labelColor", Font: "big"}}
	y := int32(110)
	for _, line := range lines {
		elems = append(elems, Element{Type: "label", Text: line, X: 40, Y: y, Color: "$labelColor"})
		y += 40
	}
	btnY := featureGridY
	elems = append(elems, featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh", "offline_cache_refresh"},
		{"Sync now", "offline_cache_sync"},
		{"Scan library", "offline_cache_scan"},
	})...)
	btnY += 110
	elems = append(elems, Element{Type: "button", Text: "Back", X: 40, Y: btnY, Width: "120", Height: "40", Trigger: "change_scene:FeaturesHub", TriggerTarget: featuresHubSceneName, Color: "$labelColor", BgColor: "$buttonColor"})
	upsertScene(config, "OfflineCache", elems)
}

func ensureAccessibilityPackScene(config *Config) {
	lines := []string{
		"One-handed: " + boolWord(a11yPack.OneHanded),
		"High contrast: " + boolWord(a11yPack.HighContrast),
		"Large hit targets: " + boolWord(a11yPack.LargeHitTargets),
		"Screen reader: " + boolWord(a11yPack.ScreenReader),
		"Text scale: " + strconv.Itoa(a11yPack.TextScale) + "%",
	}
	elems := []Element{{Type: "label", Text: "Accessibility pack", X: 40, Y: 40, Color: "$labelColor", Font: "big"}}
	y := int32(110)
	for _, line := range lines {
		elems = append(elems, Element{Type: "label", Text: line, X: 40, Y: y, Color: "$labelColor"})
		y += 40
	}
	btnY := featureGridY
	elems = append(elems, featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Toggle one-handed", "a11y_toggle_one_handed"},
		{"Toggle high contrast", "a11y_toggle_high_contrast"},
		{"Toggle large targets", "a11y_toggle_large_targets"},
		{"Toggle screen reader", "a11y_toggle_screen_reader"},
		{"Text scale up", "a11y_text_scale_up"},
		{"Apply", "a11y_pack_apply"},
		{"Refresh", "a11y_refresh"},
	})...)
	btnY += 220
	elems = append(elems, Element{Type: "button", Text: "Back", X: 40, Y: btnY, Width: "120", Height: "40", Trigger: "change_scene:FeaturesHub", TriggerTarget: featuresHubSceneName, Color: "$labelColor", BgColor: "$buttonColor"})
	upsertScene(config, "AccessibilityPack", elems)
}

// featureShortName keeps a profile's name short enough for a button.
func featureShortName(name string) string {
	if r := []rune(name); len(r) > 9 {
		return string(r[:8]) + "…"
	}
	return name
}

func ensureParentalScene(config *Config) {
	active := parentalActiveProfile
	if active == "" {
		active = "Off"
	}
	lines := []string{"Profiles: " + strconv.Itoa(len(parentalProfiles)), "Active: " + active}
	for _, p := range parentalProfiles {
		lines = append(lines, fmt.Sprintf("%s (limit %v, used %v, remaining %v)", p.Name, p.DailyLimit, p.UsedToday, parentalTimeRemaining(p.Name)))
	}
	elems := []Element{{Type: "label", Text: "Parental profiles", X: 40, Y: 40, Color: "$labelColor", Font: "big"}}
	y := int32(110)
	for _, line := range lines {
		elems = append(elems, Element{Type: "label", Text: line, X: 40, Y: y, Color: "$labelColor"})
		y += 40
	}
	btnY := featureGridY
	actions := []struct {
		text    string
		trigger string
	}{
		{"Refresh", "parental_refresh"},
		{"Add profile", "parental_add_profile"},
	}
	// The profile actions work on the first profile: name it, and offer
	// them only once there is one.
	if len(parentalProfiles) > 0 {
		name := featureShortName(parentalProfiles[0].Name)
		actions = append(actions, []struct {
			text    string
			trigger string
		}{
			{"Activate " + name, "parental_activate_first"},
			{"Remove " + name, "parental_remove_first"},
			{"Check PIN", "parental_verify_first"},
		}...)
	}
	if parentalActiveProfile != "" {
		actions = append(actions, struct {
			text    string
			trigger string
		}{"Deactivate", "parental_deactivate"})
	}
	elems = append(elems, featureButtons(btnY, actions)...)
	btnY += 160
	elems = append(elems, Element{Type: "button", Text: "Back", X: 40, Y: btnY, Width: "120", Height: "40", Trigger: "change_scene:FeaturesHub", TriggerTarget: featuresHubSceneName, Color: "$labelColor", BgColor: "$buttonColor"})
	upsertScene(config, "ParentalProfiles", elems)
}

func ensurePerfProfileScene(config *Config) {
	lines := []string{"Profiles: " + strconv.Itoa(len(perfProfiles))}
	for _, p := range perfProfiles {
		lines = append(lines, fmt.Sprintf("%s: %s %s vsync=%v", p.GamePath, p.Governor, p.Resolution, p.VSync))
	}
	elems := []Element{{Type: "label", Text: "Performance profiles", X: 40, Y: 40, Color: "$labelColor", Font: "big"}}
	y := int32(110)
	for _, line := range lines {
		elems = append(elems, Element{Type: "label", Text: line, X: 40, Y: y, Color: "$labelColor"})
		y += 40
	}
	btnY := featureGridY
	actions := []struct {
		text    string
		trigger string
	}{
		{"Refresh", "perf_profile_refresh"},
		{"Profile last game", "perf_profile_capture_last"},
		{"Battery profile", "perf_profile_capture_battery"},
	}
	// Both of these change an existing profile.
	if len(perfProfiles) > 0 {
		actions = append(actions, []struct {
			text    string
			trigger string
		}{
			{"Cycle resolution", "perf_profile_cycle_resolution"},
			{"Apply first profile", "perf_profile_apply_first"},
		}...)
	}
	elems = append(elems, featureButtons(btnY, actions)...)
	btnY += 160
	elems = append(elems, Element{Type: "button", Text: "Back", X: 40, Y: btnY, Width: "120", Height: "40", Trigger: "change_scene:FeaturesHub", TriggerTarget: featuresHubSceneName, Color: "$labelColor", BgColor: "$buttonColor"})
	upsertScene(config, "PerfProfiles", elems)
}

func ensureROMOrganizerScene(config *Config) {
	lines := []string{"Entries: " + strconv.Itoa(len(romOrganizeLast)), "Duplicates: " + romOrganizeDupesText()}
	elems := []Element{{Type: "label", Text: "ROM organizer", X: 40, Y: 40, Color: "$labelColor", Font: "big"}}
	y := int32(110)
	for _, line := range lines {
		elems = append(elems, Element{Type: "label", Text: line, X: 40, Y: y, Color: "$labelColor"})
		y += 40
	}
	btnY := featureGridY
	elems = append(elems, featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh", "rom_organize_refresh"},
		{"Detect duplicates", "rom_organize_detect"},
		{"Merge multi-disc", "rom_organize_merge"},
	})...)
	btnY += 110
	elems = append(elems, Element{Type: "button", Text: "Back", X: 40, Y: btnY, Width: "120", Height: "40", Trigger: "change_scene:FeaturesHub", TriggerTarget: featuresHubSceneName, Color: "$labelColor", BgColor: "$buttonColor"})
	upsertScene(config, "ROMOrganizer", elems)
}

func countROMDuplicates() int {
	n := 0
	for _, e := range romOrganizeLast {
		if e.DupeOf != "" {
			n++
		}
	}
	return n
}

func ensureSDGuardrailScene(config *Config) {
	report := sdHealthCached()
	lines := []string{"Free space: " + sdHealthLine(report)}
	if len(report.Findings) == 0 {
		lines = append(lines, "No findings")
	} else {
		lines = append(lines, report.Findings...)
	}
	elems := []Element{{Type: "label", Text: "SD-card health", X: 40, Y: 40, Color: "$labelColor", Font: "big"}}
	y := int32(110)
	for _, line := range lines {
		elems = append(elems, Element{Type: "label", Text: line, X: 40, Y: y, Color: "$labelColor"})
		y += 40
	}
	btnY := featureGridY
	elems = append(elems, featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh", "sd_guardrail_refresh"},
		{"Force check", "sd_guardrail_force"},
	})...)
	btnY += 110
	elems = append(elems, Element{Type: "button", Text: "Back", X: 40, Y: btnY, Width: "120", Height: "40", Trigger: "change_scene:FeaturesHub", TriggerTarget: featuresHubSceneName, Color: "$labelColor", BgColor: "$buttonColor"})
	upsertScene(config, "SDGuardrail", elems)
}

func ensureThermalScene(config *Config) {
	lines := []string{fmt.Sprintf("Paused: %v", thermalSchedPaused), "Temperature: " + thermalTempText(thermalTempC())}
	elems := []Element{{Type: "label", Text: "Thermal scheduling", X: 40, Y: 40, Color: "$labelColor", Font: "big"}}
	y := int32(110)
	for _, line := range lines {
		elems = append(elems, Element{Type: "label", Text: line, X: 40, Y: y, Color: "$labelColor"})
		y += 40
	}
	btnY := featureGridY
	elems = append(elems, featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh", "thermal_sched_refresh"},
		{"Toggle pause", "thermal_sched_toggle"},
		{"Check now", "thermal_sched_tick"},
	})...)
	btnY += 110
	elems = append(elems, Element{Type: "button", Text: "Back", X: 40, Y: btnY, Width: "120", Height: "40", Trigger: "change_scene:FeaturesHub", TriggerTarget: featuresHubSceneName, Color: "$labelColor", BgColor: "$buttonColor"})
	upsertScene(config, "ThermalScheduler", elems)
}

func ensureResumeAnywhereScene(config *Config) {
	lines := []string{}
	if resumeAnywhereMarker.GamePath == "" {
		lines = append(lines, "No resume marker")
	} else {
		lines = append(lines, "Game: "+resumeAnywhereMarker.Title)
		lines = append(lines, "Saved: "+resumeAnywhereMarker.SavedAt.Format(timeFormat))
	}
	elems := []Element{{Type: "label", Text: "Resume anywhere", X: 40, Y: 40, Color: "$labelColor", Font: "big"}}
	y := int32(110)
	for _, line := range lines {
		elems = append(elems, Element{Type: "label", Text: line, X: 40, Y: y, Color: "$labelColor"})
		y += 40
	}
	btnY := featureGridY
	elems = append(elems, featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh", "resume_anywhere_refresh"},
		{"Mark last game", "resume_anywhere_mark_last"},
		{"Restore", "resume_anywhere_restore"},
		{"Clear", "resume_anywhere_clear"},
	})...)
	btnY += 160
	elems = append(elems, Element{Type: "button", Text: "Back", X: 40, Y: btnY, Width: "120", Height: "40", Trigger: "change_scene:FeaturesHub", TriggerTarget: featuresHubSceneName, Color: "$labelColor", BgColor: "$buttonColor"})
	upsertScene(config, "ResumeAnywhere", elems)
}

func boolWord(b bool) string {
	if b {
		return "On"
	}
	return "Off"
}

var timeFormat = "2006-01-02 15:04:05"
