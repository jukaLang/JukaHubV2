package main

import "testing"

// The keyboard's wrap setting is off by default, so existing edge behaviour
// stays exactly as it was, and on it carries the highlight to the other end.
func TestVKFocusWraparound(t *testing.T) {
	oldConfig := appConfig
	oldW, oldH := screenWidth, screenHeight
	oldSig, oldLayer, oldTarget := vkLayoutSig, vkLayer, vkTarget
	oldUpper, oldCaps := keyboardUpper, vkCapsLock
	oldZone, oldY, oldX := vkFocusZone, keyboardPosY, keyboardPosX
	oldPopup := vkPopup.open
	defer func() {
		appConfig = oldConfig
		screenWidth, screenHeight = oldW, oldH
		vkLayoutSig, vkLayer, vkTarget = oldSig, oldLayer, oldTarget
		keyboardUpper, vkCapsLock = oldUpper, oldCaps
		vkFocusZone, keyboardPosY, keyboardPosX = oldZone, oldY, oldX
		vkPopup.open = oldPopup
	}()

	c := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	appConfig = c
	screenWidth, screenHeight = 1280, 720
	vkPopup.open = false
	vkLayer, vkTarget = vkLayerLetters, vkTargetScene
	keyboardUpper, vkCapsLock = false, false
	vkFocusZone = vkZoneKeys
	vkLayoutSig = ""
	vkEnsureLayout()
	if len(keyboard) == 0 || len(keyboard[0]) == 0 {
		t.Fatal("no keyboard rows to navigate")
	}
	lastRow := len(keyboard) - 1

	// Default: pressing Right at the end of a row does nothing.
	c.Variables.Custom[vkKeyWrap] = false
	keyboardPosY, keyboardPosX = 0, len(keyboard[0])-1
	vkMoveFocus(1, 0)
	if keyboardPosX != len(keyboard[0])-1 {
		t.Fatalf("off: Right at the row end moved to %d", keyboardPosX)
	}

	c.Variables.Custom[vkKeyWrap] = true
	keyboardPosY, keyboardPosX = 0, len(keyboard[0])-1
	vkMoveFocus(1, 0)
	if keyboardPosX != 0 {
		t.Fatalf("Right at the row end went to %d, want the first key", keyboardPosX)
	}
	vkMoveFocus(-1, 0)
	if keyboardPosX != len(keyboard[0])-1 {
		t.Fatalf("Left at the row start went to %d, want the last key", keyboardPosX)
	}

	// Down from the last row returns to the first.
	keyboardPosY, keyboardPosX = lastRow, 0
	vkMoveFocus(0, 1)
	if keyboardPosY != 0 || vkFocusZone != vkZoneKeys {
		t.Fatalf("Down from the last row went to row %d zone %d", keyboardPosY, vkFocusZone)
	}

	// Up from the first key row leaves the grid even with wrap on: the word
	// suggestions and the tool row above (Clear, Translate, Close) must stay
	// reachable. Wrapping to the last key row made them unreachable.
	keyboardPosY, keyboardPosX = 0, 0
	vkMoveFocus(0, -1)
	if vkFocusZone == vkZoneKeys {
		t.Fatalf("on: Up from the first key row stayed in the grid (row %d)", keyboardPosY)
	}
	// Walk on up to the tool row and check a chip there can be reached.
	vkMoveFocus(0, -1)
	if vkFocusZone != vkZoneTools {
		t.Fatalf("on: a second Up reached zone %d, want the tool row", vkFocusZone)
	}
	if !vkToolEnabled(vkTool(vkZoneIndex)) {
		t.Fatalf("on: the tool row focused a disabled chip %d", vkZoneIndex)
	}

	// Without the setting, Up from the first row still leaves for the field.
	c.Variables.Custom[vkKeyWrap] = false
	vkFocusZone, keyboardPosY, keyboardPosX = vkZoneKeys, 0, 0
	vkMoveFocus(0, -1)
	if vkFocusZone == vkZoneKeys {
		t.Fatal("off: Up from the first key row stayed in the grid")
	}
}
