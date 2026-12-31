package main

// comicviewer.go — the in-app comic reader. It reuses the image viewer: the
// page index comes from comicpages.go, and a CBZ's pages are unpacked into a
// temporary folder so the image viewer can decode them like any picture.

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"

)

// comicViewerTempDir holds the folder the last CBZ was unpacked into, so it
// can be removed when the next comic opens.
var comicViewerTempDir string

// openComicViewer opens a comic (a CBZ/ZIP archive or a folder of images) in
// the image viewer, one page at a time. It reports nothing: failures are said
// as toasts, the same way a picture that cannot be opened is.
// openComicReader is an alias for openComicViewer, kept for callers and tests
// that name the reader after its format.
func openComicReader(config *Config, path string) { openComicViewer(config, path) }
func openComic(config *Config, path string) { openComicViewer(config, path) }

func openComicViewer(config *Config, path string) {
	path = filepath.Clean(path)
	resolved, err := resolveExplorerEntry(config, path)
	if err != nil {
		// A folder has no single file to resolve; try it directly.
		if info, statErr := os.Stat(path); statErr == nil && info.IsDir() {
			resolved = path
		} else {
			showToast("Cannot open comic: "+filesFriendlyError(err), ToastError())
			return
		}
	}
	pages, err := comicPages(resolved)
	if err != nil {
		showToast("Cannot read comic: "+err.Error(), ToastError())
		return
	}
	if len(pages) == 0 {
		showToast("This comic has no pages", ToastWarn())
		return
	}

	var files []string
	info, _ := os.Stat(resolved)
	if info != nil && info.IsDir() {
		for _, page := range pages {
			files = append(files, filepath.Join(resolved, page))
		}
	} else {
		// Unpack the archive's pages into a temporary folder so the image
		// viewer can decode them from disk, like any other picture.
		if comicViewerTempDir != "" {
			_ = os.RemoveAll(comicViewerTempDir)
			comicViewerTempDir = ""
		}
		dir, err := os.MkdirTemp("", "jukahub-comic-*")
		if err != nil {
			showToast("Cannot open comic: "+err.Error(), ToastError())
			return
		}
		comicViewerTempDir = dir

		zr, err := zip.OpenReader(resolved)
		if err != nil {
			showToast("Cannot read comic: "+err.Error(), ToastError())
			_ = os.RemoveAll(dir)
			comicViewerTempDir = ""
			return
		}
		byName := map[string]*zip.File{}
		for _, f := range zr.File {
			byName[f.Name] = f
		}
		for i, name := range pages {
			zf, ok := byName[name]
			if !ok {
				continue
			}
			rc, err := zf.Open()
			if err != nil {
				continue
			}
			outPath := filepath.Join(dir, fmt.Sprintf("%05d%s", i, filepath.Ext(name)))
			out, err := os.Create(outPath)
			if err != nil {
				_ = rc.Close()
				continue
			}
			_, _ = io.Copy(out, rc)
			_ = out.Close()
			_ = rc.Close()
			files = append(files, outPath)
		}
		_ = zr.Close()
	}

	if len(files) == 0 {
		showToast("This comic has no readable pages", ToastWarn())
		return
	}

	imageViewerFiles = files
	imageViewerIndex = 0
	imageViewerGroups = nil
	imgv.hideUI = false
	imageViewerShow(files[0])
	PlayActivateSound()
}