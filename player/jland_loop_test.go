package main

// jland_loop_test.go — the joiner's live loop, end to end: a real host on
// loopback, the sheet's own join entry point, and then only jlandNetTick, the
// function the game calls every frame. What it proves is what a player sees:
// the host's block change lands in the joiner's world through the poll, the
// host's character is in the world's player list, and the joiner's own press
// reaches the host as a request.

import (
	"testing"
	"time"
)

func TestJlandJoinersLoopAppliesTheHostsWorldAndSeesTheHost(t *testing.T) {
	resetJlandChatForTest(t)
	host, room, invite := startTestJlandHost(t, 515)

	own := newJlandGame(77)
	oldGame := jlandRT.game
	jlandRT.game = own
	t.Cleanup(func() {
		jlandNetLeave()
		jlandRT.game = oldGame
	})

	if err := jlandNetJoin(nil, invite); err != nil {
		t.Fatalf("joining %q: %v", invite, err)
	}
	if jlandRT.game == nil || jlandRT.game.Seed != host.Seed {
		t.Fatal("the join left the joiner without the host's world")
	}

	// The host's character, at a spot in its own world. A joiner is not told
	// the host's member id anywhere but the player list, so the test reads it
	// from the room the way the joiner does.
	hostID := ""
	for _, p := range room.Players() {
		if p.Host {
			hostID = p.ID
		}
	}
	if hostID == "" {
		t.Fatalf("the room has no host in its player list: %+v", room.Players())
	}
	if err := room.Presence(hostID, host.P.X, host.P.Y, 1, 0); err != nil {
		t.Fatalf("host presence: %v", err)
	}

	// A block the host changes after the joiner arrived: the joiner learns it
	// only through the poll its frame loop sends.
	tx, ty := jlandReachCell(t, jlandRT.game)
	current := jlandRT.game.World.at(tx, ty)
	target := jlandAir
	if current == jlandAir {
		target = jlandPlanks
	}
	room.RecordEdits([]jlandEdit{{X: tx, Y: ty, Tile: int(target)}})

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		jlandNetTick(jlandRT.game)
		if jlandRT.game.World.at(tx, ty) == target {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := jlandRT.game.World.at(tx, ty); got != target {
		t.Fatalf("the host's block change never reached the joiner's world: cell holds %s", jlandDef(got).Name)
	}

	// The host's character is in the session's player list, with its name.
	deadline = time.Now().Add(4 * time.Second)
	seenHost := false
	for time.Now().Before(deadline) {
		jlandNetTick(jlandRT.game)
		for _, p := range jlandNet.players {
			if p.Host && p.ID == hostID {
				seenHost = true
			}
		}
		if seenHost && len(jlandNet.players) >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !seenHost {
		t.Fatalf("the joiner's player list never held the host: %+v", jlandNet.players)
	}
	if len(jlandNet.players) < 2 {
		t.Fatalf("the joiner sees %d players, want itself and the host", len(jlandNet.players))
	}
	if len(jlandNet.otherPlayers()) != 1 {
		t.Fatalf("otherPlayers = %+v, want the host alone (not the joiner itself)", jlandNet.otherPlayers())
	}

	// The joiner's own press travels to the host as a request.
	jlandNetLocalEdit(tx, ty, jlandPlanks)
	select {
	case req := <-jlandRemoteEdits:
		if req.member != jlandNet.memberID || len(req.edits) == 0 {
			t.Fatalf("the host was handed %+v, want the joiner's edit", req)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("the joiner's block change never reached the host")
	}
}
