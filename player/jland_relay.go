package main

// jland_relay.go — JukaLand over the internet, through a relay.
//
// A LAN session is direct (jland_transport.go): the joiner connects to the
// host's address on the same Wi-Fi. Two homes cannot do that — neither
// handheld has a public address and the routers refuse incoming connections —
// so an internet session goes through a small relay both devices can reach:
// the host keeps a long-poll open for work and the relay hands each request to
// it, carrying the answer back (internal/jlandrelay).
//
// The session protocol does not change. A joiner's requests are the same
// /api/jland/... ones the LAN path makes; jlandRelayTransport carries them
// through the relay instead of dialling the host, and the host answers them
// through its own handler, so the room, the edits, presence and chat are one
// implementation on both paths.
//
// The relay address is a setting (Session → Internet relay), e.g.
// https://relay.example.com — a server running cmd/jlandrelay. With it set,
// hosting goes through the relay, and joining a bare code goes through it too;
// with it empty, the LAN path runs exactly as before.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"jukahub/JukaHub/internal/jlandrelay"
)

const (
	// jlandRelaySettingKey is the config variable holding the relay's address.
	jlandRelaySettingKey = "jlandRelay"
	// jlandRelayCallWait is how long one of a joiner's requests waits for the
	// host, and jlandRelayHookWait how long the host's hook waits for work.
	jlandRelayCallWait = 15 * time.Second
	jlandRelayHookWait = 20 * time.Second
	// jlandRelayRetry is how long the host waits before another hook after
	// the relay refused or lost it.
	jlandRelayRetry = 2 * time.Second
)

// jlandRelayNormalize checks a relay address and returns it without a
// trailing slash. Plain http is allowed only for a local relay (a phone, or
// a server on the same machine while testing): a session over the internet
// carries who is where and what is said, and http would hand that to anyone
// on the way.
func jlandRelayNormalize(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", errors.New("enter a relay address like https://relay.example.com")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !jlandLocalHost(u.Hostname()) {
			return "", errors.New("internet relays need a secure https:// address")
		}
	default:
		return "", errors.New("enter a relay address like https://relay.example.com")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery, u.Fragment = "", ""
	return strings.TrimRight(u.String(), "/"), nil
}

// jlandLocalHost reports whether a host is this machine or the LAN.
func jlandLocalHost(host string) bool {
	host = strings.ToLower(host)
	if host == "localhost" || host == "127.0.0.1" || host == "::1" || host == "[::1]" {
		return true
	}
	for _, prefix := range []string{"192.168.", "10.", "172.16.", "172.17.", "172.18.", "172.19.",
		"172.20.", "172.21.", "172.22.", "172.23.", "172.24.", "172.25.", "172.26.", "172.27.",
		"172.28.", "172.29.", "172.30.", "172.31."} {
		if strings.HasPrefix(host, prefix) {
			return true
		}
	}
	return false
}

// jlandRelayConfigured is the relay this device uses, "" for none.
func jlandRelayConfigured(config *Config) string {
	raw := ""
	if config != nil && config.Variables.Custom != nil {
		if s, ok := config.Variables.Custom[jlandRelaySettingKey].(string); ok {
			raw = s
		}
	}
	if strings.TrimSpace(raw) == "" {
		raw = osGetenvJlandRelay()
	}
	addr, err := jlandRelayNormalize(raw)
	if err != nil {
		return ""
	}
	return addr
}

// osGetenvJlandRelay reads JUKAHUB_JLAND_RELAY, so a test or a build can point
// at a local relay without touching the user's settings.
var osGetenvJlandRelay = func() string { return os.Getenv("JUKAHUB_JLAND_RELAY") }

// jlandRelaySet stores the relay address ("" clears it).
func jlandRelaySet(config *Config, raw string) error {
	if config == nil {
		return errors.New("settings are not available")
	}
	addr, err := jlandRelayNormalize(raw)
	if err != nil {
		return err
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	if addr == "" {
		delete(config.Variables.Custom, jlandRelaySettingKey)
	} else {
		config.Variables.Custom[jlandRelaySettingKey] = addr
	}
	saveUserConfigDebounced(userConfigFromVariables(config))
	return nil
}

// ── The joiner's side: the session protocol, carried through the relay ──────

// jlandRelayTransport is an http.RoundTripper that sends the session's own
// requests through the relay's /call endpoint and turns the host's answer back
// into an http.Response, so jlandClient does not know the difference.
type jlandRelayTransport struct {
	relay string
	code  string
	http  *http.Client
}

func (t *jlandRelayTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		data, err := io.ReadAll(io.LimitReader(req.Body, jlandrelay.MaxBody+1))
		req.Body.Close()
		if err != nil {
			return nil, err
		}
		if len(data) > jlandrelay.MaxBody {
			return nil, errors.New("that is too big to send through the relay")
		}
		body = data
	}
	payload, err := json.Marshal(map[string]interface{}{
		"method": req.Method,
		"path":   req.URL.RequestURI(),
		"body":   body,
		"wait":   int64(jlandRelayCallWait / time.Millisecond),
	})
	if err != nil {
		return nil, err
	}
	target := t.relay + "/v1/rooms/" + url.PathEscape(t.code) + "/call"
	hreq, err := http.NewRequestWithContext(req.Context(), http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	resp, err := t.http.Do(hreq)
	if err != nil {
		return nil, fmt.Errorf("could not reach the relay: %w", netErrSentence(err))
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, jlandrelay.MaxBody+64))
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(jlandRelayErrorText(data, resp))
	}
	var ans jlandrelay.Answer
	if err := json.Unmarshal(data, &ans); err != nil {
		return nil, errors.New("the relay returned an unreadable answer")
	}
	if ans.Err != "" {
		return nil, errors.New(ans.Err)
	}
	status := ans.Status
	if status == 0 {
		status = http.StatusBadGateway
	}
	header := http.Header{}
	if ans.Type != "" {
		header.Set("Content-Type", ans.Type)
	}
	return &http.Response{
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		StatusCode: status,
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Header:     header,
		Body:       io.NopCloser(bytes.NewReader(ans.Body)),
		Request:    req,
	}, nil
}

func jlandRelayErrorText(data []byte, resp *http.Response) string {
	text := strings.TrimSpace(string(data))
	if text == "" {
		text = resp.Status
	}
	if len(text) > 200 {
		text = text[:200]
	}
	return text
}

// jlandNewRelayClient is a joiner whose requests go through the relay.
func jlandNewRelayClient(relay, code string) *jlandClient {
	c := newJlandClient(relay, code, "")
	// One call may wait for the host for jlandRelayCallWait; leave room above
	// it so the client's own deadline is not what ends a slow answer.
	c.http = &http.Client{
		Timeout: jlandRelayCallWait + 8*time.Second,
		Transport: &jlandRelayTransport{
			relay: relay,
			code:  strings.ToUpper(strings.TrimSpace(code)),
			http:  &http.Client{Timeout: jlandRelayCallWait + 10*time.Second},
		},
	}
	return c
}

// ── The host's side: keep a hook open and answer through the handler ────────

// jlandRelayHost is a hosted room on a relay: the relay's code and host token,
// and the loop that answers what the relay hands over.
type jlandRelayHost struct {
	relay string
	code  string
	token string
	srv   *jlandServer
	http  *http.Client

	stop    chan struct{}
	done    chan struct{}
	stopped sync.Once

	mu      sync.Mutex
	lastErr string
	// hookCancel cancels the hook in flight, so leaving a session does not
	// wait out the relay's twenty-second hook before the room can go.
	hookCancel context.CancelFunc
}

// startJlandRelayHost registers a room on the relay and starts answering for
// it. The room keeps its own code, so the invite shown on screen and the room
// that checks joiner codes agree.
func startJlandRelayHost(relay string, srv *jlandServer) (*jlandRelayHost, error) {
	relay = strings.TrimRight(strings.TrimSpace(relay), "/")
	if relay == "" {
		return nil, errors.New("no relay is set")
	}
	code := srv.room.Code()
	client := &http.Client{Timeout: 15 * time.Second}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		// A code already in use on the relay is retried with a fresh one from
		// the room's own generator, so a collision costs a moment, not the
		// session.
		payload, _ := json.Marshal(map[string]string{"code": code})
		req, err := http.NewRequest(http.MethodPost, relay+"/v1/rooms", bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("could not reach the relay: %w", netErrSentence(err))
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode == http.StatusCreated {
			var made struct {
				Code  string `json:"code"`
				Token string `json:"token"`
			}
			if err := json.Unmarshal(data, &made); err != nil || made.Token == "" {
				return nil, errors.New("the relay returned an unreadable answer")
			}
			h := &jlandRelayHost{
				relay: relay,
				code:  made.Code,
				token: made.Token,
				srv:   srv,
				http:  &http.Client{Timeout: jlandRelayHookWait + 10*time.Second},
				stop:  make(chan struct{}),
				done:  make(chan struct{}),
			}
			go h.run()
			return h, nil
		}
		lastErr = errors.New(jlandRelayErrorText(data, resp))
		if resp.StatusCode != http.StatusConflict {
			break
		}
		code = jlandrelay.NewCode()
	}
	if lastErr == nil {
		lastErr = errors.New("the relay refused the session")
	}
	return nil, lastErr
}

// Code is the relay's code for this session: what a friend types.
func (h *jlandRelayHost) Code() string { return h.code }

// LastError is the last thing that went wrong with the relay ("" while fine).
func (h *jlandRelayHost) LastError() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lastErr
}

func (h *jlandRelayHost) note(err error) {
	h.mu.Lock()
	if err != nil {
		h.lastErr = err.Error()
	} else {
		h.lastErr = ""
	}
	h.mu.Unlock()
}

// Stop closes the room on the relay and stops answering. It is safe to call
// more than once and does not block: a session left while the relay is slow
// must not hold the frame that left it.
func (h *jlandRelayHost) Stop() {
	h.stopped.Do(func() {
		close(h.stop)
		h.mu.Lock()
		if h.hookCancel != nil {
			h.hookCancel()
		}
		h.mu.Unlock()
		payload, _ := json.Marshal(map[string]string{"token": h.token})
		req, err := http.NewRequest(http.MethodPost, h.relay+"/v1/rooms/"+url.PathEscape(h.code)+"/close", bytes.NewReader(payload))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			go func() {
				resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req)
				if err == nil {
					resp.Body.Close()
				}
			}()
		}
	})
}

func (h *jlandRelayHost) run() {
	defer close(h.done)
	for {
		select {
		case <-h.stop:
			return
		default:
		}
		calls, err := h.hook()
		if err != nil {
			select {
			case <-h.stop:
				return
			default:
			}
			h.note(err)
			select {
			case <-h.stop:
				return
			case <-time.After(jlandRelayRetry):
			}
			continue
		}
		h.note(nil)
		for _, call := range calls {
			h.answer(call.ID, h.serve(call.Request))
		}
	}
}

func (h *jlandRelayHost) hook() ([]jlandrelay.Call, error) {
	target := h.relay + "/v1/rooms/" + url.PathEscape(h.code) + "/hook?token=" + url.QueryEscape(h.token)
	ctx, cancel := context.WithCancel(context.Background())
	h.mu.Lock()
	h.hookCancel = cancel
	h.mu.Unlock()
	defer func() {
		cancel()
		h.mu.Lock()
		h.hookCancel = nil
		h.mu.Unlock()
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	resp, err := h.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the relay did not answer: %w", netErrSentence(err))
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, jlandrelay.MaxBody))
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(jlandRelayErrorText(data, resp))
	}
	var out struct {
		Calls []jlandrelay.Call `json:"calls"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, errors.New("the relay sent an unreadable hook answer")
	}
	return out.Calls, nil
}

// serve runs one tunnelled request through the host's own handler. The
// recorder gives the status, the content type and the body a joiner would
// have had on the LAN.
func (h *jlandRelayHost) serve(req jlandrelay.Request) jlandrelay.Answer {
	path := req.Path
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(req.Body))
	rec := httptest.NewRecorder()
	h.srv.handler().ServeHTTP(rec, r)
	return jlandrelay.Answer{
		Status: rec.Code,
		Type:   rec.Header().Get("Content-Type"),
		Body:   rec.Body.Bytes(),
	}
}

func (h *jlandRelayHost) answer(id string, ans jlandrelay.Answer) {
	payload, err := json.Marshal(map[string]interface{}{
		"token":  h.token,
		"id":     id,
		"status": ans.Status,
		"type":   ans.Type,
		"body":   ans.Body,
	})
	if err != nil {
		return
	}
	target := h.relay + "/v1/rooms/" + url.PathEscape(h.code) + "/answer"
	req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.http.Do(req)
	if err == nil {
		resp.Body.Close()
	}
}

// jlandRelayReachable asks the relay who it is, for the session sheet's hint:
// it separates "the address is wrong" from "the friend is not hosting".
func jlandRelayReachable(relay string) error {
	relay = strings.TrimRight(strings.TrimSpace(relay), "/")
	if relay == "" {
		return errors.New("no relay is set")
	}
	resp, err := (&http.Client{Timeout: 6 * time.Second}).Get(relay + "/v1/rooms")
	if err != nil {
		return fmt.Errorf("could not reach the relay: %w", netErrSentence(err))
	}
	defer resp.Body.Close()
	// The create endpoint answers 405 to a GET: that is a relay answering.
	if resp.StatusCode != http.StatusMethodNotAllowed && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the relay answered %s", resp.Status)
	}
	return nil
}
