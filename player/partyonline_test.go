package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPartyOnlineInviteSafety(t *testing.T) {
	good := []struct {
		in, wantBase string
	}{
		{"https://abcd1234.app.lhr.life ABCD2", "https://abcd1234.app.lhr.life"},
		{"https://brave-otter-1234.trycloudflare.com ABCD2", "https://brave-otter-1234.trycloudflare.com"},
		{"abcd1234.app.lhr.life ABCD2", "https://abcd1234.app.lhr.life"},
		{"https://abcd1234.app.lhr.life/ ABCD2", "https://abcd1234.app.lhr.life"},
	}
	for _, tc := range good {
		base, code, err := partyParseInvite(tc.in)
		if err != nil || base != tc.wantBase || code != "ABCD2" {
			t.Errorf("partyParseInvite(%q) = %q, %q, %v; want %q, ABCD2", tc.in, base, code, err, tc.wantBase)
		}
	}
	bad := []string{
		"https://example.com ABCD2",
		"http://abcd1234.app.lhr.life ABCD2",
		"https://abcd1234.app.lhr.life.evil.com ABCD2",
		"https://abcd1234.lhr.life ABCD2",
		"https://user@abcd1234.app.lhr.life ABCD2",
		"https://abcd1234.app.lhr.life:8443 ABCD2",
		"https://abcd1234.app.lhr.life/party ABCD2",
		"https://169.254.169.254 ABCD2",
		"http://8.8.8.8:8318 ABCD2",
	}
	for _, in := range bad {
		if _, _, err := partyParseInvite(in); err == nil {
			t.Errorf("partyParseInvite(%q) accepted an unsafe online invite", in)
		}
	}
}

func TestPartySafeRequestURLPublicTunnels(t *testing.T) {
	for _, in := range []string{
		"https://abcd1234.app.lhr.life/api/party/state?code=ABCD2&member=x",
		"https://brave-otter.trycloudflare.com/api/party/join",
		"https://abcd1234.app.lhr.life:443/api/party/join",
	} {
		if _, err := partySafeRequestURL(in); err != nil {
			t.Errorf("partySafeRequestURL(%q) rejected a legitimate tunnel endpoint: %v", in, err)
		}
	}
	for _, in := range []string{
		"https://example.com/api/party/join",
		"http://abcd1234.app.lhr.life/api/party/join",
		"https://abcd1234.app.lhr.life:8443/api/party/join",
		"https://abcd1234.app.lhr.life/api/party/../state",
		"https://user@abcd1234.app.lhr.life/api/party/join",
		"https://abcd1234.app.lhr.life.evil.com/api/party/join",
		"https://169.254.169.254/api/party/join",
	} {
		if _, err := partySafeRequestURL(in); err == nil {
			t.Errorf("partySafeRequestURL(%q) accepted an unsafe endpoint", in)
		}
	}
}

func TestPartyInviteURLPublicAndLocal(t *testing.T) {
	if got := partyInviteURL(partySnapshot{HostAddr: "https://abcd1234.app.lhr.life", Code: "ABCD2"}); got != "https://abcd1234.app.lhr.life/party?code=ABCD2" {
		t.Fatalf("public invite URL = %q", got)
	}
	if got := partyInviteURL(partySnapshot{HostAddr: "192.168.1.5:8318", Code: "ABCD2"}); got != "http://192.168.1.5:8318/party?code=ABCD2" {
		t.Fatalf("local invite URL = %q", got)
	}
}

func TestPartyChatInviteFromMessage(t *testing.T) {
	invite := "https://abcd1234.app.lhr.life ABCD2"
	msg := partyChatMessageText(invite)
	if got := partyChatInviteFromMessage(msg); got != invite {
		t.Fatalf("chat invite = %q, want %q", got, invite)
	}
	for _, in := range []string{
		"join us: " + invite + ".",
		invite + "\n",
	} {
		if got := partyChatInviteFromMessage(in); got != invite {
			t.Errorf("partyChatInviteFromMessage(%q) = %q, want %q", in, got, invite)
		}
	}
	if got := partyChatInviteFromMessage("Watch at https://relay.test/voice/abc"); got != "" {
		t.Errorf("a non-party link produced an invite: %q", got)
	}
	if got := partyChatInviteFromMessage("192.168.1.5:8318 ABCD2"); got != "" {
		t.Errorf("a bare local address in chat produced an online invite: %q", got)
	}
	if got := partyChatInviteFromMessage(partyChatInviteLine + "192.168.1.5:8318 ABCD2"); got != "http://192.168.1.5:8318 ABCD2" {
		t.Errorf("an explicit local invite = %q", got)
	}
}

func TestPartyOnlineReady(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/party" && r.URL.Query().Get("code") == "ABCD2" {
			_, _ = w.Write([]byte("<html>Watch Party</html>"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	old := partyOnlineReadyURL
	partyOnlineReadyURL = func(base, code string) string {
		return srv.URL + "/party?code=" + code
	}
	defer func() { partyOnlineReadyURL = old }()

	if err := partyOnlineReady("https://abcd1234.app.lhr.life", 3*time.Second, "ABCD2"); err != nil {
		t.Fatalf("partyOnlineReady on a live landing page: %v", err)
	}
	if err := partyOnlineReady("https://abcd1234.app.lhr.life", 100*time.Millisecond, "ZZZZZ"); err == nil {
		t.Fatal("partyOnlineReady accepted a wrong code")
	}
	if err := partyOnlineReady(srv.URL, time.Second, "ABCD2"); err == nil || !strings.Contains(err.Error(), "recognised") {
		t.Fatalf("partyOnlineReady(%q) = %v, want a tunnel-host refusal", srv.URL, err)
	}
}

func TestPartyOnlineHooksClaimGeneration(t *testing.T) {
	room, _ := newPartyRoom("Living room", "Host")
	srv := newPartyServer(room)
	if err := srv.Start(); err != nil {
		t.Fatalf("party server would not start: %v", err)
	}
	defer srv.Stop()

	partySession.mu.Lock()
	oldSrv := partySession.server
	partySession.server = srv
	partySession.mu.Unlock()
	defer func() {
		partySession.mu.Lock()
		partySession.server = oldSrv
		partySession.mu.Unlock()
	}()

	partyOnline.mu.Lock()
	oldGen, oldBusy := partyOnline.gen, partyOnline.busy
	partyOnline.gen = 7
	partyOnline.busy = true
	partyOnline.mu.Unlock()
	defer func() {
		partyOnline.mu.Lock()
		partyOnline.gen, partyOnline.busy = oldGen, oldBusy
		partyOnline.mu.Unlock()
	}()

	h := partyOnlineHooks(srv, room.Code(), 7)
	if !h.claimLink(7, "localhostrun", "https://abcd.app.lhr.life", srv.Port()) {
		t.Fatal("the current generation could not claim the link")
	}
	if h.claimLink(6, "localhostrun", "https://abcd.app.lhr.life", srv.Port()) {
		t.Fatal("a stale generation claimed the link")
	}
	if !h.stale(6) || h.stale(7) {
		t.Fatal("stale generation detection is wrong")
	}
}
