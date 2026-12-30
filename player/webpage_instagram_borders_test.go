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

// The Instagram sheet shows the profile picture beside the name and stats,
// puts the verified mark next to the name, and keeps a space between a count
// and its label.
func TestWebInstagramProfileCleanCSS(t *testing.T) {
	css := webReaderCleanCSS("https://www.instagram.com/instagram/")
	for _, rule := range []string{
		`header.xrvj5dj{display:flex !important;flex-direction:row !important;flex-wrap:wrap !important;align-items:flex-start !important;width:100% !important;padding:8px 16px !important}`,
		`canvas.x1upo8f9{display:none !important}`,
		`header.xrvj5dj section.x1cq0mwf{display:block !important;width:108px !important;height:96px !important;flex:0 0 108px !important;margin:0 !important;padding:0 !important;overflow:visible !important}`,
		`header.xrvj5dj section.x78zum5.xdt5ytf{display:flex !important;flex-direction:column !important;align-items:flex-start !important;width:auto !important;flex:1 1 110px !important;min-width:0 !important;margin:0 !important;text-align:left !important}`,
		`header.xrvj5dj section.x78zum5.xdt5ytf > div > div{justify-content:flex-start !important;text-align:left !important}`,
		`header.xrvj5dj section.x1cq0mwf a{display:block !important;width:96px !important;height:96px !important;margin:0 !important;padding:0 !important}`,
		`header.xrvj5dj section.x1cq0mwf img{display:block !important;width:96px !important;height:96px !important;object-fit:cover !important;border-radius:50% !important}`,
		`header.xrvj5dj h2 span{display:inline !important}`,
		`header.xrvj5dj h2 svg[aria-label="Verified"]{display:inline-block !important;width:16px !important;height:16px !important;vertical-align:middle !important;margin-left:4px !important}`,
		`header.xrvj5dj section.x78zum5.xdt5ytf a[href="#"] span{display:inline !important;text-align:left !important}`,
		`a[href="#"] > span.x5n08af{margin-right:4px !important}`,
	} {
		if !strings.Contains(css, rule) {
			t.Errorf("Instagram sheet is missing profile rule %q", rule)
		}
	}
}

// The Instagram profile header is one row: the avatar sits on the left and
// the name, display name and stats column sits beside it, left aligned. The
// verified badge follows the name on the same line, and the counts sit side
// by side below rather than centered across the header.
func TestWebInstagramProfileHeaderLayout(t *testing.T) {
	address := "https://www.instagram.com/instagram/"
	html := `<style>` + webReaderCleanCSS(address) + `
		body{margin:0}
		.x78zum5{display:flex}.xdt5ytf{flex-direction:column}.x1lliihq{display:block}
		.x6s0dn4{align-items:center}.xl56j7k{justify-content:center}
		.x1q0g3np{flex-direction:row}.x2b8uid{text-align:center}
	</style>
	<header class="xrvj5dj xl463y0">
		<section class="x6s0dn4 x78zum5 xcrlgei x1cq0mwf xdx80a7 x1agbcgv xl56j7k">
			<a href="intent://instagram.com/_u/instagram" role="link"><canvas class="x1upo8f9"></canvas>
				<div><a href="/instagram/" style="height:96px;width:96px"><img alt="instagram's profile picture" src="` + headlessSwatch + `"></a></div>
			</a>
		</section>
		<section class="x78zum5 xdt5ytf xc3tme8 x1xdureb x1agbcgv xl56j7k x1sa5p1d">
			<div class="x7a106z x78zum5 xdt5ytf">
				<div class="x78zum5 x6s0dn4 x1q0g3np x1oa3qoh x1nhvcw1">
					<div class="x78zum5 x1pha0wt"><div class="x6s0dn4 x78zum5 x1q0g3np">
					<h2 class="x1lliihq"><span class="x1lliihq">instagram</span> <svg aria-label="Verified" class="x1lliihq" fill="rgb(0,149,246)" height="12" role="img" viewBox="0 0 40 40" width="12"><title>Verified</title><path d="M19 3 14 0 5 6v6L0 14l3 6-3 6 5 3v6h6l4 6 5-3 3 3 3-6h6v-6l4-3-3-6 4-5-5-3v-6h-6L25 0l-5 3Z" fill-rule="evenodd"></path></svg></h2>
					</div></div>
					<div style="--x-width:34px" role="button"><div><svg aria-label="Options" class="x1lliihq" height="16" role="img" viewBox="0 0 24 24" width="16"><title>Options</title><path d="M10 10h4v4h-4Z"></path></svg></div></div>
				</div>
				<div class="x78zum5 x6s0dn4 xmixu3c xl56j7k"><span class="x1lliihq">Instagram</span></div>
				<div class="x78zum5 x6s0dn4 x1nhvcw1">
					<div><a href="#" role="link"><span class="x1lliihq x2b8uid"><span>684M</span> followers</span></a></div>
					<span style="display:inline-block;width:3px;height:3px"></span>
					<div><a href="#" role="link"><span class="x1lliihq x2b8uid"><span>191</span> following</span></a></div>
				</div>
			</div>
		</section>
		<section class="xc3tme8 x1xdureb"><span>Discover what's new on Instagram</span></section>
	</header>`
	h := newHeadlessBrowser(t)
	_, layout := h.loadAt("ig-profile-header", html, address)

	var avatar sdl.Rect
	for _, im := range layout.Images {
		if strings.HasPrefix(im.Key, "data:image/") {
			avatar = im.Rect
			break
		}
	}
	if avatar.W <= 0 {
		t.Fatalf("the avatar was not laid out: images=%+v", layout.Images)
	}
	name := h.textRect(layout, "instagram")
	if name.X < avatar.X+avatar.W+10 {
		t.Fatalf("name %+v is not beside the avatar %+v with a gutter", name, avatar)
	}
	if name.Y < avatar.Y || name.Y >= avatar.Y+avatar.H {
		t.Fatalf("name %+v is not at the top beside the avatar %+v", name, avatar)
	}
	badge := sdl.Rect{}
	for _, im := range layout.Images {
		if !strings.HasPrefix(im.Key, "jhsvg:") || im.Rect.W < 16 {
			continue
		}
		if im.Rect.Y < name.Y+name.H && im.Rect.Y+im.Rect.H > name.Y && im.Rect.X >= name.X && im.Rect.X < name.X+name.W+40 {
			badge = im.Rect
			break
		}
	}
	if badge.W <= 0 {
		t.Fatalf("the verified badge is not on the name's line; name=%+v images=%+v", name, layout.Images)
	}
	display := h.textRect(layout, "Instagram")
	if display.X != name.X || display.Y <= name.Y {
		t.Fatalf("display name %+v is not left aligned under the name %+v", display, name)
	}
	count := h.textRect(layout, "684M")
	tail := h.textRect(layout, "following")
	if count.X != name.X || count.Y <= display.Y {
		t.Fatalf("stats %+v are not left aligned under the display name %+v", count, display)
	}
	if count.X < avatar.X+avatar.W || tail.Y != count.Y {
		t.Fatalf("stats %+v/%+v are not beside the avatar %+v on one row", count, tail, avatar)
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
