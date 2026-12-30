package main

// record_clip.go — Hold-to-record video clip (ROADMAP_LOG.md).
//
// Holding L + R for 500 ms starts a screen recording of the current screen to
// a timestamped file on the SD card; holding the same combination again stops
// it. A short L + R press still performs the existing button pair action.

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// recordClipHoldThreshold is how long L + R must be held to toggle recording.
const recordClipHoldThreshold = 500 * time.Millisecond

// recordClipState tracks the hold and recording toggle.
type recordClipState struct {
	pressedAt time.Time
	holding   bool
	recording bool
}

var recordClip = recordClipState{}

// recordClipPress records that L + R went down.
func recordClipPress(now time.Time) {
	recordClip.pressedAt = now
	recordClip.holding = true
}

// recordClipRelease reports whether the hold was long enough to toggle
// recording. It returns true when a recording toggle should happen.
func recordClipRelease(now time.Time) bool {
	if !recordClip.holding {
		return false
	}
	held := now.Sub(recordClip.pressedAt)
	recordClip.holding = false
	if held < recordClipHoldThreshold {
		return false
	}
	recordClip.recording = !recordClip.recording
	return true
}

// recordClipActive reports whether a clip is being recorded.
func recordClipActive() bool {
	return recordClip.recording
}

// recordClipFileName is the timestamped file name for a clip.
func recordClipFileName(title string, at time.Time) string {
	name := strings.TrimSpace(title)
	if name == "" {
		name = "Clip"
	}
	return fmt.Sprintf("%s - %s.mp4", name, at.Format("2006-01-02 15.04.05"))
}

// recordClipPath is the full path for a new clip on the SD card.
func recordClipPath(title string, at time.Time) string {
	root := strings.TrimSpace(recordingsSDRoot())
	if root == "" {
		root = exeDir()
	}
	dir := filepath.Join(root, "Recordings")
	return filepath.Join(dir, recordClipFileName(title, at))
}