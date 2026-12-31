package main

import (
	"sync"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// stockTrimuiSmartProForTest pins the device, firmware and platform for the
// Select → Quick menu tests. Restores everything it touched.
func stockTrimuiSmartProForTest(t *testing.T, model DeviceModel, firmware string) {
	t.Helper()
	prevPlatform := platform
	prevOnce := deviceModelOnce
	prevModel := deviceModelCache
	prevSource := deviceSourceCache
	prevEvidence := deviceEvidenceCache
	prevFW := jukaosFirmwareName
	prevNative := jukaosNativeActive
	prevVK := virtualKeyboardActive
	prevA11y := a11y.keys
	t.Cleanup(func() {
		platform = prevPlatform
		deviceModelOnce = prevOnce
		deviceModelCache = prevModel
		deviceSourceCache = prevSource
		deviceEvidenceCache = prevEvidence
		jukaosFirmwareName = prevFW
		jukaosNativeActive = prevNative
		virtualKeyboardActive = prevVK
		a11y.keys = prevA11y
	})
	platform = &trimuiLinuxPlatform{}
	deviceModelOnce = new(sync.Once)
	deviceModelOnce.Do(func() {}) // keep the pinned cache instead of detecting the host
	deviceModelCache = model
	deviceSourceCache = "test"
	deviceEvidenceCache = deviceIdentity{}
	jukaosFirmwareName = func() string { return firmware }
	jukaosNativeActive = func() bool { return false }
	virtualKeyboardActive = false
	a11y.keys = nil
}

func TestTrimuiSelectOpensQuickMenuPress(t *testing.T) {
	stockTrimuiSmartProForTest(t, DeviceTrimuiSmartPro, "TrimUI")
	cfg := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	press := func(raw, mapped uint8, which sdl.JoystickID, c *Config) bool {
		e := &sdl.ControllerButtonEvent{
			Type:   sdl.CONTROLLERBUTTONDOWN,
			Button: mapped,
			Which:  which,
		}
		return trimuiSelectQuickMenuPress(e, raw, c)
	}

	// Stock mapping: physical Select is BACK, physical Start is START.
	if !press(sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_BACK, 0, cfg) {
		t.Fatal("Select on stock TrimUI Smart Pro must open the Quick menu")
	}
	if press(sdl.CONTROLLER_BUTTON_START, sdl.CONTROLLER_BUTTON_START, 0, cfg) {
		t.Fatal("Start must keep opening the Start menu, not the Quick menu")
	}
	// applyButtonSwap leaves the pair alone by default now.
	e := &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_BACK}
	applyButtonSwap(cfg, e)
	if e.Button != sdl.CONTROLLER_BUTTON_BACK {
		t.Fatalf("stock Select must stay BACK, got %d", e.Button)
	}
	e = &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_START}
	applyButtonSwap(cfg, e)
	if e.Button != sdl.CONTROLLER_BUTTON_START {
		t.Fatalf("stock Start must stay START, got %d", e.Button)
	}

	// A unit whose firmware reports the pair swapped: physical Select is raw
	// START; turning on the setting puts it back on BACK for the whole app and
	// still opens the Quick menu.
	swapped := &Config{Variables: Variables{Custom: map[string]interface{}{"swapSelectStart": true}}}
	e = &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_START}
	applyButtonSwap(swapped, e)
	if e.Button != sdl.CONTROLLER_BUTTON_BACK {
		t.Fatalf("swapped physical Select must normalize to BACK, got %d", e.Button)
	}
	if !press(sdl.CONTROLLER_BUTTON_START, sdl.CONTROLLER_BUTTON_BACK, 0, swapped) {
		t.Fatal("swapped physical Select must open the Quick menu")
	}
	if press(sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_START, 0, swapped) {
		t.Fatal("swapped physical Start must open the Start menu, not the Quick menu")
	}

	// Menu (GUIDE folded into BACK), a Menu tap's synthetic BACK, a key repeat
	// and a control profile's synthetic press are not Select.
	if press(sdl.CONTROLLER_BUTTON_GUIDE, sdl.CONTROLLER_BUTTON_BACK, 0, cfg) {
		t.Fatal("Menu folded into BACK must not open the Quick menu")
	}
	if press(sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_BACK, menuBackWhich, cfg) {
		t.Fatal("a Menu tap's synthetic BACK must not open the Quick menu")
	}
	if press(sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_BACK, padRepeatWhich, cfg) {
		t.Fatal("a held key repeat must not open the Quick menu")
	}
	if press(sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_BACK, inmapSynthWhich, cfg) {
		t.Fatal("a control profile's synthetic press must not open the Quick menu")
	}
	up := &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONUP, Button: sdl.CONTROLLER_BUTTON_BACK}
	if trimuiSelectQuickMenuPress(up, sdl.CONTROLLER_BUTTON_BACK, cfg) {
		t.Fatal("a release must not open the Quick menu")
	}
	virtualKeyboardActive = true
	if press(sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_BACK, 0, cfg) {
		t.Fatal("Select while typing must not open the Quick menu")
	}
	virtualKeyboardActive = false

	// Other firmwares and other models keep their own bindings.
	jukaosFirmwareName = func() string { return "CrossMix" }
	if press(sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_BACK, 0, cfg) {
		t.Fatal("CrossMix must not get the stock TrimUI Select binding")
	}
	jukaosFirmwareName = func() string { return "TrimUI" }
	deviceModelCache = DeviceTrimuiBrick
	if press(sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_BACK, 0, cfg) {
		t.Fatal("a Brick must not get the Smart Pro Select binding")
	}
}

func TestTrimuiSelectQuickMenuOpensScene(t *testing.T) {
	stockTrimuiSmartProForTest(t, DeviceTrimuiSmartProS, "TrimUI")
	cfg := &Config{Variables: Variables{Custom: map[string]interface{}{}}}

	uiModeEnsure()
	prevMode := uiModeLevel.Load()
	prevInmap := inmapEngine
	prevBase, prevAuto := inmapReg.base, inmapReg.auto
	prevConfig := appConfig
	prevScene := currentSceneIndex
	prevPending := pendingSceneIndex
	prevPhase := transitionPhase
	prevQuick := quickMenu.focusSet
	prevHistory := sceneHistory
	prevQS, prevTB, prevSearch, prevLib := qs.open, tb, globalSearchOpen, gameLib.open
	t.Cleanup(func() {
		uiModeLevel.Store(prevMode)
		inmapEngine = prevInmap
		inmapReg.base, inmapReg.auto = prevBase, prevAuto
		appConfig = prevConfig
		currentSceneIndex = prevScene
		pendingSceneIndex = prevPending
		transitionPhase = prevPhase
		quickMenu.focusSet = prevQuick
		sceneHistory = prevHistory
		qs.open, tb, globalSearchOpen, gameLib.open = prevQS, prevTB, prevSearch, prevLib
		recentStartHold = recentStartHoldState{}
	})
	uiModeLevel.Store(0)
	inmapEngine.btn = [inmapButtonCount]inmapBtnState{}
	inmapEngine.tableFor = nil
	inmapEngine.tableOK = false
	inmapReg.base, inmapReg.auto = "", ""
	appConfig = cfg
	currentSceneIndex = 0
	pendingSceneIndex = 0
	transitionPhase = "none"
	quickMenu.focusSet = false
	sceneHistory = nil
	qs.open, tb, globalSearchOpen, gameLib.open = false, startMenuState{}, false, false

	e := &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_BACK}
	applyButtonSwap(cfg, e)
	if !trimuiSelectQuickMenuPress(e, padEventRaw, cfg) {
		t.Fatal("Select must be recognized as the Quick menu key")
	}
	if !trimuiSelectQuickMenu(e, padEventRaw, cfg) {
		t.Fatal("Select must be consumed by the Quick menu opener")
	}
	if idx := sceneIndexExact(cfg, quickMenuSceneName); idx < 0 || pendingSceneIndex != idx {
		t.Fatalf("Select did not open the Quick menu: pending=%d, quick menu=%d", pendingSceneIndex, idx)
	}
	// Start stays on its own path to the Start menu.
	start := &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_START}
	applyButtonSwap(cfg, start)
	if trimuiSelectQuickMenuPress(start, padEventRaw, cfg) {
		t.Fatal("Start must not be taken by the Quick menu key")
	}
}
