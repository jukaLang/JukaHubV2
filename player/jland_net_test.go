package main

// jland_net_test.go — the session's rules and its wire, without a window.
//
// The room is tested directly (presence, the edit log and its ring, chat and
// its throttle) and then through the real HTTP transport, with a client on
// 127.0.0.1: the test plays the host's main loop, taking a joiner's request off
// the queue, applying it and numbering it, and checks that the joiner's next
// poll carries the change.

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestJlandRoomJoinAuthorizeAndFull(t *testing.T) {
	room, hostID := newJlandRoom("Host room", "Ada")
	if hostID == "" {
		t.Fatal("host has no member id")
	}
	if code := room.Code(); !partyCodeValid(code) {
		t.Fatalf("code %q is not a valid session code", code)
	}
	guest, err := room.Join("Bob")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	if err := room.Authorize(room.Code(), guest); err != nil {
		t.Fatalf("authorize a member: %v", err)
	}
	if err := room.Authorize("ZZZZZ", guest); err == nil {
		t.Fatal("a wrong code was accepted")
	}
	if err := room.Authorize(room.Code(), "nobody"); err == nil {
		t.Fatal("an unknown member was accepted")
	}

	for i := 0; i < jlandNetMaxPlayers; i++ {
		if _, err := room.Join(fmt.Sprintf("P%d", i)); err != nil && err != errJlandFull {
			t.Fatalf("join %d: %v", i, err)
		}
	}
	if _, err := room.Join("late"); err != errJlandFull {
		t.Fatalf("join past the limit = %v, want errJlandFull", err)
	}
}

func TestJlandRoomPresenceClampsWhatItIsGiven(t *testing.T) {
	room, hostID := newJlandRoom("Room", "Ada")
	if _, err := room.Join("Bob"); err != nil {
		t.Fatalf("join: %v", err)
	}

	if err := room.Presence(hostID, 1000, -50, 5, 99); err != nil {
		t.Fatalf("presence: %v", err)
	}
	x, y, ok := room.Position(hostID)
	if !ok {
		t.Fatal("the host is not seated")
	}
	if x != 1000 || y != -1 {
		t.Fatalf("position = (%v, %v), want (1000, -1)", x, y)
	}
	players := room.Players()
	if len(players) != 2 {
		t.Fatalf("players = %d, want 2", len(players))
	}
	for _, p := range players {
		if p.ID == hostID {
			if !p.Host {
				t.Error("the host is not marked as the host")
			}
			if p.Facing != 1 {
				t.Errorf("facing = %d, want 1", p.Facing)
			}
			if p.Slot != 0 {
				t.Errorf("slot = %d, want the clamped 0", p.Slot)
			}
		}
	}
	if err := room.Presence("nobody", 0, 0, 0, 0); err != errJlandUnknownMember {
		t.Fatalf("presence for a stranger = %v, want errJlandUnknownMember", err)
	}
}

// TestJlandRoomQuietPlayersDropOutAfterTTL: a player whose device stops
// polling leaves the world and the count after the presence TTL, on the
// player list, the beacon and the poll's state alike, without waiting for a
// new join.
func TestJlandRoomQuietPlayersDropOutAfterTTL(t *testing.T) {
	room, hostID := newJlandRoom("Room", "Ada")
	now := time.Unix(1_700_000_000, 0)
	room.now = func() time.Time { return now }
	guest, err := room.Join("Bob")
	if err != nil {
		t.Fatalf("join: %v", err)
	}

	// Just inside the TTL the guest is still in the world.
	now = now.Add(jlandNetPresenceTTL - time.Second)
	if err := room.Presence(guest, 4, 5, 1, 0); err != nil {
		t.Fatalf("presence: %v", err)
	}
	now = now.Add(jlandNetPresenceTTL - time.Second)
	if n := len(room.Players()); n != 2 {
		t.Fatalf("players at the edge of the TTL = %d, want 2", n)
	}

	// Past the TTL with no poll, the guest is gone everywhere.
	now = now.Add(2 * time.Second)
	if n := len(room.Players()); n != 1 {
		t.Fatalf("players after the TTL = %d, want the host alone", n)
	}
	if n := room.BeaconInfo(8320).Players; n != 1 {
		t.Fatalf("beacon players after the TTL = %d, want 1", n)
	}
	if state := room.State(0, 0, hostID); len(state.Players) != 1 {
		t.Fatalf("state players after the TTL = %+v, want the host alone", state.Players)
	}
	if err := room.Authorize(room.Code(), guest); err != errJlandUnknownMember {
		t.Fatalf("authorize a quiet guest after the TTL = %v, want errJlandUnknownMember", err)
	}
	if _, err := room.Join("Eve"); err != nil {
		t.Fatalf("a new join after the TTL: %v", err)
	}
}

func TestJlandRoomEditsAreNumberedAndCapped(t *testing.T) {
	room, _ := newJlandRoom("Room", "Ada")
	rev := room.RecordEdits([]jlandEdit{{X: 1, Y: 2, Tile: int(jlandPlanks)}})
	if rev != 1 {
		t.Fatalf("first rev = %d, want 1", rev)
	}
	room.RecordEdits([]jlandEdit{{X: 3, Y: 4, Tile: 0}, {X: 5, Y: 6, Tile: int(jlandBrick)}})

	state := room.State(0, 0, "")
	if len(state.Edits) != 3 {
		t.Fatalf("edits for a new client = %d, want 3", len(state.Edits))
	}
	if state.Edits[0].Rev != 1 || state.Edits[2].Rev != 3 {
		t.Fatalf("revisions = %d..%d, want 1..3", state.Edits[0].Rev, state.Edits[2].Rev)
	}
	if got := room.State(2, 0, ""); len(got.Edits) != 1 || got.Edits[0].Rev != 3 {
		t.Fatalf("edits after rev 2 = %+v, want only rev 3", got.Edits)
	}

	// More than the ring keeps: the oldest are dropped and FirstRev moves, so
	// a client that old knows to load the world again.
	bulk := make([]jlandEdit, jlandNetEditRing+5)
	for i := range bulk {
		bulk[i] = jlandEdit{X: i % 16, Y: i % 8, Tile: int(jlandStone)}
	}
	room.RecordEdits(bulk)
	st := room.State(0, 0, "")
	if len(st.Edits) != jlandNetEditRing {
		t.Fatalf("ring holds %d edits, want %d", len(st.Edits), jlandNetEditRing)
	}
	if st.FirstRev <= 1 {
		t.Fatalf("FirstRev = %d, want the ring's oldest", st.FirstRev)
	}
	if st.FirstRev <= 4 {
		t.Fatalf("FirstRev = %d, want it past the trimmed edits", st.FirstRev)
	}
}

func TestJlandRoomChatSanitisesAndThrottles(t *testing.T) {
	room, hostID := newJlandRoom("Room", "Ada")
	if err := room.Say(hostID, "   hello\t\nworld  "); err != nil {
		t.Fatalf("say: %v", err)
	}
	if err := room.Say(hostID, "too soon"); err != errJlandTooFast {
		t.Fatalf("second message in the same instant = %v, want errJlandTooFast", err)
	}
	if err := room.Say(hostID, "   "); err == nil {
		t.Fatal("an empty message was taken")
	}
	lines, next := room.ChatLog(0)
	if len(lines) != 1 {
		t.Fatalf("chat lines = %d, want 1", len(lines))
	}
	if lines[0].Text != "hello world" {
		t.Fatalf("text = %q, want the control characters gone", lines[0].Text)
	}
	if lines[0].Name != "Ada" {
		t.Fatalf("name = %q, want the sender's", lines[0].Name)
	}
	again, sameNext := room.ChatLog(next)
	if len(again) != 0 || sameNext != next {
		t.Fatalf("ChatLog past the end = %v / %d, want nothing", again, sameNext)
	}

	long := strings.Repeat("a", jlandNetChatLimit*2)
	room.now = func() time.Time { return time.Now().Add(5 * time.Second) }
	if err := room.Say(hostID, long); err != nil {
		t.Fatalf("say a long message: %v", err)
	}
	lines, _ = room.ChatLog(next)
	if len(lines) != 1 || len([]rune(lines[0].Text)) != jlandNetChatLimit {
		t.Fatalf("a long message was not cut to %d characters", jlandNetChatLimit)
	}
}

func TestJlandParseInvite(t *testing.T) {
	cases := []struct {
		in      string
		base    string
		code    string
		wantErr bool
	}{
		{in: "192.168.1.5:8320 ABCD2", base: "http://192.168.1.5:8320", code: "ABCD2"},
		{in: "192.168.1.5 abcd2", base: "http://192.168.1.5:8320", code: "ABCD2"},
		{in: "ABCD2", code: "ABCD2"},
		{in: "192.168.1.5", base: "http://192.168.1.5:8320"},
		{in: "http://192.168.1.5:9000 ABCD2", base: "http://192.168.1.5:9000", code: "ABCD2"},
		{in: "http://example.com:80 ABCD2", wantErr: true},
		{in: "192.168.1.5 ABCD", wantErr: true},
		{in: "", wantErr: true},
	}
	for _, tc := range cases {
		base, code, err := jlandParseInvite(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("%q was accepted as %q %q", tc.in, base, code)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", tc.in, err)
			continue
		}
		if base != tc.base || code != tc.code {
			t.Errorf("%q = %q %q, want %q %q", tc.in, base, code, tc.base, tc.code)
		}
	}
}

func TestJlandParseBeacon(t *testing.T) {
	from := &net.UDPAddr{IP: net.ParseIP("192.168.1.44"), Port: 51000}
	good := []byte(`{"v":1,"app":"JukaHub","code":"ABCD2","room":"Living room","host":"Ada","port":8320,"players":3}`)
	room, ok := jlandParseBeacon(good, from)
	if !ok {
		t.Fatal("a valid reply was refused")
	}
	if room.Addr != "192.168.1.44:8320" || room.Code != "ABCD2" || room.Players != 3 {
		t.Fatalf("reply read as %+v", room)
	}
	if room.Invite() != "192.168.1.44:8320 ABCD2" {
		t.Fatalf("invite = %q", room.Invite())
	}

	for _, payload := range []string{
		`{"v":2,"app":"JukaHub","code":"ABCD2","port":8320}`,
		`{"v":1,"app":"Other","code":"ABCD2","port":8320}`,
		`{"v":1,"app":"JukaHub","code":"ABC","port":8320}`,
		`{"v":1,"app":"JukaHub","code":"ABCD2","port":0}`,
		`not json`,
	} {
		if _, ok := jlandParseBeacon([]byte(payload), from); ok {
			t.Errorf("%s was accepted", payload)
		}
	}
	if _, ok := jlandParseBeacon(good, nil); ok {
		t.Error("a reply with no sender was accepted")
	}
}

func TestJlandGameFromNetWorld(t *testing.T) {
	source := newJlandGame(4242)
	world := source.netWorldOf()
	if world == nil {
		t.Fatal("no snapshot")
	}
	if world.Protocol != jlandNetProtocol || len(world.Tiles) != jlandWorldW*jlandWorldH {
		t.Fatalf("snapshot = protocol %d, %d tiles", world.Protocol, len(world.Tiles))
	}
	joined := jlandGameFromNetWorld(world)
	if joined == nil {
		t.Fatal("the snapshot was refused")
	}
	if joined.World.W != source.World.W || joined.World.H != source.World.H {
		t.Fatalf("world size = %dx%d", joined.World.W, joined.World.H)
	}
	for i := range world.Tiles {
		if joined.World.Tiles[i] != source.World.Tiles[i] {
			t.Fatalf("tile %d differs after the round trip", i)
		}
	}
	bad := *world
	bad.W = world.W + 1
	if jlandGameFromNetWorld(&bad) != nil {
		t.Fatal("a snapshot with the wrong size was accepted")
	}
	bad = *world
	bad.Protocol = 99
	if jlandGameFromNetWorld(&bad) != nil {
		t.Fatal("a snapshot from another version was accepted")
	}
}

func TestJlandHostApplyChecksReachAndRecords(t *testing.T) {
	game := newJlandGame(7)
	room, _ := newJlandRoom("Room", "Ada")
	guest, err := room.Join("Bob")
	if err != nil {
		t.Fatal(err)
	}
	// A cell the player can reach, and one across the world. Presence and an
	// edit request carry the feet position in pixels.
	nearX, nearY := jlandReachCell(t, game)
	near := jlandEdit{X: nearX, Y: nearY, Tile: int(jlandBrick)}
	far := jlandEdit{X: 1, Y: 1, Tile: int(jlandBrick)}
	jlandNetHostApply(game, jlandEditReq{room: room, member: guest, x: game.P.X, y: game.P.Y, edits: []jlandEdit{near, far}})

	if got := game.World.at(near.X, near.Y); got != jlandBrick {
		t.Fatalf("the reachable block = %v, want brick", got)
	}
	if got := game.World.at(far.X, far.Y); got == jlandBrick {
		t.Fatal("a block out of reach was placed")
	}
	state := room.State(0, 0, guest)
	if len(state.Edits) != 1 || state.Edits[0].Rev != 1 {
		t.Fatalf("recorded edits = %+v, want the one accepted", state.Edits)
	}
	if state.Rejected == 0 {
		t.Fatal("the refused block was not counted")
	}
	if again := room.State(0, 0, guest); again.Rejected != 0 {
		t.Fatal("the refusal count was not cleared after it was read")
	}

	// Breaking follows the same reach rule.
	jlandNetHostApply(game, jlandEditReq{room: room, member: guest, x: game.P.X, y: game.P.Y,
		edits: []jlandEdit{{X: near.X, Y: near.Y, Tile: 0}}})
	if got := game.World.at(near.X, near.Y); got != jlandAir {
		t.Fatalf("the broken block = %v, want air", got)
	}
}

// TestJlandHostApplyUsesBuildReachForPlacesOnly: the host accepts a joiner's
// placement within the longer building reach, but still refuses to break that
// same far cell from the same position.
func TestJlandHostApplyUsesBuildReachForPlacesOnly(t *testing.T) {
	game := flatJland(54, 40)
	room, _ := newJlandRoom("Room", "Ada")
	guest, err := room.Join("Bob")
	if err != nil {
		t.Fatal(err)
	}
	tx, ty := 27, 38
	if jlandInReachOf(game.P.X, game.P.Y, tx, ty) {
		t.Fatalf("%d,%d should be beyond the old reach", tx, ty)
	}
	if !jlandInBuildReachOf(game.P.X, game.P.Y, tx, ty) {
		t.Fatalf("%d,%d should be within the building reach", tx, ty)
	}
	jlandNetHostApply(game, jlandEditReq{room: room, member: guest, x: game.P.X, y: game.P.Y,
		edits: []jlandEdit{{X: tx, Y: ty, Tile: int(jlandBrick)}}})
	if got := game.World.at(tx, ty); got != jlandBrick {
		t.Fatalf("the far placed block = %s, want Brick", jlandDef(got).Name)
	}
	jlandNetHostApply(game, jlandEditReq{room: room, member: guest, x: game.P.X, y: game.P.Y,
		edits: []jlandEdit{{X: tx, Y: ty, Tile: 0}}})
	if got := game.World.at(tx, ty); got != jlandBrick {
		t.Fatalf("a far break changed the block to %s, want Brick kept", jlandDef(got).Name)
	}
	if state := room.State(0, 0, guest); state.Rejected == 0 {
		t.Fatal("the far break was not counted as rejected")
	}
}

// jlandReachCell is a cell of the player's own body: air they can replace and
// close enough that the reach rule allows it.
func jlandReachCell(t *testing.T, g *jlandGame) (int, int) {
	t.Helper()
	bx, by := int(g.P.X), int(g.P.Y)
	for dy := -2; dy <= 0; dy++ {
		for dx := -1; dx <= 1; dx++ {
			x, y := bx+dx, by+dy
			if !g.World.in(x, y) || !jlandDef(g.World.at(x, y)).Replace {
				continue
			}
			if jlandInReachOf(g.P.X, g.P.Y, x, y) {
				return x, y
			}
		}
	}
	t.Fatalf("no reachable air cell around the player at (%v, %v)", g.P.X, g.P.Y)
	return 0, 0
}

// ── The wire ─────────────────────────────────────────────────────────────

func jlandWaitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestJlandSessionOverHTTP(t *testing.T) {
	game := newJlandGame(99)
	room, hostID := newJlandRoom("Living room", "Ada")
	room.PublishWorld(game.netWorldOf())
	srv := newJlandServer(room)
	oldAddr := jlandServerListenAddr
	jlandServerListenAddr = "127.0.0.1:0"
	defer func() { jlandServerListenAddr = oldAddr }()
	if err := srv.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer srv.Stop()

	base := fmt.Sprintf("http://127.0.0.1:%d", srv.Port())
	code := room.Code()

	if _, err := newJlandClient(base, "ZZZZZ", "").Join("Eve"); err == nil {
		t.Fatal("a wrong code was let in")
	}
	client := newJlandClient(base, code, "")
	defer client.Close()
	reply, err := client.Join("Bob")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	if reply.World.Protocol != jlandNetProtocol || reply.World.W != game.World.W {
		t.Fatalf("joined world = protocol %d, %dx%d", reply.World.Protocol, reply.World.W, reply.World.H)
	}
	if len(reply.State.Players) != 2 {
		t.Fatalf("players at join = %d, want 2", len(reply.State.Players))
	}

	// Presence travels on the poll, and is what the host measures reach from.
	client.Poll(game.P.X, game.P.Y, -1, 2)
	select {
	case <-client.updates:
	case <-time.After(3 * time.Second):
		t.Fatal("no state answer")
	}
	px, py, _ := room.Position(reply.MemberID)
	if px != game.P.X || py != game.P.Y {
		t.Fatalf("presence = (%v, %v), want (%v, %v)", px, py, game.P.X, game.P.Y)
	}

	// A block change: the test plays the host's loop.
	tx, ty := jlandReachCell(t, game)
	client.SendEdits([]jlandEdit{{X: tx, Y: ty, Tile: int(jlandPlanks)}})
	var req jlandEditReq
	select {
	case req = <-jlandRemoteEdits:
	case <-time.After(3 * time.Second):
		t.Fatal("the edit never reached the host's queue")
	}
	jlandNetHostApply(game, req)
	if got := game.World.at(tx, ty); got != jlandPlanks {
		t.Fatalf("the host's world = %v at the edit, want planks", got)
	}

	// The joiner's next poll carries it back.
	client.Poll(game.P.X, game.P.Y, -1, 2)
	var state jlandNetState
	select {
	case up := <-client.updates:
		state = up.state
	case <-time.After(3 * time.Second):
		t.Fatal("no state after the edit")
	}
	if len(state.Edits) == 0 || state.Edits[len(state.Edits)-1].Tile != int(jlandPlanks) {
		t.Fatalf("edits in the poll = %+v, want the planks", state.Edits)
	}

	// Chat: a joiner's message is in the room's log and comes back to everyone.
	client.SendChat("hello from the sofa")
	jlandWaitFor(t, "the chat line", func() bool {
		lines, _ := room.ChatLog(0)
		for _, line := range lines {
			if line.Text == "hello from the sofa" && line.Name == "Bob" {
				return true
			}
		}
		return false
	})
	client.Poll(game.P.X, game.P.Y, -1, 2)
	select {
	case up := <-client.updates:
		if len(up.state.Chat) == 0 {
			t.Fatal("the poll carried no chat")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no state after the chat")
	}

	// Leaving takes the member out at once.
	room.Leave(reply.MemberID)
	if len(room.Players()) != 1 {
		t.Fatalf("players after leaving = %d, want the host alone", len(room.Players()))
	}

	// The host's own chat is in the same log, with the host's name.
	if err := room.Say(hostID, "welcome!"); err != nil {
		t.Fatalf("host chat: %v", err)
	}
}

func TestJlandBeaconAnswersAScan(t *testing.T) {
	room, _ := newJlandRoom("Beacon room", "Ada")
	oldListen, oldTargets := jlandBeaconListenAddr, jlandDiscoveryTargetsOverride
	jlandBeaconListenAddr = "127.0.0.1:0"
	defer func() { jlandBeaconListenAddr, jlandDiscoveryTargetsOverride = oldListen, oldTargets }()
	beacon, err := startJlandBeacon(func() (jlandNetBeaconInfo, bool) {
		return room.BeaconInfo(8320), true
	})
	if err != nil {
		t.Fatalf("beacon: %v", err)
	}
	defer beacon.Stop()
	addr := beacon.conn.LocalAddr().(*net.UDPAddr)
	jlandDiscoveryTargetsOverride = []string{addr.String()}

	rooms, err := jlandDiscoverOnce(t.Context(), 800*time.Millisecond)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(rooms) != 1 {
		t.Fatalf("scan found %d sessions, want 1", len(rooms))
	}
	if rooms[0].Code != room.Code() || rooms[0].Room != "Beacon room" {
		t.Fatalf("scan found %+v", rooms[0])
	}
	if rooms[0].Addr != fmt.Sprintf("127.0.0.1:%d", 8320) {
		t.Fatalf("address = %q, want the advertised port on the sender's address", rooms[0].Addr)
	}
}
