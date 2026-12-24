package main

// webpage_captcha_test.go — the CAPTCHA widget's box, the services the reader
// names, and the challenge page's note. These are the two halves of what a
// text-and-box reader can do about a bot check: lay the widget out where Chrome
// would and read the page the check arrived as instead of replacing it.

import (
	"net/url"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestCaptchaProvidersAreNamed covers the widget frames the reader recognises
// and the box it reserves for each: a widget's size decides where the page
// below it starts, so a wrong one moves a form's button.
func TestCaptchaProvidersAreNamed(t *testing.T) {
	// attrs is a tag body as the parser hands it over: the attributes after
	// the element name, starting with the space that follows it.
	cases := []struct {
		attrs    string
		provider string
		w, h     float64
	}{
		{` src="https://www.google.com/recaptcha/api2/anchor?k=site" title="reCAPTCHA"`, "reCAPTCHA", 304, 78},
		{` src="https://newassets.hcaptcha.com/captcha/v1/x/static/hcaptcha.html"`, "hCaptcha", 303, 78},
		{` src="https://challenges.cloudflare.com/turnstile/v0/api.js"`, "Turnstile", 300, 65},
		{` src="https://api.funcaptcha.com/fc/api/?onload=x"`, "Arkose", 300, 80},
		{` src="https://api.geetest.com/get.php"`, "GeeTest", 300, 44},
		{` src="https://smartcaptcha.yandexcloud.net/captcha.js"`, "SmartCaptcha", 300, 100},
		{` src="https://example.com/captcha.php?sid=1"`, "CAPTCHA", 300, 80},
		// A page's own sizing wins over the service's standard frame.
		{` src="https://www.google.com/recaptcha/api2/anchor?k=site" width="240" height="60"`, "reCAPTCHA", 240, 60},
		// The element's own naming is enough when the address says nothing:
		// Google's g-recaptcha class names its service (and keeps its standard
		// frame), and a plain captcha class is the generic frame.
		{` src="https://example.com/embed" class="g-recaptcha"`, "reCAPTCHA", 304, 78},
		{` src="https://example.com/embed" class="form-captcha"`, "CAPTCHA", 300, 80},
	}
	for _, c := range cases {
		widget, ok := webCaptchaFromIFrame(c.attrs, "")
		if !ok {
			t.Errorf("%s: not recognised as a CAPTCHA", c.attrs)
			continue
		}
		if widget.Provider != c.provider || widget.W != c.w || widget.H != c.h {
			t.Errorf("%s = %s %.0fx%.0f, want %s %.0fx%.0f", c.attrs,
				widget.Provider, widget.W, widget.H, c.provider, c.w, c.h)
		}
	}
	// An ordinary embed is not a CAPTCHA: it keeps the embed link it had.
	for _, attrs := range []string{
		` src="https://example.com/map"`,
		` src="https://www.youtube.com/embed/abc"`,
		` src="https://platform.twitter.com/embed/Tweet.html?id=1"`,
	} {
		if widget, ok := webCaptchaFromIFrame(attrs, ""); ok {
			t.Errorf("%s: treated as a CAPTCHA (%+v)", attrs, widget)
		}
	}
}

// TestCaptchaContainersAreMounts covers the other shape a widget arrives in:
// the div the service's script fills. It is the common one — Google's /sorry
// page is built that way — and its frame does not exist until a script runs,
// which the reader does not do on a check page.
func TestCaptchaContainersAreMounts(t *testing.T) {
	mounts := []struct {
		attrs    string
		provider string
		w, h     float64
	}{
		{` class="g-recaptcha" data-sitekey="6Lc"`, "reCAPTCHA", 304, 78},
		{` class="h-captcha" data-sitekey="abc"`, "hCaptcha", 303, 78},
		{` class="cf-turnstile" data-sitekey="abc"`, "Turnstile", 300, 65},
		// An empty element named for a captcha is a mount too: some pages fill
		// it from their own code.
		{` id="captcha"`, "CAPTCHA", 300, 80},
	}
	for _, c := range mounts {
		inner := ""
		if strings.Contains(c.attrs, "g-recaptcha") {
			inner = `<noscript>Please enable JavaScript to use the captcha.</noscript>`
		}
		if widget, ok := webCaptchaContainer(c.attrs, inner); !ok {
			t.Errorf("%s: not recognised as a mount", c.attrs)
		} else if widget.Provider != c.provider || widget.W != c.w || widget.H != c.h {
			t.Errorf("%s = %s %.0fx%.0f, want %s %.0fx%.0f", c.attrs,
				widget.Provider, widget.W, widget.H, c.provider, c.w, c.h)
		}
	}
	// A page's own captcha drawing is not a service mount: it has content the
	// reader can still show, and hiding it would lose that.
	// A <noscript> fallback is not the page's own drawing: the mount counts
	// even when the fallback text sits inside it.
	if _, ok := webCaptchaContainer(` class="g-recaptcha" data-sitekey="k"`, `<noscript>Please enable JavaScript to use the captcha.</noscript>`); !ok {
		t.Error("a mount with only its noscript fallback was not recognised")
	}
	for _, c := range []struct{ attrs, inner string }{
		{` class="captcha"`, `<img src="/code.png">`},
		{` class="captcha"`, `<p>Type the code above</p>`},
		{` class="captcha"`, `<input name="code">`},
	} {
		if widget, ok := webCaptchaContainer(c.attrs, c.inner); ok {
			t.Errorf("%s with %s treated as a mount (%+v)", c.attrs, c.inner, widget)
		}
	}
	// Nothing captcha-like is not a mount, whatever it holds, and prose in a
	// title is not a structural name.
	if _, ok := webCaptchaContainer(` class="card" data-sitekey="k"`, ""); ok {
		t.Error(`a plain card with a data-sitekey was treated as a captcha`)
	}
	if _, ok := webCaptchaContainer(` title="About captchas"`, ""); ok {
		t.Error(`a div merely titled "About captchas" was treated as a mount`)
	}
}

// TestCaptchaWidgetVariantsReserveTheirOwnBox covers the variants the services
// document: a compact widget is a smaller frame, a flexible one spans the form,
// an invisible one takes no room, and a dark one gets a dark panel. Chrome
// places the page below each differently, so the reserved box must follow.
func TestCaptchaWidgetVariantsReserveTheirOwnBox(t *testing.T) {
	cases := []struct {
		attrs                string
		w, h                 float64
		fullWidth, invisible bool
	}{
		{` class="cf-turnstile" data-sitekey="k" data-size="compact"`, 150, 140, false, false},
		{` class="g-recaptcha" data-sitekey="k" data-size="compact"`, 164, 144, false, false},
		{` class="h-captcha" data-sitekey="k" data-size="normal"`, 303, 78, false, false},
		{` class="cf-turnstile" data-sitekey="k" data-size="flexible"`, 0, 65, true, false},
		{` class="g-recaptcha" data-sitekey="k" data-size="invisible"`, 0, 0, false, true},
		{` class="h-captcha" data-sitekey="k" data-size="invisible"`, 0, 0, false, true},
		{` class="cf-turnstile" data-sitekey="k" data-appearance="interaction-only"`, 0, 0, false, true},
		{` class="cf-turnstile" data-sitekey="k" data-execution="execute"`, 0, 0, false, true},
	}
	for _, c := range cases {
		widget, ok := webCaptchaContainer(c.attrs, "")
		if !ok {
			t.Errorf("%s: not recognised", c.attrs)
			continue
		}
		if widget.Invisible != c.invisible {
			t.Errorf("%s: invisible=%v, want %v", c.attrs, widget.Invisible, c.invisible)
		}
		if !c.invisible && (widget.W != c.w || widget.H != c.h || widget.FullWidth != c.fullWidth) {
			t.Errorf("%s = %.0fx%.0f flex=%v, want %.0fx%.0f flex=%v", c.attrs,
				widget.W, widget.H, widget.FullWidth, c.w, c.h, c.fullWidth)
		}
	}
	// A flexible widget takes the container's width and its own height, and a
	// dark widget paints the dark panel its service would have drawn.
	doc := parseWebPage(`<form><div class="cf-turnstile" data-sitekey="k" data-size="flexible"></div></form>`+
		`<div class="g-recaptcha" data-sitekey="k" data-theme="dark" style="margin:16px 0"></div>`,
		"", "https://example.com/form")
	if doc == nil {
		t.Fatal("parseWebPage returned nil")
	}
	flexible, dark, margin := false, false, float64(0)
	for _, b := range doc.Blocks {
		if b.Style.WidthPct == 100 && b.Style.Height == 65 {
			flexible = true
		}
		if b.Style.Width == 304 && b.HasBg && b.Style.Background.R == 0x1b {
			dark = true
		}
		if b.Style.Width == 304 && b.MarginTop == 16 {
			margin = b.MarginTop
		}
	}
	if !flexible {
		t.Error("the flexible widget did not take the container's width")
	}
	if !dark {
		t.Error("the dark widget did not paint a dark panel")
	}
	if margin != 16 {
		t.Errorf("the widget's own margin was dropped (top=%v)", margin)
	}
}

// TestCaptchaBoxSurvivesPageMaxWidth is the common responsive reset: a page
// that caps its widgets with `.g-recaptcha{max-width:100%}` still gets the
// service's 304×78 frame. A max-width is a cap the layouter applies after the
// width, not the page having sized the widget.
func TestCaptchaBoxSurvivesPageMaxWidth(t *testing.T) {
	doc := parseWebPage(`<div class="g-recaptcha" data-sitekey="k" style="max-width:100%;margin:16px 0"></div>`,
		"", "https://example.com/form")
	if doc == nil {
		t.Fatal("parseWebPage returned nil")
	}
	found := false
	for _, b := range doc.Blocks {
		if b.Style.Width == 304 && b.Style.Height == 78 {
			found = true
			if b.Style.MaxWidthPct != 100 {
				t.Fatalf("the page's max-width is gone: %+v", b.Style)
			}
			if b.MarginTop != 16 {
				t.Fatalf("the widget's own margin is %v, want 16", b.MarginTop)
			}
		}
	}
	if !found {
		t.Fatalf("max-width:100%% collapsed the widget's box (blocks=%d)", len(doc.Blocks))
	}
}

// TestPlaceholderKeepsItsParagraphSpacing is the other half of the margin rule:
// a media placeholder keeps the paragraph spacing it sat in, because its own
// margin was never authored. Each replaced element is checked, not just the
// canvas the first report named.
func TestPlaceholderKeepsItsParagraphSpacing(t *testing.T) {
	cases := []struct{ name, element string }{
		{"canvas", `<canvas width="120" height="60"></canvas>`},
		{"svg", `<svg width="120" height="60" style="background:#ddd"></svg>`},
		{"video", `<video width="120" height="60"></video>`},
		{"object", `<object width="120" height="60" data="/movie.swf"></object>`},
	}
	for _, c := range cases {
		doc := parseWebPage(`<p style="margin:12px 0">`+c.element+`</p>`, "", "https://example.com/")
		if doc == nil {
			t.Fatalf("%s: parseWebPage returned nil", c.name)
		}
		found := false
		for _, b := range doc.Blocks {
			if b.Placeholder && b.Style.Width >= 120 {
				found = true
				if b.MarginTop != 12 {
					t.Fatalf("%s: the placeholder lost its paragraph spacing: top=%v", c.name, b.MarginTop)
				}
			}
		}
		if !found {
			t.Fatalf("%s: no 120-wide placeholder block (blocks=%d)", c.name, len(doc.Blocks))
		}
	}
}

// TestInvisibleWidgetGetsANoteAndNoBox is the invisible mount's half of the
// honesty rule: Chrome shows nothing until the page asks the service to run, so
// no box is reserved, but the form is still explained — the sentence and a way
// forward stand where the mount was.
func TestInvisibleWidgetGetsANoteAndNoBox(t *testing.T) {
	// The way forward a mount offers depends on where it is: a challenged
	// search carries its words to DuckDuckGo Lite as one press, while an
	// ordinary form has no search to carry and says the plain action instead
	// (webCaptchaWayOut, webCaptchaPlainWayOut).
	cases := []struct {
		name     string
		url      string
		wantLink bool
	}{
		{"form", "https://example.com/form", false},
		// A DuckDuckGo check sends the words to Bing (brwCaptchaAltEngine).
		{"challenged-search", "https://duckduckgo.com/?q=passport+renewal", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := parseWebPage(`<form><div class="cf-turnstile" data-sitekey="k" data-appearance="interaction-only"></div><button>Send</button></form>`,
				"", c.url)
			if doc == nil {
				t.Fatal("parseWebPage returned nil")
			}
			note, link, wayOut := false, false, false
			for _, b := range doc.Blocks {
				if b.Style.Height >= 60 && b.Style.Width >= 290 {
					t.Fatalf("an invisible widget reserved a %.0fx%.0f box", b.Style.Width, b.Style.Height)
				}
				for _, run := range b.Runs {
					if strings.Contains(run.Text, "cannot be completed inside this browser") {
						note = true
					}
					if strings.Contains(run.Text, webCaptchaPlainWayOut) {
						wayOut = true
					}
					if run.Style.Href != "" && strings.Contains(run.Style.Href, "bing") {
						link = true
					}
				}
			}
			if !note {
				t.Fatalf("the invisible widget's note is missing (blocks=%d)", len(doc.Blocks))
			}
			if c.wantLink && !link {
				t.Fatalf("a challenged search got no way out on another engine (blocks=%d)", len(doc.Blocks))
			}
			if !c.wantLink && (link || !wayOut) {
				t.Fatalf("an ordinary form got link=%v and the plain way out=%v, want the plain sentence alone", link, wayOut)
			}
		})
	}
}

// TestCaptchaCaptionReadsOnThePagesSurface checks the ink the painter picks for
// a widget's words: a page that authors data-theme="dark" on a light container
// keeps dark, readable words, and a dark container gets light ones.
func TestCaptchaCaptionReadsOnThePagesSurface(t *testing.T) {
	cases := []struct {
		name    string
		css     string
		widget  string
		darkInk bool
	}{
		{"dark-theme-on-light-container", `.g-recaptcha{background:#fff;color:#222}`,
			`<div class="g-recaptcha" data-sitekey="k" data-theme="dark"></div>`, true},
		{"light-theme-on-dark-container", `.g-recaptcha{background:#111;color:#ddd}`,
			`<div class="g-recaptcha" data-sitekey="k"></div>`, false},
	}
	for _, c := range cases {
		h := newHeadlessBrowser(t)
		_, layout := h.load("captcha-ink-"+c.name,
			`<style>body{margin:0;font-size:16px}`+c.css+`</style>`+c.widget)
		ink, found := sdl.Color{}, false
		for _, row := range layout.Rows {
			for _, run := range row.Runs {
				if run.Font != nil && strings.Contains(run.Text, "cannot") {
					ink, found = run.Color, true
				}
			}
		}
		if !found {
			t.Fatalf("%s: no caption run in the layout", c.name)
		}
		if got := webLuminance(ink) < 0.5; got != c.darkInk {
			t.Fatalf("%s: caption ink %+v (luminance %.2f), want dark=%v", c.name, ink, webLuminance(ink), c.darkInk)
		}
	}
}

// TestCaptchaContainerReservesOneBox proves the parser path: a mount div keeps
// its widget's box, and a frame already inside it is not laid out as a second
// widget or as an embed link.
func TestCaptchaContainerReservesOneBox(t *testing.T) {
	doc := parseWebPage(`<p>Before</p>`+
		`<div class="g-recaptcha" data-sitekey="k">`+
		`<iframe src="https://www.google.com/recaptcha/api2/anchor?k=k"></iframe>`+
		`</div><p>After</p>`, "", "https://example.com/form")
	if doc == nil {
		t.Fatal("parseWebPage returned nil")
	}
	panels, embeds, captions := 0, 0, 0
	for _, b := range doc.Blocks {
		if b.Style.Width == 304 && b.Style.Height == 78 {
			panels++
			if !b.HasBg || !b.BoxBorder {
				t.Fatalf("the mount's panel has no surface: bg=%v border=%v", b.HasBg, b.BoxBorder)
			}
			for _, run := range b.Runs {
				if strings.Contains(run.Text, "reCAPTCHA") {
					captions++
				}
			}
		}
		for _, run := range b.Runs {
			if strings.Contains(run.Text, "Embedded") {
				embeds++
			}
		}
	}
	if panels != 1 || captions != 1 {
		t.Fatalf("mount = %d panel(s), %d caption(s), want one each", panels, captions)
	}
	if embeds != 0 {
		t.Fatalf("the frame inside the mount became %d embed link(s)", embeds)
	}
}

// TestCaptchaIframeKeepsItsBoxAndAddsNoLine is the layout half: the widget's
// own box is in the flow, the service is named inside it, and the paragraph
// after the form starts at the box's bottom — a browser moves the page below
// by the widget's height, and the reader must not add a line of its own.
func TestCaptchaIframeKeepsItsBoxAndAddsNoLine(t *testing.T) {
	h := newHeadlessBrowser(t)
	style := `<style>body{margin:0;font-size:16px}p{margin:0}</style>`
	plain := style + `<p>Before the check</p><p>After the check</p>`
	widget := style + `<p>Before the check</p>` +
		`<iframe src="https://www.google.com/recaptcha/api2/anchor?k=site" width="304" height="78" title="reCAPTCHA"></iframe>` +
		`<p>After the check</p>`

	_, plainLayout := h.load("captcha-plain", plain)
	plainBefore := h.textRectPrefix(plainLayout, "Before")
	plainAfter := h.textRectPrefix(plainLayout, "After")
	lineH := plainAfter.Y - plainBefore.Y
	if lineH <= 0 {
		t.Fatalf("plain fixture has no line height: before=%+v after=%+v", plainBefore, plainAfter)
	}

	doc, layout := h.load("captcha-iframe", widget)
	label := h.textRectPrefix(layout, "reCAPTCHA")
	after := h.textRectPrefix(layout, "After")
	panel, ok := headlessPaintedBox(layout, 0xfa, 0xfa, 0xfa)
	if !ok {
		t.Fatalf("the widget's panel is not painted; backgrounds=%v", layout.Backgrounds)
	}
	if int32(panel.W) < 280 || panel.H < 60 {
		t.Fatalf("the widget's panel is %+v, want the 304x78 frame", panel)
	}
	if label.Y < panel.Y || label.Y+label.H > panel.Y+panel.H {
		t.Fatalf("the service's line is outside the widget's box: panel=%+v label=%+v", panel, label)
	}
	if after.Y < panel.Y+panel.H || after.Y > panel.Y+panel.H+lineH {
		t.Fatalf("the page below does not start at the widget's bottom: panel=%+v after=%+v line=%d",
			panel, after, lineH)
	}
	if after.Y-plainAfter.Y < 3*lineH {
		t.Fatalf("the paragraph after the widget did not move below it: gap=%d line=%d",
			after.Y-plainAfter.Y, lineH)
	}
	// The box itself is the element's resolved frame: the provider's size, a
	// visible panel rather than an invisible hole.
	boxed := false
	for _, b := range doc.Blocks {
		if b.Style.Width == 304 && b.Style.Height == 78 {
			boxed = true
			if !b.HasBg || !b.BoxBorder {
				t.Fatalf("widget box has no panel: bg=%v border=%v", b.HasBg, b.BoxBorder)
			}
		}
	}
	if !boxed {
		t.Fatalf("the CAPTCHA frame reserved no box (blocks=%d)", len(doc.Blocks))
	}
}

// TestOrdinaryIframeStaysAnEmbed guards the other side of the hook: a map or a
// social post is still a link line, not a widget panel.
func TestOrdinaryIframeStaysAnEmbed(t *testing.T) {
	doc := parseWebPage(`<p>Map</p><iframe src="https://www.openstreetmap.org/export/embed.html" width="600" height="400"></iframe>`, "", "https://example.com/")
	if doc == nil {
		t.Fatal("parseWebPage returned nil")
	}
	label := ""
	for _, b := range doc.Blocks {
		if b.Style.Height >= 400 {
			t.Fatalf("an ordinary embed reserved a widget box: %.0fx%.0f", b.Style.Width, b.Style.Height)
		}
		for _, run := range b.Runs {
			if strings.Contains(run.Text, "Embedded") {
				label = run.Text
			}
		}
	}
	if label == "" {
		t.Fatalf("the embed's link line is gone (blocks=%d)", len(doc.Blocks))
	}
}

// TestChallengePagesAreNamed covers the page half: the checks the reader names,
// the sentence it puts above one, the search link that sentence holds, and the
// ordinary pages that must not be named.
func TestChallengePagesAreNamed(t *testing.T) {
	sorry, _ := url.Parse("https://www.google.com/sorry/index?continue=https%3A%2F%2Fwww.google.com%2Fsearch%3Fq%3Dcnn")
	google := []byte(`<html><body><div>Our systems have detected unusual traffic from your computer network.</div>
		<div class="g-recaptcha" data-sitekey="x"></div></body></html>`)
	if got := webCaptchaPage(sorry, google); got != "Google's robot check" {
		t.Fatalf("Google's /sorry page named %q", got)
	}
	// The same page reached through a search URL is still Google's check, and
	// the phrase alone is not: the widget's markup is part of the marker.
	search, _ := url.Parse("https://www.google.com/search?q=cnn")
	if got := webCaptchaPage(search, google); got != "Google's robot check" {
		t.Fatalf("Google's traffic page named %q", got)
	}
	if got := webCaptchaPage(search, []byte(`<html><body>Our systems have detected unusual traffic is a phrase we print in this article.</body></html>`)); got != "" {
		t.Fatalf("an article quoting Google's phrase named %q", got)
	}
	startpage, _ := url.Parse("https://www.startpage.com/sp/search?query=cnn")
	if got := webCaptchaPage(startpage, []byte(`<script id="anubis_challenge"></script>`)); got != "Startpage's verification" {
		t.Fatalf("Startpage challenge named %q", got)
	}
	cloudflare, _ := url.Parse("https://example.com/login")
	if got := webCaptchaPage(cloudflare, []byte(`<html><head><title>Just a moment...</title></head>
		<body><script src="/cdn-cgi/challenge-platform/h/b/orchestrate/jsch/v1"></script></body></html>`)); got != "Cloudflare's browser check" {
		t.Fatalf("Cloudflare interstitial named %q", got)
	}
	// A page that merely loads Cloudflare's platform script, or that carries a
	// Turnstile widget with a cf-chl- id, is not a challenge.
	if got := webCaptchaPage(cloudflare, []byte(`<html><head><title>Shop</title></head>
		<body><script src="/cdn-cgi/challenge-platform/h/b/orchestrate/jsch/v1"></script>Products</body></html>`)); got != "" {
		t.Fatalf("an ordinary Cloudflare page named %q", got)
	}
	if got := webCaptchaPage(cloudflare, []byte(`<html><head><title>Shop</title></head>
		<body><div class="cf-turnstile" id="cf-chl-widget-abc" data-sitekey="k"></div>Products</body></html>`)); got != "" {
		t.Fatalf("a page with a Turnstile widget named %q", got)
	}
	hcaptcha, _ := url.Parse("https://hcaptcha.com/challenge")
	if got := webCaptchaPage(hcaptcha, []byte(`<html><body>Verify</body></html>`)); got != "hCaptcha's challenge" {
		t.Fatalf("hCaptcha page named %q", got)
	}
	// hCaptcha's asset hosts are not its challenge, whatever they carry.
	if got := webCaptchaPage(mustURL(t, "https://newassets.hcaptcha.com/captcha/v1/x/static/hcaptcha.html"), []byte(`<html><body>captcha</body></html>`)); got != "" {
		t.Fatalf("an hCaptcha asset host named %q", got)
	}
	// Ordinary pages are not checks — including one that talks about them.
	ordinary := []byte(`<html><body><p>How to add a CAPTCHA to your form.</p></body></html>`)
	if got := webCaptchaPage(cloudflare, ordinary); got != "" {
		t.Fatalf("an ordinary page named %q", got)
	}
	// The note sits at the top, before the page's own words, and a challenged
	// search carries the one-press way out the card used to offer.
	noted := withBrowserChallengeNote(string(google), "Google's robot check", sorry)
	noteAt := strings.Index(noted, "turns away anything")
	wordsAt := strings.Index(noted, "unusual traffic")
	if noteAt < 0 || wordsAt < 0 || noteAt > wordsAt {
		t.Fatalf("the note is not before the page's words: note=%d words=%d", noteAt, wordsAt)
	}
	if !strings.Contains(noted, "<body><p>") {
		t.Fatalf("the note is not the body's first paragraph: %q", noted)
	}
	if !strings.Contains(noted, `lite.duckduckgo.com/lite/?q=cnn`) {
		t.Fatalf("the note has no DuckDuckGo link for the search: %q", noted)
	}
	if got := withBrowserChallengeNote(string(google), "Google's robot check", mustURL(t, "https://www.google.com/sorry/index")); strings.Contains(got, "duckduckgo") {
		t.Fatalf("a check with no search words still got a search link: %q", got)
	}
	// The card for a check with no readable page says which check it was.
	card := brwChallengeCard("https://www.google.com/sorry/index", "Google's robot check")
	if card.Kind != brwFailWall || !strings.Contains(card.Title, "Google's robot check") {
		t.Fatalf("fallback card = %+v", card)
	}
	// The script pass is skipped on a check: the markup is handed back whole,
	// with nothing to follow and no claim that scripts ran.
	result := challengeScriptsResult(string(google))
	if result.HTML != string(google) || result.Navigate != "" || result.Ran || result.Serialized {
		t.Fatalf("challenge script result = %+v", result)
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return u
}

// headlessStyledBlock returns the first block that kept a box-shadow, so a
// fixture does not depend on a block index.
func headlessStyledBlock(doc *webDocument) (webStyle, bool) {
	if doc == nil {
		return webStyle{}, false
	}
	for _, block := range doc.Blocks {
		if block.Style.BoxShadowCount > 0 || block.Style.HasBoxShadow {
			return block.Style, true
		}
	}
	return webStyle{}, false
}

// headlessPaintedBox finds the smallest painted background of one exact
// colour: a panel's own fill, not a shadow (whose colour is the shadow's).
func headlessPaintedBox(layout *webLayout, red, green, blue uint8) (sdl.Rect, bool) {
	best := sdl.Rect{}
	bestArea := int32(1<<30 - 1)
	for _, bg := range layout.Backgrounds {
		if bg.Rect.W <= 0 || bg.Rect.H <= 0 {
			continue
		}
		if bg.Color.R != red || bg.Color.G != green || bg.Color.B != blue {
			continue
		}
		if area := bg.Rect.W * bg.Rect.H; area < bestArea {
			best, bestArea = bg.Rect, area
		}
	}
	return best, bestArea != int32(1<<30-1)
}
