package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestStartpageVerificationOffersUsableSearch(t *testing.T) {
	requested := "https://www.startpage.com/sp/search?query=cnn"
	landed, err := url.Parse(requested)
	if err != nil {
		t.Fatal(err)
	}
	// Startpage currently sends this challenge as HTTP 200, so recognizing the
	// body is what keeps the reader from presenting it as search results.
	challenge := []byte(`<html><head><script id="anubis_challenge" type="application/json">{}</script></head><body>Verifying your request...</body></html>`)
	f, ok := brwSearchWall(requested, landed, challenge)
	if !ok || f.Kind != brwFailWall || f.Title != "Startpage needs verification" {
		t.Fatalf("challenge = %+v, recognized %v", f, ok)
	}
	if f.URL != requested || brwSearchQueryOf(f.URL) != "cnn" {
		t.Fatalf("search words lost from challenge: %+v", f)
	}
	alt := brwWallAltEngine()
	if alt.ID != "duckduckgo" || brwEngineAddress(alt, brwSearchQueryOf(f.URL)) != "https://lite.duckduckgo.com/lite/?q=cnn" {
		t.Fatalf("verification alternate = %+v", alt)
	}
	if strings.Contains(f.Detail, "Google's results") {
		t.Fatalf("alternate claims to serve Google results: %q", f.Detail)
	}
}

func TestStartpageHomeChallengeAndOrdinaryPage(t *testing.T) {
	home := "https://www.startpage.com/"
	landed, _ := url.Parse(home)
	f, ok := brwSearchWall(home, landed, []byte(`<html><body>Verifying your request...</body></html>`))
	if !ok || brwSearchQueryOf(f.URL) != "" {
		t.Fatalf("home challenge = %+v, recognized %v", f, ok)
	}
	if got := brwEngineAddress(brwWallAltEngine(), brwSearchQueryOf(f.URL)); got != "https://lite.duckduckgo.com/lite/" {
		t.Fatalf("alternate home = %q", got)
	}
	if _, ok := brwSearchWall(home, landed, []byte(`<html><body>Startpage home</body></html>`)); ok {
		t.Fatal("ordinary Startpage page treated as a verification challenge")
	}
	other, _ := url.Parse("https://example.com/")
	if _, ok := brwSearchWall(other.String(), other, []byte(`<html>Verifying your request...</html>`)); ok {
		t.Fatal("an unrelated site treated as Startpage")
	}
}

// TestGoogleRobotCheckIsRecognizedInEveryShape covers the three answers Google
// actually sends instead of results: a 200 at /search whose only usable part is
// a meta refresh to the enable-JavaScript page, that page itself when the
// refresh is followed, and the /sorry CAPTCHA redirect. Each must become the
// reader's card — with the search words kept for the DuckDuckGo fallback — rather
// than a page that reads as empty results.
func TestGoogleRobotCheckIsRecognizedInEveryShape(t *testing.T) {
	requested := "https://www.google.com/search?q=cnn&hl=en"
	search, err := url.Parse(requested)
	if err != nil {
		t.Fatal(err)
	}
	refresh := []byte(`<!DOCTYPE html><html><head><title>Google Search</title>` +
		`<meta content="0;url=/httpservice/retry/enablejs?sei=8L0Pa5qeOYvV5NoP_JaUkAE" http-equiv="refresh">` +
		`</head><body><noscript><style>table,div,span,p{display:none}</style>` +
		`<div>Please click <a href="/httpservice/retry/enablejs?sei=abc">here</a> to continue.</div></noscript></body></html>`)
	f, ok := brwSearchWall(requested, search, refresh)
	if !ok || f.Kind != brwFailWall || f.Title != "Google needs a full web browser" {
		t.Fatalf("enablejs meta refresh = %+v, recognized %v", f, ok)
	}
	if brwSearchQueryOf(f.URL) != "cnn" {
		t.Fatalf("search words lost from the wall: %+v", f)
	}

	// The refresh's target, served on its own, is the same wall.
	enableJS, _ := url.Parse("https://www.google.com/httpservice/retry/enablejs?sei=abc")
	f, ok = brwSearchWall(requested, enableJS, []byte(`<title>Enable JavaScript to use search</title>`))
	if !ok || f.Title != "Google needs a full web browser" {
		t.Fatalf("enablejs page = %+v, recognized %v", f, ok)
	}

	// The CAPTCHA redirect a flagged address is sent to is its own card.
	sorry, _ := url.Parse("https://www.google.com/sorry/index?continue=https%3A%2F%2Fwww.google.com%2Fsearch%3Fq%3Dcnn&hl=en")
	f, ok = brwSearchWall(requested, sorry, []byte(`<html><body>unusual traffic</body></html>`))
	if !ok || f.Title != "Google wants to check for robots" {
		t.Fatalf("/sorry page = %+v, recognized %v", f, ok)
	}

	// A regional Google serves the same walls.
	uk, _ := url.Parse("https://www.google.co.uk/search/?q=cnn")
	if f, ok := brwSearchWall(uk.String(), uk, refresh); !ok || f.Title != "Google needs a full web browser" {
		t.Fatalf("google.co.uk wall = %+v, recognized %v", f, ok)
	}
}

// TestGoogleResultsPageIsNotAWall is the other half: when Google does answer
// with results, the reader must draw them instead of hiding them behind the
// robot-check card.
func TestGoogleResultsPageIsNotAWall(t *testing.T) {
	requested := "https://www.google.com/search?q=cnn&hl=en"
	search, _ := url.Parse(requested)
	results := []byte(`<!DOCTYPE html><html><head><title>cnn - Google Search</title></head><body>` +
		`<div id="search"><div id="rso"><div class="g"><a href="https://www.cnn.com/">CNN</a></div></div></div>` +
		`</body></html>`)
	if f, ok := brwSearchWall(requested, search, results); ok {
		t.Fatalf("a results page was replaced by a card: %+v", f)
	}
	// Nor does another site that merely mentions the enable-JavaScript address.
	other, _ := url.Parse("https://example.com/search?q=cnn")
	if f, ok := brwSearchWall(other.String(), other, refreshText()); ok {
		t.Fatalf("an unrelated page was treated as Google's wall: %+v", f)
	}
}

// refreshText is the enable-JavaScript refresh body without the Google host.
func refreshText() []byte {
	return []byte(`<html><head><meta content="0;url=/httpservice/retry/enablejs?sei=abc" http-equiv="refresh"></head></html>`)
}

func TestVerificationCardNamesHomeAndSearchActions(t *testing.T) {
	label := func(buttons []brwCardButton) string {
		for _, button := range buttons {
			if button.action == brwActWallSearch {
				return button.label
			}
		}
		return ""
	}
	if got := label(brwWallButtons(false)); got != "Open DuckDuckGo" {
		t.Fatalf("home action = %q", got)
	}
	if got := label(brwWallButtons(true)); got != "Search on DuckDuckGo" {
		t.Fatalf("search action = %q", got)
	}
}
