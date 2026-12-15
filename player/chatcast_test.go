package main

// chatcast_test.go — the chat's Screen Share link flow: a posted share link is
// a Watch action and a WATCH card, and a normal link keeps its Open action.

import (
	"strings"
	"testing"
)

func TestChatOffersWatchForAScreenShareLink(t *testing.T) {
	share := "http://192.168.1.42:8317/watch?c=abcdefghijklmnop"
	public := "https://jukahub.tail1234.ts.net/watch?c=abcdefghijklmnop"
	page := "https://example.com/story"
	chatMutex.Lock()
	oldMsgs, oldTab, oldViews := chatMessages, chatActiveTab.Load(), chatViews
	chatMessages = []ChatMessage{
		{ID: "cs-1", Sender: "Ann", Text: "watch this\n" + share},
		{ID: "cs-2", Sender: "Bob", Text: "read this\n" + page},
		{ID: "cs-3", Sender: "Cid", Text: page + "\n" + share},
		{ID: "cs-4", Sender: "Dee", Text: "http://10.0.0.5/watch?c=x"},
		{ID: "cs-5", Sender: "Eve", Text: "from anywhere\n" + public},
	}
	chatActiveTab.Store(int32(chatTabCommunity))
	chatViews[chatTabCommunity].files = nil
	chatMutex.Unlock()
	t.Cleanup(func() {
		chatMutex.Lock()
		chatMessages, chatViews = oldMsgs, oldViews
		chatActiveTab.Store(oldTab)
		chatMutex.Unlock()
	})

	has := func(index int, kind, label string) bool {
		for _, action := range chatSelectionActions(index) {
			if action.kind == kind && action.label == label {
				return true
			}
		}
		return false
	}
	if !has(0, "watch_cast", "Watch") {
		t.Fatalf("actions for a share link = %+v, want Watch", chatSelectionActions(0))
	}
	if has(0, "open", "Open link") {
		t.Fatalf("actions for a share link = %+v, want no Open link", chatSelectionActions(0))
	}
	if has(1, "watch_cast", "Watch") {
		t.Fatalf("actions for a page link = %+v, want no Watch", chatSelectionActions(1))
	}
	if !has(1, "open", "Open link") {
		t.Fatalf("actions for a page link = %+v, want Open link", chatSelectionActions(1))
	}
	// A message with both keeps both offers, and Open link goes to the page,
	// not to the share link's own Watch.
	if !has(2, "watch_cast", "Watch") || !has(2, "open", "Open link") {
		t.Fatalf("actions for both links = %+v, want Watch and Open link", chatSelectionActions(2))
	}
	if cast, open, plays := chatActionLinks(ChatMessage{Text: page + "\n" + share}); cast != share || open != page || plays {
		t.Fatalf("action links = %q, %q, plays=%v; want %q, %q", cast, open, plays, share, page)
	}
	// A link without the share's port is not a Watch link: the viewer would
	// refuse it, so it gets the ordinary Open action instead.
	if has(3, "watch_cast", "Watch") || !has(3, "open", "Open link") {
		t.Fatalf("actions for a portless link = %+v, want Open link only", chatSelectionActions(3))
	}
	// The public link has no port because https means 443: it is still a share.
	if !has(4, "watch_cast", "Watch") {
		t.Fatalf("actions for the public link = %+v, want Watch", chatSelectionActions(4))
	}
	if cast, _, _ := chatActionLinks(ChatMessage{Text: public}); cast != public {
		t.Fatalf("public share link = %q, want %q", cast, public)
	}
	// A share link after the third link still gets Watch: the action scan is
	// not limited to the preview cards.
	many := page + "\n" + page + "/two\n" + page + "/three\n" + page + "/four\n" + share
	if cast, _, _ := chatActionLinks(ChatMessage{Text: many}); cast != share {
		t.Fatalf("share link after four links = %q, want %q", cast, share)
	}

	label := chatLinkLabelFor(share)
	if !label.watch || label.host != "JukaHub Screen Share" || label.initial != "J" {
		t.Fatalf("share card label = %+v", label)
	}
	if normal := chatLinkLabelFor(page); normal.watch {
		t.Fatalf("a page link got the Watch card: %+v", normal)
	}
}

func TestChatScreenShareTextNamesTheNetworkLimit(t *testing.T) {
	link := "http://192.168.1.42:8317/watch?c=abcdefghijklmnop"
	text := chatScreenShareText(link)
	if !strings.Contains(text, link) || !strings.Contains(text, "same Wi-Fi") {
		t.Fatalf("share message = %q", text)
	}
}

func TestChatScreenShareTextForThePublicLink(t *testing.T) {
	link := "https://jukahub.tail1234.ts.net/watch?c=abcdefghijklmnop"
	text := chatScreenShareText(link)
	if !strings.Contains(text, link) || !strings.Contains(text, "anywhere") {
		t.Fatalf("public share message = %q", text)
	}
	if strings.Contains(text, "same Wi-Fi") {
		t.Fatalf("public share message still names the local network: %q", text)
	}
	if !castShareLinkIsPublic(link) || castShareLinkIsPublic("http://192.168.1.42:8317/watch?c=x") {
		t.Fatal("castShareLinkIsPublic does not tell the two links apart")
	}
}
