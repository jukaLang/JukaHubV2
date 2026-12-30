package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// TestCastGoRelayTunnelsThroughBuiltInSSH runs the built-in relay client
// against a fake localhost.run relay: it signs in without a password, asks for
// the remote forward of port 80, reads the public address the relay prints, and
// copies a viewer's connection to the local companion server.
func TestCastGoRelayTunnelsThroughBuiltInSSH(t *testing.T) {
	// The companion server the tunnel must reach.
	asked := make(chan string, 1)
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.URL.RequestURI()
		_, _ = w.Write([]byte("watch page"))
	}))
	defer local.Close()
	_, portStr, _ := net.SplitHostPort(strings.TrimPrefix(local.URL, "http://"))
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("local server port: %v", err)
	}

	// A fake relay on a local port.
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	relayLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer relayLn.Close()

	viewerDone := make(chan string, 1)
	forwarded := make(chan struct{}, 1)
	go func() {
		conn, err := relayLn.Accept()
		if err != nil {
			return
		}
		scfg := &ssh.ServerConfig{NoClientAuth: true}
		scfg.AddHostKey(signer)
		sconn, chans, reqs, err := ssh.NewServerConn(conn, scfg)
		if err != nil {
			return
		}
		defer sconn.Close()
		go func() {
			for req := range reqs {
				ok := req.Type == "tcpip-forward" || req.Type == "cancel-tcpip-forward"
				if req.WantReply {
					_ = req.Reply(ok, nil)
				}
				if req.Type == "tcpip-forward" {
					select {
					case forwarded <- struct{}{}:
					default:
					}
				}
			}
		}()
		go func() {
			for nc := range chans {
				if nc.ChannelType() != "session" {
					_ = nc.Reject(ssh.UnknownChannelType, "only a shell")
					continue
				}
				ch, creqs, err := nc.Accept()
				if err != nil {
					continue
				}
				go func() {
					for creq := range creqs {
						if creq.Type == "shell" {
							_ = creq.Reply(true, nil)
							_, _ = ch.Write([]byte("abcd1234.app.lhr.life tunneled with tls termination, https://abcd1234.app.lhr.life\r\n"))
							continue
						}
						if creq.WantReply {
							_ = creq.Reply(false, nil)
						}
					}
				}()
			}
		}()
		// A viewer opens the public address: the relay hands the connection
		// to the client as a forwarded-tcpip channel.
		select {
		case <-forwarded:
		case <-time.After(3 * time.Second):
			return
		}
		time.Sleep(100 * time.Millisecond)
		payload := ssh.Marshal(struct {
			Host       string
			Port       uint32
			OriginAddr string
			OriginPort uint32
		}{"localhost", 80, "203.0.113.9", 4321})
		ch, creqs, err := sconn.OpenChannel("forwarded-tcpip", payload)
		if err != nil {
			viewerDone <- "open: " + err.Error()
			return
		}
		go ssh.DiscardRequests(creqs)
		_, _ = ch.Write([]byte("GET /watch?c=tok HTTP/1.1\r\nHost: abcd1234.app.lhr.life\r\nConnection: close\r\n\r\n"))
		body, _ := io.ReadAll(ch)
		viewerDone <- string(body)
	}()

	oldDial := castGoRelayDial
	castGoRelayDial = func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", relayLn.Addr().String())
	}
	oldCancel := castTunnelClose
	t.Cleanup(func() {
		castGoRelayDial = oldDial
		oldCancel()
	})

	base, err := castGoRelayOpenWith(port, castInternetSwitchGen(), nil)
	if err != nil {
		t.Fatalf("built-in relay: %v", err)
	}
	if base != "https://abcd1234.app.lhr.life" {
		t.Fatalf("relay base = %q", base)
	}
	select {
	case path := <-asked:
		if path != "/watch?c=tok" {
			t.Fatalf("companion got %q, want the viewer's path", path)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the forwarded connection never reached the companion server")
	}
	select {
	case body := <-viewerDone:
		if !strings.Contains(body, "watch page") {
			t.Fatalf("viewer got %q, want the companion page", body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the viewer's connection got no answer")
	}
}

// The built-in relay is the fallback provider on every platform, so a device
// without cloudflared or ssh still offers a public link.
func TestCastGoRelayIsAlwaysAvailable(t *testing.T) {
	if !castGoRelaySupported() {
		t.Fatal("the built-in relay reports no support")
	}
	if !castInternetPossible() {
		t.Fatal("a public link should be possible with the built-in relay")
	}
}
