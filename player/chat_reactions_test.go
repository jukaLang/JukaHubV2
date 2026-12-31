package main

import "testing"

// The counts line under a message names what it has, in singular or plural,
// and stays empty when it has neither vote.
func TestChatReactionLine(t *testing.T) {
	cases := []struct {
		msg  ChatMessage
		want string
	}{
		{ChatMessage{}, ""},
		{ChatMessage{Likes: 1}, "👍 1 like"},
		{ChatMessage{Likes: 3}, "👍 3 likes"},
		{ChatMessage{Dislikes: 1}, "👎 1 dislike"},
		{ChatMessage{Dislikes: 2}, "👎 2 dislikes"},
		{ChatMessage{Likes: 3, Dislikes: 1, Liked: true}, "👍 3 likes · 👎 1 dislike"},
		{ChatMessage{Likes: -4, Dislikes: -1}, ""},
	}
	for _, c := range cases {
		if got := chatReactionLine(c.msg); got != c.want {
			t.Errorf("chatReactionLine(%+v) = %q, want %q", c.msg, got, c.want)
		}
	}
}

// A like and a dislike are one vote: the second takes the first back, and
// pressing the same one again removes it.
func TestChatReactionsAreOneVote(t *testing.T) {
	old := chatSavedMessages
	chatSavedMessages = nil
	t.Cleanup(func() {
		chatMutex.Lock()
		chatSavedMessages = old
		chatMutex.Unlock()
	})
	chatMutex.Lock()
	chatAppendLocked(chatTabSaved, ChatMessage{ID: "react-1", Sender: "Me", Text: "hello"})
	chatMutex.Unlock()

	if !chatToggleLike(chatTabSaved, "react-1") {
		t.Fatal("the message was not found to like")
	}
	if m := chatTabMessages(chatTabSaved)[0]; m.Likes != 1 || !m.Liked {
		t.Fatalf("after a like: likes %d liked %v", m.Likes, m.Liked)
	}
	if !chatToggleDislike(chatTabSaved, "react-1") {
		t.Fatal("the message was not found to dislike")
	}
	m := chatTabMessages(chatTabSaved)[0]
	if m.Likes != 0 || m.Liked || m.Dislikes != 1 || !m.Disliked {
		t.Fatalf("after a dislike: likes %d liked %v dislikes %d disliked %v",
			m.Likes, m.Liked, m.Dislikes, m.Disliked)
	}
	chatToggleDislike(chatTabSaved, "react-1")
	if m := chatTabMessages(chatTabSaved)[0]; m.Dislikes != 0 || m.Disliked {
		t.Fatalf("after undoing the dislike: dislikes %d disliked %v", m.Dislikes, m.Disliked)
	}
}
