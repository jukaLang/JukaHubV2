package main

// jland_relay_test.go — a session over the internet, end to end on loopback.
//
// The LAN path is tested against a real listening server in jland_net_test.go
// and jland_join_test.go. These tests run the other path for real: a relay
// (internal/jlandrelay) on a loopback listener, a host answering through its
// own handler from a hook, and a joiner whose requests go through /call. No
// socket is ever opened to the host, so what is proved here is that a session
// crosses the relay with nothing but outbound HTTP on both sides — which is
// what a session between two homes needs.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"jukahub/JukaHub/internal/jlandrelay"
)

func TestJlandRelayNormalize(t *testing.T) {
	cases := []struct {
		in   string
		want string
		bad  bool
	}{
		{"https://relay.example.com", "https://relay.example.com", false},
		{"https://relay.example.com/", "https://relay.example.com", false},
		{"  https://relay.example.com/juka/  ", "https://relay.example.com/juka", false},
		{"http://127.0.0.1:8325", "http://127.0.0.1:8325", false},
		{"http://localhost:8325/", "http://localhost:8325", false},
		{"http://192.168.1.7:8325", "http://192.168.1.7:8325", false},
		{"http://relay.example.com", "", true},
		{"relay.example.com", "", true},
		{"https://", "", true},
	}
	for _, c := range cases {
		got, err := jlandRelayNormalize(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("%q was accepted (%q); plain http off this network leaks the session", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("%q became %q, want %q", c.in, got, c.want)
		}
	}
}

// jlandRelayPost sends one JSON body to the test relay.
func jlandRelayPost(t *testing.T, url string, body interface{}) *http.Response {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	resp, err := http.Post(url, "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatalf("post %s: %v", url, err)
	}
	return resp
}

// TestJlandRelayRefusesWhatItShould checks the doors: a taken code, a hook
// without the host's token, a call to a room nobody hosts.
func TestJlandRelayRefusesWhatItShould(t *testing.T) {
	store := jlandrelay.NewStore()
	ts := httptest.NewServer(store.Handler())
	defer ts.Close()

	resp := jlandRelayPost(t, ts.URL+"/v1/rooms", map[string]string{"code": "ABCDE"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create answered %s", resp.Status)
	}
	resp.Body.Close()

	// The host's code is the invite's code: a second host asking for it has
	// to be told, not silently given someone else's room.
	resp = jlandRelayPost(t, ts.URL+"/v1/rooms", map[string]string{"code": "ABCDE"})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("a taken code answered %s, want 409", resp.Status)
	}
	resp.Body.Close()

	hook, err := http.Get(ts.URL + "/v1/rooms/ABCDE/hook")
	if err != nil {
		t.Fatalf("hook: %v", err)
	}
	if hook.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a hook without a token answered %s, want 401", hook.Status)
	}
	hook.Body.Close()

	resp = jlandRelayPost(t, ts.URL+"/v1/rooms/ZZZZZ/call", map[string]string{"method": "POST", "path": "/api/jland/state"})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("a call to a missing room answered %s, want 404", resp.Status)
	}
	resp.Body.Close()
}

// TestJlandRelayCarriesASessionToTheHost hosts a real room through a real
// relay and joins it from a relay client: the join carries the published world
// back, and a chat line posted by the joiner lands in the host's room.
func TestJlandRelayCarriesASessionToTheHost(t *testing.T) {
	g := newJlandGame(99)
	room, _ := newJlandRoom("Relay world", "Ada")
	room.PublishWorld(g.netWorldOf())
	srv := newJlandServer(room)

	store := jlandrelay.NewStore()
	ts := httptest.NewServer(store.Handler())
	defer ts.Close()

	host, err := startJlandRelayHost(ts.URL, srv)
	if err != nil {
		t.Fatalf("host: %v", err)
	}
	defer host.Stop()

	// The relay serves the room under the room's own code, so the invite on
	// screen and the code the room checks are the same five characters.
	if host.Code() != room.Code() {
		t.Fatalf("relay code %q, room code %q", host.Code(), room.Code())
	}

	client := jlandNewRelayClient(ts.URL, host.Code())
	defer client.Close()
	reply, err := client.Join("Bob")
	if err != nil {
		t.Fatalf("join through the relay: %v", err)
	}
	if reply.MemberID == "" {
		t.Fatal("the join reply has no member id")
	}
	if reply.World.W != g.World.W || reply.World.H != g.World.H {
		t.Fatalf("the world did not come through the relay: %dx%d, want %dx%d",
			reply.World.W, reply.World.H, g.World.W, g.World.H)
	}

	client.SendChat("hello over the internet")
	deadline := time.Now().Add(10 * time.Second)
	for {
		lines, _ := room.ChatLog(0)
		for _, line := range lines {
			if strings.Contains(line.Text, "hello over the internet") {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the chat line never reached the host (last log: %+v)", lines)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestJlandRelayJoinOfAWrongCodeFailsShortly checks that a mistyped code on
// the internet path fails with a message, not a hang: the relay has no such
// room and says so at once.
func TestJlandRelayJoinOfAWrongCodeFailsShortly(t *testing.T) {
	store := jlandrelay.NewStore()
	ts := httptest.NewServer(store.Handler())
	defer ts.Close()

	client := jlandNewRelayClient(ts.URL, "ZZZZZ")
	defer client.Close()
	start := time.Now()
	if _, err := client.Join("Eve"); err == nil {
		t.Fatal("a wrong code joined through the relay")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("a wrong code took %s to fail", elapsed)
	}
}

// TestJlandRelayHostClosedRoomStopsAnswering checks that leaving a session
// takes the room off the relay: a friend who still has the code is told the
// host has gone.
func TestJlandRelayHostClosedRoomStopsAnswering(t *testing.T) {
	g := newJlandGame(7)
	room, _ := newJlandRoom("Closing", "Ada")
	room.PublishWorld(g.netWorldOf())
	srv := newJlandServer(room)

	store := jlandrelay.NewStore()
	ts := httptest.NewServer(store.Handler())
	defer ts.Close()

	host, err := startJlandRelayHost(ts.URL, srv)
	if err != nil {
		t.Fatalf("host: %v", err)
	}
	code := host.Code()
	client := jlandNewRelayClient(ts.URL, code)
	defer client.Close()
	if _, err := client.Join("Bob"); err != nil {
		t.Fatalf("join: %v", err)
	}

	host.Stop()
	// The close is sent in the background so leaving the game is not held up
	// by the network; give it a moment to land.
	deadline := time.Now().Add(5 * time.Second)
	for {
		other := jlandNewRelayClient(ts.URL, code)
		_, err := other.Join("Eve")
		other.Close()
		if err != nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the room was still joinable after the host left")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestJlandNetHostGoesThroughTheRelay hosts with the function the session
// sheet calls, with a relay set: no LAN socket is opened, the invite is the
// bare code, and a friend who has the relay can join that code.
func TestJlandNetHostGoesThroughTheRelay(t *testing.T) {
	resetJlandChatForTest(t)
	store := jlandrelay.NewStore()
	ts := httptest.NewServer(store.Handler())
	defer ts.Close()

	oldSeam := osGetenvJlandRelay
	osGetenvJlandRelay = func() string { return ts.URL }
	defer func() { osGetenvJlandRelay = oldSeam }()

	config := &Config{}
	if err := jlandNetHost(config); err != nil {
		t.Fatalf("host over the internet: %v", err)
	}
	defer jlandNetLeave()

	if jlandNet.relay == nil {
		t.Fatal("hosting with a relay set did not use the relay")
	}
	if jlandNet.server == nil || jlandNet.server.Port() != 0 {
		t.Fatal("a relay host opened a LAN listening socket")
	}
	if jlandNet.invite != jlandNet.code {
		t.Fatalf("a relay invite is the code %q, got %q", jlandNet.code, jlandNet.invite)
	}

	client := jlandNewRelayClient(ts.URL, jlandNet.code)
	defer client.Close()
	reply, err := client.Join("Eve")
	if err != nil {
		t.Fatalf("the hosted room is not joinable over the relay: %v", err)
	}
	if reply.MemberID == "" {
		t.Fatal("join reply has no member id")
	}
}

// TestJlandNetJoinFindsTheRoomOnTheRelay joins with a bare code and a relay
// set, exactly as typed on the session sheet, and checks the host's world
// reached the screen.
func TestJlandNetJoinFindsTheRoomOnTheRelay(t *testing.T) {
	resetJlandChatForTest(t)
	g := newJlandGame(5)
	room, _ := newJlandRoom("Internet", "Ada")
	room.PublishWorld(g.netWorldOf())
	srv := newJlandServer(room)

	store := jlandrelay.NewStore()
	ts := httptest.NewServer(store.Handler())
	defer ts.Close()

	host, err := startJlandRelayHost(ts.URL, srv)
	if err != nil {
		t.Fatalf("host: %v", err)
	}
	defer host.Stop()

	oldSeam := osGetenvJlandRelay
	osGetenvJlandRelay = func() string { return ts.URL }
	defer func() { osGetenvJlandRelay = oldSeam }()

	if err := jlandNetJoin(appConfig, host.Code()); err != nil {
		t.Fatalf("join by code over the relay: %v", err)
	}
	defer jlandNetLeave()

	if jlandNet.client == nil {
		t.Fatal("joining did not create a client")
	}
	if jlandNet.relayURL != ts.URL {
		t.Fatalf("the session went through %q, want the relay %q", jlandNet.relayURL, ts.URL)
	}
	if jlandRT.game == nil || jlandRT.game.World.W != g.World.W {
		t.Fatal("the host's world was not installed on the joiner")
	}
}
