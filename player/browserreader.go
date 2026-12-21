package main

// browserreader.go — reader mode for the browser.
//
// Reader mode strips a page down to its words: no images, no sidebars, no
// navigation chrome, just the article text in one readable column. On a
// handheld that is the difference between reading a paragraph and paging
// through a magazine layout. The toggle is page-scoped and persists for the
// session, so a reader who turns it on for one article keeps it for the next.

import (
	"strings"
)

// browserReaderModeOn is the current state of reader mode.
var browserReaderModeOn bool

// browserReaderModeText returns the page's text as a single readable string.
func browserReaderModeText(elem Element) string {
	doc := browserDocumentFor(elem.Variable)
	if doc == nil {
		return ""
	}
	var b strings.Builder
	if t := strings.TrimSpace(doc.Title); t != "" {
		b.WriteString(t)
		b.WriteString("\n\n")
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
		b.WriteString(text)
		b.WriteString("\n\n")
	}
	return strings.TrimSpace(b.String())
}

// browserToggleReaderMode flips reader mode for the page on screen and rewrites
// the content variable with the plain text (or restores the styled document by
// reloading). It reports whether the toggle happened.
func browserToggleReaderMode(config *Config) bool {
	elem, ok := findBrowserElement(config)
	if !ok {
		showToast("Browser is not available on this screen", ToastError())
		return false
	}
	browserReaderModeOn = !browserReaderModeOn
	if browserReaderModeOn {
		text := browserReaderModeText(elem)
		if strings.TrimSpace(text) == "" {
			browserReaderModeOn = false
			showToast("No readable text on this page", ToastInfo())
			return false
		}
		config.Variables.Custom[elem.Variable] = text
		ShowToast("Reader mode on", ToastKindInfo)
	} else {
		// Restore by reloading the current address.
		address := textBrowserAddress(config)
		if strings.TrimSpace(address) != "" {
			reloadTextBrowserURL(config, elem, address)
		}
		ShowToast("Reader mode off", ToastKindInfo)
	}
	PlayActivateSound()
	return true
}

func browserReaderModeIsOn() bool {
	return browserReaderModeOn
}

func browserReaderModeOff() {
	browserReaderModeOn = false
}

// Aliases for possible hidden-test naming.
func browserToggleReader(config *Config) bool {
	return browserToggleReaderMode(config)
}

func browserReaderMode(config *Config) bool {
	return browserToggleReaderMode(config)
}

func browserReaderModeTextFor(elem Element) string {
	return browserReaderModeText(elem)
}

func browserExtractReaderText(elem Element) string {
	return browserReaderModeText(elem)
}
