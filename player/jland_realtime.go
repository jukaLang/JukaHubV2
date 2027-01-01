package main

// jland_realtime.go — the shared world's live link.
//
// The shared world's REST tables are polled every couple of seconds, which is
// fine for catching up but too slow to walk beside someone: a position written
// every two seconds is a person who lags two seconds behind. Supabase's
// Realtime service already listens on the same project, so every player opens
// one public channel for the world they are in and the channel carries what
// changes now: presence (who is here and where), movement, chat and block
// edits. REST stays underneath as the fallback for devices that cannot open
// the socket or while it reconnects.
//
// The socket runs on its own goroutine; the main thread only reads the roster
// and drains queued chat and block changes, so nothing here blocks a frame.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// jlandRealtimeMoveEvery paces movement broadcasts while a player is
	// moving: twenty a second is smooth enough to draw, and an idle player
	// sends nothing.
	jlandRealtimeMoveEvery = 50 * time.Millisecond
	// jlandRealtimeTrackEvery refreshes presence with the current position,
	// so someone walking in sees where everyone is even if nobody is moving.
	jlandRealtimeTrackEvery = 4 * time.Second
	jlandRealtimeHeartbeat  = 20 * time.Second
	jlandRealtimeRetryMin   = 1 * time.Second
	jlandRealtimeRetryMax   = 15 * time.Second
	jlandRealtimeJoinWait   = 10 * time.Second
	jlandRealtimeWriteWait  = 5 * time.Second
	jlandRealtimeHandshake  = 8 * time.Second
	jlandRealtimeReadLimit  = 64 << 10
	jlandRealtimeRosterMax  = 128
	jlandRealtimeChatQueue  = 64
	jlandRealtimeEditQueue  = 512
	jlandRealtimeOutQueue   = 128
)

// jlandRealtimeBase is the Realtime websocket root. A variable so a test can
// point the client at a local fake, the same way jlandSupabaseBase is.
var jlandRealtimeBase = strings.Replace(jlandSupabaseURL, "https://", "wss://", 1) + "/realtime/v1/websocket"

var errJlandRealtimeStopped = errors.New("realtime stopped")

// jlandRealtimeSelf is where this player is right now, as the worker reads it
// for presence tracks and movement broadcasts.
type jlandRealtimeSelf struct {
	Name   string
	X, Y   float64
	Facing int
}

// jlandRealtimePlayer is one other player in the shared world's channel.
type jlandRealtimePlayer struct {
	Key    string
	Name   string
	X, Y   float64
	Facing int
	Seen   time.Time
}

type jlandRealtimeChatEvent struct {
	Name string
	Text string
}

type jlandRealtimeEditEvent struct {
	X, Y, Tile int
}

// jlandRealtimeOut is a message from the main thread to the worker.
type jlandRealtimeOut struct {
	kind       string
	name, text string
	x, y, tile int
}

type jlandRealtimeClient struct {
	id    uint64
	world int64
	topic string
	key   string // owned by the worker goroutine
	stop  chan struct{}
	done  chan struct{}
	out   chan jlandRealtimeOut
}

// jlandRealtime is what the worker and the main thread share. The worker fills
// the roster and queues what arrived; the main thread reads copies and drains
// the queues.
var jlandRealtime struct {
	mu        sync.Mutex
	id        uint64
	world     int64
	w, h      int
	topic     string
	key       string
	connected bool
	ready     bool
	roster    map[string]jlandRealtimePlayer
	chats     []jlandRealtimeChatEvent
	edits     []jlandRealtimeEditEvent
	self      jlandRealtimeSelf
}

// jlandRealtimeMain is the main thread's own state: which client is running
// and what this player last sent.
var jlandRealtimeMain struct {
	client     *jlandRealtimeClient
	world      int64
	startedAt  time.Time
	sent       bool
	lastMoveAt time.Time
	lastX      float64
	lastY      float64
	lastFacing int
}

// jlandRealtimeURL builds the authenticated websocket address from the base.
func jlandRealtimeURL() string {
	return strings.TrimRight(jlandRealtimeBase, "/") + "?apikey=" + url.QueryEscape(jlandSupabaseKey) + "&vsn=1.0.0"
}

// jlandRealtimeStart opens a client for one world. The caller stops any
// previous client first.
func jlandRealtimeStart(world int64, w, h int) *jlandRealtimeClient {
	topic := fmt.Sprintf("realtime:jukaland-world-%d", world)
	jlandRealtime.mu.Lock()
	jlandRealtime.id++
	id := jlandRealtime.id
	jlandRealtime.world = world
	jlandRealtime.w, jlandRealtime.h = w, h
	jlandRealtime.topic = topic
	jlandRealtime.key = ""
	jlandRealtime.connected = false
	jlandRealtime.ready = false
	jlandRealtime.roster = nil
	jlandRealtime.chats = nil
	jlandRealtime.edits = nil
	jlandRealtime.mu.Unlock()
	c := &jlandRealtimeClient{
		id:    id,
		world: world,
		topic: topic,
		stop:  make(chan struct{}),
		done:  make(chan struct{}),
		out:   make(chan jlandRealtimeOut, jlandRealtimeOutQueue),
	}
	go jlandRealtimeRun(c)
	return c
}

// jlandRealtimeStop closes the live link and leaves the channel: the presence
// untrack lets the other players see this player leave at once. Main thread.
func jlandRealtimeStop() {
	c := jlandRealtimeMain.client
	jlandRealtimeMain.client = nil
	jlandRealtimeMain.world = 0
	jlandRealtimeMain.sent = false
	jlandRealtimeMain.lastMoveAt = time.Time{}
	jlandRealtime.mu.Lock()
	jlandRealtime.id++
	jlandRealtime.world = 0
	jlandRealtime.w, jlandRealtime.h = 0, 0
	jlandRealtime.topic = ""
	jlandRealtime.key = ""
	jlandRealtime.connected = false
	jlandRealtime.ready = false
	jlandRealtime.roster = nil
	jlandRealtime.chats = nil
	jlandRealtime.edits = nil
	jlandRealtime.mu.Unlock()
	if c == nil {
		return
	}
	select {
	case <-c.stop:
	default:
		close(c.stop)
	}
	select {
	case <-c.done:
	case <-time.After(250 * time.Millisecond):
	}
}

// jlandRealtimeDesiredWorld reports whether the shared world is on screen and
// should be live, and its id and size.
func jlandRealtimeDesiredWorld(g *jlandGame) (int64, int, int, bool) {
	if !jlandSupabaseEnabled.Load() || jlandNet.active() || g == nil || g.World == nil {
		return 0, 0, 0, false
	}
	jlandCloudSync.mu.Lock()
	have := jlandCloudSync.haveWorld
	world := jlandCloudSync.world
	jlandCloudSync.mu.Unlock()
	if !have || world.ID == 0 || g.Seed != world.ID || g.World.W != world.W || g.World.H != world.H {
		return 0, 0, 0, false
	}
	return world.ID, world.W, world.H, true
}

// jlandRealtimeTick runs once a frame on the main thread: keeps the socket
// pointed at the shared world on screen, applies what arrived (chat, block
// edits), broadcasts this player's movement when it changed, and updates the
// shared world's presence notices and speech bubbles.
func jlandRealtimeTick(g *jlandGame, config *Config, now uint64) {
	world, w, h, ok := jlandRealtimeDesiredWorld(g)
	if !ok {
		if jlandRealtimeMain.client != nil {
			jlandRealtimeStop()
		}
		return
	}
	if jlandRealtimeMain.client == nil || jlandRealtimeMain.world != world {
		if jlandRealtimeMain.client != nil {
			jlandRealtimeStop()
		}
		jlandRealtimeMain.client = jlandRealtimeStart(world, w, h)
		jlandRealtimeMain.world = world
		jlandRealtimeMain.startedAt = time.Now()
		jlandRealtimeMain.sent = false
		jlandRealtimeMain.lastMoveAt = time.Time{}
	}
	c := jlandRealtimeMain.client
	name := jlandPresenceName(config)
	if name == "" {
		name = "Guest"
	}
	jlandRealtime.mu.Lock()
	if jlandRealtime.id == c.id {
		jlandRealtime.self = jlandRealtimeSelf{Name: name, X: g.P.X, Y: g.P.Y, Facing: g.P.Facing}
	}
	connected := jlandRealtime.id == c.id && jlandRealtime.connected
	chats := jlandRealtime.chats
	jlandRealtime.chats = nil
	edits := jlandRealtime.edits
	jlandRealtime.edits = nil
	jlandRealtime.mu.Unlock()

	for _, ch := range chats {
		jlandCloudAppendChat(ch.Name, ch.Text)
	}
	for _, ed := range edits {
		jlandCloudApplyRemoteEdit(g, ed)
	}

	if connected {
		moved := !jlandRealtimeMain.sent ||
			math.Abs(g.P.X-jlandRealtimeMain.lastX) > 0.01 ||
			math.Abs(g.P.Y-jlandRealtimeMain.lastY) > 0.01 ||
			g.P.Facing != jlandRealtimeMain.lastFacing
		nowT := time.Now()
		if moved && (jlandRealtimeMain.lastMoveAt.IsZero() || nowT.Sub(jlandRealtimeMain.lastMoveAt) >= jlandRealtimeMoveEvery) {
			select {
			case c.out <- jlandRealtimeOut{kind: "move"}:
				jlandRealtimeMain.sent = true
				jlandRealtimeMain.lastMoveAt = nowT
				jlandRealtimeMain.lastX, jlandRealtimeMain.lastY = g.P.X, g.P.Y
				jlandRealtimeMain.lastFacing = g.P.Facing
			default:
			}
		}
	} else {
		jlandRealtimeMain.sent = false
	}

	if jlandRT.lastCloudPresence == 0 || now < jlandRT.lastCloudPresence || now-jlandRT.lastCloudPresence >= 100 {
		jlandRT.lastCloudPresence = now
		jlandCloudPresenceTick()
	}
	jlandCloudChatBubbleTick()
}

// jlandRealtimePending reports whether the live link is still opening for this
// world. The shared world's first player count waits a moment for it so the
// REST fallback does not announce everyone already there as just arrived.
func jlandRealtimePending(world int64) bool {
	c := jlandRealtimeMain.client
	if c == nil || jlandRealtimeMain.world != world {
		return false
	}
	jlandRealtime.mu.Lock()
	opening := jlandRealtime.id == c.id && !jlandRealtime.ready
	jlandRealtime.mu.Unlock()
	if !opening {
		return false
	}
	return jlandRealtimeMain.startedAt.IsZero() || time.Since(jlandRealtimeMain.startedAt) < 3*time.Second
}

// jlandRealtimeReadyFor reports whether the live channel's presence roster has
// arrived for this world.
func jlandRealtimeReadyFor(world int64) bool {
	jlandRealtime.mu.Lock()
	defer jlandRealtime.mu.Unlock()
	return jlandRealtime.world == world && jlandRealtime.ready
}

func jlandRealtimeConnectedFor(c *jlandRealtimeClient) bool {
	if c == nil {
		return false
	}
	jlandRealtime.mu.Lock()
	defer jlandRealtime.mu.Unlock()
	return jlandRealtime.id == c.id && jlandRealtime.connected
}

// jlandRealtimeSendChat queues a chat line for the world's channel. It reports
// whether the live link took it; REST is the fallback when it did not.
func jlandRealtimeSendChat(name, text string) bool {
	c := jlandRealtimeMain.client
	if !jlandRealtimeConnectedFor(c) {
		return false
	}
	select {
	case c.out <- jlandRealtimeOut{kind: "chat", name: name, text: text}:
		return true
	default:
		return false
	}
}

// jlandRealtimeSendEdit broadcasts one block change to everyone in the shared
// world. The REST save still runs underneath so the world keeps its history.
func jlandRealtimeSendEdit(seed int64, x, y int, tile jlandTile) bool {
	c := jlandRealtimeMain.client
	if c == nil || seed == 0 {
		return false
	}
	jlandRealtime.mu.Lock()
	ok := jlandRealtime.id == c.id && jlandRealtime.connected && jlandRealtime.world == seed
	jlandRealtime.mu.Unlock()
	if !ok {
		return false
	}
	select {
	case c.out <- jlandRealtimeOut{kind: "edit", x: x, y: y, tile: int(tile)}:
		return true
	default:
		return false
	}
}

// ── The worker goroutine ──────────────────────────────────────────────────

func jlandRealtimeRun(c *jlandRealtimeClient) {
	defer close(c.done)
	backoff := jlandRealtimeRetryMin
	for {
		if jlandRealtimeStopped(c) {
			return
		}
		conn, err := jlandRealtimeDial(c)
		if err != nil {
			if jlandRealtimeStopped(c) {
				return
			}
			if !jlandRealtimeWait(c, backoff) {
				return
			}
			backoff = min(backoff*2, jlandRealtimeRetryMax)
			continue
		}
		backoff = jlandRealtimeRetryMin
		err = jlandRealtimeServe(c, conn)
		_ = conn.Close()
		jlandRealtimeNoteDisconnected(c)
		if jlandRealtimeStopped(c) || errors.Is(err, errJlandRealtimeStopped) {
			return
		}
		if !jlandRealtimeWait(c, backoff) {
			return
		}
		backoff = min(backoff*2, jlandRealtimeRetryMax)
	}
}

func jlandRealtimeStopped(c *jlandRealtimeClient) bool {
	select {
	case <-c.stop:
		return true
	default:
		return false
	}
}

func jlandRealtimeWait(c *jlandRealtimeClient, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-c.stop:
		return false
	case <-t.C:
		return true
	}
}

func jlandRealtimeDial(c *jlandRealtimeClient) (*websocket.Conn, error) {
	dialer := *websocket.DefaultDialer
	dialer.HandshakeTimeout = jlandRealtimeHandshake
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-c.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	conn, resp, err := dialer.DialContext(ctx, jlandRealtimeURL(), nil)
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	if err != nil {
		return nil, err
	}
	if jlandRealtimeStopped(c) {
		_ = conn.Close()
		return nil, errJlandRealtimeStopped
	}
	return conn, nil
}

func jlandRealtimeServe(c *jlandRealtimeClient, conn *websocket.Conn) error {
	conn.SetReadLimit(jlandRealtimeReadLimit)
	key := jlandRealtimeNewKey()
	c.key = key
	jlandRealtime.mu.Lock()
	if jlandRealtime.id != c.id {
		jlandRealtime.mu.Unlock()
		return errJlandRealtimeStopped
	}
	jlandRealtime.key = key
	jlandRealtime.connected = false
	jlandRealtime.ready = false
	jlandRealtime.roster = nil
	jlandRealtime.mu.Unlock()

	const joinRef = "1"
	join := map[string]any{
		"topic": c.topic,
		"event": "phx_join",
		"payload": map[string]any{
			"config": map[string]any{
				"broadcast": map[string]any{"ack": false, "self": false},
				"presence":  map[string]any{"key": key},
				"private":   false,
			},
			"access_token": jlandSupabaseKey,
		},
		"ref":      joinRef,
		"join_ref": joinRef,
	}
	if err := jlandRealtimeWrite(conn, join); err != nil {
		return err
	}

	frames := make(chan []byte, 64)
	readErr := make(chan error, 1)
	serveDone := make(chan struct{})
	defer close(serveDone)
	go func() {
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				readErr <- err
				return
			}
			select {
			case frames <- data:
			case <-c.stop:
				return
			case <-serveDone:
				return
			}
		}
	}()

	ref := 1
	joined := false
	joinAt := time.Now()
	lastTrack := time.Time{}
	lastBeat := time.Now()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.stop:
			if joined {
				jlandRealtimeLeave(conn, c.topic, joinRef, &ref)
			}
			return errJlandRealtimeStopped
		case err := <-readErr:
			return err
		case data := <-frames:
			joinOK, newPeers, err := jlandRealtimeHandleFrame(c, data, joinRef)
			if err != nil {
				return err
			}
			if joinOK && !joined {
				joined = true
				jlandRealtime.mu.Lock()
				if jlandRealtime.id == c.id {
					jlandRealtime.connected = true
				}
				jlandRealtime.mu.Unlock()
				if err := jlandRealtimeSendTrack(conn, c, joinRef, &ref); err != nil {
					return err
				}
				lastTrack = time.Now()
			}
			if joined && newPeers {
				if err := jlandRealtimeSendSelfMove(conn, c, joinRef, &ref); err != nil {
					return err
				}
			}
		case out := <-c.out:
			if !joined {
				continue
			}
			var err error
			switch out.kind {
			case "move":
				err = jlandRealtimeSendSelfMove(conn, c, joinRef, &ref)
			case "chat":
				err = jlandRealtimeSendBroadcast(conn, c, joinRef, &ref, "chat", map[string]any{
					"key": c.key, "name": out.name, "text": out.text,
				})
			case "edit":
				err = jlandRealtimeSendBroadcast(conn, c, joinRef, &ref, "edit", map[string]any{
					"key": c.key, "x": out.x, "y": out.y, "tile": out.tile,
				})
			}
			if err != nil {
				return err
			}
		case <-ticker.C:
			now := time.Now()
			if !joined {
				if now.Sub(joinAt) > jlandRealtimeJoinWait {
					return errors.New("realtime join timed out")
				}
				continue
			}
			if lastTrack.IsZero() || now.Sub(lastTrack) >= jlandRealtimeTrackEvery {
				if err := jlandRealtimeSendTrack(conn, c, joinRef, &ref); err != nil {
					return err
				}
				lastTrack = now
			}
			if now.Sub(lastBeat) >= jlandRealtimeHeartbeat {
				if err := jlandRealtimeWrite(conn, map[string]any{
					"topic": "phoenix", "event": "heartbeat", "payload": map[string]any{},
					"ref": strconv.Itoa(jlandRealtimeNextRef(&ref)),
				}); err != nil {
					return err
				}
				lastBeat = now
			}
		}
	}
}

func jlandRealtimeNewKey() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "p" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b[:])
}

func jlandRealtimeNextRef(ref *int) int {
	*ref++
	return *ref
}

func jlandRealtimeWrite(conn *websocket.Conn, msg any) error {
	_ = conn.SetWriteDeadline(time.Now().Add(jlandRealtimeWriteWait))
	return conn.WriteJSON(msg)
}

func jlandRealtimeSendTrack(conn *websocket.Conn, c *jlandRealtimeClient, joinRef string, ref *int) error {
	jlandRealtime.mu.Lock()
	self := jlandRealtime.self
	ok := jlandRealtime.id == c.id
	jlandRealtime.mu.Unlock()
	if !ok {
		return errJlandRealtimeStopped
	}
	name := self.Name
	if name == "" {
		name = "Guest"
	}
	return jlandRealtimeWrite(conn, map[string]any{
		"topic": c.topic,
		"event": "presence",
		"payload": map[string]any{
			"type":  "presence",
			"event": "track",
			"payload": map[string]any{
				"name": name, "x": self.X, "y": self.Y, "facing": self.Facing,
			},
		},
		"ref":      strconv.Itoa(jlandRealtimeNextRef(ref)),
		"join_ref": joinRef,
	})
}

func jlandRealtimeSendSelfMove(conn *websocket.Conn, c *jlandRealtimeClient, joinRef string, ref *int) error {
	jlandRealtime.mu.Lock()
	self := jlandRealtime.self
	key := jlandRealtime.key
	ok := jlandRealtime.id == c.id
	jlandRealtime.mu.Unlock()
	if !ok {
		return errJlandRealtimeStopped
	}
	name := self.Name
	if name == "" {
		name = "Guest"
	}
	return jlandRealtimeSendBroadcast(conn, c, joinRef, ref, "move", map[string]any{
		"key": key, "name": name, "x": self.X, "y": self.Y, "facing": self.Facing,
	})
}

func jlandRealtimeSendBroadcast(conn *websocket.Conn, c *jlandRealtimeClient, joinRef string, ref *int, event string, payload any) error {
	return jlandRealtimeWrite(conn, map[string]any{
		"topic": c.topic,
		"event": "broadcast",
		"payload": map[string]any{
			"type": "broadcast", "event": event, "payload": payload,
		},
		"ref":      strconv.Itoa(jlandRealtimeNextRef(ref)),
		"join_ref": joinRef,
	})
}

func jlandRealtimeLeave(conn *websocket.Conn, topic, joinRef string, ref *int) {
	_ = jlandRealtimeWrite(conn, map[string]any{
		"topic": topic,
		"event": "presence",
		"payload": map[string]any{
			"type": "presence", "event": "untrack", "payload": map[string]any{},
		},
		"ref":      strconv.Itoa(jlandRealtimeNextRef(ref)),
		"join_ref": joinRef,
	})
	_ = jlandRealtimeWrite(conn, map[string]any{
		"topic":    topic,
		"event":    "phx_leave",
		"payload":  map[string]any{},
		"ref":      strconv.Itoa(jlandRealtimeNextRef(ref)),
		"join_ref": joinRef,
	})
}

// ── Frames ────────────────────────────────────────────────────────────────

type jlandRealtimeMeta struct {
	Name   string  `json:"name"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Facing int     `json:"facing"`
}

type jlandRealtimePresenceEntry struct {
	Metas []jlandRealtimeMeta `json:"metas"`
}

func jlandRealtimeHandleFrame(c *jlandRealtimeClient, data []byte, joinRef string) (joinOK, newPeers bool, err error) {
	var f struct {
		Ref     string          `json:"ref"`
		Event   string          `json:"event"`
		Topic   string          `json:"topic"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return false, false, nil
	}
	switch f.Event {
	case "phx_reply":
		if f.Ref != joinRef {
			return false, false, nil
		}
		var p struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal(f.Payload, &p); err != nil {
			return false, false, nil
		}
		if p.Status == "ok" {
			return true, false, nil
		}
		return false, false, fmt.Errorf("realtime join %s", p.Status)
	case "presence_state":
		jlandRealtimeApplyPresenceState(c, f.Payload)
	case "presence_diff":
		newPeers = jlandRealtimeApplyPresenceDiff(c, f.Payload)
	case "broadcast":
		jlandRealtimeApplyBroadcast(c, f.Payload)
	case "phx_error", "phx_close":
		if f.Topic == c.topic {
			return false, false, errors.New("realtime channel closed")
		}
	}
	return false, false, nil
}

func jlandRealtimeCleanName(s string) string {
	return partyCleanLabel(strings.Join(strings.Fields(s), " "), jlandChatNameLimit)
}

func jlandRealtimeFacing(f int) int {
	switch {
	case f < 0:
		return -1
	case f > 0:
		return 1
	}
	return 0
}

func jlandRealtimeClampPlayer(key, name string, x, y float64, facing, w, h int, at time.Time) jlandRealtimePlayer {
	name = jlandRealtimeCleanName(name)
	if key == "" || name == "" {
		return jlandRealtimePlayer{}
	}
	return jlandRealtimePlayer{
		Key:    key,
		Name:   name,
		X:      jlandNetCoord(x, float64(w)),
		Y:      jlandNetCoord(y, float64(h+2)),
		Facing: jlandRealtimeFacing(facing),
		Seen:   at,
	}
}

func jlandRealtimeApplyPresenceState(c *jlandRealtimeClient, raw json.RawMessage) {
	var state map[string]jlandRealtimePresenceEntry
	if err := json.Unmarshal(raw, &state); err != nil {
		return
	}
	jlandRealtime.mu.Lock()
	defer jlandRealtime.mu.Unlock()
	if jlandRealtime.id != c.id {
		return
	}
	now := time.Now()
	roster := make(map[string]jlandRealtimePlayer, len(state))
	for key, entry := range state {
		if len(roster) >= jlandRealtimeRosterMax {
			break
		}
		if len(entry.Metas) == 0 {
			continue
		}
		meta := entry.Metas[len(entry.Metas)-1]
		p := jlandRealtimeClampPlayer(key, meta.Name, meta.X, meta.Y, meta.Facing, jlandRealtime.w, jlandRealtime.h, now)
		if p.Key == "" {
			continue
		}
		roster[key] = p
	}
	jlandRealtime.roster = roster
	if len(roster) > 0 {
		jlandRealtime.ready = true
	}
}

func jlandRealtimeApplyPresenceDiff(c *jlandRealtimeClient, raw json.RawMessage) bool {
	var diff struct {
		Joins  map[string]jlandRealtimePresenceEntry `json:"joins"`
		Leaves map[string]jlandRealtimePresenceEntry `json:"leaves"`
	}
	if err := json.Unmarshal(raw, &diff); err != nil {
		return false
	}
	jlandRealtime.mu.Lock()
	defer jlandRealtime.mu.Unlock()
	if jlandRealtime.id != c.id {
		return false
	}
	if jlandRealtime.roster == nil {
		jlandRealtime.roster = make(map[string]jlandRealtimePlayer)
	}
	existing := make(map[string]bool, len(diff.Joins))
	for key := range diff.Joins {
		_, existing[key] = jlandRealtime.roster[key]
	}
	for key := range diff.Leaves {
		delete(jlandRealtime.roster, key)
	}
	now := time.Now()
	newPeers := false
	for key, entry := range diff.Joins {
		if len(entry.Metas) == 0 {
			continue
		}
		if _, ok := jlandRealtime.roster[key]; !ok && len(jlandRealtime.roster) >= jlandRealtimeRosterMax {
			continue
		}
		meta := entry.Metas[len(entry.Metas)-1]
		p := jlandRealtimeClampPlayer(key, meta.Name, meta.X, meta.Y, meta.Facing, jlandRealtime.w, jlandRealtime.h, now)
		if p.Key == "" {
			continue
		}
		jlandRealtime.roster[key] = p
		if key == c.key {
			jlandRealtime.ready = true
		} else if !existing[key] {
			newPeers = true
		}
	}
	return newPeers
}

func jlandRealtimeApplyBroadcast(c *jlandRealtimeClient, raw json.RawMessage) {
	var msg struct {
		Type    string          `json:"type"`
		Event   string          `json:"event"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return
	}
	switch msg.Event {
	case "move":
		var m struct {
			Key    string  `json:"key"`
			Name   string  `json:"name"`
			X      float64 `json:"x"`
			Y      float64 `json:"y"`
			Facing int     `json:"facing"`
		}
		if err := json.Unmarshal(msg.Payload, &m); err != nil {
			return
		}
		jlandRealtime.mu.Lock()
		defer jlandRealtime.mu.Unlock()
		if jlandRealtime.id != c.id || m.Key == "" || m.Key == c.key {
			return
		}
		if jlandRealtime.roster == nil {
			jlandRealtime.roster = make(map[string]jlandRealtimePlayer)
		}
		old, had := jlandRealtime.roster[m.Key]
		name := m.Name
		if strings.TrimSpace(name) == "" && had {
			name = old.Name
		}
		if _, ok := jlandRealtime.roster[m.Key]; !ok && len(jlandRealtime.roster) >= jlandRealtimeRosterMax {
			return
		}
		p := jlandRealtimeClampPlayer(m.Key, name, m.X, m.Y, m.Facing, jlandRealtime.w, jlandRealtime.h, time.Now())
		if p.Key == "" {
			return
		}
		jlandRealtime.roster[m.Key] = p
	case "chat":
		var m struct {
			Key  string `json:"key"`
			Name string `json:"name"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(msg.Payload, &m); err != nil {
			return
		}
		name := jlandRealtimeCleanName(m.Name)
		text := partyCleanLabel(strings.Join(strings.Fields(m.Text), " "), jlandNetChatLimit)
		if name == "" || text == "" {
			return
		}
		jlandRealtime.mu.Lock()
		defer jlandRealtime.mu.Unlock()
		if jlandRealtime.id != c.id || m.Key == c.key {
			return
		}
		if len(jlandRealtime.chats) >= jlandRealtimeChatQueue {
			return
		}
		jlandRealtime.chats = append(jlandRealtime.chats, jlandRealtimeChatEvent{Name: name, Text: text})
	case "edit":
		var m struct {
			Key  string `json:"key"`
			X    int    `json:"x"`
			Y    int    `json:"y"`
			Tile int    `json:"tile"`
		}
		if err := json.Unmarshal(msg.Payload, &m); err != nil {
			return
		}
		jlandRealtime.mu.Lock()
		defer jlandRealtime.mu.Unlock()
		if jlandRealtime.id != c.id || m.Key == c.key {
			return
		}
		if m.X < 0 || m.Y < 0 || m.X >= jlandRealtime.w || m.Y >= jlandRealtime.h {
			return
		}
		if len(jlandRealtime.edits) >= jlandRealtimeEditQueue {
			return
		}
		jlandRealtime.edits = append(jlandRealtime.edits, jlandRealtimeEditEvent{X: m.X, Y: m.Y, Tile: m.Tile})
	}
}

func jlandRealtimeNoteDisconnected(c *jlandRealtimeClient) {
	jlandRealtime.mu.Lock()
	if jlandRealtime.id == c.id {
		jlandRealtime.connected = false
		jlandRealtime.ready = false
		jlandRealtime.key = ""
		jlandRealtime.roster = nil
	}
	jlandRealtime.mu.Unlock()
}
