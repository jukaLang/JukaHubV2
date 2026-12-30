package main

// cast_internet.go — Screen Share beyond the local Wi-Fi.
//
// The watch link (companion_cast.go) is an address on this device, so only a
// viewer on the same network could open it. A Tailscale Funnel publishes the
// same companion server on a public HTTPS address on the tailnet's own name,
// so a viewer anywhere opens the identical page with the identical link token.
//
// Tailscale is already part of JukaHub (tailscaled.go runs its own copy on the
// handheld), so no other service or account is needed: the funnel is one
// setting of the daemon the app already starts. The first use needs two
// one-time switches in the Tailscale admin console, and the CLI's own message
// says which one — it is shown to the user unchanged.
//
// The funnel is a public door, so it closes with what it serves: sharing off,
// the companion server stopping, and JukaHub exiting all switch it off.

import (
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// castFunnelHTTPSPort is the public port a Tailscale Funnel can use; 443 is
// the one a viewer can type without naming a port.
const castFunnelHTTPSPort = 443

// castInternetState is the funnel as the panel reads it.
var castInternet struct {
	mu       sync.Mutex
	on       bool
	busy     bool
	url      string // "https://<name>.ts.net" or "https://<random>.trycloudflare.com" while on
	port     int    // the companion port the link points at
	provider string // "tailscale" (funnel) or "cloudflare" (quick tunnel)
	err      string
	// gen counts the switches of the link. An attempt still opening when a
	// newer switch happens is stale: it writes nothing and closes what it
	// opened, so two attempts can never carry the link together (a TrimUI
	// report, JH-CW33PZ, showed two cloudflared programs alive at once after
	// the share was toggled mid-attempt).
	gen int
	// lastFail and lastBlocked remember the last failed sweep and whether it
	// failed because this network answers for the tunnel addresses itself;
	// castInternetRetryWait then holds the next switch-on briefly.
	lastFail    time.Time
	lastBlocked bool
}

// castInternetStatus copies the funnel's state for the panel and the tests.
func castInternetStatus() (on, busy bool, link, lastErr string) {
	castInternet.mu.Lock()
	defer castInternet.mu.Unlock()
	return castInternet.on, castInternet.busy, castInternet.url, castInternet.err
}

// castInternetUserOff records that the user switched the public link off for
// this share. Sharing switched off and on again then stays on the local link
// instead of opening a public door nobody asked for twice.
var castInternetUserOff atomic.Bool

// castAutoInternetWanted is the decision to open the public link when sharing
// starts. Pure, so the rule is pinned by a test.
func castAutoInternetWanted(enabled, possible, userOff, on, busy bool) bool {
	return enabled && possible && !userOff && !on && !busy
}

// castAutoInternetOpen opens the public link when a share starts, so the link
// handed out works from the internet without pressing the Internet row.
func castAutoInternetOpen() {
	on, busy, _, _ := castInternetStatus()
	if !castAutoInternetWanted(castIsEnabled(), castInternetPossible(), castInternetUserOff.Load(), on, busy) {
		return
	}
	castInternetSet(true)
	ShowToast("Opening a public link so anyone on the internet can watch…", ToastKindInfo)
	logWarn("cast", "public link opening with the share")
}

// castInternetProvider is which service carries the public link ("tailscale",
// "cloudflare", "localhostrun", or "" while off) for the panel and the log.
func castInternetProvider() string {
	castInternet.mu.Lock()
	defer castInternet.mu.Unlock()
	return castInternet.provider
}

// castInternetEnabled reports whether the public link is up.
func castInternetEnabled() bool {
	on, _, _, _ := castInternetStatus()
	return on
}

// castInternetLink is the watch link on the public address ("" while off).
func castInternetLink(token string) string {
	_, _, base, _ := castInternetStatus()
	return castWatchURLOn(base, token)
}

// castInternetPossible reports whether this device can offer a public link:
// the Cloudflare quick tunnel (which needs no account and is downloaded the
// first time it is used), or the free ssh relay.
func castInternetPossible() bool {
	return castTunnelSupported() || castLHRSupported() || castGoRelaySupported()
}

// castShareLinkIsPublic reports whether a watch link is the public address (the
// https funnel), which reaches a viewer on another network, rather than the
// local Wi-Fi address. Pure.
func castShareLinkIsPublic(link string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(link)), "https://")
}

// castWatchURLOn is castWatchURL for a known base address. Pure.
func castWatchURLOn(base, token string) string {
	base = strings.TrimSuffix(strings.TrimSpace(base), "/")
	if base == "" || token == "" {
		return ""
	}
	return base + "/watch?c=" + url.QueryEscape(token)
}

// castInternetTarget is the local address the funnel proxies to. Pure.
func castInternetTarget(port int) string {
	return "http://127.0.0.1:" + strconv.Itoa(port)
}

// castFunnelOnArgs is the command that publishes port. Pure.
func castFunnelOnArgs(port int) []string {
	return []string{"funnel", "--bg", "--https=" + strconv.Itoa(castFunnelHTTPSPort), castInternetTarget(port)}
}

// castFunnelOffArgs is the command that closes it. Pure.
func castFunnelOffArgs() []string {
	return []string{"funnel", "--https=" + strconv.Itoa(castFunnelHTTPSPort), "off"}
}

// castTailnetDNSName reads this device's MagicDNS name from `tailscale status
// --json` (Self.DNSName, with its trailing dot). Pure.
func castTailnetDNSName(out []byte) string {
	var status struct {
		Self struct {
			DNSName string
		}
	}
	if err := json.Unmarshal(out, &status); err != nil {
		return ""
	}
	name := strings.TrimSuffix(strings.TrimSpace(status.Self.DNSName), ".")
	if name == "" || strings.ContainsAny(name, " /\\") {
		return ""
	}
	return name
}

// castInternetSet switches the public link on or off. The work happens in the
// background and the panel reads the state on its next refresh; the answer
// says whether an attempt started (false when the link is already opening, or
// when a network that answers for the tunnel addresses itself is still inside
// its retry pause — that refusal carries its own toast). The port is taken
// here, on the calling (render) thread, because the companion server's is.
func castInternetSet(on bool) bool {
	port := 0
	if companion.srv != nil {
		port = companion.srv.Port()
	}
	castInternet.mu.Lock()
	if castInternet.busy {
		castInternet.mu.Unlock()
		return false
	}
	if on && port <= 0 {
		castInternet.err = "Screen Share is not serving yet"
		castInternet.mu.Unlock()
		return false
	}
	if on {
		if wait := castInternetRetryWait(castInternet.lastFail, castInternet.lastBlocked, time.Now()); wait > 0 {
			castInternet.mu.Unlock()
			ShowToast("The public link just failed here and the network looks like the cause — trying again in "+wait.Round(time.Second).String(), ToastKindWarning)
			return false
		}
	}
	castInternet.busy = true
	castInternet.gen++
	gen := castInternet.gen
	castInternet.mu.Unlock()
	if on {
		go castInternetUp(port, gen)
		return true
	}
	castInternet.mu.Lock()
	castInternet.on, castInternet.url, castInternet.err = false, "", ""
	castInternet.mu.Unlock()
	go castInternetDown(gen)
	return true
}

// castInternetClaimOn turns the public link on for base when the attempt with
// this generation is still the newest switch. It answers false when a newer
// switch superseded the attempt, and the caller then closes what it opened.
func castInternetClaimOn(gen int, provider, base string, port int) bool {
	castInternet.mu.Lock()
	defer castInternet.mu.Unlock()
	if castInternet.gen != gen {
		return false
	}
	castInternet.on, castInternet.port, castInternet.url, castInternet.err = true, port, base, ""
	castInternet.provider = provider
	return true
}

// castInternetSwitchGen hands out a generation an attempt can claim with. The
// tests that drive one provider directly use it.
func castInternetSwitchGen() int {
	castInternet.mu.Lock()
	defer castInternet.mu.Unlock()
	castInternet.gen++
	return castInternet.gen
}

// castInternetRetryPause is how long the next switch-on waits after a sweep in
// which every provider failed because this network answers for the tunnel
// addresses itself: seconds later the wall is still there, and each retry
// spends a fresh relay address and a fresh tunnel program on it.
const castInternetRetryPause = 45 * time.Second

// castInternetRetryWait is the wait still owed before the next switch-on, or 0
// when there is none. Pure.
func castInternetRetryWait(lastFail time.Time, blocked bool, now time.Time) time.Duration {
	if !blocked || lastFail.IsZero() {
		return 0
	}
	return max(0, castInternetRetryPause-now.Sub(lastFail))
}

// castFunnelAllowURL is the admin-console link a "Funnel is not enabled"
// message carries: the one switch JukaLand's internet session needs. Screen
// Share no longer uses Funnel, but jland_internet.go still shows this link.
// Pure.
func castFunnelAllowURL(msg string) string {
	i := strings.Index(msg, "https://")
	if i < 0 {
		return ""
	}
	rest := msg[i:]
	if j := strings.IndexAny(rest, " \t\r\n\"'"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

// castInternetUp opens the public link with the first provider that answers.
// gen is the switch that sent this attempt out: a newer switch (the link
// turned off or on again meanwhile) makes this one stand down instead of
// writing over the newer attempt's state.
//
// Screen Share does not use Tailscale: its command line is absent on most PCs,
// its installer needs administrator rights and a sign-in, and Funnel needs a
// switch in the admin console. A Cloudflare quick tunnel or the free ssh relay
// publishes the same server with no account, so those are the two providers.
// (Tailscale stays part of JukaLand's own internet session, jland_internet.go.)
func castInternetUp(port, gen int) {
	stale := func() bool {
		castInternet.mu.Lock()
		defer castInternet.mu.Unlock()
		return castInternet.gen != gen
	}
	ran, blocked := 0, 0
	finish := func(err error) {
		castInternet.mu.Lock()
		if castInternet.gen != gen {
			// A newer switch owns the link; this attempt writes nothing.
			castInternet.mu.Unlock()
			return
		}
		castInternet.busy = false
		castInternet.lastFail = time.Now()
		castInternet.lastBlocked = ran > 0 && blocked == ran
		if err != nil {
			castInternet.on, castInternet.url, castInternet.provider = false, "", ""
			castInternet.err = firstLine(err.Error())
		}
		castInternet.mu.Unlock()
		if err != nil {
			logWarn("cast", "internet link: %v", err)
			ShowToast("Internet link: "+firstLine(err.Error()), ToastKindError)
			return
		}
		_, _, link, _ := castInternetStatus()
		ShowToast("Internet link ready — "+link, ToastKindSuccess)
	}

	var problems []string
	// localhost.run (the built-in Go relay) is the one that works on the
	// TrimUI, so it goes first. Cloudflare and the ssh program are kept as
	// fallbacks for devices that have them.
	if castGoRelaySupported() {
		ran++
		if err := castGoRelayUp(port, gen); err == nil {
			finish(nil)
			return
		} else {
			if castReadyBlocked(err.Error()) {
				blocked++
			}
			problems = append(problems, "relay: "+firstLine(err.Error()))
			logWarn("cast", "built-in relay: %v", err)
		}
		if stale() {
			return
		}
	}
	if castTunnelSupported() {
		ran++
		if err := castTunnelUp(port, gen); err == nil {
			finish(nil)
			return
		} else {
			if castReadyBlocked(err.Error()) {
				blocked++
			}
			problems = append(problems, "Cloudflare: "+firstLine(err.Error()))
			logWarn("cast", "cloudflare quick tunnel: %v", err)
		}
		if stale() {
			return
		}
	}
	if castLHRSupported() {
		ran++
		if err := castLHRUp(port, gen); err == nil {
			finish(nil)
			return
		} else {
			if castReadyBlocked(err.Error()) {
				blocked++
			}
			problems = append(problems, "relay: "+firstLine(err.Error()))
			logWarn("cast", "ssh relay: %v", err)
		}
		if stale() {
			return
		}
	}
	if len(problems) == 0 {
		finish(errors.New("no public link is possible on this device: connect to the internet and try again"))
		return
	}
	if blocked == ran {
		// Every provider failed the same way: the device's own network answered
		// for the tunnel addresses, so a fresh relay address and a fresh tunnel
		// program would only meet the same wall. Say what is actually wrong.
		finish(errors.New("this network answers for the tunnel addresses itself — a DNS filter or ad-blocker on this Wi-Fi is likely blocking them; the same-Wi-Fi link still works, and another network may let the public one open"))
		return
	}
	finish(errors.New(strings.Join(problems, "; ")))
}

// castTunnelUp publishes the companion server with a Cloudflare quick tunnel.
// The link is claimed and the program registered inside castTunnelOpen, which
// knows the attempt's generation.
func castTunnelUp(port, gen int) error {
	_, err := castTunnelOpen(port, gen)
	return err
}

// castLHRUp publishes the companion server with the free ssh relay. The link
// is claimed and the program registered inside castLHROpen.
func castLHRUp(port, gen int) error {
	_, err := castLHROpen(port, gen)
	return err
}

// castInternetDown closes whichever public link is up. gen is the switch that
// sent it out: only the newest switch may clear busy, or it would free the
// slot an in-flight attempt is still holding.
func castInternetDown(gen int) {
	castTunnelClose()
	castInternet.mu.Lock()
	if castInternet.gen == gen {
		castInternet.busy = false
		castInternet.provider = ""
	}
	castInternet.mu.Unlock()
}

// castInternetRelayLost clears the public link when the relay carrying it
// closes. It only acts when base is still the link on show, so an old
// connection closing late never clears a newer link.
func castInternetRelayLost(base string) {
	base = strings.TrimSuffix(strings.TrimSpace(base), "/")
	castInternet.mu.Lock()
	if !castInternet.on || castInternet.provider != "localhostrun" || castInternet.url != base {
		castInternet.mu.Unlock()
		return
	}
	castInternet.on, castInternet.busy, castInternet.url = false, false, ""
	castInternet.provider = ""
	castInternet.err = "the public link closed — turn Internet on again"
	castInternet.mu.Unlock()
	castTunnelProc.mu.Lock()
	castTunnelProc.cancel = nil
	castTunnelProc.url = ""
	castTunnelProc.mu.Unlock()
	ShowToast("Internet link closed — turn Internet on again", ToastKindWarning)
	logWarn("cast", "relay connection closed; public link cleared")
}

// castInternetShareOff closes the public link because what it serves is going
// away: sharing switched off, or the companion server stopping. It clears the
// state at once so the panel shows the local link again.
func castInternetShareOff() {
	castInternet.mu.Lock()
	wasOn := castInternet.on || castInternet.busy
	castInternet.on, castInternet.busy, castInternet.url, castInternet.err = false, false, "", ""
	castInternet.provider = ""
	castInternet.gen++
	gen := castInternet.gen
	castInternet.mu.Unlock()
	if wasOn {
		go castInternetDown(gen)
	}
}

// castInternetStopForExit is the app-exit path: the tunnel must not outlive the
// app that switched it on.
func castInternetStopForExit() {
	castInternet.mu.Lock()
	castInternet.on, castInternet.url, castInternet.busy = false, "", false
	castInternet.provider = ""
	castInternet.mu.Unlock()
	castTunnelClose()
}

func init() {
	Cleanup = append(Cleanup, castInternetStopForExit)
}
