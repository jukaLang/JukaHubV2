package main

// qsjump_test.go — holding A on a Quick Settings row jumps to its Settings
// row (qs_settings_jump.go): the target table, the hold threshold, and one
// jump per hold with a short press still doing the row's normal action.

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestQsSettingsTarget(t *testing.T) {
	old := qs
	t.Cleanup(func() { qs = old })
	qs = qsState{
		toggles: []qsToggle{{Label: "Wi-Fi", Action: qsActionWifi}},
		sliders: []qsSlider{{Label: "Volume", Action: "volume"}, {Label: "Brightness", Action: "brightness"}},
		links:   []qsLink{{Label: "Wi-Fi Networks", Action: qsLinkWiFi}},
		cycles: []qsCycle{
			{Label: "Lock screen"}, {Label: "Power Mode"}, {Label: "Spatial audio"},
			{Label: "LED Mode"}, {Label: "Experience"}, {Label: "Auto power off"},
		},
	}
	cases := []struct {
		name         string
		slot         qsSlot
		section, row string
		ok           bool
	}{
		{"volume", qsSlot{ID: "volume", Kind: qsKindSlider, Idx: 0}, "sound", "volume", true},
		{"brightness", qsSlot{ID: "brightness", Kind: qsKindSlider, Idx: 1}, displaySettingsSection, "brightness", true},
		{"lock screen", qsSlot{ID: "lock", Kind: qsKindCycle, Idx: qsCycleScreensaverRow}, displaySettingsSection, "screensaver", true},
		{"power mode", qsSlot{ID: "powermode", Kind: qsKindCycle, Idx: qsCycleRowPowerMode}, "power", "powerMode", true},
		{"spatial audio", qsSlot{ID: "spatial", Kind: qsKindCycle, Idx: qsCycleRowSpatialMode}, "sound", "spatialAudio", true},
		{"LED mode", qsSlot{ID: "ledmode", Kind: qsKindCycle, Idx: qsCycleRowLED}, ledSettingsSection, "ledMode", true},
		{"experience", qsSlot{ID: "experience", Kind: qsKindCycle, Idx: qsCycleRowXPack}, "display", "themes", true},
		{"auto power off", qsSlot{ID: "autooff", Kind: qsKindCycle, Idx: qsCycleRowAutoOff}, "power", sleepPowerOffKey, true},
		{"toggle", qsSlot{ID: "wifi", Kind: qsKindToggle, Idx: 0}, "", "", false},
		{"link", qsSlot{ID: "networks", Kind: qsKindLink, Idx: 0}, "", "", false},
		{"slider out of range", qsSlot{ID: "x", Kind: qsKindSlider, Idx: 9}, "", "", false},
		{"negative index", qsSlot{ID: "x", Kind: qsKindCycle, Idx: -1}, "", "", false},
	}
	for _, c := range cases {
		sec, row, ok := qsSettingsTarget(c.slot)
		if ok != c.ok || sec != c.section || row != c.row {
			t.Errorf("%s: target = (%q, %q, %v), want (%q, %q, %v)",
				c.name, sec, row, ok, c.section, c.row, c.ok)
		}
	}
}

func TestQsHoldElapsed(t *testing.T) {
	if qsHoldElapsed(1000, 1000+qsHoldMs-1) {
		t.Fatalf("a %d ms hold is too short", qsHoldMs-1)
	}
	if !qsHoldElapsed(1000, 1000+qsHoldMs) {
		t.Fatalf("a %d ms hold must count", qsHoldMs)
	}
	if qsHoldElapsed(1000, 999) {
		t.Fatal("a clock earlier than the press counted as a hold")
	}
}

func TestQsHoldJumpOncePerHold(t *testing.T) {
	oldQS, oldLay, oldHold, oldEd := qs, qsLay, qsHold, qsEd.open
	t.Cleanup(func() {
		qs, qsLay, qsHold, qsEd.open = oldQS, oldLay, oldHold, oldEd
	})
	qs = qsState{
		open:    true,
		toggles: []qsToggle{{Label: "Wi-Fi", Action: qsActionWifi}},
		sliders: []qsSlider{{Label: "Volume", Action: "volume", Available: true}},
	}
	qsLay.slots = []qsSlot{{ID: "volume", Kind: qsKindSlider, Idx: 0}}
	qs.cursor = 0
	qsLay.cols = 4
	qsLay.adjusting = false
	qsHold = qsHoldState{}
	qsEd.open = false

	// A toggle row has no Settings target and acts at once.
	qsLay.slots = append(qsLay.slots, qsSlot{ID: "wifi", Kind: qsKindToggle, Idx: 0})
	qs.cursor = 1
	if qsHoldBegin(true, 3, 1000) {
		t.Fatal("a toggle row armed a Settings jump")
	}
	qsLay.slots = qsLay.slots[:1]
	qs.cursor = 0

	// Short press: a release before qsHoldMs does the row's normal action.
	if !qsHoldBegin(true, 3, 1000) {
		t.Fatal("the volume row did not arm the hold")
	}
	if qsHoldTick(nil, 1000+qsHoldMs-1) {
		t.Fatal("jumped before the hold was long enough")
	}
	up := &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONUP, Button: sdl.CONTROLLER_BUTTON_A, Which: 3}
	if !qsHoldPadRelease(up) {
		t.Fatal("the short release was not consumed")
	}
	if !qsLay.adjusting {
		t.Fatal("short release did not do the slider's normal action")
	}

	// Hold: the first tick at qsHoldMs closes the panel and jumps once.
	qsLay.adjusting = false
	if !qsHoldBegin(true, 3, 2000) {
		t.Fatal("the volume row did not arm a second hold")
	}
	if !qsHoldTick(nil, 2000+qsHoldMs) {
		t.Fatal("holding A for qsHoldMs did not jump")
	}
	if qs.open {
		t.Fatal("the panel stayed open after the jump")
	}
	if !qsHold.fired {
		t.Fatal("the hold was not marked fired")
	}
	if qsHoldTick(nil, 2000+qsHoldMs+200) {
		t.Fatal("a second tick jumped again")
	}
	// The release after the jump only clears the hold: no row action.
	if !qsHoldPadRelease(up) {
		t.Fatal("the release after the jump was not consumed")
	}
	if qsLay.adjusting {
		t.Fatal("the release after the jump acted on the row")
	}
	if qsHold.armed {
		t.Fatal("the hold stayed armed after its release")
	}

	// Moving the focus cancels an armed hold.
	qs.open = true
	qsLay.slots = append(qsLay.slots, qsSlot{ID: "wifi", Kind: qsKindToggle, Idx: 0})
	qs.cursor = 0
	if !qsHoldBegin(true, 3, 3000) {
		t.Fatal("the volume row did not arm before the focus move")
	}
	qs.cursor = 1
	if qsHoldTick(nil, 3000+qsHoldMs) {
		t.Fatal("a hold on a row that lost focus jumped")
	}
	if qsHold.armed {
		t.Fatal("the hold stayed armed after the focus moved")
	}

	// Keyboard Enter: a short release acts on the row, it does not jump.
	qs.cursor = 0
	if !qsHoldBegin(false, 0, 4000) {
		t.Fatal("the volume row did not arm for the keyboard")
	}
	if !qsHoldKeyUp(&sdl.KeyboardEvent{Type: sdl.KEYUP, Keysym: sdl.Keysym{Sym: sdl.K_RETURN}}) {
		t.Fatal("the keyboard release was not consumed")
	}
	if !qsLay.adjusting {
		t.Fatal("the keyboard short release did not do the row's normal action")
	}
}
