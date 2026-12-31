package main

// readerextras.go — hands-free reading and read-aloud for the document reader.

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	readerAutoScrollOn     bool
	readerAutoScrollPaused bool
	readerAutoScrollSpeed  = 2 // 1..5, multiplied into the per-tick step
	readerAutoScrollMu     sync.Mutex
	readerAutoScrollStop   = make(chan struct{}, 1)
)

// readerAutoScrollStep returns the pixels (or page-scroll units) moved per tick.
func readerAutoScrollStep(base float64) float64 {
	readerAutoScrollMu.Lock()
	s := readerAutoScrollSpeed
	readerAutoScrollMu.Unlock()
	if s < 1 {
		s = 1
	}
	if s > 5 {
		s = 5
	}
	return base * float64(s)
}

// pdfToggleAutoScroll flips hands-free scrolling for the open document.
func pdfToggleAutoScroll(config *Config) bool {
	readerAutoScrollMu.Lock()
	defer readerAutoScrollMu.Unlock()
	if readerAutoScrollOn {
		readerAutoScrollOn = false
		readerAutoScrollPaused = false
		select {
		case readerAutoScrollStop <- struct{}{}:
		default:
		}
		showToast("Auto-scroll off", ToastInfo())
		PlayBackSound()
		return true
	}
	if pdf.doc.Error != "" || !pdf.doc.Loaded {
		showToast("No document open", ToastError())
		return false
	}
	readerAutoScrollOn = true
	go pdfAutoScrollLoop(config)
	showToast("Auto-scroll on", ToastInfo())
	PlayActivateSound()
	return true
}

func pdfAutoScrollLoop(config *Config) {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-readerAutoScrollStop:
			return
		case <-ticker.C:
			readerAutoScrollMu.Lock()
			on := readerAutoScrollOn
			paused := readerAutoScrollPaused
			readerAutoScrollMu.Unlock()
			if !on {
				return
			}
			if paused {
				continue
			}
			if pdfvIsPagedPDF() && !pdfvView.textMode {
				pdfvScroll(readerAutoScrollStep(60))
			} else {
				if pdf.scrollY >= pdfvTextMaxScroll-0.5 {
					if !pdfNextPage() {
						readerAutoScrollMu.Lock()
						readerAutoScrollOn = false
						readerAutoScrollMu.Unlock()
						showToast("Reached the end", ToastInfo())
						return
					}
					pdf.scrollY = 0
					pdfvView.scrollY = 0
				} else {
					pdfScrollBy(readerAutoScrollStep(40))
					if pdf.scrollY > pdfvTextMaxScroll {
						pdf.scrollY = pdfvTextMaxScroll
					}
				}
			}
		}
	}
}

// pdfPauseAutoScroll toggles pause while autoscroll is on.
func pdfPauseAutoScroll() {
	readerAutoScrollMu.Lock()
	defer readerAutoScrollMu.Unlock()
	if !readerAutoScrollOn {
		return
	}
	readerAutoScrollPaused = !readerAutoScrollPaused
	if readerAutoScrollPaused {
		showToast("Auto-scroll paused", ToastInfo())
	} else {
		showToast("Auto-scroll resumed", ToastInfo())
	}
}

// pdfAutoScrollSpeedStep changes speed by delta (clamped 1..5).
func pdfAutoScrollSpeedStep(delta int) {
	readerAutoScrollMu.Lock()
	readerAutoScrollSpeed += delta
	if readerAutoScrollSpeed < 1 {
		readerAutoScrollSpeed = 1
	}
	if readerAutoScrollSpeed > 5 {
		readerAutoScrollSpeed = 5
	}
	s := readerAutoScrollSpeed
	readerAutoScrollMu.Unlock()
	showToast(fmt.Sprintf("Auto-scroll speed %d", s), ToastInfo())
}

// pdfStopAutoScroll turns hands-free scrolling off.
func pdfStopAutoScroll() {
	readerAutoScrollMu.Lock()
	defer readerAutoScrollMu.Unlock()
	if !readerAutoScrollOn {
		return
	}
	readerAutoScrollOn = false
	select {
	case readerAutoScrollStop <- struct{}{}:
	default:
	}
}

// readerTTSVoiceKey and readerTTSLanguageKey store the reader's own read-aloud
// choices, separate from Juka's general voice.
const (
	readerTTSVoiceKey    = "readerTTSVoice"
	readerTTSLanguageKey = "readerTTSLanguage"
)

// readerTTSVoiceOf is the voice read-aloud uses: the reader's choice, or
// Juka's general voice when none is set.
func readerTTSVoiceOf(c *Config) string {
	if c != nil {
		v := strings.ToLower(strings.TrimSpace(customStringValue(c.Variables.Custom, readerTTSVoiceKey)))
		if v != "" {
			// Validate against the voice list.
			for _, g := range ttsGroqVoices {
				if v == g {
					return v
				}
			}
			if v == ttsVoiceDevice {
				return v
			}
		}
	}
	return ttsVoiceOf(c)
}

// readerTTSLanguageOf is the language read-aloud is set to.
func readerTTSLanguageOf(c *Config) string {
	if c != nil {
		v := strings.TrimSpace(customStringValue(c.Variables.Custom, readerTTSLanguageKey))
		if v != "" {
			return v
		}
	}
	return uiLanguageCode()
}

// readerCycleTTSVoice moves the read-aloud voice by delta stops.
func readerCycleTTSVoice(delta int, config *Config) {
	opts := ttsVoiceOptions(config)
	if len(opts) == 0 {
		return
	}
	cur := readerTTSVoiceOf(config)
	idx := 0
	for i, o := range opts {
		if o.Value == cur {
			idx = i
		}
	}
	idx = (idx + delta + len(opts)) % len(opts)
	val := opts[idx].Value
	ttsStore(config, readerTTSVoiceKey, val)
	showToast("Read-aloud voice: " + ttsVoiceLabel(val), ToastInfo())
}

// readerTTSLanguageLabel is the read-aloud language's display name.
func readerTTSLanguageLabel() string {
	code := readerTTSLanguageOf(appConfig)
	for _, l := range uiLanguages {
		if l.Code == code {
			return l.English
		}
	}
	return code
}

// readerCycleTTSLanguage moves the read-aloud language by delta stops.
func readerCycleTTSLanguage(delta int) {
	langs := uiLanguages
	if len(langs) == 0 {
		return
	}
	cur := readerTTSLanguageOf(appConfig)
	idx := 0
	for i, l := range langs {
		if l.Code == cur {
			idx = i
		}
	}
	idx = (idx + delta + len(langs)) % len(langs)
	val := langs[idx].Code
	ttsStore(appConfig, readerTTSLanguageKey, val)
	showToast("Read-aloud language: " + langs[idx].English, ToastInfo())
}

// pdfReadAloud reads the current page's text aloud using the device TTS.
func pdfReadAloud(config *Config) bool {
	if pdf.doc.Error != "" || !pdf.doc.Loaded {
		showToast("No document open", ToastError())
		return false
	}
	text := ""
	if pdf.doc.Format == "PDF" {
		pdfvRequest(pdf.page - 1)
		if content := pdfvPageContentFor(pdf.page - 1); content != nil {
			text = content.text
		}
	} else if page, ok := pdfCurrentPage(); ok {
		text = page.Text
	}
	if strings.TrimSpace(text) == "" {
		showToast("No text to read", ToastInfo())
		return false
	}
	if len(text) > 4000 {
		text = text[:4000] + "…"
	}
	ttsSpeakFrom(ttsFromReader, ttsKindVoice, text)
	PlayActivateSound()
	showToast("Reading page aloud", ToastSuccess())
	return true
}
