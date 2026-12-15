package main

import "testing"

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
