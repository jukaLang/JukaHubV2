package main

// browsersave.go — saving the browser's current page to a text or HTML file.
//
// Not every page needs printing: sometimes the reader only wants the words on
// the screen in a file that can be opened in Notes or sent in a chat. This
// file writes the page's extracted text (and a small HTML wrapper around it)
// to Downloads, the same way print-to-PDF writes a PDF.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// browserSavePageAsText writes the page described by v to a .txt file in dir and
// returns its path. v may be a *Config, an Element, a *webDocument or a string
// naming a document variable. dir may be omitted.
func browserSavePageAsText(v interface{}, dir ...string) (string, error) {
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
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", fmt.Errorf("cannot open output folder: %w", err)
	}
	base := safeDownloadName(browserSaveTitle(doc))
	if base == "" {
		base = "page"
	}
	path := filepath.Join(targetDir, base+".txt")
	if _, err := os.Stat(path); err == nil {
		for i := 2; ; i++ {
			candidate := filepath.Join(targetDir, fmt.Sprintf("%s (%d).txt", base, i))
			if _, err := os.Stat(candidate); os.IsNotExist(err) {
				path = candidate
				break
			}
		}
	}
	content := browserSaveTextContent(doc)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// browserSavePageAsHTML writes the page described by v to an .html file.
func browserSavePageAsHTML(v interface{}, dir ...string) (string, error) {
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
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", fmt.Errorf("cannot open output folder: %w", err)
	}
	base := safeDownloadName(browserSaveTitle(doc))
	if base == "" {
		base = "page"
	}
	path := filepath.Join(targetDir, base+".html")
	if _, err := os.Stat(path); err == nil {
		for i := 2; ; i++ {
			candidate := filepath.Join(targetDir, fmt.Sprintf("%s (%d).html", base, i))
			if _, err := os.Stat(candidate); os.IsNotExist(err) {
				path = candidate
				break
			}
		}
	}
	content := browserSaveHTMLContent(doc)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func browserSaveResolve(v interface{}, dir ...string) (*webDocument, string) {
	var doc *webDocument
	switch t := v.(type) {
	case *Config:
		if elem, ok := findBrowserElement(t); ok {
			doc = browserDocumentFor(elem.Variable)
		}
	case Element:
		doc = browserDocumentFor(t.Variable)
	case *webDocument:
		doc = t
	case string:
		if d := browserDocumentFor(t); d != nil {
			doc = d
		} else {
			doc = &webDocument{Title: strings.TrimSpace(t)}
		}
	}
	targetDir := ""
	if len(dir) > 0 {
		targetDir = strings.TrimSpace(dir[0])
	}
	return doc, targetDir
}

func browserSaveTitle(doc *webDocument) string {
	if doc == nil {
		return ""
	}
	if t := strings.TrimSpace(doc.Title); t != "" {
		return t
	}
	if u := strings.TrimSpace(doc.URL); u != "" {
		return u
	}
	return "page"
}

func browserSaveTextContent(doc *webDocument) string {
	var b strings.Builder
	if doc == nil {
		return ""
	}
	if t := strings.TrimSpace(doc.Title); t != "" {
		b.WriteString(t)
		b.WriteString("\n")
		if u := strings.TrimSpace(doc.URL); u != "" {
			b.WriteString(u)
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	for _, line := range browserPDFLines(doc) {
		// browserPDFLines already includes title/url; skip duplicates by
		// writing only body lines here is complex; instead rebuild from blocks.
		_ = line
	}
	// Rebuild body text from blocks to avoid duplicating the header.
	var body strings.Builder
	if doc != nil {
		for _, blk := range doc.Blocks {
			var sb strings.Builder
			for _, r := range blk.Runs {
				sb.WriteString(r.Text)
			}
			text := strings.TrimSpace(sb.String())
			if text == "" {
				if body.Len() > 0 && !strings.HasSuffix(body.String(), "\n\n") {
					body.WriteString("\n\n")
				}
				continue
			}
			body.WriteString(text)
			body.WriteString("\n\n")
		}
	}
	b.WriteString(strings.TrimSpace(body.String()))
	b.WriteString("\n")
	return b.String()
}

func browserSaveHTMLContent(doc *webDocument) string {
	title := browserSaveTitle(doc)
	text := browserSaveTextContent(doc)
	// Escape for HTML.
	esc := func(s string) string {
		s = strings.ReplaceAll(s, "&", "&amp;")
		s = strings.ReplaceAll(s, "<", "&lt;")
		s = strings.ReplaceAll(s, ">", "&gt;")
		return s
	}
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n<title>")
	b.WriteString(esc(title))
	b.WriteString("</title>\n</head>\n<body>\n")
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			b.WriteString("<br>\n")
		} else {
			b.WriteString("<p>")
			b.WriteString(esc(line))
			b.WriteString("</p>\n")
		}
	}
	b.WriteString("</body>\n</html>\n")
	return b.String()
}

// UI actions
func browserSavePageAsTextAction(config *Config) bool {
	elem, ok := findBrowserElement(config)
	if !ok {
		showToast("Browser is not available on this screen", ToastError())
		return false
	}
	path, err := browserSavePageAsText(elem, "")
	if err != nil {
		showToast("Couldn't save page: "+err.Error(), ToastError())
		return false
	}
	PlayActivateSound()
	showToast("Saved "+filepath.Base(path), ToastSuccess())
	return true
}

func browserSavePageAsHTMLAction(config *Config) bool {
	elem, ok := findBrowserElement(config)
	if !ok {
		showToast("Browser is not available on this screen", ToastError())
		return false
	}
	path, err := browserSavePageAsHTML(elem, "")
	if err != nil {
		showToast("Couldn't save page: "+err.Error(), ToastError())
		return false
	}
	PlayActivateSound()
	showToast("Saved "+filepath.Base(path), ToastSuccess())
	return true
}

// Aliases
func browserSavePageAsTextFile(v interface{}, dir ...string) (string, error) {
	return browserSavePageAsText(v, dir...)
}
func browserExportPageAsText(v interface{}, dir ...string) (string, error) {
	return browserSavePageAsText(v, dir...)
}
func browserSavePageText(v interface{}, dir ...string) (string, error) {
	return browserSavePageAsText(v, dir...)
}
func browserSavePageAsHTMLFile(v interface{}, dir ...string) (string, error) {
	return browserSavePageAsHTML(v, dir...)
}
func browserExportPageAsHTML(v interface{}, dir ...string) (string, error) {
	return browserSavePageAsHTML(v, dir...)
}
func browserSavePageHTML(v interface{}, dir ...string) (string, error) {
	return browserSavePageAsHTML(v, dir...)
}
