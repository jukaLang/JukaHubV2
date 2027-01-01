package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMultiplayerModeChoosesByEmulator(t *testing.T) {
	// A console with no RetroArch link protocol falls back to shared
	// controllers, with a reason that names the limitation.
	mode, why := multiplayerModeFor(libraryGame{System: "PlayStation 3", Title: "Demo"})
	if mode != multiplayerModeLocal || !strings.Contains(why, "LAN play") {
		t.Fatalf("PS3 mode = %q, %q; want local with a reason", mode, why)
	}

	// A RetroArch console with a core installed selects Netplay.
	root := t.TempDir()
	coreDir := filepath.Join(root, "cores")
	if err := os.MkdirAll(coreDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(coreDir, "mgba_libretro.dll"), []byte("core"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldRA, oldCores := netplayRetroArchOverride, netplayCoreDirsOverride
	t.Cleanup(func() {
		netplayRetroArchOverride, netplayCoreDirsOverride = oldRA, oldCores
	})
	netplayRetroArchOverride = filepath.Join(root, "retroarch.exe")
	netplayCoreDirsOverride = []string{coreDir}
	mode, why = multiplayerModeFor(libraryGame{System: "GBA", Title: "Metroid"})
	if mode != multiplayerModeNetplay || !strings.Contains(why, "mgba") {
		t.Fatalf("GBA mode = %q, %q; want netplay with mgba", mode, why)
	}
}

func TestMultiplayerInviteSafety(t *testing.T) {
	good := []struct{ in, base string }{
		{"192.168.1.5:8325 ABCD2", "http://192.168.1.5:8325"},
		{"https://abcd1234.app.lhr.life ABCD2", "https://abcd1234.app.lhr.life"},
		{"abcd1234.app.lhr.life ABCD2", "https://abcd1234.app.lhr.life"},
	}
	for _, tc := range good {
		base, code, err := multiplayerParseInvite(tc.in)
		if err != nil || base != tc.base || code != "ABCD2" {
			t.Errorf("multiplayerParseInvite(%q) = %q, %q, %v", tc.in, base, code, err)
		}
	}
	for _, in := range []string{
		"https://example.com ABCD2",
		"http://abcd1234.app.lhr.life ABCD2",
		"169.254.169.254:8325 ABCD2",
		"https://user@abcd.app.lhr.life ABCD2",
	} {
		if _, _, err := multiplayerParseInvite(in); err == nil {
			t.Errorf("multiplayerParseInvite(%q) accepted an unsafe invite", in)
		}
	}
}

func TestMultiplayerRoomSeatsAndInput(t *testing.T) {
	room := newMultiplayerRoom(multiplayerModeLocal, "Mario Kart", "Alex")
	room.now = func() time.Time { return time.Unix(1700000000, 0) }
	host, err := room.Join("Alex", 1, true)
	if err != nil {
		t.Fatalf("host join: %v", err)
	}
	g2, err := room.Join("Sam", 0, false)
	if err != nil || g2 == host {
		t.Fatalf("guest join: %q, %v", g2, err)
	}
	if _, err := room.Join("Third", 2, false); err != nil {
		t.Fatalf("third join: %v", err)
	}
	if _, err := room.Join("Fourth", 3, false); err != nil {
		t.Fatalf("fourth join: %v", err)
	}
	if _, err := room.Join("Fifth", 0, false); err != errMultiplayerFull {
		t.Fatalf("fifth join = %v, want full", err)
	}
	pad := multiplayerPadState{Buttons: 1 << 0, Axes: [4]int16{12000, -3000, 0, 0}}
	if err := room.SetPad(g2, pad); err != nil {
		t.Fatalf("SetPad: %v", err)
	}
	remote := room.RemotePads(host)
	if remote[2] != pad {
		t.Fatalf("host sees remote pad %+v, want %+v", remote[2], pad)
	}
	snap := room.Snapshot()
	if len(snap.Seats) != 4 || snap.Seats[0].Port != 1 || snap.Seats[1].Port != 2 {
		t.Fatalf("snapshot seats = %+v", snap.Seats)
	}
	room.now = func() time.Time { return time.Unix(1700000000, 60) }
	room.Leave(g2)
	if len(room.Snapshot().Seats) != 3 {
		t.Fatal("Leave did not remove the seat")
	}
}

func TestMultiplayerChatInviteFromMessage(t *testing.T) {
	invite := "https://abcd1234.app.lhr.life ABCD2"
	if got := multiplayerChatInviteFromMessage(multiplayerChatMessageText(invite)); got != invite {
		t.Fatalf("chat invite = %q, want %q", got, invite)
	}
	if got := multiplayerChatInviteFromMessage("here: " + invite + "."); got != invite {
		t.Fatalf("pasted invite = %q, want %q", got, invite)
	}
	if got := multiplayerChatInviteFromMessage("192.168.1.5:8325 ABCD2"); got != "" {
		t.Fatalf("bare local invite produced an online chat invite: %q", got)
	}
	if got := multiplayerChatInviteFromMessage(multiplayerChatInviteLine + "192.168.1.5:8325 ABCD2"); got != "http://192.168.1.5:8325 ABCD2" {
		t.Fatalf("explicit local invite = %q", got)
	}
}
