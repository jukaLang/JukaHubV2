package main

// jland_internet.go — JukaLand over the internet with nothing to set up.
//
// The relay (jland_relay.go) is one address both devices can reach, and until
// now someone had to run one: the setting, "Play over the internet", asks for a
// relay address a player usually does not have. This file runs the relay on the
// device that hosts — loopback only — and publishes it with the Tailscale
// Funnel that Screen Share already uses (cast_internet.go), so the invite
// carries its address as well as the code:
//
//	https://my-deck.tailnet-name.ts.net H7KQ2
//
// A friend types that into Join with a code and needs no setting, no account
// and no server of their own. The funnel is a public door, so it closes with
// the session: leaving the world or stopping the host switches it off and
// stops the relay.

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"jukahub/JukaHub/internal/jlandrelay"
)

// jlandInternet is the relay this device runs for the session it hosts.
var jlandInternet struct {
	mu   sync.Mutex
	on   bool
	busy bool
	url  string // "https://<name>.ts.net" while on
	err  string
	srv  *http.Server
	port int
}

// jlandInternetActive reports whether this device's own relay is up.
func jlandInternetActive() bool {
	jlandInternet.mu.Lock()
	defer jlandInternet.mu.Unlock()
	return jlandInternet.on
}

// jlandInternetLink is the public address of the relay ("" while off).
func jlandInternetLink() string {
	jlandInternet.mu.Lock()
	defer jlandInternet.mu.Unlock()
	return jlandInternet.url
}

// jlandInternetPossible reports whether this device could publish a relay:
// it needs the Tailscale command line the funnel runs through.
func jlandInternetPossible() bool {
	_, _, ok := tailscaleCLI()
	return ok
}

// jlandInternetStart opens the relay on loopback and publishes it. It returns
// the public base address. Calling it twice returns the address already up.
func jlandInternetStart() (string, error) {
	jlandInternet.mu.Lock()
	if jlandInternet.on {
		url := jlandInternet.url
		jlandInternet.mu.Unlock()
		return url, nil
	}
	if jlandInternet.busy {
		jlandInternet.mu.Unlock()
		return "", errors.New("the internet link is still opening")
	}
	jlandInternet.busy, jlandInternet.err = true, ""
	jlandInternet.mu.Unlock()

	url, err := jlandInternetUp()

	jlandInternet.mu.Lock()
	jlandInternet.busy = false
	if err != nil {
		jlandInternet.err = firstLine(err.Error())
	}
	jlandInternet.mu.Unlock()
	if err != nil {
		logWarn("jland", "internet session: %v", err)
		return "", err
	}
	return url, nil
}

// jlandInternetUp is the work behind jlandInternetStart: a listener, its
// server, and the funnel onto it.
func jlandInternetUp() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", errors.New("could not open a relay on this device: " + err.Error())
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{
		Handler:           jlandrelay.NewStore().Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() { _ = srv.Serve(ln) }()
	jlandInternet.mu.Lock()
	jlandInternet.srv, jlandInternet.port = srv, port
	jlandInternet.mu.Unlock()

	// The funnel serves one target on port 443, so Screen Share's public link
	// gives way to the session; its local link is untouched.
	if castInternetEnabled() {
		castInternetShareOff()
	}
	if _, err := tailscaledRunCLI(40*time.Second, castFunnelOnArgs(port)...); err != nil {
		jlandInternetCloseServer()
		return "", err
	}
	name := ""
	if out, err := tailscaledRunCLI(10*time.Second, "status", "--json"); err == nil {
		name = castTailnetDNSName(out)
	}
	if name == "" {
		name = strings.TrimSuffix(tailscaledSnapshotNow().DNSName, ".")
	}
	if name == "" {
		// No public name means nothing to hand out: close the door again.
		_, _ = tailscaledRunCLI(15*time.Second, castFunnelOffArgs()...)
		jlandInternetCloseServer()
		return "", errors.New("Tailscale has no name for this device yet — turn Tailscale on and sign in first")
	}
	url := "https://" + name
	jlandInternet.mu.Lock()
	jlandInternet.on, jlandInternet.url = true, url
	jlandInternet.mu.Unlock()
	logInfo("jland", "internet session: relay on port %d, published at %s", port, url)
	return url, nil
}

// jlandInternetStop closes the relay and its funnel. The funnel is left alone
// when Screen Share has taken it back. It waits for the Tailscale CLI, so the
// app-exit Cleanup and a failed host use it; a session leaving the game uses
// jlandInternetStopAsync instead.
func jlandInternetStop() { jlandInternetStopMode(false) }

// jlandInternetStopAsync closes the local relay at once and takes the funnel
// down on its own goroutine, so leaving the game never waits on the Tailscale
// CLI (which can take up to its timeout when tailscaled is slow).
func jlandInternetStopAsync() { jlandInternetStopMode(true) }

func jlandInternetStopMode(async bool) {
	jlandInternet.mu.Lock()
	on := jlandInternet.on
	jlandInternet.on, jlandInternet.url, jlandInternet.err = false, "", ""
	jlandInternet.mu.Unlock()
	jlandInternetCloseServer()
	if !on {
		return
	}
	if !castInternetEnabled() {
		if async {
			go func() { _, _ = tailscaledRunCLI(20*time.Second, castFunnelOffArgs()...) }()
			return
		}
		_, _ = tailscaledRunCLI(20*time.Second, castFunnelOffArgs()...)
	}
}

// jlandInternetCloseServer stops the loopback server at once, so leaving the
// world is never held up by a slow relay request. The funnel is closing too,
// so no new request can arrive.
func jlandInternetCloseServer() {
	jlandInternet.mu.Lock()
	srv := jlandInternet.srv
	jlandInternet.srv, jlandInternet.port = nil, 0
	jlandInternet.mu.Unlock()
	if srv == nil {
		return
	}
	_ = srv.Close()
}

// jlandRelayInvite reads the invite of a host that runs its own relay:
// "https://name.ts.net H7KQ2". ok is false for an ordinary LAN invite.
func jlandRelayInvite(invite string) (relay, code string, ok bool) {
	fields := strings.Fields(strings.TrimSpace(invite))
	if len(fields) < 2 {
		return "", "", false
	}
	code = strings.ToUpper(fields[len(fields)-1])
	if !partyCodeValid(code) {
		return "", "", false
	}
	raw := strings.Join(fields[:len(fields)-1], " ")
	low := strings.ToLower(raw)
	// A secure address, or localhost for a relay run on the same computer
	// while testing. Anything else is the LAN form the session's own parser
	// reads — and 127.0.0.1:port is a LAN session's own normalised invite, so
	// it must not be taken for a relay here.
	if !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "http://localhost") {
		return "", "", false
	}
	addr, err := jlandRelayNormalize(raw)
	if err != nil || addr == "" {
		return "", "", false
	}
	return addr, code, true
}

// jlandNetHostInternet hosts the world through a relay this device runs, so a
// friend in another home needs nothing but the invite. Main thread.
func jlandNetHostInternet(config *Config) error {
	url, err := jlandInternetStart()
	if err != nil {
		return err
	}
	if err := jlandNetHostWith(config, url); err != nil {
		jlandInternetStopAsync()
		return err
	}
	return nil
}

// jlandInternetErrorWords is a refused funnel in one sentence: Tailscale's own
// message carries the one admin switch the first use needs.
func jlandInternetErrorWords(err error) string {
	if err == nil {
		return ""
	}
	if allow := castFunnelAllowURL(err.Error()); allow != "" {
		return "Allow Tailscale Funnel here, then try again: " + allow
	}
	return "Internet session: " + firstLine(err.Error())
}

func init() {
	Cleanup = append(Cleanup, jlandInternetStop)
}
