package main

// publiclink.go — hooks shared by the no-account internet relays.
//
// Screen Share (cast_internet.go) and Watch Party (partyonline.go) publish
// local HTTP servers through the same relays in cast_tunnel*.go. Each feature
// owns its own link state, readiness check and process handle, so turning one
// public link off never closes the other's tunnel.

import (
	"context"
	"errors"
	"strings"
	"time"
)

// publicLinkHooks customises one tunnel attempt. A nil field keeps Screen
// Share's default behaviour, which is what the cast_tunnel tests exercise.
type publicLinkHooks struct {
	claim   func(gen int, provider, base string, port int) bool
	ready   func(base string, wait time.Duration) error
	lost    func(base string)
	replace func(cancel context.CancelFunc, base string, pid, gen int)
	isStale func(gen int) bool
}

func (h publicLinkHooks) claimLink(gen int, provider, base string, port int) bool {
	if h.claim != nil {
		return h.claim(gen, provider, base, port)
	}
	return castInternetClaimOn(gen, provider, base, port)
}

func (h publicLinkHooks) readyLink(base string, wait time.Duration) error {
	fn := h.ready
	if fn == nil {
		fn = castTunnelReady
	}
	return fn(base, wait)
}

func (h publicLinkHooks) lostLink(base string) {
	if h.lost != nil {
		h.lost(base)
		return
	}
	castInternetRelayLost(base)
}

func (h publicLinkHooks) replaceLink(cancel context.CancelFunc, base string, pid, gen int) {
	if h.replace != nil {
		h.replace(cancel, base, pid, gen)
		return
	}
	castTunnelProcReplace(cancel, base, pid, gen)
}

func (h publicLinkHooks) stale(gen int) bool {
	if h.isStale != nil {
		return h.isStale(gen)
	}
	return castInternet.gen != gen
}

// publicLinkUp tries the no-account relays in order and returns the first
// public base address that answers. gen is the caller's switch generation;
// when a newer switch supersedes it, the stale attempt stops at once.
func publicLinkUp(port, gen int, h publicLinkHooks) (base, provider string, err error) {
	var problems []string
	attempt := func(name string, open func(int, int, publicLinkHooks) (string, error)) (string, bool) {
		u, openErr := open(port, gen, h)
		if openErr == nil {
			return u, true
		}
		problems = append(problems, name+": "+firstLine(openErr.Error()))
		return "", false
	}
	if castGoRelaySupported() {
		if u, ok := attempt("relay", castGoRelayOpenHooks); ok {
			return u, "localhostrun", nil
		}
		if h.stale(gen) {
			return "", "", errors.New("a newer link took over")
		}
	}
	if castTunnelSupported() {
		if u, ok := attempt("Cloudflare", castTunnelOpenHooks); ok {
			return u, "cloudflare", nil
		}
		if h.stale(gen) {
			return "", "", errors.New("a newer link took over")
		}
	}
	if castLHRSupported() {
		if u, ok := attempt("ssh relay", castLHROpenHooks); ok {
			return u, "localhostrun", nil
		}
	}
	if len(problems) > 0 && castReadyBlocked(strings.Join(problems, "; ")) {
		return "", "", errors.New("this network answers for the tunnel addresses itself — a DNS filter or ad-blocker is likely blocking them")
	}
	if len(problems) == 0 {
		return "", "", errors.New("no public link is possible on this device: connect to the internet and try again")
	}
	return "", "", errors.New(strings.Join(problems, "; "))
}
