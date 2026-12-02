package main

// childenv_pwd_test.go covers the folder a child believes it starts in: a
// firmware launch script that builds a path from "$PWD" must find its own
// system folder, not JukaHub's (JH-XXJVHM: Sega CD on CrossMix exited 1 in
// under two seconds with nothing missing).

import (
	"strings"
	"testing"
)

func TestChildEnvPWDNamesTheChildFolder(t *testing.T) {
	env := []string{"HOME=/", "PWD=/mnt/SDCARD/Apps/JukaHub", "PATH=/usr/bin"}
	got := childEnvWithPWD(env, "/mnt/SDCARD/Emus/SEGACD")

	if v, _ := childEnvLookup(got, "PWD"); v != "/mnt/SDCARD/Emus/SEGACD" {
		t.Fatalf("PWD = %q, want the launch folder", v)
	}
	// One entry only: the inherited one is replaced, not duplicated.
	n := 0
	for _, kv := range got {
		if strings.HasPrefix(kv, "PWD=") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("PWD appears %d times: %v", n, got)
	}
	// The rest of the environment is untouched, order kept.
	if v, _ := childEnvLookup(got, "HOME"); v != "/" {
		t.Fatalf("HOME = %q", v)
	}
	if len(got) != len(env) {
		t.Fatalf("environment grew: %v", got)
	}
}

// An environment without PWD gets one; a call with no folder leaves it alone.
func TestChildEnvPWDAddedOnlyWhereThereIsAFolder(t *testing.T) {
	got := childEnvWithPWD([]string{"HOME=/"}, "/mnt/SDCARD/Emus/SEGACD")
	if v, ok := childEnvLookup(got, "PWD"); !ok || v != "/mnt/SDCARD/Emus/SEGACD" {
		t.Fatalf("PWD = %q, present %v", v, ok)
	}
	env := []string{"HOME=/", "PWD=/elsewhere"}
	if got := childEnvWithPWD(env, ""); len(got) != len(env) {
		t.Fatalf("no folder changed the environment: %v", got)
	}
}
