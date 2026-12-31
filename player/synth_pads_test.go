package main

// synth_pads_test.go — the Pads are a page of the Synth (synth.go): one app in
// the Apps list, the built-in games, search, the Start menu and the Tools Hub,
// while the Pads' own page keeps the Pads' keys, stick and shoulders.

import "testing"

func TestSynthCarriesThePadsPage(t *testing.T) {
	if synthTabNames[synthTabPads] != "Pads" {
		t.Fatalf("page %d = %q, want Pads", synthTabPads, synthTabNames[synthTabPads])
	}
	if synthTabPads != synthTabCount-1 {
		t.Fatalf("the Pads page is page %d of %d, want the last", synthTabPads, synthTabCount)
	}
}

func TestPadsPageIsThePadsWhenItIsOnShow(t *testing.T) {
	prevCfg, prevIdx, prevTab := appConfig, currentSceneIndex, synthUI.tab
	t.Cleanup(func() { appConfig, currentSceneIndex, synthUI.tab = prevCfg, prevIdx, prevTab })
	appConfig = &Config{Scenes: []SceneConfig{{Name: synthSceneName}}}
	currentSceneIndex = 0

	synthUI.tab = synthTabPattern
	if padsSceneActive(appConfig) {
		t.Fatal("the Synth's Pattern page was taken for the Pads")
	}

	synthUI.tab = synthTabPads
	if !padsSceneActive(appConfig) {
		t.Fatal("the Pads page is not the Pads")
	}
	if !synthSceneActive(appConfig) {
		t.Fatal("the Pads page is not the Synth's")
	}

	// The separate scene still works for a config that carries it.
	appConfig = &Config{Scenes: []SceneConfig{{Name: padsSceneName}}}
	if !padsSceneActive(appConfig) {
		t.Fatal("the Pads scene is no longer the Pads")
	}
}

func TestPadsPageTakesEverySynthAction(t *testing.T) {
	for _, in := range []int{
		synthInUp, synthInDown, synthInLeft, synthInRight,
		synthInA, synthInX, synthInY, synthInPlay,
		synthInTabPrev, synthInTabNext, synthInPrev, synthInNext, synthInBack,
	} {
		if synthPadsIn(in) == padsInNone {
			t.Fatalf("action %d has no Pads action", in)
		}
	}
	if synthPadsIn(synthInNone) != padsInNone {
		t.Fatal("no action was mapped to a Pads action")
	}
}

func TestPadsPageLeavesForTheSynthWithBack(t *testing.T) {
	prevCfg, prevIdx, prevTab, prevFrom := appConfig, currentSceneIndex, synthUI.tab, synthUI.padsFrom
	t.Cleanup(func() {
		appConfig, currentSceneIndex, synthUI.tab, synthUI.padsFrom = prevCfg, prevIdx, prevTab, prevFrom
		padsUI.drum, padsUI.br.open = false, false
	})
	appConfig = &Config{Scenes: []SceneConfig{{Name: synthSceneName}}}
	currentSceneIndex = 0

	synthUI.tab, synthUI.padsFrom = synthTabPads, synthTabMix
	synthPadsDo(synthInBack, appConfig)
	if synthUI.tab != synthTabMix {
		t.Fatalf("Back left the Pads page for %q, want Mix", synthTabNames[synthUI.tab])
	}

	// Finger drumming closes first: Back is the Pads' until it is off.
	synthUI.tab = synthTabPads
	padsUI.drum = true
	if !padsTakesBack() {
		t.Fatal("finger drumming does not take Back")
	}
	synthPadsDo(synthInBack, appConfig)
	if synthUI.tab != synthTabPads {
		t.Fatal("Back left the Pads page while finger drumming was on")
	}
	if padsUI.drum {
		t.Fatal("Back did not stop finger drumming")
	}
	// Now that it is off, Back leaves the page.
	synthPadsDo(synthInBack, appConfig)
	if synthUI.tab != synthTabMix {
		t.Fatalf("Back left the Pads page for %q, want Mix", synthTabNames[synthUI.tab])
	}
}

func TestPadsAreListedAndOpenedOnce(t *testing.T) {
	synths := 0
	for _, app := range builtinApplets {
		switch app.Scene {
		case padsSceneName:
			t.Fatalf("the Apps list still lists Pads: %+v", app)
		case synthSceneName:
			synths++
		}
	}
	if synths != 1 {
		t.Fatalf("the Apps list lists the Synth %d times, want once", synths)
	}
	for _, game := range builtInLibraryGames {
		if game.scene == padsSceneName {
			t.Fatalf("the built-in games still list Pads: %+v", game)
		}
	}

	// The Hub's one Synth tile is the way to both: the Pads page is inside it.
	tiles := toolsHubBuildTiles(&Config{Scenes: []SceneConfig{{Name: synthSceneName}}}, toolsHubNet{}, toolsHubSlowValues{}, "")
	hubSynths, hubPads := 0, 0
	for _, tile := range tiles {
		switch tile.id {
		case "synth":
			hubSynths++
		case "pads":
			hubPads++
		}
	}
	if hubSynths != 1 || hubPads != 0 {
		t.Fatalf("Tools Hub tiles: %d Synth, %d Pads; want one Synth and no Pads", hubSynths, hubPads)
	}
}
