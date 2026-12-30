package main

// jland_transport.go — carrying a JukaLand session over the LAN.
//
// The host runs a small HTTP server and every device, the host included, talks
// to it the same way (as Watch Party does). The host's main loop is the only
// writer of a world: a joiner's block change is queued here and applied by
// jlandNetTick on the next frame, then published as a numbered edit that every
// joiner's next poll picks up. Presence and chat never touch a world, so their
// handlers answer straight from the room.
//
// Hosts also answer a tiny UDP query ("JUKALAND?1") on the port above the
// session port, the way Watch Party rooms are found, so joining is a list and
// one press instead of typing an address on a D-pad. Typing an invite
// ("192.168.1.5:8320 ABCD2") still works, and a bare five-character code is
// looked up among the sessions nearby.
//
// The listener is plain HTTP on the LAN, guarded by the five-character code and
// a random member ID. It is not meant to be exposed to the internet; joining
// across networks needs port forwarding, which is why the invite names the
// address rather than assuming one.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// jlandDiscoveryQuery is the datagram a joiner broadcasts.
	jlandDiscoveryQuery = "JUKALAND?1"
	// jlandDiscoveryMaxReply bounds one reply; a real one is about 200 bytes.
	jlandDiscoveryMaxReply = 1024
	// jlandNearbyTTL keeps a session listed across a few dropped broadcasts.
	jlandNearbyTTL = 9 * time.Second
	// jlandDiscoveryInterval is the pause between scans while the sheet is up.
	jlandDiscoveryInterval = 2500 * time.Millisecond
	// jlandDiscoveryWait is how long one scan listens for answers.
	jlandDiscoveryWait = 1200 * time.Millisecond
	// jlandBeaconRepliesPerSecond caps how fast a host answers a scan.
	jlandBeaconRepliesPerSecond = 20
	// jlandMaxBody bounds one request body.
	jlandMaxBody = 64 << 10
	// jlandPollEvery and jlandPresenceEvery pace the client's traffic: a
	// block change is felt within about a fifth of a second, and a player's
	// own trail is smooth enough for a ghost.
	jlandPollEvery     = 150 * time.Millisecond
	jlandPresenceEvery = 250 * time.Millisecond
	jlandPublishEvery  = 2 * time.Second
)

// jlandNetPort is the TCP port a session listens on.
func jlandNetPort() int {
	if raw := strings.TrimSpace(os.Getenv("JUKAHUB_JLAND_PORT")); raw != "" {
		if p, err := strconv.Atoi(raw); err == nil && p > 0 && p < 65535 {
			return p
		}
	}
	return jlandNetDefaultPort
}

// jlandNetDiscoveryPort is the UDP port hosts answer scans on.
func jlandNetDiscoveryPort() int {
	if raw := strings.TrimSpace(os.Getenv("JUKAHUB_JLAND_DISCOVERY_PORT")); raw != "" {
		if p, err := strconv.Atoi(raw); err == nil && p > 0 && p < 65535 {
			return p
		}
	}
	return jlandNetPort() + 1
}

// jlandRequestURLRE is deliberately narrow: the session transport only ever
// speaks to a host under an /api/jland/ endpoint. Plain HTTP is for a host on
// this Wi-Fi; HTTPS is for an internet relay, which may live under a path
// prefix (https://relay.example.com/juka).
var jlandRequestURLRE = lazyRegexp(`^https?://(?:[A-Za-z0-9][A-Za-z0-9.-]{0,252}|\[[0-9A-Fa-f:.]*(?:%25[A-Za-z0-9._-]+)?\])(?::[0-9]{1,5})?(?:/[A-Za-z0-9._~-]+)*/api/jland/[A-Za-z0-9._~/?=&%+-]*$`)

// jlandSafeRequestURL refuses anything that is not a plain-HTTP request to a
// local or LAN host, or an HTTPS request to an internet relay, under
// /api/jland/.
func jlandSafeRequestURL(raw string) (string, error) {
	if !jlandRequestURLRE.MatchString(raw) {
		return "", errors.New("the session address is not a safe endpoint")
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" {
		return "", errors.New("the session address is not a safe endpoint")
	}
	switch u.Scheme {
	case "http":
		if !partyHostAllowed(u.Hostname()) {
			return "", errors.New("the session address is not a safe endpoint")
		}
	case "https":
		// A relay is a public address; keep cloud metadata services out of
		// reach even over TLS.
		if ip := partyHostIP(strings.ToLower(u.Hostname())); ip != nil && partyMetadataIP(ip) {
			return "", errors.New("the session address is not a safe endpoint")
		}
	default:
		return "", errors.New("the session address is not a safe endpoint")
	}
	if u.Fragment != "" || strings.Contains(u.Path, "..") || strings.Contains(u.RawPath, "..") {
		return "", errors.New("the session address is not a safe endpoint")
	}
	return raw, nil
}

func jlandNewRequest(ctx context.Context, method, raw string, body io.Reader) (*http.Request, error) {
	safe, err := jlandSafeRequestURL(raw)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return http.NewRequestWithContext(ctx, method, safe, body)
}

// ── Server ───────────────────────────────────────────────────────────────

// jlandEditReq is one joiner's block change, waiting for the host's next frame.
// room identifies the session it belongs to, so a request left over from an
// ended session is never applied by the next one.
type jlandEditReq struct {
	room   *jlandRoom
	member string
	x, y   float64
	edits  []jlandEdit
}

var jlandRemoteEdits = make(chan jlandEditReq, 128)

type jlandServer struct {
	room *jlandRoom

	mu   sync.Mutex
	srv  *http.Server
	ln   net.Listener
	port int
}

func newJlandServer(room *jlandRoom) *jlandServer { return &jlandServer{room: room} }

// jlandServerListenAddr is a test seam: a test binds to 127.0.0.1:0 instead of
// the fixed port on every interface.
var jlandServerListenAddr string

func (s *jlandServer) Start() error {
	addr := jlandServerListenAddr
	if addr == "" {
		addr = ":" + strconv.Itoa(jlandNetPort())
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// A second JukaHub, or a stray process, may hold the preferred port.
		// Any free one works because the invite carries the real port.
		ln, err = net.Listen("tcp", ":0")
		if err != nil {
			return err
		}
	}
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	s.mu.Lock()
	s.ln, s.srv = ln, srv
	s.port = ln.Addr().(*net.TCPAddr).Port
	s.mu.Unlock()

	host := localIPv4()
	if host == "" {
		host = "127.0.0.1"
	}
	s.room.SetHostAddr(net.JoinHostPort(host, strconv.Itoa(s.port)))

	go func() { _ = srv.Serve(ln) }()
	return nil
}

func (s *jlandServer) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.port
}

func (s *jlandServer) Stop() {
	s.mu.Lock()
	srv := s.srv
	s.srv, s.ln = nil, nil
	s.mu.Unlock()
	if srv == nil {
		return
	}
	// Close ends the listener and its open connections at once. A host leaving
	// the game must not wait out a timeout for a joiner's slow request: the
	// room is gone, so no late request can be answered anyway.
	_ = srv.Close()
}

// Invite is what one person reads to another: address plus code.
func (s *jlandServer) Invite() string {
	code, _ := s.room.CodeName()
	addr := ""
	if host := localIPv4(); host != "" {
		addr = net.JoinHostPort(host, strconv.Itoa(s.Port()))
	}
	return strings.TrimSpace(addr + " " + code)
}

func (s *jlandServer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/jland/join", s.guard(s.handleJoin))
	mux.HandleFunc("/api/jland/state", s.guard(s.handleState))
	mux.HandleFunc("/api/jland/world", s.guard(s.handleWorld))
	mux.HandleFunc("/api/jland/edit", s.guard(s.handleEdit))
	mux.HandleFunc("/api/jland/chat", s.guard(s.handleChat))
	mux.HandleFunc("/api/jland/leave", s.guard(s.handleLeave))
	return mux
}

func (s *jlandServer) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next(w, r)
	}
}

func jlandWriteJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func jlandDecodeJSON(w http.ResponseWriter, r *http.Request, dst interface{}) bool {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, jlandMaxBody)
	if err := json.NewDecoder(io.LimitReader(r.Body, jlandMaxBody)).Decode(dst); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return false
	}
	return true
}

func jlandError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, errJlandUnknownMember), errors.Is(err, errJlandUnknownRoom):
		status = http.StatusUnauthorized
	case errors.Is(err, errJlandFull):
		status = http.StatusConflict
	case errors.Is(err, errJlandTooFast):
		status = http.StatusTooManyRequests
	}
	http.Error(w, err.Error(), status)
}

func (s *jlandServer) handleJoin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code     string `json:"code"`
		Name     string `json:"name"`
		Protocol int    `json:"protocol"`
	}
	if !jlandDecodeJSON(w, r, &body) {
		return
	}
	if body.Protocol != 0 && body.Protocol != jlandNetProtocol {
		http.Error(w, "that JukaHub speaks another session version", http.StatusUpgradeRequired)
		return
	}
	code, _ := s.room.CodeName()
	if !strings.EqualFold(strings.TrimSpace(body.Code), code) {
		jlandError(w, errJlandUnknownRoom)
		return
	}
	if !s.room.WorldPublished() {
		// The host is still setting up its world; a joiner waits rather than
		// landing in a session with nothing to stand on.
		http.Error(w, errJlandNoWorld.Error(), http.StatusServiceUnavailable)
		return
	}
	id, err := s.room.Join(body.Name)
	if err != nil {
		jlandError(w, err)
		return
	}
	world, state := s.room.JoinPayload(id)
	jlandWriteJSON(w, http.StatusOK, jlandNetJoinReply{
		Protocol: jlandNetProtocol,
		MemberID: id,
		World:    world,
		State:    state,
	})
}

func (s *jlandServer) handleWorld(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	code := r.URL.Query().Get("code")
	member := r.URL.Query().Get("member")
	if err := s.room.Authorize(code, member); err != nil {
		jlandError(w, err)
		return
	}
	world, _ := s.room.JoinPayload(member)
	if world.W < 32 {
		http.Error(w, errJlandNoWorld.Error(), http.StatusServiceUnavailable)
		return
	}
	jlandWriteJSON(w, http.StatusOK, world)
}

func (s *jlandServer) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	code, member := q.Get("code"), q.Get("member")
	if err := s.room.Authorize(code, member); err != nil {
		jlandError(w, err)
		return
	}
	rev, _ := strconv.Atoi(q.Get("rev"))
	chat, _ := strconv.Atoi(q.Get("chat"))
	if x, err := strconv.ParseFloat(q.Get("x"), 64); err == nil {
		y, _ := strconv.ParseFloat(q.Get("y"), 64)
		facing, _ := strconv.Atoi(q.Get("facing"))
		slot, _ := strconv.Atoi(q.Get("slot"))
		_ = s.room.Presence(member, x, y, facing, slot)
	}
	jlandWriteJSON(w, http.StatusOK, s.room.State(rev, chat, member))
}

func (s *jlandServer) handleEdit(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code   string      `json:"code"`
		Member string      `json:"member"`
		Edits  []jlandEdit `json:"edits"`
	}
	if !jlandDecodeJSON(w, r, &body) {
		return
	}
	if err := s.room.Authorize(body.Code, body.Member); err != nil {
		jlandError(w, err)
		return
	}
	if len(body.Edits) == 0 {
		jlandWriteJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "rev": s.room.LastRev()})
		return
	}
	if len(body.Edits) > jlandNetMaxEditsPerRequest {
		body.Edits = body.Edits[:jlandNetMaxEditsPerRequest]
	}
	x, y, ok := s.room.Position(body.Member)
	if !ok {
		jlandError(w, errJlandUnknownMember)
		return
	}
	select {
	case jlandRemoteEdits <- jlandEditReq{room: s.room, member: body.Member, x: x, y: y, edits: body.Edits}:
	default:
		// The host's frame has not caught up; telling the client so is better
		// than growing an unbounded queue.
		http.Error(w, "the host is busy", http.StatusServiceUnavailable)
		return
	}
	jlandWriteJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "rev": s.room.LastRev()})
}

func (s *jlandServer) handleChat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code   string `json:"code"`
		Member string `json:"member"`
		Text   string `json:"text"`
	}
	if !jlandDecodeJSON(w, r, &body) {
		return
	}
	if err := s.room.Authorize(body.Code, body.Member); err != nil {
		jlandError(w, err)
		return
	}
	if err := s.room.Say(body.Member, body.Text); err != nil {
		jlandError(w, err)
		return
	}
	jlandWriteJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}

func (s *jlandServer) handleLeave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code   string `json:"code"`
		Member string `json:"member"`
	}
	if !jlandDecodeJSON(w, r, &body) {
		return
	}
	if err := s.room.Authorize(body.Code, body.Member); err != nil {
		jlandError(w, err)
		return
	}
	s.room.Leave(body.Member)
	jlandWriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ── Discovery (host side) ────────────────────────────────────────────────

type jlandBeacon struct {
	conn net.PacketConn
	info func() (jlandNetBeaconInfo, bool)
	done chan struct{}
}

// jlandBeaconListenAddr is a test seam ("127.0.0.1:0").
var jlandBeaconListenAddr string

func startJlandBeacon(info func() (jlandNetBeaconInfo, bool)) (*jlandBeacon, error) {
	addr := jlandBeaconListenAddr
	if addr == "" {
		addr = ":" + strconv.Itoa(jlandNetDiscoveryPort())
	}
	conn, err := net.ListenPacket("udp4", addr)
	if err != nil {
		return nil, err
	}
	b := &jlandBeacon{conn: conn, info: info, done: make(chan struct{})}
	go b.serve()
	return b, nil
}

func (b *jlandBeacon) serve() {
	defer close(b.done)
	buf := make([]byte, 64)
	window := time.Now()
	replies := 0
	for {
		n, from, err := b.conn.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(20 * time.Millisecond)
			continue
		}
		if strings.TrimSpace(string(buf[:n])) != jlandDiscoveryQuery {
			continue
		}
		if now := time.Now(); now.Sub(window) >= time.Second {
			window, replies = now, 0
		}
		if replies >= jlandBeaconRepliesPerSecond {
			continue
		}
		info, ok := b.info()
		if !ok {
			continue
		}
		data, err := json.Marshal(info)
		if err != nil || len(data) > jlandDiscoveryMaxReply {
			continue
		}
		replies++
		_, _ = b.conn.WriteTo(data, from)
	}
}

func (b *jlandBeacon) Stop() {
	if b == nil || b.conn == nil {
		return
	}
	_ = b.conn.Close()
	<-b.done
}

// ── Discovery (joiner side) ──────────────────────────────────────────────

// jlandDiscoveryTargetsOverride is a test seam: a scan sends to these instead
// of broadcasting.
var jlandDiscoveryTargetsOverride []string

func jlandParseBeacon(payload []byte, from *net.UDPAddr) (jlandNetNearby, bool) {
	if from == nil || from.IP == nil || len(payload) == 0 || len(payload) > jlandDiscoveryMaxReply {
		return jlandNetNearby{}, false
	}
	var info jlandNetBeaconInfo
	if err := json.Unmarshal(payload, &info); err != nil {
		return jlandNetNearby{}, false
	}
	if info.V != 1 || info.App != "JukaHub" || !partyCodeValid(info.Code) || info.Port <= 0 || info.Port > 65535 {
		return jlandNetNearby{}, false
	}
	players := info.Players
	if players < 0 {
		players = 0
	}
	if players > jlandNetMaxPlayers {
		players = jlandNetMaxPlayers
	}
	return jlandNetNearby{
		Addr:    net.JoinHostPort(from.IP.String(), strconv.Itoa(info.Port)),
		Code:    strings.ToUpper(info.Code),
		Room:    partyCleanLabel(info.Room, partyNameLimit),
		Host:    partyCleanLabel(info.Host, partyNameLimit),
		Players: players,
		Seen:    time.Now(),
	}, true
}

func jlandDiscoverOnce(ctx context.Context, wait time.Duration) ([]jlandNetNearby, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-stop:
		}
	}()

	targets := jlandDiscoveryTargetsOverride
	if len(targets) == 0 {
		targets = partyDiscoveryTargets(jlandNetDiscoveryPort())
	}
	query := []byte(jlandDiscoveryQuery)
	for _, target := range targets {
		if addr, err := net.ResolveUDPAddr("udp4", target); err == nil {
			_, _ = conn.WriteToUDP(query, addr)
		}
	}

	deadline := time.Now().Add(wait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	found := map[string]jlandNetNearby{}
	buf := make([]byte, jlandDiscoveryMaxReply+64)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(deadline)
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				break
			}
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				break
			}
			time.Sleep(20 * time.Millisecond)
			continue
		}
		if room, ok := jlandParseBeacon(buf[:n], from); ok {
			found[room.Addr+"|"+room.Code] = room
		}
	}
	out := make([]jlandNetNearby, 0, len(found))
	for _, r := range found {
		out = append(out, r)
	}
	jlandSortNearby(out)
	return out, ctx.Err()
}

func jlandSortNearby(rooms []jlandNetNearby) {
	sort.Slice(rooms, func(i, j int) bool {
		a, b := strings.ToLower(rooms[i].Room), strings.ToLower(rooms[j].Room)
		if a != b {
			return a < b
		}
		return rooms[i].Addr < rooms[j].Addr
	})
}

var jlandNearby struct {
	mu     sync.Mutex
	rooms  map[string]jlandNetNearby
	scans  int
	cancel context.CancelFunc
}

func jlandNearbyMerge(rooms []jlandNetNearby, now time.Time) {
	jlandNearby.mu.Lock()
	defer jlandNearby.mu.Unlock()
	if jlandNearby.rooms == nil {
		jlandNearby.rooms = map[string]jlandNetNearby{}
	}
	for _, r := range rooms {
		r.Seen = now
		jlandNearby.rooms[r.Addr+"|"+r.Code] = r
	}
	for key, r := range jlandNearby.rooms {
		if now.Sub(r.Seen) > jlandNearbyTTL {
			delete(jlandNearby.rooms, key)
		}
	}
	jlandNearby.scans++
}

// jlandNearbySnapshot returns the sessions heard recently.
func jlandNearbySnapshot() []jlandNetNearby {
	jlandNearby.mu.Lock()
	defer jlandNearby.mu.Unlock()
	out := make([]jlandNetNearby, 0, len(jlandNearby.rooms))
	now := time.Now()
	for _, r := range jlandNearby.rooms {
		if now.Sub(r.Seen) <= jlandNearbyTTL {
			out = append(out, r)
		}
	}
	jlandSortNearby(out)
	return out
}

// jlandNearbyByCode finds a listed session by its code.
func jlandNearbyByCode(code string) (jlandNetNearby, bool) {
	code = strings.ToUpper(strings.TrimSpace(code))
	for _, r := range jlandNearbySnapshot() {
		if r.Code == code {
			return r, true
		}
	}
	return jlandNetNearby{}, false
}

// jlandStartDiscovery scans the LAN while the session sheet is open.
func jlandStartDiscovery() {
	jlandStopDiscovery()
	ctx, cancel := context.WithCancel(context.Background())
	jlandNearby.mu.Lock()
	jlandNearby.cancel = cancel
	jlandNearby.rooms = map[string]jlandNetNearby{}
	jlandNearby.scans = 0
	jlandNearby.mu.Unlock()
	go func() {
		for {
			var rooms []jlandNetNearby
			if localIPv4() != "" {
				rooms, _ = jlandDiscoverOnce(ctx, jlandDiscoveryWait)
			}
			if ctx.Err() != nil {
				return
			}
			jlandNearbyMerge(rooms, time.Now())
			select {
			case <-ctx.Done():
				return
			case <-time.After(jlandDiscoveryInterval):
			}
		}
	}()
}

func jlandStopDiscovery() {
	jlandNearby.mu.Lock()
	cancel := jlandNearby.cancel
	jlandNearby.cancel = nil
	jlandNearby.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// ── Addresses ────────────────────────────────────────────────────────────

// jlandNormalizeBase accepts "1.2.3.4", "1.2.3.4:8320" or a full http URL.
func jlandNormalizeBase(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("enter the host address")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return "", errors.New("that does not look like an address")
	}
	if u.Scheme != "http" {
		return "", errors.New("the session address must be http")
	}
	host := u.Hostname()
	if !partyHostAllowed(host) {
		return "", errors.New("the session host must be a local or LAN address")
	}
	port := u.Port()
	if port == "" {
		port = strconv.Itoa(jlandNetDefaultPort)
	}
	if p, err := strconv.Atoi(port); err != nil || p <= 0 || p > 65535 {
		return "", errors.New("bad port in the address")
	}
	return (&url.URL{Scheme: "http", Host: net.JoinHostPort(host, port)}).String(), nil
}

// jlandParseInvite reads "192.168.1.5:8320 ABCD2", "192.168.1.5 ABCD2" or a
// bare code (which the caller looks up among the sessions nearby).
func jlandParseInvite(invite string) (baseURL, code string, err error) {
	fields := strings.Fields(strings.TrimSpace(invite))
	if len(fields) == 0 {
		return "", "", errors.New("enter a session code or address")
	}
	code = strings.ToUpper(fields[len(fields)-1])
	switch {
	case len(fields) == 1 && partyCodeValid(code):
		return "", code, nil
	case len(fields) == 1:
		// One word that is not a code: the address alone, with a port this
		// build's default.
		baseURL, err = jlandNormalizeBase(fields[0])
		return baseURL, "", err
	case !partyCodeValid(code):
		return "", "", errors.New("the session code is 5 characters")
	}
	baseURL, err = jlandNormalizeBase(strings.Join(fields[:len(fields)-1], " "))
	return baseURL, code, err
}

// ── Client ───────────────────────────────────────────────────────────────

// jlandNetUpdate is one answer from the host, handed to the main loop. A world
// answer carries only the world: the caller keeps the state it already has.
type jlandNetUpdate struct {
	state     jlandNetState
	world     *jlandNetWorld
	worldOnly bool
}

type jlandClient struct {
	baseURL  string
	code     string
	memberID string

	http   *http.Client
	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	rev      int
	chat     int
	inFlight bool
	// pushMu guards unsent, the answer the main loop has not taken yet (push).
	pushMu  sync.Mutex
	unsent  jlandUnsentUpdate
	lastErr string
	lastOK  time.Time
	tooOld  bool
	// tooOldSeq counts resync requests, so a world fetched for an older one
	// does not clear a newer refusal; fetching keeps one fetch in flight.
	tooOldSeq int
	fetching  bool

	updates chan jlandNetUpdate
	outbox  chan []jlandEdit
	chats   chan string
}

func jlandNewHTTP() *http.Client { return &http.Client{Timeout: 2500 * time.Millisecond} }

// jlandHTTPFactory is a seam for the loopback integration test.
var jlandHTTPFactory = jlandNewHTTP

func newJlandClient(baseURL, code, memberID string) *jlandClient {
	ctx, cancel := context.WithCancel(context.Background())
	c := &jlandClient{
		baseURL:  strings.TrimRight(baseURL, "/"),
		code:     strings.ToUpper(strings.TrimSpace(code)),
		memberID: memberID,
		http:     jlandHTTPFactory(),
		ctx:      ctx,
		cancel:   cancel,
		updates:  make(chan jlandNetUpdate, 4),
		outbox:   make(chan []jlandEdit, 16),
		chats:    make(chan string, 8),
	}
	go c.sendLoop()
	return c
}

// Join asks to sit down and returns the host's world and initial state.
func (c *jlandClient) Join(name string) (*jlandNetJoinReply, error) {
	body, _ := json.Marshal(map[string]interface{}{
		"code": c.code, "name": name, "protocol": jlandNetProtocol,
	})
	req, err := jlandNewRequest(c.ctx, http.MethodPost, c.baseURL+"/api/jland/join", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach the host: %w", netErrSentence(err))
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(jlandAnswerText(data, resp.Status))
	}
	var reply jlandNetJoinReply
	if err := json.Unmarshal(data, &reply); err != nil || reply.MemberID == "" {
		return nil, errors.New("the host returned an unreadable answer")
	}
	if reply.Protocol != jlandNetProtocol {
		return nil, errors.New("the host speaks another session version — update both devices")
	}
	c.memberID = reply.MemberID
	c.mu.Lock()
	c.rev = reply.World.Rev
	c.chat = reply.State.NextChat - 1
	c.mu.Unlock()
	return &reply, nil
}

func netErrSentence(err error) error {
	var ne net.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ne) && ne.Timeout():
		return errors.New("the host did not answer — check the code and that the device is still hosting")
	case jlandConnRefused(err):
		return errors.New("nothing is listening at that address — check the code and that the friend is still hosting")
	}
	return err
}

// jlandConnRefused reports whether a dial was refused rather than lost. The
// platform wording differs ("connection refused" on Linux, "No connection
// could be made…" on Windows), so both are recognised.
func jlandConnRefused(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{"connection refused", "actively refused", "no connection could be made"} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func jlandAnswerText(data []byte, fallback string) string {
	msg := strings.TrimSpace(string(data))
	if msg == "" {
		return fallback
	}
	if len(msg) > 120 {
		msg = msg[:120]
	}
	return msg
}

// Poll sends the local player's position and asks for what changed. It is
// always called from a goroutine: it must never hold up a frame.
func (c *jlandClient) Poll(x, y float64, facing, slot int) {
	c.mu.Lock()
	if c.inFlight {
		c.mu.Unlock()
		return
	}
	c.inFlight = true
	rev, chat := c.rev, c.chat
	c.mu.Unlock()

	q := url.Values{}
	q.Set("code", c.code)
	q.Set("member", c.memberID)
	q.Set("rev", strconv.Itoa(rev))
	q.Set("chat", strconv.Itoa(chat))
	q.Set("x", strconv.FormatFloat(x, 'f', 3, 64))
	q.Set("y", strconv.FormatFloat(y, 'f', 3, 64))
	q.Set("facing", strconv.Itoa(facing))
	q.Set("slot", strconv.Itoa(slot))
	target := c.baseURL + "/api/jland/state?" + q.Encode()

	state, err := c.getState(target)
	c.mu.Lock()
	c.inFlight = false
	if err != nil {
		c.lastErr = err.Error()
		c.mu.Unlock()
		return
	}
	c.lastErr = ""
	c.lastOK = time.Now()
	c.rev = state.Rev
	if state.NextChat-1 > c.chat {
		c.chat = state.NextChat - 1
	}
	if state.FirstRev > rev+1 || state.Rejected > 0 {
		c.tooOld = true
		c.tooOldSeq++
	}
	tooOld := c.tooOld
	c.mu.Unlock()

	c.push(jlandNetUpdate{state: state})
	if tooOld {
		go c.fetchWorld()
	}
}

func (c *jlandClient) getState(target string) (jlandNetState, error) {
	var state jlandNetState
	req, err := jlandNewRequest(c.ctx, http.MethodGet, target, nil)
	if err != nil {
		return state, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return state, netErrSentence(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return state, errors.New(jlandAnswerText(data, resp.Status))
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return state, errors.New("the host returned an unreadable answer")
	}
	if state.Protocol != jlandNetProtocol {
		return state, errors.New("the host speaks another session version")
	}
	return state, nil
}

// fetchWorld asks for the world again after a rejected edit or a long gap. A
// failed fetch leaves the request standing, so the next poll tries again
// instead of leaving the joiner out of step for good; one fetch runs at a time.
func (c *jlandClient) fetchWorld() {
	c.mu.Lock()
	if !c.tooOld || c.fetching || c.memberID == "" {
		c.mu.Unlock()
		return
	}
	c.fetching = true
	seq := c.tooOldSeq
	member := c.memberID
	c.mu.Unlock()

	done := func(ok bool) {
		c.mu.Lock()
		c.fetching = false
		if ok && c.tooOldSeq == seq {
			c.tooOld = false
		}
		c.mu.Unlock()
	}

	q := url.Values{}
	q.Set("code", c.code)
	q.Set("member", member)
	target := c.baseURL + "/api/jland/world?" + q.Encode()
	req, err := jlandNewRequest(c.ctx, http.MethodGet, target, nil)
	if err != nil {
		done(false)
		return
	}
	resp, err := c.http.Do(req)
	if err != nil {
		done(false)
		return
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != http.StatusOK {
		done(false)
		return
	}
	var world jlandNetWorld
	if err := json.Unmarshal(data, &world); err != nil || world.W < 32 {
		done(false)
		return
	}
	c.mu.Lock()
	if world.Rev > c.rev {
		c.rev = world.Rev
	}
	c.fetching = false
	if c.tooOldSeq == seq {
		c.tooOld = false
	}
	c.mu.Unlock()
	c.push(jlandNetUpdate{world: &world, worldOnly: true})
}

// push hands one answer to the main loop. An answer the channel cannot take is
// held and folded into the next one that gets in, never dropped: Poll has
// already moved the client's revision past it, so an edit thrown away here
// would never be asked for again and this joiner's world would drift from the
// host's. Holding (rather than merging into the channel's oldest answer) keeps
// every edit in revision order, which the apply loop relies on.
func (c *jlandClient) push(up jlandNetUpdate) {
	c.pushMu.Lock()
	defer c.pushMu.Unlock()
	if held := c.unsent; !held.empty() {
		up = jlandNetMergeUpdates(held.update(), up)
		c.unsent = jlandUnsentUpdate{}
	}
	select {
	case c.updates <- up:
		return
	default:
	}
	c.unsent = unsentFrom(up)
}

// jlandUnsentUpdate is one answer the main loop has not been handed yet: its
// edits and lines in arrival order, the newest world, and the revision it
// reached.
type jlandUnsentUpdate struct {
	edits     []jlandEdit
	chat      []jlandChatLine
	world     *jlandNetWorld
	worldOnly bool
	rev       int
}

func (u jlandUnsentUpdate) empty() bool {
	return len(u.edits) == 0 && len(u.chat) == 0 && u.world == nil
}

// update is the answer the held pieces make: a world answer when one came, and
// never world-only, because the state's rev and players still matter.
func (u jlandUnsentUpdate) update() jlandNetUpdate {
	return jlandNetUpdate{
		world: u.world,
		state: jlandNetState{Rev: u.rev, Edits: u.edits, Chat: u.chat},
	}
}

// unsentFrom keeps an answer the channel could not take. The edit ring bounds
// it, as it bounds the host's log: an answer older than the ring is worthless
// (the next poll sees the gap and asks for the world).
func unsentFrom(up jlandNetUpdate) jlandUnsentUpdate {
	u := jlandUnsentUpdate{world: up.world, worldOnly: up.worldOnly, rev: up.state.Rev}
	u.edits = append(u.edits, up.state.Edits...)
	if len(u.edits) > jlandNetEditRing {
		u.edits = append([]jlandEdit(nil), u.edits[len(u.edits)-jlandNetEditRing:]...)
	}
	u.chat = append(u.chat, up.state.Chat...)
	if len(u.chat) > jlandNetMaxChat {
		u.chat = append([]jlandChatLine(nil), u.chat[len(u.chat)-jlandNetMaxChat:]...)
	}
	return u
}

// SendEdits queues block changes for the host. A full queue drops the batch:
// the host's next snapshot brings the client back in step.
func (c *jlandClient) SendEdits(edits []jlandEdit) {
	if len(edits) == 0 {
		return
	}
	select {
	case c.outbox <- edits:
	default:
		// The queue is full: the block is already on the local screen, so ask
		// for the host's world again instead of leaving the two quietly apart.
		c.mu.Lock()
		c.tooOld = true
		c.tooOldSeq++
		c.mu.Unlock()
	}
}

// SendChat queues a message for the session.
func (c *jlandClient) SendChat(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	select {
	case c.chats <- text:
	default:
	}
}

func (c *jlandClient) sendLoop() {
	for {
		select {
		case <-c.ctx.Done():
			return
		case batch := <-c.outbox:
			all := append([]jlandEdit(nil), batch...)
			// One request can carry several edits, so quick building through
			// a relay does not need one round trip per block.
		drain:
			for len(all) < jlandNetMaxEditsPerRequest {
				select {
				case more := <-c.outbox:
					all = append(all, more...)
				default:
					break drain
				}
			}
			c.sendEditsBatch(all)
		case text := <-c.chats:
			c.post("/api/jland/chat", map[string]interface{}{
				"code": c.code, "member": c.memberID, "text": text,
			})
		}
	}
}

// sendEditsBatch sends edits in requests no larger than the host takes at
// once, keeping their order.
func (c *jlandClient) sendEditsBatch(batch []jlandEdit) {
	for len(batch) > 0 {
		n := len(batch)
		if n > jlandNetMaxEditsPerRequest {
			n = jlandNetMaxEditsPerRequest
		}
		c.post("/api/jland/edit", map[string]interface{}{
			"code": c.code, "member": c.memberID, "edits": batch[:n],
		})
		batch = batch[n:]
	}
}

// postRetry sends one message. It tries again after a short pause when the
// connection drops or the host is busy; a 4xx answer (wrong member, throttle,
// bad request) is final.
func (c *jlandClient) postRetry(path string, payload interface{}) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	delays := [...]time.Duration{150 * time.Millisecond, 300 * time.Millisecond}
	var last error
	for attempt := 0; attempt <= len(delays); attempt++ {
		if c.ctx.Err() != nil {
			return c.ctx.Err()
		}
		req, err := jlandNewRequest(c.ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.http.Do(req)
		retry := true
		if err != nil {
			last = netErrSentence(err)
		} else {
			data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				c.mu.Lock()
				c.lastErr = ""
				c.mu.Unlock()
				return nil
			}
			last = errors.New(jlandAnswerText(data, resp.Status))
			retry = resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode >= 500
		}
		if !retry || attempt >= len(delays) {
			break
		}
		select {
		case <-c.ctx.Done():
			return c.ctx.Err()
		case <-time.After(delays[attempt]):
		}
	}
	return last
}

// post sends one message and remembers a permanent failure. An edit that
// never reached the host marks the joiner for a world resync, so the screen
// and the host come back to the same world instead of drifting apart.
func (c *jlandClient) post(path string, payload interface{}) {
	err := c.postRetry(path, payload)
	if err == nil || c.ctx.Err() != nil {
		return
	}
	c.mu.Lock()
	c.lastErr = err.Error()
	if path == "/api/jland/edit" {
		c.tooOld = true
		c.tooOldSeq++
	}
	c.mu.Unlock()
}

// Close leaves the session and stops the sender. The goodbye is sent on its
// own goroutine with its own request: leaving the game must not wait on a
// slow host, or on a relay that is still holding a hook open (which can take
// many seconds). The host also drops a quiet player after the presence TTL,
// so a goodbye that does not land costs nothing.
func (c *jlandClient) Close() {
	if c == nil {
		return
	}
	if c.memberID != "" {
		body, _ := json.Marshal(map[string]string{"code": c.code, "member": c.memberID})
		if req, err := jlandNewRequest(context.Background(), http.MethodPost, c.baseURL+"/api/jland/leave", bytes.NewReader(body)); err == nil {
			req.Header.Set("Content-Type", "application/json")
			httpClient := c.http
			go func() {
				if resp, err := httpClient.Do(req); err == nil {
					resp.Body.Close()
				}
			}()
		}
	}
	c.cancel()
}

func (c *jlandClient) Err() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastErr
}
