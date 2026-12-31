package main

// jland_discord_test.go — the in-game chat's trip to the community (Discord)
// channel and back, proved on the wire.
//
// The session's chat is the app's community tab: a line said in the world is
// queued there and posted by the sender loop (chatsync.go), and what the
// channel says is merged back and shown in the world. These tests drive that
// whole path against a stand-in for the channel's REST endpoint, so the exact
// request Discord is sent, the answer it gives, and what the world does with
// each answer are all checked rather than assumed.
//
// TestJlandDiscordLiveChannel does the same against the real shipped channel
// when JUKAHUB_LIVE_DISCORD=1 is set: it posts one clearly marked message,
// reads it back through the same parser, and tries to take it down again.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

// testDiscordChannel is a snowflake to stand in for the channel's id (the id
// the shipped config carries is used only by the live test).
const testDiscordChannel = "975787212954275916"

// testDiscordSnowflake is the id the mock says it made of a message.
const testDiscordSnowflake = "1315000000000000001"

// discordRequest is one request the stand-in channel received.
type discordRequest struct {
	Method string
	Path   string
	Header http.Header
	Body   []byte
}

func (r discordRequest) String() string {
	return r.Method + " " + r.Path + " " + string(r.Body)
}

// mockDiscord is a stand-in for https://discord.com/api/v10: it records what
// it is sent and answers with whatever the test asked for.
type mockDiscord struct {
	srv *httptest.Server

	mu       sync.Mutex
	reqs     []discordRequest
	inFlight int
	answer   func(w http.ResponseWriter, r *http.Request, body []byte)
}

// newMockDiscord starts a stand-in channel. A nil answer means "take the
// message" (201 with an id).
func newMockDiscord(t *testing.T, answer func(w http.ResponseWriter, r *http.Request, body []byte)) *mockDiscord {
	t.Helper()
	m := &mockDiscord{answer: answer}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		m.mu.Lock()
		m.reqs = append(m.reqs, discordRequest{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(), Body: body})
		m.inFlight++
		answer := m.answer
		m.mu.Unlock()
		defer func() {
			m.mu.Lock()
			m.inFlight--
			m.mu.Unlock()
		}()
		if answer != nil {
			answer(w, r, body)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"id":"%s","channel_id":"%s","content":%q}`, testDiscordSnowflake, testDiscordChannel, string(body))
	}))
	t.Cleanup(m.srv.Close)
	return m
}

// pointAt makes the app's Discord REST calls go to the stand-in.
func (m *mockDiscord) pointAt(t *testing.T) {
	t.Helper()
	old := discordAPIBase
	discordAPIBase = m.srv.URL
	t.Cleanup(func() { discordAPIBase = old })
}

func (m *mockDiscord) requests() []discordRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]discordRequest(nil), m.reqs...)
}

func (m *mockDiscord) busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.inFlight > 0
}

// resetJlandChatForTest puts the chat and the session back to a clean state for
// one test and restores what it found afterwards: the tests run in one process,
// and the community tab is a global.
func resetJlandChatForTest(t *testing.T) {
	t.Helper()
	chatMutex.Lock()
	oldCommunity := chatMessages
	chatMessages = nil
	chatMutex.Unlock()
	chatDirty.Store(false)

	oldReady := chatDiscordReady
	oldGateway := chatGatewayUp.Load()
	chatDiscordReady = func() bool { return true }
	chatGatewayUp.Store(true)
	chatDiscordWanted.Store(true)
	chatSendRetryAt = time.Time{}
	chatDiscordRetryAt = time.Time{}
	chatPostBusyForget()
	chatPublishSession(nil, "")
	oldJland := jlandNet
	jlandNet = jlandNetSession{}
	// The remembered and failed invites outlive a session; a test that does not
	// want them starts without one.
	oldJoined, oldFailedInvite := jlandJoinedInvite, jlandFailedInvite
	jlandJoinedInvite, jlandFailedInvite = "", ""
	resetTestDiscordSwitch()
	oldTimeout := chatTextPostTimeout

	t.Cleanup(func() {
		chatMutex.Lock()
		chatMessages = oldCommunity
		chatMutex.Unlock()
		chatDiscordReady = oldReady
		chatGatewayUp.Store(oldGateway)
		chatSendRetryAt = time.Time{}
		chatPostBusyForget()
		chatPublishSession(nil, "")
		jlandNet = oldJland
		jlandJoinedInvite, jlandFailedInvite = oldJoined, oldFailedInvite
		resetTestDiscordSwitch()
		chatTextPostTimeout = oldTimeout
	})
}

// publishTestDiscordSession makes the post path believe the community channel
// is open, as the connect does, with a token the stand-in accepts.
func publishTestDiscordSession(t *testing.T) {
	t.Helper()
	chatPublishSession(&discordgo.Session{Token: "Bot test-token", UserAgent: "JukaHub test"}, testDiscordChannel)
}

// testChatClock is the session's clock in these tests. It moves only when a
// test moves it, so two lines said one after the other are not refused as too
// fast (the session allows one message every 0.6 s).
var testChatClock time.Time

// advanceTestChatClock moves the session's clock on.
func advanceTestChatClock(d time.Duration) { testChatClock = testChatClock.Add(d) }

// startTestJlandSession puts this device in a session, the way hosting does.
func startTestJlandSession(t *testing.T) {
	t.Helper()
	room, hostID := newJlandRoom("Test world", "Ada")
	testChatClock = time.Now()
	room.now = func() time.Time { return testChatClock }
	jlandNet.room = room
	jlandNet.hosting = true
	jlandNet.hostID, jlandNet.memberID = hostID, hostID
	jlandNet.name = "Ada"
	jlandNetSetDiscord(true)
	jlandNet.chat, jlandNet.feed, jlandNet.pending = nil, nil, nil
	jlandNet.chatSeen = 0
}

// syncStepWithin runs one pass of the sender loop and fails if it does not
// return: a post that hangs would stall every message behind it.
func syncStepWithin(t *testing.T, limit time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		chatSyncStep(time.Now())
	}()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("the sender loop did not return within %s: a post is hanging", limit)
	}
}

// feedLine finds a line in the world's feed.
func feedLine(text string) (jlandChatLine, bool) {
	for _, line := range jlandNet.feedLines() {
		if line.Text == text {
			return line, true
		}
	}
	return jlandChatLine{}, false
}

// ── A line said in the world goes out as Discord's own request ────────────

func TestJlandSayPostsToDiscordChannel(t *testing.T) {
	resetJlandChatForTest(t)
	mock := newMockDiscord(t, nil)
	mock.pointAt(t)
	publishTestDiscordSession(t)
	startTestJlandSession(t)

	sender := jlandChatSender()
	const text = "hello from the sofa"
	if err := jlandNetSay(text); err != nil {
		t.Fatalf("say: %v", err)
	}

	// The world has the line at once, and says it is on its way.
	line, ok := feedLine(text)
	if !ok {
		t.Fatal("the world's feed has no line for what was said")
	}
	if line.State != "sending" {
		t.Fatalf("the feed says %q for a line that has not gone out yet, want \"sending\"", line.State)
	}

	syncStepWithin(t, 5*time.Second)

	reqs := mock.requests()
	if len(reqs) != 1 {
		t.Fatalf("the channel got %d requests, want 1: %v", len(reqs), reqs)
	}
	req := reqs[0]
	if req.Method != http.MethodPost {
		t.Errorf("method = %s, want POST", req.Method)
	}
	if want := "/channels/" + testDiscordChannel + "/messages"; req.Path != want {
		t.Errorf("path = %s, want %s", req.Path, want)
	}
	if got := req.Header.Get("Authorization"); got != "Bot test-token" {
		t.Errorf("Authorization = %q, want the session's Bot token", got)
	}
	if ct := req.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var body struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatalf("the body is not JSON: %v (%s)", err, req.Body)
	}
	if want := sender + ": " + text; body.Content != want {
		t.Fatalf("content = %q, want %q (the channel signs a line with whose it is)", body.Content, want)
	}

	// Discord took it: the copy in the community tab holds Discord's id and is
	// no longer waiting, so the world's feed stops saying "sending".
	if _, ok := chatFindMessage(chatTabCommunity, testDiscordSnowflake); !ok {
		t.Fatalf("the message was not updated with Discord's id; tab: %+v", chatTabMessages(chatTabCommunity))
	}
	jlandNet.rebuildFeedNow()
	if line, ok := feedLine(text); !ok || line.State != "" {
		t.Fatalf("the feed still says %q after Discord took the line", line.State)
	}
}

// ── The channel's replies reach the world ─────────────────────────────────

// discordPayload is a channel message as Discord's REST endpoint hands it over
// (the fields the app reads, from a real GET /channels/<id>/messages answer).
const discordPayload = `{
	"id":"1315000000000000777",
	"type":0,
	"channel_id":"975787212954275916",
	"content":"meet at the big tree",
	"author":{"id":"778800000000000123","username":"nightowl","global_name":"Night Owl","avatar":null,"bot":false},
	"attachments":[],
	"embeds":[],
	"mentions":[],
	"timestamp":"2026-12-04T05:31:00.500000+00:00",
	"edited_timestamp":null
}`

func TestJlandDiscordReplyShowsInWorld(t *testing.T) {
	resetJlandChatForTest(t)
	startTestJlandSession(t)

	var msg discordgo.Message
	if err := json.Unmarshal([]byte(discordPayload), &msg); err != nil {
		t.Fatalf("the payload did not parse: %v", err)
	}
	entry, echo := chatEntryFromDiscord(&msg)
	if echo {
		t.Fatal("somebody else's message was taken for this device's own echo")
	}
	// The author is the account's username, as the Chat screen shows it.
	if entry.Text != "meet at the big tree" || entry.Sender != "nightowl" {
		t.Fatalf("parsed as %q from %q, want the channel's words and author", entry.Text, entry.Sender)
	}
	chatMergeCommunity([]ChatMessage{entry}, []bool{echo})

	// Reading the channel is what the world's feed shows as a # line.
	lines := jlandDiscordLines()
	if len(lines) != 1 {
		t.Fatalf("the community channel gave %d lines to the world, want 1: %+v", len(lines), lines)
	}
	if lines[0].Source != "discord" || lines[0].Text != "meet at the big tree" {
		t.Fatalf("the line the world would show is %+v", lines[0])
	}

	// And it is in the feed, not duplicated, however often it is rebuilt.
	for i := 0; i < 3; i++ {
		jlandNet.rebuildFeedNow()
	}
	seen := 0
	for _, line := range jlandNet.feedLines() {
		if line.Source == "discord" && line.Text == "meet at the big tree" {
			seen++
		}
	}
	if seen != 1 {
		t.Fatalf("the channel's line appears %d times in the feed, want once", seen)
	}
	if line, ok := feedLine("meet at the big tree"); !ok || line.Name != "nightowl" {
		t.Fatalf("the feed's line is %+v, want nightowl's", line)
	}
}

// ── The switch really turns it off, and back on without repeats ───────────

func TestJlandDiscordOffSuppressesThenResumes(t *testing.T) {
	resetJlandChatForTest(t)
	mock := newMockDiscord(t, nil)
	mock.pointAt(t)
	publishTestDiscordSession(t)
	startTestJlandSession(t)

	var msg discordgo.Message
	if err := json.Unmarshal([]byte(discordPayload), &msg); err != nil {
		t.Fatal(err)
	}
	entry, _ := chatEntryFromDiscord(&msg)

	// Off: saying something posts nothing, and the channel is not read.
	jlandNet.bridgeDiscord = false
	if err := jlandNetSay("this stays in the session"); err != nil {
		t.Fatalf("say: %v", err)
	}
	syncStepWithin(t, 5*time.Second)
	if reqs := mock.requests(); len(reqs) != 0 {
		t.Fatalf("the channel was posted to with the switch off: %v", reqs)
	}
	if lines := jlandDiscordLines(); len(lines) != 0 {
		t.Fatalf("the channel was read with the switch off: %+v", lines)
	}
	chatMergeCommunity([]ChatMessage{entry}, []bool{false})
	jlandNet.rebuildFeedNow()
	if _, ok := feedLine("meet at the big tree"); ok {
		t.Fatal("a channel reply showed in the world with the switch off")
	}
	if line, ok := feedLine("this stays in the session"); !ok || line.ChatID != "" {
		t.Fatalf("the session line is %+v, want it kept without a channel copy", line)
	}

	// On again: the channel is read, the reply shows once, and a line said now
	// goes out.
	jlandNet.bridgeDiscord = true
	jlandNet.discordAt = time.Time{}
	for i := 0; i < 3; i++ {
		jlandNet.rebuildFeedNow()
	}
	seen := 0
	for _, line := range jlandNet.feedLines() {
		if line.Text == "meet at the big tree" {
			seen++
		}
	}
	if seen != 1 {
		t.Fatalf("the reply appears %d times after the switch went back on, want once", seen)
	}
	advanceTestChatClock(2 * time.Second)
	if err := jlandNetSay("back on the air"); err != nil {
		t.Fatalf("say: %v", err)
	}
	syncStepWithin(t, 5*time.Second)
	reqs := mock.requests()
	if len(reqs) != 1 {
		t.Fatalf("the channel got %d requests after the switch went on, want 1: %v", len(reqs), reqs)
	}
	if !strings.Contains(string(reqs[0].Body), "back on the air") {
		t.Fatalf("the request does not carry the line: %s", reqs[0].Body)
	}
}

// ── The switch holds a line instead of losing it ──────────────────────────

// setTestDiscordSwitch turns the world's Discord mirror on or off, through the
// same setter the chat sheet's row uses (so the sender loop sees it).
func setTestDiscordSwitch(on bool) {
	jlandNetSetDiscord(on)
}

// resetTestDiscordSwitch puts the switch back on and forgets the lines the
// world has queued for the channel, so one test cannot leave a hold behind for
// the next.
func resetTestDiscordSwitch() {
	jlandChatMirrorReset()
}

// TestJlandDiscordSwitchOffHoldsQueuedLine queues a line and turns the mirror
// off before the sender has posted it: nothing may reach the channel for as
// long as it is off, the line stays visibly queued rather than "not sent", and
// turning the switch back on delivers it exactly once, with what the channel
// said meanwhile caught up once.
func TestJlandDiscordSwitchOffHoldsQueuedLine(t *testing.T) {
	resetJlandChatForTest(t)
	mock := newMockDiscord(t, nil)
	mock.pointAt(t)
	publishTestDiscordSession(t)
	startTestJlandSession(t)

	const text = "held until the switch comes back"
	if err := jlandNetSay(text); err != nil {
		t.Fatalf("say: %v", err)
	}
	line, ok := feedLine(text)
	if !ok || line.ChatID == "" {
		t.Fatalf("the line is %+v, want it queued for the channel", line)
	}

	// Off while the line is still in the queue, before the sender has run.
	setTestDiscordSwitch(false)
	goroutines := runtime.NumGoroutine()
	for i := 0; i < 5; i++ {
		chatSendRetryAt = time.Time{}
		syncStepWithin(t, 5*time.Second)
		advanceTestChatClock(time.Second)
	}
	if reqs := mock.requests(); len(reqs) != 0 {
		t.Fatalf("the channel was posted to with the switch off: %v", reqs)
	}
	msg, ok := chatFindMessage(chatTabCommunity, line.ChatID)
	if !ok {
		t.Fatal("the line left the community queue while the switch was off")
	}
	if !msg.Pending || msg.Error != "" {
		t.Fatalf("the switch being off left the line %+v, want it still queued with no error", msg)
	}
	jlandNet.rebuildFeedNow()
	if line, ok := feedLine(text); !ok || line.State != "sending" {
		t.Fatalf("the feed shows %+v (found %v), want the line still queued, not \"not sent\"", line, ok)
	}

	// What the channel says meanwhile is not read while the switch is off.
	var reply discordgo.Message
	if err := json.Unmarshal([]byte(discordPayload), &reply); err != nil {
		t.Fatal(err)
	}
	entry, _ := chatEntryFromDiscord(&reply)
	chatMergeCommunity([]ChatMessage{entry}, []bool{false})
	jlandNet.discordAt = time.Time{}
	jlandNet.rebuildFeedNow()
	if _, ok := feedLine("meet at the big tree"); ok {
		t.Fatal("a channel reply showed in the world with the switch off")
	}

	// On again: the held line goes out exactly once.
	setTestDiscordSwitch(true)
	jlandNet.discordAt = time.Time{}
	chatSendRetryAt = time.Time{}
	syncStepWithin(t, 5*time.Second)
	reqs := mock.requests()
	if len(reqs) != 1 {
		t.Fatalf("the channel got %d requests after the switch went on, want 1: %v", len(reqs), reqs)
	}
	if !strings.Contains(string(reqs[0].Body), text) {
		t.Fatalf("the one request does not carry the held line: %s", reqs[0].Body)
	}
	// No later pass sends it again.
	for i := 0; i < 4; i++ {
		chatSendRetryAt = time.Time{}
		syncStepWithin(t, 5*time.Second)
	}
	if n := len(mock.requests()); n != 1 {
		t.Fatalf("the held line was posted %d times, want once", n)
	}
	if _, ok := chatFindMessage(chatTabCommunity, testDiscordSnowflake); !ok {
		t.Fatalf("the delivered line does not hold Discord's id; tab: %+v", chatTabMessages(chatTabCommunity))
	}

	// The feed settles to sent, the reply is caught up, and neither repeats.
	for i := 0; i < 3; i++ {
		jlandNet.rebuildFeedNow()
	}
	if line, ok := feedLine(text); !ok || line.State != "" {
		t.Fatalf("the feed says %q (found %v) after the line landed, want it settled", line.State, ok)
	}
	seenLine, seenReply := 0, 0
	for _, l := range jlandNet.feedLines() {
		switch l.Text {
		case text:
			seenLine++
		case "meet at the big tree":
			seenReply++
		}
	}
	if seenLine != 1 || seenReply != 1 {
		t.Fatalf("the feed holds the line %d times and the reply %d times, want once each", seenLine, seenReply)
	}
	if after := runtime.NumGoroutine(); after > goroutines+8 {
		t.Fatalf("goroutines grew from %d to %d while the line was held", goroutines, after)
	}
}

// TestJlandDiscordSwitchOffHoldsLineMidBackoff turns the mirror off while a
// line is waiting out a 429's backoff: the retry may not reach the channel, the
// line stays queued, and switching back on delivers it once.
func TestJlandDiscordSwitchOffHoldsLineMidBackoff(t *testing.T) {
	resetJlandChatForTest(t)
	var calls int32
	mock := newMockDiscord(t, func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if atomic.AddInt32(&calls, 1) == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"message":"You are being rate limited.","retry_after":1.0,"global":false,"code":0}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"id":"%s"}`, testDiscordSnowflake)
	})
	mock.pointAt(t)
	publishTestDiscordSession(t)
	startTestJlandSession(t)

	const text = "queued behind a busy channel"
	if err := jlandNetSay(text); err != nil {
		t.Fatalf("say: %v", err)
	}
	line, _ := feedLine(text)
	syncStepWithin(t, 5*time.Second)
	if n := len(mock.requests()); n != 1 {
		t.Fatalf("the channel got %d requests, want the first attempt", n)
	}
	msg, ok := chatFindMessage(chatTabCommunity, line.ChatID)
	if !ok || !msg.Pending || msg.Error != "" {
		t.Fatalf("a busy answer left the line %+v, want it waiting for its retry", msg)
	}

	// Off while the line waits out the 429's own backoff.
	setTestDiscordSwitch(false)
	for i := 0; i < 5; i++ {
		chatSendRetryAt = time.Time{}
		syncStepWithin(t, 5*time.Second)
		advanceTestChatClock(time.Second)
	}
	if n := len(mock.requests()); n != 1 {
		t.Fatalf("the retry reached the channel with the switch off: %d requests, want the first only: %v", n, mock.requests())
	}
	msg, _ = chatFindMessage(chatTabCommunity, line.ChatID)
	if !msg.Pending || msg.Error != "" {
		t.Fatalf("the switch being off left the waiting line %+v, want it queued, not \"not sent\"", msg)
	}
	jlandNet.rebuildFeedNow()
	if line, ok := feedLine(text); !ok || line.State != "sending" {
		t.Fatalf("the feed says %q (found %v), want the line still queued", line.State, ok)
	}

	// On again: the held retry goes out once and the line lands.
	setTestDiscordSwitch(true)
	chatSendRetryAt = time.Time{}
	syncStepWithin(t, 5*time.Second)
	if n := len(mock.requests()); n != 2 {
		t.Fatalf("the channel got %d requests, want the busy attempt and one delivery: %v", n, mock.requests())
	}
	chatSendRetryAt = time.Time{}
	syncStepWithin(t, 5*time.Second)
	if n := len(mock.requests()); n != 2 {
		t.Fatalf("the line was posted again after it landed: %d requests", n)
	}
	if msg, ok := chatFindMessage(chatTabCommunity, testDiscordSnowflake); !ok || msg.Pending || msg.Error != "" {
		t.Fatalf("the line did not settle as sent: %+v", msg)
	}
	jlandNet.rebuildFeedNow()
	if line, ok := feedLine(text); !ok || line.State != "" {
		t.Fatalf("the feed says %q after the retry landed, want it settled", line.State)
	}
}

// TestJlandDiscordSwitchOffDuringInFlightPost flips the mirror while a post is
// already on the wire: that one may finish (here it fails), but no follow-up
// attempt may be made while the switch is off.
func TestJlandDiscordSwitchOffDuringInFlightPost(t *testing.T) {
	resetJlandChatForTest(t)
	inFlight := make(chan struct{})
	release := make(chan struct{})
	var calls int32
	mock := newMockDiscord(t, func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if atomic.AddInt32(&calls, 1) == 1 {
			close(inFlight)
			<-release
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, `{"message":"Internal Server Error","code":0}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"id":"%s"}`, testDiscordSnowflake)
	})
	mock.pointAt(t)
	publishTestDiscordSession(t)
	startTestJlandSession(t)

	const text = "on the wire when the switch went off"
	if err := jlandNetSay(text); err != nil {
		t.Fatalf("say: %v", err)
	}
	line, _ := feedLine(text)

	done := make(chan struct{})
	go func() {
		defer close(done)
		chatSyncStep(time.Now())
	}()
	select {
	case <-inFlight:
	case <-time.After(5 * time.Second):
		t.Fatal("the post never reached the channel")
	}
	setTestDiscordSwitch(false)
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the sender loop did not return after the in-flight post")
	}
	if n := len(mock.requests()); n != 1 {
		t.Fatalf("the channel got %d requests, want only the one that was in flight: %v", n, mock.requests())
	}
	msg, ok := chatFindMessage(chatTabCommunity, line.ChatID)
	if !ok || !msg.Pending || msg.Error != "" {
		t.Fatalf("the failed in-flight post left the line %+v, want it held as queued", msg)
	}
	for i := 0; i < 5; i++ {
		chatSendRetryAt = time.Time{}
		syncStepWithin(t, 5*time.Second)
	}
	if n := len(mock.requests()); n != 1 {
		t.Fatalf("the in-flight line was retried with the switch off: %d requests", n)
	}
	setTestDiscordSwitch(true)
	chatSendRetryAt = time.Time{}
	syncStepWithin(t, 5*time.Second)
	if n := len(mock.requests()); n != 2 {
		t.Fatalf("the channel got %d requests, want the in-flight one and one delivery: %v", n, mock.requests())
	}
	chatSendRetryAt = time.Time{}
	syncStepWithin(t, 5*time.Second)
	if n := len(mock.requests()); n != 2 {
		t.Fatalf("the line was posted again after it landed: %d requests", n)
	}
}

// ── Discord busy, refusing, unreachable or silent ─────────────────────────

func TestJlandSaySurvivesDiscordTrouble(t *testing.T) {
	cases := []struct {
		name string
		// answer is what the stand-in channel does with the post.
		answer func(w http.ResponseWriter, r *http.Request, body []byte)
		// wantRetry: the message must stay queued for another try.
		wantRetry bool
		// wantGaveUp: after the retry limit the message must say it was not
		// sent (and never go out again).
		wantGaveUp bool
		wantError  string
	}{
		{
			name: "rate limited",
			answer: func(w http.ResponseWriter, r *http.Request, _ []byte) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				fmt.Fprint(w, `{"message":"You are being rate limited.","retry_after":1.0,"global":false,"code":0}`)
			},
			wantRetry:  true,
			wantGaveUp: true,
			wantError:  "busy",
		},
		{
			name: "server error",
			answer: func(w http.ResponseWriter, r *http.Request, _ []byte) {
				w.WriteHeader(http.StatusInternalServerError)
				fmt.Fprint(w, `{"message":"Internal Server Error","code":0}`)
			},
			wantRetry:  true,
			wantGaveUp: true,
			wantError:  "busy",
		},
		{
			name: "refused",
			answer: func(w http.ResponseWriter, r *http.Request, _ []byte) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"message":"Missing Permissions","code":50013}`)
			},
			wantError: "won't let this device post",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetJlandChatForTest(t)
			mock := newMockDiscord(t, tc.answer)
			mock.pointAt(t)
			publishTestDiscordSession(t)
			startTestJlandSession(t)

			const text = "does anybody hear me"
			if err := jlandNetSay(text); err != nil {
				t.Fatalf("say: %v", err)
			}
			// Said at once, whatever Discord is doing.
			line, ok := feedLine(text)
			if !ok || line.State != "sending" {
				t.Fatalf("the local line is %+v, want it shown immediately", line)
			}
			if line.ChatID == "" {
				t.Fatal("the line has no copy in the community tab to be sent")
			}

			attempts := 1
			syncStepWithin(t, 5*time.Second)
			if len(mock.requests()) != 1 {
				t.Fatalf("the channel got %d requests, want 1", len(mock.requests()))
			}
			msg, _ := chatFindMessage(chatTabCommunity, line.ChatID)
			if tc.wantRetry {
				if !msg.Pending || msg.Error != "" {
					t.Fatalf("a busy answer left the message %+v, want it queued (pending, no error)", msg)
				}
				if !time.Now().Before(chatSendRetryAt) {
					t.Fatal("a busy answer did not schedule another try")
				}
				// Time passes; the queue tries again, a limited number of times.
				for msg.Pending && msg.Error == "" && attempts <= chatPostBusyLimit+1 {
					chatSendRetryAt = time.Time{}
					syncStepWithin(t, 5*time.Second)
					attempts++
					msg, _ = chatFindMessage(chatTabCommunity, line.ChatID)
				}
				if msg.Pending {
					t.Fatalf("the message is still queued after %d tries", attempts)
				}
			}
			if tc.wantGaveUp {
				if len(mock.requests()) != chatPostBusyLimit+1 {
					t.Fatalf("the channel got %d requests, want %d and then no more", len(mock.requests()), chatPostBusyLimit+1)
				}
			}
			if !strings.Contains(strings.ToLower(msg.Error), tc.wantError) {
				t.Fatalf("the message says %q, want it to mention %q", msg.Error, tc.wantError)
			}
			// The world's feed says the line was not sent, and later passes do
			// not post it again.
			jlandNet.rebuildFeedNow()
			if line, ok := feedLine(text); !ok || line.State != "not sent" {
				t.Fatalf("the feed says %q, want \"not sent\"", line.State)
			}
			before := len(mock.requests())
			chatSendRetryAt = time.Time{}
			syncStepWithin(t, 5*time.Second)
			if got := len(mock.requests()); got != before {
				t.Fatalf("a message that was refused went out again: %d → %d requests", before, got)
			}
		})
	}
}

// TestJlandSayWhileDiscordHangsIsNeverBlocked posts into a channel that never
// answers: saying the line must return at once, the post must time out (not
// hang), the line must wait rather than be lost, and nothing may pile up.
func TestJlandSayWhileDiscordHangsIsNeverBlocked(t *testing.T) {
	resetJlandChatForTest(t)
	release := make(chan struct{})
	mock := newMockDiscord(t, func(w http.ResponseWriter, r *http.Request, _ []byte) {
		<-release
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, `{"id":"%s"}`, testDiscordSnowflake)
	})
	mock.pointAt(t)
	publishTestDiscordSession(t)
	startTestJlandSession(t)
	chatTextPostTimeout = 150 * time.Millisecond

	const text = "the channel is asleep"
	started := time.Now()
	if err := jlandNetSay(text); err != nil {
		t.Fatalf("say: %v", err)
	}
	if took := time.Since(started); took > 50*time.Millisecond {
		t.Fatalf("saying a line took %s: it waited on the network", took)
	}
	if line, ok := feedLine(text); !ok || line.State != "sending" {
		t.Fatalf("the local line is %+v, want it shown immediately", line)
	}

	// The post gives up on its own deadline and the line stays queued.
	goroutines := runtime.NumGoroutine()
	syncStepWithin(t, 5*time.Second)
	line, _ := feedLine(text)
	msg, ok := chatFindMessage(chatTabCommunity, line.ChatID)
	if !ok || !msg.Pending || msg.Error != "" {
		t.Fatalf("a post that timed out left the message %+v, want it queued", msg)
	}
	if !time.Now().Before(chatSendRetryAt) {
		t.Fatal("a post that timed out did not schedule another try")
	}

	// More passes do not stack requests up behind it.
	for i := 0; i < 3; i++ {
		chatSendRetryAt = time.Time{}
		syncStepWithin(t, 5*time.Second)
	}
	if n := len(mock.requests()); n > chatPostBusyLimit+1 {
		t.Fatalf("%d posts piled up against a silent channel, want at most %d", n, chatPostBusyLimit+1)
	}
	close(release)
	// Nothing is left in flight, and no goroutine is left waiting on it.
	deadline := time.Now().Add(3 * time.Second)
	for mock.busy() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if mock.busy() {
		t.Fatal("a request is still in flight after the post timed out")
	}
	settled := runtime.NumGoroutine()
	if settled > goroutines+8 {
		t.Fatalf("goroutines grew from %d to %d across a hanging post", goroutines, settled)
	}
}

// TestJlandSayWhileDiscordUnreachable keeps the line waiting instead of losing
// it: with no channel to reach, a line waits for the connection, it is not
// marked unsent.
func TestJlandSayWhileDiscordUnreachable(t *testing.T) {
	resetJlandChatForTest(t)
	mock := newMockDiscord(t, nil)
	mock.pointAt(t)
	// The session is published, then the stand-in goes away: every post is a
	// refused connection, as on a device whose Wi-Fi dropped.
	publishTestDiscordSession(t)
	mock.srv.Close()
	startTestJlandSession(t)

	const text = "anyone there"
	if err := jlandNetSay(text); err != nil {
		t.Fatalf("say: %v", err)
	}
	syncStepWithin(t, 10*time.Second)
	line, _ := feedLine(text)
	msg, ok := chatFindMessage(chatTabCommunity, line.ChatID)
	if !ok {
		t.Fatal("the message left the community queue")
	}
	if !msg.Pending || msg.Error != "" {
		t.Fatalf("an unreachable channel left the message %+v, want it waiting quietly", msg)
	}
	if !time.Now().Before(chatSendRetryAt) {
		t.Fatal("an unreachable channel did not schedule another try")
	}
	jlandNet.rebuildFeedNow()
	if line, ok := feedLine(text); !ok || line.State != "sending" {
		t.Fatalf("the feed says %q, want the line still on its way", line.State)
	}
}

// ── The real channel ──────────────────────────────────────────────────────

// TestJlandDiscordLiveChannel posts one clearly marked line to the shipped
// community channel through the in-game path, reads it back with the parser the
// world uses, and takes it down again. It runs only when asked:
//
//	JUKAHUB_LIVE_DISCORD=1 go test -run TestJlandDiscordLiveChannel ./player
func TestJlandDiscordLiveChannel(t *testing.T) {
	if os.Getenv("JUKAHUB_LIVE_DISCORD") == "" {
		t.Skip("set JUKAHUB_LIVE_DISCORD=1 to post to the shipped community channel")
	}
	token := discordShippedCommunityToken()
	if token == "" {
		t.Fatalf("the shipped community channel has no token this build can decrypt: set channel_profile.token in trimui/jukaconfig.device.json to a bot token for channel %s (ENC:… as -set-secret writes it)", defaultDiscordChannel)
	}
	auth := discordAuthCandidates(token, "bot")
	if len(auth) == 0 {
		t.Fatal("the shipped token is not a bot token")
	}
	client := &http.Client{Timeout: 15 * time.Second}

	// The credentials work at all, and say which account they are.
	who, err := liveDiscordGET(client, auth[0], discordAPIBase+"/users/@me")
	if err != nil || who == nil || who.StatusCode != http.StatusOK {
		t.Fatalf("the shipped token was refused by Discord: status %v err %v body %s", statusOf(who), err, bodyOf(who))
	}
	var me struct {
		ID       string `json:"id"`
		Username string `json:"username"`
	}
	if err := json.NewDecoder(who.Body).Decode(&me); err != nil || me.ID == "" {
		t.Fatalf("the token's account could not be read: %v", err)
	}
	who.Body.Close()

	const marker = "JukaLand multiplayer check"
	// Take down anything an earlier run left behind, so the channel does not
	// collect test lines.
	liveDiscordSweep(t, client, auth[0], me.ID, marker)

	resetJlandChatForTest(t)
	chatPublishSession(&discordgo.Session{Token: auth[0], UserAgent: "JukaHub jland test"}, defaultDiscordChannel)
	startTestJlandSession(t)

	stamp := time.Now().UTC().Format(time.RFC3339)
	text := marker + " " + stamp
	if err := jlandNetSay(text); err != nil {
		t.Fatalf("say: %v", err)
	}
	localID := ""
	if line, ok := feedLine(text); ok {
		localID = line.ChatID
	}
	if localID == "" {
		t.Fatal("the line was not queued for the channel")
	}
	syncStepWithin(t, 20*time.Second)

	// The tab's copy is Discord's now: the local id was replaced by the
	// message's real one, so the copy is found by its words.
	msg, ok := chatFindMessage(chatTabCommunity, localID)
	if !ok {
		for _, candidate := range chatTabMessages(chatTabCommunity) {
			if candidate.Text == text {
				msg, ok = candidate, true
			}
		}
	}
	if !ok {
		t.Fatal("the line is not in the community tab")
	}
	if msg.Pending || msg.Error != "" {
		t.Fatalf("the live post did not land: pending=%v error=%q", msg.Pending, msg.Error)
	}
	sentID := msg.ID
	if !isDiscordSnowflake(sentID) {
		t.Fatalf("the live post holds id %q, want Discord's own", sentID)
	}
	// The feed's state is read off the tab when the feed is rebuilt (the game
	// does that once a second), so rebuild it the way a frame would.
	jlandNet.rebuildFeedNow()
	if line, ok := feedLine(text); !ok || line.State != "" {
		t.Fatalf("the world's feed says %q after the live post landed", line.State)
	}

	// Read it back the way the world reads the channel.
	page := liveDiscordPage(t, client, auth[0], 10)
	found := false
	for i := range page {
		if page[i].ID != sentID {
			continue
		}
		entry, _ := chatEntryFromDiscord(&page[i])
		if !strings.Contains(entry.Text, text) {
			t.Fatalf("the message came back as %q, want it to carry %q", entry.Text, text)
		}
		found = true
	}
	if !found {
		t.Fatalf("the message the post made (%s) is not in the channel's last ten", sentID)
	}
	t.Logf("the live channel took %q as %s from account %s", text, sentID, me.Username)

	liveDiscordDelete(t, client, auth[0], sentID)
}

// liveDiscordPage reads the channel's newest messages.
func liveDiscordPage(t *testing.T, client *http.Client, auth string, limit int) []discordgo.Message {
	t.Helper()
	resp, err := liveDiscordGET(client, auth, fmt.Sprintf("%s/channels/%s/messages?limit=%d", discordAPIBase, defaultDiscordChannel, limit))
	if err != nil || resp == nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("reading the channel failed: %v %s", err, bodyOf(resp))
	}
	defer resp.Body.Close()
	var page []discordgo.Message
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		t.Fatalf("the channel's answer is not a list of messages: %v", err)
	}
	return page
}

// liveDiscordSweep takes down test lines an earlier run left in the channel.
func liveDiscordSweep(t *testing.T, client *http.Client, auth, botID, marker string) {
	t.Helper()
	for _, m := range liveDiscordPage(t, client, auth, 50) {
		if m.Author != nil && m.Author.ID == botID && strings.Contains(m.Content, marker) {
			liveDiscordDelete(t, client, auth, m.ID)
		}
	}
}

// liveDiscordDelete takes one message back off the channel.
func liveDiscordDelete(t *testing.T, client *http.Client, auth, id string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodDelete, discordAPIBase+"/channels/"+defaultDiscordChannel+"/messages/"+id, nil)
	if err != nil {
		t.Logf("the test message %s stays in the channel: %v", id, err)
		return
	}
	req.Header.Set("Authorization", auth)
	resp, err := client.Do(req)
	if err != nil {
		t.Logf("the test message %s stays in the channel: %v", id, err)
		return
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Logf("the test message %s stays in the channel: take-down answered %d", id, resp.StatusCode)
	}
}

// liveDiscordGET is one GET against the real API.
func liveDiscordGET(client *http.Client, auth, url string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", auth)
	return client.Do(req)
}

func statusOf(resp *http.Response) interface{} {
	if resp == nil {
		return "no answer"
	}
	return resp.StatusCode
}

func bodyOf(resp *http.Response) string {
	if resp == nil {
		return ""
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	return strings.TrimSpace(string(data))
}
