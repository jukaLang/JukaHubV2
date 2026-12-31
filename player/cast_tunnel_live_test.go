package main

// cast_tunnel_live_test.go — the live proof of the public Screen Share link.
//
// The rest of the cast tests run offline. This one starts the real companion
// server, calls the same internet-share entry point the panel and the Share
// chip use (castInternetSet), lets it download cloudflared and open a Cloudflare
// quick tunnel, then asks the public https address for the watch page and the
// stream. It is skipped unless JUKAHUB_LIVE_TUNNEL=1, because it needs the
// network and a few minutes on the first run.
//
//	JUKAHUB_LIVE_TUNNEL=1 go test -vet=off -run TestLiveCastTunnel -v -timeout 20m .
//
// It stops the share at the end and checks that the tunnel is closed.

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLiveCastTunnelPublishesTheWatchPage(t *testing.T) {
	if os.Getenv("JUKAHUB_LIVE_TUNNEL") != "1" {
		t.Skip("set JUKAHUB_LIVE_TUNNEL=1 to run the live Cloudflare quick-tunnel test")
	}
	srv := newCompanionServer("123456", "", func(companionEvent) {})
	if err := srv.Start(); err != nil {
		t.Fatalf("companion server did not start: %v", err)
	}
	companion.srv = srv
	t.Cleanup(func() {
		castInternetSet(false)
		companion.srv = nil
		srv.Stop()
	})
	token := castShareToken()
	castEnabled.Store(true)
	t.Cleanup(func() { castEnabled.Store(false) })

	start := time.Now()
	// The share opening its public link by itself is the path a user hits when
	// they switch Screen Share on, so start it that way.
	castAutoInternetOpen()
	if on, busy, _, _ := castInternetStatus(); !on && !busy {
		t.Fatal("switching sharing on did not start a public link")
	}
	deadline := time.Now().Add(12 * time.Minute)
	var base, lastErr string
	for time.Now().Before(deadline) {
		on, busy, link, err := castInternetStatus()
		lastErr = err
		if on && link != "" {
			base = link
			break
		}
		if !busy && err != "" {
			t.Fatalf("the internet link failed after %s: %s", time.Since(start).Round(time.Second), err)
		}
		time.Sleep(500 * time.Millisecond)
	}
	if base == "" {
		t.Fatalf("no public link after %s (last error %q)", time.Since(start).Round(time.Second), lastErr)
	}
	t.Logf("public link %s opened in %s", base, time.Since(start).Round(time.Second))
	if !castShareLinkIsPublic(base) {
		t.Fatalf("%q is not treated as an anywhere link", base)
	}
	t.Logf("provider %q", castInternetProvider())
	if !strings.Contains(base, ".trycloudflare.com") && !strings.Contains(base, ".ts.net") && !strings.Contains(base, ".lhr.life") {
		t.Fatalf("public link %q names no known public provider", base)
	}

	link := castWatchURLOn(base, token)
	client := &http.Client{
		Timeout: 45 * time.Second,
		// The public name resolves at Cloudflare and the edge waits for the
		// origin; a redirect from https to https is not expected, so a 3xx is
		// reported rather than followed silently.
		CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse },
	}
	var lastStatus string
	attempt := 0
	for time.Now().Before(deadline) {
		attempt++
		began := time.Now()
		resp, err := client.Get(link)
		t.Logf("attempt %d to %s took %s", attempt, link, time.Since(began).Round(time.Millisecond))
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			text := string(body)
			lastStatus = resp.Status + " from " + link
			if resp.StatusCode == http.StatusOK && strings.Contains(text, "<html") {
				if !strings.Contains(text, "watch") && !strings.Contains(text, "JukaHub") {
					t.Fatalf("public watch page is not the viewer page: %.200q", text)
				}
				t.Logf("public watch page served: %s, %d bytes", resp.Status, len(body))
				goto watchOK
			}
		} else {
			lastStatus = err.Error()
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatalf("the public watch page never answered: %s", lastStatus)

watchOK:
	// The stream is the picture the page's <img> asks for. Answering its headers
	// proves the MJPEG route is reachable through the public host and the token
	// still validates there.
	stream := base + "/stream?c=" + token
	streamClient := &http.Client{Timeout: 20 * time.Second}
	resp, err := streamClient.Get(stream)
	if err != nil {
		t.Fatalf("public stream failed: %v", err)
	}
	contentType := resp.Header.Get("Content-Type")
	resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		t.Fatalf("public stream refused the share token: %s", resp.Status)
	}
	if resp.StatusCode >= 500 {
		t.Fatalf("public stream answered %s", resp.Status)
	}
	t.Logf("public stream answered %s (%s)", resp.Status, contentType)

	// Stopping the share must close the tunnel.
	castInternetSet(false)
	for i := 0; i < 60; i++ {
		if on, busy, _, _ := castInternetStatus(); !on && !busy {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if on, busy, _, _ := castInternetStatus(); on || busy {
		t.Fatalf("the internet link is still %v/%v after stopping the share", on, busy)
	}
	if url := castTunnelOpenURL(); url != "" {
		t.Fatalf("the quick tunnel still records %q after stopping the share", url)
	}
	if pid := castTunnelPID(); pid > 0 {
		t.Fatalf("the tunnel process %d is still recorded after stopping the share", pid)
	}
}

// TestLiveCastGoRelayPublishesTheWatchPage is the live proof of the built-in
// relay (cast_tunnel_go.go), the provider a handheld without ssh uses when the
// Cloudflare program fails: it starts the real companion server, publishes it
// through localhost.run with Go's own SSH client, and asks the public address
// for the watch page and the stream. Skipped unless JUKAHUB_LIVE_TUNNEL=1.
func TestLiveCastGoRelayPublishesTheWatchPage(t *testing.T) {
	if os.Getenv("JUKAHUB_LIVE_TUNNEL") != "1" {
		t.Skip("set JUKAHUB_LIVE_TUNNEL=1 to run the live built-in relay test")
	}
	srv := newCompanionServer("123456", "", func(companionEvent) {})
	if err := srv.Start(); err != nil {
		t.Fatalf("companion server did not start: %v", err)
	}
	companion.srv = srv
	t.Cleanup(func() {
		castTunnelClose()
		companion.srv = nil
		srv.Stop()
	})
	token := castShareToken()
	castEnabled.Store(true)
	t.Cleanup(func() { castEnabled.Store(false) })

	began := time.Now()
	base, err := castGoRelayOpen(srv.Port(), castInternetSwitchGen())
	if err != nil {
		t.Fatalf("built-in relay failed after %s: %v", time.Since(began).Round(time.Second), err)
	}
	t.Logf("built-in relay link %s opened in %s", base, time.Since(began).Round(time.Second))
	if !strings.HasSuffix(base, ".lhr.life") {
		t.Fatalf("built-in relay link %q is not a localhost.run address", base)
	}
	link := castWatchURLOn(base, token)
	client := &http.Client{Timeout: 45 * time.Second}
	resp, err := client.Get(link)
	if err != nil {
		t.Fatalf("public watch page failed: %v", err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "<html") {
		t.Fatalf("public watch page answered %s, %.120q", resp.Status, string(body))
	}
	t.Logf("public watch page served: %s, %d bytes", resp.Status, len(body))

	stream, err := (&http.Client{Timeout: 20 * time.Second}).Get(base + "/stream?c=" + token)
	if err != nil {
		t.Fatalf("public stream failed: %v", err)
	}
	ct := stream.Header.Get("Content-Type")
	stream.Body.Close()
	if stream.StatusCode == http.StatusForbidden || stream.StatusCode == http.StatusUnauthorized || stream.StatusCode >= 500 {
		t.Fatalf("public stream answered %s", stream.Status)
	}
	t.Logf("public stream answered %s (%s)", stream.Status, ct)

	castTunnelClose()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && castTunnelOpenURL() != "" {
		time.Sleep(100 * time.Millisecond)
	}
	if url := castTunnelOpenURL(); url != "" {
		t.Fatalf("the built-in relay still records %q after closing", url)
	}
}
