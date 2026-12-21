package main

// browsercopy.go — copying the page's text to the clipboard.

import (
	"strings"
)

// browserPageText returns the current page's readable text.
func browserPageText(elem Element) string {
	return browserReaderModeText(elem)
}

// browserCopyPageText copies the page on screen to the clipboard.
func browserCopyPageText(config *Config) bool {
	elem, ok := findBrowserElement(config)
	if !ok {
		showToast("Browser is not available on this screen", ToastError())
		return false
	}
	text := browserPageText(elem)
	if strings.TrimSpace(text) == "" {
		showToast("No text to copy", ToastInfo())
		return false
	}
	if err := copyTextToClipboard(text, "Browser"); err != nil {
		showToast("Could not copy: "+err.Error(), ToastError())
		return false
	}
	PlayActivateSound()
	showToast("Page text copied", ToastSuccess())
	return true
}

// Aliases
func browserCopyPage(config *Config) bool {
	return browserCopyPageText(config)
}

func browserCopyText(config *Config) bool {
	return browserCopyPageText(config)
}

func browserCopyPageToClipboard(config *Config) bool {
	return browserCopyPageText(config)
}

func browserPageTextFor(elem Element) string {
	return browserPageText(elem)
}

func browserExtractPageText(elem Element) string {
	return browserPageText(elem)
}
