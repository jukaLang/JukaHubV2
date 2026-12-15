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
	"time"
)

// castFunnelHTTPSPort is the public port a Tailscale Funnel can use; 443 is
// the one a viewer can type without naming a port.
const castFunnelHTTPSPort = 443

// castInternetState is the funnel as the panel reads it.
var castInternet struct {
	mu   sync.Mutex
	on   bool
	busy bool
	url  string // "https://<name>.ts.net" while on
	port int    // the companion port the funnel points at
	err  string
}

// castInternetStatus copies the funnel's state for the panel and the tests.
func castInternetStatus() (on, busy bool, link, lastErr string) {
	castInternet.mu.Lock()
	defer castInternet.mu.Unlock()
	return castInternet.on, castInternet.busy, castInternet.url, castInternet.err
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

// castInternetPossible reports whether this device has the Tailscale command
// line the funnel runs through, so the Share chip can try the public link.
func castInternetPossible() bool {
	_, _, ok := tailscaleCLI()
	return ok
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

// castInternetSet switches the public funnel on or off. It runs the Tailscale
// command line, which can take seconds, so the work happens in the background
// and the panel reads the state on its next refresh. The port is taken here,
// on the calling (render) thread, because the companion server's is.
func castInternetSet(on bool) {
	port := 0
	if companion.srv != nil {
		port = companion.srv.Port()
	}
	castInternet.mu.Lock()
	if castInternet.busy {
		castInternet.mu.Unlock()
		return
	}
	if on && port <= 0 {
		castInternet.err = "Screen Share is not serving yet"
		castInternet.mu.Unlock()
		return
	}
	castInternet.busy = true
	castInternet.mu.Unlock()
	if on {
		go castInternetUp(port)
		return
	}
	castInternet.mu.Lock()
	castInternet.on, castInternet.url, castInternet.err = false, "", ""
	castInternet.mu.Unlock()
	go castInternetDown()
}

// castFunnelAllowURL is the admin-console link a "Funnel is not enabled"
// message carries: the one switch the first use needs. Pure.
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

// castInternetUp publishes the companion server and records its address.
func castInternetUp(port int) {
	finish := func(err error) {
		castInternet.mu.Lock()
		castInternet.busy = false
		if err != nil {
			castInternet.on, castInternet.url = false, ""
			castInternet.err = firstLine(err.Error())
		}
		castInternet.mu.Unlock()
		if err != nil {
			// The whole message (the allow-list link is on its own line) goes
			// to the log; the toast names the link when Tailscale sent one.
			logWarn("cast", "internet link: %v", err)
			if allow := castFunnelAllowURL(err.Error()); allow != "" {
				ShowToast("Allow Tailscale Funnel here, then try again: "+allow, ToastKindWarning)
				return
			}
			ShowToast("Internet link: "+firstLine(err.Error()), ToastKindError)
			return
		}
		_, _, link, _ := castInternetStatus()
		ShowToast("Internet link ready — "+link, ToastKindSuccess)
	}

	if _, err := tailscaledRunCLI(40*time.Second, castFunnelOnArgs(port)...); err != nil {
		finish(err)
		return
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
		finish(errors.New("Tailscale has no name for this device yet — turn Tailscale on and sign in first"))
		return
	}
	castInternet.mu.Lock()
	castInternet.on, castInternet.port, castInternet.url, castInternet.err = true, port, "https://"+name, ""
	castInternet.mu.Unlock()
	finish(nil)
}

// castInternetDown closes the funnel.
func castInternetDown() {
	_, err := tailscaledRunCLI(20*time.Second, castFunnelOffArgs()...)
	castInternet.mu.Lock()
	castInternet.busy = false
	if err != nil {
		castInternet.err = firstLine(err.Error())
	}
	castInternet.mu.Unlock()
}

// castInternetShareOff closes the funnel because what it serves is going away:
// sharing switched off, or the companion server stopping. It clears the state
// at once so the panel shows the local link again.
func castInternetShareOff() {
	castInternet.mu.Lock()
	wasOn := castInternet.on || castInternet.busy
	castInternet.on, castInternet.busy, castInternet.url, castInternet.err = false, false, "", ""
	castInternet.mu.Unlock()
	if wasOn {
		go castInternetDown()
	}
}

// castInternetStopForExit is the app-exit path: the funnel must not outlive the
// app that switched it on. It gives the command a short deadline so quitting
// is not held up.
func castInternetStopForExit() {
	castInternet.mu.Lock()
	on := castInternet.on
	castInternet.on, castInternet.url, castInternet.busy = false, "", false
	castInternet.mu.Unlock()
	if on {
		_, _ = tailscaledRunCLI(4*time.Second, castFunnelOffArgs()...)
	}
}

func init() {
	Cleanup = append(Cleanup, castInternetStopForExit)
}
