package main

// realtimeapps_test.go — the hub's own real-time apps must be recognised as
// such (so they get the 60 fps frame budget in the main loop) and Auto
// performance must class them as heavy rather than as a menu (realtimeapps.go,
// autoperf.go). The regression they guard against is JukaLand drawn at a
// menu's idle cadence and on a menu's clock.

import "testing"

// withSceneInFront makes name the scene at the current index for the test.
func withSceneInFront(t *testing.T, name string) {
	t.Helper()
	prevCfg, prevIdx := appConfig, currentSceneIndex
	appConfig = &Config{Scenes: []SceneConfig{{Name: name}}}
	currentSceneIndex = 0
	t.Cleanup(func() {
		appConfig, currentSceneIndex = prevCfg, prevIdx
	})
}

func TestRealtimeAppsAreTheHubOwnMovingPictures(t *testing.T) {
	for _, name := range []string{"JukaLand", chip8SceneName, solitaireSceneName, padsSceneName, synthSceneName} {
		withSceneInFront(t, name)
		if got := realtimeAppName(appConfig); got == "" {
			t.Fatalf("%q is not recognised as a real-time app", name)
		}
		if !realtimeAppActive(appConfig) {
			t.Fatalf("%q is not active while it is the scene in front", name)
		}
	}
}

func TestRealtimeAppsLeaveMenusAlone(t *testing.T) {
	for _, name := range []string{"Home", "Settings", "Patch", "Browser", browserSceneName} {
		withSceneInFront(t, name)
		if realtimeAppActive(appConfig) {
			t.Fatalf("%q was treated as a real-time app", name)
		}
		if got := realtimeAppName(appConfig); got != "" {
			t.Fatalf("%q named %q", name, got)
		}
	}
	// A start before the config is there, or a scene index that points past
	// it, is no app at all and must not panic.
	prevCfg, prevIdx := appConfig, currentSceneIndex
	appConfig, currentSceneIndex = nil, -1
	t.Cleanup(func() { appConfig, currentSceneIndex = prevCfg, prevIdx })
	if realtimeAppActive(appConfig) {
		t.Fatal("no scene was treated as a real-time app")
	}
	appConfig = &Config{Scenes: []SceneConfig{{Name: "JukaLand"}}}
	currentSceneIndex = 2
	if realtimeAppActive(appConfig) {
		t.Fatal("an index past the scenes was treated as a real-time app")
	}
}

func TestAutoPerfClassesRealtimeAppsHeavy(t *testing.T) {
	withSceneInFront(t, "JukaLand")
	key, label, class := autoPerfHubContext(appConfig)
	if class != autoPerfClassHeavy {
		t.Fatalf("JukaLand classed %v, want heavy (a menu's clock left its frames waiting)", class)
	}
	if label != "JukaLand" {
		t.Fatalf("label %q, want JukaLand", label)
	}
	if key == "" || key == "hub:scene:JukaLand" {
		t.Fatalf("key %q, want an app key of its own", key)
	}
	// The scenes Auto already knew keep their own names and class: the new
	// case must not swallow the Synth and Pads.
	for _, name := range []string{synthSceneName, padsSceneName} {
		withSceneInFront(t, name)
		if _, label, class := autoPerfHubContext(appConfig); class != autoPerfClassHeavy || label != realtimeAppScenes[name] {
			t.Fatalf("%q classed %v as %q, want heavy under its own name", name, class, label)
		}
	}
	// A menu stays a menu.
	withSceneInFront(t, "Home")
	if _, _, class := autoPerfHubContext(appConfig); class != autoPerfClassMenu {
		t.Fatalf("Home classed %v, want menu", class)
	}
}
