package main

import (
	"path/filepath"
	"testing"
)

func TestYtdlpTriggerAsked(t *testing.T) {
	for tr, want := range map[ytdlpTrigger]bool{
		ytdlpTriggerRoutine: false, ytdlpTriggerFailure: false,
		ytdlpTriggerManual: true, ytdlpTriggerReinstall: true,
	} {
		if tr.asked() != want {
			t.Errorf("trigger %d asked=%v, want %v", tr, tr.asked(), want)
		}
	}
}

func TestYtdlpTakeoverTargetWithoutToolsDir(t *testing.T) {
	if got := ytdlpTakeoverTarget(&Config{}); got != "" {
		if filepath.Base(got) != "yt-dlp" && filepath.Base(got) != "yt-dlp.exe" {
			t.Fatalf("unexpected target %q", got)
		}
	}
}
