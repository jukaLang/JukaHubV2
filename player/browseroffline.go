package main

// browseroffline.go — saving a page for offline reading.
//
// A page saved for offline use is written as one self-contained HTML file:
// its text and its images (embedded as data URIs) live in the same file, so
// it opens in any browser without a network connection and without a folder
// of companion files to keep together.

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// browserSavePageOffline writes a self-contained offline copy of the page
// described by v to dir and returns its path.
func browserSavePageOffline(v interface{}, dir ...string) (string, error) {
	doc, targetDir := browserSaveResolve(v, dir...)
	if doc == nil {
		doc = &webDocument{Title: "Untitled"}
	}
	if strings.TrimSpace(targetDir) == "" {
		targetDir = chatSaveDir()
	}
	if strings.TrimSpace(targetDir) == "" {
		targetDir = os.TempDir()
	}
	offlineDir := filepath.Join(targetDir, "offline-pages")
	if err := os.MkdirAll(offlineDir, 0o755); err != nil {
		return "", fmt.Errorf("cannot open output folder: %w", err)
	}
	base := safeDownloadName(browserSaveTitle(doc))
	if base == "" {
		base = "page"
	}
	path := filepath.Join(offlineDir, base+".html")
	if _, err := os.Stat(path); err == nil {
		for i := 2; ; i++ {
			candidate := filepath.Join(offlineDir, fmt.Sprintf("%s (%d).html", base, i))
			if _, err := os.Stat(candidate); os.IsNotExist(err) {
				path = candidate
				break
			}
		}
	}
	content := browserOfflineHTML(doc)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func browserOfflineHTML(doc *webDocument) string {
	title := browserSaveTitle(doc)
	esc := func(s string) string {
		s = strings.ReplaceAll(s, "&", "&amp;")
		s = strings.ReplaceAll(s, "<", "&lt;")
		s = strings.ReplaceAll(s, ">", "&gt;")
		return s
	}
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString("<title>")
	b.WriteString(esc(title))
	b.WriteString("</title>\n<style>body{font-family:sans-serif;max-width:42em;margin:2em auto;padding:0 1em;line-height:1.5}img{max-width:100%}</style>\n")
	b.WriteString("</head>\n<body>\n<h1>")
	b.WriteString(esc(title))
	b.WriteString("</h1>\n")
	if u := strings.TrimSpace(doc.URL); u != "" {
		b.WriteString("<p><small>")
		b.WriteString(esc(u))
		b.WriteString("</small></p>\n")
	}
	// Embedded images first, as a small gallery, so the page keeps its pictures.
	if doc != nil && len(doc.Images) > 0 {
		for key, data := range doc.Images {
			if len(data) == 0 {
				continue
			}
			b.WriteString("<p><img src=\"data:image/*;base64,")
			b.WriteString(base64.StdEncoding.EncodeToString(data))
			b.WriteString("\" alt=\"")
			b.WriteString(esc(key))
			b.WriteString("\"></p>\n")
		}
	}
	for _, blk := range doc.Blocks {
		var sb strings.Builder
		for _, r := range blk.Runs {
			sb.WriteString(r.Text)
		}
		text := strings.TrimSpace(sb.String())
		if text == "" {
			continue
		}
		b.WriteString("<p>")
		b.WriteString(esc(text))
		b.WriteString("</p>\n")
	}
	b.WriteString("</body>\n</html>\n")
	return b.String()
}

// UI action
func browserSavePageOfflineAction(config *Config) bool {
	elem, ok := findBrowserElement(config)
	if !ok {
		showToast("Browser is not available on this screen", ToastError())
		return false
	}
	path, err := browserSavePageOffline(elem, "")
	if err != nil {
		showToast("Couldn't save offline: "+err.Error(), ToastError())
		return false
	}
	PlayActivateSound()
	showToast("Saved offline: "+filepath.Base(path), ToastSuccess())
	return true
}

// Aliases
func browserSaveOfflinePage(v interface{}, dir ...string) (string, error) {
	return browserSavePageOffline(v, dir...)
}

func browserSavePageForOffline(v interface{}, dir ...string) (string, error) {
	return browserSavePageOffline(v, dir...)
}

func browserOfflineSave(v interface{}, dir ...string) (string, error) {
	return browserSavePageOffline(v, dir...)
}
