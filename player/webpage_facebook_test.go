package main

import (
	"strings"
	"testing"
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
		"#viewport,#viewport *{overflow:visible !important}",
		"#login_top_banner,a[href*=\"fb_app_banner\"]{display:none !important}",
		"#login_password_step_element button",
		"#signup-button",
	} {
		if !strings.Contains(classic, rule) {
			t.Errorf("classic clean CSS is missing %q", rule)
		}
	}
	if strings.HasPrefix(strings.TrimSpace(webFacebookCleanCSS), "*{overflow") {
		t.Error("the global overflow rule still reaches modern Facebook pages")
	}
	modern := webReaderCleanCSS("https://m.facebook.com/watch/")
	for _, rule := range []string{
		"#screen-root,#screen-root *{pointer-events:auto !important}",
		"#screen-root .native-text{font-size:11px !important",
		"#screen-root [data-mcomponent=\"MContainer\"]{height:auto !important",
		"#screen-root .m{margin-top:0 !important}",
		"#screen-root [role=\"tablist\"]{display:flex !important;flex-direction:row !important;flex-wrap:wrap !important",
		"#screen-root .fixed-container.bottom{display:none !important}",
		"#screen-root .hscroller{display:flex !important;flex-direction:row !important;flex-wrap:wrap !important",
		"#screen-root .hscroller > .m[style*=\"height:240px\"]{width:48% !important}",
	} {
		if !strings.Contains(modern, rule) {
			t.Errorf("modern clean CSS is missing %q", rule)
		}
	}
}
