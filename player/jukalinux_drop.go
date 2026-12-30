package main

// jukalinux_drop.go — a file dropped on JukaHub's window while the desktop is
// up.
//
// JukaHub already takes a dragged-in file (dropfile.go): a song plays, a
// picture is shown, a chat on screen takes it as an attachment. With JukaLinux
// up, the desktop covers that JukaHub screen, so the drop looked ignored. The
// desktop takes it first now: a folder opens Files there, a text file opens the
// editor, and a song, video or picture opens in the JukaHub window, which comes
// forward to show it.

import (
	"os"
	"path/filepath"
	"strings"
)

// jlxDropFile takes a file dropped on the window while the desktop is up. It
// reports false when the desktop is not the thing on screen, so the caller can
// give the drop to JukaHub as before.
func jlxDropFile(config *Config, path string) bool {
	if !jlx.active || jlx.screen != jlxScreenDesktop {
		return false
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return true
	}
	info, err := os.Stat(path)
	if err != nil {
		jlxNotice("Could not open the dropped file.", true)
		return true
	}
	if info.IsDir() {
		jlxOpenFiles(config, path)
		PlayActivateSound()
		return true
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case imageExtensions[ext], isAudioFile(path), hasMediaExtension(path):
		// JukaHub shows it: its window comes forward first, so the frame
		// drawn next is the one showing the file.
		jlxOpenView(config, "")
		handleFileDrop(config, path)
	case jlxLooksLikeText(path):
		jlxOpenEditor(config, path)
	case ext == ".flatpak", ext == ".deb", !IsWindows() && (ext == ".exe" || ext == ".msi"):
		jlxPkgInstallLocal(config, path)
	default:
		// Nothing here opens this kind of file. Show it where it is, so the
		// drop still lands somewhere the user can see.
		jlxOpenFiles(config, filepath.Dir(path))
	}
	PlayActivateSound()
	return true
}
