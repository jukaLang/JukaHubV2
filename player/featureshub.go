package main

import (
	"strconv"
	"strings"
)

const featuresHubSceneName = "FeaturesHub"

func ensureFeaturesHubScene(config *Config) {
	if config == nil || sceneByName(config, featuresHubSceneName) != nil {
		return
	}
	elems := []Element{
		{Type: "label", Text: "JukaHub features", X: 40, Y: 40, Color: "$labelColor", Font: "big"},
		{Type: "label", Text: "Save states: " + strconv.Itoa(len(saveStateEntries)), X: 40, Y: 110, Color: "$labelColor"},
		{Type: "label", Text: "Netplay rooms: " + strconv.Itoa(len(netplayAvailableRooms())), X: 40, Y: 150, Color: "$labelColor"},
		{Type: "label", Text: "Offline pending: " + strconv.Itoa(len(offlineArtworkCache.pendingSync())), X: 40, Y: 190, Color: "$labelColor"},
		{Type: "label", Text: "Accessibility text scale: " + strconv.Itoa(a11yPack.TextScale) + "%", X: 40, Y: 230, Color: "$labelColor"},
		{Type: "label", Text: "Resume marker: " + resumeAnywhereMarker.Title, X: 40, Y: 270, Color: "$labelColor"},
		{Type: "label", Text: "SD findings: " + strings.Join(sdHealthCached().Findings, "; "), X: 40, Y: 310, Color: "$labelColor"},
		{Type: "label", Text: "ROM duplicates: " + strconv.Itoa(countROMDuplicates()), X: 40, Y: 350, Color: "$labelColor"},
	}
	config.Scenes = append(config.Scenes, SceneConfig{
		Name:       featuresHubSceneName,
		Background: "#0B0F17",
		Elements:   elems,
	})
}

func ensureFeaturesHubEntry(config *Config) {
	scene := settingsGeneralScene(config)
	if scene == nil {
		return
	}
	for _, el := range scene.Elements {
		if strings.EqualFold(strings.TrimSpace(el.Trigger), "change_scene:"+featuresHubSceneName) {
			return
		}
	}
	scene.Elements = append(scene.Elements, Element{
		Type:          "button",
		Text:          "Features hub",
		X:             40,
		Y:             560,
		Width:         "280",
		Height:        "48",
		Trigger:       "change_scene:" + featuresHubSceneName,
		TriggerTarget: featuresHubSceneName,
		Color:         "$labelColor",
		BgColor:       "$buttonColor",
	})
}
