package main

// portpadswap_test.go — a launched port gets the face buttons the way
// JukaHub's own screens have them.

import (
	"strings"
	"testing"
)

func TestSwapPadMappingFaceButtons(t *testing.T) {
	const pad = "030000005e0400008e02000014010000,X360 Controller,a:b0,b:b1,back:b6,x:b2,y:b3,start:b7,platform:Linux,"
	got := swapPadMappingFaceButtons(pad, true, false)
	for _, want := range []string{"a:b1", "b:b0", "x:b2", "y:b3", "back:b6", "start:b7"} {
		if !strings.Contains(got, want) {
			t.Fatalf("A/B swap lost %q in %q", want, got)
		}
	}
	if !strings.HasPrefix(got, "030000005e0400008e02000014010000,X360 Controller,") {
		t.Fatalf("the GUID or name changed: %q", got)
	}
	both := swapPadMappingFaceButtons(pad, true, true)
	if !strings.Contains(both, "x:b3") || !strings.Contains(both, "y:b2") {
		t.Fatalf("X/Y were not swapped too: %q", both)
	}
	if same := swapPadMappingFaceButtons(pad, false, false); same != pad {
		t.Fatalf("with both swaps off the mapping changed: %q", same)
	}
}

func TestSwapPadMappingLeavesAHalfMappedPad(t *testing.T) {
	const pad = "guid,Pad,a:b0,a:b1"
	got := swapPadMappingFaceButtons(pad, true, false)
	if got != pad {
		t.Fatalf("a pad without both a and b was rewritten: %q", got)
	}
}

func TestPortPadSwapEnvOnlyForLinuxAndOnlyWhenSwapped(t *testing.T) {
	pad := "guid,Pad,a:b0,b:b1"
	if env := portPadSwapEnvFor("windows", true, false, []string{pad}); env != nil {
		t.Fatalf("a Windows launch got an SDL mapping: %v", env)
	}
	if env := portPadSwapEnvFor("linux", false, false, []string{pad}); env != nil {
		t.Fatalf("no swap was exported: %v", env)
	}
	env := portPadSwapEnvFor("linux", true, false, []string{pad})
	if len(env) != 1 || !strings.HasPrefix(env[0], "SDL_GAMECONTROLLERCONFIG=") ||
		!strings.Contains(env[0], "a:b1,b:b0") {
		t.Fatalf("portPadSwapEnvFor = %v", env)
	}
	if env := portPadSwapEnvFor("linux", true, false, nil); env != nil {
		t.Fatalf("no pads, yet an empty mapping was exported: %v", env)
	}
}
