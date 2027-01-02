package main

// multiplayer.go — the Multiplayer room model and its HTTP transport.
//
// One handheld hosts a room for a chosen game. The room picks the right way to
// play for that game and emulator:
//
//   - "netplay": the emulator has a link-play protocol (RetroArch Netplay or
//     PSP Ad-Hoc). Everyone runs the game on their own handheld with their own
//     controller; the room carries the netplay join link.
//   - "local": no link-play protocol for this emulator. One handheld runs the
//     game, and each friend who joins takes a P2–P4
//     seat. Their buttons and sticks are sent to the host, which creates a
//     virtual gamepad for each remote seat so the emulator sees local pads.
//
// Like Watch Party, the room can be hosted on the LAN or published on the
// internet through a temporary no-account HTTPS tunnel (multiplayer_online.go).
// The five-character room code and a random member ID guard every request, and
// client requests only ever go to a LAN host or a recognised tunnel hostname.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	multiplayerDefaultPort = 8325
	multiplayerMaxSeats    = 4
	multiplayerPresenceTTL = 20 * time.Second
	multiplayerMaxBody     = 16 << 10
	multiplayerInputRate   = 40 // input posts per second per member
)

var (
	errMultiplayerUnknownRoom   = errors.New("no such multiplayer room")
	errMultiplayerUnknownMember = errors.New("not in this multiplayer room")
	errMultiplayerSeatTaken     = errors.New("that seat is taken")
	errMultiplayerFull          = errors.New("all four seats are taken")
)

// multiplayerMode is how a room's game is played.
type multiplayerMode string

const (
	multiplayerModeNetplay multiplayerMode = "netplay"
	multiplayerModeLocal   multiplayerMode = "local"
)

// multiplayerModeFor chooses the play mode from the game's console, the
// installed emulator and core. Pure apart from the installed-tool probes.
// It returns the mode and one sentence explaining the choice.
func multiplayerModeFor(game libraryGame) (multiplayerMode, string) {
	return multiplayerModeForWith(game, "")
}

// multiplayerModeForWith is multiplayerModeFor with an optional manual
// override ("" = automatic). An explicit choice is honoured even when the
// emulator check would have picked the other mode.
func multiplayerModeForWith(game libraryGame, override multiplayerMode) (multiplayerMode, string) {
	if override == multiplayerModeNetplay {
		return multiplayerModeNetplay, "Netplay (chosen): each friend runs the game on their own handheld with their own controller"
	}
	if override == multiplayerModeLocal {
		return multiplayerModeLocal, "Local controllers (chosen): one handheld runs the game and friends' controllers join it"
	}
	if strings.TrimSpace(game.System) == "" && strings.TrimSpace(game.Path) == "" {
		return multiplayerModeNetplay, "Pick a game and the room chooses Netplay or shared controllers for it"
	}
	system := strings.TrimSpace(game.System)
	if netplayIsPSP(system) {
		if ppssppActiveIni() == "" {
			return multiplayerModeLocal, "PSP link play lives in JukaHub's PPSSPP; install it from Emulators for online play, or share one screen locally"
		}
		return multiplayerModeNetplay, "PSP Ad-Hoc in JukaHub's PPSSPP: each friend joins on their own handheld with their own controller"
	}
	if note := netplaySupportNote(system); note != "" {
		return multiplayerModeLocal, note + " — one handheld runs the game and friends join their controllers to it"
	}
	if netplayRetroArchPath() == "" {
		return multiplayerModeLocal, "RetroArch is not installed — one handheld runs the game and friends join their controllers to it"
	}
	if core := netplayCorePath(system, netplayCoreDirs()); core != "" {
		return multiplayerModeNetplay, "RetroArch Netplay (" + netplayCoreLabel(core) + "): everyone runs the game on their own handheld with their own controller"
	}
	return multiplayerModeLocal, "The RetroArch core for this console is not installed — use one handheld with shared controllers, or install the core for Netplay"
}

// multiplayerPadState is one controller's buttons and sticks, as SDL numbers
// them. Buttons are a bitmask of sdl.CONTROLLER_BUTTON_*; axes are
// [leftX, leftY, rightX, rightY] in -32768..32767.
type multiplayerPadState struct {
	Buttons uint32   `json:"buttons"`
	Axes    [4]int16 `json:"axes"`
}

// multiplayerSeat is one joined player.
type multiplayerSeat struct {
	ID       string              `json:"id"`
	Port     int                 `json:"port"` // 1..4
	Name     string              `json:"name"`
	Host     bool                `json:"host"`
	LastSeen int64               `json:"last_seen_ms"`
	Pad      multiplayerPadState `json:"pad"`
}

// multiplayerSnapshot is the room's public state.
type multiplayerSnapshot struct {
	Code     string            `json:"code"`
	Mode     multiplayerMode   `json:"mode"`
	Game     string            `json:"game"`
	HostName string            `json:"host_name"`
	HostAddr string            `json:"host_addr,omitempty"`
	JoinLink string            `json:"join_link,omitempty"`
	Seats    []multiplayerSeat `json:"seats"`
	Version  int64             `json:"version"`
	ServerMs int64             `json:"server_ms"`
}

// multiplayerRoom is the host's authoritative room state.
type multiplayerRoom struct {
	mu sync.Mutex

	version  int64
	code     string
	mode     multiplayerMode
	game     string
	hostName string
	hostAddr string
	joinLink string
	seats    map[string]*multiplayerSeat
	rate     map[string]int64 // last input post in nanoseconds
	now      func() time.Time
	ttl      time.Duration
}

func multiplayerNewID() string {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%012x", time.Now().UnixNano()&0xffffffffffff)
	}
	return hex.EncodeToString(buf)
}

func newMultiplayerRoom(mode multiplayerMode, game, hostName string) *multiplayerRoom {
	return &multiplayerRoom{
		code:     partyNewCode(),
		mode:     mode,
		game:     partyCleanLabel(game, 80),
		hostName: partyMemberName(hostName),
		seats:    make(map[string]*multiplayerSeat),
		rate:     make(map[string]int64),
		now:      time.Now,
		ttl:      multiplayerPresenceTTL,
	}
}

func (r *multiplayerRoom) Code() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.code
}

func (r *multiplayerRoom) SetHostAddr(addr string) {
	r.mu.Lock()
	r.hostAddr = strings.TrimSpace(addr)
	r.mu.Unlock()
}

func (r *multiplayerRoom) SetJoinLink(link string) {
	r.mu.Lock()
	r.joinLink = strings.TrimSpace(link)
	r.version++
	r.mu.Unlock()
}

func (r *multiplayerRoom) pruneLocked() {
	cutoff := r.now().Add(-r.ttl).UnixMilli()
	for id, s := range r.seats {
		if s.LastSeen < cutoff {
			delete(r.seats, id)
			r.version++
		}
	}
}

func (r *multiplayerRoom) Join(name string, port int, host bool) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	taken := make(map[int]bool, multiplayerMaxSeats)
	for _, s := range r.seats {
		taken[s.Port] = true
	}
	if port <= 0 {
		// Guests take the lowest free seat from P2 up; the host's P1 is
		// reserved for whoever opens the room.
		first, last := 2, multiplayerMaxSeats
		if host {
			first, last = 1, multiplayerMaxSeats
		}
		for p := first; p <= last; p++ {
			if !taken[p] {
				port = p
				break
			}
		}
	}
	if port < 1 || port > multiplayerMaxSeats {
		return "", errMultiplayerFull
	}
	if taken[port] {
		return "", errMultiplayerSeatTaken
	}
	id := multiplayerNewID()
	r.seats[id] = &multiplayerSeat{
		ID:       id,
		Port:     port,
		Name:     partyMemberName(name),
		Host:     host,
		LastSeen: r.now().UnixMilli(),
	}
	r.version++
	return id, nil
}

func (r *multiplayerRoom) Authorize(code, member string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !strings.EqualFold(strings.TrimSpace(code), r.code) {
		return errMultiplayerUnknownRoom
	}
	if _, ok := r.seats[member]; !ok {
		return errMultiplayerUnknownMember
	}
	return nil
}

// IsHost reports whether member is the seat that opened the room.
func (r *multiplayerRoom) IsHost(member string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.seats[member]
	return ok && s.Host
}

func (r *multiplayerRoom) Heartbeat(member string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.seats[member]
	if !ok {
		return errMultiplayerUnknownMember
	}
	s.LastSeen = r.now().UnixMilli()
	r.pruneLocked()
	return nil
}

func (r *multiplayerRoom) SetPad(member string, pad multiplayerPadState) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.seats[member]
	if !ok {
		return errMultiplayerUnknownMember
	}
	now := r.now().UnixNano()
	if last := r.rate[member]; now-last < int64(time.Second)/multiplayerInputRate {
		return nil // drop an over-eager client's extra packet
	}
	r.rate[member] = now
	s.Pad = pad
	s.LastSeen = r.now().UnixMilli()
	return nil
}

func (r *multiplayerRoom) Leave(member string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.seats[member]; ok {
		delete(r.seats, member)
		delete(r.rate, member)
		r.version++
	}
}

func (r *multiplayerRoom) Snapshot() multiplayerSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	snap := multiplayerSnapshot{
		Code:     r.code,
		Mode:     r.mode,
		Game:     r.game,
		HostName: r.hostName,
		HostAddr: r.hostAddr,
		JoinLink: r.joinLink,
		Version:  r.version,
		ServerMs: r.now().UnixMilli(),
	}
	for _, s := range r.seats {
		snap.Seats = append(snap.Seats, *s)
	}
	sortMultiplayerSeats(snap.Seats)
	return snap
}

func sortMultiplayerSeats(seats []multiplayerSeat) {
	for i := 1; i < len(seats); i++ {
		for j := i; j > 0 && seats[j].Port < seats[j-1].Port; j-- {
			seats[j], seats[j-1] = seats[j-1], seats[j]
		}
	}
}

// multiplayerRemotePads returns the pad states of every seat except member.
func (r *multiplayerRoom) RemotePads(member string) map[int]multiplayerPadState {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	out := make(map[int]multiplayerPadState, multiplayerMaxSeats)
	for id, s := range r.seats {
		if id != member {
			out[s.Port] = s.Pad
		}
	}
	return out
}

// ── Server ──────────────────────────────────────────────────────────────────

var multiplayerRequestURLRE = lazyRegexp(`^https?://(?:[A-Za-z0-9][A-Za-z0-9.-]{0,252}|\[[0-9A-Fa-f:.]*(?:%25[A-Za-z0-9._-]+)?\])(?::[0-9]{1,5})?/api/multiplayer/[A-Za-z0-9._~/?=&%+-]*$`)

func multiplayerSafeRequestURL(raw string) (string, error) {
	if !multiplayerRequestURLRE.MatchString(raw) {
		return "", errors.New("the multiplayer address is not a safe endpoint")
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Fragment != "" || !partyEndpointAllowed(u.Scheme, u.Hostname()) {
		return "", errors.New("the multiplayer address is not a safe endpoint")
	}
	if u.Scheme == "https" && u.Port() != "" && u.Port() != "443" {
		return "", errors.New("the multiplayer address is not a safe endpoint")
	}
	if strings.Contains(u.Path, "..") || strings.Contains(u.RawPath, "..") {
		return "", errors.New("the multiplayer address is not a safe endpoint")
	}
	return raw, nil
}

type multiplayerServer struct {
	room *multiplayerRoom

	mu   sync.Mutex
	srv  *http.Server
	ln   net.Listener
	port int
}

func multiplayerPort() int {
	if raw := strings.TrimSpace(os.Getenv("JUKAHUB_MULTIPLAYER_PORT")); raw != "" {
		if p, err := strconv.Atoi(raw); err == nil && p > 0 && p < 65536 {
			return p
		}
	}
	return multiplayerDefaultPort
}

func newMultiplayerServer(room *multiplayerRoom) *multiplayerServer {
	return &multiplayerServer{room: room}
}

func (s *multiplayerServer) Start() error {
	ln, err := net.Listen("tcp", ":"+strconv.Itoa(multiplayerPort()))
	if err != nil {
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

func (s *multiplayerServer) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.port
}

func (s *multiplayerServer) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.srv != nil
}

func (s *multiplayerServer) Invite() string {
	return strings.TrimSpace(s.room.Snapshot().HostAddr + " " + s.room.Code())
}

func (s *multiplayerServer) Stop() {
	s.mu.Lock()
	srv := s.srv
	s.srv, s.ln = nil, nil
	s.mu.Unlock()
	if srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func (s *multiplayerServer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/room", s.guard(s.handleLanding))
	mux.HandleFunc("/api/multiplayer/join", s.guard(s.handleJoin))
	mux.HandleFunc("/api/multiplayer/state", s.guard(s.handleState))
	mux.HandleFunc("/api/multiplayer/inputs", s.guard(s.handleInputs))
	mux.HandleFunc("/api/multiplayer/input", s.guard(s.handleInput))
	mux.HandleFunc("/api/multiplayer/link", s.guard(s.handleLink))
	mux.HandleFunc("/api/multiplayer/leave", s.guard(s.handleLeave))
	return mux
}

func (s *multiplayerServer) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next(w, r)
	}
}

func multiplayerWriteJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func multiplayerDecodeJSON(w http.ResponseWriter, r *http.Request, dst interface{}) bool {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, multiplayerMaxBody)
	if err := json.NewDecoder(io.LimitReader(r.Body, multiplayerMaxBody)).Decode(dst); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return false
	}
	return true
}

func multiplayerError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, errMultiplayerUnknownMember), errors.Is(err, errMultiplayerUnknownRoom):
		status = http.StatusUnauthorized
	case errors.Is(err, errMultiplayerSeatTaken), errors.Is(err, errMultiplayerFull):
		status = http.StatusConflict
	}
	http.Error(w, err.Error(), status)
}

func (s *multiplayerServer) handleLanding(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	snap := s.room.Snapshot()
	known := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("code")), snap.Code)
	var body strings.Builder
	body.WriteString("<!doctype html><html><head><meta charset=\"utf-8\">")
	body.WriteString("<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">")
	body.WriteString("<title>JukaHub Multiplayer</title><style>")
	body.WriteString("body{font-family:system-ui,sans-serif;background:#0f172a;color:#e2e8f0;margin:0;padding:32px}")
	body.WriteString(".card{max-width:420px;margin:auto;background:#1e293b;border-radius:20px;padding:24px}")
	body.WriteString(".code{font-size:40px;letter-spacing:6px;font-weight:700;color:#55d8ff}p{line-height:1.5}")
	body.WriteString("</style></head><body><div class=\"card\"><h1>Multiplayer room</h1>")
	if known {
		body.WriteString("<p><b>" + html.EscapeString(snap.Game) + "</b> hosted by <b>" +
			html.EscapeString(snap.HostName) + "</b>.</p>")
		body.WriteString("<p class=\"code\">" + html.EscapeString(snap.Code) + "</p>")
		body.WriteString("<p>On a JukaHub handheld, open <b>Tools → Multiplayer room</b> and paste " +
			"the invite, or press <b>Join room</b> on the Chat message. Joining takes a seat.</p>")
		if snap.HostAddr != "" {
			body.WriteString("<p>Invite: " + html.EscapeString(snap.HostAddr+" "+snap.Code) + "</p>")
		}
	} else {
		body.WriteString("<p>A JukaHub Multiplayer room is running here. Ask the host for the room code.</p>")
	}
	if snap.JoinLink != "" {
		body.WriteString("<p>Netplay join link: " + html.EscapeString(snap.JoinLink) + "</p>")
	}
	body.WriteString("</div></body></html>")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body.String())
}

func (s *multiplayerServer) handleJoin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
		Name string `json:"name"`
		Port int    `json:"port"`
	}
	if !multiplayerDecodeJSON(w, r, &body) {
		return
	}
	if !strings.EqualFold(strings.TrimSpace(body.Code), s.room.Code()) {
		multiplayerError(w, errMultiplayerUnknownRoom)
		return
	}
	id, err := s.room.Join(body.Name, body.Port, false)
	if err != nil {
		multiplayerError(w, err)
		return
	}
	multiplayerWriteJSON(w, http.StatusOK, map[string]interface{}{
		"member":   id,
		"snapshot": s.room.Snapshot(),
	})
}

func (s *multiplayerServer) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	code, member := r.URL.Query().Get("code"), r.URL.Query().Get("member")
	if err := s.room.Authorize(code, member); err != nil {
		multiplayerError(w, err)
		return
	}
	if err := s.room.Heartbeat(member); err != nil {
		multiplayerError(w, err)
		return
	}
	multiplayerWriteJSON(w, http.StatusOK, s.room.Snapshot())
}

func (s *multiplayerServer) handleInputs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	code, member := r.URL.Query().Get("code"), r.URL.Query().Get("member")
	if err := s.room.Authorize(code, member); err != nil {
		multiplayerError(w, err)
		return
	}
	multiplayerWriteJSON(w, http.StatusOK, s.room.RemotePads(member))
}

func (s *multiplayerServer) handleInput(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code   string              `json:"code"`
		Member string              `json:"member"`
		Pad    multiplayerPadState `json:"pad"`
	}
	if !multiplayerDecodeJSON(w, r, &body) {
		return
	}
	if err := s.room.Authorize(body.Code, body.Member); err != nil {
		multiplayerError(w, err)
		return
	}
	if err := s.room.SetPad(body.Member, body.Pad); err != nil {
		multiplayerError(w, err)
		return
	}
	multiplayerWriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *multiplayerServer) handleLink(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code   string `json:"code"`
		Member string `json:"member"`
		Link   string `json:"link"`
	}
	if !multiplayerDecodeJSON(w, r, &body) {
		return
	}
	if err := s.room.Authorize(body.Code, body.Member); err != nil {
		multiplayerError(w, err)
		return
	}
	if !s.room.IsHost(body.Member) {
		http.Error(w, "only the host sets the join link", http.StatusForbidden)
		return
	}
	s.room.SetJoinLink(body.Link)
	multiplayerWriteJSON(w, http.StatusOK, s.room.Snapshot())
}

func (s *multiplayerServer) handleLeave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code   string `json:"code"`
		Member string `json:"member"`
	}
	if !multiplayerDecodeJSON(w, r, &body) {
		return
	}
	if err := s.room.Authorize(body.Code, body.Member); err != nil {
		multiplayerError(w, err)
		return
	}
	s.room.Leave(body.Member)
	multiplayerWriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ── Client ──────────────────────────────────────────────────────────────────

type multiplayerClient struct {
	mu sync.Mutex

	baseURL  string
	code     string
	memberID string
	http     *http.Client
	ctx      context.Context
	cancel   context.CancelFunc
	last     multiplayerSnapshot
	received time.Time
	lastErr  string
	inFlight bool
}

func newMultiplayerClient(baseURL, code, memberID string) *multiplayerClient {
	ctx, cancel := context.WithCancel(context.Background())
	timeout := 2500 * time.Millisecond
	if partyInviteIsOnline(baseURL) {
		timeout = 10 * time.Second
	}
	return &multiplayerClient{
		baseURL:  strings.TrimRight(baseURL, "/"),
		code:     strings.ToUpper(strings.TrimSpace(code)),
		memberID: memberID,
		http:     &http.Client{Timeout: timeout},
		ctx:      ctx,
		cancel:   cancel,
	}
}

func multiplayerNormalizeBase(raw string) (string, error) {
	return partyNormalizeBase(raw)
}

// multiplayerParseInvite reads "<host> <CODE>" (LAN or online tunnel).
func multiplayerParseInvite(invite string) (baseURL, code string, err error) {
	return partyParseInvite(invite)
}

func (c *multiplayerClient) newRequest(method, target string, body io.Reader) (*http.Request, error) {
	if _, err := multiplayerSafeRequestURL(target); err != nil {
		return nil, err
	}
	return http.NewRequestWithContext(c.ctx, method, target, body)
}

func (c *multiplayerClient) poll() (multiplayerSnapshot, error) {
	c.mu.Lock()
	if c.inFlight {
		c.mu.Unlock()
		return multiplayerSnapshot{}, nil
	}
	c.inFlight = true
	base, code, member := c.baseURL, c.code, c.memberID
	c.mu.Unlock()
	done := func(snap multiplayerSnapshot, err error) (multiplayerSnapshot, error) {
		c.mu.Lock()
		c.inFlight = false
		if err != nil {
			c.lastErr = err.Error()
		} else {
			c.lastErr = ""
			c.last, c.received = snap, time.Now()
		}
		c.mu.Unlock()
		return snap, err
	}
	q := url.Values{}
	q.Set("code", code)
	q.Set("member", member)
	target := base + "/api/multiplayer/state?" + q.Encode()
	req, err := c.newRequest(http.MethodGet, target, nil)
	if err != nil {
		return done(multiplayerSnapshot{}, err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return done(multiplayerSnapshot{}, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return done(multiplayerSnapshot{}, errors.New(strings.TrimSpace(string(data))))
	}
	var snap multiplayerSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return done(multiplayerSnapshot{}, err)
	}
	return done(snap, nil)
}

func (c *multiplayerClient) post(path string, payload interface{}) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	target := c.baseURL + path
	req, err := c.newRequest(http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(data))
		if msg == "" {
			msg = resp.Status
		}
		return nil, errors.New(msg)
	}
	return data, nil
}

func (c *multiplayerClient) Poll() (multiplayerSnapshot, error) { return c.poll() }

func (c *multiplayerClient) Snapshot() (multiplayerSnapshot, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last, c.received
}

func (c *multiplayerClient) Err() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastErr
}

func (c *multiplayerClient) SendPad(pad multiplayerPadState) error {
	_, err := c.post("/api/multiplayer/input", map[string]interface{}{
		"code": c.code, "member": c.memberID, "pad": pad,
	})
	return err
}

func (c *multiplayerClient) RemotePads() (map[int]multiplayerPadState, error) {
	q := url.Values{}
	q.Set("code", c.code)
	q.Set("member", c.memberID)
	req, err := c.newRequest(http.MethodGet, c.baseURL+"/api/multiplayer/inputs?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(strings.TrimSpace(string(data)))
	}
	var pads map[int]multiplayerPadState
	if err := json.Unmarshal(data, &pads); err != nil {
		return nil, err
	}
	return pads, nil
}

func (c *multiplayerClient) SetLink(link string) error {
	_, err := c.post("/api/multiplayer/link", map[string]interface{}{
		"code": c.code, "member": c.memberID, "link": link,
	})
	return err
}

func (c *multiplayerClient) Leave() {
	_, _ = c.post("/api/multiplayer/leave", map[string]interface{}{
		"code": c.code, "member": c.memberID,
	})
	if c.cancel != nil {
		c.cancel()
	}
}

// ── Session ─────────────────────────────────────────────────────────────────

var multiplayerSession struct {
	mu sync.Mutex

	server  *multiplayerServer
	client  *multiplayerClient
	room    *multiplayerRoom
	game    libraryGame
	snap    multiplayerSnapshot
	has     bool
	hosting bool
	invite  string
	busy    bool
	err     string
	lastPad time.Time
}

// multiplayerHost opens a room for game, on the LAN and optionally online.
func multiplayerHost(game libraryGame, online bool) error {
	multiplayerLeave()
	mode, _ := multiplayerModeFor(game)
	room := newMultiplayerRoom(mode, game.DisplayTitle, partyDeviceName())
	id, err := room.Join(partyDeviceName(), 1, true)
	if err != nil {
		return err
	}
	srv := newMultiplayerServer(room)
	if err := srv.Start(); err != nil {
		return err
	}
	client := newMultiplayerClient("http://127.0.0.1:"+strconv.Itoa(srv.Port()), room.Code(), id)
	snap := room.Snapshot()
	multiplayerSession.mu.Lock()
	multiplayerSession.server = srv
	multiplayerSession.client = client
	multiplayerSession.room = room
	multiplayerSession.game = game
	multiplayerSession.snap = snap
	multiplayerSession.has = true
	multiplayerSession.hosting = true
	multiplayerSession.invite = srv.Invite()
	multiplayerSession.err = ""
	multiplayerSession.mu.Unlock()
	go multiplayerKeepAlive(client, true)
	if online {
		multiplayerOnlineStart(srv)
	}
	return nil
}

// multiplayerJoin joins a room from an invite line.
func multiplayerJoin(invite string) error {
	multiplayerLeave()
	base, code, err := multiplayerParseInvite(invite)
	if err != nil {
		return err
	}
	client := newMultiplayerClient(base, code, "")
	body, _ := json.Marshal(map[string]interface{}{
		"code": code, "name": partyDeviceName(), "port": 0,
	})
	req, err := client.newRequest(http.MethodPost, base+"/api/multiplayer/join", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.http.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach the host: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return errors.New(strings.TrimSpace(string(data)))
	}
	var joined struct {
		Member   string              `json:"member"`
		Snapshot multiplayerSnapshot `json:"snapshot"`
	}
	if err := json.Unmarshal(data, &joined); err != nil || joined.Member == "" {
		return errors.New("the host returned an unreadable answer")
	}
	client.memberID = joined.Member
	multiplayerSession.mu.Lock()
	multiplayerSession.client = client
	multiplayerSession.server = nil
	multiplayerSession.room = nil
	multiplayerSession.snap = joined.Snapshot
	multiplayerSession.has = true
	multiplayerSession.hosting = false
	multiplayerSession.invite = base + " " + code
	multiplayerSession.err = ""
	multiplayerSession.mu.Unlock()
	go multiplayerKeepAlive(client, false)
	return nil
}

// multiplayerKeepAlive polls the room until this device leaves it. It has its
// own goroutine because the main loop does not run while a game owns the
// screen, and a seat that stops polling is dropped after 20 seconds: the
// host's controllers (and a guest's seat) would vanish mid-game.
func multiplayerKeepAlive(client *multiplayerClient, hosting bool) {
	tick := time.NewTicker(750 * time.Millisecond)
	defer tick.Stop()
	failures := 0
	for {
		select {
		case <-client.ctx.Done():
			return
		case <-tick.C:
		}
		snap, err := client.Poll()
		multiplayerSession.mu.Lock()
		current := multiplayerSession.client == client
		if current && err == nil && snap.Code != "" {
			multiplayerSession.snap = snap
		}
		multiplayerSession.mu.Unlock()
		if !current {
			return
		}
		if err == nil {
			failures = 0
			if hosting && snap.JoinLink != "" {
				multiplayerDropClosedLink()
			}
			continue
		}
		failures++
		// A guest whose seat is gone, or whose host stopped answering for a
		// quarter of a minute or more, is out of the room.
		if !hosting && (failures >= 20 || strings.Contains(err.Error(), errMultiplayerUnknownMember.Error())) {
			tbxPost(func() {
				multiplayerSession.mu.Lock()
				still := multiplayerSession.client == client
				multiplayerSession.mu.Unlock()
				if still {
					multiplayerLeave()
					ShowToast("The multiplayer room closed", ToastKindWarning)
				}
			})
			return
		}
	}
}

// multiplayerDropClosedLink removes the Netplay link once its tunnel has
// closed, so guests are not offered a game that has ended.
func multiplayerDropClosedLink() {
	if on, busy, _, _, _, _ := netTunnelHostSnapshot(); on || busy {
		return
	}
	multiplayerSession.mu.Lock()
	room := multiplayerSession.room
	multiplayerSession.mu.Unlock()
	if room != nil {
		room.SetJoinLink("")
	}
}

func multiplayerLeave() {
	multiplayerCaptureStop()
	multiplayerOnlineStop()
	multiplayerPadsStop()
	multiplayerSession.mu.Lock()
	client := multiplayerSession.client
	srv := multiplayerSession.server
	multiplayerSession.client = nil
	multiplayerSession.server = nil
	multiplayerSession.room = nil
	multiplayerSession.has = false
	multiplayerSession.hosting = false
	multiplayerSession.invite = ""
	multiplayerSession.err = ""
	multiplayerSession.mu.Unlock()
	if client != nil {
		go client.Leave()
	}
	if srv != nil {
		srv.Stop()
	}
}

func multiplayerActive() bool {
	multiplayerSession.mu.Lock()
	defer multiplayerSession.mu.Unlock()
	return multiplayerSession.client != nil
}

func multiplayerIsHosting() bool {
	multiplayerSession.mu.Lock()
	defer multiplayerSession.mu.Unlock()
	return multiplayerSession.hosting
}

func multiplayerInviteText() string {
	multiplayerSession.mu.Lock()
	defer multiplayerSession.mu.Unlock()
	return multiplayerSession.invite
}

// sdlPadState reads this device's own controller, for joining and playing.
func sdlPadState(pad *sdl.GameController) multiplayerPadState {
	var out multiplayerPadState
	if pad == nil {
		return out
	}
	for btn := 0; btn < 32; btn++ {
		if pad.Button(sdl.GameControllerButton(btn)) != 0 {
			out.Buttons |= 1 << uint(btn)
		}
	}
	out.Axes[0] = pad.Axis(sdl.CONTROLLER_AXIS_LEFTX)
	out.Axes[1] = pad.Axis(sdl.CONTROLLER_AXIS_LEFTY)
	out.Axes[2] = pad.Axis(sdl.CONTROLLER_AXIS_RIGHTX)
	out.Axes[3] = pad.Axis(sdl.CONTROLLER_AXIS_RIGHTY)
	return out
}

func init() { Cleanup = append(Cleanup, multiplayerLeave) }
