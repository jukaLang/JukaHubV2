package main

import (
	"strings"
	"testing"
)

func TestResumeLastGameSwitch(t *testing.T) {
	off := &Config{}
	off.Variables.Custom = map[string]interface{}{}
	if resumeLastGameEnabled(off) {
		t.Fatal("resume last game must be off by default")
	}
	on := &Config{}
	on.Variables.Custom = map[string]interface{}{resumeLastGameKey: true}
	if !resumeLastGameEnabled(on) {
		t.Fatal("resume last game did not read the switch")
	}
	if resumeLastGameEnabled(nil) {
		t.Fatal("nil config must be off")
	}
}

func TestResumeLastPick(t *testing.T) {
	if _, ok := resumeLastPick(nil); ok {
		t.Fatal("empty recents must not pick a game")
	}
	if _, ok := resumeLastPick([]recentGame{{Path: "  "}}); ok {
		t.Fatal("blank path must not be picked")
	}
	items := []recentGame{
		{Path: "/roms/gba/newest.gba", Title: "Newest"},
		{Path: "/roms/snes/older.sfc", Title: "Older"},
	}
	g, ok := resumeLastPick(items)
	if !ok || g.Title != "Newest" {
		t.Fatalf("pick = %+v, %v, want Newest", g, ok)
	}
}

func TestResumeLastCountdown(t *testing.T) {
	if got := resumeLastCountdownText("Mario", 5); !strings.Contains(got, "Mario") || !strings.Contains(got, "5 s") || !strings.Contains(got, "cancel") {
		t.Fatalf("countdown text = %q", got)
	}
	// Cancelling when nothing runs is false; an armed countdown cancels once.
	if resumeLastCancel() {
		t.Fatal("cancel with no countdown returned true")
	}
	cancel := make(chan struct{})
	resumeLastState.mu.Lock()
	resumeLastState.active = true
	resumeLastState.cancel = cancel
	resumeLastState.mu.Unlock()
	if !resumeLastCancel() {
		t.Fatal("armed countdown was not cancelled")
	}
	select {
	case <-cancel:
	default:
		t.Fatal("cancel channel was not closed")
	}
	if resumeLastState.active {
		t.Fatal("countdown still marked active after cancel")
	}

	// Noting input moves the sequence the countdown watches.
	before := resumeLastInputSeq.Load()
	resumeLastNoteInput()
	if resumeLastInputSeq.Load() == before {
		t.Fatal("input note did not move the sequence")
	}
}
