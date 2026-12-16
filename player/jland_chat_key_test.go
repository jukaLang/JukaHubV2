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

	"github.com/veandco/go-sdl2/sdl"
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

// jlandChatKeyTestSetup puts the chat key's globals where a tap/hold test
// needs them and hands them back after: the trigger's clock, the keyboard
// the tap opens, the sheet the tap opens with no session, and the session
// itself. The keyboard half needs the same footing the virtual keyboard's
// own tests use.
func jlandChatKeyTestSetup(t *testing.T) {
	t.Helper()
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Fatalf("initialize SDL video: %v", err)
	}
	vkLangTestSetup(t, nil)
	oldDown, oldPaused := jlandRT.l2Down, jlandRT.paused
	oldSheet, oldHidden := jlandUI.sheet, jlandUI.chatHidden
	oldActive, oldTarget := virtualKeyboardActive, vkTarget
	oldRoom, oldClient := jlandNet.room, jlandNet.client
	t.Cleanup(func() {
		jlandRT.l2Down, jlandRT.paused = oldDown, oldPaused
		jlandUI.sheet, jlandUI.chatHidden = oldSheet, oldHidden
		virtualKeyboardActive, vkTarget = oldActive, oldTarget
		jlandNet.room, jlandNet.client = oldRoom, oldClient
		jlandStopDiscovery()
		sdl.StopTextInput()
	})
	jlandRT.l2Down, jlandRT.paused = 0, false
	jlandUI.sheet = jlandSheetNone
	virtualKeyboardActive = false
}

// jlandChatKeyTap drives one tap of L2 through the trigger state machine the
// pad poll feeds: down, held a moment, released well inside the hold time.
func jlandChatKeyTap(t *testing.T) {
	t.Helper()
	jlandChatTriggerTick(true, 1000)
	jlandChatTriggerTick(true, 1050)
	jlandChatTriggerTick(false, 1000+100)
	if jlandRT.l2Down != 0 {
		t.Fatalf("the chat key is still marked down after its release (%d ms)", jlandRT.l2Down)
	}
}

// TestJlandChatKeyTapOpensTheKeyboard is the tap half of the key, through the
// dispatch the pad poll makes on release: in a session a tap opens the
// virtual keyboard on a message (and brings a hidden feed back), because
// that is what the footer promises. A tap that only unhid a hidden feed —
// and did nothing at all the rest of the time — left L2 feeling dead and
// chat unreachable from the pad.
func TestJlandChatKeyTapOpensTheKeyboard(t *testing.T) {
	jlandChatKeyTestSetup(t)
	room, _ := newJlandRoom("Chat", "Ada")
	jlandNet.room, jlandNet.client = room, nil
	jlandUI.chatHidden = true

	jlandChatKeyTap(t)

	if !virtualKeyboardActive || vkTarget != vkTargetJLandChat {
		t.Fatalf("a tap opened keyboard=%v target=%v, want the session-chat keyboard", virtualKeyboardActive, vkTarget)
	}
	if jlandUI.chatHidden {
		t.Fatal("a tap to chat left the feed hidden")
	}
}

// TestJlandChatKeyTapWithoutASessionOpensTheSessionSheet: alone, the same
// tap is the way into multiplayer, so it opens the session sheet instead of
// doing nothing.
func TestJlandChatKeyTapWithoutASessionOpensTheSessionSheet(t *testing.T) {
	jlandChatKeyTestSetup(t)
	jlandNet.room, jlandNet.client = nil, nil

	jlandChatKeyTap(t)

	if jlandUI.sheet != jlandSheetSession {
		t.Fatalf("a solo tap opened sheet %d, want the session sheet", jlandUI.sheet)
	}
	if virtualKeyboardActive {
		t.Fatal("a solo tap opened a keyboard with no session to chat in")
	}
}

// TestJlandChatKeyHoldHidesTheFeedThroughTheTrigger: a press held past the
// threshold hides the feed on release and opens nothing — the other half of
// the dispatch, so the tap/hold split cannot creep back together.
func TestJlandChatKeyHoldHidesTheFeedThroughTheTrigger(t *testing.T) {
	jlandChatKeyTestSetup(t)
	room, _ := newJlandRoom("Chat", "Ada")
	jlandNet.room, jlandNet.client = room, nil
	jlandUI.chatHidden = false

	jlandChatTriggerTick(true, 1000)
	jlandChatTriggerTick(false, 1000+jlandChatKeyHold+150)

	if !jlandUI.chatHidden {
		t.Fatal("a hold did not hide the chat feed")
	}
	if virtualKeyboardActive || jlandUI.sheet != jlandSheetNone {
		t.Fatal("a hold opened the keyboard or a sheet; hiding the feed is all it does")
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
