package main

// jland_session.go — the live JukaLand session on this device.
//
// The session is the glue between a room (or a joined host) and the game: it
// polls at a fixed pace, applies what came back on the main loop, sends the
// local player's presses to the host, mirrors the chat to the community
// (Discord) channel when that switch is on, and puts the joiner's own world
// back when the session ends.
//
// Nothing here blocks a frame. Polls, edits and chat run on the client's
// goroutines; this file only reads what has already arrived. The host's world
// is changed by one piece of code only — the main loop — which is why a joiner
// cannot edit it directly.

import (
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlandNetSession is this device's session state. The main thread owns it;
// the client and the room have their own mutexes for what handlers read.
type jlandNetSession struct {
	server *jlandServer
	beacon *jlandBeacon
	client *jlandClient
	room   *jlandRoom

	hosting bool
	// relay is the room this device hosts on an internet relay (nil on the
	// LAN path and for a joiner); relayURL is the relay a session went
	// through, for the sheet's hint.
	relay    *jlandRelayHost
	relayURL string
	// ownRelay is true when that relay runs on this device, published by its
	// Tailscale funnel (jland_internet.go): the invite then carries its
	// address, and leaving the world closes it.
	ownRelay bool
	hostID   string
	memberID string
	name     string
	code     string
	roomName string
	invite   string
	hostAddr string

	players []jlandNetPlayer
	// who is everyone already seen in the world, by member ID, so a friend
	// walking in is announced once. whoSet keeps a session's first list quiet:
	// the people already there did not just arrive.
	who     map[string]string
	whoSet  bool
	chat    []jlandChatLine
	feed    []jlandChatLine
	pending []jlandChatLine
	// bubbles are the recent lines shown above their speaker's character.
	bubbles []jlandChatBubble

	rev      int
	chatSeen int
	err      string

	// localWorld is the world the joiner was playing before joining; leaving
	// puts it back.
	localWorld *JukaLandState

	// bridgeDiscord mirrors what is said in the session into the community
	// (Discord) channel, and shows what the channel says back.
	bridgeDiscord bool

	lastPoll     time.Time
	lastPresence time.Time
	lastPublish  time.Time
	lastFeed     time.Time
	lastList     time.Time
	lastChat     uint64

	discordAt    time.Time
	discordCache []jlandChatLine

	// otherScratch is the slice otherPlayers builds its answer in, reused so
	// a frame's three calls do not hand the GC three fresh slices. Callers
	// read the answer at once and never hold it past the next call.
	otherScratch []jlandNetPlayer

	// smooth holds each other player's drawn position, eased toward where the
	// network last said they were so a twenty-a-second update still walks
	// smoothly at the screen's frame rate. Main thread.
	smooth     map[string]jlandNetPlayer
	smoothSeen map[string]bool
}

var jlandNet jlandNetSession

const (
	jlandBubbleLife = 5 * time.Second
	jlandBubbleFade = 500 * time.Millisecond
	jlandBubbleMax  = 8
)

// jlandChatBubble is one recent line shown in a speech bubble above the
// character who said it. The main thread owns the list with the rest of the
// session state.
type jlandChatBubble struct {
	Member string
	Name   string
	Text   string
	Until  time.Time
}

func jlandBubbleName(name string) string {
	return partyCleanLabel(strings.Join(strings.Fields(name), " "), jlandChatNameLimit)
}

// jlandBubbleSameSpeaker reports whether a bubble and a character are the same
// player. Member IDs decide when both sides have one; otherwise the cleaned
// display name does, for hosts that do not send IDs.
func jlandBubbleSameSpeaker(am, an, bm, bn string) bool {
	if am != "" && bm != "" {
		return am == bm
	}
	return an == bn
}

// jlandNetShowBubble puts a line above its speaker's character for a few
// seconds. A newer line from the same speaker replaces the old one.
func jlandNetShowBubble(member, name, text string) {
	if !jlandNet.active() && !jlandCloudSharedActive() {
		return
	}
	name = jlandBubbleName(name)
	text = partyCleanLabel(strings.Join(strings.Fields(text), " "), jlandNetChatLimit)
	if name == "" || text == "" {
		return
	}
	now := time.Now()
	keep := jlandNet.bubbles[:0]
	for _, b := range jlandNet.bubbles {
		if b.Until.After(now) && !jlandBubbleSameSpeaker(b.Member, b.Name, member, name) {
			keep = append(keep, b)
		}
	}
	jlandNet.bubbles = append(keep, jlandChatBubble{
		Member: member,
		Name:   name,
		Text:   text,
		Until:  now.Add(jlandBubbleLife),
	})
	if len(jlandNet.bubbles) > jlandBubbleMax {
		jlandNet.bubbles = append([]jlandChatBubble(nil), jlandNet.bubbles[len(jlandNet.bubbles)-jlandBubbleMax:]...)
	}
}

// active reports whether this device is in a session, hosting or joined.
func (s *jlandNetSession) active() bool { return s.client != nil || s.room != nil }

// jlandNetNoteErr records the session's connection error for the sheet and the
// toast, and asks the sheet to rebuild when a Connection or Reconnect row must
// appear or go away. The same error twice does nothing.
func jlandNetNoteErr(err string) {
	err = strings.TrimSpace(err)
	if err == jlandNet.err {
		return
	}
	had := jlandNet.err != ""
	jlandNet.err = err
	jlandUI.rowSig = ""
	jlandUI.rowsAt = 0
	switch {
	case err != "" && !had:
		ShowToast("Session: "+err, ToastKindWarning)
	case err == "" && had:
		ShowToast("Session connection is back", ToastKindSuccess)
	}
}

// feedLines is the chat as the game draws it: the session's own lines and the
// community channel's, oldest first.
func (s *jlandNetSession) feedLines() []jlandChatLine { return s.feed }

// players is a copy of everyone in the session, the host first, plus anyone
// else standing in the same world through the community presence table. A
// session player wins when both know the same person.
func (s *jlandNetSession) otherPlayers() []jlandNetPlayer {
	out := s.otherScratch[:0]
	if len(s.players) > 0 {
		for _, p := range s.players {
			if p.ID == s.memberID {
				continue
			}
			out = append(out, p)
		}
	}
	for _, p := range jlandCloudPlayers() {
		dup := false
		for _, q := range out {
			if p.Name != "" && strings.EqualFold(p.Name, q.Name) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, p)
		}
	}
	s.otherScratch = out
	return out
}

// jlandNetSmoothStep eases the drawn position of every other player toward
// the position the network last reported. A jump of more than a few tiles
// (a teleport, a respawn or a rejoin) snaps instead of sliding across the
// world. Main thread, once a frame.
func jlandNetSmoothStep(dt float64) {
	if dt <= 0 {
		return
	}
	if len(jlandNet.players) == 0 && !jlandCloudSharedActive() {
		if len(jlandNet.smooth) > 0 {
			jlandNet.smooth = nil
		}
		return
	}
	players := jlandNet.otherPlayers()
	if len(players) == 0 {
		jlandNet.smooth = nil
		return
	}
	if jlandNet.smooth == nil {
		jlandNet.smooth = make(map[string]jlandNetPlayer, len(players))
	}
	if jlandNet.smoothSeen == nil {
		jlandNet.smoothSeen = make(map[string]bool, len(players))
	}
	clear(jlandNet.smoothSeen)
	k := 1 - math.Exp(-dt*18)
	for _, p := range players {
		jlandNet.smoothSeen[p.ID] = true
		cur, ok := jlandNet.smooth[p.ID]
		if !ok || math.Abs(p.X-cur.X) > 6 || math.Abs(p.Y-cur.Y) > 6 {
			cur = p
		} else {
			cur.X += (p.X - cur.X) * k
			cur.Y += (p.Y - cur.Y) * k
			cur.ID, cur.Name, cur.Facing = p.ID, p.Name, p.Facing
		}
		jlandNet.smooth[p.ID] = cur
	}
	for id := range jlandNet.smooth {
		if !jlandNet.smoothSeen[id] {
			delete(jlandNet.smooth, id)
		}
	}
}

// smoothXY is where a remote player is drawn right now.
func (s *jlandNetSession) smoothXY(p jlandNetPlayer) (float64, float64) {
	if cur, ok := s.smooth[p.ID]; ok {
		return cur.X, cur.Y
	}
	return p.X, p.Y
}

// ── Starting and stopping ────────────────────────────────────────────────

// jlandNetHost makes this device the world's host. The host's own world is the
// session's world, so friends build in the same world the device saves. When
// this device can publish a relay of its own (Tailscale Funnel, the same
// tunnel Screen Share uses) the session goes over the internet, so a friend
// in another home needs nothing but the invite; otherwise it stays on the
// local network.
func jlandNetHost(config *Config) error {
	if relay := jlandRelayConfigured(config); relay != "" {
		return jlandNetHostWith(config, "")
	}
	if jlandInternetPossible() {
		if err := jlandNetHostInternet(config); err == nil {
			return nil
		}
	}
	return jlandNetHostWith(config, "")
}

// jlandNetHostWith hosts the world on relayOverride, or on the relay this
// device has set when it is empty.
func jlandNetHostWith(config *Config, relayOverride string) error {
	jlandNetLeave()
	g := jlandSession()
	if g == nil || g.World == nil {
		return errors.New("there is no world to share yet")
	}
	name := jlandDeviceName(config)
	room, hostID := newJlandRoom(name, name)
	srv := newJlandServer(room)
	var beacon *jlandBeacon
	relayURL := jlandRelayConfigured(config)
	own := false
	if relayOverride != "" {
		relayURL, own = relayOverride, true
	}
	var relay *jlandRelayHost
	if relayURL != "" {
		// Internet: both devices reach a relay, so neither needs a public
		// address (jland_relay.go).
		h, err := startJlandRelayHost(relayURL, srv)
		if err != nil {
			return errors.New("could not start the internet session — " + jlandShortError(err))
		}
		relay = h
	} else {
		if err := srv.Start(); err != nil {
			return errors.New("could not start the session — " + jlandShortError(err))
		}
		// Discovery is best effort: another process may hold the UDP port, and
		// the invite still works by address and code without it.
		b, err := startJlandBeacon(func() (jlandNetBeaconInfo, bool) {
			return room.BeaconInfo(srv.Port()), true
		})
		if err != nil {
			logPatch("[jland] discovery beacon unavailable: %v", err)
		} else {
			beacon = b
		}
	}
	code, roomName := room.CodeName()
	if relay != nil {
		code = relay.Code()
	}
	jlandNet.server, jlandNet.room, jlandNet.beacon = srv, room, beacon
	jlandNet.relay, jlandNet.relayURL = relay, relayURL
	jlandNet.ownRelay = own
	jlandNet.hosting = true
	jlandNet.hostID, jlandNet.memberID, jlandNet.name = hostID, hostID, name
	jlandNet.code, jlandNet.roomName = code, roomName
	jlandNet.invite = srv.Invite()
	if relay != nil {
		// A friend needs the code, and their own relay setting is where they
		// reach the room from — unless this device runs the relay, and then
		// the invite carries the address too (jland_internet.go).
		jlandNet.invite = code
		if own {
			jlandNet.invite = relayURL + " " + code
		}
	}
	jlandNet.hostAddr = jlandNet.invite
	jlandNet.err = ""
	jlandNetSetDiscord(true)
	jlandNet.players = room.Players()
	jlandNet.chat, jlandNet.feed, jlandNet.pending = nil, nil, nil
	jlandNet.bubbles = nil
	jlandNet.chatSeen = 0
	jlandNet.lastChat = sdl.GetTicks64()
	jlandNetNotePlayers(jlandNet.players)
	// A new session always starts with the chat feed shown, even if it was
	// hidden in an earlier one.
	jlandUI.chatHidden = false
	jlandNetPublishWorld(g)
	return nil
}

// jlandNetJoin joins a session from an invite ("address code", or a bare code
// looked up among the sessions on this Wi-Fi) and replaces the screen's world
// with the host's.
func jlandNetJoin(config *Config, invite string) error {
	// A relay is a third way to know where a code lives: with one set, a bare
	// code is looked up there (jland_relay.go) rather than on the LAN.
	relayURL := jlandRelayConfigured(config)
	// A host that runs its own relay hands out its address as well as the code
	// (jland_internet.go): that address is the relay for this join, with no
	// setting to enter here.
	if relay, rcode, ok := jlandRelayInvite(invite); ok {
		relayURL = relay
		invite = rcode
	}
	baseURL, code, err := jlandParseInvite(invite)
	if err != nil {
		return err
	}
	if code == "" {
		return errors.New("the invite is missing its code")
	}
	if baseURL == "" && relayURL == "" {
		near, ok := jlandNearbyByCode(code)
		if !ok {
			return errors.New("no session " + code + " is listed nearby — enter its address too")
		}
		baseURL, err = jlandNormalizeBase(near.Addr)
		if err != nil {
			return err
		}
	}
	jlandNetLeave()
	name := jlandDeviceName(config)
	var client *jlandClient
	if baseURL == "" && relayURL != "" {
		// Internet: the code names a room on the relay (jland_relay.go).
		client = jlandNewRelayClient(relayURL, code)
	} else {
		client = newJlandClient(baseURL, code, "")
	}
	reply, err := client.Join(name)
	if err != nil {
		client.Close()
		return err
	}
	next := jlandGameFromNetWorld(&reply.World)
	if next == nil {
		client.Close()
		return errors.New("the host's world is not one this build can play")
	}
	if prev := jlandSession(); prev != nil {
		jlandNet.localWorld = prev.snapshot()
	}
	jlandNetInstallWorld(next)
	jlandNet.client = client
	jlandNet.hosting = false
	jlandNet.memberID, jlandNet.name = reply.MemberID, name
	jlandNet.code, jlandNet.roomName = code, reply.State.Room
	jlandNet.hostAddr = reply.State.HostAddr
	jlandNet.invite = strings.TrimSpace(baseURL + " " + code)
	if baseURL == "" && relayURL != "" {
		// Join again needs the relay as well as the code.
		jlandNet.invite = relayURL + " " + code
	}
	jlandRT.lastPlayerSync = 0
	jlandRT.lastCloudSync = 0
	jlandCloudClear()
	jlandNet.relayURL = relayURL
	jlandNet.rev = reply.World.Rev
	jlandNet.chatSeen = reply.State.NextChat - 1
	jlandNet.players = reply.State.Players
	jlandNet.chat = append([]jlandChatLine(nil), reply.State.Chat...)
	jlandNet.pending = nil
	jlandNet.bubbles = nil
	jlandNetNotePlayers(jlandNet.players)
	jlandNet.err = ""
	jlandNetSetDiscord(true)
	jlandNet.lastChat = sdl.GetTicks64()
	// A new session always starts with the chat feed shown (see jlandNetHostWith).
	jlandUI.chatHidden = false
	jlandRememberInvite(jlandNet.invite)
	jlandNetRebuildFeed()
	return nil
}

// jlandNetReconnect joins the session this device is in again with the same
// invite, keeping the joiner's own world aside as it was. It is for when the
// host restarted or quietly dropped this device after a pause, and it never
// replaces the screen's world unless the join works.
func jlandNetReconnect(config *Config) error {
	if jlandNet.client == nil {
		return errors.New("not in a session")
	}
	invite := strings.TrimSpace(jlandNet.invite)
	if invite == "" {
		return errors.New("there is no session invite to join again")
	}
	relayURL := jlandRelayConfigured(config)
	if relay, rcode, ok := jlandRelayInvite(invite); ok {
		relayURL = relay
		invite = rcode
	}
	baseURL, code, err := jlandParseInvite(invite)
	if err != nil {
		return err
	}
	if code == "" {
		return errors.New("the invite is missing its code")
	}
	if baseURL == "" && relayURL == "" {
		near, ok := jlandNearbyByCode(code)
		if !ok {
			return errors.New("no session " + code + " is listed nearby — enter its address too")
		}
		baseURL, err = jlandNormalizeBase(near.Addr)
		if err != nil {
			return err
		}
	}
	name := jlandDeviceName(config)
	var client *jlandClient
	if baseURL == "" && relayURL != "" {
		client = jlandNewRelayClient(relayURL, code)
	} else {
		client = newJlandClient(baseURL, code, "")
	}
	reply, err := client.Join(name)
	if err != nil {
		client.Close()
		return err
	}
	next := jlandGameFromNetWorld(&reply.World)
	if next == nil {
		client.Close()
		return errors.New("the host's world is not one this build can play")
	}
	// Keep the player where they stand if the fresh world has room there.
	if g := jlandRT.game; g != nil && g.World != nil && next.World != nil {
		x, y := g.P.X, g.P.Y
		if x > 0 && !next.World.boxHits(x, y) {
			next.P.X, next.P.Y, next.P.OnGround = x, y, false
		}
	}
	old := jlandNet.client
	jlandNet.client = client
	jlandNet.hosting = false
	jlandNet.memberID, jlandNet.name = reply.MemberID, name
	jlandNet.code, jlandNet.roomName = code, reply.State.Room
	jlandNet.hostAddr = reply.State.HostAddr
	if baseURL == "" && relayURL != "" {
		jlandNet.invite = relayURL + " " + code
	} else {
		jlandNet.invite = strings.TrimSpace(baseURL + " " + code)
	}
	jlandNet.relayURL = relayURL
	jlandNet.rev = reply.World.Rev
	jlandNet.chatSeen = reply.State.NextChat - 1
	jlandNet.players = reply.State.Players
	jlandNet.chat = append([]jlandChatLine(nil), reply.State.Chat...)
	jlandNet.pending = nil
	jlandNet.bubbles = nil
	jlandNetNotePlayers(jlandNet.players)
	jlandNet.err = ""
	jlandNet.lastPoll = time.Time{}
	jlandNet.lastFeed = time.Time{}
	jlandRT.lastPlayerSync = 0
	jlandRT.lastCloudSync = 0
	jlandCloudClear()
	jlandNetSetDiscord(true)
	jlandUI.rowSig = ""
	jlandUI.rowsAt = 0
	jlandNetInstallWorld(next)
	jlandRememberInvite(jlandNet.invite)
	jlandNetRebuildFeed()
	if old != nil {
		old.Close()
	}
	return nil
}

// ── Being able to come back ────────────────────────────────────────

// jlandInviteKey is where the last session this device joined is kept, so the
// sheet can offer it again after a restart. A Wi-Fi that filters broadcasts
// leaves typing the address as the only way in, and that address should not
// have to be typed twice.
const jlandInviteKey = "jland_invite"

var (
	// jlandJoinedInvite is the last session this device joined successfully.
	jlandJoinedInvite string
	// jlandFailedInvite is the invite of the last join that did not work, so
	// the sheet can offer one press to try exactly that again.
	jlandFailedInvite string
)

// jlandRememberInvite records a join that worked and forgets a failed one.
func jlandRememberInvite(invite string) {
	invite = strings.TrimSpace(invite)
	if invite == "" {
		return
	}
	jlandJoinedInvite = invite
	jlandFailedInvite = ""
	if appConfig != nil {
		// setStoreString hands the change to the debounced settings writer, so
		// it survives a restart (and writes nothing while the suite runs).
		setStoreString(appConfig, jlandInviteKey, invite)
	}
}

// jlandSavedInvite is the session to offer as "Join again": this run's join,
// else the one the settings kept.
func jlandSavedInvite() string {
	if v := strings.TrimSpace(jlandJoinedInvite); v != "" {
		return v
	}
	if appConfig == nil {
		return ""
	}
	if v, ok := customString(appConfig.Variables.Custom, jlandInviteKey); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

// jlandNoteJoinFailure remembers what to try again and asks the sheet to
// rebuild, so the row is there the moment the failure is.
func jlandNoteJoinFailure(invite string) {
	jlandFailedInvite = strings.TrimSpace(invite)
	jlandUI.rowSig = ""
	jlandUI.rowsAt = 0
}

// jlandNetLeave ends the session: a host stops listening, a joiner says
// goodbye, and the joiner's own world comes back.
func jlandNetLeave() {
	client, srv, beacon := jlandNet.client, jlandNet.server, jlandNet.beacon
	relay := jlandNet.relay
	local := jlandNet.localWorld
	own := jlandNet.ownRelay
	jlandNet.client, jlandNet.server, jlandNet.beacon, jlandNet.room = nil, nil, nil, nil
	jlandNet.relay, jlandNet.relayURL, jlandNet.ownRelay = nil, "", false
	jlandNet.hosting = false
	jlandNet.hostID, jlandNet.memberID, jlandNet.code, jlandNet.roomName = "", "", "", ""
	jlandNet.invite, jlandNet.hostAddr = "", ""
	jlandNet.players, jlandNet.chat, jlandNet.feed, jlandNet.pending = nil, nil, nil, nil
	jlandNet.bubbles = nil
	jlandNet.smooth, jlandNet.smoothSeen = nil, nil
	jlandCloudClear()
	jlandNet.rev, jlandNet.chatSeen = 0, 0
	jlandNet.who, jlandNet.whoSet = nil, false
	jlandNet.err = ""
	jlandNet.localWorld = nil
	jlandStopDiscovery()
	if client != nil {
		client.Close()
	}
	if beacon != nil {
		beacon.Stop()
	}
	if srv != nil {
		srv.Stop()
	}
	if relay != nil {
		relay.Stop()
	}
	if own {
		// The funnel this device opened for its own relay closes with it,
		// without holding up leaving the game on the Tailscale CLI.
		jlandInternetStopAsync()
	}
	if local != nil {
		if g := jlandFromState(local); g != nil {
			g.dirty = true
			jlandNetInstallWorld(g)
		}
	}
	jlandCloudRemoveSelf()
	jlandRT.lastPlayerSync = 0
	jlandRT.lastCloudSync = 0
}

// jlandNetInstallWorld puts a game on screen. The camera snaps to it and a
// held button from the previous world is forgotten.
func jlandNetInstallWorld(g *jlandGame) {
	if g == nil {
		return
	}
	jlandRT.game = g
	jlandRT.camReady = false
	jlandRT.parts = [96]jlandParticle{}
	jlandRT.partNext = 0
	jlandRT.walking = false
	jlandRT.lastTick = 0
	jlandRT.paused = false
	jlandRT.newArmedAt = 0
	jlandRT.jumpPressed = false
	jlandRT.mineNext = 0
	jlandRT.buildNext = 0
}

// ── The frame ────────────────────────────────────────────────────────────

// jlandNetTick is called once per frame by jlandTick. It may replace the game
// (a joiner's first world, or a resync), so it returns the game to use.
func jlandNetTick(g *jlandGame) *jlandGame {
	if !jlandNet.active() {
		return g
	}
	now := time.Now()
	if jlandNet.client != nil {
		g = jlandNetDrainUpdates(g)
		jlandNetNoteErr(jlandNet.client.Err())
		if now.Sub(jlandNet.lastPoll) >= jlandPollEvery {
			jlandNet.lastPoll = now
			go jlandNet.client.Poll(g.P.X, g.P.Y, g.P.Facing, g.Slot)
		}
	}
	if jlandNet.room != nil {
		if jlandNet.relay != nil {
			jlandNetNoteErr(jlandNet.relay.Err())
		}
		jlandNetDrainHostEdits(g)
		if now.Sub(jlandNet.lastPresence) >= jlandPresenceEvery {
			jlandNet.lastPresence = now
			_ = jlandNet.room.Presence(jlandNet.hostID, g.P.X, g.P.Y, g.P.Facing, g.Slot)
		}
		if now.Sub(jlandNet.lastList) >= jlandPollEvery {
			jlandNet.lastList = now
			jlandNet.players = jlandNet.room.Players()
			jlandNetNotePlayers(jlandNet.players)
		}
		if now.Sub(jlandNet.lastPublish) >= jlandPublishEvery {
			jlandNetPublishWorld(g)
		}
		if lines, next := jlandNet.room.ChatLog(jlandNet.chatSeen); len(lines) > 0 {
			jlandNet.chatSeen = next
			jlandNetAppendChat(lines)
		}
	}
	if now.Sub(jlandNet.lastFeed) >= time.Second {
		jlandNet.lastFeed = now
		jlandNetRebuildFeed()
	}
	return g
}

// jlandNetPublishWorld hands the room a snapshot joiners can load.
func jlandNetPublishWorld(g *jlandGame) {
	if jlandNet.room == nil || g == nil {
		return
	}
	if world := g.netWorldOf(); world != nil {
		jlandNet.room.PublishWorld(world)
		jlandNet.lastPublish = time.Now()
	}
}

// jlandNetDrainHostEdits applies what joiners asked for, a bounded amount per
// frame so a flood cannot stall the picture.
func jlandNetDrainHostEdits(g *jlandGame) {
	for i := 0; i < jlandNetMaxEditsPerFrame; i++ {
		select {
		case req := <-jlandRemoteEdits:
			if jlandNet.room == nil || req.room != jlandNet.room {
				continue
			}
			jlandNetHostApply(g, req)
		default:
			return
		}
	}
}

// jlandCharge is TNT a joiner set off. Its hole reaches past their arm, and it
// arrives over several requests (jlandNetMaxEditsPerRequest), so it is
// remembered for a few seconds. Only the host's frame loop touches the list.
type jlandCharge struct {
	room   *jlandRoom
	member string
	x, y   int
	at     time.Time
}

var jlandCharges []jlandCharge

const jlandChargeTime = 10 * time.Second

// jlandChargeCovers reports whether the sender's own recent blast reaches a cell,
// and forgets the charges that have run out.
func jlandChargeCovers(req jlandEditReq, x, y int) bool {
	live, covered := jlandCharges[:0], false
	for _, c := range jlandCharges {
		if time.Since(c.at) > jlandChargeTime {
			continue
		}
		live = append(live, c)
		if c.room == req.room && c.member == req.member && jlandInBlast(x-c.x, y-c.y) {
			covered = true
		}
	}
	jlandCharges = live
	return covered
}

// jlandNetHostApply checks one joiner's batch against the world's rules and
// that player's last position, applies what passes, and numbers what it took.
func jlandNetHostApply(g *jlandGame, req jlandEditReq) {
	room := req.room
	if g == nil || room == nil || len(req.edits) == 0 {
		return
	}
	accepted := make([]jlandEdit, 0, len(req.edits))
	rejected := 0
	for _, e := range req.edits {
		blasted := e.Tile <= int(jlandAir) && jlandChargeCovers(req, e.X, e.Y)
		reached := blasted || jlandInReachOf(req.x, req.y, e.X, e.Y)
		if e.Tile > int(jlandAir) {
			reached = jlandInBuildReachOf(req.x, req.y, e.X, e.Y)
		}
		if !reached {
			rejected++
			continue
		}
		if e.Tile <= int(jlandAir) {
			charge := !blasted && g.World != nil && g.World.at(e.X, e.Y) == jlandTNT
			if g.applyNetBreak(e.X, e.Y) {
				if charge {
					jlandCharges = append(jlandCharges, jlandCharge{room, req.member, e.X, e.Y, time.Now()})
				}
				accepted = append(accepted, jlandEdit{X: e.X, Y: e.Y, Tile: int(jlandAir)})
			} else {
				rejected++
			}
			continue
		}
		tile, ok := jlandNetTile(e.Tile)
		if !ok || jlandDef(tile).Loot || !g.applyNetPlace(e.X, e.Y, tile) {
			rejected++
			continue
		}
		accepted = append(accepted, jlandEdit{X: e.X, Y: e.Y, Tile: int(tile)})
	}
	if len(accepted) > 0 {
		room.RecordEdits(accepted)
		// A block changed the world joiners load next time.
		jlandNet.lastPublish = time.Time{}
	}
	for i := 0; i < rejected; i++ {
		room.Reject(req.member)
	}
}

// jlandNetDrainUpdates applies the answers that arrived since the last frame.
func jlandNetDrainUpdates(g *jlandGame) *jlandGame {
	for {
		select {
		case up := <-jlandNet.client.updates:
			g = jlandNetApplyUpdate(g, up)
		default:
			return g
		}
	}
}

func jlandNetApplyUpdate(g *jlandGame, up jlandNetUpdate) *jlandGame {
	if up.world != nil {
		if next := jlandGameFromNetWorld(up.world); next != nil {
			// Keep the player where they were standing when the world is
			// re-sent after a refused edit, unless that spot is now solid.
			x, y := 0.0, 0.0
			if g != nil && g.World != nil {
				x, y = g.P.X, g.P.Y
			}
			if g != nil && g.World != nil && next.World != nil && x > 0 && !next.World.boxHits(x, y) {
				next.P.X, next.P.Y = x, y
				next.P.OnGround = false
			}
			jlandNetInstallWorld(next)
			g = next
		}
		// The revision the fresh world is at, world-only answer or not: an
		// answer still waiting from before it must not put an older block
		// back (the guard below).
		if up.world.Rev > jlandNet.rev {
			jlandNet.rev = up.world.Rev
		}
		if up.worldOnly {
			return g
		}
	}
	if g == nil {
		return g
	}
	for _, e := range up.state.Edits {
		// An answer that was waiting while the world was re-sent carries
		// changes the fresh world already has (or newer ones have replaced);
		// applying it again would undo the host's later work.
		if e.Rev > 0 && e.Rev <= jlandNet.rev {
			continue
		}
		if e.Tile <= int(jlandAir) {
			g.applyNetBreak(e.X, e.Y)
		} else if tile, ok := jlandNetTile(e.Tile); ok {
			g.applyNetPlace(e.X, e.Y, tile)
		}
		if e.Rev > jlandNet.rev {
			jlandNet.rev = e.Rev
		}
	}
	if up.state.Rev > jlandNet.rev {
		jlandNet.rev = up.state.Rev
	}
	if up.state.Clock > 0 {
		g.Clock = up.state.Clock
	}
	if len(up.state.Players) > 0 {
		jlandNet.players = up.state.Players
		jlandNetNotePlayers(jlandNet.players)
	}
	if up.state.Room != "" {
		jlandNet.roomName = up.state.Room
	}
	if up.state.HostAddr != "" {
		jlandNet.hostAddr = up.state.HostAddr
	}
	if len(up.state.Chat) > 0 {
		jlandNetAppendChat(up.state.Chat)
		jlandNet.rebuildFeedNow()
	}
	return g
}

// jlandNetAppendChat adds lines to the session's feed, folding the local echo
// of a message that came back from the host into the line already shown.
func jlandNetAppendChat(lines []jlandChatLine) {
	changed := false
	for _, line := range lines {
		// Everything that reaches the feed is folded and cut here, whichever
		// way it arrived: a line from the host's answer is no more trusted
		// than one from the channel, and a break or a long name would push the
		// corner chip and the sheet's rows across the HUD.
		line.Name = partyCleanLabel(strings.Join(strings.Fields(line.Name), " "), jlandChatNameLimit)
		line.Text = partyCleanLabel(strings.Join(strings.Fields(line.Text), " "), jlandNetChatLimit)
		if line.Text == "" {
			continue
		}
		matched := -1
		for i, p := range jlandNet.pending {
			if p.Text == line.Text && (p.Name == line.Name || p.Name == "") &&
				(p.Member == "" || line.Member == "" || p.Member == line.Member) &&
				jlandAbs64(line.At-p.At) < 8000 {
				matched = i
				break
			}
		}
		if matched >= 0 {
			jlandNet.pending = append(jlandNet.pending[:matched], jlandNet.pending[matched+1:]...)
			changed = true
			continue
		}
		jlandNet.chat = append(jlandNet.chat, line)
		if line.Source == "" {
			jlandNetShowBubble(line.Member, line.Name, line.Text)
		}
		jlandNet.lastChat = sdl.GetTicks64()
		changed = true
	}
	if len(jlandNet.chat) > jlandFeedChatMax {
		jlandNet.chat = append([]jlandChatLine(nil), jlandNet.chat[len(jlandNet.chat)-jlandFeedChatMax:]...)
	}
	if changed {
		jlandNet.rebuildFeedNow()
	}
}

func jlandAbs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// jlandNetRebuildFeed merges the session's chat with the community channel's,
// oldest first, for the corner feed and the chat sheet.
func jlandNetRebuildFeed() {
	jlandNet.rebuildFeedNow()
}

func (s *jlandNetSession) rebuildFeedNow() {
	feed := make([]jlandChatLine, 0, len(s.chat)+8)
	feed = append(feed, s.chat...)
	if s.bridgeDiscord {
		feed = append(feed, jlandDiscordLines()...)
	}
	// Both sides are already in time order; a shell sort of ten rows is not
	// worth an import, but the order matters, so sort by insertion.
	for i := 1; i < len(feed); i++ {
		for k := i; k > 0 && feed[k-1].At > feed[k].At; k-- {
			feed[k-1], feed[k] = feed[k], feed[k-1]
		}
	}
	if len(feed) > 10 {
		feed = feed[len(feed)-10:]
	}
	// What Discord has done with this device's lines: the copy is in the
	// community tab, and its state is read there (the feed holds copies, so
	// the chat itself is left as it is).
	for i := range feed {
		if feed[i].ChatID != "" {
			feed[i].State = jlandChatStateOf(feed[i].ChatID)
		}
	}
	s.feed = feed
}

// ── Local edits and chat ─────────────────────────────────────────────────

// jlandNetLocalEdit tells the session about a block this player changed. On the
// host the revision is handed out here, on the main thread, so the order of
// everyone's edits is the order the world changed in.
func jlandNetLocalEdit(tx, ty int, tile jlandTile) {
	jlandNetLocalEdits([]jlandEdit{{X: tx, Y: ty, Tile: int(tile)}})
}

// jlandNetLocalEdits tells the session about a batch of block changes from one
// local action, such as a brush. The order is kept, and a joiner sends the
// batch in as few requests as the host accepts.
func jlandNetLocalEdits(edits []jlandEdit) {
	if len(edits) == 0 {
		return
	}
	switch {
	case jlandNet.room != nil:
		jlandNet.room.RecordEdits(edits)
		jlandNet.lastPublish = time.Time{}
	case jlandNet.client != nil:
		jlandNet.client.SendEdits(edits)
	}
}

// jlandNetSay sends a message to the session — and, with the Discord switch
// on and the General chat destination chosen, to the community channel with it.
//
// Nothing here waits for Discord: the line is in the world's feed before this
// returns, and the community tab queues its own copy for the sender loop
// (chatsync.go). The copy's id goes with the line, so the feed can say whether
// Discord has taken it yet — or has refused it — without another request.
func jlandNetSay(text string) error {
	text = partyCleanLabel(strings.Join(strings.Fields(text), " "), jlandNetChatLimit)
	if text == "" {
		return errors.New("type a message first")
	}
	var err error
	switch {
	case jlandNet.room != nil:
		err = jlandNet.room.Say(jlandNet.hostID, text)
	case jlandNet.client != nil:
		jlandNet.client.SendChat(text)
	default:
		return errors.New("join a session to chat in the game")
	}
	if err != nil {
		return err
	}
	line := jlandChatLine{Name: jlandNet.name, Text: text, At: time.Now().UnixMilli(), Member: jlandNet.memberID}
	if jlandNet.bridgeDiscord && jlandChatDestDiscord {
		// The community tab queues the message and its own loop posts it. A
		// message typed while Discord is down waits in the tab and goes out
		// when it is back, as any chat message does.
		line.ChatID = postChatMessageFiles(jlandChatSender(), text, nil, true)
		// The sender loop may only hold the world's own lines, so it is told
		// which copies are theirs.
		jlandChatTrack(line.ChatID)
	}
	// The host's room echoes this line back on the next poll; the fold in
	// jlandNetAppendChat drops that copy, so it is shown once.
	jlandNet.pending = append(jlandNet.pending, line)
	if len(jlandNet.pending) > jlandPendingMax {
		jlandNet.pending = append([]jlandChatLine(nil), jlandNet.pending[len(jlandNet.pending)-jlandPendingMax:]...)
	}
	jlandNet.chat = append(jlandNet.chat, line)
	if len(jlandNet.chat) > jlandFeedChatMax {
		jlandNet.chat = append([]jlandChatLine(nil), jlandNet.chat[len(jlandNet.chat)-jlandFeedChatMax:]...)
	}
	jlandNetShowBubble(line.Member, line.Name, line.Text)
	jlandNet.lastChat = sdl.GetTicks64()
	jlandNet.rebuildFeedNow()
	return nil
}

// jlandChatSender is the name the community channel's copy of a line is signed
// with. An empty chat name (a device with no name set) would make the message
// look like somebody else's and leave it out of the queue, so the session's own
// name stands in.
func jlandChatSender() string {
	if name := strings.TrimSpace(chatDisplayName()); name != "" {
		return name
	}
	// The chat knows the legacy "You" placeholder as this device's own, so the
	// line is still queued for the channel rather than taken for a stranger's.
	return "You"
}

// chatStateOf is what the feed says about this device's copy of a line in the
// community tab: nothing once it landed, "sending" while it waits, "not sent"
// when Discord refused it or kept saying no.
func jlandChatStateOf(chatID string) string {
	msg, ok := chatFindMessage(chatTabCommunity, chatID)
	switch {
	case !ok:
		return ""
	case msg.Error != "":
		return "not sent"
	case msg.Pending:
		return "sending"
	}
	return ""
}

// ── The switch, as the sender loop sees it ───────────────────────────────

// jlandChatDestDiscord is the per-message destination chosen in the chat sheet:
// true posts to the general (Discord) chat too, false keeps the message in
// JukaLand only.
var jlandChatDestDiscord = true

// jlandChatMirror is the world's Discord switch and the community tab's copies
// of the lines the world queued. The sender loop runs on its own goroutine and
// must not read the session's fields, so it asks here instead, in front of
// every post it makes (chatsync.go).
var jlandChatMirror struct {
	mu  sync.Mutex
	off bool
	// ids are the world's queued lines, newest last. Only these are held when
	// the switch is off: a message typed in the Chat screen still goes out.
	ids []string
}

// jlandChatMirrorMax is how many queued lines the loop can be told about. A
// world only ever shows the newest few; anything older has been delivered or
// is long gone.
const jlandChatMirrorMax = 64

// jlandNetSetDiscord turns the community-channel mirror on or off. It is the
// one place the switch changes, so the session and the sender loop agree.
func jlandNetSetDiscord(on bool) {
	jlandNet.bridgeDiscord = on
	jlandChatMirror.mu.Lock()
	jlandChatMirror.off = !on
	jlandChatMirror.mu.Unlock()
}

// jlandChatTrack remembers chatID as the community tab's copy of a line said in
// the world, so the sender loop knows it may hold it.
func jlandChatTrack(chatID string) {
	if chatID == "" {
		return
	}
	jlandChatMirror.mu.Lock()
	jlandChatMirror.ids = append(jlandChatMirror.ids, chatID)
	if len(jlandChatMirror.ids) > jlandChatMirrorMax {
		jlandChatMirror.ids = append([]string(nil), jlandChatMirror.ids[len(jlandChatMirror.ids)-jlandChatMirrorMax:]...)
	}
	jlandChatMirror.mu.Unlock()
}

// jlandChatHeld reports whether the sender loop must leave chatID queued: it is
// one of the world's lines and the world's switch is off. The line is not
// posted, not dropped and not marked "not sent": it keeps its place, still
// shown as waiting, and goes out once — the first time the loop looks after the
// switch comes back on.
func jlandChatHeld(chatID string) bool {
	if chatID == "" {
		return false
	}
	jlandChatMirror.mu.Lock()
	defer jlandChatMirror.mu.Unlock()
	if !jlandChatMirror.off {
		return false
	}
	for _, id := range jlandChatMirror.ids {
		if id == chatID {
			return true
		}
	}
	return false
}

// jlandChatMirrorReset puts the switch back on and forgets the queued lines: a
// session starting (and the tests) begin with the mirror on and nothing held.
func jlandChatMirrorReset() {
	jlandNetSetDiscord(true)
	jlandChatMirror.mu.Lock()
	jlandChatMirror.ids = nil
	jlandChatMirror.mu.Unlock()
}

// jlandNetToggleDiscord flips the community-channel mirror and says which way
// it went.
func jlandNetToggleDiscord() {
	on := !jlandNet.bridgeDiscord
	jlandNetSetDiscord(on)
	// Read the channel now rather than up to a second later, so the switch
	// takes effect on the next frame either way.
	jlandNet.discordAt = time.Time{}
	jlandNet.rebuildFeedNow()
	if on {
		// A line held while the switch was off goes out now, not at the loop's
		// next tick.
		chatWakeSync()
		ShowToast("Chat is also posted to the community channel", ToastKindSuccess)
	} else {
		ShowToast("Chat stays in the session", ToastKindInfo)
	}
	PlayNavSound()
}

// jlandChatToggleDest flips where the next message is sent: general (Discord)
// chat or JukaLand only. It is one press from the chat box (Y) and the
// "Send to" row, so switching between the two conversations stays quick.
func jlandChatToggleDest() {
	jlandChatDestDiscord = !jlandChatDestDiscord
	switch {
	case jlandChatDestDiscord && jlandNet.active() && !jlandNet.bridgeDiscord:
		ShowToast("Discord chat is off — turn it on to post there", ToastKindInfo)
	case jlandChatDestDiscord:
		ShowToast("Chat will also post to the general channel", ToastKindSuccess)
	case !jlandNet.active() && !jlandCloudSharedActive():
		ShowToast("JukaLand-only chat needs a session", ToastKindInfo)
	default:
		ShowToast("Chat stays in JukaLand only", ToastKindInfo)
	}
	jlandUI.rowSig = ""
	jlandUI.rowsAt = 0
	PlayNavSound()
}

// jlandDiscordLines reads what the community channel has said. It is the same
// list the Chat screen's Community tab shows, so one conversation serves both.
// Reading copies the tab, so it is done once a second at most.
func jlandDiscordLines() []jlandChatLine {
	if !jlandNet.bridgeDiscord {
		// The switch is off: the channel is not read at all, so nothing it
		// says can reach the world.
		return nil
	}
	now := time.Now()
	if !jlandNet.discordAt.IsZero() && now.Sub(jlandNet.discordAt) < time.Second {
		return jlandNet.discordCache
	}
	jlandNet.discordAt = now
	msgs := chatTabMessages(chatTabCommunity)
	out := make([]jlandChatLine, 0, 8)
	for _, m := range msgs {
		// The channel's text is no more trusted than a player's: line breaks
		// and control characters are folded away and a long message is cut to
		// the session's own limit, or it would push the corner feed's chip and
		// the sheet's rows across the HUD.
		text := partyCleanLabel(strings.Join(strings.Fields(m.Text), " "), jlandNetChatLimit)
		if text == "" {
			continue
		}
		// A message this device sent is already in the session's own feed.
		if m.Own && jlandNet.active() {
			continue
		}
		name := partyCleanLabel(strings.Join(strings.Fields(m.Sender), " "), jlandChatNameLimit)
		if name == "" {
			name = "Discord"
		}
		out = append(out, jlandChatLine{Name: name, Text: text, At: m.Timestamp.UnixMilli(), Source: "discord"})
	}
	if len(out) > 8 {
		out = append([]jlandChatLine(nil), out[len(out)-8:]...)
	}
	jlandNet.discordCache = out
	return out
}

// jlandChatUnsent is the newest line this device said that the community
// channel did not take, and whether there is one. It is what the chat sheet's
// Retry row offers, so a failed line never has to be typed twice. Only the
// newest few lines are looked at: after a refusal the line is always recent.
// Without a session the community tab itself is checked, because the chat box
// can post there on its own.
func jlandChatUnsent() (jlandChatLine, bool) {
	for i := len(jlandNet.chat) - 1; i >= 0 && i >= len(jlandNet.chat)-8; i-- {
		line := jlandNet.chat[i]
		if line.ChatID == "" {
			continue
		}
		msg, ok := chatFindMessage(chatTabCommunity, line.ChatID)
		if !ok {
			continue
		}
		if !msg.Pending && msg.Error != "" {
			return line, true
		}
	}
	if jlandNet.active() {
		return jlandChatLine{}, false
	}
	msgs := chatTabMessages(chatTabCommunity)
	for i := len(msgs) - 1; i >= 0 && i >= len(msgs)-8; i-- {
		msg := msgs[i]
		if !chatIsOwn(msg) || msg.Pending || msg.Error == "" {
			continue
		}
		return jlandChatLine{Name: msg.Sender, Text: msg.Text, At: msg.Timestamp.UnixMilli(), ChatID: msg.ID, State: "not sent"}, true
	}
	return jlandChatLine{}, false
}

// jlandChatSend says something from the JukaLand chat box. In a session it
// goes through the session's chat, so the players and (with the switch on) the
// Discord channel get it. Alone it posts to the same community channel the
// Chat screen uses, so the chat box works without multiplayer too.
func jlandChatSend(text string) error {
	text = partyCleanLabel(strings.Join(strings.Fields(text), " "), jlandNetChatLimit)
	if text == "" {
		return errors.New("type a message first")
	}
	if jlandNet.active() {
		return jlandNetSay(text)
	}
	// In the shared world the line goes to everyone standing in it, through
	// the live channel (and jukaland_chat when that table exists). The
	// community channel still gets its copy when that works and the chosen
	// destination includes it.
	sharedActive := jlandCloudSharedActive()
	shared := false
	if sharedActive {
		if err := jlandCloudSay(text); err == nil {
			shared = true
		}
	}
	discord := false
	if jlandChatDestDiscord {
		discord = postChatMessageFiles(jlandChatSender(), text, nil, true) != ""
	}
	if !shared && !discord {
		if !jlandChatDestDiscord && !sharedActive {
			return errors.New("join a JukaLand session to chat in JukaLand only")
		}
		return errors.New("chat is not available right now")
	}
	return nil
}

// jlandChatLogLines is the full conversation the JukaLand chat box draws:
// the session's own lines and the community (Discord) channel's, oldest
// first. It reads the whole recent history rather than the corner feed's few
// lines, and it still shows the Discord log when no session is running.
func jlandChatLogLines() []jlandChatLine {
	feed := make([]jlandChatLine, 0, jlandChatBoxMax)
	sent := map[string]bool{}
	if jlandNet.active() {
		for _, line := range jlandNet.chat {
			if line.ChatID != "" {
				line.State = jlandChatStateOf(line.ChatID)
				sent[line.ChatID] = true
			}
			feed = append(feed, line)
		}
	}
	// Everyone standing in the shared world shares one chat, with or without
	// a session running.
	cloudLines := jlandCloudChatLines()
	for _, m := range cloudLines {
		feed = append(feed, jlandChatLine{Name: m.Name, Text: m.Text, At: m.At.UnixMilli(), Source: "world"})
	}
	if !jlandNet.active() || jlandNet.bridgeDiscord {
		msgs := chatTabMessages(chatTabCommunity)
		for _, m := range msgs {
			if m.Own && sent[m.ID] {
				continue
			}
			// This device's own line is already in the shared world's chat;
			// do not show it a second time under the channel's mark.
			if m.Own && jlandCloudChatHasOwnLine(cloudLines) {
				continue
			}
			text := partyCleanLabel(strings.Join(strings.Fields(m.Text), " "), jlandNetChatLimit)
			if text == "" {
				continue
			}
			name := partyCleanLabel(strings.Join(strings.Fields(m.Sender), " "), jlandChatNameLimit)
			if name == "" {
				name = "Discord"
			}
			line := jlandChatLine{Name: name, Text: text, At: m.Timestamp.UnixMilli(), Source: "discord"}
			if chatIsOwn(m) {
				line.ChatID = m.ID
				switch {
				case m.Error != "":
					line.State = "not sent"
				case m.Pending:
					line.State = "sending"
				}
			}
			feed = append(feed, line)
		}
	}
	sort.SliceStable(feed, func(i, j int) bool { return feed[i].At < feed[j].At })
	if len(feed) > jlandChatBoxMax {
		feed = feed[len(feed)-jlandChatBoxMax:]
	}
	return feed
}

// jlandChatRetry puts the newest unsent line back in the community queue and
// wakes the sender loop, without the player retyping it. It reports whether
// there was a line to post again.
func jlandChatRetry() bool {
	line, ok := jlandChatUnsent()
	if !ok {
		return false
	}
	if !chatUpdateMessage(chatTabCommunity, line.ChatID, func(m *ChatMessage) {
		m.Pending = true
		m.Error = ""
	}) {
		return false
	}
	// A refusal leaves whatever clock and busy count the sender had: a retry is
	// a fresh attempt, now (the loop handles the flag on its own goroutine).
	chatRetryRequested.Store(true)
	chatWakeSync()
	jlandNet.rebuildFeedNow()
	return true
}

// jlandNetSayLocal puts a line in the session's own feed without sending it to
// anyone: the world's own news, such as a friend arriving or leaving.
func jlandNetSayLocal(name, text string) {
	text = partyCleanLabel(strings.Join(strings.Fields(text), " "), jlandNetChatLimit)
	if text == "" {
		return
	}
	line := jlandChatLine{
		Name: partyCleanLabel(strings.Join(strings.Fields(name), " "), jlandChatNameLimit),
		Text: text,
		At:   time.Now().UnixMilli(),
	}
	jlandNet.chat = append(jlandNet.chat, line)
	if len(jlandNet.chat) > jlandFeedChatMax {
		jlandNet.chat = append([]jlandChatLine(nil), jlandNet.chat[len(jlandNet.chat)-jlandFeedChatMax:]...)
	}
	jlandNet.lastChat = sdl.GetTicks64()
	jlandNet.rebuildFeedNow()
}

// jlandNetNotePlayers keeps the set of people in the world and says so when
// somebody arrives or leaves. A friend walking in gets a ping from the same
// synthesized family as digging (so the interface-sounds switch, the volume and
// Quiet Mode govern it) and a line in the feed; leaving is a quiet line and no
// sound, because a friend closing the game is not something to cheer about.
// The first list of a session names how many people are already there instead
// of announcing them: they did not just arrive.
func jlandNetNotePlayers(list []jlandNetPlayer) {
	first := !jlandNet.whoSet
	who := make(map[string]string, len(list)+1)
	joined := ""
	for _, p := range list {
		if p.ID == "" {
			continue
		}
		who[p.ID] = p.Name
		if !jlandNet.whoSet || p.ID == jlandNet.memberID {
			continue
		}
		if _, seen := jlandNet.who[p.ID]; !seen && joined == "" {
			joined = p.Name
		}
	}
	left := ""
	if jlandNet.whoSet {
		for id, name := range jlandNet.who {
			if id == jlandNet.memberID {
				continue
			}
			if _, still := who[id]; !still {
				left = name
				break
			}
		}
	}
	jlandNet.who, jlandNet.whoSet = who, true
	if first {
		if count := jlandSessionCount(jlandNet.hosting, len(who)); count != "" {
			jlandNetSayLocal("Session", count)
		}
	}
	if joined != "" {
		jlandPlaySfx(bootSfxJoin)
		jlandNetSayLocal("Session", joined+" joined the world")
	}
	if left != "" {
		jlandNetSayLocal("Session", left+" left the world")
	}
}

// jlandShortError turns a listen failure into a sentence.
func jlandShortError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if len(msg) > 90 {
		msg = msg[:90]
	}
	return msg
}
