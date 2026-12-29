package main

// jland_recovery_test.go — coming back after a drop, on loopback.
//
// docs/JUKALAND.md promises two ways back into a session that stumbled: a
// joiner can pick Reconnect to join the same session again, and a block change
// whose send fails retries briefly and then asks the host for the world again
// so both sides stay in step. These tests run the real session server on
// 127.0.0.1 with a gate in front of it that can fail chosen requests, and drive
// the joiner through the same entry points and frame loop the game uses.

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// jlandRecoveryGate sits in front of a host's handler and fails chosen
// requests, so a test can say "the next edit send is dropped" without touching
// the session code.
type jlandRecoveryGate struct {
	next http.Handler

	mu sync.Mutex
	// editDrop closes the connection with no answer this many times.
	editDrop int
	// editBusy answers 503 "the host is busy" this many times.
	editBusy int
	// editBroken answers 500 to every edit until it is cleared.
	editBroken bool
	// worldFail answers 503 "the host is busy" to this many world fetches.
	worldFail int

	editHits  int // every /api/jland/edit that reached the gate
	editTaken int // edits passed on to the host
	worldHits int // every /api/jland/world that reached the gate
	worldOK   int // world fetches the host answered
}

func (g *jlandRecoveryGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/jland/edit":
		g.mu.Lock()
		g.editHits++
		drop := g.editDrop > 0
		busy := !drop && g.editBusy > 0
		broken := g.editBroken
		if drop {
			g.editDrop--
		} else if busy {
			g.editBusy--
		}
		take := !drop && !busy && !broken
		if take {
			g.editTaken++
		}
		g.mu.Unlock()
		if drop {
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					conn.Close()
					return
				}
			}
			http.Error(w, "the connection dropped", http.StatusBadGateway)
			return
		}
		if busy {
			http.Error(w, "the host is busy", http.StatusServiceUnavailable)
			return
		}
		if broken {
			http.Error(w, "the host had a problem", http.StatusInternalServerError)
			return
		}
	case "/api/jland/world":
		g.mu.Lock()
		g.worldHits++
		fail := g.worldFail > 0
		if fail {
			g.worldFail--
		} else {
			g.worldOK++
		}
		g.mu.Unlock()
		if fail {
			http.Error(w, "the host is busy", http.StatusServiceUnavailable)
			return
		}
	}
	g.next.ServeHTTP(w, r)
}

func (g *jlandRecoveryGate) counts() (editHits, editTaken, worldHits, worldOK int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.editHits, g.editTaken, g.worldHits, g.worldOK
}

// startJlandRecoveryHost runs a real host handler on loopback behind a gate and
// publishes its world, returning the host's game, room, gate and the invite a
// joiner types in.
func startJlandRecoveryHost(t *testing.T, seed int64) (*jlandGame, *jlandRoom, *jlandRecoveryGate, string) {
	t.Helper()
	g := newJlandGame(seed)
	room, _ := newJlandRoom("Recovery world", "Ada")
	room.PublishWorld(g.netWorldOf())
	srv := newJlandServer(room)
	gate := &jlandRecoveryGate{next: srv.handler()}
	ts := httptest.NewServer(gate)
	t.Cleanup(ts.Close)
	addr := ts.Listener.Addr().String() // 127.0.0.1:port
	return g, room, gate, addr + " " + room.Code()
}

// tickJlandRecovery runs the joiner's frame loop once and, when host is given,
// plays the host's main loop: every edit that reached the host is applied to
// the host's world.
func tickJlandRecovery(host *jlandGame) {
	if g := jlandNetTick(jlandRT.game); g != jlandRT.game {
		jlandRT.game = g
	}
	if host == nil {
		return
	}
	for {
		select {
		case req := <-jlandRemoteEdits:
			jlandNetHostApply(host, req)
		default:
			return
		}
	}
}

// waitJlandRecovery runs both frame loops until cond is true.
func waitJlandRecovery(t *testing.T, what string, host *jlandGame, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		tickJlandRecovery(host)
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

// waitJlandRecoveryPresence runs the frame loop until the host holds this
// player's position, which is what the host's reach check measures from.
func waitJlandRecoveryPresence(t *testing.T, room *jlandRoom, host *jlandGame) {
	t.Helper()
	g := jlandRT.game
	waitJlandRecovery(t, "the host to see where the player stands", host, func() bool {
		x, y, ok := room.Position(jlandNet.memberID)
		return ok && x != 0 && math.Abs(x-g.P.X) < 0.01 && math.Abs(y-g.P.Y) < 0.01
	})
}

// joinJlandRecovery puts this device in the host's session through the same
// entry point the session sheet calls, with its own world on screen first.
func joinJlandRecovery(t *testing.T, invite string, ownSeed int64) *jlandGame {
	t.Helper()
	resetJlandChatForTest(t)
	own := newJlandGame(ownSeed)
	oldGame := jlandRT.game
	jlandRT.game = own
	t.Cleanup(func() {
		jlandNetLeave()
		jlandRT.game = oldGame
	})
	// Edits left over from another test's host must not land in this one.
drain:
	for {
		select {
		case <-jlandRemoteEdits:
		default:
			break drain
		}
	}
	if err := jlandNetJoin(nil, invite); err != nil {
		t.Fatalf("join %q: %v", invite, err)
	}
	if jlandNet.client == nil || jlandRT.game == nil || jlandRT.game == own {
		t.Fatal("the join did not put the host's world on screen")
	}
	jlandNet.lastPoll = time.Time{}
	return jlandRT.game
}

// TestJlandReconnectRejoinsTheLoopbackSession: the host drops this device after
// a pause and its world moves on; the joiner's poll then shows the error and
// the sheet offers Reconnect. Pressing it joins the same session again, puts
// the host's current world on screen, and keeps the joiner's own world aside
// to come back on leave.
func TestJlandReconnectRejoinsTheLoopbackSession(t *testing.T) {
	resetJlandChatForTest(t)
	host, room, invite := startTestJlandHost(t, 99)

	own := newJlandGame(7)
	own.World.set(3, 3, jlandGold) // a mark only this device's own world has
	oldGame := jlandRT.game
	jlandRT.game = own
	oldSheet, oldRows, oldCount := jlandUI.sheet, jlandUI.rows, jlandUI.count
	t.Cleanup(func() {
		jlandNetLeave()
		jlandRT.game = oldGame
		jlandUI.sheet, jlandUI.rows, jlandUI.count = oldSheet, oldRows, oldCount
	})
	if err := jlandNetJoin(nil, invite); err != nil {
		t.Fatalf("join %q: %v", invite, err)
	}
	oldMember, oldClient := jlandNet.memberID, jlandNet.client

	// The host quietly dropped this device (the presence TTL ran out), then
	// its world moved on without it.
	room.Leave(oldMember)
	const hx, hy = 4, 4
	host.World.set(hx, hy, jlandBrick)
	room.RecordEdits([]jlandEdit{{X: hx, Y: hy, Tile: int(jlandBrick)}})
	room.PublishWorld(host.netWorldOf())
	wantRev := room.LastRev()

	// The joiner's next poll is refused; the sheet then offers Reconnect.
	waitJlandRecovery(t, "the joiner to see the connection error", nil, func() bool {
		return strings.TrimSpace(jlandNet.err) != ""
	})
	rows := jlandSessionRows()
	at := -1
	for i, row := range rows {
		if row.action == jlandActReconnect {
			at = i
		}
	}
	if at < 0 {
		t.Fatalf("the session sheet offers no Reconnect row after the drop: %+v", rows)
	}
	jlandUI.sheet = jlandSheetSession
	jlandUI.rows = rows
	jlandUI.focus = at
	jlandSheetActivate(nil, at)

	if jlandNet.client == nil || jlandNet.client == oldClient {
		t.Fatal("Reconnect did not make a new client for the session")
	}
	if jlandNet.err != "" {
		t.Fatalf("the session still shows an error after Reconnect: %q", jlandNet.err)
	}
	if jlandNet.memberID == "" || jlandNet.memberID == oldMember {
		t.Fatalf("after Reconnect the member id is %q, want a new one (was %q)", jlandNet.memberID, oldMember)
	}
	if oldClient.ctx.Err() == nil {
		t.Error("Reconnect left the old client running")
	}
	players := room.Players()
	back := false
	for _, p := range players {
		if p.ID == jlandNet.memberID {
			back = true
		}
	}
	if !back || len(players) != 2 {
		t.Fatalf("the room holds %+v after Reconnect, want the host and the rejoined player", players)
	}
	if jlandRT.game == nil || jlandRT.game == own {
		t.Fatal("Reconnect did not put the host's world on screen")
	}
	if got := jlandRT.game.World.at(hx, hy); got != jlandBrick {
		t.Fatalf("after Reconnect the screen has %s at %d,%d, want the host's brick", jlandDef(got).Name, hx, hy)
	}
	if jlandNet.rev != wantRev {
		t.Fatalf("after Reconnect the revision is %d, want the host's %d", jlandNet.rev, wantRev)
	}

	// The rejoined client is seated: its polls carry presence to the host.
	waitJlandRecoveryPresence(t, room, host)

	// Leaving still restores the joiner's own world, blocks and all.
	jlandNetLeave()
	if jlandNet.active() {
		t.Fatal("leaving after Reconnect did not end the session")
	}
	if jlandRT.game == nil || jlandRT.game.Seed != 7 {
		t.Fatal("leaving after Reconnect did not put the joiner's own world back")
	}
	if got := jlandRT.game.World.at(3, 3); got != jlandGold {
		t.Fatalf("the own world came back after Reconnect without its block: %s", jlandDef(got).Name)
	}
}

// TestJlandReconnectFailureKeepsTheSession: when Reconnect cannot reach the
// host, the device stays in the session with the world it has, and the error
// goes back to the player.
func TestJlandReconnectFailureKeepsTheSession(t *testing.T) {
	_, _, invite := startTestJlandHost(t, 77)
	g := joinJlandRecovery(t, invite, 9)
	client := jlandNet.client

	// The host is gone: nothing answers at the address any more.
	jlandNet.invite = "127.0.0.1:1 " + jlandNet.code
	err := jlandNetReconnect(nil)
	if err == nil {
		t.Fatal("Reconnect joined a session with nothing listening")
	}
	if jlandNet.client != client {
		t.Error("a failed Reconnect replaced the session's client")
	}
	if jlandRT.game != g {
		t.Error("a failed Reconnect replaced the screen's world")
	}
	if !jlandNet.active() {
		t.Error("a failed Reconnect ended the session")
	}
}

// TestJlandEditSendRetriesAfterADropAndBusyAnswer: a block change whose send
// first loses its connection and then meets a busy host is sent again and lands
// once, with no world resync needed.
func TestJlandEditSendRetriesAfterADropAndBusyAnswer(t *testing.T) {
	host, room, gate, invite := startJlandRecoveryHost(t, 97)
	g := joinJlandRecovery(t, invite, 11)
	waitJlandRecoveryPresence(t, room, host)

	// The next two attempts fail: the first connection drops with no answer,
	// the second is told the host is busy.
	gate.mu.Lock()
	gate.editDrop, gate.editBusy = 1, 1
	gate.mu.Unlock()

	tx, ty := jlandReachCell(t, g)
	g.World.set(tx, ty, jlandPlanks) // the block is on the joiner's own screen at once
	jlandNetLocalEdit(tx, ty, jlandPlanks)

	waitJlandRecovery(t, "the retried block to reach the host", host, func() bool {
		return host.World.at(tx, ty) == jlandPlanks
	})
	hits, taken, worldHits, _ := gate.counts()
	if hits != 3 || taken != 1 {
		t.Fatalf("edit requests = %d (%d passed to the host), want 3 tries and 1 taken", hits, taken)
	}
	if worldHits != 0 {
		t.Fatalf("the joiner asked for the world %d times after a send that worked", worldHits)
	}
	// The host got the block once and numbered it once.
	if edits := room.State(0, 0, "").Edits; len(edits) != 1 || edits[0].X != tx || edits[0].Y != ty || edits[0].Tile != int(jlandPlanks) {
		t.Fatalf("the host recorded %+v, want the one planks edit at %d,%d", edits, tx, ty)
	}
	// The echo comes back on a poll and closes the loop.
	waitJlandRecovery(t, "the host's echo of the edit", host, func() bool {
		return jlandNet.rev == 1 && jlandNet.rev == room.LastRev()
	})
	if err := jlandNet.client.Err(); err != "" {
		t.Fatalf("the session still reports %q after the send went through", err)
	}
}

// TestJlandFailedEditSendResyncsTheWorld: a block change whose send fails on
// every try (three attempts) marks the joiner for a resync. The next poll
// fetches the host's world (trying again after a failed fetch), and the screen
// goes back to the host's copy: the block the host never took is gone, and the
// client settles with no further traffic.
func TestJlandFailedEditSendResyncsTheWorld(t *testing.T) {
	host, room, gate, invite := startJlandRecoveryHost(t, 97)
	g := joinJlandRecovery(t, invite, 13)
	waitJlandRecoveryPresence(t, room, host)

	gate.mu.Lock()
	gate.editBroken = true // every /api/jland/edit answers 500
	gate.worldFail = 1     // the first world fetch is busy too
	gate.mu.Unlock()

	tx, ty := jlandReachCell(t, g)
	hostBefore := host.World.at(tx, ty)
	g.World.set(tx, ty, jlandPlanks)
	jlandNetLocalEdit(tx, ty, jlandPlanks)

	// The resync replaces the screen world with the host's fresh copy.
	waitJlandRecovery(t, "the world resync after the failed send", host, func() bool {
		_, _, _, worldOK := gate.counts()
		return worldOK >= 1 && jlandRT.game != g && jlandRT.game.World.at(tx, ty) == hostBefore
	})
	hits, taken, worldHits, worldOK := gate.counts()
	if hits != 3 || taken != 0 {
		t.Fatalf("edit requests = %d (%d passed to the host), want 3 tries and none taken", hits, taken)
	}
	if worldHits != 2 || worldOK != 1 {
		t.Fatalf("world fetches = %d (%d answered), want 1 failed fetch and 1 good one", worldHits, worldOK)
	}
	if got := room.LastRev(); got != 0 {
		t.Fatalf("the host numbered %d edits, want none: the send never arrived", got)
	}
	if got := host.World.at(tx, ty); got != hostBefore {
		t.Fatalf("the host's world changed at %d,%d: %s", tx, ty, jlandDef(got).Name)
	}
	if got := jlandRT.game.World.at(tx, ty); got != hostBefore {
		t.Fatalf("after the resync the screen still has %s at %d,%d, want the host's %s", jlandDef(got).Name, tx, ty, jlandDef(hostBefore).Name)
	}
	if jlandNet.rev != room.LastRev() {
		t.Fatalf("after the resync the revision is %d, want the host's %d", jlandNet.rev, room.LastRev())
	}
	if err := jlandNet.client.Err(); err != "" {
		t.Fatalf("the session still reports %q after the resync", err)
	}
	// Everything is in step now: no more edit tries, no more fetches.
	deadline := time.Now().Add(450 * time.Millisecond)
	for time.Now().Before(deadline) {
		tickJlandRecovery(host)
		time.Sleep(15 * time.Millisecond)
	}
	if hits, _, worldHits, _ = gate.counts(); hits != 3 || worldHits != 2 {
		t.Fatalf("after the resync the client sent %d edit tries and fetched the world %d times; want no more traffic", hits, worldHits)
	}
}
