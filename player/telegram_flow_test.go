package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
)

// fakeTelegramGateway stands in for the real gotd client so the sign-in and
// join flows can be tested without a Telegram account.
type fakeTelegramGateway struct {
	mu sync.Mutex

	sentCode     tg.AuthSentCodeClass
	sendCodeErr  error
	signInResult *tg.AuthAuthorization
	signInErr    error
	passwordRes  *tg.AuthAuthorization
	passwordErr  error
	self         *tg.User
	dialogs      tg.MessagesDialogsClass
	history      tg.MessagesMessagesClass
	resolve      *tg.ContactsResolvedPeer
	resolveErr   error
	joinErr      error
	importResult tg.MessagesChatInviteJoinResultClass
	importErr    error
	sentMessages []*tg.MessagesSendMessageRequest
	calls        []string
	signInPhone  string
	signInCode   string
	signInHash   string
	signInPass   string
}

func (f *fakeTelegramGateway) AuthStatus(context.Context) (*auth.Status, error) {
	return &auth.Status{Authorized: true}, nil
}

func (f *fakeTelegramGateway) SendCode(_ context.Context, phone string, _ auth.SendCodeOptions) (tg.AuthSentCodeClass, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "sendCode:"+phone)
	return f.sentCode, f.sendCodeErr
}

func (f *fakeTelegramGateway) SignIn(_ context.Context, phone, code, codeHash string) (*tg.AuthAuthorization, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "signIn")
	f.signInPhone, f.signInCode, f.signInHash = phone, code, codeHash
	return f.signInResult, f.signInErr
}

func (f *fakeTelegramGateway) Password(_ context.Context, password string) (*tg.AuthAuthorization, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "password")
	f.signInPass = password
	return f.passwordRes, f.passwordErr
}

func (f *fakeTelegramGateway) LogOut(context.Context) error { return nil }

func (f *fakeTelegramGateway) Self(context.Context) (*tg.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.self, nil
}

func (f *fakeTelegramGateway) MessagesGetDialogs(context.Context, *tg.MessagesGetDialogsRequest) (tg.MessagesDialogsClass, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "getDialogs")
	if f.dialogs == nil {
		return &tg.MessagesDialogsSlice{}, nil
	}
	return f.dialogs, nil
}

func (f *fakeTelegramGateway) MessagesGetHistory(context.Context, *tg.MessagesGetHistoryRequest) (tg.MessagesMessagesClass, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "getHistory")
	if f.history == nil {
		return &tg.MessagesMessages{}, nil
	}
	return f.history, nil
}

func (f *fakeTelegramGateway) MessagesSendMessage(_ context.Context, req *tg.MessagesSendMessageRequest) (tg.UpdatesClass, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "sendMessage")
	f.sentMessages = append(f.sentMessages, req)
	return &tg.Updates{}, nil
}

func (f *fakeTelegramGateway) ContactsResolveUsername(context.Context, *tg.ContactsResolveUsernameRequest) (*tg.ContactsResolvedPeer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "resolve")
	return f.resolve, f.resolveErr
}

func (f *fakeTelegramGateway) ChannelsJoinChannel(context.Context, *tg.ChannelsJoinChannelRequest) (tg.MessagesChatInviteJoinResultClass, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "joinChannel")
	return &tg.MessagesChatInviteJoinResultOk{}, f.joinErr
}

func (f *fakeTelegramGateway) MessagesImportChatInvite(_ context.Context, hash string) (tg.MessagesChatInviteJoinResultClass, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "importInvite:"+hash)
	if f.importResult == nil {
		return &tg.MessagesChatInviteJoinResultOk{}, f.importErr
	}
	return f.importResult, f.importErr
}

func telegramTestConfig() *Config {
	return &Config{Variables: Variables{Custom: map[string]interface{}{
		telegramKeyAPIID:   "12345",
		telegramKeyAPIHash: "0123456789abcdef0123456789abcdef",
		telegramKeyPhone:   "+15551234567",
	}}}
}

func withFakeTelegram(t *testing.T, fake *fakeTelegramGateway) *Config {
	t.Helper()
	oldAcquire, oldUI := telegramAcquire, telegramUI
	t.Cleanup(func() {
		telegramAcquire, telegramUI = oldAcquire, oldUI
		tbxDrainUI()
	})
	tbxDrainUI()
	telegramUI = telegramUIState{stage: telegramStageLogin}
	telegramAcquire = func(context.Context, int, string) (telegramGateway, context.Context, error) {
		return fake, context.Background(), nil
	}
	return telegramTestConfig()
}

func waitTelegramUI(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		tbxDrainUI()
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	tbxDrainUI()
	t.Fatalf("timed out waiting for %s (stage=%q busy=%v notice=%q)", what, telegramUI.stage, telegramUI.busy, telegramUI.notice)
}

func TestTelegramLoginFlow(t *testing.T) {
	fake := &fakeTelegramGateway{
		sentCode:     &tg.AuthSentCode{Type: &tg.AuthSentCodeTypeApp{Length: 5}, PhoneCodeHash: "hash-1"},
		signInResult: &tg.AuthAuthorization{},
		self:         &tg.User{ID: 42, FirstName: "Ann", Username: "ann", AccessHash: 77},
		dialogs: &tg.MessagesDialogsSlice{
			Dialogs: []tg.DialogClass{&tg.Dialog{Peer: &tg.PeerUser{UserID: 42}, UnreadCount: 2}},
			Users:   []tg.UserClass{&tg.User{ID: 42, FirstName: "Ann", Username: "ann", AccessHash: 77}},
		},
	}
	cfg := withFakeTelegram(t, fake)

	telegramSendCodeAsync(cfg)
	waitTelegramUI(t, "code stage", func() bool {
		return telegramUI.stage == telegramStageCode && !telegramUI.busy
	})
	if telegramUI.codeHash != "hash-1" {
		t.Fatalf("codeHash = %q, want hash-1", telegramUI.codeHash)
	}
	if !strings.Contains(telegramUI.codeHint, "Telegram app") {
		t.Fatalf("codeHint = %q, want the app hint", telegramUI.codeHint)
	}

	telegramSubmitCodeAsync(cfg, "12345")
	waitTelegramUI(t, "ready stage", func() bool {
		return telegramUI.stage == telegramStageReady && !telegramUI.busy
	})
	if fake.signInPhone != "+15551234567" || fake.signInCode != "12345" || fake.signInHash != "hash-1" {
		t.Fatalf("SignIn got phone=%q code=%q hash=%q", fake.signInPhone, fake.signInCode, fake.signInHash)
	}
	if telegramUI.username != "ann" || telegramUI.title != "Ann" {
		t.Fatalf("ready account = %q / %q, want Ann / ann", telegramUI.title, telegramUI.username)
	}
	if len(telegramUI.chats) != 1 || telegramUI.chats[0].Title != "Ann" || telegramUI.chats[0].Unread != 2 {
		t.Fatalf("chats = %+v, want one chat with Ann and 2 unread", telegramUI.chats)
	}
}

func TestTelegramLoginNeedsPasswordAndRejectsBadCode(t *testing.T) {
	fake := &fakeTelegramGateway{
		sentCode:  &tg.AuthSentCode{Type: &tg.AuthSentCodeTypeSMS{Length: 5}, PhoneCodeHash: "hash-2"},
		signInErr: errors.New("rpc error: PHONE_CODE_INVALID"),
	}
	cfg := withFakeTelegram(t, fake)

	telegramSendCodeAsync(cfg)
	waitTelegramUI(t, "code stage", func() bool {
		return telegramUI.stage == telegramStageCode && !telegramUI.busy
	})
	telegramSubmitCodeAsync(cfg, "00000")
	waitTelegramUI(t, "bad code notice", func() bool {
		return telegramUI.stage == telegramStageCode && !telegramUI.busy && telegramUI.notice != ""
	})
	if !strings.Contains(strings.ToLower(telegramUI.notice), "not valid") {
		t.Fatalf("bad code notice = %q", telegramUI.notice)
	}

	// A correct code on an account with two-step verification moves on to the
	// password prompt, then Password finishes the sign-in.
	fake.signInErr = auth.ErrPasswordAuthNeeded
	fake.signInResult = nil
	fake.passwordRes = &tg.AuthAuthorization{}
	fake.self = &tg.User{ID: 7, FirstName: "Bob", Username: "bob"}
	fake.signInCode = ""
	telegramSubmitCodeAsync(cfg, "12345")
	waitTelegramUI(t, "password stage", func() bool {
		return telegramUI.stage == telegramStagePassword && !telegramUI.busy
	})
	telegramSubmitPasswordAsync(cfg, "secret")
	waitTelegramUI(t, "ready stage", func() bool {
		return telegramUI.stage == telegramStageReady && !telegramUI.busy
	})
	if fake.signInPass != "secret" || telegramUI.username != "bob" {
		t.Fatalf("password = %q, username = %q; want secret / bob", fake.signInPass, telegramUI.username)
	}
}

func TestTelegramJoinByUsernameAndInvite(t *testing.T) {
	channel := &tg.Channel{ID: 99, Title: "Some Channel", Username: "somechannel", AccessHash: 5, Megagroup: true}
	fake := &fakeTelegramGateway{
		resolve: &tg.ContactsResolvedPeer{Peer: &tg.PeerChannel{ChannelID: 99}, Chats: []tg.ChatClass{channel}},
		dialogs: &tg.MessagesDialogsSlice{
			Dialogs: []tg.DialogClass{&tg.Dialog{Peer: &tg.PeerChannel{ChannelID: 99}}},
			Chats:   []tg.ChatClass{channel},
		},
		history: &tg.MessagesMessages{
			Messages: []tg.MessageClass{
				&tg.Message{ID: 2, Message: "second", Date: 200, FromID: &tg.PeerUser{UserID: 42}},
				&tg.Message{ID: 1, Message: "first", Date: 100, FromID: &tg.PeerUser{UserID: 42}},
			},
			Users: []tg.UserClass{&tg.User{ID: 42, FirstName: "Ann"}},
		},
	}
	cfg := withFakeTelegram(t, fake)
	telegramUI.stage = telegramStageReady

	telegramJoinAsync(cfg, "https://t.me/somechannel")
	waitTelegramUI(t, "joined channel", func() bool {
		return telegramUI.stage == telegramStageReady && !telegramUI.busy && telegramUI.inChat && telegramUI.active.Key != ""
	})
	if telegramUI.active.Key != "channel:99" || !strings.Contains(telegramUI.notice, "Joined Some Channel") {
		t.Fatalf("joined active = %+v notice = %q", telegramUI.active, telegramUI.notice)
	}
	if len(telegramUI.messages) != 2 || telegramUI.messages[0].Text != "first" || telegramUI.messages[1].Text != "second" {
		t.Fatalf("history = %+v, want oldest first", telegramUI.messages)
	}
	if telegramUI.messages[0].Sender != "Ann" {
		t.Fatalf("sender = %q, want Ann", telegramUI.messages[0].Sender)
	}

	// Private invite link joins with messages.importChatInvite and opens the
	// chat carried in the returned updates.
	private := &tg.Channel{ID: 55, Title: "Private Group", AccessHash: 8, Megagroup: true}
	fake.mu.Lock()
	fake.resolve = nil
	fake.importResult = &tg.MessagesChatInviteJoinResultOk{Updates: &tg.Updates{Chats: []tg.ChatClass{private}}}
	fake.dialogs = &tg.MessagesDialogsSlice{
		Dialogs: []tg.DialogClass{&tg.Dialog{Peer: &tg.PeerChannel{ChannelID: 55}}},
		Chats:   []tg.ChatClass{private},
	}
	fake.history = &tg.MessagesMessages{}
	fake.mu.Unlock()
	telegramUI = telegramUIState{stage: telegramStageReady}

	telegramJoinAsync(cfg, "t.me/+AbCdEfGh123")
	waitTelegramUI(t, "joined invite", func() bool {
		return telegramUI.stage == telegramStageReady && !telegramUI.busy && telegramUI.inChat && telegramUI.active.Key == "channel:55"
	})
	foundImport := false
	fake.mu.Lock()
	for _, c := range fake.calls {
		if c == "importInvite:AbCdEfGh123" {
			foundImport = true
		}
	}
	fake.mu.Unlock()
	if !foundImport {
		t.Fatal("MessagesImportChatInvite was not called with the invite hash")
	}
	if !strings.Contains(telegramUI.notice, "Joined Private Group") {
		t.Fatalf("invite notice = %q", telegramUI.notice)
	}
}

func TestTelegramSendMessage(t *testing.T) {
	fake := &fakeTelegramGateway{
		history: &tg.MessagesMessages{Messages: []tg.MessageClass{&tg.Message{ID: 3, Message: "Hello", Date: 300, Out: true}}},
	}
	cfg := withFakeTelegram(t, fake)
	telegramUI.stage = telegramStageReady
	telegramUI.active = telegramChat{Key: "channel:99", Title: "Some Channel", Peer: &tg.InputPeerChannel{ChannelID: 99, AccessHash: 5}}

	telegramSendMessageAsync(cfg, "Hello")
	waitTelegramUI(t, "message sent", func() bool {
		return telegramUI.stage == telegramStageReady && !telegramUI.busy
	})
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.sentMessages) != 1 || fake.sentMessages[0].Message != "Hello" || fake.sentMessages[0].RandomID == 0 {
		t.Fatalf("sent messages = %+v", fake.sentMessages)
	}
	if _, ok := fake.sentMessages[0].Peer.(*tg.InputPeerChannel); !ok {
		t.Fatalf("peer type = %T, want InputPeerChannel", fake.sentMessages[0].Peer)
	}
	if len(telegramUI.messages) != 1 || telegramUI.messages[0].Text != "Hello" {
		t.Fatalf("messages after send = %+v", telegramUI.messages)
	}
}

func TestTelegramOnMainTabAndSearch(t *testing.T) {
	cfg := &Config{Scenes: []SceneConfig{{Name: "Settings"}, {Name: "Chat"}}}
	foundCard := false
	for _, item := range homeTabsMainItems(cfg) {
		if item.Title == "Telegram" && item.Activate != nil {
			foundCard = true
			break
		}
	}
	if !foundCard {
		t.Fatal("Main tab has no Telegram card")
	}
	foundSearch := false
	for _, e := range homeSearchCatalog() {
		if e.title == "Telegram" && e.open != nil {
			foundSearch = true
			break
		}
	}
	if !foundSearch {
		t.Fatal("Home search has no Telegram entry")
	}
}

// TestTelegramVoiceCommand checks the spoken commands the handheld's
// microphone sends to the voice page: "call Telegram" and "open Telegram"
// both resolve to the Telegram screen.
func TestTelegramVoiceCommand(t *testing.T) {
	for _, raw := range []string{"call telegram", "call up telegram", "open telegram", "telegram"} {
		in := voiceParse(raw)
		if in.Kind != voiceIntentOpen || in.Target != "telegram" {
			t.Fatalf("voiceParse(%q) = kind %v target %q, want open telegram", raw, in.Kind, in.Target)
		}
	}
	voiceCatalogCache.targets, voiceCatalogCache.at = nil, 0
	tbxDrainUI()
	cfg := &Config{Scenes: []SceneConfig{{Name: "Settings"}}}
	out := voiceOpenTarget(cfg, voiceParse("call telegram"))
	if out.Say != "Opening Telegram" || out.Act == nil {
		t.Fatalf("call telegram outcome = %q, act=%v; want Opening Telegram with an action", out.Say, out.Act != nil)
	}
	if len(out.Choices) != 0 {
		t.Fatalf("call telegram offered choices instead of opening: %+v", out.Choices)
	}
}

// TestTelegramRealClientHandshake checks the real gotd client path against
// Telegram with a deliberately invalid API ID. It only runs when the network
// test opt-in is set; it never touches the real session file or user config.
func TestTelegramRealClientHandshake(t *testing.T) {
	if os.Getenv("JUKAHUB_TEST_TELEGRAM_NETWORK") != "1" {
		t.Skip("set JUKAHUB_TEST_TELEGRAM_NETWORK=1 to run the real Telegram handshake")
	}
	oldAcquire, oldUI := telegramAcquire, telegramUI
	oldPath := telegramSessionPathOverride
	t.Cleanup(func() {
		telegramRuntime.mu.Lock()
		cancel, done := telegramRuntime.cancel, telegramRuntime.done
		telegramRuntime.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if done != nil {
			select {
			case <-done:
			case <-time.After(8 * time.Second):
			}
		}
		telegramAcquire, telegramUI = oldAcquire, oldUI
		telegramSessionPathOverride = oldPath
		tbxDrainUI()
	})
	tbxDrainUI()
	telegramSessionPathOverride = filepath.Join(t.TempDir(), "telegram-session.json")
	telegramUI = telegramUIState{stage: telegramStageLogin}
	cfg := &Config{Variables: Variables{Custom: map[string]interface{}{
		telegramKeyAPIID:   "1",
		telegramKeyAPIHash: "0123456789abcdef0123456789abcdef",
		telegramKeyPhone:   "+15551234567",
	}}}

	telegramSendCodeAsync(cfg)
	waitTelegramUI(t, "real Telegram error", func() bool {
		return telegramUI.stage == telegramStageLogin && !telegramUI.busy && telegramUI.notice != ""
	})
	if !strings.Contains(strings.ToLower(telegramUI.notice), "api id") &&
		!strings.Contains(strings.ToLower(telegramUI.notice), "internet") &&
		!strings.Contains(strings.ToLower(telegramUI.notice), "took too long") {
		t.Fatalf("real Telegram handshake notice = %q (expected an API ID or network error)", telegramUI.notice)
	}
}
