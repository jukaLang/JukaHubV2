package main

// The public Screen Share link: the watch link on a Tailscale Funnel address.

import (
	"testing"
	"time"
)

func TestCastWatchURLOn(t *testing.T) {
	if got := castWatchURLOn("https://jukahub.tail1234.ts.net", "abc"); got != "https://jukahub.tail1234.ts.net/watch?c=abc" {
		t.Fatalf("link = %q", got)
	}
	if got := castWatchURLOn("https://jukahub.tail1234.ts.net/", "a b"); got != "https://jukahub.tail1234.ts.net/watch?c=a+b" {
		t.Fatalf("escaped link = %q", got)
	}
	for _, tc := range [][2]string{{"", "tok"}, {"https://x.ts.net", ""}, {"  ", "tok"}} {
		if got := castWatchURLOn(tc[0], tc[1]); got != "" {
			t.Fatalf("castWatchURLOn(%q, %q) = %q, want empty", tc[0], tc[1], got)
		}
	}
}

func TestCastFunnelArgs(t *testing.T) {
	on := castFunnelOnArgs(8317)
	want := []string{"funnel", "--bg", "--https=443", "http://127.0.0.1:8317"}
	if len(on) != len(want) {
		t.Fatalf("args = %v", on)
	}
	for i := range want {
		if on[i] != want[i] {
			t.Fatalf("args = %v, want %v", on, want)
		}
	}
	off := castFunnelOffArgs()
	if len(off) != 3 || off[0] != "funnel" || off[2] != "off" {
		t.Fatalf("off args = %v", off)
	}
}

func TestCastFunnelAllowURL(t *testing.T) {
	msg := "Funnel is not enabled on your tailnet.\n\nTo enable, visit:\n\thttps://login.tailscale.com/f/funnel?node=n123\n"
	if got := castFunnelAllowURL(msg); got != "https://login.tailscale.com/f/funnel?node=n123" {
		t.Fatalf("allow url = %q", got)
	}
	for _, bad := range []string{"", "access denied", "no link here"} {
		if got := castFunnelAllowURL(bad); got != "" {
			t.Fatalf("castFunnelAllowURL(%q) = %q, want empty", bad, got)
		}
	}
}

func TestCastTailnetDNSName(t *testing.T) {
	out := []byte(`{"Self":{"DNSName":"jukahub.tail1234.ts.net."},"BackendState":"Running"}`)
	if got := castTailnetDNSName(out); got != "jukahub.tail1234.ts.net" {
		t.Fatalf("name = %q", got)
	}
	for _, bad := range []string{`{"Self":{"DNSName":""}}`, `not json`, `{"Self":{"DNSName":"a b"}}`} {
		if got := castTailnetDNSName([]byte(bad)); got != "" {
			t.Fatalf("castTailnetDNSName(%q) = %q, want empty", bad, got)
		}
	}
}

// TestCastReadyBlockedSpotsSinkholedTunnelNames pins the failure words that say
// the device's own network answered for a fresh tunnel address (JH-CW33PZ: on
// the TrimUI's Wi-Fi, both the built-in relay and the Cloudflare quick tunnel
// failed their readiness probes while cloudflared's own prechecks passed),
// against words that mean the tunnel itself was reached.
func TestCastReadyBlockedSpotsSinkholedTunnelNames(t *testing.T) {
	blocked := []string{
		`Get "https://quiet-moon.app.lhr.life/watch?c=x": tls: first record does not look like a TLS handshake`,
		"dial tcp: lookup quiet-moon-8f2a.trycloudflare.com: no such host",
		"dial tcp: lookup quiet-moon-8f2a.trycloudflare.com on 192.168.1.1:53: server misbehaving",
		"dial tcp 104.21.5.9:443: connect: connection refused",
	}
	for _, s := range blocked {
		if !castReadyBlocked(s) {
			t.Errorf("castReadyBlocked(%q) = false, want true", s)
		}
	}
	clear := []string{
		"",
		"the address answers 401",
		"context deadline exceeded",
		"502 Bad Gateway",
	}
	for _, s := range clear {
		if castReadyBlocked(s) {
			t.Errorf("castReadyBlocked(%q) = true, want false", s)
		}
	}
}

// TestCastInternetRetryWaitPausesOnlyAfterBlockedSweeps pins the retry pause:
// a sweep that failed for other reasons must not delay the next switch-on, and
// a blocked sweep stops delaying once the pause is over.
func TestCastInternetRetryWaitPausesOnlyAfterBlockedSweeps(t *testing.T) {
	now := time.Now()
	if got := castInternetRetryWait(time.Time{}, true, now); got != 0 {
		t.Errorf("no failure yet: wait = %v, want 0", got)
	}
	if got := castInternetRetryWait(now.Add(-10*time.Second), false, now); got != 0 {
		t.Errorf("failure not from a blocked sweep: wait = %v, want 0", got)
	}
	if got := castInternetRetryWait(now.Add(-10*time.Second), true, now); got <= 0 || got > castInternetRetryPause {
		t.Errorf("blocked 10s ago: wait = %v, want in (0, %v]", got, castInternetRetryPause)
	}
	if got := castInternetRetryWait(now.Add(-castInternetRetryPause), true, now); got != 0 {
		t.Errorf("pause over: wait = %v, want 0", got)
	}
}
