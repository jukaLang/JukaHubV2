package main

// multiplayer_online.go — publishing a Multiplayer room on the internet.
//
// Uses the same no-account relays as Screen Share and Watch Party through
// publicLinkUp. The room's code and member IDs still guard every request; the
// public link is only ever accepted on the tunnel domains in partynet.go, and
// closing the room closes the tunnel.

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

var multiplayerOnline struct {
	mu       sync.Mutex
	on       bool
	busy     bool
	url      string
	provider string
	err      string
	gen      int
	cancel   context.CancelFunc
}

func multiplayerOnlineStatus() (on, busy bool, link, lastErr string) {
	multiplayerOnline.mu.Lock()
	defer multiplayerOnline.mu.Unlock()
	return multiplayerOnline.on, multiplayerOnline.busy, multiplayerOnline.url, multiplayerOnline.err
}

var multiplayerOnlineReadyURL = func(base, code string) string {
	return base + "/room?code=" + url.QueryEscape(code)
}

func multiplayerReady(base string, wait time.Duration, code string) error {
	base = strings.TrimSuffix(strings.TrimSpace(base), "/")
	if !partyPublicHostAllowed(strings.TrimPrefix(strings.ToLower(base), "https://")) {
		return errors.New("the tunnel did not return a recognised public address")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	deadline := time.Now().Add(wait)
	target := multiplayerOnlineReadyURL(base, code)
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

func multiplayerOnlineHooks(srv *multiplayerServer, code string, gen int) publicLinkHooks {
	return publicLinkHooks{
		claim: func(attemptGen int, provider, base string, port int) bool {
			multiplayerOnline.mu.Lock()
			fresh := multiplayerOnline.gen == attemptGen
			multiplayerOnline.mu.Unlock()
			multiplayerSession.mu.Lock()
			current := multiplayerSession.server == srv
			multiplayerSession.mu.Unlock()
			return fresh && current && srv.Running() && srv.room.Code() == code
		},
		ready: func(base string, wait time.Duration) error {
			return multiplayerReady(base, wait, code)
		},
		lost: func(base string) {
			multiplayerOnlineLost(base, gen)
		},
		replace: func(cancel context.CancelFunc, base string, pid, attemptGen int) {
			multiplayerOnlineReplace(cancel, base, attemptGen)
		},
		isStale: func(attemptGen int) bool {
			multiplayerOnline.mu.Lock()
			defer multiplayerOnline.mu.Unlock()
			return multiplayerOnline.gen != attemptGen
		},
	}
}

func multiplayerOnlineReplace(cancel context.CancelFunc, base string, gen int) {
	multiplayerOnline.mu.Lock()
	if multiplayerOnline.gen > gen {
		multiplayerOnline.mu.Unlock()
		cancel()
		return
	}
	old := multiplayerOnline.cancel
	multiplayerOnline.cancel, multiplayerOnline.url = cancel, base
	multiplayerOnline.mu.Unlock()
	if old != nil {
		old()
	}
}

func multiplayerOnlineLost(base string, gen int) {
	multiplayerOnline.mu.Lock()
	if multiplayerOnline.gen != gen || !multiplayerOnline.on || multiplayerOnline.url != base {
		multiplayerOnline.mu.Unlock()
		return
	}
	multiplayerOnline.on, multiplayerOnline.busy, multiplayerOnline.url, multiplayerOnline.provider = false, false, "", ""
	multiplayerOnline.cancel = nil
	multiplayerOnline.err = "the online link closed — turn it on again"
	multiplayerOnline.mu.Unlock()
	multiplayerRestoreLocal()
	ShowToast("Multiplayer online link closed", ToastKindWarning)
}

func multiplayerRestoreLocal() {
	multiplayerSession.mu.Lock()
	srv := multiplayerSession.server
	multiplayerSession.mu.Unlock()
	if srv == nil || !srv.Running() {
		return
	}
	host := localIPv4()
	if host == "" {
		host = "127.0.0.1"
	}
	srv.room.SetHostAddr(net.JoinHostPort(host, strconv.Itoa(srv.Port())))
	multiplayerSession.mu.Lock()
	if multiplayerSession.server == srv {
		multiplayerSession.invite = srv.Invite()
	}
	multiplayerSession.mu.Unlock()
}

func multiplayerOnlineStart(srv *multiplayerServer) {
	if srv == nil || !srv.Running() {
		return
	}
	if !IsOnline() {
		ShowToast("Connect to the internet to host online", ToastKindWarning)
		return
	}
	code := srv.room.Code()
	multiplayerOnline.mu.Lock()
	if multiplayerOnline.busy || multiplayerOnline.on {
		multiplayerOnline.mu.Unlock()
		return
	}
	multiplayerOnline.gen++
	gen := multiplayerOnline.gen
	multiplayerOnline.busy, multiplayerOnline.err = true, ""
	multiplayerOnline.mu.Unlock()
	ShowToast("Opening the online room link — this can take a minute", ToastKindInfo)
	go multiplayerOnlineUp(srv, srv.Port(), code, gen)
}

func multiplayerOnlineUp(srv *multiplayerServer, port int, code string, gen int) {
	base, provider, err := publicLinkUp(port, gen, multiplayerOnlineHooks(srv, code, gen))
	multiplayerOnline.mu.Lock()
	if multiplayerOnline.gen != gen {
		multiplayerOnline.mu.Unlock()
		return
	}
	multiplayerOnline.busy = false
	if err != nil {
		multiplayerOnline.on, multiplayerOnline.url, multiplayerOnline.provider = false, "", ""
		multiplayerOnline.err = firstLine(err.Error())
		multiplayerOnline.mu.Unlock()
		ShowToast("Online room: "+firstLine(err.Error()), ToastKindError)
		return
	}
	multiplayerOnline.on, multiplayerOnline.url, multiplayerOnline.provider, multiplayerOnline.err = true, base, provider, ""
	multiplayerOnline.mu.Unlock()
	srv.room.SetHostAddr(base)
	invite := base + " " + code
	multiplayerSession.mu.Lock()
	if multiplayerSession.server == srv {
		multiplayerSession.invite = invite
	}
	multiplayerSession.mu.Unlock()
	tbxPost(func() {
		multiplayerOnline.mu.Lock()
		current := multiplayerOnline.gen == gen && multiplayerOnline.on && multiplayerOnline.url == base
		multiplayerOnline.mu.Unlock()
		if !current {
			return
		}
		postChatMessageFiles(chatDisplayName(), multiplayerChatMessageText(invite), nil, true)
		ShowToast("Online room ready — invite posted to JukaHub Chat", ToastKindSuccess)
	})
}

func multiplayerOnlineStop() {
	multiplayerOnline.mu.Lock()
	multiplayerOnline.gen++
	multiplayerOnline.on, multiplayerOnline.busy, multiplayerOnline.url, multiplayerOnline.provider = false, false, "", ""
	multiplayerOnline.err = ""
	cancel := multiplayerOnline.cancel
	multiplayerOnline.cancel = nil
	multiplayerOnline.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	multiplayerRestoreLocal()
}
