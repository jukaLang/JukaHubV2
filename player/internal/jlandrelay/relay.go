// Package jlandrelay is the server half of JukaLand's internet sessions.
//
// A LAN session is direct: the joiner connects to the host's address on the
// same Wi-Fi. That cannot work between two homes — neither handheld has a
// public address and a home router refuses incoming connections — so an
// internet session goes through this relay instead: both devices make outgoing
// requests to it, the host keeps a long-poll open for work, and the relay hands
// each request to the host and carries its answer back. It is a reverse proxy
// over an outbound tunnel, in HTTP and JSON only.
//
// The relay never sees a world it understands: it moves opaque /api/jland/...
// requests and their answers, so the host's own room, reach checks, presence
// and chat are unchanged, and a relay session and a LAN session play in the
// same world.
//
// Protocol (all paths under /v1):
//
//	POST /rooms               {"code":"ABCDE"}  → {"code","token"}   (the host)
//	POST /rooms/{code}/close  {"token"}         → 204                (the host)
//	GET  /rooms/{code}/hook   ?token=…&wait=ms  → {"calls":[…]}      (the host)
//	POST /rooms/{code}/answer {"token","id",…}  → 204                (the host)
//	POST /rooms/{code}/call   {"method","path","body","wait"}  → answer  (a player)
//
// A room lives in memory and goes when its host stops: there is no database,
// and nothing about a session outlives it.
package jlandrelay

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// MaxBody bounds one tunnelled request or answer.
	MaxBody = 4 << 20
	// DefaultHookWait is how long the host's hook waits for work.
	DefaultHookWait = 20 * time.Second
	// DefaultCallWait is how long a player's request waits for the host.
	DefaultCallWait = 15 * time.Second
	// RoomIdle drops a room whose host has not called in for this long: a
	// handheld that went away leaves nothing behind.
	RoomIdle = 30 * time.Minute
	// MaxCalls is how much work one room may queue before the host picks it
	// up; past it a player is told the host is behind rather than the queue
	// growing without bound.
	MaxCalls = 64
)

// Request is one tunnelled request: a method, the path and query the host's
// handler answers, and the body it was sent.
type Request struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Body   []byte `json:"body,omitempty"`
}

// Answer is the host's reply to one Request.
type Answer struct {
	Status int    `json:"status"`
	Type   string `json:"type,omitempty"`
	Body   []byte `json:"body,omitempty"`
	Err    string `json:"err,omitempty"`
}

// Call is a request waiting for the host, with the id the answer names.
type Call struct {
	ID      string  `json:"id"`
	Request Request `json:"request"`
}

type pending struct {
	call Call
	done chan Answer
}

// Room is one hosted session's mailbox.
type Room struct {
	Code  string
	Token string

	mu sync.Mutex
	// queue is work the host has not picked up, inflight the work it has:
	// a call waits in queue until a hook carries it away, and the answer names
	// it after that, so it has to be remembered outside the queue.
	queue    []*pending
	inflight map[string]*pending
	wake     chan struct{} // closed and replaced when work arrives
	seen     time.Time
	closed   bool
	nextID   int
}

// Store holds the rooms. One per relay process.
type Store struct {
	mu    sync.Mutex
	rooms map[string]*Room
	// Now is the clock, replaceable in a test.
	Now func() time.Time
	// Rand is the code/token source, replaceable in a test.
	Rand func(n int) string
}

// NewStore makes an empty relay store.
func NewStore() *Store {
	return &Store{rooms: map[string]*Room{}, Now: time.Now, Rand: randomText}
}

func randomText(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand failing is fatal for a session anyway; keep it short
		// and unique enough to fail closed rather than panic.
		return strings.Repeat("0", n)
	}
	return hex.EncodeToString(buf)
}

// NewCode is a five-character room code in the alphabet JukaLand's codes use
// (no 0/O or 1/I, so a code read off a screen cannot be mistyped into a
// different session).
func NewCode() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	buf := make([]byte, 5)
	if _, err := rand.Read(buf); err != nil {
		return "AAAAA"
	}
	for i := range buf {
		buf[i] = alphabet[int(buf[i])%len(alphabet)]
	}
	return string(buf)
}

// Handler is the relay's HTTP API.
func (s *Store) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/rooms", s.handleCreate)
	// One pattern for the room's parts: the mux cannot match a variable
	// segment, so the tail is split here.
	mux.HandleFunc("/v1/rooms/", s.handleRoom)
	return mux
}

// handleCreate makes a room. The host asks for its own code so the invite it
// shows (and the room's own checks) agree; a code already in use is refused
// and the host tries another.
func (s *Store) handleCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &body) {
		return
	}
	code := strings.ToUpper(strings.TrimSpace(body.Code))
	if code == "" {
		code = NewCode()
	}
	if len(code) < 4 || len(code) > 8 {
		http.Error(w, "a code is 4 to 8 letters or digits", http.StatusBadRequest)
		return
	}
	now := s.Now()
	s.mu.Lock()
	s.expireLocked(now)
	if _, taken := s.rooms[code]; taken {
		s.mu.Unlock()
		http.Error(w, "that code is in use", http.StatusConflict)
		return
	}
	room := &Room{Code: code, Token: s.Rand(16), inflight: map[string]*pending{}, wake: make(chan struct{}), seen: now}
	s.rooms[code] = room
	s.mu.Unlock()
	writeJSON(w, http.StatusCreated, map[string]string{"code": code, "token": room.Token})
}

func (s *Store) handleRoom(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/v1/rooms/")
	code, action, _ := strings.Cut(rest, "/")
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" || action == "" {
		http.NotFound(w, r)
		return
	}
	room := s.room(code)
	if room == nil {
		http.Error(w, "no such session — the host may have stopped", http.StatusNotFound)
		return
	}
	switch action {
	case "hook":
		s.handleHook(w, r, room)
	case "answer":
		s.handleAnswer(w, r, room)
	case "call":
		s.handleCall(w, r, room)
	case "close":
		s.handleClose(w, r, room)
	default:
		http.NotFound(w, r)
	}
}

// room looks a room up, dropping the ones whose host has gone quiet.
func (s *Store) room(code string) *Room {
	now := s.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(now)
	return s.rooms[code]
}

func (s *Store) expireLocked(now time.Time) {
	for code, room := range s.rooms {
		room.mu.Lock()
		gone := room.closed || now.Sub(room.seen) > RoomIdle
		room.mu.Unlock()
		if gone {
			delete(s.rooms, code)
		}
	}
}

func (s *Store) drop(code string) {
	s.mu.Lock()
	delete(s.rooms, code)
	s.mu.Unlock()
}

func (s *Store) handleClose(w http.ResponseWriter, r *http.Request, room *Room) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Token == "" || body.Token != room.Token {
		http.Error(w, "not the host", http.StatusUnauthorized)
		return
	}
	room.mu.Lock()
	room.closed = true
	room.mu.Unlock()
	s.drop(room.Code)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Store) handleHook(w http.ResponseWriter, r *http.Request, room *Room) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	if token := r.URL.Query().Get("token"); token == "" || token != room.Token {
		http.Error(w, "not the host", http.StatusUnauthorized)
		return
	}
	wait := waitFor(r.URL.Query().Get("wait"), DefaultHookWait)
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	for {
		room.mu.Lock()
		room.seen = s.Now()
		if len(room.queue) > 0 {
			calls := make([]Call, 0, len(room.queue))
			for _, p := range room.queue {
				calls = append(calls, p.call)
				room.inflight[p.call.ID] = p
			}
			room.queue = nil
			room.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]interface{}{"calls": calls})
			return
		}
		wake := room.wake
		room.mu.Unlock()
		select {
		case <-wake:
		case <-deadline.C:
			writeJSON(w, http.StatusOK, map[string]interface{}{"calls": []Call{}})
			return
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Store) handleAnswer(w http.ResponseWriter, r *http.Request, room *Room) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Token  string `json:"token"`
		ID     string `json:"id"`
		Status int    `json:"status"`
		Type   string `json:"type"`
		Body   []byte `json:"body"`
		Err    string `json:"err"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Token == "" || body.Token != room.Token {
		http.Error(w, "not the host", http.StatusUnauthorized)
		return
	}
	room.mu.Lock()
	room.seen = s.Now()
	room.mu.Unlock()
	room.deliver(body.ID, Answer{Status: body.Status, Type: body.Type, Body: body.Body, Err: body.Err})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Store) handleCall(w http.ResponseWriter, r *http.Request, room *Room) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Method string `json:"method"`
		Path   string `json:"path"`
		Body   []byte `json:"body"`
		Wait   int64  `json:"wait"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Method == "" {
		body.Method = http.MethodGet
	}
	wait := waitFor(intToText(body.Wait), DefaultCallWait)
	p, ok := room.enqueue(Request{Method: body.Method, Path: body.Path, Body: body.Body})
	if !ok {
		http.Error(w, "the host is behind — try again in a moment", http.StatusTooManyRequests)
		return
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case ans := <-p.done:
		writeJSON(w, http.StatusOK, ans)
	case <-timer.C:
		writeJSON(w, http.StatusOK, Answer{Err: "the host did not answer — check the code and that the friend is still hosting", Status: http.StatusGatewayTimeout})
	case <-r.Context().Done():
	}
}

func intToText(n int64) string {
	if n <= 0 {
		return ""
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func waitFor(raw string, fallback time.Duration) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	ms, ok := parseInt(raw)
	if !ok || ms <= 0 {
		return fallback
	}
	if ms > int64(fallback/time.Millisecond)*4 {
		ms = int64(fallback/time.Millisecond) * 4
	}
	return time.Duration(ms) * time.Millisecond
}

func parseInt(s string) (int64, bool) {
	var n int64
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		n = n*10 + int64(s[i]-'0')
		if n > 1<<40 {
			return 0, false
		}
	}
	return n, true
}

// enqueue adds a request for the host, false when the room is full.
func (room *Room) enqueue(req Request) (*pending, bool) {
	room.mu.Lock()
	defer room.mu.Unlock()
	if room.closed || len(room.queue)+len(room.inflight) >= MaxCalls {
		return nil, false
	}
	room.nextID++
	p := &pending{
		call: Call{ID: intToText(int64(room.nextID)), Request: req},
		done: make(chan Answer, 1),
	}
	room.queue = append(room.queue, p)
	close(room.wake)
	room.wake = make(chan struct{})
	return p, true
}

// deliver hands the host's answer to the player waiting for it. A second
// answer for the same id, or one for a request that gave up, is dropped.
func (room *Room) deliver(id string, ans Answer) {
	room.mu.Lock()
	defer room.mu.Unlock()
	if p, ok := room.inflight[id]; ok {
		delete(room.inflight, id)
		p.done <- ans
		return
	}
	// The player gave up before this answer came back: drop it.
	for i, p := range room.queue {
		if p.call.ID == id {
			room.queue = append(room.queue[:i], room.queue[i+1:]...)
			p.done <- ans
			return
		}
	}
}

func decode(w http.ResponseWriter, r *http.Request, dst interface{}) bool {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBody)
	if err := json.NewDecoder(io.LimitReader(r.Body, MaxBody)).Decode(dst); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// ErrNoRoom is what a client sees when the relay has forgotten the session.
var ErrNoRoom = errors.New("no such session — the host may have stopped")
