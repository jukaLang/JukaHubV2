package main

import (
	"errors"
	"strings"
	"testing"
)

// With no Groq key a typed question goes to the device whether or not Juka's
// device tools are on: the tools look first when they are, the offline model
// writes the answer when it is installed. With a key and the tools off, the
// question still goes to Groq.
func TestAiLiteWantedWithoutKeyIgnoresDeviceTools(t *testing.T) {
	old := appConfig
	t.Cleanup(func() { appConfig = old })
	appConfig = &Config{}
	appConfig.Variables.Custom = map[string]interface{}{aiToolsSetting: false}

	if !aiLiteWanted("", "what is a comet?") {
		t.Error("a question with no key did not go to the offline path")
	}
	if aiLiteWanted("gsk_test", "what is a comet?") {
		t.Error("a key with the device tools off went to the offline path")
	}

	appConfig.Variables.Custom[aiToolsSetting] = true
	if !aiLiteWanted("", "what is a comet?") {
		t.Error("a question with no key did not go to the offline path with tools on")
	}
}

// A provider that says the model itself is gone is recognised, so the chat can
// answer on the device instead of printing a dead end: Gemini 2.0 Flash was
// shut down on 1 June 2026 and answered 404 for every question.
func TestAiNoModelError(t *testing.T) {
	if !aiNoModelError(&groqError{status: 404, msg: "model not found", model: true}) {
		t.Error("a model-specific failure was not recognised")
	}
	if aiNoModelError(&groqError{status: 401, msg: "invalid key"}) {
		t.Error("a key failure was taken for a missing model")
	}
	if aiNoModelError(errors.New("network down")) {
		t.Error("a plain error was taken for a missing model")
	}
}

// A saved Gemini model that Google has shut down is swapped for the one that
// answers now, and a current id is left alone.
func TestAiModelCurrentReplacesRetiredGemini(t *testing.T) {
	p, _ := aiProviderFor("google")
	if p.DefaultModel != "gemini-3.8-flash" {
		t.Fatalf("Google's default model is %q, want a model Google still serves", p.DefaultModel)
	}
	if got := aiModelCurrent(p, "gemini-2.0-flash"); got != "gemini-3.8-flash" {
		t.Errorf("retired id: got %q", got)
	}
	if got := aiModelCurrent(p, "gemini-3.8-flash"); got != "gemini-3.8-flash" {
		t.Errorf("current id changed: got %q", got)
	}
	other, _ := aiProviderFor("openai")
	if got := aiModelCurrent(other, "gemini-2.0-flash"); got != "gemini-2.0-flash" {
		t.Errorf("another provider's model was rewritten: got %q", got)
	}
}

// What an offline answer says when nothing on the device could answer it names
// a real way out, and never promises a choice this device does not have.
func TestAiOfflineNothingTextNamesAWayOut(t *testing.T) {
	old := appConfig
	t.Cleanup(func() { appConfig = old })
	appConfig = &Config{}
	appConfig.Variables.Custom = map[string]interface{}{aiToolsSetting: true}
	withTools := aiOfflineNothingText()
	if !strings.Contains(withTools, "check storage") || !strings.Contains(withTools, "Groq") {
		t.Errorf("with tools on: %q", withTools)
	}
	appConfig.Variables.Custom[aiToolsSetting] = false
	withoutTools := aiOfflineNothingText()
	if !strings.Contains(withoutTools, "Groq API key") || withoutTools == withTools {
		t.Errorf("with tools off: %q", withoutTools)
	}
	if offlineAISupported() && !strings.Contains(withTools, "Offline answers") {
		t.Errorf("on a device with offline answers, the model is not offered: %q", withTools)
	}
}

// The keyboard says once per keyboard that the offline recognizer typed the
// words and a Groq key is faster, without taking the focus the person is
// typing with; a new keyboard offers it again.
func TestVKVoiceGroqNudgeOncePerKeyboard(t *testing.T) {
	oldCfg, oldSession, oldAt := appConfig, vkSessionAnim, vkVoiceGroqNudgeAt
	oldPhase, oldMsg, oldAction := vkVoice.phase, vkVoice.msg, vkVoice.action
	oldZone, oldIndex := vkFocusZone, vkZoneIndex
	t.Cleanup(func() {
		appConfig, vkSessionAnim, vkVoiceGroqNudgeAt = oldCfg, oldSession, oldAt
		vkVoice.phase, vkVoice.msg, vkVoice.action = oldPhase, oldMsg, oldAction
		vkFocusZone, vkZoneIndex = oldZone, oldIndex
	})

	appConfig = &Config{}
	appConfig.Variables.Custom = map[string]interface{}{}
	vkSessionAnim = 41
	vkVoiceGroqNudgeAt = 0
	vkVoice.phase = vkVoiceIdle
	vkFocusZone, vkZoneIndex = vkZoneKeys, 3

	vkVoiceGroqNudge()
	if vkVoice.phase != vkVoiceMessage || !strings.Contains(vkVoice.msg, "Groq key") {
		t.Fatalf("no nudge: phase %v, %q", vkVoice.phase, vkVoice.msg)
	}
	if vkVoice.action != vkVoiceOpenKey {
		t.Errorf("the nudge does not offer the key sheet: %v", vkVoice.action)
	}
	if vkFocusZone != vkZoneKeys || vkZoneIndex != 3 {
		t.Errorf("the nudge took the focus: zone %v index %d", vkFocusZone, vkZoneIndex)
	}

	vkVoice.phase = vkVoiceIdle
	vkVoiceGroqNudge()
	if vkVoice.phase != vkVoiceIdle {
		t.Error("the nudge came twice in one keyboard")
	}

	vkSessionAnim = 42
	vkVoiceGroqNudge()
	if vkVoice.phase != vkVoiceMessage {
		t.Error("a new keyboard did not offer the key")
	}

	appConfig.Variables.Custom["groq_api_key"] = "gsk_test"
	vkSessionAnim = 43
	vkVoice.phase = vkVoiceIdle
	vkVoiceGroqNudge()
	if vkVoice.phase != vkVoiceIdle {
		t.Error("with a Groq key stored, the nudge still appeared")
	}
}
