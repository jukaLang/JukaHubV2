package main

import (
	"strings"
	"testing"
	"time"
)

// A new community chat message from someone else files an unread row under
// Chat with an "Open" action and raises a toast, unless the user is reading the
// community chat at its newest message.
func TestChatNotifyIncoming(t *testing.T) {
	clearToastAfterTest(t)
	oldTab := chatLiveTab.Load()
	oldHist := append([]notification(nil), nc.history...)
	oldOpen := nc.open
	t.Cleanup(func() {
		chatLiveTab.Store(oldTab)
		notifHistoryMu.Lock()
		nc.history = oldHist
		notifHistoryMu.Unlock()
		nc.open = oldOpen
	})
	clearQueue := func() {
		currentToastMu.Lock()
		toastQueue = nil
		currentToastMu.Unlock()
	}
	clearQueue()
	t.Cleanup(clearQueue)
	notifHistoryMu.Lock()
	nc.history = nil
	notifHistoryMu.Unlock()
	nc.open = false
	chatLiveTab.Store(-1)

	if got := chatNotifyLine("Alice", "  hello   there "); got != "Alice: hello there" {
		t.Fatalf("chatNotifyLine = %q, want \"Alice: hello there\"", got)
	}
	if got := chatNotifyLine("Alice", "   "); got != "" {
		t.Fatalf("chatNotifyLine of empty text = %q, want empty", got)
	}

	chatNotifyIncoming("Alice", "hello there")
	notifHistoryMu.Lock()
	hist := append([]notification(nil), nc.history...)
	notifHistoryMu.Unlock()
	if len(hist) == 0 || hist[0].Message != "Alice: hello there" {
		t.Fatalf("history = %+v, want a row \"Alice: hello there\"", hist)
	}
	row := hist[0]
	if row.Source != notifSrcChat {
		t.Fatalf("row source = %q, want %q", row.Source, notifSrcChat)
	}
	if row.Read {
		t.Fatal("a chat message from someone else was filed read; the bell would not count it")
	}
	if row.Action.Kind != notifActChat {
		t.Fatalf("row action = %q, want %q", row.Action.Kind, notifActChat)
	}
	if notifActions[notifActChat] == nil {
		t.Fatal("the chat row's action is not registered")
	}
	currentToastMu.Lock()
	toast := currentToast.Message
	currentToastMu.Unlock()
	if toast != "Alice: hello there" {
		t.Fatalf("toast = %q, want the chat line", toast)
	}

	// Reading the community chat at its newest message: no toast and no row.
	notifHistoryMu.Lock()
	nc.history = nil
	notifHistoryMu.Unlock()
	currentToastMu.Lock()
	currentToast = ToastState{}
	currentToastMu.Unlock()
	chatLiveTab.Store(int32(chatTabCommunity))
	chatNotifyIncoming("Alice", "second")
	notifHistoryMu.Lock()
	n := len(nc.history)
	notifHistoryMu.Unlock()
	currentToastMu.Lock()
	msg := currentToast.Message
	currentToastMu.Unlock()
	if n != 0 || msg != "" {
		t.Fatalf("reading the chat still notified: %d rows, toast %q", n, msg)
	}
}

// A chat message that arrived in a game is counted as a chat message in the
// "While you were playing" line.
func TestAwaySummaryCountsChat(t *testing.T) {
	got := awaySummaryText([]awayEvent{{kind: awayKindChat}})
	if got != "While you were playing: 1 chat message" {
		t.Fatalf("summary = %q", got)
	}
	got = awaySummaryText([]awayEvent{{kind: awayKindChat}, {kind: awayKindChat}})
	if got != "While you were playing: 2 chat messages" {
		t.Fatalf("summary = %q", got)
	}
}

// toastOverGame decides what is drawn over a running game: a Chat message
// follows the in-game "Chat messages in game" switch (on by default, whatever
// the general setting says, except "Only in the bell"); every other
// notification follows "Notifications while playing: Over the game"; with the
// Select + L2 overlay open the overlay draws the toast itself.
func TestToastOverGame(t *testing.T) {
	cases := []struct {
		name         string
		chat         bool
		whilePlaying int32
		chatInGame   bool
		overlayOpen  bool
		want         bool
	}{
		{"chat, default after", true, notifPlayAfter, true, false, true},
		{"chat, over", true, notifPlayOver, true, false, true},
		{"chat, bell holds it", true, notifPlayBell, true, false, false},
		{"chat turned off in the menu", true, notifPlayAfter, false, false, false},
		{"chat turned off wins over over", true, notifPlayOver, false, false, false},
		{"chat while the overlay is open", true, notifPlayAfter, true, true, false},
		{"other toast while the overlay is open", false, notifPlayOver, false, true, false},
		{"other toast, over", false, notifPlayOver, false, false, true},
		{"other toast, after", false, notifPlayAfter, true, false, false},
		{"other toast, bell", false, notifPlayBell, true, false, false},
	}
	for _, tc := range cases {
		if got := toastOverGame(tc.chat, tc.whilePlaying, tc.chatInGame, tc.overlayOpen); got != tc.want {
			t.Fatalf("%s: toastOverGame = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A Chat message card needs no In-game indicators switch; a plain notification
// card does, and the launch hint always shows.
func TestIngameHUDNoteShown(t *testing.T) {
	if ingameHUDNoteShown(false, ingameHUDNote{msg: "Download ready"}) {
		t.Fatal("a notification without In-game indicators would draw")
	}
	if !ingameHUDNoteShown(true, ingameHUDNote{msg: "Download ready"}) {
		t.Fatal("a notification with In-game indicators does not draw")
	}
	if !ingameHUDNoteShown(false, ingameHUDNote{msg: "Hold Select + L2", launchHint: true}) {
		t.Fatal("the launch hint does not draw without In-game indicators")
	}
	if !ingameHUDNoteShown(false, ingameHUDNote{msg: "Alice: hi", chat: true}) {
		t.Fatal("a Chat message does not draw without In-game indicators")
	}
}

// Chat messages in game is on by default, stored as chatNotifyInGame, follows
// a stored false, and the Select + L2 menu row turns it off and on.
func TestChatMessagesInGameSetting(t *testing.T) {
	prevLive := chatNotifyInGame.Load()
	prevApp := appConfig
	prevOverlay := gaOverlay
	prevCache := gmCache
	t.Cleanup(func() {
		chatNotifyInGame.Store(prevLive)
		appConfig = prevApp
		gaOverlay = prevOverlay
		gmCache = prevCache
	})
	chatNotifyInGame.Store(true)
	cfg := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	appConfig = cfg
	if !chatNotifyInGameEnabled(cfg) {
		t.Fatal("Chat messages in game is off by default")
	}
	if !chatNotifyInGameEnabled(nil) {
		t.Fatal("Chat messages in game needs a config to be on")
	}
	cfg.Variables.Custom[chatNotifyInGameKey] = "false"
	if chatNotifyInGameEnabled(cfg) {
		t.Fatal("stored false did not turn Chat messages in game off")
	}
	notifPrefsBind(cfg)
	if chatNotifyInGame.Load() {
		t.Fatal("notifPrefsBind did not follow the stored false")
	}
	cfg.Variables.Custom[chatNotifyInGameKey] = "true"
	notifPrefsBind(cfg)
	if !chatNotifyInGame.Load() {
		t.Fatal("notifPrefsBind did not follow a stored true")
	}

	if label, sub := gmChatNotifyLabel(true, false); label != "Chat messages in game" || !strings.Contains(sub, "A turns off") {
		t.Fatalf("on label = %q / %q", label, sub)
	}
	if label, sub := gmChatNotifyLabel(false, false); label != "Chat messages in game" || !strings.Contains(sub, "A turns on") {
		t.Fatalf("off label = %q / %q", label, sub)
	}
	if label, sub := gmChatNotifyLabel(true, true); label != "Chat messages in game" || !strings.Contains(sub, "Only in the bell") {
		t.Fatalf("bell label = %q / %q", label, sub)
	}

	gaOverlay.active, gaOverlay.openedAt, gaOverlay.mode, gaOverlay.title = true, time.Now(), gaModeMenu, "Test Game"
	idx := -1
	for i, it := range gmItems(cfg) {
		if it == gmChatNotify {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("in-game menu has no Chat messages in game row")
	}
	reset := func() {
		gmCache.openedAt, gmCache.at, gmCache.items, gmCache.labels = time.Time{}, time.Time{}, nil, nil
		gmCache.hotkeys, gmCache.hotSet, gmCache.hotAt = "", false, time.Time{}
	}
	gaOverlay.sel = idx
	reset()
	gmPress(cfg, gaBtnA)
	if chatNotifyInGameEnabled(cfg) || chatNotifyInGame.Load() {
		t.Fatal("A on the Chat messages in game row did not turn it off")
	}
	if v, ok := customString(cfg.Variables.Custom, chatNotifyInGameKey); !ok || v != "false" {
		t.Fatalf("stored value = %q (ok=%v), want \"false\"", v, ok)
	}
	gaOverlay.sel = idx
	reset()
	gmPress(cfg, gaBtnA)
	if !chatNotifyInGameEnabled(cfg) || !chatNotifyInGame.Load() {
		t.Fatal("A on the Chat messages in game row did not turn it back on")
	}
	if v, ok := customString(cfg.Variables.Custom, chatNotifyInGameKey); !ok || v != "true" {
		t.Fatalf("stored value = %q (ok=%v), want \"true\"", v, ok)
	}
}
