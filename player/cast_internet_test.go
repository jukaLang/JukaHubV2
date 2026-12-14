package main

// The public Screen Share link: the watch link on a Tailscale Funnel address.

import "testing"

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
