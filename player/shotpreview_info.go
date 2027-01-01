package main

// shotpreview_info.go — the saved screenshot's file info (ROADMAP_LOG.md).
//
// Once the screenshot is on disk the "Screenshot saved" card reads its size
// and modification time back from the file and shows them on one line under
// the path, so the card says when the shot was taken and how big it is. The
// stat runs once per saved path on the main thread (shotpreview.go caches the
// fitted label with the path line), not every frame.

import (
	"os"
	"time"
)

// shotFileInfo reads the saved screenshot's size and modification time from
// the file. ok is false when the file cannot be stat'ed or is not a regular
// file; the card then shows no info line rather than a guessed one.
func shotFileInfo(path string) (size int64, mod time.Time, ok bool) {
	if path == "" {
		return 0, time.Time{}, false
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return 0, time.Time{}, false
	}
	return st.Size(), st.ModTime(), true
}

// shotFileInfoLabel is the line under the path: the file's size, then when it
// was taken in the user's date order and clock format ("1.2 MB · 1 Jan 2027,
// 16:29"). A missing modification time leaves just the size.
func shotFileInfoLabel(config *Config, size int64, mod time.Time) string {
	if mod.IsZero() {
		return formatSize(size)
	}
	return formatSize(size) + " · " + formatDateTime(config, mod.Local())
}
