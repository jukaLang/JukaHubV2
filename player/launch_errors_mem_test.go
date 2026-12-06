package main

// launch_errors_mem_test.go — a launch the Android memory pre-flight refused
// (androidpak_mem_test.go's refusal, filed as JH-VQSAEG) is not a dead end on
// the card the player actually reads. The refusal carries a "Launch anyway"
// that starts the same profile again with the check skipped for that one
// start: the card is read as state here, because drawing it needs SDL; the
// press is driven through the card's own confirm action, with its click
// silenced (launchFailureBackSound). The answer itself is an argument of the
// start the button passes it to (the APK Store's Play, the Game Profiles
// panel, the Games Library), so no state outlives the start it belongs to —
// there is nothing left armed behind a start that refuses before it launches.

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// launchMemTestRefusal is the card's own sentence at the reported numbers: 288
// MiB free against 314 MiB needed (26 staged + 192 runtime + 96 for the hub).
func launchMemTestRefusal() error {
	return withLaunchFailureKind(launchFailureMemory, errors.New(
		"not enough free memory for this launch: 288 MiB free, launch needs ~314 MiB "+
			"(staged 26 MiB + runtime 192 MiB, keeping 96 MiB for the hub itself) — "+
			"JukaHub already freed what it could; free memory and try again, or launch it anyway"))
}

// TestMemoryRefusalCardOffersLaunchAnyway is the whole path from the refusal to
// the next start: the card names the way forward, opens on Cancel (the
// override is deliberate), and its press runs the start the caller armed with
// the player's answer — nothing else.
func TestMemoryRefusalCardOffersLaunchAnyway(t *testing.T) {
	launchFailure = launchFailureState{}
	t.Cleanup(func() { launchFailure = launchFailureState{} })

	err := launchMemTestRefusal()
	starts := 0
	retry := launchMemoryRetry(err, func() { starts++ })
	if retry == nil {
		t.Fatal("the memory refusal got no Launch anyway")
	}
	if retry.label != "Launch anyway" {
		t.Fatalf("retry label = %q, want Launch anyway", retry.label)
	}
	showLaunchFailureDialogRetry("Luanti", err, "", retry)

	if !launchFailure.open || launchFailure.retry != retry {
		t.Fatal("the card did not carry the retry")
	}
	if launchFailure.focus != launchFocusCancel {
		t.Fatalf("the card opens on focus %d, want Cancel (%d) — the override is not the default press", launchFailure.focus, launchFocusCancel)
	}
	if label, focus := launchFailureFixButton(&launchFailure); label != "Launch anyway" || focus != launchFocusRetry {
		t.Fatalf("the card's fix button = %q at focus %d, want Launch anyway at focus %d", label, focus, launchFocusRetry)
	}
	// The card still reports the failure: Launch anyway is a way forward, not
	// a reason to stop telling JukaHub about it.
	if launchFailure.report == nil {
		t.Fatal("the memory card no longer offers its bug report")
	}

	st := launchFailure
	var body strings.Builder
	for _, line := range launchFailureParagraphs(&st) {
		body.WriteString(line.text)
		body.WriteString("\n")
	}
	for _, want := range []string{"Free memory", "Launch anyway"} {
		if !strings.Contains(body.String(), want) {
			t.Fatalf("the card does not say %q:\n%s", want, body.String())
		}
	}

	retry.run()
	if starts != 1 {
		t.Fatalf("Launch anyway started the game %d times, want once", starts)
	}
}

// TestOnlyMemoryRefusalsGetLaunchAnyway pins the button to the one failure it
// is honest for: a missing runtime or a broken profile must keep the card it
// has, with no press that starts something JukaHub knows cannot run.
func TestOnlyMemoryRefusalsGetLaunchAnyway(t *testing.T) {
	cases := []error{
		withLaunchFailureKind(launchFailureRuntimeMissing, errors.New("AndroidRT is not installed yet")),
		withLaunchFailureKind(launchFailureProfileExecutableMissing, errors.New("the APK is gone")),
		errors.New("plain failure"),
		nil,
	}
	for _, err := range cases {
		if got := launchMemoryRetry(err, func() {}); got != nil {
			t.Fatalf("%v got a Launch anyway", err)
		}
	}
	if got := launchMemoryRetry(launchMemTestRefusal(), nil); got != nil {
		t.Fatal("a refusal with nothing to start got a Launch anyway")
	}
}

// TestCardPressStartsTheRefusedGame presses the card's own buttons the way A
// does — the whole way from the reported refusal to the next start: the
// memory card's confirm closes it and runs the start, Cancel closes it and
// runs nothing, and a press before the card is armed does neither.
func TestCardPressStartsTheRefusedGame(t *testing.T) {
	prevSound := launchFailureBackSound
	launchFailureBackSound = func() {}
	launchFailure = launchFailureState{}
	t.Cleanup(func() {
		launchFailureBackSound = prevSound
		launchFailure = launchFailureState{}
	})

	err := launchMemTestRefusal()
	starts := 0
	retry := launchMemoryRetry(err, func() { starts++ })
	if retry == nil {
		t.Fatal("the memory refusal got no Launch anyway")
	}

	// A press while the card is still arming is the press meant for Play.
	showLaunchFailureDialogRetry("Luanti", err, "", retry)
	launchFailureAction(tbxActConfirm)
	if !launchFailure.open || starts != 0 {
		t.Fatal("an unarmed press closed the card or started the game")
	}

	// Armed, on Cancel (where the card opens): the safe press, which starts
	// nothing.
	launchFailure.openedAt = time.Now().Add(-launchFailureArmDelay)
	if launchFailure.focus != launchFocusCancel {
		t.Fatalf("the card is on focus %d, want Cancel (%d)", launchFailure.focus, launchFocusCancel)
	}
	launchFailureAction(tbxActConfirm)
	if launchFailure.open || starts != 0 {
		t.Fatalf("Cancel started the game (%d) or left the card open: open=%v", starts, launchFailure.open)
	}

	// Left (or a tap on the leftmost button), then A: Launch anyway.
	showLaunchFailureDialogRetry("Luanti", err, "", retry)
	launchFailure.openedAt = time.Now().Add(-launchFailureArmDelay)
	launchFailure.focus = launchFocusRetry
	launchFailureAction(tbxActConfirm)
	if launchFailure.open {
		t.Fatal("the card stayed open after Launch anyway")
	}
	if starts != 1 {
		t.Fatalf("the press started the game %d times, want once", starts)
	}
}

// TestMemorySuggestionNamesSwapOnlyWhenItIsOff pins the two wordings the
// memory advice switches between: swap offered when there is none, and said to
// be already on when there is.
func TestMemorySuggestionNamesSwapOnlyWhenItIsOff(t *testing.T) {
	const risk = "can stutter or end suddenly"
	off := launchMemorySuggestion(false)
	if !strings.Contains(off, "turn on Settings → Games & emulators → Extra memory (swap)") {
		t.Fatalf("swap-off advice does not offer the setting: %q", off)
	}
	on := launchMemorySuggestion(true)
	if !strings.Contains(on, "Extra memory (swap) is already on") {
		t.Fatalf("swap-on advice does not say swap is already on: %q", on)
	}
	if strings.Contains(on, "turn on Settings") {
		t.Fatalf("swap-on advice still offers the setting: %q", on)
	}
	for _, s := range []string{off, on} {
		if !strings.Contains(s, "Free memory") || !strings.Contains(s, "Launch anyway") || !strings.Contains(s, risk) {
			t.Fatalf("advice lost what it has to say: %q", s)
		}
	}
}
