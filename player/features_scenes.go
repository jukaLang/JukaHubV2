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
		{"Save-state browser", "SaveStateBrowser"},
		{"Netplay lobby", "NetplayLobby"},
		{"Offline cache", "OfflineCache"},
		{"Accessibility pack", "AccessibilityPack"},
		{"Parental profiles", "ParentalProfiles"},
		{"Performance profiles", "PerfProfiles"},
		{"ROM organizer", "ROMOrganizer"},
		{"SD-card health", "SDGuardrail"},
		{"Thermal scheduling", "ThermalScheduler"},
		{"Resume anywhere", "ResumeAnywhere"},
	}
	y := int32(400)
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

func simpleScene(config *Config, name, title string, lines []string) {
	if sceneByName(config, name) != nil {
		return
	}
	elems := []Element{{Type: "label", Text: title, X: 40, Y: 40, Color: "$labelColor", Font: "big"}}
	y := int32(110)
	for _, line := range lines {
		elems = append(elems, Element{Type: "label", Text: line, X: 40, Y: y, Color: "$labelColor"})
		y += 40
	}
	elems = append(elems, Element{Type: "button", Text: "Back", X: 40, Y: y + 20, Width: "120", Height: "40", Trigger: "change_scene:FeaturesHub", TriggerTarget: featuresHubSceneName, Color: "$labelColor", BgColor: "$buttonColor"})
	upsertScene(config, name, elems)
}

func upsertScene(config *Config, name string, elems []Element) {
	if idx := sceneIndexExact(config, name); idx >= 0 {
		config.Scenes[idx].Elements = elems
		return
	}
	config.Scenes = append(config.Scenes, SceneConfig{Name: name, Background: "#0B0F17", Elements: elems})
}

func featureButtons(y int32, buttons []struct {
	text    string
	trigger string
}) []Element {
	var out []Element
	for i, b := range buttons {
		out = append(out, Element{
			Type:    "button",
			Text:    b.text,
			X:       40 + int32(i%2)*220,
			Y:       y + int32(i/2)*52,
			Width:   "200",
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
	btnY := y + 10
	for _, b := range featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh", "save_state_refresh"},
		{"Load last", "save_state_load_last"},
		{"Forget last", "save_state_delete_last"},
	}) {
		elems = append(elems, b)
	}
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
	btnY := y + 10
	for _, b := range featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh rooms", "netplay_refresh"},
		{"Host / join", "netplay_create_room"},
		{"Open lobby", "netplay_join_room"},
		{"Reconnect", "netplay_reconnect"},
	}) {
		elems = append(elems, b)
	}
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
	btnY := y + 10
	for _, b := range featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh", "offline_cache_refresh"},
		{"Sync now", "offline_cache_sync"},
		{"Scan library", "offline_cache_scan"},
	}) {
		elems = append(elems, b)
	}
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
	btnY := y + 10
	for _, b := range featureButtons(btnY, []struct {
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
	}) {
		elems = append(elems, b)
	}
	btnY += 220
	elems = append(elems, Element{Type: "button", Text: "Back", X: 40, Y: btnY, Width: "120", Height: "40", Trigger: "change_scene:FeaturesHub", TriggerTarget: featuresHubSceneName, Color: "$labelColor", BgColor: "$buttonColor"})
	upsertScene(config, "AccessibilityPack", elems)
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
	btnY := y + 10
	for _, b := range featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh", "parental_refresh"},
		{"Add profile", "parental_add_profile"},
		{"Activate first", "parental_activate_first"},
		{"Deactivate", "parental_deactivate"},
		{"Remove first", "parental_remove_first"},
		{"Verify first PIN", "parental_verify_first"},
	}) {
		elems = append(elems, b)
	}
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
	btnY := y + 10
	for _, b := range featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh", "perf_profile_refresh"},
		{"Profile last game", "perf_profile_capture_last"},
		{"Battery profile", "perf_profile_capture_battery"},
		{"Cycle resolution", "perf_profile_cycle_resolution"},
		{"Apply first", "perf_profile_apply_first"},
	}) {
		elems = append(elems, b)
	}
	btnY += 160
	elems = append(elems, Element{Type: "button", Text: "Back", X: 40, Y: btnY, Width: "120", Height: "40", Trigger: "change_scene:FeaturesHub", TriggerTarget: featuresHubSceneName, Color: "$labelColor", BgColor: "$buttonColor"})
	upsertScene(config, "PerfProfiles", elems)
}

func ensureROMOrganizerScene(config *Config) {
	lines := []string{"Entries: " + strconv.Itoa(len(romOrganizeLast)), "Duplicates: " + strconv.Itoa(countROMDuplicates())}
	elems := []Element{{Type: "label", Text: "ROM organizer", X: 40, Y: 40, Color: "$labelColor", Font: "big"}}
	y := int32(110)
	for _, line := range lines {
		elems = append(elems, Element{Type: "label", Text: line, X: 40, Y: y, Color: "$labelColor"})
		y += 40
	}
	btnY := y + 10
	for _, b := range featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh", "rom_organize_refresh"},
		{"Detect duplicates", "rom_organize_detect"},
		{"Merge multi-disc", "rom_organize_merge"},
	}) {
		elems = append(elems, b)
	}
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
	btnY := y + 10
	for _, b := range featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh", "sd_guardrail_refresh"},
		{"Force check", "sd_guardrail_force"},
	}) {
		elems = append(elems, b)
	}
	btnY += 110
	elems = append(elems, Element{Type: "button", Text: "Back", X: 40, Y: btnY, Width: "120", Height: "40", Trigger: "change_scene:FeaturesHub", TriggerTarget: featuresHubSceneName, Color: "$labelColor", BgColor: "$buttonColor"})
	upsertScene(config, "SDGuardrail", elems)
}

func ensureThermalScene(config *Config) {
	lines := []string{fmt.Sprintf("Paused: %v", thermalSchedPaused), fmt.Sprintf("Temp: %.1f C", thermalTempC())}
	elems := []Element{{Type: "label", Text: "Thermal scheduling", X: 40, Y: 40, Color: "$labelColor", Font: "big"}}
	y := int32(110)
	for _, line := range lines {
		elems = append(elems, Element{Type: "label", Text: line, X: 40, Y: y, Color: "$labelColor"})
		y += 40
	}
	btnY := y + 10
	for _, b := range featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh", "thermal_sched_refresh"},
		{"Toggle pause", "thermal_sched_toggle"},
		{"Tick", "thermal_sched_tick"},
	}) {
		elems = append(elems, b)
	}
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
	btnY := y + 10
	for _, b := range featureButtons(btnY, []struct {
		text    string
		trigger string
	}{
		{"Refresh", "resume_anywhere_refresh"},
		{"Mark last game", "resume_anywhere_mark_last"},
		{"Restore", "resume_anywhere_restore"},
		{"Clear", "resume_anywhere_clear"},
	}) {
		elems = append(elems, b)
	}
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
