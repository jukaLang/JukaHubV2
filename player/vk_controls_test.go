package main

// vk_controls_test.go — the virtual keyboard's pad buttons and its Translate
// chip. Y types a space (Ask AI stays on the ASK_AI key), R1 walks letters,
// numbers and the emoji layer, and a Translate press always answers.

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// vkControlsSetup puts the keyboard on screen with the shared test config.
func vkControlsSetup(t *testing.T) *Config {
	t.Helper()
	c := vkLangTestSetup(t, map[string]interface{}{vkKeySounds: false})
	oldActive, oldCaret := virtualKeyboardActive, vkCaret
	virtualKeyboardActive, vkCaret = true, -1
	t.Cleanup(func() { virtualKeyboardActive, vkCaret = oldActive, oldCaret })
	vkLayoutSig = ""
	vkEnsureLayout()
	return c
}

// vkToastText is the toast on screen (or waiting) right now.
func vkToastText() string {
	currentToastMu.Lock()
	defer currentToastMu.Unlock()
	return currentToast.Message
}

// vkResetToast clears the toast state so a test can see what a press raised.
func vkResetToast() {
	currentToastMu.Lock()
	currentToast = ToastState{}
	currentToastMu.Unlock()
}

// findVKKey returns the row and column of a key label in the grid on screen.
func findVKKey(label string) (row, col int, ok bool) {
	for i, r := range keyboard {
		for j, k := range r {
			if k == label {
				return i, j, true
			}
		}
	}
	return 0, 0, false
}

// Y is the space bar now, in chat and everywhere else; it never submits.
func TestVKYTypesASpace(t *testing.T) {
	c := vkControlsSetup(t)
	vkTarget = vkTargetScene
	inputTextBuffer = "hi"
	if !vkHandleControllerButton(sdl.CONTROLLER_BUTTON_Y, c) {
		t.Fatal("Y was not consumed by the keyboard")
	}
	if inputTextBuffer != "hi " {
		t.Fatalf("after Y the field is %q, want %q", inputTextBuffer, "hi ")
	}

	// In chat it types a space too, and the keyboard stays open: Ask AI is the
	// ASK_AI key, so Y must not send the message any more.
	vkTarget = vkTargetChat
	oldChat := chatInputText
	chatInputText = "hello"
	t.Cleanup(func() { chatInputText = oldChat })
	if !vkHandleControllerButton(sdl.CONTROLLER_BUTTON_Y, c) {
		t.Fatal("Y was not consumed in chat")
	}
	if chatInputText != "hello " {
		t.Fatalf("after Y in chat the draft is %q, want %q", chatInputText, "hello ")
	}
	if !virtualKeyboardActive {
		t.Fatal("Y closed the keyboard in chat; only Start / Enter send")
	}
}

// R1 walks letters → numbers → emoji → letters, and the emoji layer's keys
// type the text they show.
func TestVKR1CyclesThroughTheEmojiLayer(t *testing.T) {
	c := vkControlsSetup(t)
	pressR1 := func() {
		t.Helper()
		if !vkHandleControllerButton(sdl.CONTROLLER_BUTTON_RIGHTSHOULDER, c) {
			t.Fatal("R1 was not consumed by the keyboard")
		}
	}
	if vkLayer != vkLayerLetters {
		t.Fatalf("the keyboard opened on layer %d, want letters", vkLayer)
	}
	pressR1()
	if vkLayer != vkLayerSymbols {
		t.Fatalf("first R1 went to layer %d, want the numbers/symbols", vkLayer)
	}
	pressR1()
	if vkLayer != vkLayerEmoji {
		t.Fatalf("second R1 went to layer %d, want the emoji layer", vkLayer)
	}
	if _, _, ok := findVKKey(":)"); !ok {
		t.Fatal("the emoji layer has no :) key")
	}
	if _, _, ok := findVKKey("♥"); !ok {
		t.Fatal("the emoji layer has no ♥ key")
	}

	// A face key types itself, exactly as the key shows it.
	vkTarget = vkTargetScene
	inputTextBuffer = "ok "
	row, col, ok := findVKKey(":)")
	if !ok {
		t.Fatal("the :) key is gone")
	}
	if closed := vkHandleKeyClick(row, col, c); closed {
		t.Fatal("typing a face closed the keyboard")
	}
	if inputTextBuffer != "ok :)" {
		t.Fatalf("after :) the field is %q, want %q", inputTextBuffer, "ok :)")
	}

	pressR1()
	if vkLayer != vkLayerLetters {
		t.Fatalf("third R1 went to layer %d, want back to the letters", vkLayer)
	}

	// The bottom ABC key returns straight to the letters from the emoji layer.
	vkSetLayer(vkLayerEmoji)
	row, col, ok = findVKKey("ABC")
	if !ok {
		t.Fatal("the emoji layer has no ABC key")
	}
	vkHandleKeyClick(row, col, c)
	if vkLayer != vkLayerLetters {
		t.Fatalf("ABC left the keyboard on layer %d, want the letters", vkLayer)
	}
}

// Translate on an empty field answers instead of doing nothing, and the press
// reaches it even though the chip is drawn disabled.
func TestVKTranslateAnswersOnAnEmptyField(t *testing.T) {
	c := vkControlsSetup(t)
	vkTarget = vkTargetScene
	inputTextBuffer = "   "
	if vkToolEnabled(vkToolTranslate) {
		t.Fatal("an empty field offered Translate")
	}
	if !vkToolPressable(vkToolTranslate) {
		t.Fatal("a press on Translate does not reach the chip")
	}

	vkResetToast()
	r := vkGeom.tools[vkToolTranslate]
	vkHandlePointerDown(r.X+r.W/2, r.Y+r.H/2+vkAnimOffset(), vkHoldTouch, c)
	if msg := vkToastText(); msg == "" {
		t.Fatal("pressing Translate on an empty field said nothing")
	}
	if vkPopup.open {
		t.Fatal("an empty field opened the language picker")
	}

	// A password field answers too, and never opens the picker.
	vkTarget = vkTargetWiFi
	wifiPassphraseBuffer = "hunter2"
	t.Cleanup(func() { wifiPassphraseBuffer = "" })
	vkResetToast()
	vkTranslatePressed(c)
	if msg := vkToastText(); msg == "" {
		t.Fatal("pressing Translate on a password field said nothing")
	}
	if vkPopup.open {
		t.Fatal("a password field opened the language picker")
	}
}
