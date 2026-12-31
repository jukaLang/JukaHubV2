package main

// machines_prompt.go — custom AI scene prompts for Machines. T opens the
// on-screen keyboard (and SDL text input on a PC) with the current prompt,
// and submitting it generates that scene and remembers the prompt in the O
// rotation.

import (
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	machinesPromptVKTarget vkTargetKind = 2718
	machinesAIPromptMaxLen              = 240
	machinesAIPromptsMax                = 12
)

func machinesTrimAIPrompt(text string) string {
	text = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(text)
	return vkTruncateUTF8(strings.TrimSpace(text), machinesAIPromptMaxLen)
}

// machinesOpenPromptKeyboard aims the shared on-screen keyboard at the AI
// prompt used by Machines.
func machinesOpenPromptKeyboard() {
	chatInputActive = false
	unitInputActive = false
	machinesPanelOpen = false
	vkTarget = machinesPromptVKTarget
	vkLayer = vkLayerLetters
	vkLayoutSig = ""
	keyboardPosY, keyboardPosX = 0, 0
	vkTextSelected = false
	virtualKeyboardActive = true
	vkAnimStart = sdl.GetTicks64()
	sdl.StartTextInput()
	vkEnsureLayout()
}

// machinesPromptSubmit remembers the typed prompt and generates the scene.
func machinesPromptSubmit(text string) {
	text = machinesTrimAIPrompt(text)
	if text == "" {
		ShowToast("Describe the scene you want", ToastKindInfo)
		return
	}
	machinesAIPrompt = text
	machinesAIPromptIndex = -1
	found := false
	for i, p := range machinesAIPrompts {
		if strings.EqualFold(p, text) {
			machinesAIPrompts[i] = text
			machinesAIPromptIndex = i
			found = true
			break
		}
	}
	if !found {
		if len(machinesAIPrompts) >= machinesAIPromptsMax {
			machinesAIPrompts = append(machinesAIPrompts[:1], machinesAIPrompts[2:]...)
		}
		machinesAIPrompts = append(machinesAIPrompts, text)
		machinesAIPromptIndex = len(machinesAIPrompts) - 1
	}
	machinesAIGenerate(text)
}
