package main

import (
	"testing"
	"time"
)

// TestGameMenuVoiceChatRow checks the in-game menu (Select + L2) carries a
// connected Chat voice call: the row is there only while a call is live, its
// line names the call's state and people, and A mutes or unmutes the call.
func TestGameMenuVoiceChatRow(t *testing.T) {
	prevCall := chatVoiceCurrent
	prevCache := gmCache
	t.Cleanup(func() {
		chatVoiceCurrent = prevCall
		gmCache = prevCache
	})
	cfg := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	appConfig = cfg
	gaOverlay.active, gaOverlay.openedAt, gaOverlay.mode, gaOverlay.title = true, time.Now(), gaModeMenu, "Test Game"

	hasRow := func() bool {
		for _, it := range gmItems(cfg) {
			if it == gmVoiceChat {
				return true
			}
		}
		return false
	}
	chatVoiceCurrent = nil
	if hasRow() {
		t.Fatal("Voice chat row shown with no call")
	}
	chatVoiceCurrent = &chatVoiceCall{invite: "wss://voice.example.com/voice/abc", connected: true}
	if !hasRow() {
		t.Fatal("in-game menu has no Voice chat row during a call")
	}
	chatVoiceCurrent = &chatVoiceCall{invite: "wss://voice.example.com/voice/abc", ended: true}
	if hasRow() {
		t.Fatal("Voice chat row shown after the call ended")
	}

	cases := []struct {
		name string
		snap chatVoiceSnapshot
		want string
	}{
		{"connecting", chatVoiceSnapshot{}, "Connecting…"},
		{"ended", chatVoiceSnapshot{Ended: true, Status: "Stopped"}, "The call ended"},
		{"connected", chatVoiceSnapshot{Connected: true, Status: "Connected", People: []chatVoicePerson{{}, {}}}, "Connected · 2 people · A mutes"},
		{"alone", chatVoiceSnapshot{Connected: true, Status: "Connected"}, "Connected · A mutes"},
		{"muted", chatVoiceSnapshot{Connected: true, Status: "Connected", Muted: true, People: []chatVoicePerson{{}}}, "Muted · 1 person · A unmutes"},
		{"no mic", chatVoiceSnapshot{Connected: true, Status: chatVoiceMicGone, Muted: true, People: []chatVoicePerson{{}, {}, {}}}, "No microphone · A retries · 3 people"},
	}
	for _, tc := range cases {
		label, sub := gmVoiceChatLabel(tc.snap)
		if label != "Voice chat" || sub != tc.want {
			t.Fatalf("%s: %q / %q, want %q", tc.name, label, sub, tc.want)
		}
	}

	// A on the row toggles the call's mute and leaves it connected.
	chatVoiceCurrent = &chatVoiceCall{invite: "wss://voice.example.com/voice/abc", connected: true}
	idx := -1
	for i, it := range gmItems(cfg) {
		if it == gmVoiceChat {
			idx = i
			break
		}
	}
	gaOverlay.sel = idx
	reset := func() {
		gmCache.openedAt, gmCache.at, gmCache.items, gmCache.labels = time.Time{}, time.Time{}, nil, nil
		gmCache.hotkeys, gmCache.hotSet, gmCache.hotAt = "", false, time.Time{}
	}
	reset()
	gmPress(cfg, gaBtnA)
	if !chatVoiceCurrent.muted || !chatVoiceCurrent.connected {
		t.Fatalf("A on the Voice chat row: muted=%v connected=%v", chatVoiceCurrent.muted, chatVoiceCurrent.connected)
	}
	reset()
	gmPress(cfg, gaBtnA)
	if chatVoiceCurrent.muted {
		t.Fatal("A on the Voice chat row did not unmute the call")
	}
}
