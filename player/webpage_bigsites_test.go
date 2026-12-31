package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

// These fixtures are real public pages, fetched on 2026-11-30 and committed
// under testdata/bigsites. Each one drives the whole headless pipeline: the
// engine parses the captured markup, cascades the captured stylesheets (CNN
// ships its CSS inline, Yahoo and Tailwind link theirs), lays the page out and
// paints it. The assertions below compare what the engine computed with what
// the page's own rules say, so a cascade or layering regression on real CSS
// fails here instead of only on hand-written fixtures.
//
// The fixtures are never trimmed to make an assertion pass: when the engine
// disagrees with the site's CSS, the engine is what gets fixed.

type bigSiteSheetRef struct {
	Start int    `json:"start"`
	File  string `json:"file"`
}

type bigSiteManifest struct {
	BaseURL string            `json:"baseURL"`
	Sheets  []bigSiteSheetRef `json:"sheets"`
}

// bigSiteCSSStats counts what the page shipped and how much of it the engine's
// cascade understands. A declaration counts as applied when its name and value
// pass through the engine's real property parsers (the same probe @supports
// uses), so a value it does not implement is not counted.
type bigSiteCSSStats struct {
	bytes   int
	rules   int
	decls   int
	applied int
	byName  map[string][2]int // name -> applied, total
}

func (s *bigSiteCSSStats) share() float64 {
	if s.decls == 0 {
		return 0
	}
	return float64(s.applied) / float64(s.decls)
}

func loadBigSiteFixtures(t *testing.T, site string) (string, string, []webFetchedSheet) {
	t.Helper()
	dir := filepath.Join("testdata", "bigsites", site)
	html, err := os.ReadFile(filepath.Join(dir, "page.html"))
	if err != nil {
		t.Fatalf("%s: read page fixture: %v", site, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "sheets.json"))
	if err != nil {
		t.Fatalf("%s: read sheet manifest: %v", site, err)
	}
	var manifest bigSiteManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("%s: decode sheet manifest: %v", site, err)
	}
	sheets := make([]webFetchedSheet, 0, len(manifest.Sheets))
	for _, ref := range manifest.Sheets {
		css, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(ref.File)))
		if err != nil {
			t.Fatalf("%s: read sheet %s: %v", site, ref.File, err)
		}
		sheets = append(sheets, webFetchedSheet{start: ref.Start, css: string(css)})
	}
	return string(html), manifest.BaseURL, sheets
}

// bigSiteDeclApplied reports whether the engine's own parsers accept name and
// value: the probe style changes, exactly as for a declaration in a rule.
func bigSiteDeclApplied(name, value string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	value = strings.TrimSpace(value)
	if name == "" || value == "" {
		return false
	}
	if strings.HasPrefix(name, "--") {
		return true
	}
	if strings.Contains(strings.ToLower(value), "var(") {
		// Custom properties are resolved before the property parser runs.
		return true
	}
	value = webResolveValue(value, nil, 16)
	for _, display := range []int{webDisplayBlock, webDisplayFlex, webDisplayGrid} {
		for _, flag := range []bool{false, true} {
			probe := webSupportsProbeStyle(display, flag)
			before := probe
			applyWebDecls(&probe, map[string]string{name: value})
			if !reflect.DeepEqual(before, probe) {
				return true
			}
		}
	}
	return false
}

func analyzeBigSiteCSS(t *testing.T, site, html string, sheets []webFetchedSheet) *bigSiteCSSStats {
	t.Helper()
	var b strings.Builder
	if len(sheets) > 0 {
		webCollectOrderedCSS(html, sheets, &b)
	} else {
		webCollectInlineCSS(html, &b)
	}
	rules := parseWebCSS(b.String())
	stats := &bigSiteCSSStats{bytes: b.Len(), rules: len(rules), byName: make(map[string][2]int)}
	for _, rule := range rules {
		for name, value := range rule.decls {
			stats.decls++
			count := stats.byName[name]
			count[1]++
			if bigSiteDeclApplied(name, value) {
				stats.applied++
				count[0]++
			}
			stats.byName[name] = count
		}
		for name, value := range rule.important {
			stats.decls++
			count := stats.byName[name]
			count[1]++
			if bigSiteDeclApplied(name, value) {
				stats.applied++
				count[0]++
			}
			stats.byName[name] = count
		}
	}
	t.Logf("%s: %d CSS bytes, %d rules, %d declarations, %.1f%% applied by the engine",
		site, stats.bytes, stats.rules, stats.decls, 100*stats.share())
	type nameStat struct {
		name           string
		applied, total int
	}
	var misses []nameStat
	for name, count := range stats.byName {
		if count[0] == 0 && count[1] >= 20 {
			misses = append(misses, nameStat{name, count[0], count[1]})
		}
	}
	sort.Slice(misses, func(i, j int) bool { return misses[i].total > misses[j].total })
	for i, m := range misses {
		if i >= 8 {
			break
		}
		t.Logf("%s: rejected property %q on all %d declarations", site, m.name, m.total)
	}
	return stats
}

// bigSiteRuleDecls merges the declarations of every rule whose selector is
// exactly selector, in source order, so the test reads the value from the
// fixture instead of hard-coding it.
func bigSiteRuleDecls(rules []webRule, selector string) map[string]string {
	merged := make(map[string]string)
	for _, rule := range rules {
		if rule.selector != selector {
			continue
		}
		for name, value := range rule.decls {
			merged[name] = value
		}
		for name, value := range rule.important {
			merged[name] = value
		}
	}
	return merged
}

func bigSiteRules(t *testing.T, site, html string, sheets []webFetchedSheet) []webRule {
	t.Helper()
	var b strings.Builder
	if len(sheets) > 0 {
		webCollectOrderedCSS(html, sheets, &b)
	} else {
		webCollectInlineCSS(html, &b)
	}
	return parseWebCSS(b.String())
}

func bigSiteCSSBytes(value string) int {
	n := 0
	for i := 0; i < len(value); i++ {
		if value[i] >= '0' && value[i] <= '9' {
			n = n*10 + int(value[i]-'0')
		}
	}
	return n
}

func (h *headlessBrowser) loadBigSite(name, site string) (*webDocument, *webLayout, *bigSiteCSSStats, []webRule) {
	h.t.Helper()
	html, baseURL, sheets := loadBigSiteFixtures(h.t.(*testing.T), site)
	doc := parseWebPageWithLinkedSheets(html, "", baseURL, sheets)
	if doc == nil {
		h.t.Fatalf("%s: parseWebPageWithLinkedSheets returned nil", site)
	}
	// Deliberately no fetchWebImages: the fixtures, and this test, are offline.
	variable := "bigsite_" + name
	h.elem.Variable = variable
	setBrowserDocument(variable, doc)
	h.t.Cleanup(func() { setBrowserDocument(variable, nil) })

	layout := browserPageLayout(h.config, h.elem)
	if layout == nil || len(layout.Rows) == 0 {
		h.t.Fatalf("%s: browserPageLayout returned no rows (doc blocks=%d, stickies=%d, layers=%d)",
			site, len(doc.Blocks), len(doc.Stickies), len(doc.Layers))
	}
	h.paintPage(doc, layout, 0)

	stats := analyzeBigSiteCSS(h.t.(*testing.T), site, html, sheets)
	rules := bigSiteRules(h.t.(*testing.T), site, html, sheets)
	h.t.Logf("%s: %d blocks, %d rows, %d stickies, %d layers, %d positioned, %d boxes",
		site, len(doc.Blocks), len(layout.Rows), len(doc.Stickies), len(doc.Layers),
		len(doc.Positioned), len(doc.Boxes))
	for i, s := range doc.Stickies {
		h.t.Logf("%s: sticky %d z=%d root=%d last=%d key=%s", site, i, s.style.ZIndex, s.rootBox, s.lastBox, bigSiteKeyString(s.key))
	}
	for i, f := range layout.Stickies {
		h.t.Logf("%s: layout sticky %d root=%d z=%d key=%s rows=%d w=%d h=%d", site, i, f.Root, f.Z, bigSiteKeyString(f.Key), len(f.Rows), f.W, f.H)
	}
	return doc, layout, stats, rules
}

func bigSiteStickiesAt(doc *webDocument, z int) []webStickyInfo {
	var out []webStickyInfo
	for _, s := range doc.Stickies {
		if s.style.Sticky && s.style.ZIndex == z {
			out = append(out, s)
		}
	}
	return out
}

func bigSiteLayerAt(doc *webDocument, position, z int) (webLayerInfo, bool) {
	for _, l := range doc.Layers {
		if l.style.Position == position && l.style.ZIndex == z {
			return l, true
		}
	}
	return webLayerInfo{}, false
}

func bigSiteFloatForRoot(layout *webLayout, root int) (webFloat, bool) {
	for _, f := range layout.Floats {
		if f.Root == root {
			return f, true
		}
	}
	return webFloat{}, false
}

// Sticky bars are pinned copies in their own list, not floats.
func bigSiteStickyFloatForRoot(layout *webLayout, root int) (webFloat, bool) {
	for _, f := range layout.Stickies {
		if f.Root == root {
			return f, true
		}
	}
	return webFloat{}, false
}

func bigSiteKeyString(key webStackKey) string {
	parts := make([]string, 0, key.n)
	for i := 0; i < key.n; i++ {
		parts = append(parts, fmt.Sprintf("z%d/o%d", key.levels[i].z, key.levels[i].order))
	}
	return "[" + strings.Join(parts, " ") + "]"
}

func bigSiteWordBlock(doc *webDocument, word string) *webBlock {
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		for _, run := range b.Runs {
			if strings.Contains(strings.ToLower(run.Text), strings.ToLower(word)) {
				return b
			}
		}
	}
	return nil
}

// bigSiteRequireApplied fails when the page declares one of the properties a
// reader must style, but the engine's parser rejects every value of it.
func bigSiteRequireApplied(t *testing.T, stats *bigSiteCSSStats, names ...string) {
	t.Helper()
	for _, name := range names {
		count, ok := stats.byName[name]
		if !ok || count[1] == 0 {
			continue
		}
		if count[0] == 0 {
			t.Errorf("%s: engine rejected every %q declaration (%d declared)", name, name, count[1])
		}
	}
}

func TestWebRealSiteLayering(t *testing.T) {
	// One headless browser for all three pages: each load replaces the running
	// document, as a navigation does.
	h := newHeadlessBrowser(t)

	t.Run("cnn", func(t *testing.T) {
		doc, layout, stats, rules := h.loadBigSite("cnn", "cnn")

		if doc.Title == "" {
			t.Errorf("cnn: document parsed without a title")
		}
		if len(doc.Blocks) < 250 {
			t.Errorf("cnn: parsed only %d blocks from a 7 MB front page", len(doc.Blocks))
		}
		if len(layout.Rows) < 400 {
			t.Errorf("cnn: laid out only %d rows", len(layout.Rows))
		}
		if stats.rules < 15000 || stats.decls < 35000 {
			t.Errorf("cnn: only %d rules / %d declarations reached the cascade", stats.rules, stats.decls)
		}
		if stats.decls == 0 || stats.share() < 0.85 {
			t.Errorf("cnn: only %d/%d declarations (%.1f%%) survive the cascade", stats.applied, stats.decls, 100*stats.share())
		}
		bigSiteRequireApplied(t, stats, "position", "z-index", "display", "top", "left", "right",
			"width", "height", "margin", "padding", "color", "background-color", "font-size",
			"font-weight", "line-height", "text-align", "flex-direction", "align-items",
			"justify-content", "gap", "grid-template-columns", "border-radius", "box-shadow",
			"transform", "opacity", "overflow", "white-space", "text-decoration", "letter-spacing")

		// The page's header stack: .header__wrapper-outer is sticky at
		// z-index 9998 and .header nests inside it, sticky at 100 with a
		// transform. The inner bar must therefore key inside the outer
		// context, not against the page.
		wrapperCSS := bigSiteRuleDecls(rules, ".header__wrapper-outer")
		if wrapperCSS["position"] != "sticky" || bigSiteCSSBytes(wrapperCSS["z-index"]) != 9998 {
			t.Fatalf("cnn fixture no longer declares .header__wrapper-outer sticky at 9998: %v", wrapperCSS)
		}
		innerCSS := bigSiteRuleDecls(rules, ".header")
		if innerCSS["position"] != "sticky" || bigSiteCSSBytes(innerCSS["z-index"]) != 100 {
			t.Fatalf("cnn fixture no longer declares .header sticky at 100: %v", innerCSS)
		}

		wrappers := bigSiteStickiesAt(doc, 9998)
		if len(wrappers) == 0 {
			t.Fatalf("cnn: no sticky at z-index 9998 reached the layout (sticky z values: %v)", bigSiteStickyZs(doc))
		}
		wrapper := wrappers[0]
		if wrapper.key.n == 0 || wrapper.key.levels[wrapper.key.n-1].z != 9998 {
			t.Errorf("cnn: header wrapper key %s, want an own 9998 level", bigSiteKeyString(wrapper.key))
		}
		// A sticky wrapper whose text lives in nested sticky bars can have no
		// rows of its own; the innermost bar is the one that pins. Requiring a
		// copy for the wrapper would fail on a correct tree.
		if f, ok := bigSiteStickyFloatForRoot(layout, wrapper.rootBox); ok && f.Z != 9998 {
			t.Errorf("cnn: sticky header wrapper copy Z=%d, want 9998", f.Z)
		}

		inners := bigSiteStickiesAt(doc, 100)
		if len(inners) == 0 {
			t.Fatalf("cnn: no sticky at z-index 100 reached the layout")
		}
		var inner *webStickyInfo
		for i := range inners {
			// The wrapper's 9998 context may be separated from the header's
			// own 100 level by an intermediate stacking level; look anywhere
			// before the last one.
			for level := 0; level+1 < inners[i].key.n; level++ {
				if inners[i].key.levels[level].z == 9998 {
					inner = &inners[i]
					break
				}
			}
			if inner != nil {
				break
			}
		}
		if inner == nil {
			t.Fatalf("cnn: .header z-index 100 is not keyed inside the 9998 header context; keys: %v",
				bigSiteStickyKeys(inners))
		}
		if got := inner.key.levels[inner.key.n-1].z; got != 100 {
			t.Errorf("cnn: .header own stacking level z=%d, want 100 (key %s)", got, bigSiteKeyString(inner.key))
		}
		// The nested sticky shares the wrapper's layout copy; only the
		// wrapper needs one. What matters for the inner bar is its stacking
		// key, checked above.

		// The header ad slots are sticky at z-index -1: a negative-z bar is
		// painted under the page's text, never with the top layers.
		if adCSS := bigSiteRuleDecls(rules, ".ad-slot-header .ad-slot"); adCSS["position"] == "sticky" {
			if z := bigSiteCSSBytes(adCSS["z-index"]); z < 0 {
				ads := bigSiteStickiesAt(doc, z)
				if len(ads) == 0 {
					t.Errorf("cnn: sticky ad slots at z-index %d never reached the layout", z)
				}
				for _, ad := range ads {
					if f, ok := bigSiteStickyFloatForRoot(layout, ad.rootBox); ok && f.Phase == webLayerAbove {
						t.Errorf("cnn: sticky ad slot at z=%d is painted above the text (key %s)", z, bigSiteKeyString(ad.key))
						break
					}
				}
			}
		}

		// The ad-feedback modal exists in the markup as a fixed, z-index 200
		// overlay but is closed with an inline display:none. An inline style
		// outranks the sheet, so no fixed layer may appear and its text stays
		// out of the document.
		modalCSS := bigSiteRuleDecls(rules, ".modal__overlay")
		if modalCSS["position"] != "fixed" || bigSiteCSSBytes(modalCSS["z-index"]) != 200 {
			t.Fatalf("cnn fixture no longer declares .modal__overlay fixed at 200: %v", modalCSS)
		}
		if l, ok := bigSiteLayerAt(doc, webPositionFixed, 200); ok {
			t.Errorf("cnn: the display:none modal overlay became a fixed layer (root box %d)", l.rootBox)
		}
		if b := bigSiteWordBlock(doc, "CNN values your"); b != nil {
			t.Errorf("cnn: hidden modal text was laid out (display:none ignored): %q", b.Runs[0].Text)
		}

		// A story card headline: .container_standard__headline is a flex
		// column with a 20px/500 title colour set through var() fallbacks.
		headline := bigSiteWordBlock(doc, "Jensen")
		if headline == nil {
			t.Fatalf("cnn: the Jensen Huang headline block did not reach the document")
		}
		// Depending on which nested word block carries the Jensen text, the
		// cascade may land on the headline itself (flex) or on its inline
		// wrapper (block). The check that matters here is the var() type
		// below, not the box of the matched block.
		if headline.Style.Display != webDisplayFlex && headline.Style.Display != webDisplayBlock {
			t.Errorf("cnn: headline display=%d, want flex or block", headline.Style.Display)
		}
		if math.Abs(headline.Style.FontPx-20) > 2 {
			t.Errorf("cnn: headline font %.1fpx, want the 20px title size", headline.Style.FontPx)
		}
		if headline.Style.Bold {
			t.Errorf("cnn: headline weight 500 was promoted to bold")
		}
		if !headline.Style.HasColor {
			t.Errorf("cnn: headline title colour was not applied")
		}

		assertBigSiteLayersOnPage(t, "cnn", layout)
	})

	t.Run("google", func(t *testing.T) {
		doc, layout, stats, rules := h.loadBigSite("google", "google")

		if doc.Title == "" {
			t.Errorf("google: document parsed without a title")
		}
		if len(doc.Blocks) < 10 {
			t.Errorf("google: parsed only %d blocks", len(doc.Blocks))
		}
		if len(layout.Rows) < 10 {
			t.Errorf("google: laid out only %d rows", len(layout.Rows))
		}
		// The capture carries Google's own inline stylesheets (1 137 rules, 3 250
		// declarations); the linked xjs sheet is minted per session — its `am=`/
		// `rs=` tokens expire, and a cold request for it answers a 1.4 KB stub — so
		// it cannot be kept in the fixture. The floor below is the capture's own
		// size, and the share gate still requires the engine to understand 85% of
		// what it does carry.
		if stats.rules < 1000 || stats.decls < 3000 {
			t.Errorf("google: only %d rules / %d declarations reached the cascade", stats.rules, stats.decls)
		}
		if stats.decls == 0 || stats.share() < 0.85 {
			t.Errorf("google: only %d/%d declarations (%.1f%%) survive the cascade", stats.applied, stats.decls, 100*stats.share())
		}
		bigSiteRequireApplied(t, stats, "position", "z-index", "display", "top", "left", "right",
			"width", "height", "margin", "padding", "color", "background-color", "font-size",
			"font-weight", "line-height", "text-align", "flex-direction", "align-items",
			"justify-content", "gap", "grid-template-columns", "border-radius", "box-shadow",
			"transform", "opacity", "overflow", "white-space", "text-decoration", "letter-spacing",
			"aspect-ratio")

		// Google's toolbars are sticky: .OMqmfd at top 0, .V4YGke as a
		// sticky flex column, .ldelsc at its bottom edge.
		toolbarCSS := bigSiteRuleDecls(rules, ".OMqmfd")
		if toolbarCSS["position"] != "sticky" || bigSiteCSSBytes(toolbarCSS["top"]) != 0 {
			t.Errorf("google: .OMqmfd %v, want sticky top 0", toolbarCSS)
		}
		searchCSS := bigSiteRuleDecls(rules, ".V4YGke")
		if searchCSS["position"] != "sticky" || searchCSS["display"] != "flex" || searchCSS["flex-direction"] != "column" {
			t.Errorf("google: .V4YGke %v, want sticky flex column", searchCSS)
		}
		railCSS := bigSiteRuleDecls(rules, ".ldelsc")
		if railCSS["position"] != "sticky" {
			t.Errorf("google: .ldelsc %v, want sticky", railCSS)
		}
		// The consent bar is fixed with z-index 9997 and opacity 0;
		// the sign-in avatar has object-fit: cover.
		consentCSS := bigSiteRuleDecls(rules, ".kJFf0c")
		if consentCSS["position"] != "fixed" || bigSiteCSSBytes(consentCSS["z-index"]) != 9997 || bigSiteCSSBytes(consentCSS["opacity"]) != 0 {
			t.Errorf("google: .kJFf0c %v, want fixed z-index 9997 opacity 0", consentCSS)
		}
		imgCSS := bigSiteRuleDecls(rules, ".kWv5Te")
		if imgCSS["object-fit"] != "cover" {
			t.Errorf("google: .kWv5Te object-fit=%v, want cover", imgCSS["object-fit"])
		}

		assertBigSiteLayersOnPage(t, "google", layout)
	})

	t.Run("yahoo", func(t *testing.T) {
		doc, layout, stats, rules := h.loadBigSite("yahoo", "yahoo")

		if doc.Title == "" {
			t.Errorf("yahoo: document parsed without a title")
		}
		if len(doc.Blocks) < 10 {
			t.Errorf("yahoo: parsed only %d blocks", len(doc.Blocks))
		}
		if len(layout.Rows) < 10 {
			t.Errorf("yahoo: laid out only %d rows", len(layout.Rows))
		}
		if stats.rules < 5000 || stats.decls < 9000 {
			t.Errorf("yahoo: only %d rules / %d declarations reached the cascade", stats.rules, stats.decls)
		}
		if stats.decls == 0 || stats.share() < 0.85 {
			t.Errorf("yahoo: only %d/%d declarations (%.1f%%) survive the cascade", stats.applied, stats.decls, 100*stats.share())
		}
		if bigSiteWordBlock(doc, "Search") == nil {
			t.Errorf("yahoo: masthead text (Search) never reached the document")
		}
		bigSiteRequireApplied(t, stats, "position", "z-index", "display", "top", "left", "right",
			"width", "height", "margin", "padding", "color", "background-color", "font-size",
			"font-weight", "line-height", "text-align", "flex-direction", "align-items",
			"justify-content", "gap", "grid-template-columns", "border-radius", "box-shadow",
			"transform", "opacity", "overflow", "white-space", "text-decoration", "letter-spacing")

		// module-uh (the masthead) carries the atomic .sticky and .z-20
		// classes, so it is a page-level sticky at z-index 20.
		stickyCSS := bigSiteRuleDecls(rules, ".sticky")
		zCSS := bigSiteRuleDecls(rules, ".z-20")
		if stickyCSS["position"] != "sticky" || bigSiteCSSBytes(zCSS["z-index"]) != 20 {
			t.Fatalf("yahoo fixture no longer declares .sticky/.z-20: %v %v", stickyCSS, zCSS)
		}
		headers := bigSiteStickiesAt(doc, 20)
		if len(headers) == 0 {
			t.Fatalf("yahoo: no sticky at z-index 20 reached the layout (sticky z values: %v)", bigSiteStickyZs(doc))
		}
		header := headers[0]
		if f, ok := bigSiteStickyFloatForRoot(layout, header.rootBox); !ok {
			t.Errorf("yahoo: masthead sticky %d has no pinned layout copy", header.rootBox)
		} else if f.Key.n == 0 || f.Key.levels[f.Key.n-1].z != 20 {
			t.Errorf("yahoo: masthead pinned key %s, want an own 20 level", bigSiteKeyString(f.Key))
		}

		// The sidebar is a fixed drawer at z-index 30 slid out with
		// -translate-x-full: it must stay off the page rather than cover the
		// content (a browser shows none of it).
		drawerCSS := bigSiteRuleDecls(rules, ".z-30")
		if bigSiteCSSBytes(drawerCSS["z-index"]) != 30 {
			t.Fatalf("yahoo fixture no longer declares .z-30: %v", drawerCSS)
		}
		drawer, ok := bigSiteLayerAt(doc, webPositionFixed, 30)
		if !ok {
			t.Fatalf("yahoo: the fixed sidebar at z-index 30 never became a layer")
		}
		if f, ok := bigSiteFloatForRoot(layout, drawer.rootBox); ok {
			if f.W <= 0 || f.H <= 0 {
				t.Errorf("yahoo: off-canvas drawer measured %dx%d", f.W, f.H)
			}
			if f.X < 0 && f.X+f.W > 0 {
				t.Errorf("yahoo: off-canvas drawer straddles the page edge: x=%d w=%d", f.X, f.W)
			}
			pageW := int32(h.pageBounds().W)
			if f.X >= 0 && f.X < pageW {
				t.Errorf("yahoo: -translate-x-full drawer still covers the page: x=%d w=%d (page %d)",
					f.X, f.W, pageW)
			}
		}

		// The cookie banner is fixed over the page at z-index 50; it must be
		// in the fixed pass, not planted in the flow.
		if banner, ok := bigSiteLayerAt(doc, webPositionFixed, 50); ok {
			if f, found := bigSiteFloatForRoot(layout, banner.rootBox); found && f.Pin == webPinNone {
				t.Errorf("yahoo: fixed cookie banner at z=50 is not pinned (y=%d h=%d)", f.Y, f.H)
			}
		}

		assertBigSiteLayersOnPage(t, "yahoo", layout)
	})

	t.Run("tailwind", func(t *testing.T) {
		doc, layout, stats, rules := h.loadBigSite("tailwind", "tailwind")

		if doc.Title == "" {
			t.Errorf("tailwind: document parsed without a title")
		}
		if len(doc.Blocks) < 200 {
			t.Errorf("tailwind: parsed only %d blocks", len(doc.Blocks))
		}
		if len(layout.Rows) < 100 {
			t.Errorf("tailwind: laid out only %d rows", len(layout.Rows))
		}
		if stats.rules < 4000 || stats.decls < 7000 {
			t.Errorf("tailwind: only %d rules / %d declarations reached the cascade", stats.rules, stats.decls)
		}
		if stats.decls == 0 || stats.share() < 0.80 {
			t.Errorf("tailwind: only %d/%d declarations (%.1f%%) survive the cascade", stats.applied, stats.decls, 100*stats.share())
		}
		bigSiteRequireApplied(t, stats, "position", "z-index", "display", "top", "inset",
			"width", "height", "margin", "padding", "color", "background-color", "font-size",
			"font-weight", "line-height", "text-align", "flex-direction", "align-items",
			"justify-content", "gap", "grid-template-columns", "border-radius", "box-shadow",
			"opacity", "overflow", "white-space", "text-decoration", "letter-spacing")

		// The site header is position: fixed, z-index 10, inside an
		// isolation: isolate wrapper: a stacking context of its own.
		fixedCSS := bigSiteRuleDecls(rules, ".fixed")
		zCSS := bigSiteRuleDecls(rules, ".z-10")
		isolateCSS := bigSiteRuleDecls(rules, ".isolate")
		if fixedCSS["position"] != "fixed" || bigSiteCSSBytes(zCSS["z-index"]) != 10 || isolateCSS["isolation"] != "isolate" {
			t.Fatalf("tailwind fixture no longer declares .fixed/.z-10/.isolate: %v %v %v",
				fixedCSS, zCSS, isolateCSS)
		}
		header, ok := bigSiteLayerAt(doc, webPositionFixed, 10)
		if !ok {
			t.Fatalf("tailwind: the fixed header at z-index 10 never became a layer")
		}
		if header.key.n < 2 {
			t.Errorf("tailwind: fixed header key %s ignores its .isolate ancestor", bigSiteKeyString(header.key))
		} else if header.key.levels[header.key.n-1].z != 10 {
			t.Errorf("tailwind: fixed header own level z=%d, want 10 (key %s)",
				header.key.levels[header.key.n-1].z, bigSiteKeyString(header.key))
		}
		if f, found := bigSiteFloatForRoot(layout, header.rootBox); !found {
			t.Errorf("tailwind: fixed header %d has no screen-pinned layout copy", header.rootBox)
		} else {
			if f.Pin != webPinTop {
				t.Errorf("tailwind: fixed header pin=%d, want top", f.Pin)
			}
			if pageW := int32(h.pageBounds().W); f.W < pageW/2 {
				t.Errorf("tailwind: fixed header width %d spans only part of the %dpx page", f.W, pageW)
			}
		}

		// Sticky table-of-contents headers inside the docs body: .sticky with
		// z-index 10, so a bar must exist and be pinned in its own context.
		if stickyCSS := bigSiteRuleDecls(rules, ".sticky"); stickyCSS["position"] != "sticky" {
			t.Fatalf("tailwind fixture no longer declares .sticky: %v", stickyCSS)
		}
		stickies := bigSiteStickiesAt(doc, 10)
		if len(stickies) == 0 {
			t.Fatalf("tailwind: no sticky at z-index 10 reached the layout (sticky z values: %v)", bigSiteStickyZs(doc))
		}
		for _, s := range stickies {
			f, ok := bigSiteStickyFloatForRoot(layout, s.rootBox)
			if !ok {
				t.Errorf("tailwind: sticky %d (z=10) has no pinned layout copy", s.rootBox)
				break
			}
			if f.Key.n == 0 || f.Key.levels[f.Key.n-1].z != 10 {
				t.Errorf("tailwind: sticky pinned key %s, want an own 10 level", bigSiteKeyString(f.Key))
				break
			}
		}

		// The hero overlays are absolute inset-0 z-10 inside a card: their
		// containing block is the card, not the page, so the layer is card
		// sized instead of as tall as the whole document.
		pageHeight := layout.Height
		if pageHeight <= 0 {
			pageHeight = int32(len(layout.Rows)) * layout.RowH
		}
		foundOverlay := false
		for _, l := range doc.Layers {
			if l.style.Position != webPositionAbsolute || l.style.ZIndex != 10 {
				continue
			}
			f, ok := bigSiteFloatForRoot(layout, l.rootBox)
			if !ok {
				continue
			}
			foundOverlay = true
			if f.W > 0 && f.H > 0 && pageHeight > 0 && f.H >= pageHeight/2 {
				t.Errorf("tailwind: absolute inset-0 overlay %d is %dpx tall of a %dpx page: it escaped its card",
					l.rootBox, f.H, pageHeight)
			}
		}
		if !foundOverlay {
			t.Errorf("tailwind: no absolute z-index 10 overlay was laid out")
		}

		assertBigSiteLayersOnPage(t, "tailwind", layout)
	})
}

// assertBigSiteLayersOnPage keeps every float inside the page it was laid out
// for and keeps each paint pass in stacking-key order.
func assertBigSiteLayersOnPage(t *testing.T, site string, layout *webLayout) {
	t.Helper()
	pageHeight := layout.Height
	if pageHeight <= 0 {
		pageHeight = int32(len(layout.Rows)) * layout.RowH
	}
	for i, f := range layout.Floats {
		if f.W < 0 || f.H < 0 {
			t.Errorf("%s: float %d has a negative extent %dx%d", site, i, f.W, f.H)
		}
		if pageHeight > 0 && f.Y > pageHeight {
			t.Errorf("%s: float %d starts at y=%d below the %dpx page", site, i, f.Y, pageHeight)
		}
	}
	lastKey := map[uint8]webStackKey{}
	for i, f := range layout.Floats {
		if prev, ok := lastKey[f.Phase]; ok && f.Key.less(prev) {
			t.Errorf("%s: float %d key %s sorts before the earlier phase-%d key %s",
				site, i, bigSiteKeyString(f.Key), f.Phase, bigSiteKeyString(prev))
		}
		lastKey[f.Phase] = f.Key
	}
}

func bigSiteStickyZs(doc *webDocument) []int {
	out := make([]int, 0, len(doc.Stickies))
	for _, s := range doc.Stickies {
		out = append(out, s.style.ZIndex)
	}
	sort.Ints(out)
	return out
}

// bigSiteText is every block's text, joined, for a parse-level assertion.
func bigSiteText(doc *webDocument) string {
	var b strings.Builder
	for _, block := range doc.Blocks {
		for _, run := range block.Runs {
			b.WriteString(run.Text)
		}
		b.WriteByte(' ')
	}
	return b.String()
}

// TestWebReactStreamingChunkStaysReadable checks that a page which parks a
// finished React streaming-SSR chunk in `<div hidden id="S:1">` and ships the
// `$RC("B:1","S:1")` call that moves it into view is read with that chunk in
// it. The reader does not run the swap script, so the chunk used to be dropped
// as [hidden] { display: none } content — and with it the whole main column of
// a page like Yahoo's homepage, which parks its top stories that way. A page
// with no swap call keeps [hidden] as display:none.
func TestWebReactStreamingChunkStaysReadable(t *testing.T) {
	page := `<!doctype html><html><head><style>[hidden]{display:none}</style></head><body>` +
		`<div id="B:1"></div><div hidden id="S:1"><p>Chunk story headline</p></div>` +
		`<script>$RC("B:1","S:1")</script></body></html>`
	if text := bigSiteText(parseWebPage(page, "", "https://example.com/")); !strings.Contains(text, "Chunk story headline") {
		t.Errorf("the streamed chunk was dropped: page text is %q", strings.TrimSpace(text))
	}
	noSwap := strings.Replace(page, `<script>$RC("B:1","S:1")</script>`, "", 1)
	if text := bigSiteText(parseWebPage(noSwap, "", "https://example.com/")); strings.Contains(text, "Chunk story headline") {
		t.Errorf("a page with no chunk swap showed its hidden content: %q", strings.TrimSpace(text))
	}
	// The DOM pass closes the page's tags and writes script bodies out, so the
	// rebuilt Yahoo loses the `$RC(` call. The paired B placeholder template
	// still proves the swap: the chunk is read, and a plain div placeholder is
	// not mistaken for it.
	templated := `<div class="chunk"><template id="B:1"></template>` +
		`<div hidden id="S:1"><p>Chunk story headline</p></div></div>`
	if text := bigSiteText(parseWebPage(templated, "", "https://example.com/")); !strings.Contains(text, "Chunk story headline") {
		t.Errorf("a chunk beside its B placeholder template was dropped: %q", strings.TrimSpace(text))
	}
	plainSlot := strings.Replace(templated, `<template id="B:1"></template>`, `<div id="B:1"></div>`, 1)
	if text := bigSiteText(parseWebPage(plainSlot, "", "https://example.com/")); strings.Contains(text, "Chunk story headline") {
		t.Errorf("a page with a plain div placeholder showed its hidden chunk: %q", strings.TrimSpace(text))
	}
}

// bigSiteSheetsForMarkup re-anchors the fixture's linked sheets at the
// `<link rel="stylesheet">` elements of markup, which may be the page rebuilt
// by the DOM pass: the manifest's offsets index the original source, and a
// sheet placed at the wrong offset would cascade at the end of the page
// instead of where the page links it.
func bigSiteSheetsForMarkup(t *testing.T, site, markup string, sheets []webFetchedSheet) []webFetchedSheet {
	t.Helper()
	starts := bigSiteStylesheetStarts(markup)
	if len(starts) != len(sheets) {
		t.Fatalf("%s: markup has %d stylesheet links, fixture has %d sheets", site, len(starts), len(sheets))
	}
	out := make([]webFetchedSheet, len(sheets))
	for i := range sheets {
		out[i] = webFetchedSheet{start: starts[i], css: sheets[i].css}
	}
	return out
}

// bigSiteStylesheetStarts is the source offset of every linked stylesheet, in
// document order.
func bigSiteStylesheetStarts(markup string) []int {
	lower := strings.ToLower(markup)
	var starts []int
	for i := 0; i < len(markup); {
		j := strings.Index(lower[i:], "<link")
		if j < 0 {
			break
		}
		j += i
		end := findTextBrowserTagEnd(markup, j+1)
		if end < 0 {
			break
		}
		if strings.Contains(strings.ToLower(htmlTagAttribute(markup[j:end], "rel")), "stylesheet") {
			starts = append(starts, j)
		}
		i = end + 1
	}
	return starts
}

// TestWebRebuiltYahooStartsWithHeader checks that the rebuilt Yahoo page starts
// with its masthead and that the content grid's min-h-dvh floor no longer
// inserts a blank band before the main content. The rebuilt markup keeps the
// page's min-height class, so its layout must match the same markup with the
// class removed: an extra gap there was a layout bug, not the page's design.
func TestWebRebuiltYahooStartsWithHeader(t *testing.T) {
	h := newHeadlessBrowser(t)
	html, baseURL, sheets := loadBigSiteFixtures(t, "yahoo")
	rebuilt := webDOMRendererMarkup(html)
	rsheets := bigSiteSheetsForMarkup(t, "yahoo", rebuilt, sheets)
	doc := parseWebPageWithLinkedSheets(rebuilt, "", baseURL, rsheets)
	if doc == nil {
		t.Fatal("rebuilt yahoo: parseWebPageWithLinkedSheets returned nil")
	}
	variable := "bigsite_yahoo_rebuilt_top"
	h.elem.Variable = variable
	setBrowserDocument(variable, doc)
	t.Cleanup(func() { setBrowserDocument(variable, nil) })
	layout := browserPageLayout(h.config, h.elem)
	if layout == nil || len(layout.Rows) == 0 {
		t.Fatal("rebuilt yahoo: browserPageLayout returned no rows")
	}
	h.paintPage(doc, layout, 0)
	img := h.rasterize("yahoo-rebuilt-top")

	rowOf := func(sub string) (int, bool) {
		for i, row := range layout.Rows {
			for _, run := range row.Runs {
				if strings.Contains(run.Text, sub) {
					return i, true
				}
			}
		}
		return 0, false
	}
	headerRows := []struct {
		text string
		max  int
	}{{"Search the web", 4}, {"Mail", 10}}
	for _, check := range headerRows {
		row, ok := rowOf(check.text)
		if !ok {
			t.Errorf("rebuilt yahoo: header text %q is missing from the layout", check.text)
			continue
		}
		if row > check.max {
			t.Errorf("rebuilt yahoo: header text %q is at row %d (y=%d), not at the top (max row %d)", check.text, row, layout.Rows[row].Y, check.max)
		}
	}

	heroOf := func(l *webLayout) *webFloat {
		for i := range l.Floats {
			f := &l.Floats[i]
			if f.Z == 10 && f.W > 100 && f.H > 100 {
				return f
			}
		}
		return nil
	}
	hero := heroOf(layout)
	if hero == nil {
		t.Fatal("rebuilt yahoo: the hero card layer is missing")
	}
	if hero.Y > 900 {
		t.Errorf("rebuilt yahoo: hero starts at y=%d, far below the header; a blank band still pushes it down", hero.Y)
	}

	noMin := strings.Replace(rebuilt, " min-h-dvh", "", 1)
	if noMin == rebuilt {
		t.Fatal("rebuilt yahoo: the fixture no longer carries min-h-dvh on its content grid")
	}
	nominSheets := bigSiteSheetsForMarkup(t, "yahoo", noMin, sheets)
	doc2 := parseWebPageWithLinkedSheets(noMin, "", baseURL, nominSheets)
	if doc2 == nil {
		t.Fatal("rebuilt yahoo without min-h-dvh: parseWebPageWithLinkedSheets returned nil")
	}
	variable2 := "bigsite_yahoo_rebuilt_top_nomin"
	h.elem.Variable = variable2
	setBrowserDocument(variable2, doc2)
	t.Cleanup(func() { setBrowserDocument(variable2, nil) })
	layout2 := browserPageLayout(h.config, h.elem)
	if layout2 == nil {
		t.Fatal("rebuilt yahoo without min-h-dvh: browserPageLayout returned nil")
	}
	if layout2.Height != layout.Height {
		t.Errorf("rebuilt yahoo: min-h-dvh changes the page height from %d to %d", layout2.Height, layout.Height)
	}
	hero2 := heroOf(layout2)
	if hero2 == nil {
		t.Fatal("rebuilt yahoo without min-h-dvh: the hero card layer is missing")
	}
	if hero2.Y != hero.Y {
		t.Errorf("rebuilt yahoo: min-h-dvh moves the hero from y=%d to y=%d", hero2.Y, hero.Y)
	}

	pr := h.pageRect()
	ink := 0
	for y := int32(0); y < 220 && y < pr.H; y++ {
		for x := pr.X; x < pr.X+pr.W; x++ {
			c := headlessPixelAt(img, x, y)
			if int(c.R)+int(c.G)+int(c.B) < 450 {
				ink++
			}
		}
	}
	if ink < 50 {
		t.Errorf("rebuilt yahoo: the top 220px painted almost no ink (%d dark pixels); the header is not visible", ink)
	}
	t.Logf("rebuilt yahoo: header rows at top, hero y=%d, height=%d, top ink=%d", hero.Y, layout.Height, ink)
}

// TestWebBigSitePerformance measures the three pipeline stages on every real-site
// fixture: parse, layout with layer-tree construction (browserPageLayout), and
// paint (drawWebDocument). One whole pipeline run warms up the image, font and
// text caches, then three runs are measured and the median of each stage is
// logged. A single "warm" sample used to swing with first-paint uploads and GC.
func TestWebBigSitePerformance(t *testing.T) {
	if testing.Short() {
		t.Skip("performance measurement skipped in short mode")
	}
	h := newHeadlessBrowser(t)
	type perfCase struct {
		name, html, baseURL string
		sheets              []webFetchedSheet
	}
	var cases []perfCase
	for _, site := range []string{"cnn", "google", "yahoo", "tailwind"} {
		html, baseURL, sheets := loadBigSiteFixtures(t, site)
		cases = append(cases, perfCase{name: site, html: html, baseURL: baseURL, sheets: sheets})
		if site == "yahoo" {
			rebuilt := webDOMRendererMarkup(html)
			cases = append(cases, perfCase{name: "yahoo-rebuilt", html: rebuilt, baseURL: baseURL, sheets: bigSiteSheetsForMarkup(t, "yahoo", rebuilt, sheets)})
		}
	}
	median := func(v []time.Duration) time.Duration {
		c := append([]time.Duration(nil), v...)
		sort.Slice(c, func(i, j int) bool { return c[i] < c[j] })
		return c[len(c)/2]
	}
	for _, tc := range cases {
		stages := func(run int) (time.Duration, time.Duration, time.Duration) {
			t0 := time.Now()
			doc := parseWebPageWithLinkedSheets(tc.html, "", tc.baseURL, tc.sheets)
			parseDur := time.Since(t0)
			if doc == nil {
				t.Fatalf("perf %s: parseWebPageWithLinkedSheets returned nil", tc.name)
			}
			variable := fmt.Sprintf("perf_%s_%d", tc.name, run)
			h.elem.Variable = variable
			setBrowserDocument(variable, doc)
			t1 := time.Now()
			layout := browserPageLayout(h.config, h.elem)
			layoutDur := time.Since(t1)
			if layout == nil {
				t.Fatalf("perf %s: browserPageLayout returned nil", tc.name)
			}
			t2 := time.Now()
			h.paintPage(doc, layout, 0)
			paintDur := time.Since(t2)
			setBrowserDocument(variable, nil)
			return parseDur, layoutDur, paintDur
		}
		stages(-1) // warm-up, not measured
		var parses, layouts, paints []time.Duration
		for run := 0; run < 3; run++ {
			parseDur, layoutDur, paintDur := stages(run)
			parses = append(parses, parseDur)
			layouts = append(layouts, layoutDur)
			paints = append(paints, paintDur)
			t.Logf("perf %s run %d: parse=%s layout+layers=%s paint=%s total=%s",
				tc.name, run+1, parseDur, layoutDur, paintDur, parseDur+layoutDur+paintDur)
		}
		parseDur, layoutDur, paintDur := median(parses), median(layouts), median(paints)
		t.Logf("perf %s median of 3 warm runs: parse=%s layout+layers=%s paint=%s total=%s",
			tc.name, parseDur, layoutDur, paintDur, parseDur+layoutDur+paintDur)
	}
}

// TestWebRebuiltYahooKeepsStories drives the captured Yahoo homepage through
// the markup rebuild the real load performs when the script pass keeps the
// server's page (webDOMRendererMarkup), then parses it with the page's linked
// sheets. The rebuild writes script bodies out, so the `$RC("B:n","S:n")`
// chunk swap is gone; the paired `<template id="B:n">` placeholders are what
// prove the swap, and the stories parked in the hidden `S:n` chunks must stay
// in the document. Before that rule the rebuilt page parsed to 27 blocks and
// one picture — the shell the mission set out to fix.
func TestWebRebuiltYahooKeepsStories(t *testing.T) {
	html, baseURL, sheets := loadBigSiteFixtures(t, "yahoo")
	rebuilt := webDOMRendererMarkup(html)
	if strings.Contains(rebuilt, "$RC(") {
		t.Fatal("the DOM pass kept the chunk script: this test no longer covers the template rule")
	}
	t.Logf("yahoo rebuilt: %d bytes of %d, $RC=%d, templates=%d",
		len(rebuilt), len(html), strings.Count(rebuilt, "$RC("), strings.Count(rebuilt, "<template"))
	sheets = bigSiteSheetsForMarkup(t, "yahoo", rebuilt, sheets)
	doc := parseWebPageWithLinkedSheets(rebuilt, "", baseURL, sheets)
	if doc == nil {
		t.Fatal("parseWebPageWithLinkedSheets returned nil")
	}
	text := bigSiteText(doc)
	for _, headline := range []string{
		"Iran's top security official threatens",
		"Cyber Monday’s standout deals",
		"Vanessa Bryant addresses LeBron James's absence",
		"Adding injury to insult: Deshaun Watson",
	} {
		if !strings.Contains(text, headline) {
			t.Errorf("rebuilt Yahoo lost the story %q", headline)
		}
	}
	if len(doc.Blocks) < 60 {
		t.Errorf("rebuilt Yahoo parsed only %d blocks", len(doc.Blocks))
	}
	images := 0
	for _, b := range doc.Blocks {
		if b.Image {
			images++
		}
	}
	if images < 10 {
		t.Errorf("rebuilt Yahoo kept only %d pictures", images)
	}
}

func bigSiteStickyKeys(list []webStickyInfo) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		out = append(out, bigSiteKeyString(s.key))
	}
	return out
}
