package main

import "testing"

// TestChatGroupTagForName: a device group tag at the end of a chat name is
// found in either case, the long spellings are accepted, the name in front of
// it comes back trimmed, and a name without a known tag is left alone.
func TestChatGroupTagForName(t *testing.T) {
	tests := []struct {
		name     string
		wantBase string
		wantTag  string
		wantOK   bool
	}{
		{"Alex [TSP]", "Alex", "[TSP]", true},
		{"Bo [tsp-s]", "Bo", "[TSP-S]", true},
		{"Cy [TSPS]", "Cy", "[TSPS]", true},
		{"Dee [TRIMUI BRICK]", "Dee", "[TRIMUI BRICK]", true},
		{"Eve [Hammer]", "Eve", "[HAMMER]", true},
		{"Fay [TBP]  ", "Fay", "[TBP]", true},
		{"[TH]", "", "[TH]", true},
		{"Gus", "Gus", "", false},
		{"Hal [XYZ]", "Hal [XYZ]", "", false},
	}
	for _, tc := range tests {
		base, tag, color, ok := chatGroupTagForName(tc.name)
		if ok != tc.wantOK || base != tc.wantBase || tag != tc.wantTag {
			t.Fatalf("chatGroupTagForName(%q) = (%q, %q, ok=%v), want (%q, %q, ok=%v)",
				tc.name, base, tag, ok, tc.wantBase, tc.wantTag, tc.wantOK)
		}
		if ok && color.A == 0 {
			t.Fatalf("chatGroupTagForName(%q) returned a transparent colour", tc.name)
		}
	}
}
