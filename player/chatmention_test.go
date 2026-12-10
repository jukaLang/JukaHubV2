package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestChatMentionToken(t *testing.T) {
	cases := []struct {
		draft  string
		start  int
		prefix string
		ok     bool
	}{
		{"@", 0, "", true},
		{"hello @al", 6, "al", true},
		{"hello (@al", 7, "al", true},
		{"hello @Alex[TSP]", 6, "Alex[TSP]", true},
		{"hello @alex ", 0, "", false},         // finished mention
		{"mail bob@example.com", 0, "", false}, // an address, not a ping
		{"hello @al@ex", 0, "", false},
		{"no mention here", 0, "", false},
	}
	for _, tc := range cases {
		start, prefix, ok := chatMentionToken(tc.draft)
		if ok != tc.ok || (ok && (start != tc.start || prefix != tc.prefix)) {
			t.Errorf("chatMentionToken(%q) = (%d, %q, %v), want (%d, %q, %v)",
				tc.draft, start, prefix, ok, tc.start, tc.prefix, tc.ok)
		}
	}
}

func TestChatMentionSpans(t *testing.T) {
	text := "Mail bob@example.com, say hi to @Alex[TSP] and @sam. Also https://x.test/@path"
	got := chatMentionSpans(text)
	want := [][2]int{
		{strings.Index(text, "@Alex[TSP]"), strings.Index(text, "@Alex[TSP]") + len("@Alex[TSP]")},
		{strings.Index(text, "@sam"), strings.Index(text, "@sam") + len("@sam")},
		{strings.Index(text, "@path"), strings.Index(text, "@path") + len("@path")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("chatMentionSpans = %v, want %v", got, want)
	}
}

func TestChatWordPiecesMarksMentionsButNotLinks(t *testing.T) {
	para := "hi @Alex[TSP] https://x.test/@path"
	links := chatURLSpans(para)
	mentions := chatMentionSpans(para)
	pieces := chatWordPieces(para, 0, len(para), links, mentions)

	var mentionText, linkText string
	for _, p := range pieces {
		if p.mention {
			mentionText += p.text
		}
		if p.url != "" {
			linkText += p.text
		}
	}
	if mentionText != "@Alex[TSP]" {
		t.Errorf("mention pieces = %q, want %q", mentionText, "@Alex[TSP]")
	}
	if linkText != "https://x.test/@path" {
		t.Errorf("link pieces = %q, want the whole URL", linkText)
	}
}

func TestChatMentionCandidatesIncludeLocalUsersAndShowNoDuplicateNames(t *testing.T) {
	oldMessages := chatMessages
	chatNameCache.Lock()
	oldName, oldValid := chatNameCache.name, chatNameCache.valid
	chatNameCache.name, chatNameCache.valid = "Me [TSP]", true
	chatNameCache.Unlock()
	chatMessages = []ChatMessage{
		{Sender: "Alex [TSP]", Text: "hi"},
		{Sender: "Alex [TSP]", Text: "again"},
		{Sender: "Sam", Text: "yo"},
	}
	t.Cleanup(func() {
		chatMessages = oldMessages
		chatNameCache.Lock()
		chatNameCache.name, chatNameCache.valid = oldName, oldValid
		chatNameCache.Unlock()
	})

	rows := chatMentionCandidates("al")
	if len(rows) != 1 || rows[0].Name != "Alex [TSP]" {
		t.Fatalf("chatMentionCandidates(\"al\") = %+v, want only Alex", rows)
	}
	// A TrimUI user who never had a Discord account still answers a mention:
	// the history is the only source, and no user id is required.
	if rows[0].UserID != "" {
		t.Errorf("candidate has a Discord id %q; a relayed user should not need one", rows[0].UserID)
	}

	all := chatMentionCandidates("")
	if len(all) == 0 || all[0].Local != true {
		t.Errorf("chatMentionCandidates(\"\") = %+v, want the local user first", all)
	}
}

func TestChatMentionInsertFinishesTheToken(t *testing.T) {
	oldDraft, oldPanel, oldMessages := chatInputText, chatMention, chatMessages
	chatNameCache.Lock()
	oldName, oldValid := chatNameCache.name, chatNameCache.valid
	chatNameCache.name, chatNameCache.valid = "Me", true
	chatNameCache.Unlock()
	chatInputText = "hi @al"
	chatMention = chatMentionPanel{Source: "stale"}
	chatMessages = []ChatMessage{{Sender: "Alex [TSP]", Text: "hello"}}
	t.Cleanup(func() {
		chatInputText = oldDraft
		chatMention = oldPanel
		chatMessages = oldMessages
		chatNameCache.Lock()
		chatNameCache.name, chatNameCache.valid = oldName, oldValid
		chatNameCache.Unlock()
	})

	chatMentionRefresh()
	if !chatMention.Active || len(chatMention.Rows) == 0 {
		t.Fatalf("the @al list did not open: %+v", chatMention)
	}
	if !chatMentionInsertFocused() {
		t.Fatal("chatMentionInsertFocused did not insert")
	}
	if want := "hi @Alex[TSP] "; chatInputText != want {
		t.Errorf("draft = %q, want %q", chatInputText, want)
	}
	if chatMention.Active {
		t.Error("the list stayed open after inserting")
	}
}

func TestChatMentionProfileFindsNameWithoutID(t *testing.T) {
	oldMessages := chatMessages
	chatNameCache.Lock()
	oldName, oldValid := chatNameCache.name, chatNameCache.valid
	chatNameCache.name, chatNameCache.valid = "Me", true
	chatNameCache.Unlock()
	chatMessages = []ChatMessage{{Sender: "Alex [TSP]", Text: "hello"}}
	t.Cleanup(func() {
		chatMessages = oldMessages
		chatNameCache.Lock()
		chatNameCache.name, chatNameCache.valid = oldName, oldValid
		chatNameCache.Unlock()
	})

	p, ok := chatMentionProfile("@Alex[TSP]")
	if !ok || p.Name != "Alex [TSP]" {
		t.Fatalf("chatMentionProfile = (%+v, %v), want Alex", p, ok)
	}
}
