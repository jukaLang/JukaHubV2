package main

// jland_net.go — JukaLand's session model: one world, several players.
//
// A session is hosted by one device and joined by the others over the LAN. The
// host owns the world: it is the host's own JukaLand world, so a session
// changes the same world the host digs in alone and the blocks friends place
// are saved by the ordinary autosave. There is one world for now — a joiner
// loads the host's world, and leaving puts the joiner's own world back.
//
// Only the host's main loop touches a world. A joiner's block change arrives as
// a request, is checked against that player's last reported position (reach,
// tile rules) and applied on the next frame, then broadcast as a numbered edit.
// A joiner's own press is applied locally at once and sent to the host; the
// echo that comes back is idempotent. Nothing here blocks: the socket work
// lives in jland_transport.go.
//
// Everything in this file is SDL-free and clock-injectable, so presence, the
// edit log and its ring, chat and the snapshot a joiner starts from are tested
// without a window.

import (
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// jlandNetProtocol is the session API version. A joiner and a host with
	// different numbers refuse each other instead of half-working.
	jlandNetProtocol = 1

	// jlandNetMaxPlayers bounds a session, the host included.
	jlandNetMaxPlayers = 8
	// jlandNetMaxChat is how many chat lines a session keeps for late joiners.
	jlandNetMaxChat = 80
	// jlandNetChatLimit is the longest message a session carries.
	jlandNetChatLimit = 120
	// jlandChatNameLimit is the longest sender name the world draws. A name
	// off the network or the channel is cut to it, so a long one cannot push
	// the corner feed's chip across the HUD.
	jlandChatNameLimit = 24
	// jlandPendingMax bounds this device's echoes waiting to be folded into
	// the host's copy of the same line; jlandFeedChatMax bounds the lines the
	// feed keeps.
	jlandPendingMax  = 16
	jlandFeedChatMax = jlandNetMaxChat
	// jlandChatBoxMax is how many lines the full chat box keeps on screen at
	// most. It is larger than the corner feed because the chat box is where
	// the conversation is read, not only the newest lines.
	jlandChatBoxMax = 120
	// jlandNetEditRing is how many edits are kept for clients that fall
	// behind. A client older than the ring asks for the world again.
	jlandNetEditRing = 2048
	// jlandNetChatGap is the least time between two messages from one player.
	jlandNetChatGap = 600 * time.Millisecond
	// jlandNetPresenceTTL drops a player whose device went quiet.
	jlandNetPresenceTTL = 12 * time.Second
	// jlandNetDefaultPort is the session HTTP port; discovery answers on the
	// port above it, as Watch Party's does.
	jlandNetDefaultPort = 8320
	// jlandNetMaxEditsPerFrame bounds the work one frame takes from the
	// network, so a flood cannot stall the host's picture.
	jlandNetMaxEditsPerFrame = 32
	// jlandNetMaxEditsPerRequest bounds what one client may send at once.
	jlandNetMaxEditsPerRequest = 8
)

var (
	errJlandUnknownRoom   = errors.New("no session with that code")
	errJlandUnknownMember = errors.New("not in this session")
	errJlandFull          = errors.New("the session is full")
	errJlandTooFast       = errors.New("slow down a moment")
	errJlandNoWorld       = errors.New("the host has not shared its world yet")
)

// jlandEdit is one block change: which cell, and what is in it now (air for a
// block that was broken). Rev is assigned by the host and grows by one per
// change, so a client can ask for everything it has not seen.
type jlandEdit struct {
	Rev  int `json:"rev,omitempty"`
	X    int `json:"x"`
	Y    int `json:"y"`
	Tile int `json:"t"`
}

// jlandNetPlayer is one device in the session, as the room sees it.
type jlandNetPlayer struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Facing int     `json:"facing,omitempty"`
	Slot   int     `json:"slot,omitempty"`
	Host   bool    `json:"host,omitempty"`
	Seen   int64   `json:"seen_ms,omitempty"`
}

// jlandChatLine is one message in the session's chat. Source is empty for the
// session's own chat and "discord" for a line mirrored from the community
// channel, so the two can be told apart on screen.
type jlandChatLine struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Text   string `json:"text"`
	At     int64  `json:"at_ms"`
	Source string `json:"src,omitempty"`
	// Member is the sender's member ID, so a message can sit above the right
	// character even when two players share a display name. Older hosts leave
	// it empty and the name is used instead.
	Member string `json:"member,omitempty"`

	// ChatID is this device's copy of the line in the community (Discord) tab
	// while it is being sent there, so the feed can say when Discord has not
	// taken it. It is filled in here and never travels to the other players.
	ChatID string `json:"-"`
	// State is "sending" or "not sent" for that copy (empty once it landed).
	// It is read off the tab when the feed is built, so it is not sent either.
	State string `json:"-"`
}

// jlandNetWorld is everything a joiner needs to play the host's world: the
// tiles (base64 in JSON, about 14 KB), the surface the world was generated
// with, the seed, and the host's clock so everyone shares one day.
type jlandNetWorld struct {
	Protocol int     `json:"protocol"`
	Rev      int     `json:"rev"`
	Seed     int64   `json:"seed"`
	W        int     `json:"w"`
	H        int     `json:"h"`
	Tiles    []byte  `json:"tiles"`
	Surface  []byte  `json:"surface"`
	Clock    float64 `json:"clock"`
}

// jlandNetState is one poll's answer: the edits and chat since the client's
// cursors, every player's position, and the host's clock.
type jlandNetState struct {
	Protocol   int              `json:"protocol"`
	Code       string           `json:"code,omitempty"`
	Room       string           `json:"room,omitempty"`
	HostAddr   string           `json:"host_addr,omitempty"`
	Rev        int              `json:"rev"`
	FirstRev   int              `json:"first_rev"`
	Clock      float64          `json:"clock"`
	Version    int64            `json:"version"`
	ServerTime int64            `json:"server_time_ms"`
	NextChat   int              `json:"next_chat"`
	Rejected   int              `json:"rejected,omitempty"`
	Edits      []jlandEdit      `json:"edits,omitempty"`
	Players    []jlandNetPlayer `json:"players"`
	Chat       []jlandChatLine  `json:"chat,omitempty"`
}

// jlandNetMergeUpdates folds the answer the main loop has not been handed yet
// into the next one. The client advances its revision as soon as an answer
// arrives, so an answer it cannot hand over must never be thrown away: its
// edits and chat lines would never be asked for again and the joiner's world
// would drift from the host's. The older answer keeps its edits and lines
// (first, in revision and chat-id order); the newer one keeps its rev, players,
// clock and rejected count. Pure, so the fold is tested without a socket.
func jlandNetMergeUpdates(old, next jlandNetUpdate) jlandNetUpdate {
	merged := next

	// A world answer replaces the world: keep the newest one, and only call it
	// world-only when both answers did.
	switch {
	case old.world != nil && next.world != nil:
		if next.world.Rev < old.world.Rev {
			merged.world = old.world
		}
		merged.worldOnly = old.worldOnly && next.worldOnly
	case old.world != nil:
		merged.world = old.world
		merged.worldOnly = old.worldOnly && next.worldOnly
	}

	if len(old.state.Edits) > 0 {
		// The host numbers edits, so a revision identifies one change; an
		// answer that already carries it does not need the older copy.
		have := make(map[int]bool, len(next.state.Edits))
		for _, e := range next.state.Edits {
			have[e.Rev] = true
		}
		older := make([]jlandEdit, 0, len(old.state.Edits)+len(next.state.Edits))
		for _, e := range old.state.Edits {
			if !have[e.Rev] {
				older = append(older, e)
			}
		}
		if len(older) > 0 {
			merged.state.Edits = append(older, next.state.Edits...)
		}
	}

	if len(old.state.Chat) > 0 {
		have := make(map[int]bool, len(next.state.Chat))
		for _, line := range next.state.Chat {
			have[line.ID] = true
		}
		older := make([]jlandChatLine, 0, len(old.state.Chat)+len(next.state.Chat))
		for _, line := range old.state.Chat {
			if !have[line.ID] {
				older = append(older, line)
			}
		}
		if len(older) > 0 {
			merged.state.Chat = append(older, next.state.Chat...)
		}
	}

	if old.state.Rev > merged.state.Rev {
		merged.state.Rev = old.state.Rev
	}
	if old.state.Rejected > merged.state.Rejected {
		merged.state.Rejected = old.state.Rejected
	}
	if len(merged.state.Players) == 0 {
		merged.state.Players = old.state.Players
	}
	if merged.state.Clock == 0 {
		merged.state.Clock = old.state.Clock
	}
	if merged.state.Room == "" {
		merged.state.Room = old.state.Room
	}
	if merged.state.HostAddr == "" {
		merged.state.HostAddr = old.state.HostAddr
	}
	if merged.state.NextChat < old.state.NextChat {
		merged.state.NextChat = old.state.NextChat
	}
	return merged
}

// jlandNetJoinReply is what a successful join returns.
type jlandNetJoinReply struct {
	Protocol int           `json:"protocol"`
	MemberID string        `json:"member_id"`
	World    jlandNetWorld `json:"world"`
	State    jlandNetState `json:"state"`
}

// jlandNetBeaconInfo is the discovery reply a hosting device sends.
type jlandNetBeaconInfo struct {
	V       int    `json:"v"`
	App     string `json:"app"`
	Code    string `json:"code"`
	Room    string `json:"room"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
	Players int    `json:"players"`
}

// jlandNetNearby is one session heard on the LAN.
type jlandNetNearby struct {
	Addr    string
	Code    string
	Room    string
	Host    string
	Players int
	Seen    time.Time
}

// Invite is the line jlandParseInvite reads back: address and code.
func (n jlandNetNearby) Invite() string { return n.Addr + " " + n.Code }

// ── Rules the host and a joiner share ────────────────────────────────────

// jlandInReachOf reports whether a cell's centre is within jlandReach of a
// body standing with feet at (x, y). It is the one reach test: the local game
// and the host's check of a joiner's edit both use it.
func jlandInReachOf(x, y float64, tx, ty int) bool {
	dx := float64(tx) + 0.5 - x
	dy := float64(ty) + 0.5 - (y - jlandPlayerH/2)
	return dx*dx+dy*dy <= jlandReach*jlandReach
}

// jlandInBuildReachOf is the same test with the longer building reach.
func jlandInBuildReachOf(x, y float64, tx, ty int) bool {
	dx := float64(tx) + 0.5 - x
	dy := float64(ty) + 0.5 - (y - jlandPlayerH/2)
	return dx*dx+dy*dy <= jlandBuildReach*jlandBuildReach
}

// jlandNetTile reads a tile from the network: a real tile, not air (which is a
// break) and never bedrock, which no one may place.
func jlandNetTile(t int) (jlandTile, bool) {
	if t <= int(jlandAir) || t >= int(jlandTileCount) {
		return jlandAir, false
	}
	tile := jlandTile(t)
	if tile == jlandBedrock {
		return jlandAir, false
	}
	return tile, true
}

// jlandNetCoord keeps a position from the network inside the world.
func jlandNetCoord(v, limit float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < -1 {
		return -1
	}
	if limit > 0 && v > limit+1 {
		return limit + 1
	}
	if limit <= 0 && v > 1e6 {
		return 1e6
	}
	return v
}

// applyNetBreak removes a cell a joiner broke, by the world's own rules. The
// caller has already checked that the player could reach it.
func (g *jlandGame) applyNetBreak(tx, ty int) bool {
	if g == nil || g.World == nil || !g.World.in(tx, ty) {
		return false
	}
	def := jlandDef(g.World.at(tx, ty))
	if def.Replace || (!def.Breakable && !def.Loot) {
		return false
	}
	g.World.set(tx, ty, jlandAir)
	jlandSupabaseSaveTile(g.Seed, tx, ty, jlandAir)
	g.dirty = true
	return true
}

// applyNetPlace puts a block in a cell a joiner built in.
func (g *jlandGame) applyNetPlace(tx, ty int, t jlandTile) bool {
	if g == nil || g.World == nil || !g.World.in(tx, ty) {
		return false
	}
	if !jlandDef(g.World.at(tx, ty)).Replace {
		return false
	}
	g.World.set(tx, ty, t)
	jlandSupabaseSaveTile(g.Seed, tx, ty, t)
	g.dirty = true
	return true
}

// jlandGameFromNetWorld builds a game from a host's snapshot, or nil when the
// snapshot is not a world this build can play.
func jlandGameFromNetWorld(w *jlandNetWorld) *jlandGame {
	if w == nil || w.Protocol != jlandNetProtocol || w.W < 32 || w.H < 24 || w.W > 2048 || w.H > 512 ||
		len(w.Tiles) != w.W*w.H || len(w.Surface) != w.W {
		return nil
	}
	state := &JukaLandState{
		Version: jlandSaveVersion,
		Seed:    w.Seed,
		W:       w.W,
		H:       w.H,
		Tiles:   w.Tiles,
		Surface: w.Surface,
		Clock:   w.Clock,
	}
	g := jlandFromState(state)
	if g == nil {
		return nil
	}
	g.Seed = w.Seed
	g.Clock = w.Clock
	return g
}

// netWorldOf copies the live game into the snapshot a joiner loads. The copy
// shares nothing with the world, so it can be served from another goroutine.
func (g *jlandGame) netWorldOf() *jlandNetWorld {
	if g == nil || g.World == nil {
		return nil
	}
	snap := g.snapshot()
	if snap == nil {
		return nil
	}
	return &jlandNetWorld{
		Protocol: jlandNetProtocol,
		Seed:     snap.Seed,
		W:        snap.W,
		H:        snap.H,
		Tiles:    snap.Tiles,
		Surface:  snap.Surface,
		Clock:    snap.Clock,
	}
}

// jlandCloneWorld is a copy of a snapshot, so a room can hand one out without
// sharing its slices with the answer.
func jlandCloneWorld(w *jlandNetWorld) *jlandNetWorld {
	if w == nil {
		return nil
	}
	cp := *w
	cp.Tiles = append([]byte(nil), w.Tiles...)
	cp.Surface = append([]byte(nil), w.Surface...)
	return &cp
}

// ── The room (host side) ─────────────────────────────────────────────────

// jlandRoom is the host's authoritative session state. It holds no world of
// its own to edit: the host publishes a snapshot, and edits are recorded by
// the main loop as it applies them, so everything here can be read from an
// HTTP handler under the mutex.
type jlandRoom struct {
	mu sync.Mutex

	code     string
	name     string
	hostID   string
	hostAddr string

	members map[string]*jlandNetPlayer
	// lastChat throttles one player's messages.
	lastChat map[string]time.Time
	// rejects counts edits a player sent that the host would not take. The
	// answer to that player carries the count, and the joiner loads the world
	// again when it grows, so one refused block cannot leave it out of step.
	rejects map[string]int

	edits    []jlandEdit
	firstRev int
	lastRev  int

	chat     []jlandChatLine
	nextChat int

	world *jlandNetWorld

	version int64
	now     func() time.Time
	ttl     time.Duration
	max     int
}

// newJlandRoom starts a room and seats its host.
func newJlandRoom(name, hostName string) (*jlandRoom, string) {
	r := &jlandRoom{
		code:     partyNewCode(),
		name:     partyMemberName(name),
		members:  map[string]*jlandNetPlayer{},
		lastChat: map[string]time.Time{},
		rejects:  map[string]int{},
		nextChat: 1,
		now:      time.Now,
		ttl:      jlandNetPresenceTTL,
		max:      jlandNetMaxPlayers,
	}
	hostID := r.addMemberLocked(hostName, true)
	r.hostID = hostID
	r.version++
	return r, hostID
}

func (r *jlandRoom) addMemberLocked(name string, host bool) string {
	id := partyNewMemberID()
	r.members[id] = &jlandNetPlayer{
		ID: id, Name: partyMemberName(name), Host: host, Seen: r.now().UnixMilli(),
	}
	return id
}

// Code is the five-character code a friend types (or finds nearby).
func (r *jlandRoom) Code() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.code
}

// CodeName is the room's code and display name.
func (r *jlandRoom) CodeName() (string, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.code, r.name
}

// SetHostAddr records the address a joiner should use, so the invite can be
// read off the screen without guessing an interface.
func (r *jlandRoom) SetHostAddr(addr string) {
	r.mu.Lock()
	r.hostAddr = strings.TrimSpace(addr)
	r.mu.Unlock()
}

// Join seats a new device and returns its member ID.
func (r *jlandRoom) Join(name string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	if len(r.members) >= r.max {
		return "", errJlandFull
	}
	id := r.addMemberLocked(name, false)
	r.version++
	return id, nil
}

// Authorize checks the room code and that the member is still seated.
func (r *jlandRoom) Authorize(code, member string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !strings.EqualFold(strings.TrimSpace(code), r.code) {
		return errJlandUnknownRoom
	}
	if _, ok := r.members[member]; !ok {
		return errJlandUnknownMember
	}
	return nil
}

// Presence records where a player is. Positions come off the network, so they
// are clamped to the world before anything draws them.
func (r *jlandRoom) Presence(member string, x, y float64, facing, slot int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, ok := r.members[member]
	if !ok {
		return errJlandUnknownMember
	}
	limitW, limitH := 0.0, 0.0
	if r.world != nil {
		limitW, limitH = float64(r.world.W), float64(r.world.H+2)
	}
	m.X = jlandNetCoord(x, limitW)
	m.Y = jlandNetCoord(y, limitH)
	switch {
	case facing < 0:
		m.Facing = -1
	case facing > 0:
		m.Facing = 1
	}
	if slot < 0 || slot >= len(jlandHotbar) {
		slot = 0
	}
	m.Slot = slot
	m.Seen = r.now().UnixMilli()
	return nil
}

// Position is the last reported position of a player, which is where the host
// measures their reach from.
func (r *jlandRoom) Position(member string) (float64, float64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, ok := r.members[member]
	if !ok {
		return 0, 0, false
	}
	return m.X, m.Y, true
}

// Say posts a message from a player. Control characters are stripped and the
// length is bounded, because the text is drawn on a screen.
func (r *jlandRoom) Say(member, text string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, ok := r.members[member]
	if !ok {
		return errJlandUnknownMember
	}
	text = partyCleanLabel(strings.Join(strings.Fields(text), " "), jlandNetChatLimit)
	if text == "" {
		return errors.New("the message is empty")
	}
	now := r.now()
	if last, ok := r.lastChat[member]; ok && now.Sub(last) < jlandNetChatGap {
		return errJlandTooFast
	}
	r.lastChat[member] = now
	r.appendChatLocked(m.Name, text, "", member)
	r.version++
	return nil
}

// SayAs adds a line in someone else's name (the host's own chat, or a line
// mirrored from the community channel). A name from the network is bounded.
func (r *jlandRoom) SayAs(name, text, source string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	text = partyCleanLabel(strings.Join(strings.Fields(text), " "), jlandNetChatLimit)
	if text == "" {
		return
	}
	r.appendChatLocked(partyMemberName(name), text, source, "")
	r.version++
}

func (r *jlandRoom) appendChatLocked(name, text, source, member string) jlandChatLine {
	line := jlandChatLine{ID: r.nextChat, Name: name, Text: text, At: r.now().UnixMilli(), Source: source, Member: member}
	r.nextChat++
	r.chat = append(r.chat, line)
	if len(r.chat) > jlandNetMaxChat {
		r.chat = append([]jlandChatLine(nil), r.chat[len(r.chat)-jlandNetMaxChat:]...)
	}
	return line
}

// Leave removes a player at once instead of waiting for the TTL.
func (r *jlandRoom) Leave(member string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.members[member]; ok {
		delete(r.members, member)
		delete(r.lastChat, member)
		delete(r.rejects, member)
		r.version++
	}
}

// Reject counts an edit the host would not take.
func (r *jlandRoom) Reject(member string) {
	r.mu.Lock()
	r.rejects[member]++
	r.mu.Unlock()
}

// RecordEdits gives every edit in the batch its revision number and keeps it
// for the clients that have not asked yet. It runs on the host's main loop, so
// the revision order is exactly the order the world changed in.
func (r *jlandRoom) RecordEdits(edits []jlandEdit) int {
	if len(edits) == 0 {
		return r.LastRev()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range edits {
		r.lastRev++
		if r.lastRev == 0 {
			r.lastRev = 1
		}
		e.Rev = r.lastRev
		r.edits = append(r.edits, e)
	}
	if len(r.edits) > jlandNetEditRing {
		r.edits = append([]jlandEdit(nil), r.edits[len(r.edits)-jlandNetEditRing:]...)
	}
	if len(r.edits) > 0 {
		r.firstRev = r.edits[0].Rev
	}
	r.version++
	return r.lastRev
}

// LastRev is the newest revision the room has handed out.
func (r *jlandRoom) LastRev() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastRev
}

// WorldPublished reports whether a joiner would receive a world.
func (r *jlandRoom) WorldPublished() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.world != nil && len(r.world.Tiles) == r.world.W*r.world.H
}

// PublishWorld replaces the snapshot joiners load, stamped with the revision
// the world is at.
func (r *jlandRoom) PublishWorld(w *jlandNetWorld) {
	if w == nil {
		return
	}
	r.mu.Lock()
	w.Rev = r.lastRev
	r.world = w
	r.mu.Unlock()
}

// JoinPayload is what a new joiner receives: the world and the state it starts
// from. A nil world means the host has not published one yet.
func (r *jlandRoom) JoinPayload(member string) (jlandNetWorld, jlandNetState) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var world jlandNetWorld
	if r.world != nil {
		world = *jlandCloneWorld(r.world)
	}
	world.Protocol = jlandNetProtocol
	world.Rev = r.lastRev
	return world, r.stateLocked(0, 0, member)
}

// State answers a poll: everything after the client's two cursors.
func (r *jlandRoom) State(rev, chatAfter int, member string) jlandNetState {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stateLocked(rev, chatAfter, member)
}

func (r *jlandRoom) stateLocked(rev, chatAfter int, member string) jlandNetState {
	// A player whose device has gone quiet is out of the world before the
	// state is built, so the count and the player list never show a ghost.
	r.pruneLocked()
	now := r.now()
	st := jlandNetState{
		Protocol:   jlandNetProtocol,
		Code:       r.code,
		Room:       r.name,
		HostAddr:   r.hostAddr,
		Rev:        r.lastRev,
		FirstRev:   r.firstRev,
		Version:    r.version,
		ServerTime: now.UnixMilli(),
		NextChat:   r.nextChat,
		Players:    r.playersLocked(),
	}
	if r.world != nil {
		st.Clock = r.world.Clock
	}
	for _, e := range r.edits {
		if e.Rev > rev {
			st.Edits = append(st.Edits, e)
		}
	}
	for _, line := range r.chat {
		if line.ID > chatAfter {
			st.Chat = append(st.Chat, line)
		}
	}
	if member != "" {
		st.Rejected = r.rejects[member]
		r.rejects[member] = 0
	}
	return st
}

// ChatLog returns the lines after id and the newest id, for the host's own
// screen: the host reads its chat from the same log joiners poll.
func (r *jlandRoom) ChatLog(after int) ([]jlandChatLine, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]jlandChatLine, 0, 4)
	for _, line := range r.chat {
		if line.ID > after {
			out = append(out, line)
		}
	}
	return out, r.nextChat - 1
}

// playersLocked copies the seated players, sorted so the list does not
// shuffle between polls.
func (r *jlandRoom) playersLocked() []jlandNetPlayer {
	out := make([]jlandNetPlayer, 0, len(r.members))
	for _, m := range r.members {
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Host != out[j].Host {
			return out[i].Host
		}
		if out[i].Name == out[j].Name {
			return out[i].ID < out[j].ID
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Players is a copy of the seated players. A player quiet for longer than
// the presence TTL is dropped here, as on any accessor: the host's frame loop
// reads Players every half second, so a friend whose device went away leaves
// the world and the count without waiting for someone else to join.
func (r *jlandRoom) Players() []jlandNetPlayer {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	return r.playersLocked()
}

// BeaconInfo describes the room for a discovery reply.
func (r *jlandRoom) BeaconInfo(port int) jlandNetBeaconInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	host := partyMemberName(r.name)
	for _, m := range r.members {
		if m.Host {
			host = m.Name
			break
		}
	}
	return jlandNetBeaconInfo{
		V:       1,
		App:     "JukaHub",
		Code:    r.code,
		Room:    r.name,
		Host:    host,
		Port:    port,
		Players: len(r.members),
	}
}

func (r *jlandRoom) pruneLocked() {
	cutoff := r.now().Add(-r.ttl).UnixMilli()
	for id, m := range r.members {
		if m.Host || m.Seen >= cutoff {
			continue
		}
		delete(r.members, id)
		delete(r.lastChat, id)
		delete(r.rejects, id)
		r.version++
	}
}
