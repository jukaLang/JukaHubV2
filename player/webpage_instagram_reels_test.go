package main

import (
	"strings"
	"testing"
)

// Focused checks for the Instagram Reels card layout.
func TestWebInstagramReelsCardLayout(t *testing.T) {
	css := webReaderCleanCSS("https://www.instagram.com/reels/")
	// Video fills the card.
	if !strings.Contains(css, "div.xilefcg video{width:100% !important;height:420px !important;object-fit:cover !important}") {
		t.Errorf("reels video does not fill the 420px card: %s", css)
	}
	if !strings.Contains(css, "div[style*=\"transform-origin: top\"] video{width:100% !important;height:420px !important;object-fit:cover !important}") {
		t.Errorf("generic Reels card video does not fill the 420px card: %s", css)
	}
	// The card container is transparent so no dark strip paints behind the video.
	cardRule := "div.xilefcg div[style*=\"transform-origin: top\"]{"
	if idx := strings.Index(css, cardRule); idx >= 0 {
		end := strings.Index(css[idx:], "}")
		if end >= 0 {
			rule := css[idx : idx+end+1]
			if strings.Contains(rule, "background-color:#000") || strings.Contains(rule, "background:#000") {
				t.Errorf("reels card still paints a dark strip: %s", rule)
			}
			if !strings.Contains(rule, "background:transparent !important") && !strings.Contains(rule, "background-color:transparent !important") {
				t.Errorf("reels card is not made transparent: %s", rule)
			}
		}
	} else {
		t.Errorf("reels card container rule missing")
	}
	// Usernames are not clipped: the span stays inline and untruncated.
	usernameRule := "div[style*=\"--x-maxHeight\"] a span{"
	if idx := strings.Index(css, usernameRule); idx >= 0 {
		end := strings.Index(css[idx:], "}")
		if end >= 0 {
			rule := css[idx : idx+end+1]
			for _, want := range []string{"display:inline !important", "white-space:nowrap !important", "overflow:visible !important", "text-overflow:clip !important"} {
				if !strings.Contains(rule, want) {
					t.Errorf("reels username span missing %q: %s", want, rule)
				}
			}
		}
	} else {
		t.Errorf("reels username span rule missing")
	}
}
