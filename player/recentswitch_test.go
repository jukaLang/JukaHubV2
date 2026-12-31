package main

import (
	"reflect"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestRecentSceneIndices(t *testing.T) {
	oldHistory, oldScene := sceneHistory, currentSceneIndex
	defer func() { sceneHistory, currentSceneIndex = oldHistory, oldScene }()
	config := &Config{Scenes: []SceneConfig{
		{Name: "Main"}, {Name: "Tube"}, {Name: "Games"}, {Name: "Settings"},
	}}
	currentSceneIndex = 1
	sceneHistory = []int{0, 2, 0, 3, -1, 99, 2}

	got := recentSceneIndices(config, 5)
	want := []int{2, 3, 0}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("recent = %v, want %v", got, want)
	}
	if limited := recentSceneIndices(config, 2); !reflect.DeepEqual(limited, []int{2, 3}) {
		t.Fatalf("limit = %v", limited)
	}
	if nilConfig := recentSceneIndices(nil, 5); len(nilConfig) != 0 {
		t.Fatalf("nil config = %v", nilConfig)
	}
	if zero := recentSceneIndices(config, 0); len(zero) != 0 {
		t.Fatalf("zero limit = %v", zero)
	}
}

func TestRecentChordKey(t *testing.T) {
	oldHistory, oldScene := sceneHistory, currentSceneIndex
	defer func() { sceneHistory, currentSceneIndex = oldHistory, oldScene }()
	config := &Config{Scenes: []SceneConfig{{Name: "Main"}, {Name: "Games"}}}
	sceneHistory = []int{0}
	currentSceneIndex = 1

	event := func(sym sdl.Keycode, mod uint16, repeat uint8) *sdl.KeyboardEvent {
		return &sdl.KeyboardEvent{Type: sdl.KEYDOWN, Repeat: repeat, Keysym: sdl.Keysym{Sym: sym, Mod: mod}}
	}
	if !recentChordKey(event(sdl.K_TAB, sdl.KMOD_CTRL, 0), config) {
		t.Fatal("Ctrl+Tab did not open the switcher")
	}
	if !recentChordKey(event(sdl.K_TAB, sdl.KMOD_LALT, 0), config) {
		t.Fatal("Alt+Tab delivered by SDL did not open the switcher")
	}
	for _, bad := range []*sdl.KeyboardEvent{
		event(sdl.K_TAB, 0, 0),
		event(sdl.K_TAB, sdl.KMOD_CTRL, 1),
		event(sdl.K_a, sdl.KMOD_CTRL, 0),
		event(sdl.K_TAB, sdl.KMOD_LALT|sdl.KMOD_RALT, 0),
		event(sdl.K_TAB, sdl.KMOD_CTRL|sdl.KMOD_LALT, 0),
	} {
		if recentChordKey(bad, config) {
			t.Fatalf("chord accepted %v", bad.Keysym)
		}
	}
}

func TestRecentStartHoldTiming(t *testing.T) {
	if recentStartHeld(0) {
		t.Fatal("a zero-length press counted as a hold")
	}
	if recentStartHeld(recentHoldMs - 1) {
		t.Fatalf("a %d ms press counted as a hold", recentHoldMs-1)
	}
	if !recentStartHeld(recentHoldMs) {
		t.Fatalf("a %d ms press was not a hold", recentHoldMs)
	}
	if !recentStartHeld(recentHoldMs * 4) {
		t.Fatal("a long press was not a hold")
	}
}

func TestRecentStartRelease(t *testing.T) {
	oldHistory, oldScene, oldMenu, oldHold := sceneHistory, currentSceneIndex, tb, recentStartHold
	defer func() {
		sceneHistory, currentSceneIndex, tb, recentStartHold = oldHistory, oldScene, oldMenu, oldHold
	}()
	config := &Config{Scenes: []SceneConfig{{Name: "Main"}, {Name: "Games"}}}
	sceneHistory = []int{0}
	currentSceneIndex = 1
	tb = startMenuState{}
	recentStartHold = recentStartHoldState{}
	up := func(which sdl.JoystickID) *sdl.ControllerButtonEvent {
		return &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONUP, Button: sdl.CONTROLLER_BUTTON_START, Which: which}
	}

	// Nothing armed: the release belongs to someone else.
	if recentStartRelease(up(0), config) {
		t.Fatal("an unarmed release was consumed")
	}
	// A hold opens the sheet and consumes the release. SDL's clock starts near
	// zero, so wait until a press that long ago can exist.
	for sdl.GetTicks64() <= recentHoldMs+20 {
		sdl.Delay(20)
	}
	recentStartHold = recentStartHoldState{armed: true, which: 0, at: sdl.GetTicks64() - recentHoldMs - 20}
	if !recentStartRelease(up(0), config) {
		t.Fatal("a hold was not consumed")
	}
	if !tbxSheetVisible(config) {
		t.Fatal("a held Start did not open the recent-screens sheet")
	}
	tbxCloseSheet()

	// A tap opens the Start menu instead of the sheet.
	tb = startMenuState{}
	recentStartHold = recentStartHoldState{armed: true, which: 0, at: sdl.GetTicks64()}
	if !recentStartRelease(up(0), config) {
		t.Fatal("a tap was not consumed")
	}
	if !tb.startOpen {
		t.Fatal("a Start tap did not open the Start menu")
	}

	// Another pad's release does not settle this press, and the press is not
	// left armed for a later release.
	tb = startMenuState{}
	recentStartHold = recentStartHoldState{armed: true, which: 0, at: sdl.GetTicks64() - recentHoldMs - 20}
	if recentStartRelease(up(1), config) {
		t.Fatal("another pad's release was consumed")
	}
	if recentStartRelease(up(0), config) {
		t.Fatal("the press stayed armed after another pad's release")
	}
}

func TestRecentScreensSheetListsRecentScenes(t *testing.T) {
	oldHistory, oldScene := sceneHistory, currentSceneIndex
	defer func() { sceneHistory, currentSceneIndex = oldHistory, oldScene }()
	config := &Config{Scenes: []SceneConfig{{Name: "Main"}, {Name: "Games"}}}
	sceneHistory = []int{0}
	currentSceneIndex = 1
	openRecentScreensSheet(config)
	if !tbxSheetVisible(config) {
		t.Fatal("the switcher did not open a sheet")
	}
	if len(tbxSheet.spec.buttons) != 1 || tbxSheet.spec.buttons[0].label != "Main" {
		t.Fatalf("buttons = %+v", tbxSheet.spec.buttons)
	}
	tbxCloseSheet()
}
