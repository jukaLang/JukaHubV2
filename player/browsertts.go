package main

// browsertts.go — reading the page aloud.

import (
	"strings"
)

// browserReadAloud reads the current page's text aloud using the device TTS.
func browserReadAloud(config *Config) bool {
	elem, ok := findBrowserElement(config)
	if !ok {
		showToast("Browser is not available on this screen", ToastError())
		return false
	}
	text := browserPageText(elem)
	if strings.TrimSpace(text) == "" {
		showToast("No text to read", ToastInfo())
		return false
	}
	// Cap the spoken text to keep a very long page from queuing minutes of
	// audio that the reader cannot stop without hunting for a control.
	if len(text) > 4000 {
		text = text[:4000] + "…"
	}
	ttsSpeakFrom(ttsFromOther, ttsKindVoice, text)
	PlayActivateSound()
	showToast("Reading page aloud", ToastSuccess())
	return true
}
