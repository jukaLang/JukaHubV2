package main

import (
	"strings"
	"testing"
)

func TestLogWithholdSuspectLines(t *testing.T) {
	got := logWithholdSuspectLines("core: azahar\npassword:\nhunter2\nexit status 1")
	if strings.Contains(got, "password") || strings.Contains(got, "hunter2") {
		t.Fatalf("credential survived: %q", got)
	}
	if !strings.Contains(got, "core: azahar") || !strings.Contains(got, "exit status 1") {
		t.Fatalf("unrelated lines were lost: %q", got)
	}
}
