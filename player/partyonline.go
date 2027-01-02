package main

// partyonline.go — hosting a Watch Party room on the internet.
//
// A Watch Party room is a plain HTTP listener on the handheld. To let friends
// join from anywhere, this file publishes that listener through the same
// no-account relays Screen Share uses (built-in localhost.run SSH client,
// Cloudflare Quick Tunnel, ssh fallback). The room code and member token still
// guard every request; the public address is HTTPS and is only ever accepted
// on the tunnel domains listed in partynet.go.
//
// The online link lives only while this device hosts the room: leaving the
// room or quitting JukaHub closes the tunnel and restores the local invite.

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

var partyOnline struct {
	mu       sync.Mutex
	on       bool
	busy     bool
	url      string // "https://<id>.lhr.life" or "https://<id>.trycloudflare.com"
	provider string
	err      string
	gen      int // switch generation; stale attempts never claim the link
	cancel   context.CancelFunc
	pid      int
}

// partyOnlineStatus copies the online link's state for the screen and tests.
func partyOnlineStatus() (on, busy bool, link, lastErr string) {
	partyOnline.mu.Lock()
	defer partyOnline.mu.Unlock()
	return partyOnline.on, partyOnline.busy, partyOnline.url, partyOnline.err
}

// partyOnlineInvite is the public invite ("https://host ABCD2"), or "" while
// the room is local only.
func partyOnlineInvite() string {
	on, _, link, _ := partyOnlineStatus()
	if !on || link == "" {
		return ""
	}
	partySession.mu.Lock()
	srv := partySession.server
	partySession.mu.Unlock()
	if srv == nil {
		return ""
	}
	return link + " " + srv.room.Code()
}

// partyOnlineReadyWait bounds how long a printed tunnel name may take to serve
// the room's landing page through the public edge.
const partyOnlineReadyWait = 25 * time.Second

// partyOnlineReadyURL is the readiness URL for a tunnel base. A seam for the
// offline test, which points it at a local server.
var partyOnlineReadyURL = func(base, code string) string {
	return base + "/party?code=" + url.QueryEscape(code)
}

// partyOnlineReady asks the public address for the room's landing page until
// it answers 200, so an online invite is only handed out once a friend could
// actually open it.
func partyOnlineReady(base string, wait time.Duration, code string) error {
	base = strings.TrimSuffix(strings.TrimSpace(base), "/")
	if base == "" || !partyPublicHostAllowed(strings.TrimPrefix(base, "https://")) {
		return errors.New("the tunnel did not return a recognised public address")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	deadline := time.Now().Add(wait)
	target := partyOnlineReadyURL(base, code)
	last := "no answer"
	for time.Now().Before(deadline) {
		resp, err := client.Get(target)
		if err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			last = resp.Status
		} else {
			last = firstLine(err.Error())
		}
		time.Sleep(2 * time.Second)
	}
	return errors.New(last)
}

func partyOnlineHooks(srv *partyServer, code string, gen int) publicLinkHooks {
	return publicLinkHooks{
		claim: func(attemptGen int, provider, base string, port int) bool {
			partyOnline.mu.Lock()
			fresh := partyOnline.gen == attemptGen
			partyOnline.mu.Unlock()
			partySession.mu.Lock()
			current := partySession.server == srv
			partySession.mu.Unlock()
			return fresh && current && srv.Running() && srv.room.Code() == code
		},
		ready: func(base string, wait time.Duration) error {
			return partyOnlineReady(base, wait, code)
		},
		lost: func(base string) {
			partyOnlineLost(base, gen)
		},
		replace: func(cancel context.CancelFunc, base string, pid, attemptGen int) {
			partyOnlineReplace(cancel, base, pid, attemptGen)
		},
		isStale: func(attemptGen int) bool {
			partyOnline.mu.Lock()
			defer partyOnline.mu.Unlock()
			return partyOnline.gen != attemptGen
		},
	}
}

func partyOnlineReplace(cancel context.CancelFunc, base string, pid, gen int) {
	partyOnline.mu.Lock()
	if partyOnline.gen > gen {
		partyOnline.mu.Unlock()
		cancel()
		return
	}
	old := partyOnline.cancel
	partyOnline.cancel, partyOnline.url, partyOnline.pid = cancel, base, pid
	partyOnline.mu.Unlock()
	if old != nil {
		old()
	}
}

func partyOnlineLost(base string, gen int) {
	partyOnline.mu.Lock()
	if partyOnline.gen != gen || !partyOnline.on || partyOnline.url != base {
		partyOnline.mu.Unlock()
		return
	}
	partyOnline.on, partyOnline.busy, partyOnline.url, partyOnline.provider = false, false, "", ""
	partyOnline.cancel, partyOnline.pid = nil, 0
	partyOnline.err = "the online link closed — turn it on again"
	partyOnline.mu.Unlock()
	partyOnlineRestoreLocal()
	tbxPost(func() { partyScreen.model.builtAt = time.Time{} })
	ShowToast("Online room link closed — turn it on again", ToastKindWarning)
	logWarn("party", "online relay closed; public link cleared")
}

// partyOnlineRestoreLocal puts the room's local address back on the invite
// after an online link closes.
func partyOnlineRestoreLocal() {
	partySession.mu.Lock()
	srv := partySession.server
	partySession.mu.Unlock()
	if srv == nil || !srv.Running() {
		return
	}
	host := localIPv4()
	if host == "" {
		host = "127.0.0.1"
	}
	srv.room.SetHostAddr(net.JoinHostPort(host, strconv.Itoa(srv.Port())))
	partySession.mu.Lock()
	if partySession.server == srv {
		partySession.invite = srv.Invite()
	}
	partySession.mu.Unlock()
}

// partyOnlineStart opens a public link for the room srv is hosting. The work
// runs in the background; the screen shows "Opening online link…" until it
// answers.
func partyOnlineStart(srv *partyServer) {
	if srv == nil || !srv.Running() {
		ShowToast("Host a room first, then open it online", ToastKindWarning)
		return
	}
	if !IsOnline() {
		ShowToast("Connect to the internet to host online", ToastKindWarning)
		return
	}
	code := srv.room.Code()
	partyOnline.mu.Lock()
	if partyOnline.busy || partyOnline.on {
		partyOnline.mu.Unlock()
		ShowToast("The online link is already open or opening", ToastKindInfo)
		return
	}
	partyOnline.gen++
	gen := partyOnline.gen
	partyOnline.busy = true
	partyOnline.err = ""
	partyOnline.mu.Unlock()
	tbxPost(func() { partyScreen.model.builtAt = time.Time{} })
	ShowToast("Opening an online link for the room — this can take a minute", ToastKindInfo)
	logWarn("party", "opening online link for room %s", code)
	go partyOnlineUp(srv, srv.Port(), code, gen)
}

func partyOnlineUp(srv *partyServer, port int, code string, gen int) {
	base, provider, err := publicLinkUp(port, gen, partyOnlineHooks(srv, code, gen))
	partyOnline.mu.Lock()
	if partyOnline.gen != gen {
		partyOnline.mu.Unlock()
		return
	}
	partyOnline.busy = false
	if err != nil {
		partyOnline.on, partyOnline.url, partyOnline.provider = false, "", ""
		partyOnline.err = firstLine(err.Error())
		partyOnline.cancel, partyOnline.pid = nil, 0
		partyOnline.mu.Unlock()
		logWarn("party", "online link failed: %v", err)
		ShowToast("Online room: "+firstLine(err.Error()), ToastKindError)
		tbxPost(func() { partyScreen.model.builtAt = time.Time{} })
		return
	}
	partyOnline.on, partyOnline.url, partyOnline.provider, partyOnline.err = true, base, provider, ""
	partyOnline.mu.Unlock()

	srv.room.SetHostAddr(base)
	invite := base + " " + code
	partySession.mu.Lock()
	if partySession.server == srv {
		partySession.invite = invite
	}
	partySession.mu.Unlock()
	tbxPost(func() {
		partyScreen.model.builtAt = time.Time{}
		partyOnline.mu.Lock()
		current := partyOnline.gen == gen && partyOnline.on && partyOnline.url == base
		partyOnline.mu.Unlock()
		if !current {
			return
		}
		if partyPostInviteToChat(invite) {
			ShowToast("Online room ready — invite posted to Discord chat", ToastKindSuccess)
		} else {
			ShowToast("Online room ready — paste the invite in JukaHub Chat", ToastKindSuccess)
		}
	})
	logWarn("party", "online link %s (%s) ready for room %s", base, provider, code)
}

// partyOnlineStop closes the public link and returns the room to its local
// invite. It is called when leaving the room and at app exit.
func partyOnlineStop() {
	partyOnline.mu.Lock()
	partyOnline.gen++
	partyOnline.on, partyOnline.busy, partyOnline.url, partyOnline.provider = false, false, "", ""
	partyOnline.err = ""
	cancel := partyOnline.cancel
	partyOnline.cancel, partyOnline.pid = nil, 0
	partyOnline.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	partyOnlineRestoreLocal()
}

// partyOnlineToggle is Y on the invite card: close an online link, or open one.
func partyOnlineToggle() {
	on, busy, _, _ := partyOnlineStatus()
	if on || busy {
		partyOnlineStop()
		PlayBackSound()
		ShowToast("Online link off — the Wi-Fi invite still works", ToastKindInfo)
		tbxPost(func() { partyScreen.model.builtAt = time.Time{} })
		return
	}
	partySession.mu.Lock()
	srv := partySession.server
	partySession.mu.Unlock()
	PlayActivateSound()
	partyOnlineStart(srv)
}

func init() { Cleanup = append(Cleanup, partyOnlineStop) }
