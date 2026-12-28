package main

import (
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// Logical border colours and styles map onto the physical edges on this
// left-to-right page, and each edge is painted with its own colour and style.
func TestBrowserHeadlessLogicalAndPerSideBorders(t *testing.T) {
	h := newHeadlessBrowser(t)
	logical := `<style>
		body{margin:0;font-size:18px}
		.box{width:260px;height:36px;margin:10px 0;padding:6px;background:#fff}
		.logical{border-top-width:4px;border-bottom-width:4px;border-inline-start-width:6px;border-inline-end-width:6px;
			border-top-style:solid;border-bottom-style:solid;border-inline-start-style:solid;border-inline-end-style:solid;
			border-top-color:#cc3333;border-bottom-color:#cc3333;
			border-inline-start-color:#3366cc;border-inline-end-color:#33cc33}
	</style>
	<div class="box logical">Logical edges</div>`
	_, layout := h.load("ig-logical-borders", logical)
	red := sdl.Color{R: 0xcc, G: 0x33, B: 0x33, A: 255}
	blue := sdl.Color{R: 0x33, G: 0x66, B: 0xcc, A: 255}
	green := sdl.Color{R: 0x33, G: 0xcc, B: 0x33, A: 255}
	var edges []webRect
	for _, r := range layout.Rects {
		if r.IsBorder {
			edges = append(edges, r)
		}
	}
	if len(edges) != 4 {
		t.Fatalf("logical border edges = %d, want 4: %+v", len(edges), edges)
	}
	var leftMost, rightMost, topMost, bottomMost *webRect
	for i := range edges {
		e := &edges[i]
		vertical := e.Rect.H > e.Rect.W
		horizontal := e.Rect.W > e.Rect.H
		if vertical && (leftMost == nil || e.Rect.X < leftMost.Rect.X) {
			leftMost = e
		}
		if vertical && (rightMost == nil || e.Rect.X > rightMost.Rect.X) {
			rightMost = e
		}
		if horizontal && (topMost == nil || e.Rect.Y < topMost.Rect.Y) {
			topMost = e
		}
		if horizontal && (bottomMost == nil || e.Rect.Y > bottomMost.Rect.Y) {
			bottomMost = e
		}
	}
	if leftMost == nil || rightMost == nil || topMost == nil || bottomMost == nil {
		t.Fatalf("logical border edges do not have two vertical and two horizontal sides: %+v", edges)
	}
	if leftMost.Color != blue {
		t.Errorf("border-inline-start edge colour = %+v, want %+v", leftMost.Color, blue)
	}
	if rightMost.Color != green {
		t.Errorf("border-inline-end edge colour = %+v, want %+v", rightMost.Color, green)
	}
	if topMost.Color != red || bottomMost.Color != red {
		t.Errorf("block start/end edge colours = %+v / %+v, want %+v", topMost.Color, bottomMost.Color, red)
	}

	sideStyles := `<style>
		body{margin:0;font-size:18px}
		.box{width:260px;height:36px;margin:10px 0;padding:6px;background:#fff}
		.none{border-top:4px solid #cc3333;border-left:4px solid #cc3333;
			border-top-style:none;border-left-style:dashed}
	</style>
	<div class="box none">Side styles</div>`
	_, layout = h.load("ig-side-styles", sideStyles)
	edges = edges[:0]
	for _, r := range layout.Rects {
		if r.IsBorder {
			edges = append(edges, r)
		}
	}
	if len(edges) != 1 {
		t.Fatalf("border edges after border-top-style:none = %d, want 1 (the dashed left edge): %+v", len(edges), edges)
	}
	if edges[0].BorderStyle != webBorderDashed || edges[0].Color != red {
		t.Errorf("left edge style/colour = %d/%+v, want dashed/%+v", edges[0].BorderStyle, edges[0].Color, red)
	}
	if edges[0].Rect.H < 30 || edges[0].Rect.W > 12 {
		t.Errorf("remaining edge is not the left border: %+v", edges[0].Rect)
	}
}

// The Instagram clean sheet hides the mobile tab bar and empty loading bars,
// but not a fixed full-screen player that shares the position utility class.
func TestWebInstagramCleanCSSKeepsFixedPlayers(t *testing.T) {
	address := "https://www.instagram.com/reels/"
	html := `<style>` + webReaderCleanCSS(address) + `
		body{margin:0}
		.player{position:fixed;top:0;left:0;right:0;bottom:0}
		.bar{position:fixed;left:0;right:0;bottom:0;height:40px}
	</style>
	<div class="xixxii4 player">Reel caption text</div>
	<div class="xixxii4"><div class="xixxii4"><div></div></div></div>
		<div class="xixxii4"><div class="xstkc06 x178q6ik"><div class="_abpb bar"><a href="/">Home tab</a></div></div></div>
	<div class="xixxii4 x1355qak"><div role="dialog" aria-label="Watch this reel in the app">Watch this reel</div></div>`
	h := newHeadlessBrowser(t)
	_, layout := h.loadAt("ig-clean-fixed", html, address)
	var words []string
	addRows := func(rows []webRow) {
		for _, row := range rows {
			for _, run := range row.Runs {
				if s := strings.TrimSpace(run.Text); s != "" {
					words = append(words, s)
				}
			}
		}
	}
	addRows(layout.Rows)
	for _, f := range layout.Floats {
		addRows(f.Rows)
	}
	joined := strings.Join(words, " ")
	if !strings.Contains(joined, "Reel") || !strings.Contains(joined, "caption") || !strings.Contains(joined, "text") {
		t.Fatalf("fixed Reels player was hidden by the clean sheet: joined=%q runs=%v", joined, headlessRunTexts(layout))
	}
	for _, hidden := range []string{"Home", "Watch"} {
		if strings.Contains(joined, hidden) {
			t.Errorf("Instagram app chrome %q was not hidden: joined=%q runs=%v", hidden, joined, headlessRunTexts(layout))
		}
	}
}

// Instagram markup repairs: the profile picture wrapper object becomes a plain
// container, and a Reel's first-frame picture becomes the video's poster. Other
// pages and real object embeds keep their markup.
func TestWebInstagramMarkup(t *testing.T) {
	reels := `https://www.instagram.com/reels/`
	page := `<video preload="none" src="https://cdn.example/reel.mp4"></video>` +
		`<div><div aria-label="Video player" role="group"><img alt="" src="https://cdn.example/frame.jpg?a=1&amp;b=2"></div></div>`
	out, _ := webRemoveAds(page, reels)
	if !strings.Contains(out, `<video preload="none" src="https://cdn.example/reel.mp4" poster="https://cdn.example/frame.jpg?a=1&amp;b=2">`) {
		t.Errorf("Reel video did not get its first-frame poster: %s", out)
	}
	withPoster := `<video poster="https://cdn.example/own.jpg" src="https://cdn.example/reel.mp4"></video>` +
		`<div><div aria-label="Video player"><img src="https://cdn.example/frame.jpg"></div></div>`
	out, _ = webRemoveAds(withPoster, reels)
	if strings.Count(out, "poster=") != 1 || !strings.Contains(out, `poster="https://cdn.example/own.jpg"`) {
		t.Errorf("Reel video's own poster was changed: %s", out)
	}
	profile := `https://www.instagram.com/instagram/`
	avatar := `<section><a href="/instagram/" style="height: 96px; width: 96px;"><object type="nested/pressable"><a href="/instagram/"><img alt="instagram's profile picture" src="https://cdn.example/avatar.jpg"></a></object></a></section>`
	out, _ = webRemoveAds(avatar, profile)
	if strings.Contains(out, "nested/pressable") || strings.Contains(out, "</object>") || !strings.Contains(out, `<div><a href="/instagram/"><img alt="instagram's profile picture"`) {
		t.Errorf("profile picture wrapper object was not unwrapped: %s", out)
	}
	badge := `<h2><span>instagram</span></h2></div><div class="x"><svg aria-label="Verified" width="12" height="12"><path d="M0 0"></path></svg></div></div>`
	out = webInstagramMarkup(badge)
	if !strings.Contains(out, `<h2><span>instagram</span> <svg aria-label="Verified"`) || strings.Contains(out, `</h2></div><div class="x">`) {
		t.Errorf("verified badge was not moved into the profile name heading: %s", out)
	}
	embed := `<object data="https://cdn.example/movie.swf"></object><object type="nested/pressable"><a href="/x">x</a></object>`
	out, _ = webRemoveAds(embed, profile)
	if strings.Contains(out, "<div>") || !strings.Contains(out, `object type="nested/pressable"`) {
		t.Errorf("mixed object embeds were not handled safely: %s", out)
	}
	plain := `<object type="nested/pressable"><a href="/x">x</a></object>`
	out, _ = webRemoveAds(plain, "https://example.com/")
	if out != plain {
		t.Errorf("non-Instagram page markup was changed: %s", out)
	}
}

// The Instagram sheet shows the profile picture, puts the verified mark next
// to the name, and keeps a space between a count and its label.
func TestWebInstagramProfileCleanCSS(t *testing.T) {
	css := webReaderCleanCSS("https://www.instagram.com/instagram/")
	for _, rule := range []string{
		`canvas.x1upo8f9{display:none !important}`,
		`header.xrvj5dj section.x1cq0mwf{display:block !important;width:auto !important;margin:0 0 8px 0 !important}`,
		`header.xrvj5dj a[style*="height: 96px"] img{display:block !important;width:96px !important;height:96px !important;object-fit:cover !important;border-radius:50% !important}`,
		`header.xrvj5dj h2 svg[aria-label="Verified"]{display:inline-block !important;width:16px !important;height:16px !important;vertical-align:middle !important;margin-left:4px !important}`,
		`a[href="#"] > span.x5n08af{margin-right:4px !important}`,
	} {
		if !strings.Contains(css, rule) {
			t.Errorf("Instagram sheet is missing profile rule %q", rule)
		}
	}
}

// The logged-out Instagram root gets a plain home card: the script-built
// article becomes one centered card with the wordmark, headline, pill button
// and the Log in / or / sign up row, and only the root gets the home sheet.
func TestWebInstagramHomeCleanCSS(t *testing.T) {
	home := `https://www.instagram.com/`
	page := `<main role="main"><nav><span>English</span></nav><article><div><svg aria-label="Instagram" viewBox="0 0 600 150"><path d="M0 0"></path></svg></div>` +
		`<h1>Share everyday moments with your close friends.</h1><button>Open Instagram</button>` +
		`<div><button>Log in</button><div>or</div><button>sign up</button></div></article></main>`
	out, _ := webRemoveAds(page, home)
	for _, want := range []string{`<article class="jh-ig-home">`, `<div class="jh-ig-wordmark" role="img" aria-label="Instagram">Instagram</div>`, `<span class="jh-ig-moments">everyday moments</span>`, `<a class="jh-ig-open" href="/accounts/login/">Open Instagram</a>`, `<a href="/accounts/login/">Log in</a><span>or</span><a href="/accounts/emailsignup/">sign up</a>`} {
		if !strings.Contains(out, want) {
			t.Errorf("Instagram home article did not get %q: %s", want, out)
		}
	}
	if strings.Contains(out, `<button>Open Instagram</button>`) || strings.Contains(out, `<svg`) || strings.Contains(out, ` class="`+"x") {
		t.Errorf("Instagram home article kept the old script markup: %s", out)
	}
	profile := `https://www.instagram.com/instagram/`
	other := `<article><h1>Share everyday moments with your close friends.</h1><button>Open Instagram</button></article>`
	out, _ = webRemoveAds(other, profile)
	if out != other {
		t.Errorf("non-home Instagram page markup was changed: %s", out)
	}
	css := webReaderCleanCSS(home)
	for _, rule := range []string{
		`main[role="main"] > article.jh-ig-home{`,
		`background:#0a0a0a !important`,
		`main[role="main"] > article.jh-ig-home div.jh-ig-wordmark{`,
		`main[role="main"] > article.jh-ig-home a.jh-ig-open{`,
		`main[role="main"] > article.jh-ig-home div.jh-ig-row a{`,
	} {
		if !strings.Contains(css, rule) {
			t.Errorf("Instagram home sheet is missing %q", rule)
		}
	}
	if strings.Contains(webReaderCleanCSS(profile), `article.jh-ig-home{`) {
		t.Errorf("Instagram profile sheet got the home card rules")
	}
}
