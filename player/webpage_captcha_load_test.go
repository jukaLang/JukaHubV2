package main

// webpage_captcha_load_test.go — the vendor's own widget markup through the
// real browser load path. A local server serves the page; browseWebPageResult
// fetches, cleans, script-passes and parses it exactly as a navigation does,
// and the headless harness lays the parsed document out and paints it. The
// assertions are the two facts a reader notices when a widget is misplaced:
// the box the engine reserves is the footprint the vendor documents for that
// variant, and the words after it start at the box's bottom — so the page
// below moves by the widget's height and by nothing else.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// captchaPageHTML is a page with a paragraph before and after the widget, the
// shape every form that carries a CAPTCHA has.
func captchaPageHTML(css, widget string) string {
	return `<!doctype html><html><head><title>Sign in</title><style>` +
		`body{margin:0;background:#fff;font-size:16px}p{margin:0}` + css +
		`</style></head><body><p>Before the widget</p>` + widget +
		`<p>After the widget</p></body></html>`
}

// loadServedPage serves html and takes it through the browser's real load path,
// then lays it out with the same config the reader draws with.
func (h *headlessBrowser) loadServedPage(name, html string) (*webDocument, *webLayout) {
	h.t.Helper()
	// The handheld's body size, so the boxes the vendor documents are drawn at
	// CSS px and the page's row grid matches the device this reader targets.
	if h.config.Variables.FontSizes == nil {
		h.config.Variables.FontSizes = map[string]int{}
	}
	h.config.Variables.FontSizes["body"] = 16
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, html)
	}))
	defer srv.Close()
	page := browseWebPageResult(browserNavigation{URL: srv.URL + "/", Context: context.Background()}, 0)
	if page.Fail != nil {
		h.t.Fatalf("%s: load failed: %+v", name, *page.Fail)
	}
	if page.Doc == nil {
		h.t.Fatalf("%s: the load produced no styled document", name)
	}
	variable := "served_browser_" + name
	h.elem.Variable = variable
	setBrowserDocument(variable, page.Doc)
	h.t.Cleanup(func() { setBrowserDocument(variable, nil) })
	layout := browserPageLayout(h.config, h.elem)
	if layout == nil || len(layout.Rows) == 0 {
		h.t.Fatalf("%s: browserPageLayout returned no rows (blocks=%d)", name, len(page.Doc.Blocks))
	}
	h.paintPage(page.Doc, layout, 0)
	return page.Doc, layout
}

// headlessPageText joins the laid-out rows back into the words the reader sees.
// A run is one line fragment, so a sentence that wraps is split across rows and
// never sits in a single run.
func headlessPageText(layout *webLayout) string {
	var b strings.Builder
	for _, row := range layout.Rows {
		for _, run := range row.Runs {
			if run.Font == nil {
				continue
			}
			b.WriteString(run.Text)
			b.WriteString(" ")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// TestCaptchaRealMarkupThroughLoadPath is the placement claim on the markup
// sites actually ship: each variant's vendor-documented footprint, and the
// paragraph after the widget starting at its bottom.
func TestCaptchaRealMarkupThroughLoadPath(t *testing.T) {
	cases := []struct {
		name     string
		css      string
		widget   string
		w, h     float64
		full     bool
		noPanel  bool // an invisible widget reserves nothing
		gap      int32 // the mount's own bottom margin, at the row grid
	}{
		{
			name:   "recaptcha-v2-max-width",
			css:    `.g-recaptcha{max-width:100%;margin:16px 0}`,
			widget: `<div class="g-recaptcha" data-sitekey="6Lc-example-site-key"></div>`,
			w:      304, h: 78,
			// `.g-recaptcha`'s own 16px margin, rounded up to one text row.
			gap: 16,
		},
		{
			name:   "hcaptcha-normal",
			widget: `<div class="h-captcha" data-sitekey="10000000-ffff-ffff-ffff-000000000001"></div>`,
			w:      303, h: 78,
		},
		{
			name:   "hcaptcha-compact",
			widget: `<div class="h-captcha" data-sitekey="10000000-ffff-ffff-ffff-000000000001" data-size="compact"></div>`,
			w:      164, h: 144,
		},
		{
			name:   "turnstile-flexible",
			widget: `<div class="cf-turnstile" data-sitekey="0x4AAAAAAA-example" data-size="flexible"></div>`,
			full:   true, h: 65,
		},
		{
			name:    "turnstile-interaction-only",
			widget:  `<div class="cf-turnstile" data-sitekey="0x4AAAAAAA-example" data-appearance="interaction-only"></div>`,
			noPanel: true,
		},
		{
			name:    "recaptcha-invisible",
			widget:  `<div class="g-recaptcha" data-sitekey="6Lc-example-site-key" data-size="invisible"></div>`,
			noPanel: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHeadlessBrowser(t)
			doc, layout := h.loadServedPage(c.name, captchaPageHTML(c.css, c.widget))
			before := h.textRectPrefix(layout, "Before")
			after := h.textRectPrefix(layout, "After")
			drawn := strings.Join(strings.Fields(headlessPageText(layout)), " ")
			if !strings.Contains(drawn, "cannot be completed inside this browser") {
				t.Fatalf("%s: nothing says the check cannot be completed here; drawn=%q blocks=%d",
					c.name, drawn, len(doc.Blocks))
			}
			if c.noPanel {
				if panel, ok := headlessPaintedBox(layout, 0xfa, 0xfa, 0xfa); ok {
					t.Fatalf("%s: an invisible widget reserved %+v", c.name, panel)
				}
				if after.Y < before.Y {
					t.Fatalf("%s: the page does not flow past the mount", c.name)
				}
				return
			}
			panel, ok := headlessPaintedBox(layout, 0xfa, 0xfa, 0xfa)
			if !ok {
				t.Fatalf("%s: no widget panel was painted (backgrounds=%v)", c.name, layout.Backgrounds)
			}
			// The document keeps the vendor's exact CSS box; the painted box is on
			// the reader's row grid, so it may round by less than one text row.
			if !headlessReservedBox(doc, c.w, c.h, c.full) {
				t.Fatalf("%s: the parser did not reserve %.0fx%.0f; blocks=%s",
					c.name, c.w, c.h, headlessDocDump(doc))
			}
			// Never smaller than the vendor's box, and never much larger: the
			// panel may grow by the caption's own rows (a 164px compact widget
			// cannot hold the sentence at the reader's row height without
			// growing), so the growth is bounded by the caption's lines. The
			// parser's reserved box is the vendor's exact footprint, above.
			if diff := panel.H - int32(c.h); diff < 0 || diff > 7*layout.RowH {
				t.Fatalf("%s: panel height %d, want at least the vendor's %.0f and at most the caption's rows past it; panel=%+v",
					c.name, panel.H, c.h, panel)
			}
			if c.full {
				// Turnstile flexible spans the form: no width of its own.
				if panel.W-8 < 400 {
					t.Fatalf("%s: flexible panel is only %d wide", c.name, panel.W-8)
				}
			} else if d := panel.W - int32(c.w); d < 0 || d > 2 {
				// The panel's hairline border is drawn outside the vendor's width,
				// the way Chrome's default content-box sizing does it: the painted
				// box is the vendor's footprint plus its two 1px edges.
				t.Fatalf("%s: panel box %d wide, want the vendor's %.0f plus its 2px of edges", c.name, panel.W, c.w)
			}
			// The paragraph after the widget starts at the panel's bottom plus only
			// the mount's own CSS bottom margin, on the page's row grid: the page
			// below moved by the widget's box and nothing else. A row is one text
			// line, so the start lands within two rows of that bottom (the panel's
			// box ends on a pixel edge inside the row it fills).
			wantY := panel.Y + panel.H + c.gap
			if after.Y < wantY-2 || after.Y-wantY > 2*layout.RowH {
				t.Fatalf("%s: the page below starts at %d, want %d (panel bottom %d, margin %d); panel=%+v after=%+v",
					c.name, after.Y, wantY, panel.Y+panel.H, c.gap, panel, after)
			}
		})
	}
}

// headlessDocDump prints each block's box and words, for a failure that needs
// the parser's own numbers rather than the painted ones.
func headlessDocDump(doc *webDocument) string {
	var b strings.Builder
	for i, block := range doc.Blocks {
		b.WriteString(fmt.Sprintf("\n  [%d] w=%.0f h=%.0f font=%.0f bg=%v",
			i, block.Style.Width, block.Style.Height, block.Style.FontPx, block.HasBg))
		for _, run := range block.Runs {
			b.WriteString(fmt.Sprintf(" run(%.0fpx %q)", run.Style.FontPx, run.Text))
		}
	}
	return b.String()
}

// headlessReservedBox reports a block whose style is the vendor's box: the
// exact CSS width and height (or a full-width flexible widget).
func headlessReservedBox(doc *webDocument, w, h float64, full bool) bool {
	for _, block := range doc.Blocks {
		if block.Style.Height != h {
			continue
		}
		if full && block.Style.WidthPct == 100 {
			return true
		}
		if !full && block.Style.Width == w {
			return true
		}
	}
	return false
}
