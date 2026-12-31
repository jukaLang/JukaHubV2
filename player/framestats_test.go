package main

// framestats_test.go — the interactive/idle split that keeps a 1 fps still-frame
// cadence out of the frame-rate figure (framestats.go).

import (
	"strings"
	"testing"
	"time"
)

func TestFrameStatsSeparatesIdleRedraws(t *testing.T) {
	s := newFrameStats()
	now := time.Unix(1_700_000_000, 0)
	// One minute of Home at rest: 60 idle redraws, then 100 interactive frames
	// at 10 ms — the shape a real session has.
	for i := 0; i < 60; i++ {
		if _, ok := s.add(2*time.Millisecond, false, now); ok {
			t.Fatalf("logged at frame %d, before the window ended", i+1)
		}
		now = now.Add(time.Second)
	}
	line, logged := "", false
	for i := 0; i < 100; i++ {
		if l, ok := s.add(10*time.Millisecond, true, now); ok {
			line, logged = l, true
		}
	}
	if !logged {
		t.Fatal("the window did not end after a minute")
	}
	if !strings.Contains(line, "1 interactive") {
		t.Fatalf("interactive count missing from %q", line)
	}
	if !strings.Contains(line, "60 idle redraws") {
		t.Fatalf("idle redraws not named as such in %q", line)
	}
	if strings.Contains(line, " fps") {
		t.Fatalf("the window line still quotes an fps that mixes the two: %q", line)
	}
}

func TestFrameStatsDiagnosticsQuoteInteractiveRate(t *testing.T) {
	s := newFrameStats()
	now := time.Unix(1_700_000_000, 0)
	s.started = now.Add(-time.Hour)
	for i := 0; i < 900; i++ { // 10 ms interactive: ~100 fps equivalent
		s.add(10*time.Millisecond, true, now)
	}
	for i := 0; i < 3600; i++ { // an hour of 1 fps idle redraws
		s.add(time.Millisecond, false, now)
	}
	lines := s.snapshot().diagnosticsLines()
	head := lines[0]
	if !strings.Contains(head, "interactive: 900 frames") {
		t.Fatalf("interactive frames missing: %q", head)
	}
	if !strings.Contains(head, "~100 fps equivalent") {
		t.Fatalf("interactive rate not derived from the average: %q", head)
	}
	if !strings.Contains(head, "3600 idle redraws (1 fps by design)") {
		t.Fatalf("idle redraws not stated as by design: %q", head)
	}
	if strings.Contains(head, "(1.3 fps)") {
		t.Fatalf("the headline still averages idle redraws into an fps: %q", head)
	}
}

func TestFrameStatsTooFewInteractiveFramesIsNotRated(t *testing.T) {
	s := newFrameStats()
	now := time.Unix(1_700_000_000, 0)
	s.started = now.Add(-5 * time.Minute)
	for i := 0; i < 5; i++ {
		s.add(10*time.Millisecond, true, now)
	}
	for i := 0; i < 300; i++ {
		s.add(time.Millisecond, false, now)
	}
	head := s.snapshot().diagnosticsLines()[0]
	if !strings.Contains(head, "too few to rate") {
		t.Fatalf("five frames were quoted as a rate: %q", head)
	}
	if strings.Contains(head, "fps equivalent") {
		t.Fatalf("a rate was claimed from five frames: %q", head)
	}
}

func TestFrameStatsIdleOnlyWindow(t *testing.T) {
	s := newFrameStats()
	now := time.Unix(1_700_000_000, 0)
	var line string
	var ok bool
	for i := 0; i < 61; i++ { // a minute of idle redraws, one a second
		line, ok = s.add(time.Millisecond, false, now)
		now = now.Add(time.Second)
	}
	if !ok || !strings.Contains(line, "0 interactive, 61 idle redraws (1 fps by design)") {
		t.Fatalf("an idle-only window should say so, got %q (logged %v)", line, ok)
	}
}
