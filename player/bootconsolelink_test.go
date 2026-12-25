package main

import "testing"

func TestBootConsoleLinkRoundTrip(t *testing.T) {
	c := &Config{}
	c.Variables.Custom = map[string]interface{}{}
	if got := bootStyleLinkedForConsole(c, "NES"); got != "" {
		t.Fatalf("default link = %q, want empty", got)
	}
	bootStyleConsoleLinkSet(c, "NES", "cinematic")
	if got := bootStyleLinkedForConsole(c, "nes"); got != "cinematic" {
		t.Fatalf("linked = %q, want cinematic", got)
	}
	bootStyleConsoleLinkSet(c, "NES", "")
	if got := bootStyleLinkedForConsole(c, "NES"); got != "" {
		t.Fatalf("unlinked = %q, want empty", got)
	}
	bootStyleConsoleLinkSet(c, "", "cinematic")
	if len(bootStyleConsoleLinkMap(c)) != 0 {
		t.Fatalf("empty console stored a link")
	}
}
