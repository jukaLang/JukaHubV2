package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestNetplayTunnelInviteRoundTrip(t *testing.T) {
	token := strings.Repeat("ab", 16)
	ra := netplayPlan{
		Session: netplaySession{
			Role: netplayHost, Game: libraryGame{Path: "/roms/gba/Pokemon.gba", Title: "Pokemon"},
			Tunnel: "https://abc123.app.lhr.life", TunnelToken: token, Engine: netplayEngineRA,
		},
		Core: "/cores/mgba_libretro.so",
		Nick: "Stepan",
	}
	link := netplayInviteLink(ra)
	if !netplayInviteIsLink(link) {
		t.Fatalf("tunnel invite is not a netplay link: %q", link)
	}
	room, err := parseNetplayInvite(link)
	if err != nil {
		t.Fatalf("parseNetplayInvite(%q): %v", link, err)
	}
	if room.Tunnel != ra.Session.Tunnel || room.Token != token || room.Engine != netplayEngineRA {
		t.Fatalf("tunnel fields lost: %+v", room)
	}
	if room.File != "Pokemon.gba" || room.Core != "mgba_libretro" || room.Host != "127.0.0.1" || room.Port != netplayDefaultPort {
		t.Fatalf("invite fields wrong: %+v", room)
	}
	text := netplayChatMessageText(ra)
	found, ok := chatNetplayInviteFromMessage(text)
	if !ok || found != link {
		t.Fatalf("chat did not recover the link: %q from %q", found, text)
	}

	psp := netplayPlan{
		Session: netplaySession{
			Role: netplayHost, Game: libraryGame{Path: "/roms/psp/Game.iso", Title: "Game"},
			Tunnel: "https://abc123.trycloudflare.com", TunnelToken: token, Engine: netplayEnginePSP,
		},
		Nick: "Stepan",
	}
	plink := netplayInviteLink(psp)
	prom, err := parseNetplayInvite(plink)
	if err != nil {
		t.Fatalf("parseNetplayInvite(%q): %v", plink, err)
	}
	if prom.Engine != netplayEnginePSP || prom.Core != "" || prom.File != "Game.iso" || prom.Tunnel != psp.Session.Tunnel || prom.Token != token {
		t.Fatalf("PSP invite fields wrong: %+v", prom)
	}

	bad := []string{
		"jukahub://netplay?tunnel=http%3A%2F%2Fevil.example&room=" + token + "&game=Game.iso",
		"jukahub://netplay?tunnel=https%3A%2F%2Ftunnel.example%2Fpath&room=" + token + "&game=Game.iso",
		"jukahub://netplay?tunnel=https%3A%2F%2Ftunnel.example&room=short&game=Game.iso",
		"jukahub://netplay?tunnel=https%3A%2F%2Ftunnel.example&room=" + token + "&engine=pc&game=Game.iso",
		"jukahub://netplay?tunnel=https%3A%2F%2Ftunnel.example&room=" + token + "&game=Game.iso",
	}
	for _, raw := range bad {
		if _, err := parseNetplayInvite(raw); err == nil {
			t.Fatalf("bad invite accepted: %q", raw)
		}
	}
}

func TestNetplayTunnelBridgeEcho(t *testing.T) {
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() {
				_, _ = io.Copy(c, c)
				_ = c.Close()
			}()
		}
	}()
	echoPort := echo.Addr().(*net.TCPAddr).Port
	token := strings.Repeat("cd", 16)
	srv := httptest.NewServer(netTunnelHandler(token, echoPort))
	defer srv.Close()

	if err := netTunnelPingOnce(srv.URL); err != nil {
		t.Fatalf("ping through the tunnel server: %v", err)
	}
	if _, ok := netTunnelRoleTarget(netTunnelRolePSPAdhoc, echoPort); ok {
		t.Fatal("a RetroArch tunnel accepted a PSP stream role")
	}
	if _, ok := netTunnelRoleTarget(netTunnelRolePSPRelay, echoPort); ok {
		t.Fatal("a RetroArch tunnel accepted the PSP relay role")
	}
	if _, ok := netTunnelRoleTarget(netTunnelRoleRA, 0); ok {
		t.Fatal("a PSP tunnel accepted a RetroArch stream role")
	}
	resp, err := http.Get(srv.URL + netTunnelStreamPrefix + "wrongtoken123456/" + netTunnelRoleRA)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong token got HTTP %d, want 403", resp.StatusCode)
	}

	port, bridge, err := netTunnelBridgeStart(srv.URL, token, netTunnelRoleRA, 0)
	if err != nil {
		t.Fatalf("bridge start: %v", err)
	}
	defer bridge.Close()
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+itoa(port), 3*time.Second)
	if err != nil {
		t.Fatalf("dial bridge: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	msg := []byte(strings.Repeat("jukahub-netplay-", 4096))
	go func() { _, _ = conn.Write(msg) }()
	got := make([]byte, len(msg))
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatalf("echo through the tunnel bridge: %v", err)
	}
	if string(got) != string(msg) {
		t.Fatalf("echo mismatch: %d bytes back, want %d", len(got), len(msg))
	}
}

// TestNetplayTunnelLiveRelay is the end-to-end check of the transport over a
// real public tunnel: echo server → netTunnelHandler → localhost.run → public
// https address → WebSocket stream → joiner bridge. It needs internet and is
// skipped unless JUKAHUB_LIVE_TUNNEL=1.
func TestNetplayTunnelLiveRelay(t *testing.T) {
	if os.Getenv("JUKAHUB_LIVE_TUNNEL") != "1" {
		t.Skip("set JUKAHUB_LIVE_TUNNEL=1 to test a real localhost.run tunnel")
	}
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() {
				_, _ = io.Copy(c, c)
				_ = c.Close()
			}()
		}
	}()
	token := strings.Repeat("ef", 16)
	srv := httptest.NewServer(netTunnelHandler(token, echo.Addr().(*net.TCPAddr).Port))
	defer srv.Close()
	base, stop, _, err := netTunnelGoRelayOpen(context.Background(), srv.Listener.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatalf("localhost.run tunnel: %v", err)
	}
	defer stop()
	if err := netTunnelReady(context.Background(), base, 25*time.Second); err != nil {
		t.Fatalf("public address %s did not answer: %v", base, err)
	}
	t.Logf("tunnel: %s", base)
	port, bridge, err := netTunnelBridgeStart(base, token, netTunnelRoleRA, 0)
	if err != nil {
		t.Fatalf("bridge start: %v", err)
	}
	defer bridge.Close()
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+itoa(port), 3*time.Second)
	if err != nil {
		t.Fatalf("dial bridge: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	msg := []byte("hello through the tunnel")
	if _, err := conn.Write(msg); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(msg))
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatalf("echo through the public tunnel: %v", err)
	}
	if string(got) != string(msg) {
		t.Fatalf("echo through the public tunnel = %q, want %q", got, msg)
	}
}

func TestPSPNetplayIniPlan(t *testing.T) {
	lines := strings.Split("[Network]\nEnableWlan = False\nproAdhocServer = socom.cc\nAdhocServerRelayMode = 0\n\n[Graphics]\nFrameSkip = 0", "\n")
	edits := pspNetplayIniPlan("/x/ppsspp.ini", lines, true)
	if len(edits) != 5 {
		t.Fatalf("host plan edits = %d, want 5: %+v", len(edits), edits)
	}
	for _, e := range edits {
		if e.Section != "Network" || e.Path != "/x/ppsspp.ini" || !pspNetplayIniKnown(e, "/x/ppsspp.ini") {
			t.Fatalf("unexpected edit: %+v", e)
		}
		lines = ppssppSetSectionValue(lines, e.Section, e.Key, e.Wrote)
	}
	want := map[string]string{
		"EnableWlan": "True", "proAdhocServer": "127.0.0.1", "AdhocServerRelayMode": "1",
		"AdhocUseUdp": "False", "EnableAdhocServer": "True",
	}
	for k, v := range want {
		if got, had := ppssppINIValue(lines, "Network", k); !had || got != v {
			t.Fatalf("Network/%s = %q (present %v), want %q", k, got, had, v)
		}
	}
	if got, _ := ppssppINIValue(lines, "Graphics", "FrameSkip"); got != "0" {
		t.Fatalf("edit touched another section: FrameSkip = %q", got)
	}
	if again := pspNetplayIniPlan("/x/ppsspp.ini", lines, true); len(again) != 0 {
		t.Fatalf("host plan is not idempotent: %+v", again)
	}
	join := pspNetplayIniPlan("/x/ppsspp.ini", lines, false)
	if len(join) != 1 || join[0].Key != "EnableAdhocServer" || join[0].Wrote != "False" {
		t.Fatalf("join plan = %+v, want only EnableAdhocServer = False", join)
	}
	badBefore := emuSpeedINIEdit{Path: "/x/ppsspp.ini", Section: "Network", Key: "EnableWlan", Before: "True\n[Graphics]", Wrote: "True"}
	if pspNetplayIniKnown(badBefore, "/x/ppsspp.ini") {
		t.Fatal("a journalled value with a line break was accepted")
	}
}
