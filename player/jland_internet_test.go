package main

import "testing"

// An invite from a host that runs its own relay carries the public address as
// well as the code, and is read as a relay join; a LAN invite is left to the
// session's own parser.
func TestJlandRelayInvite(t *testing.T) {
	relay, code, ok := jlandRelayInvite("  https://my-deck.tail1234.ts.net H7KQ2 ")
	if !ok || relay != "https://my-deck.tail1234.ts.net" || code != "H7KQ2" {
		t.Fatalf("relay invite: got %q %q %v", relay, code, ok)
	}
	// A relay on this computer, for a test.
	if relay, code, ok := jlandRelayInvite("http://localhost:8325 K7QXZ"); !ok || code != "K7QXZ" || relay == "" {
		t.Fatalf("localhost relay invite: got %q %q %v", relay, code, ok)
	}
	// A LAN session's own normalised invite is not a relay invite.
	if _, _, ok := jlandRelayInvite("http://127.0.0.1:8320 H7KQ2"); ok {
		t.Error("a LAN invite was taken for a relay invite")
	}
	for _, lan := range []string{
		"192.168.1.42:8320 H7KQ2",
		"192.168.1.42 H7KQ2",
		"https://my-deck.tail1234.ts.net",
		"https://my-deck.tail1234.ts.net H7K",
		"http://example.com H7KQ2",
		"",
	} {
		if _, _, ok := jlandRelayInvite(lan); ok {
			t.Errorf("%q was taken for a relay invite", lan)
		}
	}
}
