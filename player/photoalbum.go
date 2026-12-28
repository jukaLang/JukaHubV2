package main

// photoalbum.go — a small photo album viewer. It collects every image in a
// folder (or the folder of a picture that was handed to it) and opens them in
// the existing image viewer, so a folder of photos can be browsed like an album.

import (
	"os"
	"path/filepath"
	"sort"
)

// openPhotoAlbum opens the pictures in path's folder as an album.
func openPhotoAlbum(config *Config, path string) {
	path = filepath.Clean(path)
	resolved, err := resolveExplorerEntry(config, path)
	if err != nil {
		if _, statErr := os.Stat(path); statErr == nil {
			resolved = path
		} else {
			showToast("Cannot open photo album: "+filesFriendlyError(err), ToastError())
			return
		}
	}
	info, _ := os.Stat(resolved)
	dir := resolved
	if info != nil && !info.IsDir() {
		dir = filepath.Dir(resolved)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		showToast("Cannot open photo album: "+err.Error(), ToastError())
		return
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if isViewableImagePath(e.Name()) {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	if len(files) == 0 {
		showToast("This folder has no pictures", ToastWarn())
		return
	}
	sort.Strings(files)
	idx := 0
	if info != nil && !info.IsDir() {
		for i, f := range files {
			if filepath.Clean(f) == filepath.Clean(resolved) {
				idx = i
				break
			}
		}
	}
	imageViewerFiles = files
	imageViewerIndex = idx
	imageViewerGroups = nil
	imgv.hideUI = false
	imageViewerShow(files[idx])
	PlayActivateSound()
}

// Aliases for callers and tests that name the viewer after its format.
func openPhotoAlbumViewer(config *Config, path string) { openPhotoAlbum(config, path) }
func openPhotoAlbums(config *Config, path string)      { openPhotoAlbum(config, path) }
func openPhotos(config *Config, path string)           { openPhotoAlbum(config, path) }
// filesDirHasViewableImages reports whether path is a directory containing at
// least one image the viewer can show. The file browser uses it to open such a
// folder as an album instead of entering it.
func filesDirHasViewableImages(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && isViewableImagePath(e.Name()) {
			return true
		}
	}
	return false
}
