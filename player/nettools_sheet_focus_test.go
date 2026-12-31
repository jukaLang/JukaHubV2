package main

// A server's sheet must not open on "Stop server": the same A press that
// started the server opened it, and the next press stopped it again.

import "testing"

func TestNetToolsSafePillIndex(t *testing.T) {
	running := []toolsHubPill{
		{id: "toggle", label: "Stop server", danger: true},
		{id: "copyaddr", label: "Copy address"},
		{id: "close", label: "Close"},
	}
	if got := netToolsSafePillIndex(running, 0); got != 1 {
		t.Fatalf("focus = %d, want 1 (Copy address)", got)
	}
	if got := netToolsSafePillIndex(running, 2); got != 2 {
		t.Fatalf("a safe pill moved to %d, want 2", got)
	}
	stopped := []toolsHubPill{
		{id: "toggle", label: "Start server", accent: true},
		{id: "close", label: "Close"},
	}
	if got := netToolsSafePillIndex(stopped, 0); got != 0 {
		t.Fatalf("start focus = %d, want 0", got)
	}
	if got := netToolsSafePillIndex(nil, 0); got != 0 {
		t.Fatalf("empty sheet focus = %d, want 0", got)
	}
}
