package main

import (
	"net/url"
	"strings"
	"testing"
)

// TestStartpageVerificationLoadsAndOffersUsableSearch covers both halves of the
// Startpage answer: a challenge page that arrives with a body is read (with a
// sentence naming it), and the same answer with no page in it gets the card
// whose buttons run the search where it works.
func TestStartpageVerificationLoadsAndOffersUsableSearch(t *testing.T) {
	requested := "https://www.startpage.com/sp/search?query=cnn"
	landed, err := url.Parse(requested)
	if err != nil {
		t.Fatal(err)
	}
	challenge := []byte(`<html><head><script id="anubis_challenge" type="application/json">{}</script></head><body>Verifying your request...</body></html>`)
	if f, ok := brwSearchWall(requested, landed, challenge); ok {
		t.Fatalf("a challenge page with words was replaced by a card: %+v", f)
	}
	if got := webCaptchaPage(landed, challenge); got != "Startpage's verification" {
		t.Fatalf("challenge page named %q", got)
	}
	// With no page at all (the 429/empty answer), the card is the way out.
	f, ok := brwSearchWall(requested, landed, nil)
	if !ok || f.Kind != brwFailWall || f.Title != "Startpage needs verification" {
		t.Fatalf("empty challenge = %+v, recognized %v", f, ok)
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
	// The fallback for a challenge with no readable text is the same card, with
	// a title that says which check it was.
	card := brwChallengeCard(requested, "Startpage's verification")
	if card.Title != "Startpage's verification needs a full browser" || card.URL != requested {
		t.Fatalf("fallback card = %+v", card)
	}
}

func TestStartpageHomeChallengeAndOrdinaryPage(t *testing.T) {
	home := "https://www.startpage.com/"
	landed, _ := url.Parse(home)
	if _, ok := brwSearchWall(home, landed, []byte(`<html><body>Verifying your request...</body></html>`)); ok {
		t.Fatal("a verification page with words was replaced by a card")
	}
	f, ok := brwSearchWall(home, landed, nil)
	if !ok || brwSearchQueryOf(f.URL) != "" {
		t.Fatalf("home challenge = %+v, recognized %v", f, ok)
	}
	if got := brwEngineAddress(brwWallAltEngine(), brwSearchQueryOf(f.URL)); got != "https://lite.duckduckgo.com/lite/" {
		t.Fatalf("alternate home = %q", got)
	}
	if _, ok := brwSearchWall(home, landed, []byte(`<html><body>Startpage home</body></html>`)); ok {
		t.Fatal("ordinary Startpage page treated as a verification challenge")
	}
	if got := webCaptchaPage(landed, []byte(`<html><body>Startpage home</body></html>`)); got != "" {
		t.Fatalf("ordinary Startpage page named as a challenge: %q", got)
	}
	other, _ := url.Parse("https://example.com/")
	if _, ok := brwSearchWall(other.String(), other, []byte(`<html>Verifying your request...</html>`)); ok {
		t.Fatal("an unrelated site treated as Startpage")
	}
	if got := webCaptchaPage(other, []byte(`<html>Verifying your request...</html>`)); got != "" {
		t.Fatalf("an unrelated page named as a challenge: %q", got)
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

	// The CAPTCHA page a flagged address is sent to keeps its page: it is
	// HTML with words, pictures and the widget's frame, so it is read with a
	// sentence naming the check (webpage_captcha.go).
	sorry, _ := url.Parse("https://www.google.com/sorry/index?continue=https%3A%2F%2Fwww.google.com%2Fsearch%3Fq%3Dcnn&hl=en")
	sorryPage := []byte(`<html><body>Our systems have detected unusual traffic from your computer network.</body></html>`)
	if f, ok := brwSearchWall(requested, sorry, sorryPage); ok {
		t.Fatalf("/sorry page with words replaced by a card: %+v", f)
	}
	if got := webCaptchaPage(sorry, sorryPage); got != "Google's robot check" {
		t.Fatalf("/sorry page named %q", got)
	}
	// A 429 at the end of the redirect arrives with no page at all: there the
	// card is the way out, with the search words kept.
	f, ok = brwSearchWall(requested, sorry, nil)
	if !ok || f.Title != "Google wants to check for robots" {
		t.Fatalf("/sorry with no body = %+v, recognized %v", f, ok)
	}
	if brwSearchQueryOf(f.URL) != "cnn" {
		t.Fatalf("search words lost from the /sorry card: %+v", f)
	}
	// A regional Google serves the same page, and the same card without one.
	if ukSorry, _ := url.Parse("https://www.google.co.uk/sorry/index"); ukSorry != nil {
		if got := webCaptchaPage(ukSorry, sorryPage); got != "Google's robot check" {
			t.Fatalf("google.co.uk /sorry named %q", got)
		}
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
