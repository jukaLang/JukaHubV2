package main

// jland_chat_key_test.go — the chat key, the full chat box and the always-on
// feed.
//
// Juka's rules (2026-12-16): L2 is the chat key — a tap opens the full opaque
// chat box with the session and Discord history (alone or in a session), a
// hold hides or shows the feed — and the session sheet is R2, because there is
// no R3 on the handheld. These tests hold those rules: the footer must never
// name a button that does not exist, the chat box must show the whole Discord
// log without a session, and the hold must really flip the feed.

import (
	"fmt"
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
	oldScroll, oldTotal, oldVisible := jlandUI.chatScroll, jlandUI.chatTotal, jlandUI.chatVisible
	oldRows, oldCount := jlandUI.rows, jlandUI.count
	oldActive, oldTarget := virtualKeyboardActive, vkTarget
	oldRoom, oldClient := jlandNet.room, jlandNet.client
	t.Cleanup(func() {
		jlandRT.l2Down, jlandRT.paused = oldDown, oldPaused
		jlandUI.sheet, jlandUI.chatHidden = oldSheet, oldHidden
		jlandUI.chatScroll, jlandUI.chatTotal, jlandUI.chatVisible = oldScroll, oldTotal, oldVisible
		jlandUI.rows, jlandUI.count = oldRows, oldCount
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

// TestJlandChatKeyTapOpensTheChatBox is the tap half of the key, through the
// dispatch the pad poll makes on release: in a session a tap opens the full
// chat box (and brings a hidden feed back), not a keyboard that hides the log.
// The box has the history and the Say something row; the keyboard is one press
// away from there.
func TestJlandChatKeyTapOpensTheChatBox(t *testing.T) {
	jlandChatKeyTestSetup(t)
	room, _ := newJlandRoom("Chat", "Ada")
	jlandNet.room, jlandNet.client = room, nil
	jlandUI.chatHidden = true

	jlandChatKeyTap(t)

	if jlandUI.sheet != jlandSheetChat {
		t.Fatalf("a tap opened sheet %d, want the full chat box", jlandUI.sheet)
	}
	if virtualKeyboardActive {
		t.Fatal("a tap opened the keyboard over the chat log; the keyboard is the chat box's Say row")
	}
	if jlandUI.chatHidden {
		t.Fatal("a tap to chat left the feed hidden")
	}
}

// TestJlandChatKeyTapWithoutASessionOpensTheChatBox: alone, the same tap opens
// the chat box on the Discord community log, instead of sending the player to
// the session sheet where the chat log cannot be read.
func TestJlandChatKeyTapWithoutASessionOpensTheChatBox(t *testing.T) {
	jlandChatKeyTestSetup(t)
	jlandNet.room, jlandNet.client = nil, nil

	jlandChatKeyTap(t)

	if jlandUI.sheet != jlandSheetChat {
		t.Fatalf("a solo tap opened sheet %d, want the full chat box", jlandUI.sheet)
	}
	if virtualKeyboardActive {
		t.Fatal("a solo tap opened a keyboard instead of showing the chat log")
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

// TestJlandChatBoxShowsDiscordHistoryWithoutASession checks the chat box reads
// the whole recent community log, not only the eight lines the corner feed was
// limited to, and does so with no multiplayer session running.
func TestJlandChatBoxShowsDiscordHistoryWithoutASession(t *testing.T) {
	resetJlandChatForTest(t)
	for i := 0; i < 12; i++ {
		postChatMessageFiles("You", fmt.Sprintf("message %02d from the channel", i), nil, false)
	}

	log := jlandChatLogLines()
	if len(log) != 12 {
		t.Fatalf("the chat box has %d lines, want all 12 from the channel: %+v", len(log), log)
	}
	if log[0].Text != "message 00 from the channel" {
		t.Fatalf("the oldest channel line is missing from the chat box: %q", log[0].Text)
	}
	for _, line := range log {
		if line.Source != "discord" {
			t.Fatalf("a channel line is not marked as Discord: %+v", line)
		}
	}
}

// TestJlandChatBoxFillIsOpaque holds the chat window's surface opaque, so the
// world underneath cannot show through its text.
func TestJlandChatBoxFillIsOpaque(t *testing.T) {
	if fill := jlandChatBoxFill(); fill.A != 255 {
		t.Fatalf("the chat box fill has alpha %d, want 255 (non-transparent)", fill.A)
	}
}

// TestJlandChatSoloSendPostsToCommunity checks that a message said from the
// chat box without a session goes to the same community channel, and appears
// in the chat box's log.
func TestJlandChatSoloSendPostsToCommunity(t *testing.T) {
	resetJlandChatForTest(t)
	jlandNet.room, jlandNet.client = nil, nil

	const text = "hello from the JukaLand chat box"
	if err := jlandChatSend(text); err != nil {
		t.Fatalf("send from the chat box: %v", err)
	}

	found := false
	for _, msg := range chatTabMessages(chatTabCommunity) {
		if msg.Text == text && msg.Pending {
			found = true
		}
	}
	if !found {
		t.Fatalf("the chat box did not queue the message in the community tab: %+v", chatTabMessages(chatTabCommunity))
	}
	for _, line := range jlandChatLogLines() {
		if line.Text == text {
			return
		}
	}
	t.Fatal("the message said from the chat box is not in its log")
}

// TestJlandChatBoxDrawsAndScrollsTheFullLog paints the chat box at the shipped
// canvas, checks the card is laid out inside the view and its rows have hit
// rectangles, and checks the log scroll clamps to the history instead of
// running past either end.
func TestJlandChatBoxDrawsAndScrollsTheFullLog(t *testing.T) {
	legibleTestInitFonts(t)
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Fatalf("initialize SDL video: %v", err)
	}
	resetJlandChatForTest(t)
	cfg := sheetTestConfig(t)
	oldSheet, oldRows, oldFocus, oldCount := jlandUI.sheet, jlandUI.rows, jlandUI.focus, jlandUI.count
	oldView, oldCard := jlandUI.view, jlandUI.card
	oldScroll, oldTotal, oldVisible := jlandUI.chatScroll, jlandUI.chatTotal, jlandUI.chatVisible
	t.Cleanup(func() {
		jlandUI.sheet, jlandUI.rows, jlandUI.focus, jlandUI.count = oldSheet, oldRows, oldFocus, oldCount
		jlandUI.view, jlandUI.card = oldView, oldCard
		jlandUI.chatScroll, jlandUI.chatTotal, jlandUI.chatVisible = oldScroll, oldTotal, oldVisible
	})
	for i := 0; i < 60; i++ {
		postChatMessageFiles("You", fmt.Sprintf("message %02d from the channel with enough words to wrap on a narrow chat card", i), nil, false)
	}
	jlandUI.sheet = jlandSheetChat
	jlandUI.rows = nil
	jlandUI.rowSig = ""
	jlandUI.rowsAt = 0
	jlandUI.focus = 0
	jlandUI.chatScroll, jlandUI.chatTotal, jlandUI.chatVisible = 0, 0, 0

	view := sdl.Rect{X: 0, Y: 0, W: 1280, H: 720}
	r := menuContainmentRenderer(t, 1280, 720)
	jlandDrawSheet(r, cfg, view)

	card := jlandUI.card
	if card.W <= 0 || card.H <= 0 {
		t.Fatal("the chat box laid out no card")
	}
	if card.X < view.X || card.Y < view.Y || card.X+card.W > view.X+view.W || card.Y+card.H > view.Y+view.H {
		t.Fatalf("the chat box card %+v runs outside the view", card)
	}
	if jlandUI.count == 0 {
		t.Fatal("the chat box drew none of its rows (Say something, Close)")
	}
	if jlandUI.chatTotal <= jlandUI.chatVisible {
		t.Fatalf("the chat box fitted all %d lines at once; the test needs more history than one screen", jlandUI.chatTotal)
	}
	maxScroll := jlandUI.chatTotal - jlandUI.chatVisible
	jlandChatScrollBy(5)
	if jlandUI.chatScroll != 5 {
		t.Fatalf("scrolling up moved to %d, want 5", jlandUI.chatScroll)
	}
	jlandChatScrollBy(maxScroll + 100)
	if jlandUI.chatScroll != maxScroll {
		t.Fatalf("scrolling past the oldest line stopped at %d, want %d", jlandUI.chatScroll, maxScroll)
	}
	jlandChatScrollBy(-(maxScroll + 100))
	if jlandUI.chatScroll != 0 {
		t.Fatalf("scrolling past the newest line stopped at %d, want 0", jlandUI.chatScroll)
	}
}

// TestJlandDepartureClosesSheetEndsSessionAndSavesOwnWorld checks that leaving
// the JukaLand screen by the header's Back pill or the Start menu (the scene
// departure, not B) closes an open sheet, ends the session and saves the
// device's own world — not the host's world it was visiting.
func TestJlandDepartureClosesSheetEndsSessionAndSavesOwnWorld(t *testing.T) {
	resetJlandChatForTest(t)
	_, _, invite := startTestJlandHost(t, 31)

	own := newJlandGame(8)
	own.World.set(3, 3, jlandGold)
	oldGame := jlandRT.game
	oldPaused, oldSheet, oldRows, oldCount := jlandRT.paused, jlandUI.sheet, jlandUI.rows, jlandUI.count
	oldCache := userConfigCache
	t.Cleanup(func() {
		jlandNetLeave()
		jlandRT.game = oldGame
		jlandRT.paused = oldPaused
		jlandUI.sheet, jlandUI.rows, jlandUI.count = oldSheet, oldRows, oldCount
		userConfigCache = oldCache
	})

	jlandRT.game = own
	if err := jlandNetJoin(nil, invite); err != nil {
		t.Fatalf("joining %q: %v", invite, err)
	}
	jlandUI.sheet = jlandSheetChat
	jlandUI.rows = []jlandSheetRow{{label: "Close", action: jlandActClose}}
	jlandUI.count = 1
	jlandRT.paused = false
	userConfigCache = &UserConfig{}

	jlandSceneDeparture(nil, "JukaLand")

	if jlandNet.active() {
		t.Fatal("leaving the JukaLand screen left the session running")
	}
	if jlandUI.sheet != jlandSheetNone || len(jlandUI.rows) != 0 || jlandUI.count != 0 {
		t.Fatalf("leaving left the sheet up: sheet %d, %d rows, count %d", jlandUI.sheet, len(jlandUI.rows), jlandUI.count)
	}
	if jlandRT.paused {
		t.Fatal("leaving left the game paused")
	}
	if jlandRT.game == nil || jlandRT.game.Seed != 8 {
		t.Fatal("leaving did not put the device's own world back")
	}
	if got := jlandRT.game.World.at(3, 3); got != jlandGold {
		t.Fatalf("the own world came back without its block: %s", jlandDef(got).Name)
	}
	if userConfigCache.JukaLand == nil || userConfigCache.JukaLand.Seed != 8 {
		t.Fatalf("the saved world after leaving is %+v, want the device's own world (seed 8)", userConfigCache.JukaLand)
	}
}

// TestJlandPauseMultiplayerCloseReturnsToPause: choosing Multiplayer on the
// pause sheet and backing out of the session sheet returns to the pause sheet,
// not straight into the world.
func TestJlandPauseMultiplayerCloseReturnsToPause(t *testing.T) {
	jlandChatKeyTestSetup(t)
	oldResume := jlandUI.resumePause
	t.Cleanup(func() { jlandUI.resumePause = oldResume })

	jlandSetPaused(true)
	jlandPauseActivate(nil, 1)
	if jlandUI.sheet != jlandSheetSession {
		t.Fatalf("Multiplayer opened sheet %d, want the session sheet", jlandUI.sheet)
	}
	jlandCloseSheet()
	if jlandUI.sheet != jlandSheetNone {
		t.Fatalf("closing the session sheet left sheet %d up", jlandUI.sheet)
	}
	if !jlandRT.paused {
		t.Fatal("closing a session sheet opened from pause dropped straight back into the world")
	}
	jlandSetPaused(false)
}

// TestJlandChatWheelScrollsTheChatBox: the mouse wheel scrolls the open chat
// box's log and clamps at both ends; with no chat box it is not consumed.
func TestJlandChatWheelScrollsTheChatBox(t *testing.T) {
	oldSheet, oldScroll, oldTotal, oldVisible := jlandUI.sheet, jlandUI.chatScroll, jlandUI.chatTotal, jlandUI.chatVisible
	oldKB := virtualKeyboardActive
	t.Cleanup(func() {
		jlandUI.sheet, jlandUI.chatScroll, jlandUI.chatTotal, jlandUI.chatVisible = oldSheet, oldScroll, oldTotal, oldVisible
		virtualKeyboardActive = oldKB
	})
	jlandUI.sheet = jlandSheetChat
	jlandUI.chatTotal, jlandUI.chatVisible, jlandUI.chatScroll = 30, 10, 0

	if !jlandSceneWheel(3) {
		t.Fatal("the wheel was not taken while the chat box was open")
	}
	if jlandUI.chatScroll != 3 {
		t.Fatalf("the wheel scrolled to %d, want 3", jlandUI.chatScroll)
	}
	jlandSceneWheel(100)
	if jlandUI.chatScroll != 20 {
		t.Fatalf("the wheel scrolled past the oldest line to %d, want 20", jlandUI.chatScroll)
	}
	jlandSceneWheel(-100)
	if jlandUI.chatScroll != 0 {
		t.Fatalf("the wheel scrolled past the newest line to %d, want 0", jlandUI.chatScroll)
	}
	virtualKeyboardActive = true
	if jlandSceneWheel(3) {
		t.Fatal("the wheel scrolled the chat box behind the on-screen keyboard")
	}
	if jlandUI.chatScroll != 0 {
		t.Fatalf("the wheel moved the chat box to %d behind the on-screen keyboard", jlandUI.chatScroll)
	}
	virtualKeyboardActive = oldKB
	jlandUI.sheet = jlandSheetNone
	if jlandSceneWheel(1) {
		t.Fatal("the wheel was taken with no chat box open")
	}
}

// TestJlandChatBubblePlacementAvoidsChipAndStaysInView checks the bubble math:
// normal bubbles sit above the name chip, and a bubble near the top edge stays
// inside the view without covering the chip.
func TestJlandChatBubblePlacementAvoidsChipAndStaysInView(t *testing.T) {
	view := sdl.Rect{X: 0, Y: 64, W: 1280, H: 656}
	const bw, bh = int32(190), int32(38)
	checkInside := func(name string, p jlandBubblePlacement) {
		t.Helper()
		if p.W <= 0 || p.H <= 0 || p.X < view.X+4 || p.Y < view.Y+4 ||
			p.X+p.W > view.X+view.W-4 || p.Y+p.H > view.Y+view.H-4 {
			t.Fatalf("%s: bubble %+v is outside the view %+v", name, p, view)
		}
	}

	// Ordinary position: centred, above the chip, with its tail.
	chip := sdl.Rect{X: 738, Y: 300, W: 60, H: 26}
	top := chip.Y + chip.H + 4
	p := jlandPlaceChatBubble(view, 768, top, chip, true, bw, bh)
	checkInside("normal", p)
	if jlandBubbleOverlapsChip(p.X, p.Y, p.W, p.H, chip) {
		t.Fatalf("normal bubble %+v covers the name chip %+v", p, chip)
	}
	if p.X+bw/2 < 760 || p.X+bw/2 > 776 {
		t.Fatalf("normal bubble centre is %d, want it above the speaker at 768", p.X+bw/2)
	}
	if !p.Tail {
		t.Fatal("normal bubble lost its tail")
	}

	// Top edge: no room above the chip, so the bubble stays inside the view
	// and moves beside the chip instead of covering it.
	chip = sdl.Rect{X: 738, Y: 84, W: 60, H: 26}
	top = chip.Y + chip.H + 4
	p = jlandPlaceChatBubble(view, 768, top, chip, true, bw, bh)
	checkInside("top edge", p)
	if jlandBubbleOverlapsChip(p.X, p.Y, p.W, p.H, chip) {
		t.Fatalf("top-edge bubble %+v covers the name chip %+v", p, chip)
	}
	if p.Y != view.Y+4 {
		t.Fatalf("top-edge bubble top is %d, want the view top %d", p.Y, view.Y+4)
	}

	// Side edge: the bubble is clamped inside the view.
	chip = sdl.Rect{X: 1240, Y: 300, W: 60, H: 26}
	top = chip.Y + chip.H + 4
	p = jlandPlaceChatBubble(view, 1270, top, chip, true, bw, bh)
	checkInside("right edge", p)
	if jlandBubbleOverlapsChip(p.X, p.Y, p.W, p.H, chip) {
		t.Fatalf("right-edge bubble %+v covers the name chip %+v", p, chip)
	}
	p = jlandPlaceChatBubble(view, 10, top, sdl.Rect{X: -20, Y: 300, W: 60, H: 26}, true, bw, bh)
	checkInside("left edge", p)

	// No name chip: the bubble still stays inside the view near the top.
	p = jlandPlaceChatBubble(view, 640, 80, sdl.Rect{}, false, bw, bh)
	checkInside("top edge without a name", p)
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
