package main

// combo_screenshot.go — Button combo quick screenshot (ROADMAP_LOG.md).
//
// Press Select + L to capture a screenshot instantly.

import (
	"fmt"
	"time"
)

// comboScreenshotTrigger reports whether the combo is pressed.
func comboScreenshotTrigger(selectPressed, lPressed bool) bool {
	return selectPressed && lPressed
}

// comboScreenshotFileName is the timestamped file name.
func comboScreenshotFileName(at time.Time) string {
	return fmt.Sprintf("Screenshot - %s.png", at.Format("2006-01-02 15.04.05"))
}

// comboScreenshotDebounce reports if enough time passed since last.
func comboScreenshotDebounce(last, now time.Time) bool {
	if last.IsZero() {
		return true
	}
	return now.Sub(last) >= 500*time.Millisecond
}