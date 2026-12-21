package main

// browsercopyurl.go — copy the page URL.

import "strings"

func browserCopyPageURL(config *Config) bool {
	_, ok := findBrowserElement(config)
	if !ok {
		showToast("Browser is not available on this screen", ToastError())
		return false
	}
	u := textBrowserAddress(config)
	if strings.TrimSpace(u) == "" {
		showToast("No page loaded", ToastInfo())
		return false
	}
	if err := copyTextToClipboard(u, "browser"); err != nil {
		showToast("Copy failed", ToastError())
		return false
	}
	PlayActivateSound()
	showToast("URL copied", ToastSuccess())
	return true
}

func browserCopyURL(config *Config) bool {
	return browserCopyPageURL(config)
}

func browserCopyLink(config *Config) bool {
	return browserCopyPageURL(config)
}
