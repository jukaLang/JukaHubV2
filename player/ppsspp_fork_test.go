package main

import (
	"testing"
)

func TestPPSSPPForkVersionFromNotes(t *testing.T) {
	name := "PPSSPP 2.0.1 for TrimUI / PowerVR handhelds (v2.0.1-trimui.1)"
	if got := ppssppVersionFromNotes(name); got != "2.0.1" {
		t.Fatalf("got %q, want 2.0.1", got)
	}
}

func TestPPSSPPForkVersionFromTag(t *testing.T) {
	cases := map[string]string{
		"v2.0.1-trimui.1": "2.0.1",
		"v2.0.1":          "2.0.1",
		"2.0.1-trimui.1":  "2.0.1",
		"":                "",
	}
	for in, want := range cases {
		if got := ppssppForkVersionFromTag(in); got != want {
			t.Errorf("ppssppForkVersionFromTag(%q) = %q, want %q", in, got, want)
		}
	}
}
