package main

// patch_hold_test.go — the Patch modal's hold-to-confirm (patch.go).

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestPatchHoldConfirmsAfterTheSecond is the gesture "Hold A to confirm": A goes
// down on a high-risk modal and is still down a second later.
func TestPatchHoldConfirmsAfterTheSecond(t *testing.T) {
	prevModal, prevActive, prevStart := patchModal, patchHoldActive, patchHoldStart
	t.Cleanup(func() { patchModal, patchHoldActive, patchHoldStart = prevModal, prevActive, prevStart })

	patchModal = &patchModalState{ID: "hold-test", HighRisk: true}
	patchHoldActive = false
	if !handlePatchController(&sdl.ControllerButtonEvent{
		Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_A,
	}, &Config{}) {
		t.Fatal("the A press did not reach the modal")
	}
	if !patchHoldActive {
		t.Fatal("the A press did not start the hold")
	}
	handlePatchHoldUpdate()
	if patchModal == nil {
		t.Fatal("the hold confirmed before its time was up")
	}
	// A second of holding, without waiting for it here.
	patchHoldStart -= patchHoldDuration + 1
	handlePatchHoldUpdate()
	if patchModal != nil {
		t.Fatal("a second of holding did not confirm the modal")
	}
}

// TestPatchHoldReleaseConfirmsALatePress is the same gesture when the release
// arrives first: a control profile that delivers the press on the release, or a
// person who lets go as the bar fills. The button says "Release A to confirm",
// so the release has to do it.
func TestPatchHoldReleaseConfirmsALatePress(t *testing.T) {
	prevModal, prevActive, prevStart := patchModal, patchHoldActive, patchHoldStart
	t.Cleanup(func() { patchModal, patchHoldActive, patchHoldStart = prevModal, prevActive, prevStart })

	patchModal = &patchModalState{ID: "hold-release-test", HighRisk: true}
	patchHoldActive = true
	patchHoldStart = sdl.GetTicks64() - patchHoldDuration - 1
	patchHoldButtonUp(&sdl.ControllerButtonEvent{Button: sdl.CONTROLLER_BUTTON_A})
	if patchModal != nil {
		t.Fatal("letting go after the full hold did not confirm")
	}
	if patchHoldActive {
		t.Fatal("the hold stayed armed after the release")
	}

	// An early release arms nothing and installs nothing.
	patchModal = &patchModalState{ID: "hold-release-test", HighRisk: true}
	patchHoldActive = true
	patchHoldStart = sdl.GetTicks64()
	patchHoldButtonUp(&sdl.ControllerButtonEvent{Button: sdl.CONTROLLER_BUTTON_A})
	if patchModal == nil {
		t.Fatal("a short press confirmed an install")
	}
	if patchHoldActive {
		t.Fatal("a short press left the hold armed")
	}
}
