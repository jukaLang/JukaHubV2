package main

// chat_translate_test.go — Chat's Translate action (chat_translate.go): it is
// offered for a message with words, it asks JukaHub's AI for the system
// language and shows the answer on the card, and with no AI to ask it stops
// before the network and says how to get one.

import (
	"context"
	"sync"
	"testing"
	"time"
)

// withChatTranslateChat puts Chat on screen with msgs in the community tab and
// restores the chat, the scene, the language and the AI hooks afterwards.
func withChatTranslateChat(t *testing.T, msgs []ChatMessage) {
	t.Helper()
	prevCfg, prevIdx := appConfig, currentSceneIndex
	prevReady, prevAsk := chatTranslateReady, chatTranslateAsk
	prevLang := uiLanguageCode()
	oldTab := chatActiveTab.Load()
	chatMutex.Lock()
	oldMsgs, oldTabs := chatMessages, chatTabs
	chatMessages = append([]ChatMessage(nil), msgs...)
	chatMutex.Unlock()
	chatActiveTab.Store(int32(chatTabCommunity))
	appConfig = &Config{Scenes: []SceneConfig{{Name: chatSceneName}}}
	currentSceneIndex = 0
	clearChatSelection()
	chatTranslateClose()
	t.Cleanup(func() {
		chatTranslateClose()
		clearChatSelection()
		chatMutex.Lock()
		chatMessages, chatTabs = oldMsgs, oldTabs
		chatMutex.Unlock()
		chatActiveTab.Store(oldTab)
		appConfig, currentSceneIndex = prevCfg, prevIdx
		chatTranslateReady, chatTranslateAsk = prevReady, prevAsk
		uiSetLanguage(prevLang)
	})
}

// translateSettled applies any finished answer and reports the card's state.
func translateSettled(t *testing.T) (open, busy bool, text, native, errText string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		chatTranslateApply()
		chatTranslate.mu.Lock()
		open, busy = chatTranslate.open, chatTranslate.busy
		text, native, errText = chatTranslate.text, chatTranslate.native, chatTranslate.err
		chatTranslate.mu.Unlock()
		if !busy || errText != "" || time.Now().After(deadline) {
			return open, busy, text, native, errText
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestChatTranslateIsOfferedBesideCopy(t *testing.T) {
	withChatTranslateChat(t, []ChatMessage{
		{ID: "m1", Sender: "Sam", Text: "Good morning"},
		{ID: "m2", Sender: "Sam", Text: "   "},
	})

	var kinds []string
	for _, action := range chatSelectionActions(0) {
		kinds = append(kinds, action.kind)
		if action.kind == "translate" && action.label != "Translate" {
			t.Fatalf("translate action label = %q", action.label)
		}
	}
	copyAt, translateAt := -1, -1
	for i, kind := range kinds {
		switch kind {
		case "copy":
			copyAt = i
		case "translate":
			translateAt = i
		}
	}
	if copyAt < 0 || translateAt != copyAt+1 {
		t.Fatalf("actions = %v, want Translate right after Copy", kinds)
	}
	for _, action := range chatSelectionActions(1) {
		if action.kind == "translate" {
			t.Fatal("a message with no words offers Translate")
		}
	}
}

func TestChatTranslateWithoutAIDoesNotAsk(t *testing.T) {
	withChatTranslateChat(t, []ChatMessage{{ID: "m1", Sender: "Sam", Text: "Good morning"}})
	asked := false
	chatTranslateReady = func() bool { return false }
	chatTranslateAsk = func(context.Context, string, string) (string, error) {
		asked = true
		return "", nil
	}
	chatSelected = 0
	activateChatSelectionAction("translate", appConfig)
	if asked {
		t.Fatal("the AI was asked with no key and no offline answers")
	}
	if chatTranslateIsOpen() {
		t.Fatal("the translation card opened with no AI to translate with")
	}
}

func TestChatTranslateShowsTheAnswerInTheSystemLanguage(t *testing.T) {
	withChatTranslateChat(t, []ChatMessage{{ID: "m1", Sender: "Sam", Text: "Good morning"}})
	uiSetLanguage("de")
	chatTranslateReady = func() bool { return true }
	var gotCode, gotText string
	chatTranslateAsk = func(_ context.Context, text, code string) (string, error) {
		gotCode, gotText = code, text
		return "Guten Morgen", nil
	}
	chatSelected = 0
	activateChatSelectionAction("translate", appConfig)

	open, busy, text, native, errText := translateSettled(t)
	if gotCode != "de" {
		t.Fatalf("the AI was asked for %q, want the system language de", gotCode)
	}
	if gotText != "Good morning" {
		t.Fatalf("the AI was asked to translate %q", gotText)
	}
	if !open || busy || errText != "" {
		t.Fatalf("card open=%v busy=%v err=%q, want a finished card", open, busy, errText)
	}
	if text != "Guten Morgen" {
		t.Fatalf("card text = %q, want the answer", text)
	}
	if native != "Deutsch" {
		t.Fatalf("card title language = %q, want Deutsch", native)
	}
	// The card stands where the bar is, so the bar's input path stays live.
	if !chatSelectionOwnsInput(appConfig) {
		t.Fatal("the card does not own the chat's input")
	}
}

func TestChatTranslateAsksOncePerPress(t *testing.T) {
	withChatTranslateChat(t, []ChatMessage{{ID: "m1", Sender: "Sam", Text: "Good morning"}})
	uiSetLanguage("de")
	chatTranslateReady = func() bool { return true }
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	var mu sync.Mutex
	asks := 0
	chatTranslateAsk = func(context.Context, string, string) (string, error) {
		mu.Lock()
		asks++
		mu.Unlock()
		started <- struct{}{}
		<-release
		return "Guten Morgen", nil
	}
	msg := ChatMessage{ID: "m1", Sender: "Sam", Text: "Good morning"}
	if !chatTranslateStart(msg, "de", appConfig) {
		t.Fatal("the first press did not start a translation")
	}
	<-started
	if chatTranslateStart(msg, "de", appConfig) {
		t.Fatal("a second press started another translation while one was out")
	}
	close(release)
	translateSettled(t)
	mu.Lock()
	defer mu.Unlock()
	if asks != 1 {
		t.Fatalf("the AI was asked %d times, want one", asks)
	}
}

func TestChatTranslateCloseDropsALateAnswer(t *testing.T) {
	withChatTranslateChat(t, []ChatMessage{{ID: "m1", Sender: "Sam", Text: "Good morning"}})
	chatTranslateReady = func() bool { return true }
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	chatTranslateAsk = func(context.Context, string, string) (string, error) {
		started <- struct{}{}
		<-release
		return "Guten Morgen", nil
	}
	if !chatTranslateStart(ChatMessage{ID: "m1", Sender: "Sam", Text: "Good morning"}, "de", appConfig) {
		t.Fatal("the press did not start a translation")
	}
	<-started
	chatTranslateClose()
	close(release)
	time.Sleep(50 * time.Millisecond)
	chatTranslateApply()
	chatTranslate.mu.Lock()
	defer chatTranslate.mu.Unlock()
	if chatTranslate.open || chatTranslate.text != "" {
		t.Fatalf("a late answer came back onto a closed card: open=%v text=%q", chatTranslate.open, chatTranslate.text)
	}
}

func TestChatTranslateErrorIsShownOnTheCard(t *testing.T) {
	withChatTranslateChat(t, []ChatMessage{{ID: "m1", Sender: "Sam", Text: "Good morning"}})
	chatTranslateReady = func() bool { return true }
	chatTranslateAsk = func(context.Context, string, string) (string, error) {
		return "", errAITranslateUnavailable
	}
	open, busy, _, _, errText := func() (bool, bool, string, string, string) {
		chatTranslateStart(ChatMessage{ID: "m1", Sender: "Sam", Text: "Good morning"}, "en", appConfig)
		return translateSettled(t)
	}()
	if !open || busy {
		t.Fatalf("card open=%v busy=%v, want an open, settled card", open, busy)
	}
	if errText != aiTranslateUnavailable() {
		t.Fatalf("card error = %q, want the way to get an AI", errText)
	}
}
