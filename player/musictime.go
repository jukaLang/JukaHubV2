package main

// musictime.go — how the music player prints a time.
//
// The player borrowed the video player's formatTime, which zero-padded the
// minutes and let them run past 60: a 62-minute track ended at "62:03" under a
// "01:02" position, and an audiobook's chapters never said how many hours in
// they were. On a radio station, which has no position to count and no end to
// reach, it printed "0:07 / --:--" — a clock ticking towards nothing.
//
// musicTimeText is the player's own clock: "0:07", "4:05", and from an hour up
// "1:02:03" (the iPod's and every music player's convention, and what
// formatDuration already does for the library rows). musicClockTexts is the
// pair a layout prints either side of its seek bar, and says LIVE instead of a
// count on a station. The video player keeps its own formatTime: a film's
// runtime is a different convention from a track's, and changing it would
// reflow the video chrome.

import (
	"fmt"
	"math"
)

// musicTimeText renders seconds as "m:ss", or "h:mm:ss" from an hour up.
//
// A position that is negative, NaN or infinite — a decoder that has not
// reported yet, an ffprobe that failed — reads "0:00" instead of a number
// built from an out-of-range float conversion. Seconds are truncated, not
// rounded, so the clock never runs ahead of the sound.
func musicTimeText(seconds float64) string {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		seconds = 0
	}
	total := int64(seconds)
	hours, mins, secs := total/3600, total/60%60, total%60
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, mins, secs)
	}
	return fmt.Sprintf("%d:%02d", mins, secs)
}

// musicTimeLeft is the time left, the way the iPod layout prints it: "-4:05",
// and "--:--" while the length is still unknown.
func musicTimeLeft(position, duration float64) string {
	if !(duration > 0) || math.IsNaN(position) {
		return "--:--"
	}
	if left := duration - position; left > 0 {
		return "-" + musicTimeText(left)
	}
	return "-" + musicTimeText(0)
}

// musicClockTexts is what a layout prints either side of its seek bar: the
// elapsed time and the total, or "LIVE" and nothing on the right for a radio
// station, where there is neither a position to count nor an end to reach.
// total is "" when the right-hand side should stay empty.
func musicClockTexts(position, duration float64, live bool) (elapsed, total string) {
	if live {
		return "LIVE", ""
	}
	if duration > 0 {
		return musicTimeText(position), musicTimeText(duration)
	}
	return musicTimeText(position), "--:--"
}
