package main

// netplay_tunnel.go — a netplay game carried by a public tunnel.
//
// RetroArch "Host online" (netplay_rooms.go) needs RetroArch's own public
// relay, which only carries RetroArch cores, and a LAN host only reaches the
// same Wi-Fi. This file publishes the game through the same two tunnels Screen
// Share uses: the built-in localhost.run relay (cast_tunnel_go.go, pure Go and
// the one that works on the TrimUI) and, as the fallback, a Cloudflare quick
// tunnel (cast_tunnel.go). The host starts a small HTTP server on loopback,
// the tunnel forwards the public https address to it, and the join link posted
// in community Chat names that address, a random room token and the game.
//
// The tunnel is HTTP only, so game TCP streams travel inside WebSocket
// connections:
//
//	joiner's emulator → 127.0.0.1:<local port> → wss://<tunnel>/nj/s/<token>/<role>
//	  → host's HTTP server → 127.0.0.1:<game port>
//
// Roles: "ra" (RetroArch netplay, the host's netplay port), "psp-adhoc"
// (PPSSPP's ad-hoc server, 27312) and "psp-relay" (PPSSPP's packet relay,
// 27313, which its built-in ad-hoc server runs beside it). Every PPSSPP socket
// is one connection to the relay, so every local connection opens its own
// WebSocket. The host's own PPSSPP talks to the same ports on loopback, so all
// players meet in one relay and the game data never needs a direct path
// between two handhelds.

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
)

const (
	// netTunnelPingPath answers a plain GET when the tunnel reaches the host's
	// server: the readiness gate and the joiner's "is anyone home" probe.
	netTunnelPingPath = "/nj/ping"
	// netTunnelPingBody is what that GET returns, so an edge error page is
	// never taken for the host.
	netTunnelPingBody = "jukahub-netplay"
	// netTunnelStreamPrefix is followed by "<token>/<role>" on a WebSocket
	// request that carries one game connection.
	netTunnelStreamPrefix = "/nj/s/"
	// netTunnelMaxMessage bounds one WebSocket message: PPSSPP's relay sends
	// chunks up to 50 KiB, RetroArch's packets are far smaller.
	netTunnelMaxMessage = 1 << 20
	// netTunnelRoleRA, netTunnelRolePSPAdhoc and netTunnelRolePSPRelay name
	// what a stream reaches on the host.
	netTunnelRoleRA       = "ra"
	netTunnelRolePSPAdhoc = "psp-adhoc"
	netTunnelRolePSPRelay = "psp-relay"
)

// netTunnelRoleTarget is the loopback port on the host a stream role reaches.
// raPort is the host's RetroArch netplay port; the PPSSPP ports are fixed by
// PPSSPP itself. Pure.
func netTunnelRoleTarget(role string, raPort int) (int, bool) {
	switch role {
	case netTunnelRoleRA:
		if raPort <= 0 || raPort > 65535 {
			return 0, false
		}
		return raPort, true
	case netTunnelRolePSPAdhoc:
		// A PSP stream reaches PPSSPP's fixed ports, so it is only allowed on
		// a PSP host's tunnel (raPort 0), never on a RetroArch host's.
		if raPort != 0 {
			return 0, false
		}
		return netplayPSPAdhocPort, true
	case netTunnelRolePSPRelay:
		if raPort != 0 {
			return 0, false
		}
		return netplayPSPRelayPort, true
	}
	return 0, false
}

// netTunnelNewToken is the random room code a join link carries. Only a
// holder of the whole link can reach the host's game ports. Pure.
func netTunnelNewToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", errors.New("no random room code: " + err.Error())
	}
	return hex.EncodeToString(b[:]), nil
}

// ── Host side: HTTP server and tunnel ────────────────────────────────────

var netTunnelHost struct {
	mu       sync.Mutex
	on       bool
	busy     bool
	base     string // public https base while on
	provider string // "localhost.run", "Cloudflare" or ""
	token    string
	err      string
	gen      int
	cancel   context.CancelFunc
	srv      *http.Server
	// live is the plan of the join link that is currently posted, so the
	// Share sheet can show the same link again outside Chat.
	live netplayPlan
}

// netTunnelHostSnapshot copies the tunnel state for the panel and the log.
func netTunnelHostSnapshot() (on, busy bool, base, provider, token, lastErr string) {
	netTunnelHost.mu.Lock()
	defer netTunnelHost.mu.Unlock()
	return netTunnelHost.on, netTunnelHost.busy, netTunnelHost.base, netTunnelHost.provider, netTunnelHost.token, netTunnelHost.err
}

// netTunnelHostSig fingerprints the tunnel state for the panel's row list.
func netTunnelHostSig() string {
	netTunnelHost.mu.Lock()
	defer netTunnelHost.mu.Unlock()
	return fmt.Sprintf("%t|%t|%s|%s|%s|%t", netTunnelHost.on, netTunnelHost.busy,
		netTunnelHost.base, netTunnelHost.provider, netTunnelHost.err, netTunnelHost.live.Session.Tunnel != "")
}

// netTunnelHostSetLive remembers the plan of the join link that is live.
func netTunnelHostSetLive(plan netplayPlan) {
	netTunnelHost.mu.Lock()
	netTunnelHost.live = plan
	netTunnelHost.mu.Unlock()
}

// netTunnelHostLivePlan returns the live join link's plan when it is for the
// game at gamePath.
func netTunnelHostLivePlan(gamePath string) (netplayPlan, bool) {
	netTunnelHost.mu.Lock()
	plan := netTunnelHost.live
	netTunnelHost.mu.Unlock()
	if plan.Session.Tunnel == "" || strings.TrimSpace(gamePath) == "" {
		return netplayPlan{}, false
	}
	if !strings.EqualFold(filepath.Clean(plan.Session.Game.Path), filepath.Clean(gamePath)) {
		return netplayPlan{}, false
	}
	return plan, true
}

// netTunnelHostStart opens the loopback server the tunnel will forward to and
// starts opening the tunnel in the background. token guards every stream and
// raPort is the host RetroArch's netplay port (0 when the game is PSP).
func netTunnelHostStart(token string, raPort int) error {
	netTunnelHostStop()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return errors.New("cannot open the join link server: " + firstLine(err.Error()))
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || addr.Port <= 0 {
		_ = ln.Close()
		return errors.New("cannot open the join link server")
	}
	srv := &http.Server{Handler: netTunnelHandler(token, raPort), ReadHeaderTimeout: 10 * time.Second}
	ctx, attemptCancel := context.WithCancel(context.Background())
	netTunnelHost.mu.Lock()
	netTunnelHost.gen++
	gen := netTunnelHost.gen
	netTunnelHost.on, netTunnelHost.busy = false, true
	netTunnelHost.base, netTunnelHost.provider, netTunnelHost.err = "", "", ""
	netTunnelHost.token, netTunnelHost.srv, netTunnelHost.cancel = token, srv, attemptCancel
	netTunnelHost.live = netplayPlan{}
	netTunnelHost.mu.Unlock()
	go func() { _ = srv.Serve(ln) }()
	// ctx is cancelled by netTunnelHostStop even while the tunnel is still
	// opening, so a stopped attempt does not keep a relay or cloudflared alive.
	go netTunnelHostOpen(ctx, addr.Port, gen)
	return nil
}

// netTunnelHostStop closes the tunnel and its loopback server. It is safe to
// call when nothing is open.
func netTunnelHostStop() {
	netTunnelHost.mu.Lock()
	netTunnelHost.gen++
	cancel := netTunnelHost.cancel
	srv := netTunnelHost.srv
	netTunnelHost.on, netTunnelHost.busy = false, false
	netTunnelHost.base, netTunnelHost.provider, netTunnelHost.err = "", "", ""
	netTunnelHost.token, netTunnelHost.cancel, netTunnelHost.srv = "", nil, nil
	netTunnelHost.live = netplayPlan{}
	netTunnelHost.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if srv != nil {
		_ = srv.Close()
	}
}

// netTunnelHostOpen tries the providers in turn until one names a public
// address that answers the ping, then claims it for gen. An attempt a newer
// switch superseded stands down without writing anything.
func netTunnelHostOpen(ctx context.Context, port, gen int) {
	stale := func() bool {
		netTunnelHost.mu.Lock()
		defer netTunnelHost.mu.Unlock()
		return netTunnelHost.gen != gen
	}
	ran, blocked := 0, 0
	var problems []string
	try := func(provider string, open func() (string, context.CancelFunc, <-chan struct{}, error)) bool {
		base, cancel, lost, err := open()
		if err == nil {
			if rerr := netTunnelReady(ctx, base, castTunnelReadyWait); rerr != nil {
				cancel()
				err = errors.New("the tunnel named " + base + " but the address does not answer: " + rerr.Error())
			}
		}
		if err == nil {
			if netTunnelHostClaim(gen, provider, base, cancel, lost) {
				return true
			}
			cancel()
			return false
		}
		if castReadyBlocked(err.Error()) {
			blocked++
		}
		problems = append(problems, provider+": "+firstLine(err.Error()))
		logWarn("netplay", "join link via %s: %v", provider, err)
		return false
	}
	// localhost.run's built-in relay is pure Go and works on the handhelds, so
	// it goes first; a Cloudflare quick tunnel is the fallback.
	if castGoRelaySupported() {
		ran++
		if try("localhost.run", func() (string, context.CancelFunc, <-chan struct{}, error) {
			return netTunnelGoRelayOpen(ctx, port)
		}) {
			return
		}
		if stale() {
			return
		}
	}
	if castTunnelSupported() {
		ran++
		if try("Cloudflare", func() (string, context.CancelFunc, <-chan struct{}, error) {
			return netTunnelCloudflareOpen(ctx, port)
		}) {
			return
		}
		if stale() {
			return
		}
	}
	var msg string
	switch {
	case len(problems) == 0:
		msg = "no join link is possible on this device: connect to the internet and try again"
	case blocked == ran:
		msg = "this network answers for the tunnel addresses itself — a DNS filter or ad-blocker on this Wi-Fi is likely blocking them; same-Wi-Fi play still works"
	default:
		msg = strings.Join(problems, "; ")
	}
	netTunnelHostFail(gen, errors.New(msg))
}

// netTunnelHostClaim publishes the open tunnel for gen. It answers false when
// a newer switch superseded the attempt.
func netTunnelHostClaim(gen int, provider, base string, cancel context.CancelFunc, lost <-chan struct{}) bool {
	netTunnelHost.mu.Lock()
	if netTunnelHost.gen != gen {
		netTunnelHost.mu.Unlock()
		return false
	}
	netTunnelHost.on, netTunnelHost.busy = true, false
	netTunnelHost.base, netTunnelHost.provider, netTunnelHost.err = base, provider, ""
	netTunnelHost.cancel = cancel
	netTunnelHost.mu.Unlock()
	if lost == nil {
		return true
	}
	go func() {
		<-lost
		netTunnelHost.mu.Lock()
		if netTunnelHost.gen != gen || !netTunnelHost.on || netTunnelHost.base != base {
			netTunnelHost.mu.Unlock()
			return
		}
		stop := netTunnelHost.cancel
		netTunnelHost.on, netTunnelHost.busy = false, false
		netTunnelHost.base, netTunnelHost.provider, netTunnelHost.cancel = "", "", nil
		netTunnelHost.err = "the join link closed — host again to reopen it"
		netTunnelHost.live = netplayPlan{}
		netTunnelHost.mu.Unlock()
		if stop != nil {
			stop()
		}
		ShowToast("Join link closed — host again to reopen it", ToastKindWarning)
		logWarn("netplay", "join link tunnel closed by the relay")
	}()
	return true
}

// netTunnelHostFail records why the link could not open and closes the local
// server that was waiting for it.
func netTunnelHostFail(gen int, err error) {
	netTunnelHost.mu.Lock()
	if netTunnelHost.gen != gen {
		netTunnelHost.mu.Unlock()
		return
	}
	srv := netTunnelHost.srv
	netTunnelHost.on, netTunnelHost.busy = false, false
	netTunnelHost.base, netTunnelHost.provider, netTunnelHost.err = "", "", firstLine(err.Error())
	netTunnelHost.srv = nil
	netTunnelHost.live = netplayPlan{}
	netTunnelHost.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
	ShowToast("Join link: "+firstLine(err.Error()), ToastKindError)
	logWarn("netplay", "join link failed: %v", err)
}

// netTunnelHandler is the host's loopback HTTP server: the ping, and one
// WebSocket stream per game connection.
func netTunnelHandler(token string, raPort int) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(netTunnelPingPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, netTunnelPingBody)
	})
	mux.HandleFunc(netTunnelStreamPrefix, func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, netTunnelStreamPrefix)
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) != 2 || subtle.ConstantTimeCompare([]byte(parts[0]), []byte(token)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		target, ok := netTunnelRoleTarget(parts[1], raPort)
		if !ok {
			http.Error(w, "unknown stream", http.StatusNotFound)
			return
		}
		up := websocket.Upgrader{
			CheckOrigin:     func(*http.Request) bool { return true },
			ReadBufferSize:  32 << 10,
			WriteBufferSize: 32 << 10,
		}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		conn.SetReadLimit(netTunnelMaxMessage)
		tcp, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(target), 8*time.Second)
		if err != nil {
			logWarn("netplay", "join link: host service on port %d is not up: %v", target, firstLine(err.Error()))
			_ = conn.Close()
			return
		}
		netTunnelWSStream(conn, tcp)
	})
	return mux
}

// netTunnelWSStream copies bytes both ways between a WebSocket and a TCP
// connection until either side closes, then closes both.
func netTunnelWSStream(ws *websocket.Conn, tcp net.Conn) {
	if tc, ok := tcp.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	done := make(chan struct{}, 2)
	go func() {
		defer func() { done <- struct{}{} }()
		buf := make([]byte, 32<<10)
		for {
			n, err := tcp.Read(buf)
			if n > 0 {
				if werr := ws.WriteMessage(websocket.BinaryMessage, buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		defer func() { done <- struct{}{} }()
		for {
			_, data, err := ws.ReadMessage()
			if err != nil {
				return
			}
			if len(data) == 0 {
				continue
			}
			if _, werr := tcp.Write(data); werr != nil {
				return
			}
		}
	}()
	<-done
	_ = ws.Close()
	_ = tcp.Close()
	<-done
}

// netTunnelReady asks the public address for the ping until it answers, so a
// link is only handed out once it reaches the host. Cancelling ctx stops the
// wait at once.
func netTunnelReady(ctx context.Context, base string, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	last := "no answer"
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return errors.New("stopped")
		}
		if err := netTunnelPingOnce(base); err != nil {
			last = err.Error()
		} else {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return errors.New(last)
}

// netTunnelPingOnce is one ping against base.
func netTunnelPingOnce(base string) error {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(strings.TrimSuffix(base, "/") + netTunnelPingPath)
	if err != nil {
		return errors.New(firstLine(err.Error()))
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusOK && strings.TrimSpace(string(body)) == netTunnelPingBody {
		return nil
	}
	return errors.New(resp.Status)
}

// netTunnelPing checks that the host's join link answers now.
func netTunnelPing(base string, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	last := "no answer"
	for {
		if err := netTunnelPingOnce(base); err != nil {
			last = err.Error()
		} else {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New(last)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// netTunnelHostAnnounce waits for the tunnel that just opened, posts the join
// link in community Chat once it answers (and, for a PSP host, once PPSSPP's
// own ad-hoc server and relay listen), then returns. plan carries the game,
// nick and engine; the public base is filled in here.
func netTunnelHostAnnounce(plan netplayPlan) {
	deadline := time.Now().Add(castChatShareInstallWait)
	for time.Now().Before(deadline) {
		on, busy, base, provider, _, _ := netTunnelHostSnapshot()
		if on && !busy && base != "" {
			if plan.Session.Engine == netplayEnginePSP {
				ok, why := pspNetHostServerUp(40 * time.Second)
				if !ok {
					netTunnelHostStop()
					if why != "" {
						ShowToast(why, ToastKindError)
					}
					return
				}
				// PPSSPP took a while to start: the relay may have dropped the
				// tunnel meanwhile, and a dead link is worse than none.
				on, busy, base, provider, _, _ = netTunnelHostSnapshot()
				if !on || busy || base == "" {
					return
				}
			}
			plan.Session.Tunnel = base
			netTunnelHostSetLive(plan)
			text := netplayChatMessageText(plan)
			shown := provider
			if shown == "" {
				shown = "the tunnel"
			}
			if chatNet() == chatNetUnconfigured {
				// No community chat here: the link still works, and the panel's
				// Share an invite sheet shows it (and its QR code).
				ShowToast("Join link ready via "+shown+" — chat isn't set up here; the link is under Share an invite", ToastKindWarning)
				return
			}
			chatOnMain(func(*Config) {
				// Nothing is posted once the game has ended or the tunnel closed.
				onNow, _, baseNow, _, _, _ := netTunnelHostSnapshot()
				if !onNow || baseNow != base {
					return
				}
				postChatMessageFiles(chatDisplayName(), text, nil, true)
				ShowToast("Join link posted in Chat via "+shown+" — a friend presses Join game on it", ToastKindSuccess)
			})
			return
		}
		if !busy {
			return // failed, or the game exited; the panel or a toast said why
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// netTunnelHostBegin is the panel's Host with a join link action for both
// kinds of game: a RetroArch netplay game hosts on its own netplay port, a PSP
// game hosts in PPSSPP's built-in ad hoc server and relay. The tunnel opens in
// the background, the game starts at once, and the join link is posted in
// community Chat when the public address answers (netTunnelHostAnnounce).
func netTunnelHostBegin(game libraryGame, config *Config) error {
	if strings.TrimSpace(game.Path) == "" {
		return errors.New("no game selected")
	}
	psp := netplayIsPSP(game.System)
	var plan netplayPlan
	var err error
	if psp {
		plan, err = pspNetHostPlan(game)
		if err == nil {
			err = pspNetHostPortsFree()
		}
	} else {
		plan, err = netplayPlanForOnlineHost(game)
		if err == nil {
			if perr := netplayListenProbe(plan.Session.Port); perr != nil {
				err = fmt.Errorf("port %d is already in use — close the other session (%w)", plan.Session.Port, perr)
			}
		}
	}
	if err != nil {
		return err
	}
	token, err := netTunnelNewToken()
	if err != nil {
		return err
	}
	plan.Session.Engine = netplayEngineRA
	if psp {
		plan.Session.Engine = netplayEnginePSP
	}
	plan.Session.TunnelToken = token
	raPort := 0
	if !psp {
		raPort = plan.Session.Port
	}
	if err := netTunnelHostStart(token, raPort); err != nil {
		return err
	}
	if psp {
		launched, err := pspNetLaunchHost(game)
		if err != nil {
			netTunnelHostStop()
			return err
		}
		if !launched {
			// A launch gate took the start (its own card is up); say so in
			// the panel instead of closing with no session.
			netTunnelHostStop()
			return errors.New("the launch is waiting for another step — host again in a moment")
		}
	} else if err := netplayLaunch(plan, config); err != nil {
		netTunnelHostStop()
		return err
	}
	ShowToast("Hosting "+plan.Session.Game.Label()+" — opening the join link…", ToastKindInfo)
	go netTunnelHostAnnounce(plan)
	return nil
}

// netplayTunnelHostStart is the panel's Host with a join link action.
func netplayTunnelHostStart(config *Config) {
	if err := netTunnelHostBegin(netplayPanel.game, config); err != nil {
		netplaySetStatus(err.Error(), true)
		return
	}
	closeNetplayPanel()
}

// ── Joiner side: local listeners that carry each connection over the tunnel ─

// netTunnelBridge is one local TCP listener on the joiner: every accepted
// connection becomes one WebSocket to the host's join link.
type netTunnelBridge struct {
	ln     net.Listener
	wsURL  string
	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	closed bool
}

// netTunnelBridgeStart listens on 127.0.0.1:<localPort> (0 picks a free port)
// and forwards each connection to role at the host's tunnel. It returns the
// port it bound.
func netTunnelBridgeStart(base, token, role string, localPort int) (int, *netTunnelBridge, error) {
	wsURL, err := netTunnelWSURL(base, token, role)
	if err != nil {
		return 0, nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(localPort))
	if err != nil {
		return 0, nil, err
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || addr.Port <= 0 {
		_ = ln.Close()
		return 0, nil, errors.New("cannot bind the join listener")
	}
	b := &netTunnelBridge{ln: ln, wsURL: wsURL, conns: map[net.Conn]struct{}{}}
	go b.acceptLoop()
	return addr.Port, b, nil
}

// netTunnelWSURL turns the link's base and room token into the stream URL.
func netTunnelWSURL(base, token, role string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Host == "" {
		return "", errors.New("the join link is not usable")
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	default:
		return "", errors.New("the join link is not usable")
	}
	u.Path = netTunnelStreamPrefix + token + "/" + role
	u.RawQuery, u.Fragment = "", ""
	return u.String(), nil
}

func (b *netTunnelBridge) acceptLoop() {
	for {
		tcp, err := b.ln.Accept()
		if err != nil {
			return
		}
		b.mu.Lock()
		if b.closed {
			b.mu.Unlock()
			_ = tcp.Close()
			return
		}
		b.conns[tcp] = struct{}{}
		b.mu.Unlock()
		go b.serve(tcp)
	}
}

func (b *netTunnelBridge) serve(tcp net.Conn) {
	defer func() {
		b.mu.Lock()
		delete(b.conns, tcp)
		b.mu.Unlock()
		_ = tcp.Close()
	}()
	dialer := websocket.Dialer{
		HandshakeTimeout: 20 * time.Second,
		ReadBufferSize:   32 << 10,
		WriteBufferSize:  32 << 10,
	}
	ws, _, err := dialer.Dial(b.wsURL, nil)
	if err != nil {
		logWarn("netplay", "join link stream: %v", firstLine(err.Error()))
		return
	}
	ws.SetReadLimit(netTunnelMaxMessage)
	netTunnelWSStream(ws, tcp)
}

// Close stops the listener and drops its live connections.
func (b *netTunnelBridge) Close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	for c := range b.conns {
		_ = c.Close()
	}
	b.conns = map[net.Conn]struct{}{}
	b.mu.Unlock()
	_ = b.ln.Close()
}

// netTunnelJoin holds the joiner's listeners for the running game.
var netTunnelJoin struct {
	mu      sync.Mutex
	bridges []*netTunnelBridge
}

// netTunnelJoinReset replaces the joiner's listeners, closing the old ones.
func netTunnelJoinReset(bridges ...*netTunnelBridge) {
	netTunnelJoin.mu.Lock()
	old := netTunnelJoin.bridges
	netTunnelJoin.bridges = bridges
	netTunnelJoin.mu.Unlock()
	for _, b := range old {
		b.Close()
	}
}

// netTunnelJoinClose stops every joiner listener.
func netTunnelJoinClose() {
	netTunnelJoinReset()
}

// netTunnelSessionEnded clears whatever this session opened: the host tunnel,
// any joiner listeners and the Host online room lookup (netplay_rooms.go).
// The game's exit calls it.
func netTunnelSessionEnded() {
	netTunnelHostStop()
	netTunnelJoinClose()
	netplayRelayHostEnd()
}

// ── Providers ─────────────────────────────────────────────────────────────

// netTunnelGoRelayOpen publishes port through localhost.run with the built-in
// SSH client (the same relay cast_tunnel_go.go uses for Screen Share, with its
// own state). It returns the public base address, a stop function and a
// channel closed if the relay drops the connection by itself.
func netTunnelGoRelayOpen(parent context.Context, port int) (string, context.CancelFunc, <-chan struct{}, error) {
	ctx, cancel := context.WithCancel(parent)
	fail := func(err error) (string, context.CancelFunc, <-chan struct{}, error) {
		cancel()
		return "", nil, nil, err
	}
	conn, err := castGoRelayDial(ctx)
	if err != nil {
		return fail(errors.New("cannot reach the relay: " + firstLine(err.Error())))
	}
	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	cc, chans, reqs, err := ssh.NewClientConn(conn, castGoRelayAddr, &ssh.ClientConfig{
		User:            castGoRelayUser,
		Auth:            []ssh.AuthMethod{ssh.Password("")},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         20 * time.Second,
	})
	if err != nil {
		return fail(errors.New("relay sign-in: " + firstLine(err.Error())))
	}
	_ = conn.SetDeadline(time.Time{})
	client := ssh.NewClient(cc, chans, reqs)
	ln, err := client.Listen("tcp", "localhost:80")
	if err != nil {
		_ = client.Close()
		return fail(errors.New("the relay refused the forward: " + firstLine(err.Error())))
	}
	stop := func() {
		cancel()
		_ = ln.Close()
		_ = client.Close()
	}

	// A shell session makes the relay print the public address.
	found := make(chan string, 1)
	go func() {
		sess, err := client.NewSession()
		if err != nil {
			return
		}
		out, err := sess.StdoutPipe()
		if err != nil {
			return
		}
		errBuf, err := sess.StderrPipe()
		if err != nil {
			return
		}
		go func() { _ = sess.Shell() }()
		scan := func(r io.Reader) {
			sc := bufio.NewScanner(r)
			sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
			for sc.Scan() {
				if u := castLHRURL(sc.Text()); u != "" {
					select {
					case found <- u:
					default:
					}
				}
			}
		}
		go scan(errBuf)
		scan(out)
	}()

	// Each connection the relay takes for the public address is copied to the
	// host's loopback server.
	go func() {
		for {
			remote, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				local, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 10*time.Second)
				if err != nil {
					_ = remote.Close()
					return
				}
				done := make(chan struct{}, 2)
				go func() {
					_, _ = io.Copy(local, remote)
					_ = local.Close()
					done <- struct{}{}
				}()
				go func() {
					_, _ = io.Copy(remote, local)
					_ = remote.Close()
					done <- struct{}{}
				}()
				select {
				case <-done:
				case <-ctx.Done():
					_ = local.Close()
					_ = remote.Close()
				}
			}()
		}
	}()

	timer := time.NewTimer(castGoRelayWait)
	defer timer.Stop()
	var u string
	select {
	case u = <-found:
	case <-timer.C:
		stop()
		return "", nil, nil, errors.New("the relay did not name an address in time")
	case <-ctx.Done():
		stop()
		return "", nil, nil, errors.New("the join link was stopped")
	}

	// Watch the connection while the link is up: a relay that closes it or
	// stops answering keepalives clears the link instead of leaving a dead
	// address in Chat.
	lost := make(chan struct{})
	go func() {
		_ = client.Wait()
		select {
		case <-ctx.Done():
			return
		default:
		}
		close(lost)
	}()
	go func() {
		t := time.NewTicker(castGoRelayKeepAlive)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				replied := make(chan error, 1)
				go func() {
					_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
					replied <- err
				}()
				select {
				case err := <-replied:
					if err != nil {
						_ = client.Close()
						return
					}
				case <-time.After(castGoRelayKeepAliveWait):
					_ = client.Close()
					return
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return u, stop, lost, nil
}

// netTunnelCloudflareOpen starts a Cloudflare quick tunnel onto port. It
// returns the public base address once cloudflared prints it, a stop function
// and a channel closed if the program exits by itself.
func netTunnelCloudflareOpen(parent context.Context, port int) (string, context.CancelFunc, <-chan struct{}, error) {
	bin, err := castTunnelEnsure()
	if err != nil {
		return "", nil, nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	fail := func(err error) (string, context.CancelFunc, <-chan struct{}, error) {
		cancel()
		return "", nil, nil, err
	}
	cmd := hiddenCommandContext(ctx, bin, "tunnel", "--no-autoupdate", "--url", castInternetTarget(port))
	stderr, pipeErr := cmd.StderrPipe()
	if pipeErr != nil {
		return fail(pipeErr)
	}
	if err := cmd.Start(); err != nil {
		return fail(err)
	}
	found := make(chan string, 1)
	gone := make(chan struct{})
	var lastMu sync.Mutex
	lastLine := ""
	go func() {
		defer close(gone)
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line != "" {
				lastMu.Lock()
				lastLine = line
				lastMu.Unlock()
				logWarn("netplay", "cloudflared: %s", firstLine(line))
			}
			if u := castTunnelURL(line); u != "" {
				select {
				case found <- u:
				default:
				}
			}
		}
	}()
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()

	timer := time.NewTimer(castTunnelWait)
	defer timer.Stop()
	select {
	case u := <-found:
		lost := make(chan struct{})
		go func() {
			select {
			case <-waited:
				close(lost)
			case <-ctx.Done():
			}
		}()
		return u, cancel, lost, nil
	case <-waited:
		select {
		case <-gone:
		case <-time.After(300 * time.Millisecond):
		}
		cancel()
		lastMu.Lock()
		reason := lastLine
		lastMu.Unlock()
		if reason != "" {
			return "", nil, nil, errors.New("the tunnel program stopped before it had an address — " + firstLine(reason))
		}
		return "", nil, nil, errors.New("the tunnel program stopped before it had an address")
	case <-timer.C:
		cancel()
		return "", nil, nil, errors.New("the internet link did not answer in time")
	case <-ctx.Done():
		cancel()
		return "", nil, nil, errors.New("the join link was stopped")
	}
}
