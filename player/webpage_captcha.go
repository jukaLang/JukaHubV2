package main

// webpage_captcha.go — CAPTCHA widgets on the page, and pages that are a bot
// check.
//
// A CAPTCHA is the one widget this reader cannot complete by itself.
// reCAPTCHA, hCaptcha, Cloudflare Turnstile, GeeTest and their kin draw the
// challenge inside a cross-origin frame and grade the answer on their own
// server, against browser facts the reader does not have (canvas, WebGL, a
// real event trail). What the reader can do is what Chrome does around the
// widget: reserve the box the page meant it to occupy, so the layout below it
// lands where the page's own rules put it, and name the service there. A
// widget used to be a dropped embed — an "Embedded: host" line and no box — so
// a form's submit button rode up over the space the captcha had, and a page
// whose only widget was the captcha read as if it had none.
//
// The widget reaches a page in two shapes, and both are handled: an <iframe>
// the service's script inserted, and the container element the page wrote for
// the script to fill (<div class="g-recaptcha" data-sitekey="…">, hCaptcha's
// class="h-captcha", Turnstile's class="cf-turnstile"). The container is the
// common one — Google's own /sorry page is built that way — and a container's
// frame only exists once its script runs, which the reader does not do on a
// challenge page.
//
// A page that *is* a bot check is the other half. Google's /sorry page,
// Startpage's Anubis pass and Cloudflare's interstitial are ordinary HTML with
// their challenge in it; the reader used to replace them with a card before
// reading them, which threw away the page's own words and pictures. Now the
// page is read like any other, with one sentence at its top saying what it is,
// and the card is only for the answer that has no page to read at all (a 429 or
// a redirect with no body).
//
// What this cannot do, and does not claim: solve a challenge. That is the
// service's own browser check, and the way past it is a full browser (the
// card's "Open in web browser" on a PC), not this engine.

import (
	"bytes"
	htmlstd "html"
	"net/url"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// webCaptchaScanBytes is how much of a page webCaptchaPage lowercases and
// searches. A challenge page is small and puts its markers in the head; this
// keeps an ordinary multi-megabyte page from costing a second copy of itself.
const webCaptchaScanBytes = 256 << 10

// webCaptchaProvider is one CAPTCHA service as the reader knows it: its name,
// the part of an embed's address or a container's naming that identifies it,
// and the size Chrome gives its checkbox widget. The sizes are the services'
// own standard frames, so the page below the widget starts where a browser
// puts it.
type webCaptchaProvider struct {
	Name   string
	Match  []string
	Width  float64
	Height float64
}

// webCaptchaProviders is ordered: a specific service is matched before the
// generic "captcha" fallback, so an hCaptcha frame is never just "a captcha".
var webCaptchaProviders = []webCaptchaProvider{
	{Name: "reCAPTCHA", Match: []string{"recaptcha"}, Width: 304, Height: 78},
	{Name: "hCaptcha", Match: []string{"hcaptcha", "h-captcha"}, Width: 303, Height: 78},
	{Name: "Turnstile", Match: []string{"challenges.cloudflare.com", "cf-turnstile"}, Width: 300, Height: 65},
	{Name: "Arkose", Match: []string{"arkoselabs", "funcaptcha"}, Width: 300, Height: 80},
	{Name: "GeeTest", Match: []string{"geetest"}, Width: 300, Height: 44},
	{Name: "SmartCaptcha", Match: []string{"smartcaptcha.yandexcloud.net", "yandex-smartcaptcha"}, Width: 300, Height: 100},
	{Name: "CAPTCHA", Match: []string{"captcha"}, Width: 300, Height: 80},
}

// webCaptchaWidget is one place the page gives a CAPTCHA: the service, the box
// to reserve, and the address of the frame when there is one.
type webCaptchaWidget struct {
	Provider string
	Src      string
	W, H     float64
}

// webCaptchaHint collects the attributes a page names an embed by: its class,
// id, title, name and accessible label. Scripts and themes put the service's
// name in one of them when the address alone does not say it.
func webCaptchaHint(attrs string) string {
	var b strings.Builder
	for _, name := range []string{"class", "id", "title", "name", "aria-label"} {
		if v := htmlAttrValue(htmlTagAttribute(attrs, name)); v != "" {
			b.WriteString(" ")
			b.WriteString(v)
		}
	}
	return strings.ToLower(b.String())
}

// webCaptchaSitekey reports whether the element carries a widget site key: the
// attribute the service's script looks for before it draws anything, and the
// one thing that turns any container into a mount point.
func webCaptchaSitekey(attrs string) bool {
	for _, name := range []string{"data-sitekey", "data-site-key", "data-hcaptcha-sitekey", "data-turnstile-sitekey"} {
		if strings.TrimSpace(htmlAttrValue(htmlTagAttribute(attrs, name))) != "" {
			return true
		}
	}
	return false
}

// webCaptchaMatch picks a provider out of an embed's address and its naming.
// A service name in the address or in the class/id/title counts; the generic
// fallback needs the word in the address, before its query, or in the naming —
// a "captcha" inside a query value or a callback name says nothing about the
// element.
func webCaptchaMatch(src, hint string) (webCaptchaProvider, bool) {
	if strings.TrimSpace(src) == "" && strings.TrimSpace(hint) == "" {
		return webCaptchaProvider{}, false
	}
	needle := strings.ToLower(src) + " " + hint
	// The last entry is the generic fallback: it is matched only through
	// webCaptchaGeneric below, never by its own name.
	for _, provider := range webCaptchaProviders[:len(webCaptchaProviders)-1] {
		for _, m := range provider.Match {
			if strings.Contains(needle, m) {
				return provider, true
			}
		}
	}
	if webCaptchaGeneric(strings.ToLower(src)) || strings.Contains(hint, "captcha") {
		return webCaptchaProviders[len(webCaptchaProviders)-1], true
	}
	return webCaptchaProvider{}, false
}

// webCaptchaGeneric reports a plain "captcha" in a URL's host or path. The
// query is dropped first: a form field's value or a callback name that says
// "captcha" is not the embed.
func webCaptchaGeneric(src string) bool {
	for _, field := range strings.Fields(src) {
		if i := strings.Index(field, "?"); i >= 0 {
			field = field[:i]
		}
		if strings.Contains(field, "captcha") {
			return true
		}
	}
	return false
}

// webCaptchaWidgetSize is the box to reserve: the service's standard frame,
// unless the page sized it itself.
func webCaptchaWidgetSize(attrs string, provider webCaptchaProvider) (float64, float64) {
	w, h := provider.Width, provider.Height
	if v := htmlTagAttributeFloat(attrs, "width"); v > 2 {
		w = v
	}
	if v := htmlTagAttributeFloat(attrs, "height"); v > 2 {
		h = v
	}
	return w, h
}

// webCaptchaFromIFrame reports an <iframe> that is a CAPTCHA widget. A frame
// with no address and no naming is not one: the reader would have no challenge
// to name, and the page's own script pass may still create it.
func webCaptchaFromIFrame(attrs, inner string) (webCaptchaWidget, bool) {
	src := strings.TrimSpace(webVideoSrcFromElement(attrs, inner))
	hint := webCaptchaHint(attrs)
	provider, ok := webCaptchaMatch(src, hint)
	if !ok {
		return webCaptchaWidget{}, false
	}
	w, h := webCaptchaWidgetSize(attrs, provider)
	return webCaptchaWidget{Provider: provider.Name, Src: src, W: w, H: h}, true
}

// webCaptchaContainerNamed is the cheap first half of the container test: does
// this element's own class or id say it is a CAPTCHA? It is checked before the
// element's contents are read, because reading them means scanning to the
// closing tag. Only the two structural names count: a title or an aria-label
// is prose, and a div merely titled "About captchas" is not a widget mount.
func webCaptchaContainerNamed(attrs string) bool {
	hint := htmlAttrValue(htmlTagAttribute(attrs, "class")) + " " + htmlAttrValue(htmlTagAttribute(attrs, "id"))
	hint = strings.ToLower(hint)
	return strings.Contains(hint, "captcha") || strings.Contains(hint, "turnstile")
}

// webCaptchaContainer reports a container element that mounts a CAPTCHA widget
// — the div the service's script fills. A named container counts when it
// carries a site key, or when it is empty: a wrapper around the page's own
// picture or text (a hand-made "type the code" box) is not a service mount and
// is left to the page.
func webCaptchaContainer(attrs, inner string) (webCaptchaWidget, bool) {
	if !webCaptchaContainerNamed(attrs) {
		return webCaptchaWidget{}, false
	}
	if !webCaptchaSitekey(attrs) && !webCaptchaMountEmpty(inner) {
		return webCaptchaWidget{}, false
	}
	provider, ok := webCaptchaMatch("", webCaptchaHint(attrs))
	if !ok {
		return webCaptchaWidget{}, false
	}
	w, h := webCaptchaWidgetSize(attrs, provider)
	return webCaptchaWidget{Provider: provider.Name, W: w, H: h}, true
}

// webCaptchaMountEmpty reports a mount point with nothing of the page's own
// inside it. The services leave their container empty (their script fills it),
// sometimes with a <noscript> fallback; a picture, a field or a sentence means
// the page draws the challenge itself. Scripts, styles and <noscript> content
// are ignored, since those are the fallbacks the reader cannot show anyway.
func webCaptchaMountEmpty(inner string) bool {
	lower := asciiLower(inner)
	for _, raw := range []string{"script", "noscript", "style"} {
		open, closeTag := "<"+raw, "</"+raw
		for {
			at := strings.Index(lower, open)
			if at < 0 {
				break
			}
			end := strings.Index(lower[at:], closeTag)
			if end < 0 {
				lower = lower[:at]
				break
			}
			lower = lower[:at] + lower[at+end+len(closeTag):]
		}
	}
	for _, tag := range []string{"<img", "<input", "<button", "<select", "<textarea", "<video", "<audio", "<iframe", "<object", "<embed", "<canvas", "<svg", "<table", "<picture"} {
		if strings.Contains(lower, tag) {
			return false
		}
	}
	// Whatever text is left is the page's own words.
	for {
		start := strings.IndexByte(lower, '<')
		if start < 0 {
			break
		}
		end := strings.IndexByte(lower[start:], '>')
		if end < 0 {
			lower = lower[:start]
			break
		}
		lower = lower[:start] + " " + lower[start+end+1:]
	}
	return strings.TrimSpace(lower) == ""
}

// beginBoxBlock opens a block whose style paints a box: the background, border
// and radius become block fields and the block takes the style's alignment and
// indent. addPlaceholderBlock and addCaptchaBlock share it, so a field added
// to webBlock is copied once.
func (p *webParser) beginBoxBlock(style webStyle) *webBlock {
	p.flush()
	p.beginFlexLeaf(style)
	block := p.ensureBlock()
	block.Style = style
	block.Align = style.Align
	block.Indent = style.Indent
	block.HasBg, block.Background = style.HasBg, style.Background
	block.BoxBorder = style.BoxBorder
	block.BorderLeft, block.BorderRight = style.BorderLeft, style.BorderRight
	block.BorderTop, block.BorderBottom = style.BorderTop, style.BorderBottom
	block.BorderWidth, block.BorderStyle = style.BorderWidth, style.BorderStyle
	block.BorderSideWidth = style.BorderSideWidth
	block.BorderSideStyle, block.BorderSideStyleSet = style.BorderSideStyle, style.BorderSideStyleSet
	block.BorderSideColor, block.BorderSideHasColor = style.BorderSideColor, style.BorderSideHasColor
	block.BorderColor, block.HasBorderColor = style.BorderColor, style.HasBorderColor
	return block
}

// addCaptchaBlock reserves the widget's box in the flow and names the service
// inside it, the way the widget's own label sits inside the frame in Chrome.
// The box is drawn the way the services draw their frame — a light panel with
// a hairline border and 4 px corners — because the frame is transparent in
// Chrome (the widget paints itself inside it) and an invisible 304×78 hole
// would look like a broken page. The caption is a run in the same block, so the
// page below moves by the widget's own height and by nothing else; the frame's
// address is not a link, because it is not a page any browser opens.
func (p *webParser) addCaptchaBlock(name string, widget webCaptchaWidget, attrs string) {
	if p.inHead {
		return
	}
	style := p.computeStyle(webNewElement(name, attrs), attrs)
	if style.Hidden || style.Invisible {
		return
	}
	if style.Width <= 0 && style.WidthPct <= 0 && style.MaxWidth <= 0 {
		style.Width = widget.W
	}
	if style.Height <= 0 && style.MinHeight <= 0 && style.MaxHeight <= 0 {
		style.Height = widget.H
	}
	// The page's own background and border win when it gave the element any; a
	// widget with neither gets the service's panel, so the reserved box is
	// visible and reads as a widget rather than an empty gap.
	if !style.HasBg && !style.HasGradient && style.BackgroundImage == "" {
		style.HasBg, style.Background = true, sdl.Color{R: 0xfa, G: 0xfa, B: 0xfa, A: 0xff}
	}
	if !style.BoxBorder && !style.BorderLeft && !style.BorderRight && !style.BorderTop && !style.BorderBottom {
		style.BoxBorder = true
		style.BorderWidth = 1
		style.BorderStyle = webBorderSolid
		if !style.HasBorderColor {
			style.BorderColor, style.HasBorderColor = sdl.Color{R: 0xd0, G: 0xd0, B: 0xd0, A: 0xff}, true
		}
	}
	if style.Radius <= 0 {
		style.Radius = 4
	}
	p.beginBoxBlock(style)
	// The caption's own style is the box's, without the panel: a run with a
	// background would draw a chip around the words.
	st := style
	st.HasBg, st.HasGradient, st.BackgroundImage = false, false, ""
	st.BoxBorder, st.Outline = false, false
	st.BorderLeft, st.BorderRight, st.BorderTop, st.BorderBottom = false, false, false, false
	st.BorderWidth = 0
	st.BorderSideWidth, st.BorderSideStyle = [4]float64{}, [4]int{}
	st.BorderSideStyleSet, st.BorderSideColor, st.BorderSideHasColor = [4]bool{}, [4]sdl.Color{}, [4]bool{}
	st.Radius = 0
	st.Width, st.WidthPct, st.Height = 0, 0, 0
	st.MaxWidth, st.MaxWidthPct, st.MaxHeight = 0, 0, 0
	st.PadLeft, st.PadRight, st.PadTop, st.PadBot = 0, 0, 0, 0
	st.Href, st.Link, st.Underline = "", false, false
	st.Bold = false
	p.addTextStyled(htmlstd.EscapeString(widget.Provider+" check"), st)
	p.flush()
}

// webCaptchaPage reports the bot check a downloaded page is, in words that
// finish "… needs a full browser". Empty when the page is an ordinary one.
//
// The checks are narrow on purpose: each marker is one only the challenge page
// carries (a title, a path, a sentence), so a site that merely talks about
// CAPTCHAs — a documentation page with a code sample — is read like anything
// else. A false positive here is not just a wrong sentence: the page's scripts
// are skipped on a challenge, so it has to be right.
func webCaptchaPage(landed *url.URL, body []byte) string {
	if landed == nil || len(body) == 0 {
		return ""
	}
	host := strings.ToLower(landed.Hostname())
	path := strings.ToLower(landed.Path)
	// Google's robot check: the /sorry CAPTCHA page a flagged address is sent
	// to. The address alone is enough there.
	if brwIsGoogleHost(host) && strings.HasPrefix(path, "/sorry") {
		return "Google's robot check"
	}
	// Every marker below is in the page's head or its first lines, so only the
	// top of the body is read: a five-megabyte article must not cost a second
	// lowercased copy of itself to prove it is not a challenge page.
	sample := body
	if len(sample) > webCaptchaScanBytes {
		sample = sample[:webCaptchaScanBytes]
	}
	lower := bytes.ToLower(sample)
	if (host == "startpage.com" || strings.HasSuffix(host, ".startpage.com")) &&
		(bytes.Contains(lower, []byte("anubis_challenge")) || bytes.Contains(lower, []byte("verifying your request"))) {
		return "Startpage's verification"
	}
	// Cloudflare's interstitial: its title, or the old browser-verification
	// element. Its platform script is injected into ordinary pages and its
	// Turnstile widgets carry cf-chl- ids there too, so neither is a marker by
	// itself — only a page that is the check has these titles.
	if bytes.Contains(lower, []byte("<title>just a moment")) ||
		bytes.Contains(lower, []byte("attention required! | cloudflare")) ||
		bytes.Contains(lower, []byte("checking your browser before accessing")) ||
		bytes.Contains(lower, []byte("cf-browser-verification")) {
		return "Cloudflare's browser check"
	}
	// hCaptcha's own challenge page, not its marketing site or its asset hosts.
	if host == "hcaptcha.com" && strings.HasPrefix(path, "/challenge") {
		return "hCaptcha's challenge"
	}
	// The same words on a Google search page instead of /sorry: the service's
	// own sentence plus the widget's markup, never the phrase alone.
	if brwIsGoogleHost(host) && bytes.Contains(lower, []byte("our systems have detected unusual traffic")) &&
		(bytes.Contains(lower, []byte("recaptcha")) || bytes.Contains(lower, []byte("g-recaptcha"))) {
		return "Google's robot check"
	}
	return ""
}

// webCaptchaSearchWords is the query a challenged search page was for, or "".
// Google's /sorry carries it inside its continue address; Startpage's in its
// own query string.
func webCaptchaSearchWords(landed *url.URL) string {
	if landed == nil {
		return ""
	}
	query := landed.Query()
	if cont := query.Get("continue"); cont != "" {
		if u, err := url.Parse(cont); err == nil {
			query = u.Query()
		}
	}
	words := strings.TrimSpace(query.Get("q"))
	if words == "" {
		words = strings.TrimSpace(query.Get("query"))
	}
	return words
}

// webCaptchaNote is the sentence a challenge page starts with: what it is, that
// the page below is what the service really sent, and where the way out is.
// On a challenged search it ends with a link that runs the same words on
// DuckDuckGo Lite — the one press the card that used to replace the page gave.
func webCaptchaNote(provider string, landed *url.URL) string {
	what := provider + " turns away anything that is not a full browser."
	if strings.HasPrefix(provider, "hCaptcha") {
		what = provider + " asks you to prove you are not a robot."
	}
	way := "The page is below; open it in your web browser if the check does not appear."
	if !brwHasDesktopBrowser() {
		way = "The page is below, but the check itself needs a full desktop browser."
	}
	note := htmlstd.EscapeString(what + " " + way)
	if words := webCaptchaSearchWords(landed); words != "" {
		alt := brwWallAltEngine()
		if address := brwEngineAddress(alt, words); address != "" {
			note += ` <a href="` + htmlstd.EscapeString(address) + `">Search on DuckDuckGo</a>.`
		}
	}
	return note
}

// withBrowserChallengeNote puts that sentence at the top of a challenge page,
// inside the body, where the reader sees it before the page's own words. It
// shares the truncation note's insertion point so both notes land in the same
// place and neither can be pushed out of the text budget.
func withBrowserChallengeNote(source, provider string, landed *url.URL) string {
	if provider == "" {
		return source
	}
	return withBrowserNoteAtTop(source, webCaptchaNote(provider, landed))
}

// challengeScriptsResult is the script pass's answer for a page that is a bot
// check: the markup exactly as the service sent it, and no scripts run. The
// page's own script can only fail the check — Anubis's proof of work, Google's
// reCAPTCHA glue and Turnstile's orchestration all need a real browser's
// environment — and on a handheld the attempt would spend the page's whole
// script budget in a loop to reach the same answer. The service's own words,
// pictures and links are what the reader shows.
func challengeScriptsResult(html string) webJSPageResult {
	return webJSPageResult{HTML: html, Reason: "the page is a bot check; its scripts are not run"}
}

// brwChallengeCard is the wall card for a bot check whose response had no page
// to read: a 429 for /sorry, a redirect with an empty body. Its buttons are
// the wall card's (another engine, and a desktop browser on a PC), because the
// obstacle and the ways out are the same.
func brwChallengeCard(address, provider string) brwFailure {
	f := brwNewFailure(brwFailWall, address, "")
	f.Host = brwHostOf(address)
	f.Title = provider + " needs a full browser"
	f.Detail = "The check runs only in a full desktop browser, and the page it sent had nothing to read. " + brwWallWayOut()
	return f
}
