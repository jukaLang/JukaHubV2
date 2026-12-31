package main

// jland_chat_test.go — JukaLand's chat, both ways, driven the way the game
// drives it.
//
// A message typed on the keyboard goes through jlandChatSubmit to jlandNetSay,
// which echoes it into the corner feed at once and queues the community-tab
// copy the sender loop posts (chatsync.go). A message from someone else comes
// in two other ways: the host reads the room's chat log (a joiner's line), and
// a joiner applies the host's poll answer. Both land in the same feed, sanitised
// the same way, and a friend walking in is announced with a ping.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

// feedCount counts how many feed lines carry text (and match any predicate).
func feedCount(text string) int {
	n := 0
	for _, line := range jlandNet.feedLines() {
		if line.Text == text {
			n++
		}
	}
	return n
}

// hasControlRune reports whether s carries a character that must never reach a
// drawn line: a newline, a tab or any other control.
func hasControlRune(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// ── What is typed in the game goes out, and is shown once ────────────────

func TestJlandTypedMessagePostsOnceAndShowsOnce(t *testing.T) {
	resetJlandChatForTest(t)
	mock := newMockDiscord(t, nil)
	mock.pointAt(t)
	publishTestDiscordSession(t)
	startTestJlandSession(t)
	oldSheet := jlandUI.sheet
	t.Cleanup(func() { jlandUI.sheet = oldSheet })

	const text = "hello from the world"
	// The keyboard's submit handler is the path a typed message really takes.
	jlandChatSubmit(text)

	line, ok := feedLine(text)
	if !ok {
		t.Fatal("a message typed in the game is not in the world's feed")
	}
	if line.State != "sending" {
		t.Fatalf("the feed says %q for a line that has not gone out, want it waiting", line.State)
	}
	if n := feedCount(text); n != 1 {
		t.Fatalf("the typed line is in the feed %d times before it was posted, want once", n)
	}

	// The host echoes the line back on the next frame; the fold must not draw
	// it again, and nothing has gone to the channel yet.
	g := newJlandGame(5)
	jlandNetTick(g)
	if n := feedCount(text); n != 1 {
		t.Fatalf("the host's echo drew the line %d times, want the one already shown", n)
	}
	if reqs := mock.requests(); len(reqs) != 0 {
		t.Fatalf("the line was posted before the sender loop ran: %v", reqs)
	}

	syncStepWithin(t, 5*time.Second)
	reqs := mock.requests()
	if len(reqs) != 1 {
		t.Fatalf("the channel got %d requests for one typed line, want 1: %v", len(reqs), reqs)
	}
	if !strings.Contains(string(reqs[0].Body), text) {
		t.Fatalf("the one request does not carry the typed line: %s", reqs[0].Body)
	}
	// Discord took it: the tab holds Discord's id and the feed stops waiting.
	if _, ok := chatFindMessage(chatTabCommunity, testDiscordSnowflake); !ok {
		t.Fatalf("the line was not confirmed as sent with Discord's id; tab: %+v", chatTabMessages(chatTabCommunity))
	}
	jlandNet.rebuildFeedNow()
	if got, ok := feedLine(text); !ok || got.State != "" {
		t.Fatalf("the feed still says %q after the channel took the line", got.State)
	}
	if n := feedCount(text); n != 1 {
		t.Fatalf("the line is in the feed %d times after sending, want once", n)
	}
}

// ── A failed send is visible, and can be retried without retyping ────────

func TestJlandUnsentLineIsVisibleAndRetryable(t *testing.T) {
	resetJlandChatForTest(t)
	var calls int32
	mock := newMockDiscord(t, func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if atomic.AddInt32(&calls, 1) == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"message":"Missing Permissions","code":50013}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"id":"%s"}`, testDiscordSnowflake)
	})
	mock.pointAt(t)
	publishTestDiscordSession(t)
	startTestJlandSession(t)
	oldSheet, oldRows, oldFocus := jlandUI.sheet, jlandUI.rows, jlandUI.focus
	t.Cleanup(func() { jlandUI.sheet, jlandUI.rows, jlandUI.focus = oldSheet, oldRows, oldFocus })

	const text = "this one did not go through"
	if err := jlandNetSay(text); err != nil {
		t.Fatalf("say: %v", err)
	}
	line, _ := feedLine(text)
	syncStepWithin(t, 5*time.Second)

	// The player is told, in the feed, that it did not go through.
	jlandNet.rebuildFeedNow()
	if got, ok := feedLine(text); !ok || got.State != "not sent" {
		t.Fatalf("a refused post left the feed saying %q, want \"not sent\"", got.State)
	}
	if msg, ok := chatFindMessage(chatTabCommunity, line.ChatID); !ok || !strings.Contains(strings.ToLower(msg.Error), "won't let this device post") {
		t.Fatalf("a refused post left the message %+v, want one sentence saying Discord refused it", msg)
	}

	// The chat sheet offers the line again, so it never has to be retyped.
	jlandUI.sheet = jlandSheetChat
	jlandUI.focus = 0
	jlandUI.rows = jlandChatRows()
	retryAt := -1
	for i, row := range jlandUI.rows {
		if row.action == jlandActRetry {
			retryAt = i
			if !strings.Contains(row.label, "this one") {
				t.Fatalf("the Retry row says %q, want it to name the line", row.label)
			}
		}
	}
	if retryAt < 0 {
		t.Fatalf("the chat sheet has no way to post the unsent line again: %+v", jlandUI.rows)
	}
	jlandSheetActivate(nil, retryAt)

	// It is queued again, and one pass posts it — once.
	if msg, ok := chatFindMessage(chatTabCommunity, line.ChatID); !ok || !msg.Pending || msg.Error != "" {
		t.Fatalf("after Retry the line is %+v, want it queued again with no error", msg)
	}
	syncStepWithin(t, 5*time.Second)
	if n := len(mock.requests()); n != 2 {
		t.Fatalf("the channel got %d requests, want the refusal and the retry: %v", n, mock.requests())
	}
	if _, ok := chatFindMessage(chatTabCommunity, testDiscordSnowflake); !ok {
		t.Fatalf("the retried line was not confirmed as sent; tab: %+v", chatTabMessages(chatTabCommunity))
	}
	jlandNet.rebuildFeedNow()
	if got, ok := feedLine(text); !ok || got.State != "" {
		t.Fatalf("the feed says %q after the retry landed, want it settled", got.State)
	}
	if n := feedCount(text); n != 1 {
		t.Fatalf("the retried line is in the feed %d times, want once", n)
	}
	// Nothing is left to retry.
	for _, row := range jlandChatRows() {
		if row.action == jlandActRetry {
			t.Fatal("Retry is still offered after the line landed")
		}
	}
}

// ── A friend's line arrives from the host's chat log, sanitised ──────────

func TestJlandForeignPlayerMessageAndPresenceReachTheWorld(t *testing.T) {
	resetJlandChatForTest(t)
	startTestJlandSession(t)
	heard := listenForSfx(t)
	g := newJlandGame(9)

	// The first look at the session is the baseline, not arrivals.
	jlandNetTick(g)
	if len(*heard) != 0 {
		t.Fatalf("starting a session played %v, want silence", *heard)
	}

	boID, err := jlandNet.room.Join("Bo")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	// A message with a line break and far more than the session's limit: the
	// room is the one place that sanitizes it, and the feed must show exactly
	// what the room stored.
	long := strings.Repeat("dig towards the blue stone ", 20)
	if err := jlandNet.room.Say(boID, "meet at the big tree\n"+long); err != nil {
		t.Fatalf("say: %v", err)
	}
	jlandNet.lastList = time.Time{} // half a second passed: the roster is read
	jlandNetTick(g)

	// Somebody walked in: a ping from the game's own sound family, and a line
	// in the feed saying who.
	if len(*heard) != 1 || (*heard)[0] != bootSfxJoin {
		t.Fatalf("a friend joining played %v, want one join ping", *heard)
	}
	if _, ok := feedLine("Bo joined the world"); !ok {
		t.Fatalf("nothing in the feed says Bo joined; feed: %+v", jlandNet.feedLines())
	}

	var got jlandChatLine
	found := 0
	for _, line := range jlandNet.feedLines() {
		if line.Name == "Bo" {
			got = line
			found++
		}
	}
	if found != 1 {
		t.Fatalf("Bo's line is in the feed %d times, want once: %+v", found, jlandNet.feedLines())
	}
	if !strings.HasPrefix(got.Text, "meet at the big tree dig towards") {
		t.Fatalf("Bo's message came in as %q, want the line break folded to a space", got.Text)
	}
	if hasControlRune(got.Text) {
		t.Fatalf("Bo's message still carries a control character: %q", got.Text)
	}
	if n := utf8.RuneCountInString(got.Text); n > jlandNetChatLimit {
		t.Fatalf("Bo's message is %d characters, over the %d a drawn line may take", n, jlandNetChatLimit)
	}
	if strings.Contains(got.Text, "  ") {
		t.Fatalf("Bo's message kept a run of spaces: %q", got.Text)
	}

	// A later frame does not draw it again, and does not ping again.
	jlandNet.lastList = time.Time{}
	jlandNetTick(g)
	if len(*heard) != 1 {
		t.Fatalf("the join ping repeated with nobody joining: %v", *heard)
	}
	if n := feedCount(got.Text); n != 1 {
		t.Fatalf("Bo's line is in the feed %d times after another frame, want once", n)
	}

	// Leaving is a quiet line: the feed says so, and nothing plays.
	jlandNet.room.Leave(boID)
	jlandNet.lastList = time.Time{}
	jlandNetTick(g)
	if len(*heard) != 1 {
		t.Fatalf("a friend leaving played %v, want no sound", (*heard)[1:])
	}
	if _, ok := feedLine("Bo left the world"); !ok {
		t.Fatalf("nothing in the feed says Bo left; feed: %+v", jlandNet.feedLines())
	}
}

// ── A long, multi-line channel message cannot break the HUD ──────────────

func TestJlandLongChannelMessageIsFoldedAndCutForTheFeed(t *testing.T) {
	resetJlandChatForTest(t)
	startTestJlandSession(t)

	content := "line one\nline two\tand more\n\n" + strings.Repeat("a very long sentence about caves ", 40)
	author := strings.Repeat("verylongname", 4)
	body, err := json.Marshal(map[string]interface{}{
		"id":          "1315000000000000888",
		"type":        0,
		"channel_id":  testDiscordChannel,
		"content":     content,
		"author":      map[string]interface{}{"id": "778800000000000999", "username": author, "bot": false},
		"attachments": []interface{}{},
		"embeds":      []interface{}{},
		"mentions":    []interface{}{},
		"timestamp":   "2026-12-04T06:00:00+00:00",
	})
	if err != nil {
		t.Fatal(err)
	}
	var msg discordgo.Message
	if err := json.Unmarshal(body, &msg); err != nil {
		t.Fatalf("the channel payload did not parse: %v", err)
	}
	entry, echo := chatEntryFromDiscord(&msg)
	if echo {
		t.Fatal("somebody else's channel message was taken for this device's own")
	}
	chatMergeCommunity([]ChatMessage{entry}, []bool{echo})

	jlandNet.discordAt = time.Time{}
	lines := jlandDiscordLines()
	if len(lines) != 1 {
		t.Fatalf("the channel gave %d lines, want 1: %+v", len(lines), lines)
	}
	got := lines[0]
	if got.Source != "discord" {
		t.Fatalf("the channel's line has source %q, want it marked", got.Source)
	}
	if hasControlRune(got.Text) {
		t.Fatalf("the channel's line still carries a control character: %q", got.Text)
	}
	if n := utf8.RuneCountInString(got.Text); n > jlandNetChatLimit {
		t.Fatalf("the channel's message is %d characters, over the %d a drawn line may take", n, jlandNetChatLimit)
	}
	if strings.Contains(got.Text, "  ") {
		t.Fatalf("the channel's message kept a run of spaces: %q", got.Text)
	}
	if !strings.HasPrefix(got.Text, "line one line two and more") {
		t.Fatalf("the channel's message came in as %q, want its breaks folded", got.Text)
	}
	if n := utf8.RuneCountInString(got.Name); n > jlandChatNameLimit {
		t.Fatalf("the channel's author name is %d characters, over the %d the feed allows", n, jlandChatNameLimit)
	}
	if hasControlRune(got.Name) {
		t.Fatalf("the channel's author name carries a control character: %q", got.Name)
	}

	// And the world's feed holds exactly that one, short line.
	jlandNet.rebuildFeedNow()
	seen := 0
	for _, line := range jlandNet.feedLines() {
		if line.Source == "discord" {
			seen++
			if line.Text != got.Text || line.Name != got.Name {
				t.Fatalf("the feed's channel line is %+v, want %+v", line, got)
			}
		}
	}
	if seen != 1 {
		t.Fatalf("the channel's line is in the feed %d times, want once", seen)
	}
}

// ── A joiner gets the host's chat through the poll answer ────────────────

func TestJlandJoinersFeedShowsTheHostsChat(t *testing.T) {
	resetJlandChatForTest(t)
	startTestJlandSession(t)
	// The same session, seen from the other side: a joined client applying the
	// host's answer.
	jlandNet.room = nil
	jlandNet.hosting = false
	jlandNet.client = &jlandClient{}
	g := newJlandGame(4)
	at := time.Now().UnixMilli()

	up := jlandNetUpdate{state: jlandNetState{
		Players: []jlandNetPlayer{{ID: "host-1", Name: "Ada", Host: true}},
		Chat: []jlandChatLine{
			{ID: 1, Name: "Ada", Text: "over here, behind the waterfall", At: at - 2000},
			{ID: 2, Name: "Bo", Text: "coming\nright down", At: at - 1000},
		},
	}}
	jlandNetApplyUpdate(g, up)
	if line, ok := feedLine("over here, behind the waterfall"); !ok || line.Name != "Ada" {
		t.Fatalf("the host's line is %+v, want Ada's words", line)
	}
	if line, ok := feedLine("coming right down"); !ok || line.Name != "Bo" {
		t.Fatalf("the other player's line came in as %+v, want its breaks folded", line)
	}
	if hasControlRune(feedLineText("coming right down")) {
		t.Fatal("the poll answer's line kept a line break on the way to the feed")
	}
}

// feedLineText is the text of the first feed line carrying s ("" if none).
func feedLineText(s string) string {
	if line, ok := feedLine(s); ok {
		return line.Text
	}
	return ""
}
