package main

// jland_chat_key_test.go — the chat key and the always-on feed.
//
// Juka's rules (2026-12-05): the chat is on screen the whole time a session
// runs, L2 is the chat key — a tap opens the quick-chat keyboard, a hold hides
// or shows the feed — and the session sheet is R2, because there is no R3 on
// the handheld. These tests hold those rules: the footer must never name a
// button that does not exist, and the hold must really flip the feed.

import (
	"strings"
	"testing"
)

func TestJlandHintsNameChatOnL2AndSessionOnR2(t *testing.T) {
	savedKeyboard, savedPaused := jlandRT.keyboard, jlandRT.paused
	savedSheet := jlandUI.sheet
	defer func() {
		jlandRT.keyboard, jlandRT.paused = savedKeyboard, savedPaused
		jlandUI.sheet = savedSheet
	}()
	jlandRT.paused = false
	jlandUI.sheet = jlandSheetNone

	want := map[bool][]string{
		false: {"L2 Discord chat", "Hold L2 Hide chat", "R2 Session"},
		true:  {"T Discord chat", "H Hide chat", "M Session"},
	}
	for _, keyboard := range []bool{false, true} {
		jlandRT.keyboard = keyboard
		hints := jlandSceneHints()
		names := make([]string, 0, len(hints))
		seen := map[string]bool{}
		for _, h := range hints {
			name := strings.TrimSpace(h.Button + " " + h.Label)
			names = append(names, name)
			seen[name] = true
			if strings.EqualFold(strings.TrimSpace(h.Button), "R3") {
				t.Fatalf("a hint still names R3, which the handheld does not have: %q", name)
			}
		}
		for _, name := range want[keyboard] {
			if !seen[name] {
				t.Fatalf("a hint for chat/session is missing: %q (have %v)", name, names)
			}
		}
	}
}

func TestJlandChatFeedHidesAndShowsOnAHold(t *testing.T) {
	savedHidden, savedRoom := jlandUI.chatHidden, jlandNet.room
	defer func() {
		jlandUI.chatHidden, jlandNet.room = savedHidden, savedRoom
	}()

	room, _ := newJlandRoom("Chat", "Ada")
	jlandNet.room = room
	jlandUI.chatHidden = false

	jlandToggleChatFeed()
	if !jlandUI.chatHidden {
		t.Fatal("a hold did not hide the chat feed")
	}
	jlandToggleChatFeed()
	if jlandUI.chatHidden {
		t.Fatal("a second hold did not bring the chat feed back")
	}
}

func TestJlandChatFeedHoldIsIgnoredWithoutASession(t *testing.T) {
	savedHidden, savedRoom := jlandUI.chatHidden, jlandNet.room
	defer func() {
		jlandUI.chatHidden, jlandNet.room = savedHidden, savedRoom
	}()

	jlandNet.room = nil
	jlandNet.client = nil
	jlandUI.chatHidden = false
	jlandToggleChatFeed()
	if jlandUI.chatHidden {
		t.Fatal("L2 hid a feed there is no session for")
	}
}

// TestJlandChatKeyHoldIsLongerThanATap keeps the two meanings apart: the hold
// threshold has to be well clear of an ordinary press, or tapping to chat
// would sometimes hide the chat instead.
func TestJlandChatKeyHoldIsLongerThanATap(t *testing.T) {
	if jlandChatKeyHold < 300 || jlandChatKeyHold > 800 {
		t.Fatalf("the chat key's hold is %d ms; a tap/hold split wants roughly 400", jlandChatKeyHold)
	}
}

// TestJlandBrowserGameHintsAgreeWithTheGame checks the copy of the controls the
// Browser's offline card draws while JukaLand runs in its page area: it names
// the same chat and session keys, and no R3.
func TestJlandBrowserGameHintsAgreeWithTheGame(t *testing.T) {
	for name, hints := range map[string][]FooterHint{"pad": brwGamePadHints, "keyboard": brwGameKeyHints} {
		names := make([]string, 0, len(hints))
		seen := map[string]bool{}
		for _, h := range hints {
			entry := strings.TrimSpace(h.Button + " " + h.Label)
			names = append(names, entry)
			seen[entry] = true
			if strings.EqualFold(strings.TrimSpace(h.Button), "R3") {
				t.Fatalf("the browser game's %s hints name R3: %q", name, entry)
			}
		}
		for _, want := range []string{"Discord chat", "Session"} {
			found := false
			for entry := range seen {
				if strings.HasSuffix(strings.ToLower(entry), " "+strings.ToLower(want)) {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("the browser game's %s hints do not name %s: %v", name, want, names)
			}
		}
	}
}
