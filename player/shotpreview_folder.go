package main

// shotpreview_folder.go — opening the saved screenshot's folder in Files
// (ROADMAP_LOG.md).
//
// The "Screenshot saved" card's Open folder button leaves the card and opens
// the folder holding the picture in Files, with the cursor on the shot, so it
// can be moved, renamed or shared without leaving JukaHub. When the file has
// already been moved or deleted, Files opens on its folder instead.

import (
	"os"
	"path/filepath"
	"strings"
)

// shotOpenScreenshotFolder opens the folder holding the screenshot at path in
// Files. Main thread, from the card's click handler (shotpreview.go). It
// reports whether a folder was opened.
func shotOpenScreenshotFolder(config *Config, path string) bool {
	path = strings.TrimSpace(path)
	if path == "" {
		return false
	}
	dir := filepath.Dir(path)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		ShowToast("The screenshot folder is not available", ToastKindWarning)
		return false
	}
	if _, err := os.Stat(path); err == nil {
		// A file is shown in its folder with the cursor on it.
		toolsShowInFiles(config, path, false)
	} else {
		toolsShowInFiles(config, dir, true)
	}
	return true
}
