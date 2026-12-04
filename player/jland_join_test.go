package main

// jland_join_test.go — getting into a session, and getting back in.
//
// The session protocol is exercised directly in jland_net_test.go. These tests
// drive the entry points the session sheet actually calls — jlandNetHost,
// jlandNetJoin, jlandNetLeave — against a real listening server on loopback, and
// check the things a player depends on: the host shows an invite that works,
// joining replaces the screen with the host's world, leaving puts the player's
// own world back, and a failed or previous join is one press away rather than
// another address typed on a keyboard.

import (
	"fmt"
	"strings"
	"testing"
)

// startTestJlandHost runs a real session server on loopback with a published
// world and returns its invite, exactly as a host's sheet would show it.
func startTestJlandHost(t *testing.T, seed int64) (*jlandGame, *jlandRoom, string) {
	t.Helper()
	g := newJlandGame(seed)
	room, _ := newJlandRoom("Test world", "Ada")
	room.PublishWorld(g.netWorldOf())
	oldAddr := jlandServerListenAddr
	jlandServerListenAddr = "127.0.0.1:0"
	srv := newJlandServer(room)
	if err := srv.Start(); err != nil {
		jlandServerListenAddr = oldAddr
		t.Fatalf("host: %v", err)
	}
	t.Cleanup(func() {
		srv.Stop()
		jlandServerListenAddr = oldAddr
	})
	return g, room, fmt.Sprintf("127.0.0.1:%d %s", srv.Port(), room.Code())
}

// TestJlandJoinEntryPointInstallsTheHostsWorldAndLeaveRestoresOwn joins with the
// function the sheet calls, checks the screen really is the host's world, and
// checks leaving puts the player's own world back with its blocks.
func TestJlandJoinEntryPointInstallsTheHostsWorldAndLeaveRestoresOwn(t *testing.T) {
	resetJlandChatForTest(t)
	host, room, invite := startTestJlandHost(t, 99)

	own := newJlandGame(7)
	own.World.set(3, 3, jlandGold) // a mark only this device's own world has
	oldGame := jlandRT.game
	jlandRT.game = own
	t.Cleanup(func() {
		jlandNetLeave()
		jlandRT.game = oldGame
	})

	if err := jlandNetJoin(nil, invite); err != nil {
		t.Fatalf("joining %q: %v", invite, err)
	}
	if jlandNet.client == nil || !jlandNet.active() {
		t.Fatal("the join did not leave this device in a session")
	}
	if jlandNet.memberID == "" {
		t.Fatal("the join gave this device no member id, so the host cannot seat it")
	}
	if got := jlandRT.game.World.at(3, 3); got == jlandGold {
		t.Fatal("the joiner is still looking at its own world")
	}
	for i, tile := range host.World.Tiles {
		if jlandRT.game.World.Tiles[i] != tile {
			t.Fatalf("tile %d came from the joiner's own world, not the host's", i)
		}
	}
	if n := len(room.Players()); n != 2 {
		t.Fatalf("the host sees %d players, want itself and the joiner", n)
	}

	jlandNetLeave()
	if jlandNet.active() {
		t.Fatal("leaving left this device in a session")
	}
	if jlandRT.game == nil || jlandRT.game.Seed != 7 {
		t.Fatal("leaving did not put this device's own world back")
	}
	if got := jlandRT.game.World.at(3, 3); got != jlandGold {
		t.Fatalf("the own world came back without its block: %s", jlandDef(got).Name)
	}
}

// TestJlandHostShowsAnInviteThatWorks hosts through the sheet's own entry point
// and then joins the invite it displays, so the string a player reads out to a
// friend is proven to be the one that lets them in.
func TestJlandHostShowsAnInviteThatWorks(t *testing.T) {
	resetJlandChatForTest(t)
	oldGame := jlandRT.game
	jlandRT.game = newJlandGame(21)
	oldAddr := jlandServerListenAddr
	jlandServerListenAddr = "127.0.0.1:0"
	t.Cleanup(func() {
		jlandNetLeave()
		jlandRT.game = oldGame
		jlandServerListenAddr = oldAddr
	})

	if err := jlandNetHost(nil); err != nil {
		t.Fatalf("hosting: %v", err)
	}
	if jlandNet.server == nil || jlandNet.room == nil {
		t.Fatal("hosting started no session")
	}
	if jlandNet.invite == "" {
		t.Fatal("hosting produced no invite to give a friend")
	}
	title, detail := jlandSheetInfo()
	if !strings.Contains(title, jlandNet.code) || detail != jlandNet.invite {
		t.Fatalf("the sheet shows %q / %q, want the code and the invite %q", title, detail, jlandNet.invite)
	}

	_, code, err := jlandParseInvite(jlandNet.invite)
	if err != nil || code != jlandNet.code {
		t.Fatalf("the invite %q does not parse back: %q %v", jlandNet.invite, code, err)
	}
	// The invite carries the machine's LAN address; the test server is bound to
	// loopback, so the same port on 127.0.0.1 is where a friend's request lands.
	base := fmt.Sprintf("http://127.0.0.1:%d", jlandNet.server.Port())
	client := newJlandClient(base, code, "")
	defer client.Close()
	reply, err := client.Join("Bob")
	if err != nil {
		t.Fatalf("a friend could not join the invite the host shows: %v", err)
	}
	if reply.MemberID == "" {
		t.Fatal("the friend joined and was given no member id")
	}
	if n := len(jlandNet.room.Players()); n != 2 {
		t.Fatalf("the room holds %d players after the friend joined, want 2", n)
	}
}

// TestJlandFailedJoinStaysOnePressAway checks that a join which fails tells the
// player what is wrong and keeps the exact invite for one press, rather than
// making them type an address again.
func TestJlandFailedJoinStaysOnePressAway(t *testing.T) {
	resetJlandChatForTest(t)
	oldGame := jlandRT.game
	jlandRT.game = newJlandGame(3)
	oldFailed := jlandFailedInvite
	t.Cleanup(func() {
		jlandRT.game = oldGame
		jlandFailedInvite = oldFailed
	})

	const dead = "127.0.0.1:1 AAAAA"
	err := jlandNetJoin(nil, dead)
	if err == nil {
		t.Fatal("a session was joined at an address with nothing listening")
	}
	if !strings.Contains(err.Error(), "nothing is listening") {
		t.Fatalf("a refused join says %q, want it to say what to check", err)
	}

	jlandJoinSubmit(dead)
	rows := jlandSessionRows()
	at := -1
	for i, row := range rows {
		if row.label == "Try again" {
			at = i
			if row.invite != dead {
				t.Fatalf("Try again carries %q, want the invite that failed", row.invite)
			}
		}
	}
	if at < 0 {
		t.Fatalf("the sheet lost the invite that failed: %+v", rows)
	}
}

// TestJlandJoinAgainRemembersTheSession leaves a session and checks that the
// sheet offers it by name, and that one press gets back in.
func TestJlandJoinAgainRemembersTheSession(t *testing.T) {
	resetJlandChatForTest(t)
	oldGame := jlandRT.game
	jlandRT.game = newJlandGame(11)
	oldJoined, oldFailed := jlandJoinedInvite, jlandFailedInvite
	t.Cleanup(func() {
		jlandNetLeave()
		jlandRT.game = oldGame
		jlandJoinedInvite, jlandFailedInvite = oldJoined, oldFailed
		if appConfig != nil {
			delete(appConfig.Variables.Custom, jlandInviteKey)
		}
	})

	_, room, invite := startTestJlandHost(t, 42)
	if err := jlandNetJoin(nil, invite); err != nil {
		t.Fatalf("join: %v", err)
	}
	// The session keeps the invite it normalised, and that is what the row
	// must offer back.
	joined := jlandNet.invite
	jlandNetLeave()

	rows := jlandSessionRows()
	at := -1
	for i, row := range rows {
		if row.label == "Join again" {
			at = i
			if row.invite != joined {
				t.Fatalf("Join again carries %q, want %q", row.invite, joined)
			}
		}
	}
	if at < 0 {
		t.Fatalf("the sheet does not offer the session that was just left: %+v", rows)
	}

	oldSheet, oldRows := jlandUI.sheet, jlandUI.rows
	t.Cleanup(func() { jlandUI.sheet, jlandUI.rows = oldSheet, oldRows })
	jlandUI.sheet = jlandSheetSession
	jlandUI.rows = rows
	jlandUI.focus = at
	jlandSheetActivate(nil, at)
	if jlandNet.client == nil {
		t.Fatal("Join again did not rejoin the session")
	}
	if n := len(room.Players()); n != 2 {
		t.Fatalf("the room holds %d players after Join again, want 2", n)
	}
}
