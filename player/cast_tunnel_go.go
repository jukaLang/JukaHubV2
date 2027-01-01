package main

// cast_tunnel_go.go — the relay public link built into JukaHub itself.
//
// The second Screen Share provider (cast_tunnel_lhr.go) used to be an ssh
// program run with `ssh -R 80:localhost:<port> nokey@localhost.run`. Handhelds —
// the TrimUI among them — ship no ssh client, and on the TrimUI the Cloudflare
// program exits with status 1 as well, so a share there could not get a public
// link at all ("Cloudflare: the tunnel program stopped: exit status 1").
//
// This file speaks the same SSH protocol to localhost.run with Go's own SSH
// client (golang.org/x/crypto/ssh, already part of JukaHub). No program is
// downloaded and none has to be installed: one outbound TLS-less TCP session to
// localhost.run:22, a remote forward of port 80 to the companion port, and the
// public https://<id>.lhr.life address the relay prints on a shell session.
// Connections that arrive on the relay's side are copied to 127.0.0.1:<port>.
//
// It lives as long as the companion server or the share: castTunnelClose
// cancels it the same way it stops cloudflared or the ssh program.

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	// castGoRelayAddr is the relay's ssh end.
	castGoRelayAddr = "localhost.run:22"
	// castGoRelayUser is the account localhost.run gives free relays: no key,
	// no password, no sign-up.
	castGoRelayUser = "nokey"
)

// castGoRelayDial opens the TCP connection to the relay. A variable so a test
// can point the client at a local fake relay.
var castGoRelayDial = func(ctx context.Context) (net.Conn, error) {
	d := net.Dialer{Timeout: 20 * time.Second}
	return d.DialContext(ctx, "tcp", castGoRelayAddr)
}

// castGoRelaySupported reports whether the built-in relay can be used here: it
// is pure Go, so every platform JukaHub runs on has it.
func castGoRelaySupported() bool { return true }

// castGoRelayWait bounds how long the built-in relay may take to name its
// public address.
const castGoRelayWait = 45 * time.Second

// castGoRelayKeepAlive is how often the relay connection is checked with an
// SSH keepalive; castGoRelayKeepAliveWait bounds one check. A relay that went
// away (a restart on its side, or a changed network) closes the public link
// instead of leaving a dead address on the panel.
const (
	castGoRelayKeepAlive     = 30 * time.Second
	castGoRelayKeepAliveWait = 10 * time.Second
)

// castGoRelayOpen publishes port through localhost.run and returns the public
// base address once it answers the companion page.
func castGoRelayOpen(port, gen int) (string, error) {
	return castGoRelayOpenHooks(port, gen, publicLinkHooks{ready: castTunnelReady})
}

// castGoRelayOpenWith is castGoRelayOpen with the readiness gate passed in
// (nil skips it; the tests use that to run against a local fake relay).
func castGoRelayOpenWith(port, gen int, ready func(base string, wait time.Duration) error) (string, error) {
	return castGoRelayOpenHooks(port, gen, publicLinkHooks{ready: ready})
}

// castGoRelayOpenHooks publishes port through localhost.run for whichever
// feature owns the hooks (Screen Share by default, Watch Party when given its
// own claim/close callbacks).
func castGoRelayOpenHooks(port, gen int, h publicLinkHooks) (string, error) {
	ctx, cancel := context.WithCancel(context.Background())
	fail := func(err error) (string, error) {
		cancel()
		return "", err
	}

	conn, err := castGoRelayDial(ctx)
	if err != nil {
		return fail(errors.New("cannot reach the relay: " + firstLine(err.Error())))
	}
	// Cancelling the tunnel closes the connection: the session, the forward
	// and every copy of a viewer's traffic end with it.
	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	cc, chans, reqs, err := ssh.NewClientConn(conn, castGoRelayAddr, &ssh.ClientConfig{
		User: castGoRelayUser,
		// The relay lets "nokey" in without credentials; the password method
		// with an empty word is only a fallback if it ever asks for one.
		Auth:            []ssh.AuthMethod{ssh.Password("")},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         20 * time.Second,
	})
	if err != nil {
		return fail(errors.New("relay sign-in: " + firstLine(err.Error())))
	}
	_ = conn.SetDeadline(time.Time{})
	client := ssh.NewClient(cc, chans, reqs)

	// Ask the relay for public port 80, the same forward `ssh -R 80:…` asks
	// for. The relay answers with its own listener for it.
	ln, err := client.Listen("tcp", "localhost:80")
	if err != nil {
		_ = client.Close()
		return fail(errors.New("the relay refused the forward: " + firstLine(err.Error())))
	}

	// A shell session makes the relay print the public address. It is read
	// from stdout and stderr alike: the line says "… tunneled with tls
	// termination, https://<id>.app.lhr.life".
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
		// The shell request goes out without waiting for its reply: localhost.run
		// never answers it, and waiting there blocked before a single line was
		// read (x/crypto's Shell waits; OpenSSH does not wait to print).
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
	// companion server on this device.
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
		_ = client.Close()
		_ = ln.Close()
		return fail(errors.New("the relay did not name an address in time"))
	}

	// The relay prints the address before the route is live, so the link is
	// only handed out once it answers the served page.
	if err := h.readyLink(u, castTunnelReadyWait); err != nil {
		_ = client.Close()
		_ = ln.Close()
		return fail(errors.New("the relay printed " + u + " but the address does not answer: " + err.Error()))
	}

	if !h.claimLink(gen, "localhostrun", u, port) {
		// A newer switch owns the link now: this relay closes instead of
		// running on beside it.
		_ = client.Close()
		_ = ln.Close()
		return "", errors.New("a newer switch superseded this one")
	}
	h.replaceLink(func() {
		cancel()
		_ = ln.Close()
		_ = client.Close()
	}, u, 0, gen)

	// The connection is watched while the link is up. Wait returns when the
	// relay closes it: the link is cleared unless this side closed it (a
	// normal stop). The keepalive finds a relay that went silent without
	// closing the TCP connection.
	go func() {
		_ = client.Wait()
		select {
		case <-ctx.Done():
			return
		default:
		}
		h.lostLink(u)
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
	return u, nil
}

// castGoRelayUp publishes the companion server with the built-in relay. The
// link is claimed and the connection registered inside castGoRelayOpen, which
// knows the attempt's generation.
func castGoRelayUp(port, gen int) error {
	_, err := castGoRelayOpen(port, gen)
	return err
}
