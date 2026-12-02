package main

import (
	"math"
	"testing"
)

// TestMusicTimeText pins the player's clock: minutes are not padded, and from
// an hour up they stop counting past 60. The old video-player formatTime
// printed a 3723-second track as "62:03", which is what the player showed
// under a "01:02" position.
func TestMusicTimeText(t *testing.T) {
	cases := []struct {
		seconds float64
		want    string
	}{
		{0, "0:00"},
		{7, "0:07"},
		{62, "1:02"},
		{605, "10:05"},
		{3599, "59:59"},
		{3600, "1:00:00"},
		{3723.9, "1:02:03"},
		{7199, "1:59:59"},
		{36000, "10:00:00"},
		// A position that has not been reported yet, or a decoder that handed
		// over a broken number, reads 0:00 rather than a garbage clock.
		{-5, "0:00"},
		{math.NaN(), "0:00"},
		{math.Inf(1), "0:00"},
		{math.Inf(-1), "0:00"},
	}
	for _, c := range cases {
		if got := musicTimeText(c.seconds); got != c.want {
			t.Errorf("musicTimeText(%v) = %q, want %q", c.seconds, got, c.want)
		}
	}
}

// TestMusicTimeTextMatchesDurationUnderAnHour keeps the player's clock and the
// library rows' formatDuration saying the same thing below an hour: two
// renderings of one track's length on one screen would read as a bug.
func TestMusicTimeTextMatchesDurationUnderAnHour(t *testing.T) {
	for _, secs := range []float64{0, 1, 45, 60, 61, 125, 600, 3599} {
		want := formatDuration(secs)
		if got := musicTimeText(secs); got != want {
			t.Errorf("musicTimeText(%v) = %q, formatDuration says %q", secs, got, want)
		}
	}
}

// TestMusicTimeLeft covers the iPod layout's right-hand time: the time left,
// never below zero, and "--:--" while the length is unknown.
func TestMusicTimeLeft(t *testing.T) {
	cases := []struct {
		position, duration float64
		want               string
	}{
		{62, 3723, "-1:01:01"},
		{0, 212, "-3:32"},
		{200, 212, "-0:12"},
		{212, 212, "-0:00"},
		{215, 212, "-0:00"},
		{0, 0, "--:--"},
		{0, math.NaN(), "--:--"},
		{math.NaN(), 200, "--:--"},
	}
	for _, c := range cases {
		if got := musicTimeLeft(c.position, c.duration); got != c.want {
			t.Errorf("musicTimeLeft(%v, %v) = %q, want %q", c.position, c.duration, got, c.want)
		}
	}
}

// TestMusicClockTexts covers the pair a layout prints round its seek bar, and
// the radio case: a station has no timeline, so the left end says LIVE and the
// right end says nothing at all rather than "--:--".
func TestMusicClockTexts(t *testing.T) {
	elapsed, total := musicClockTexts(62, 3723, false)
	if elapsed != "1:02" || total != "1:02:03" {
		t.Errorf("track = %q / %q, want %q / %q", elapsed, total, "1:02", "1:02:03")
	}
	elapsed, total = musicClockTexts(5, 0, false)
	if elapsed != "0:05" || total != "--:--" {
		t.Errorf("unknown length = %q / %q, want %q / %q", elapsed, total, "0:05", "--:--")
	}
	elapsed, total = musicClockTexts(0, 0, true)
	if elapsed != "LIVE" || total != "" {
		t.Errorf("station = %q / %q, want LIVE and nothing", elapsed, total)
	}
}
