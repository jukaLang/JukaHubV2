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
}

// webCaptchaFallback is the generic widget whose page never named its service:
// a plain "captcha" in the address or in the element's own naming. It has no
// Match of its own, because the word alone in a query or a callback is not the
// embed (webCaptchaGeneric).
var webCaptchaFallback = webCaptchaProvider{Name: "CAPTCHA", Width: 300, Height: 80}

// webCaptchaWidget is one place the page gives a CAPTCHA: the service, the box
// to reserve, and the address of the frame when there is one. FullWidth is a
// widget that spans its container (Turnstile's flexible variant) instead of
// keeping a width of its own.
type webCaptchaWidget struct {
	Provider  string
	Src       string
	W, H      float64
	FullWidth bool
	// Invisible is a widget the page mounted with `data-size="invisible"` or
	// Turnstile's execute/interaction-only appearance: Chrome draws no box
	// until the service is asked to run, so the reader reserves none either.
	// The mount still gets the sentence that the check cannot be completed here
	// (and a way forward), so a form never reads as if it had no check.
	Invisible bool
}

// webCaptchaMount is one widget mount the parse pass recorded for the captcha
// solver (brw_captchasolver.go): the service, its site key when the page
// carried one, and the form the mount sits in (0 when it is outside a form —
// a token for it has no form to ride on and is not solved).
type webCaptchaMount struct {
	Provider string
	Sitekey  string
	FormID   int
	// Invisible is a mount the page asked to draw nothing for; the solver
	// still serves it, the way the page's own script would run it.
	Invisible bool
}

// webCaptchaSitekeyValue reads the widget site key a mount carries: the
// attribute the service's script looks for before it draws anything. The
// several attribute names cover the services' own docs; ok is false when the
// element named none.
func webCaptchaSitekeyValue(attrs string) (string, bool) {
	for _, name := range []string{"data-sitekey", "data-site-key", "data-hcaptcha-sitekey", "data-turnstile-sitekey"} {
		if v := strings.TrimSpace(htmlAttrValue(htmlTagAttribute(attrs, name))); v != "" {
			return v, true
		}
	}
	return "", false
}

// webCaptchaSitekeyFromSrc reads a site key out of a widget frame's address,
// where a script-mounted widget put it: reCAPTCHA's ?k=, hCaptcha's and
// Turnstile's ?sitekey=. Empty when the address names none.
func webCaptchaSitekeyFromSrc(src string) string {
	at := strings.IndexByte(src, '?')
	if at < 0 {
		return ""
	}
	query, err := url.ParseQuery(src[at+1:])
	if err != nil {
		return ""
	}
	for _, name := range []string{"sitekey", "k", "publicKey"} {
		if v := strings.TrimSpace(query.Get(name)); v != "" {
			return v
		}
	}
	return ""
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
	for _, provider := range webCaptchaProviders {
		for _, m := range provider.Match {
			if strings.Contains(needle, m) {
				return provider, true
			}
		}
	}
	if webCaptchaGeneric(strings.ToLower(src)) || strings.Contains(hint, "captcha") {
		return webCaptchaFallback, true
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

// webCaptchaSizeKeyword is the widget variant the page asked for. Chrome draws
// a checkbox frame, a compact one, a full-width one, or nothing at all (an
// invisible widget), and each puts the page below at a different place.
func webCaptchaSizeKeyword(attrs string) string {
	return strings.ToLower(strings.TrimSpace(htmlAttrValue(htmlTagAttribute(attrs, "data-size"))))
}

// webCaptchaInvisible reports a widget with no footprint on the page: the
// services' "invisible" variant and Turnstile's execute/interaction-only
// appearance. Chrome draws nothing for these until the page asks the service
// to run, so reserving a box would move the page below where the page itself
// put it.
func webCaptchaInvisible(attrs string, provider webCaptchaProvider) bool {
	if webCaptchaSizeKeyword(attrs) == "invisible" {
		return true
	}
	if provider.Name != "Turnstile" {
		return false
	}
	for _, name := range []string{"data-appearance", "data-execution"} {
		switch strings.ToLower(strings.TrimSpace(htmlAttrValue(htmlTagAttribute(attrs, name)))) {
		case "interaction-only", "execute":
			return true
		}
	}
	return false
}

// webCaptchaTheme is the surface a dark-themed widget asks for (data-theme on
// every service's mount): its panel and its hairline. The reader paints the
// panel the page asked for, so a dark form's widget does not sit in a white
// hole. ok is false when the page asked for no theme or the light one.
func webCaptchaTheme(attrs string) (panel, edge sdl.Color, ok bool) {
	switch strings.ToLower(strings.TrimSpace(htmlAttrValue(htmlTagAttribute(attrs, "data-theme")))) {
	case "dark":
		return sdl.Color{R: 0x1b, G: 0x1b, B: 0x1b, A: 0xff}, sdl.Color{R: 0x44, G: 0x44, B: 0x44, A: 0xff}, true
	}
	return sdl.Color{}, sdl.Color{}, false
}

// webCaptchaWidgetSize is the box to reserve: the variant's documented frame,
// unless the page sized it itself. The services' compact checkbox (150x140 for
// Turnstile, 164x144 for reCAPTCHA and hCaptcha) is a smaller frame, not a
// scaled one; Turnstile's flexible widget takes its container's width (a zero
// width here, which addCaptchaBlock reads as 100%) and 65 px of height.
func webCaptchaWidgetSize(attrs string, provider webCaptchaProvider) (float64, float64) {
	w, h := provider.Width, provider.Height
	switch webCaptchaSizeKeyword(attrs) {
	case "compact":
		if provider.Name == "Turnstile" {
			w, h = 150, 140
		} else {
			w, h = 164, 144
		}
	case "flexible":
		if provider.Name == "Turnstile" {
			w, h = 0, 65
		}
	}
	if v := htmlTagAttributeFloat(attrs, "width"); v > 2 {
		w = v
	}
	if v := htmlTagAttributeFloat(attrs, "height"); v > 2 {
		h = v
	}
	return w, h
}

// webCaptchaCannotSentence is what every mounted widget says, on an ordinary
// form as much as on a challenge page: the reader can show the widget's frame
// but not complete the check, which is graded by the service inside a full
// browser's scripting environment. The caption (or the invisible widget's
// note) says so where the widget is, so a panel is never a silent dead box.
const webCaptchaCannotSentence = "This check cannot be completed inside this browser: it needs a full browser's scripting environment."

// webCaptchaPlainWayOut is the way forward where the page was not a search:
// searching for the page would not complete its form, so the caption says the
// plain action — finish the check where the service's script can run.
const webCaptchaPlainWayOut = "Finish it in a full browser."

// brwCaptchaAltEngine is the other engine a challenged search is offered: a
// DuckDuckGo check sends the words to Bing (offering DuckDuckGo again would
// land on the same check), every other check to DuckDuckGo Lite.
func brwCaptchaAltEngine(host string) brwEngine {
	if brwHostIs(strings.ToLower(strings.TrimSpace(host)), "duckduckgo.com") {
		if e, ok := brwEngineByID("bing"); ok {
			return e
		}
	}
	return brwWallAltEngine()
}

// webCaptchaWayOut is the one-press way forward a widget's caption offers
// where a search was involved: the words of a challenged search, on the
// alternate engine, which still reach what the search was for. Empty for an
// ordinary page, whose caption offers the plain action instead.
func (p *webParser) webCaptchaWayOut() (address, label string) {
	u, err := url.Parse(p.doc.URL)
	if err != nil {
		return "", ""
	}
	words := webCaptchaSearchWords(u)
	if words == "" {
		return "", ""
	}
	alt := brwCaptchaAltEngine(u.Hostname())
	address = brwEngineAddress(alt, words)
	if address == "" {
		return "", ""
	}
	return address, "Search these words on " + alt.Name + "."
}

// webCaptchaCaptionStyle is the style of the words inside (or beside) a widget:
// the box's without its surface, small enough to fit the vendor's frame, with
// the surface the words really sit on as their backdrop. The reader's own
// contrast rule then picks ink that reads on that surface, so a dark-themed
// widget over a page-painted light container does not turn near-white on light.
func webCaptchaCaptionStyle(style webStyle, surface sdl.Color) webStyle {
	st := webPlainStyle(style)
	if st.FontPx <= 0 || st.FontPx > 11 {
		st.FontPx = 11
	}
	st.Color, st.HasColor = sdl.Color{}, false
	st.Backdrop, st.HasBackdrop = surface, true
	st.Bold = false
	return st
}

// addCaptchaMountNote records a widget mount for the captcha solver: the
// service, its site key from the element or its frame's address, and the form
// it sits in. A mount outside a form is recorded too, but a token for it has
// nothing to ride on, so the solver skips it.
func (p *webParser) addCaptchaMountNote(provider, attrs, src string, invisible bool) {
	sitekey, ok := webCaptchaSitekeyValue(attrs)
	if !ok {
		sitekey = webCaptchaSitekeyFromSrc(src)
	}
	if sitekey == "" {
		return
	}
	p.doc.Captchas = append(p.doc.Captchas, webCaptchaMount{
		Provider: provider, Sitekey: sitekey, FormID: p.form.ID, Invisible: invisible,
	})
}

// addCaptchaCaption draws the provider's name, the sentence that the check
// cannot be completed here, and the way forward, as runs of one block.
func (p *webParser) addCaptchaCaption(st webStyle, widget webCaptchaWidget) {
	label := widget.Provider + " check."
	if widget.Invisible {
		label = widget.Provider + " invisible check."
	}
	p.addTextStyled(htmlstd.EscapeString(label+" "+webCaptchaCannotSentence+" "), st)
	if address, label := p.webCaptchaWayOut(); address != "" {
		link := st
		link.Href, link.Link, link.Underline = address, true, true
		p.addTextStyled(htmlstd.EscapeString(label), link)
	} else {
		p.addTextStyled(htmlstd.EscapeString(webCaptchaPlainWayOut), st)
	}
}

// addCaptchaNotice is the invisible widget's place in the page: no box, since
// Chrome shows none, but the sentence that the check cannot be completed here
// and the way forward, so a form whose only check is invisible is explained.
func (p *webParser) addCaptchaNotice(style webStyle, widget webCaptchaWidget, attrs string) {
	p.addCaptchaMountNote(widget.Provider, attrs, widget.Src, true)
	p.beginBoxBlock(webPlainStyle(style), false)
	p.addCaptchaCaption(webCaptchaCaptionStyle(style, p.doc.Paper), widget)
	p.flush()
}

// webCaptchaFromIFrame reports an <iframe> that is a CAPTCHA widget. A frame
// with no address and no naming is not one: the reader would have no challenge
// to name, and the page's own script pass may still create it.
func webCaptchaFromIFrame(attrs, inner string) (webCaptchaWidget, bool) {
	src := strings.TrimSpace(webVideoSrcFromElement(attrs, inner))
	hint := webCaptchaHint(attrs)
	provider, ok := webCaptchaMatch(src, hint)
	if !ok || webCaptchaInvisible(attrs, provider) {
		return webCaptchaWidget{}, false
	}
	w, h := webCaptchaWidgetSize(attrs, provider)
	return webCaptchaWidget{Provider: provider.Name, Src: src, W: w, H: h, FullWidth: w == 0}, true
}

// webCaptchaContainerElement reports the tags that can carry a widget mount. A
// div is the usual one; hCaptcha's docs allow the container to be any element,
// and a span or a section is what some pages write.
func webCaptchaContainerElement(name string) bool {
	switch name {
	case "div", "span", "section", "label":
		return true
	}
	return false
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
	if webCaptchaInvisible(attrs, provider) {
		// No box (Chrome shows none), but the mount is still a check: the caller
		// draws the note in its place rather than walking an empty element.
		return webCaptchaWidget{Provider: provider.Name, Invisible: true}, true
	}
	w, h := webCaptchaWidgetSize(attrs, provider)
	return webCaptchaWidget{Provider: provider.Name, W: w, H: h, FullWidth: w == 0}, true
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
// to webBlock is copied once. ownMargins says the element's own top and bottom
// margins replace the surrounding style's: a widget mount's
// `.g-recaptcha{margin:16px 0}` moves the page as Chrome does, while a media
// placeholder keeps the paragraph spacing it sat in.
func (p *webParser) beginBoxBlock(style webStyle, ownMargins bool) *webBlock {
	p.flush()
	p.beginFlexLeaf(style)
	block := p.ensureBlock()
	block.Style = style
	block.Align = style.Align
	block.Indent = style.Indent
	if ownMargins {
		block.MarginTop, block.MarginBot = style.MarginTop, style.MarginBot
	}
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
	// The solver (brw_captchasolver.go) wants to know the mount exists: the
	// service, its site key, and the form it sits in, recorded before any
	// drawing decision.
	p.addCaptchaMountNote(widget.Provider, attrs, widget.Src, false)
	style := p.computeStyle(webNewElement(name, attrs), attrs)
	if style.Hidden || style.Invisible {
		return
	}
	if widget.Invisible {
		// Chrome shows nothing for an invisible widget until the page asks the
		// service to run, so no box is reserved; the note that the check cannot
		// be completed here still stands where the mount was.
		p.addCaptchaNotice(style, widget, attrs)
		return
	}
	// The widget's own frame, when the element declares no width of its own. A
	// max-width is a cap the layouter still applies (`.g-recaptcha{max-width:
	// 100%}` is common), so it must not be read as the page having sized the
	// widget; the same for a min-height, which is a floor.
	if style.Width <= 0 && style.WidthPct <= 0 {
		if widget.FullWidth {
			style.WidthPct = 100
		} else {
			style.Width = widget.W
		}
	}
	if style.Height <= 0 {
		style.Height = widget.H
	}
	// The page's own background and border win when it gave the element any; a
	// widget with neither gets the service's panel, so the reserved box is
	// visible and reads as a widget rather than an empty gap. A dark-themed
	// widget gets the dark panel, as the service would have drawn it.
	panel, edge := sdl.Color{R: 0xfa, G: 0xfa, B: 0xfa, A: 0xff}, sdl.Color{R: 0xd0, G: 0xd0, B: 0xd0, A: 0xff}
	if darkPanel, darkEdge, ok := webCaptchaTheme(attrs); ok {
		panel, edge = darkPanel, darkEdge
	}
	if !style.HasBg && !style.HasGradient && style.BackgroundImage == "" {
		style.HasBg, style.Background = true, panel
	}
	if !style.BoxBorder && !style.BorderLeft && !style.BorderRight && !style.BorderTop && !style.BorderBottom {
		style.BoxBorder = true
		style.BorderWidth = 1
		style.BorderStyle = webBorderSolid
		if !style.HasBorderColor {
			style.BorderColor, style.HasBorderColor = edge, true
		}
	}
	if style.Radius <= 0 {
		style.Radius = 4
	}
	block := p.beginBoxBlock(style, true)
	// The panel is the widget mount's own content, so its surface must paint
	// inside the boxes around it and never be taken for their surface. A mount
	// whose CSS gives it no box of its own (the usual `.g-recaptcha` div, an
	// empty <span>) has no box to be content of: the container pass would read
	// the panel as the body's own paint, replace it with the page's background
	// union and draw the page's colour over the widget. Give the mount a box of
	// its own for the paint order: content of that box, a descendant of every
	// box around it, so a page that paints its own background still shows the
	// panel (a fresh id, so no page box geometry is invented for it).
	p.boxSeq++
	block.BoxOwner, block.OwnsBox = p.boxSeq, false
	block.Boxes = append(block.Boxes, block.BoxOwner)
	surface := style.Background
	if !style.HasBg {
		surface = p.doc.Paper
	}
	p.addCaptchaCaption(webCaptchaCaptionStyle(style, surface), widget)
	p.flush()
}

// webPlainStyle is a box's style without its surface: a run inside the box must
// not paint a second panel, border or radius around the words. The box's own
// padding is kept — the run is in the box, and the box's padding is what starts
// its content.
func webPlainStyle(style webStyle) webStyle {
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
	st.Href, st.Link, st.Underline = "", false, false
	st.Bold = false
	return st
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
	// The two sentences are matched inside a <title>, not anywhere in the
	// body: a support article quoting them in a code block is not the check.
	if bytes.Contains(lower, []byte("<title>just a moment")) ||
		bytes.Contains(lower, []byte("<title>attention required")) ||
		bytes.Contains(lower, []byte("<title>checking your browser")) ||
		bytes.Contains(lower, []byte("cf-browser-verification")) {
		return "Cloudflare's browser check"
	}
	// DuckDuckGo's bot check: the anomaly page with its image puzzle,
	// served on lite/html/www.duckduckgo.com when a search is flagged.
	// Its marker is the anomaly modal that holds the challenge. The full
	// pair of markers also names the check when the page was reached through
	// a mirror or a saved copy, where the host is not duckduckgo.com.
	duckMarkers := bytes.Contains(lower, []byte("anomaly-modal")) && bytes.Contains(lower, []byte("bots use duckduckgo too"))
	if duckMarkers || (brwHostIs(host, "duckduckgo.com") && bytes.Contains(lower, []byte("anomaly-modal"))) {
		return "DuckDuckGo's robot check"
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
		alt := brwCaptchaAltEngine(landed.Hostname())
		if strings.Contains(provider, "DuckDuckGo") {
			if e, ok := brwEngineByID("bing"); ok {
				alt = e
			}
		}
		if address := brwEngineAddress(alt, words); address != "" {
			note += ` <a href="` + htmlstd.EscapeString(address) + `">Search on ` + alt.Name + `</a>.`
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
	noted := withBrowserNoteAtTop(source, webCaptchaNote(provider, landed))
	// The note is the page's first paragraph, and the style below lifts it
	// over a full-screen check overlay (DuckDuckGo's anomaly modal is an
	// absolute layer that covers the page): the reader still sees what the
	// check is and the one-press way out. Ordinary challenge pages see the
	// same sentence as a small highlighted note above their form.
	const noteStyle = `<style>body>p:first-of-type{position:relative;z-index:30;background:#fff8e1;color:#1b1b1b;border:2px solid #e0a000;border-radius:8px;padding:8px 12px;margin:6px;font-weight:normal}</style>`
	if idx := strings.Index(noted, "</p>"); idx >= 0 {
		cut := idx + len("</p>")
		if strings.Contains(noted[:cut], "<body><p>") {
			return noted[:cut] + noteStyle + noted[cut:]
		}
	}
	return noted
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
	alt := brwCaptchaAltEngine(f.Host)
	f.AltEngine = alt.ID
	f.Title = provider + " needs a full browser"
	way := "Try " + alt.Name + " for web results."
	if brwHasDesktopBrowser() {
		way = "Open this page in your web browser, or try " + alt.Name + "."
	}
	f.Detail = "The check runs only in a full desktop browser, and the page it sent had nothing to read. " + way
	return f
}
