package main

import (
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestWebSelectorNotArgsAnchorAtTheirCompound covers the Facebook MComponents
// hiding rule whose #screen-root ancestor carries .pre-hydration while its
// subject .m does not. The :not(.pre-hydration) argument must be tested on the
// ancestor compound, not on the rule's final subject.
func TestWebSelectorNotArgsAnchorAtTheirCompound(t *testing.T) {
	doc := parseWebPage(`<style>.ssr #root:not(.pre-hydration) .item{display:none}</style>`+
		`<div class="ssr"><div id="root" class="pre-hydration"><div class="item"><span>Shown</span></div></div></div>`,
		"", "https://example.com/")
	if _, ok := webTestStyleForText(doc, "Shown"); !ok {
		t.Fatal("an ancestor :not() argument read the subject's classes and hid the content")
	}

	doc = parseWebPage(`<style>.ssr #root:not(.pre-hydration) .item{color:#cc0000}</style>`+
		`<div class="ssr"><div id="root" class="pre-hydration"><div class="item"><span>Plain</span></div></div></div>`,
		"", "https://example.com/")
	if style, ok := webTestStyleForText(doc, "Plain"); !ok {
		t.Fatal("Plain was not drawn")
	} else if style.HasColor && style.Color.R == 0xcc && style.Color.G == 0 && style.Color.B == 0 {
		t.Fatal("an ancestor :not() matched the subject's classes instead of its own")
	}

	doc = parseWebPage(`<style>.ssr #root:not(.pre-hydration) .item{color:#cc0000}</style>`+
		`<div class="ssr"><div id="root"><div class="item"><span>Red</span></div></div></div>`,
		"", "https://example.com/")
	if style, ok := webTestStyleForText(doc, "Red"); !ok || !style.HasColor || style.Color.R != 0xcc || style.Color.G != 0 || style.Color.B != 0 {
		t.Fatalf("a matching ancestor :not() did not apply: %+v, ok=%v", style.Color, ok)
	}
}

// TestWebAriaHiddenHeadingsStayVisible keeps Facebook's page name, which is an
// aria-hidden <h1>, while still hiding decorative aria-hidden text.
func TestWebAriaHiddenHeadingsStayVisible(t *testing.T) {
	doc := parseWebPage(`<h1 aria-hidden="true">Instagram</h1><p aria-hidden="true">decorative icon label</p>`,
		"", "https://example.com/")
	if _, ok := webTestStyleForText(doc, "Instagram"); !ok {
		t.Fatal("an aria-hidden heading was not drawn")
	}
	if _, ok := webTestStyleForText(doc, "decorative icon label"); ok {
		t.Fatal("an aria-hidden paragraph should stay hidden")
	}
}

func TestFacebookCleanCSSRepairsBothPageFamilies(t *testing.T) {
	classic := webReaderCleanCSS("https://m.facebook.com/login/")
	for _, rule := range []string{
		"#viewport{overflow:visible !important}",
		"#viewport > h1{display:none !important}",
		"#login_form,#login_form *{overflow:visible !important}",
		"#login_top_banner,a[href*=\"fb_app_banner\"]{display:none !important}",
		"#locale-selector a[href^=\"/language/\"]{display:none !important}",
		"._4g34 img[alt=\"facebook\"]{display:block !important;height:37px !important;width:auto !important;margin:0 auto !important;object-fit:contain !important}",
		"#login_password_step_element button",
		"#signup-button",
	} {
		if !strings.Contains(classic, rule) {
			t.Errorf("classic clean CSS is missing %q", rule)
		}
	}
	// The old blanket rule made every hidden copy on a Bloks profile page
	// visible, repeating the profile and its tabs four times.
	if strings.Contains(classic, "#viewport,#viewport *{overflow") {
		t.Error("the global #viewport overflow rule still reaches modern Facebook pages")
	}
	if strings.HasPrefix(strings.TrimSpace(webFacebookCleanCSS), "*{overflow") {
		t.Error("the global overflow rule still reaches modern Facebook pages")
	}
	modern := webReaderCleanCSS("https://m.facebook.com/watch/")
	for _, rule := range []string{
		"#screen-root,#screen-root *{pointer-events:auto !important}",
		"#screen-root [data-mcomponent=\"MScreen\"]{width:100% !important",
		"#screen-root [data-mcomponent=\"MContainer\"]{width:100% !important",
		"#screen-root [data-mcomponent=\"ServerTextArea\"]{width:auto !important",
		"#screen-root [data-mcomponent=\"TextArea\"]{display:none !important}",
		"#screen-root .native-text{font-size:14px !important",
		"#screen-root .m{margin-top:0 !important}",
		"#screen-root [role=\"tablist\"]{display:flex !important;flex-direction:row !important;flex-wrap:wrap !important}",
		"#screen-root .fixed-container{display:none !important}",
		"#screen-root .hscroller{display:flex !important;flex-direction:row !important;flex-wrap:wrap !important",
		"#screen-root .hscroller > .m{width:48% !important",
		"#screen-root [data-mcomponent=\"ServerMVideo\"]{width:100% !important;height:420px !important",
		"span[data-nosnippet]{display:none !important}",
		"div[style*=\"height: 0px\"][style*=\"visibility: hidden\"],div[style*=\"height:0px\"][style*=\"visibility:hidden\"],div[style*=\"height:0px\"]{display:none !important}",
		"img[alt=\"\"][style*=\"mask-image\"]{display:none !important}",
		"div[role=\"dialog\"]{display:none !important}",
		"div[style*=\"aspect-ratio:1.5\"]{height:260px !important",
		"div[role=\"img\"][aria-label^=\"Cover photo\"]{height:260px !important",
		"div[role=\"img\"][aria-label^=\"Cover photo\"]{height:260px !important;max-height:260px !important;width:100% !important",
		"div[role=\"img\"][aria-label^=\"Cover photo\"] .wbloks_127{position:static !important",
		"div[role=\"img\"][aria-label^=\"Profile photo\"]{position:relative !important",
		"div[role=\"img\"][aria-label^=\"Profile photo\"] > div{position:absolute !important",
		"div[role=\"img\"][aria-label^=\"Profile photo\"] img{display:block !important",
		"div[style*=\"flex-basis:100%\"][style*=\"overflow:hidden\"]{overflow:visible !important}",
		"div[style*=\"aspect-ratio: 0.8\"],div[style*=\"aspect-ratio: 1.2\"]{height:420px !important",
		".wbloks_123{display:none !important}",
	} {
		if !strings.Contains(modern, rule) {
			t.Errorf("modern clean CSS is missing %q", rule)
		}
	}
	profile := webReaderCleanCSS("https://m.facebook.com/@facebook/")
	if !strings.Contains(profile, "div[role=\"dialog\"]{display:none !important}") || !strings.Contains(profile, "div[style*=\"aspect-ratio:1.5\"]{height:260px !important") {
		t.Error("profile page clean CSS does not hide the app dialog and cap the cover photo")
	}
}

// Facebook's Bloks profile pages write hidden measurement copies with no space
// after the colon (height:0px, opacity:0) and mark the visible tab strip with
// data-nosnippet on its <div> wrappers, while the modern Watch page marks only
// its icon-font <span> glyphs. The hidden copies must stay hidden, the tabs
// must stay visible, and the glyphs must stay hidden.
// The Bloks profile page overlaps its avatar with a negative top margin and a
// white sheet that starts over the cover's bottom edge. The reader clamps
// negative margins, so the avatar must paint as an absolute circle over the
// cover while keeping only its net flow height, without pushing the name down
// or being clipped by the Bloks page frame.
func TestWebFacebookBloksProfileAvatarOverlapsCover(t *testing.T) {
	address := "https://m.facebook.com/@facebook/"
	avatarColor := sdl.Color{R: 224, G: 126, B: 42, A: 255}
	html := `<style>` + webReaderCleanCSS(address) + `
		body{margin:0}
	</style>
	<div style="display:block;flex-basis:100%;flex-grow:1;flex-shrink:1;overflow:hidden">
		<div style="--fab-content-gap:56px;pointer-events:auto" class="wbloks_122 wbloks_124 wbloks_125">
			<div class="wbloks_1" style="pointer-events:none;width:100%;height:100%;flex-direction:column">
				<div class="wbloks_1" style="pointer-events:none;width:100%;flex-grow:1;flex-direction:column">
					<div class="wbloks_1" style="pointer-events:none;flex-direction:column">
						<div role="img" aria-label="Cover photo of Facebook" class="wbloks_1" style="pointer-events:none;flex-direction:column">
							<div class="wbloks_1" style="aspect-ratio:1.5">
								<div class="wbloks_126 wbloks_129" style="aspect-ratio:1.5"><svg aria-hidden="true"></svg></div>
								<div class="wbloks_127"><img alt="" src="` + headlessPhoto + `" class="wbloks_1" style="height:100%;width:100%;pointer-events:inherit;object-fit:cover;overflow:hidden"/></div>
							</div>
						</div>
						<div class="wbloks_1" style="pointer-events:none;margin-top:-24px;background:rgba(255,255,255,1.0000);border-top-left-radius:24px;border-top-right-radius:24px;flex-direction:column">
							<div class="wbloks_1" style="pointer-events:none;flex-direction:column">
								<div class="wbloks_1" style="pointer-events:none;align-items:center;flex-direction:column;padding-bottom:8px;padding-left:12px;padding-right:12px">
									<div role="img" aria-label="Profile photo of Facebook" class="wbloks_1" style="pointer-events:none;margin-top:-111.8px;width:172px;height:172px;flex-shrink:0;margin-right:0px;background:rgba(255,255,255,1.0000);border-radius:100%;align-items:center;justify-content:center">
										<div class="wbloks_1" style="pointer-events:none;width:164px;height:164px;overflow:hidden;border-radius:100%">
											<img alt="Profile photo of Facebook" src="` + headlessSwatch + `" class="wbloks_1" style="width:164px;height:164px;object-fit:cover;overflow:hidden"/>
										</div>
									</div>
									<div class="wbloks_1" style="pointer-events:none;margin-top:4px;align-items:center;flex-direction:column"><div>Facebook</div><div>155M followers</div></div>
								</div>
							</div>
						</div>
					</div>
				</div>
			</div>
		</div>
	</div>`
	h := newHeadlessBrowser(t)
	_, layout := h.loadAt("fb-bloks-profile-avatar", html, address)

	var cover sdl.Rect
	for _, im := range layout.Images {
		if im.Rect.W > 500 && im.Rect.H > 300 {
			cover = im.Rect
			break
		}
	}
	if cover.W <= 0 {
		t.Fatal("the cover photo was not laid out")
	}
	var avatar sdl.Rect
	for _, f := range layout.Floats {
		for _, im := range f.Images {
			if im.Rect.W >= 240 && im.Rect.W <= 260 && im.Rect.H >= 240 && im.Rect.H <= 260 {
				avatar = sdl.Rect{X: f.X + im.Rect.X, Y: f.Y + im.Rect.Y, W: im.Rect.W, H: im.Rect.H}
			}
		}
	}
	if avatar.W <= 0 {
		t.Fatalf("the profile photo was not drawn as a layer; floats=%d images=%d", len(layout.Floats), len(layout.Images))
	}
	coverBottom := cover.Y + cover.H
	if avatar.Y >= coverBottom || avatar.Y+avatar.H <= coverBottom {
		t.Fatalf("profile photo %+v does not straddle the cover's bottom edge y=%d", avatar, coverBottom)
	}
	name := h.textRect(layout, "155M")
	if name.Y < avatar.Y+avatar.H {
		t.Fatalf("profile details at y=%d overlap the avatar ending at y=%d", name.Y, avatar.Y+avatar.H)
	}
	if name.Y-coverBottom >= avatar.H {
		t.Fatalf("profile details at y=%d are still pushed down by the avatar height (cover bottom y=%d, avatar height %d)", name.Y, coverBottom, avatar.H)
	}
	img := h.rasterize("fb-bloks-profile-avatar")
	centerX := avatar.X + avatar.W/2
	belowCover := coverBottom + avatar.H/4
	if c := headlessPixelAt(img, centerX, belowCover); !headlessNear(c, avatarColor, 24) {
		t.Fatalf("profile photo is missing below the cover edge at (%d,%d): got %v", centerX, belowCover, c)
	}
}

func TestWebFacebookBloksHiddenCopiesStayHidden(t *testing.T) {
	address := "https://m.facebook.com/@facebook/"
	html := `<style>` + webReaderCleanCSS(address) + `
		body{margin:0}div{box-sizing:border-box}
	</style>
	<div>
		<div style="pointer-events:none;height:0px;overflow:hidden"><div style="height:0px"><div style="height:100%;width:100%;opacity:0"><span>All</span></div></div></div>
		<div aria-label="All" data-nosnippet="true"><span>All</span></div>
		<div aria-label="Photos" data-nosnippet="true"><span>Photos</span></div>
		<div><span data-nosnippet="true">&#xF1858;</span><span>155M followers</span></div>
	</div>`
	h := newHeadlessBrowser(t)
	_, layout := h.loadAt("fb-bloks-copies", html, address)
	joined := strings.Join(headlessRunTexts(layout), " ")
	if n := strings.Count(joined, "All"); n != 1 {
		t.Errorf("hidden measurement copy was drawn: All appears %d times in %q", n, joined)
	}
	if !strings.Contains(joined, "Photos") {
		t.Errorf("profile tab strip was hidden by the glyph rule: %q", joined)
	}
	if !strings.Contains(joined, "155M followers") {
		t.Errorf("profile follower count missing: %q", joined)
	}
	if strings.Contains(joined, "\U000F1858") {
		t.Errorf("icon-font glyph span was drawn: %q", joined)
	}
}
