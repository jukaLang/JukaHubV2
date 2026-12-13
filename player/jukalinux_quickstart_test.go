package main

// jukalinux_quickstart_test.go — the Quick start variant of the setup: the
// account email is generated, the sign-in is a 4-digit PIN, and the Name
// and Look steps are skipped.

import (
	"testing"
)

func TestJlxSetupQuickStartGeneratesAccount(t *testing.T) {
	prev := jlx.setup
	defer func() { jlx.setup = prev }()
	jlx.setup = jlxSetup{}
	jlxSetupQuick(&Config{})
	if !jlx.setup.quickStart {
		t.Fatal("the Quick start variant was not started")
	}
	wantEmail := "you@" + jlxEmailDomainForMode()
	if jlx.setup.email != wantEmail {
		t.Fatalf("the email is %q, want %q", jlx.setup.email, wantEmail)
	}
	if jlx.setup.name != jlxEmailName(wantEmail) {
		t.Fatalf("the name is %q, want %q", jlx.setup.name, jlxEmailName(wantEmail))
	}
	if jlx.setup.loginKind != "pin" {
		t.Fatalf("the sign-in kind is %q, want pin", jlx.setup.loginKind)
	}
	if jlx.setup.step != jlxSetupAccount {
		t.Fatalf("the step is %d, want %d", jlx.setup.step, jlxSetupAccount)
	}
	// The sign-in method cannot leave the 4-digit PIN in Quick start.
	jlxSetupSetKind("pattern")
	if got := jlxNormalizeLoginKind(jlx.setup.loginKind); got != "pin" {
		t.Fatalf("the kind is %q, want pin", got)
	}
}

func TestJlxSetupQuickStartSkipsName(t *testing.T) {
	prev := jlx.setup
	defer func() { jlx.setup = prev }()
	wantEmail := "you@" + jlxEmailDomainForMode()
	jlx.setup = jlxSetup{
		quickStart:  true,
		email:       wantEmail,
		name:        jlxEmailName(wantEmail),
		accountPass: "password123",
		loginKind:   "pin",
		step:        jlxSetupAccount,
		field:       0,
	}
	jlxSetupNext(&Config{})
	if jlx.setup.step != jlxSetupLogin {
		t.Fatalf("the step is %d, want %d (the Name step must be skipped)", jlx.setup.step, jlxSetupLogin)
	}
}

func TestJlxSetupQuickStartRejectsOtherEmail(t *testing.T) {
	prev := jlx.setup
	defer func() { jlx.setup = prev }()
	jlx.setup = jlxSetup{quickStart: true, email: "other@jukalang.com", accountPass: "password123", step: jlxSetupAccount, field: 0}
	jlxSetupNext(&Config{})
	if jlx.setup.err == "" {
		t.Fatal("a changed email must be refused in Quick start")
	}
}

func TestJlxSetupQuickStartPinMustBeFourDigits(t *testing.T) {
	prev := jlx.setup
	defer func() { jlx.setup = prev }()
	jlx.setup = jlxSetup{quickStart: true, loginKind: "pin", pin: "12345"}
	if err := jlxSetupLoginError(); err == "" {
		t.Fatal("a 5-digit PIN must be refused in Quick start")
	}
	jlx.setup.pin = "1234"
	if err := jlxSetupLoginError(); err != "" {
		t.Fatalf("a 4-digit PIN was refused: %v", err)
	}
}
