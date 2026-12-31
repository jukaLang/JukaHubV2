package main

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// chatFocusTestReset puts the chat's pad focus on the composer's text field
// with all three tab-strip chips drawn, and returns a restore function.
func chatFocusTestReset(t *testing.T) func() {
	t.Helper()
	oldShare, oldPeople, oldName := chatHeaderShareRect, chatHeaderMembersRect, chatNameRect
	oldPlugShare, oldPlugDownload := chatPlugShareRect, chatPlugDownloadRect
	oldChip := chatHeaderChipFocus
	oldSelected, oldSuggest, oldTray, oldAI := chatSelected, chatSuggestFocus, chatTrayFocus, aiStripFocus
	oldInline, oldVK := chatComposerInline, virtualKeyboardActive
	oldTab := chatActiveTabID()
	oldScene := currentSceneIndex
	chatHeaderShareRect, chatHeaderMembersRect, chatNameRect = chatHeaderTestRect(10, 20, 80, 32), chatHeaderTestRect(100, 20, 90, 32), chatHeaderTestRect(200, 20, 70, 32)
	chatPlugShareRect, chatPlugDownloadRect = sdl.Rect{}, sdl.Rect{}
	chatHeaderClear()
	chatClearComposerFocus()
	chatSelected, chatSuggestFocus, chatTrayFocus, aiStripFocus = -1, -1, -1, -1
	chatComposerInline, virtualKeyboardActive = false, false
	chatActiveTab.Store(int32(chatTabCommunity))
	focusEngine.ClearFocus()
	return func() {
		chatHeaderShareRect, chatHeaderMembersRect, chatNameRect = oldShare, oldPeople, oldName
		chatPlugShareRect, chatPlugDownloadRect = oldPlugShare, oldPlugDownload
		chatHeaderChipFocus = oldChip
		chatSelected, chatSuggestFocus, chatTrayFocus, aiStripFocus = oldSelected, oldSuggest, oldTray, oldAI
		chatComposerInline, virtualKeyboardActive = oldInline, oldVK
		chatActiveTab.Store(int32(oldTab))
		currentSceneIndex = oldScene
		focusEngine.ClearFocus()
	}
}

// Right from the text field highlights Send, and Right from Send jumps to the
// tab-strip chips in screen order: Share, People, the name. Left walks back.
func TestChatComposerSendAndHeaderWalk(t *testing.T) {
	defer chatFocusTestReset(t)()

	// Start on the text field.
	if chatAttachFocused() || chatVoiceFocused() || chatSendFocused() {
		t.Fatal("reset did not leave the pad on the text field")
	}
	if !chatAttachMove(1) || !chatSendFocused() {
		t.Fatal("Right from the text field did not focus Send")
	}
	if !chatAttachMove(-1) || chatSendFocused() || chatVoiceFocused() || chatAttachFocused() {
		t.Fatal("Left from Send did not go back to the text field")
	}
	if !chatAttachMove(-1) || !chatVoiceFocused() {
		t.Fatal("Left from the text field did not focus the mic")
	}
	if !chatAttachMove(-1) || !chatAttachFocused() {
		t.Fatal("Left from the mic did not focus the paperclip")
	}
	if !chatAttachMove(-1) || !chatAttachFocused() {
		t.Fatal("Left at the paperclip left the paperclip")
	}
	if !chatAttachMove(1) || !chatVoiceFocused() {
		t.Fatal("Right from the paperclip did not focus the mic")
	}
	if !chatAttachMove(1) || chatVoiceFocused() || chatSendFocused() {
		t.Fatal("Right from the mic did not go back to the text field")
	}
	if !chatAttachMove(1) || !chatSendFocused() {
		t.Fatal("Right from the text field did not focus Send")
	}

	// Right from Send lands on Share, then People, then the name.
	if !chatAttachMove(1) || !chatHeaderHasFocus() || chatHeaderChipFocus != chatHeaderShare {
		t.Fatalf("Right from Send focused chip %d, want Share", chatHeaderChipFocus)
	}
	if chatSendFocused() {
		t.Fatal("Send stayed focused after jumping to the header")
	}
	if chatComposerRowFocused() || chatAttachFocused() || chatVoiceFocused() || chatSendFocused() {
		t.Fatal("the composer row stayed focused while the pad is on Share")
	}
	chatHeaderMove(1)
	if chatHeaderChipFocus != chatHeaderPeople {
		t.Fatalf("Right from Share focused chip %d, want People", chatHeaderChipFocus)
	}
	chatHeaderMove(1)
	if chatHeaderChipFocus != chatHeaderName {
		t.Fatalf("Right from People focused chip %d, want the name", chatHeaderChipFocus)
	}

	// With no chips on screen, Right from Send stays on Send.
	defer chatFocusTestReset(t)()
	chatSendFocus = true
	chatHeaderShareRect, chatHeaderMembersRect, chatNameRect = sdl.Rect{}, sdl.Rect{}, sdl.Rect{}
	if !chatAttachMove(1) || !chatSendFocused() || chatHeaderHasFocus() {
		t.Fatal("Right from Send with no chips drawn left Send")
	}
}

// D-pad Left/Right never switch tabs: only L1/R1 (and Tab on a keyboard) do.
func TestChatDpadArrowsDoNotSwitchTabs(t *testing.T) {
	defer chatFocusTestReset(t)()
	config := &Config{Scenes: []SceneConfig{{Name: chatSceneName}}}
	currentSceneIndex = 0

	press := func(button uint8) {
		if !chatSceneController(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: button}, config) {
			t.Fatalf("controller button %d was not consumed", button)
		}
	}
	dpadPress := func(button uint8) {
		before := chatActiveTabID()
		press(button)
		if got := chatActiveTabID(); got != before {
			t.Fatalf("D-pad button %d changed the tab from %d to %d", button, before, got)
		}
	}
	dpadPress(sdl.CONTROLLER_BUTTON_DPAD_LEFT)
	dpadPress(sdl.CONTROLLER_BUTTON_DPAD_RIGHT)
	dpadPress(sdl.CONTROLLER_BUTTON_DPAD_RIGHT) // Send
	if !chatSendFocused() {
		t.Fatal("second Right did not focus Send")
	}
	dpadPress(sdl.CONTROLLER_BUTTON_DPAD_RIGHT) // Share
	if chatHeaderChipFocus != chatHeaderShare {
		t.Fatalf("Right from Send focused chip %d, want Share", chatHeaderChipFocus)
	}
	dpadPress(sdl.CONTROLLER_BUTTON_DPAD_RIGHT) // People
	if chatHeaderChipFocus != chatHeaderPeople {
		t.Fatalf("Right on the strip focused chip %d, want People", chatHeaderChipFocus)
	}
	dpadPress(sdl.CONTROLLER_BUTTON_DPAD_RIGHT) // Name
	if chatHeaderChipFocus != chatHeaderName {
		t.Fatalf("Right on the strip focused chip %d, want the name", chatHeaderChipFocus)
	}
	dpadPress(sdl.CONTROLLER_BUTTON_DPAD_RIGHT) // stays on the name
	if chatHeaderChipFocus != chatHeaderName {
		t.Fatalf("Right past the name focused chip %d, want the name", chatHeaderChipFocus)
	}

	// L1/R1 still switch tabs: from Chat, Left wraps to Notes (the last
	// slot); from Notes, Right wraps back to Chat. (Right from Chat opens
	// the Voice scene, which this unit test does not run.)
	press(sdl.CONTROLLER_BUTTON_LEFTSHOULDER)
	if got := chatActiveTabID(); got != chatTabSaved {
		t.Fatalf("L1 from Chat went to tab %d, want Notes", got)
	}
	press(sdl.CONTROLLER_BUTTON_RIGHTSHOULDER)
	if got := chatActiveTabID(); got != chatTabCommunity {
		t.Fatalf("R1 from Notes went to tab %d, want Chat", got)
	}
}

// The tab strip is ordered Chat, Voice, Juka AI, Theme AI, Plug AI, Notes,
// and the Saved tab is called Notes to users.
func TestChatTabStripOrder(t *testing.T) {
	want := []chatTabSlot{{tab: chatTabCommunity}, {voice: true}, {tab: chatTabAI}, {tab: chatTabTheme}, {tab: chatTabPlug}, {tab: chatTabSaved}}
	if len(chatTabSlots) != len(want) {
		t.Fatalf("chatTabSlots has %d slots, want %d", len(chatTabSlots), len(want))
	}
	for i, w := range want {
		if chatTabSlots[i] != w {
			t.Fatalf("slot %d = %+v, want %+v", i, chatTabSlots[i], w)
		}
	}
	if chatTabSlotFor(chatTabCommunity) != 0 || chatTabSlotFor(chatTabAI) != 2 || chatTabSlotFor(chatTabTheme) != 3 || chatTabSlotFor(chatTabPlug) != 4 || chatTabSlotFor(chatTabSaved) != 5 || chatVoiceSlotIndex() != 1 {
		t.Fatalf("slot indexes = Chat %d, Voice %d, AI %d, Theme %d, Plug %d, Notes %d; want 0, 1, 2, 3, 4, 5",
			chatTabSlotFor(chatTabCommunity), chatVoiceSlotIndex(), chatTabSlotFor(chatTabAI), chatTabSlotFor(chatTabTheme), chatTabSlotFor(chatTabPlug), chatTabSlotFor(chatTabSaved))
	}
	if got := chatTabSlotStep(chatVoiceSlotIndex(), -1); got != 0 {
		t.Fatalf("Left from Voice goes to slot %d, want Chat", got)
	}
	if got := chatTabSlotStep(chatVoiceSlotIndex(), 1); got != 2 {
		t.Fatalf("Right from Voice goes to slot %d, want Juka AI", got)
	}
	if got := chatTabSlotStep(5, 1); got != 0 {
		t.Fatalf("Right from Notes wraps to slot %d, want Chat", got)
	}
	if got := chatTabSlotStep(0, -1); got != 5 {
		t.Fatalf("Left from Chat wraps to slot %d, want Notes", got)
	}
	if got := chatTabLabel(chatTabTheme); got != "Theme AI" {
		t.Fatalf("Theme AI tab label = %q, want Theme AI", got)
	}
	if got := chatTabShortName(chatTabTheme); got != "Theme AI" {
		t.Fatalf("Files picker tab name = %q, want Theme AI", got)
	}
	if got := chatTabLabel(chatTabPlug); got != "Plug AI" {
		t.Fatalf("Plug AI tab label = %q, want Plug AI", got)
	}
	if got := chatTabShortName(chatTabPlug); got != "Plug AI" {
		t.Fatalf("Files picker tab name = %q, want Plug AI", got)
	}
	if got := chatTabLabel(chatTabSaved); got != "Notes" {
		t.Fatalf("Notes tab label = %q, want Notes", got)
	}
	if got := chatTabShortName(chatTabSaved); got != "Notes" {
		t.Fatalf("Files picker tab name = %q, want Notes", got)
	}
}
